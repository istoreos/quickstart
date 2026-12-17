package lvm

import (
	"context"
	"errors"
	"reflect"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
)

// A stopped root remains reserved. Only its owner may remove an exact readonly
// point; this type exposes no origin mutation, mount, copy or freeze method.
type StoppedRootPoints struct {
	session *Session
	root    ownership.SandboxRoot
}

func InspectStoppedRoot(s inventory.Snapshot, root ownership.SandboxRoot) (RecoveryFacts, error) {
	var empty RecoveryFacts
	if root.Validate() != nil || root.Phase != "exited" || s.RootSandboxTask != root.TaskID {
		return empty, errors.New("ROOT_STOPPED_OWNER_UNKNOWN")
	}
	for _, source := range []string{"root-sandbox", "root-recovery", "applications", "mounts", "swap"} {
		if !fresh(s, source) {
			return empty, errors.New("ROOT_STOPPED_FACTS_UNKNOWN: " + source)
		}
	}
	f, err := InspectRegisteredVolume(s, root.Pool, root.Volume)
	if err != nil {
		return empty, err
	}
	lv, fs := f.Origin, f.Filesystem
	// Protected describes kernel system ancestry, not the independent app
	// reservation. A successfully exited LV is no longer the kernel root.
	if lv.ReadOnly || lv.Details["rootSandboxClaim"] != root.Volume.ID || lv.Details["rootSandboxTask"] != root.TaskID || lv.Details["rootSandboxPhase"] != "exited" || lv.Capacity.BlockBytes == nil || *lv.Capacity.BlockBytes != root.Volume.ReservationBytes || fs.ID == "" || fs.ReadState != inventory.Fresh || !RootFilesystemIdentityKnown(s, fs, root) || fs.Filesystem != "ext4" || fs.Identity.UUID != root.Volume.FSUUID || fs.Details["ext4GeometryState"] != "fresh" || fs.Details["majorMinor"] == "" || fs.Details["majorMinor"] != lv.Details["majorMinor"] || fs.CurrentPath != lv.CurrentPath {
		return empty, errors.New("ROOT_STOPPED_ORIGIN_CHANGED")
	}
	for _, r := range []inventory.Resource{lv, fs} {
		if len(r.Mounts) != 0 || r.Details["holdersState"] == "unknown" || r.Details["recoveryFreezeState"] != "" {
			return empty, errors.New("ROOT_STOPPED_NOT_IDLE")
		}
		reserved := false
		for _, c := range r.Consumers {
			if c.ID != root.ConsumerID() {
				return empty, errors.New("ROOT_STOPPED_OTHER_CONSUMER")
			}
			reserved = true
		}
		if !reserved {
			return empty, errors.New("ROOT_STOPPED_RESERVATION_MISSING")
		}
	}
	return f, nil
}

func (n Native) OpenStoppedRootPoints(ctx context.Context, root ownership.SandboxRoot, check func(context.Context) error) (*StoppedRootPoints, error) {
	if !lease.Held(ctx) || n.Reader == nil || check == nil {
		return nil, errors.New("ROOT_STOPPED_OWNER_CONTEXT_REQUIRED")
	}
	verify := func(ctx context.Context) error {
		actual, _, err := (ownership.SandboxStore{}).Load()
		if err != nil {
			return err
		}
		if actual == nil || !reflect.DeepEqual(*actual, root) {
			return errors.New("ROOT_STOPPED_CONTROL_CHANGED")
		}
		if err = check(ctx); err != nil {
			return err
		}
		_, err = InspectStoppedRoot(n.Reader.Snapshot(ctx, true), root)
		return err
	}
	if err := verify(ctx); err != nil {
		return nil, err
	}
	facts, err := InspectStoppedRoot(n.Reader.Snapshot(ctx, true), root)
	if err != nil {
		return nil, err
	}
	ctx = context.WithValue(ctx, volumeNamespaceKey{}, &volumeNamespace{pool: root.Pool, volume: &root.Volume})
	bound, err := n.Open(ctx, facts.PV, verify)
	if err != nil {
		return nil, err
	}
	session, ok := bound.(*Session)
	if !ok {
		bound.Close()
		return nil, errors.New("ROOT_STOPPED_NATIVE_SESSION_REQUIRED")
	}
	return &StoppedRootPoints{session: session, root: root}, nil
}

func (n *StoppedRootPoints) Close() { n.session.Close() }

func (n *StoppedRootPoints) DeletePoint(ctx context.Context, id, uuid string) error {
	if !lease.Held(ctx) || lease.TaskID(ctx) == "" || !lvmUUID.MatchString(uuid) || uuid == n.root.Volume.UUID {
		return errors.New("ROOT_STOPPED_POINT_CONTEXT_REQUIRED")
	}
	if err := n.session.verify(ctx); err != nil {
		return err
	}
	if _, err := InspectStoppedPointDeletion(n.session.reader.Snapshot(ctx, true), n.root, id, uuid); err != nil {
		return err
	}
	// Existing commands retain the pinned PV and host lease until lvremove has
	// exited, including worker loss. An unmounted origin needs no LVM suspend.
	return n.session.DeleteRecoverySnapshot(ctx, n.root.Pool, n.root.Volume, id, uuid)
}

func InspectStoppedPointDeletion(s inventory.Snapshot, root ownership.SandboxRoot, id, uuid string) (inventory.Resource, error) {
	if !lvmUUID.MatchString(uuid) || uuid == root.Volume.UUID {
		return inventory.Resource{}, errors.New("ROOT_DELETE_SNAPSHOT_UUID_REQUIRED")
	}
	facts, err := InspectStoppedRoot(s, root)
	if err != nil {
		return inventory.Resource{}, err
	}
	if err = checkPoolDeletion(facts.Pool); err != nil {
		return inventory.Resource{}, err
	}
	return inspectRootPointDeletion(s, root, id, uuid)
}
