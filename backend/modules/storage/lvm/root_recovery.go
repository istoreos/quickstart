package lvm

import (
	"context"
	"errors"
	"os"
	"reflect"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/storage/freeze"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"github.com/istoreos/quickstart/backend/modules/storage/statefile"
	"golang.org/x/sys/unix"
)

// RootRecoverySession exposes snapshot creation for one already-running root.
// It never returns Bound/Session and has no format, grow, unmount or root-delete
// method. The owning sandbox module must additionally prove actual boot/ROM.
type RootRecoverySession struct {
	session *Session
	root    ownership.SandboxRoot
	guard   freeze.Native
}

func InspectRootRecovery(s inventory.Snapshot, root ownership.SandboxRoot) (RecoveryFacts, error) {
	var empty RecoveryFacts
	if root.Validate() != nil || root.Phase != "active" || s.RootSandboxTask != root.TaskID || !fresh(s, "root-sandbox") {
		return empty, errors.New("ROOT_RECOVERY_OWNER_NOT_ACTIVE")
	}
	f, err := InspectRegisteredVolume(s, root.Pool, root.Volume)
	if err != nil {
		return empty, err
	}
	lv, fs := f.Origin, f.Filesystem
	if !lv.Protected || lv.ReadOnly || lv.Details["rootSandboxClaim"] != root.Volume.ID || lv.Details["rootSandboxTask"] != root.TaskID || lv.Details["rootSandboxPhase"] != "active" || lv.Capacity.BlockBytes == nil || *lv.Capacity.BlockBytes != root.Volume.ReservationBytes || fs.ID == "" || fs.ReadState != inventory.Fresh || !RootFilesystemIdentityKnown(s, fs, root) || fs.Filesystem != "ext4" || fs.Identity.UUID != root.Volume.FSUUID || fs.Details["ext4GeometryState"] != "fresh" || fs.Details["majorMinor"] == "" || fs.Details["majorMinor"] != lv.Details["majorMinor"] || fs.CurrentPath != lv.CurrentPath {
		return empty, errors.New("ROOT_RECOVERY_ORIGIN_CHANGED")
	}
	return f, nil
}

// Qualification is local to the root owner. Leave inventory's generic
// DUPLICATE_UUID flags intact, so ordinary mount/format APIs remain blocked.
func RootFilesystemIdentityKnown(s inventory.Snapshot, fs inventory.Resource, root ownership.SandboxRoot) bool {
	if fs.Identity.Reliable {
		return true
	}
	if fs.Identity.Reason != "DUPLICATE_UUID" {
		return false
	}
	count := 0
	for _, other := range s.Resources {
		if other.Kind != "filesystem" || other.ID == fs.ID || !strings.EqualFold(other.Identity.UUID, root.Volume.FSUUID) {
			continue
		}
		if !RootPointFilesystemKnown(s, other, root) {
			return false
		}
		count++
	}
	return count > 0
}

func RootPointFilesystemKnown(s inventory.Snapshot, fs inventory.Resource, root ownership.SandboxRoot) bool {
	if !fs.ReadOnly || fs.ReadState != inventory.Fresh || !fs.Identity.Reliable && fs.Identity.Reason != "DUPLICATE_UUID" || len(fs.Parents) != 1 || fs.Filesystem != "ext4" || !strings.EqualFold(fs.Identity.UUID, root.Volume.FSUUID) {
		return false
	}
	parent, ok := s.Resource(fs.Parents[0])
	if !ok || !fresh(s, "root-recovery") || !parent.Protected || !parent.ReadOnly || fs.CurrentPath != parent.CurrentPath || fs.Details["majorMinor"] == "" || fs.Details["majorMinor"] != parent.Details["majorMinor"] || parent.Details["rootRecoveryOrigin"] != root.Volume.UUID || parent.Details["rootRecoveryPoint"] == "" {
		return false
	}
	_, err := RecoverySnapshot(s, root.Pool, root.Volume, parent.Details["rootRecoveryPoint"], parent.Identity.UUID)
	return err == nil
}

func (n Native) OpenRootRecovery(ctx context.Context, root ownership.SandboxRoot, check func(context.Context) error, guard freeze.Native) (*RootRecoverySession, error) {
	if !lease.Held(ctx) || n.Reader == nil || check == nil {
		return nil, errors.New("ROOT_RECOVERY_HOST_LEASE_REQUIRED")
	}
	verify := func(ctx context.Context) error {
		actual, _, err := (ownership.SandboxStore{}).Load()
		if err != nil {
			return err
		}
		if actual == nil || !reflect.DeepEqual(*actual, root) {
			return errors.New("ROOT_RECOVERY_CONTROL_CHANGED")
		}
		if err = check(ctx); err != nil {
			return err
		}
		_, err = InspectRootRecovery(n.Reader.Snapshot(ctx, true), root)
		return err
	}
	if err := verify(ctx); err != nil {
		return nil, err
	}
	facts, err := InspectRootRecovery(n.Reader.Snapshot(ctx, true), root)
	if err != nil {
		return nil, err
	}
	// Reuse the existing protected-PV namespace, without exposing its session
	// or granting the generic volume owner access to the reserved root LV.
	ctx = context.WithValue(ctx, volumeNamespaceKey{}, &volumeNamespace{pool: root.Pool, volume: &root.Volume})
	bound, err := n.Open(ctx, facts.PV, verify)
	if err != nil {
		return nil, err
	}
	s, ok := bound.(*Session)
	if !ok {
		bound.Close()
		return nil, errors.New("ROOT_RECOVERY_NATIVE_SESSION_REQUIRED")
	}
	return &RootRecoverySession{session: s, root: root, guard: guard}, nil
}

func (r *RootRecoverySession) Close() { r.session.Close() }

// A root point stays an owner-managed read-only view. Reuse the same exact
// snapshot identity/activation commands; no writable mount is exposed here.
func (r *RootRecoverySession) WithReadOnlyPoint(ctx context.Context, id, uuid string, read func(*os.File, inventory.Resource) error) (result error) {
	if !lease.Held(ctx) || read == nil || uuid == "" {
		return errors.New("ROOT_RECOVERY_VIEW_CONTEXT_REQUIRED")
	}
	var document any
	raw, err := (statefile.Store{Path: ownership.RootRecoveryPath, Limit: 512 * 1024}).Load(&document)
	if err != nil {
		return err
	}
	claims, err := ownership.RootPointClaims(raw)
	if err != nil {
		return err
	}
	registered := false
	for _, claim := range claims {
		if claim.ID == id && claim.SnapshotUUID == uuid && claim.Pool == r.root.Pool && claim.Volume == r.root.Volume && (claim.State == "available" || claim.State == "unverified") {
			registered = true
		}
	}
	if !registered {
		return errors.New("ROOT_RECOVERY_VIEW_NOT_REGISTERED")
	}
	s, root := r.session, r.root
	point, err := s.ActivateRecoverySnapshot(ctx, root.Pool, root.Volume, id, uuid)
	if err != nil {
		return err
	}
	defer func() {
		result = errors.Join(result, s.DeactivateRecoverySnapshot(lease.ForCleanup(ctx), root.Pool, root.Volume, id, uuid))
	}()
	fd, err := unix.Open(point.CurrentPath, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	file := os.NewFile(uintptr(fd), point.CurrentPath)
	defer file.Close()
	if err = sourceGeometry(file, point); err != nil {
		return err
	}
	flag, err := unix.IoctlGetInt(fd, unix.BLKROGET)
	if err != nil || flag != 1 {
		return errors.New("ROOT_RECOVERY_VIEW_NOT_READ_ONLY")
	}
	return read(file, point)
}

func (r *RootRecoverySession) CreatePoint(ctx context.Context, id string) (inventory.Resource, error) {
	var empty inventory.Resource
	if !recoveryID.MatchString(id) {
		return empty, errors.New("RECOVERY_POINT_ID_INVALID")
	}
	s, root := r.session, r.root
	f, err := InspectRootRecovery(s.reader.Snapshot(ctx, true), root)
	if err != nil {
		return empty, err
	}
	if err = checkPoolPressure(f.Pool); err != nil {
		return empty, err
	}
	if _, err = RecoverySnapshot(s.reader.Snapshot(ctx, true), root.Pool, root.Volume, id, ""); !errors.Is(err, ErrRecoverySnapshotMissing) {
		return empty, errors.New("RECOVERY_SNAPSHOT_ALREADY_EXISTS")
	}
	admit := func(actual inventory.Resource) error {
		fresh, err := InspectRootRecovery(s.reader.Snapshot(ctx, true), root)
		if err != nil {
			return err
		}
		if actual.ID != fresh.Origin.ID || actual.Identity != fresh.Origin.Identity || actual.Revision != fresh.Origin.Revision {
			return errors.New("ROOT_RECOVERY_PIN_CHANGED")
		}
		return nil
	}
	err = s.withPinnedVolume(ctx, f.Origin, admit, func(_ *os.File, _ string) error {
		return lease.Run(ctx, "创建当前根卷的只读恢复点并核实解除", func() error {
			return r.guard.RootSnapshot(ctx, freeze.RootSnapshotRequest{SnapshotRequest: freeze.SnapshotRequest{Pool: root.Pool, Volume: root.Volume, PointID: id, PVPath: s.alias, Device: f.Filesystem.Details["majorMinor"]}, Root: root}, s.file, s.parent)
		})
	})
	if err != nil {
		return empty, err
	}
	return RecoverySnapshot(s.reader.Snapshot(ctx, true), root.Pool, root.Volume, id, "")
}
