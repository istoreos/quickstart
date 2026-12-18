package recovery

import (
	"context"
	"errors"
	"os"
	"reflect"

	"github.com/istoreos/quickstart/backend/modules/storage/appmount"
	"github.com/istoreos/quickstart/backend/modules/storage/freeze"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"github.com/istoreos/quickstart/backend/modules/storage/lvm"
	"golang.org/x/sys/unix"
)

func freezePending(state string) bool {
	return state == "starting" || state == "held" || state == "unconfirmed"
}
func validFreezeRecord(r SystemPoint) bool {
	if r.FreezeMethod != "" && r.FreezeMethod != "lvm" {
		return false
	}
	if r.FreezeState == "" {
		return r.Point.Scope == "offline_ext4"
	}
	switch r.FreezeState {
	case "starting", "held", "unconfirmed", "released", "rejected", "recovered", "released-unconfirmed", "boot-recovered":
	default:
		return false
	}
	return (r.Point.Scope == "filesystem_ext4" || r.Point.Scope == "root_overlay") && r.FreezeBootID != "" && appmount.Clean(r.FreezeMount) && r.FreezeDevice != "" && r.FreezeInode != 0
}
func openFreezeMount(facts lvm.RecoveryFacts) (*os.File, error) {
	for _, path := range facts.Filesystem.Mounts {
		file, e := appmount.Open(path, false)
		if e != nil {
			continue
		}
		mount, _, e := appmount.Probe(file)
		if e == nil && mount.Target == path && mount.Root == "/" && mount.Device == facts.Filesystem.Details["majorMinor"] {
			return file, nil
		}
		file.Close()
	}
	return nil, errors.New("RECOVERY_FREEZE_MOUNT_UNKNOWN: 未找到所选卷已核实的可写 EXT4 根挂载")
}
func (n SystemPoints) createFrozen(ctx context.Context, session *lvm.Session, record *SystemPoint) (inventory.Resource, error) {
	var actual inventory.Resource
	facts, e := lvm.InspectRecovery(n.Reader.Snapshot(ctx, true), record.Pool, record.Volume)
	if e != nil {
		return actual, e
	}
	file, e := openFreezeMount(facts)
	if e != nil {
		return actual, e
	}
	defer file.Close()
	mount, e := appmount.Location(file)
	if e != nil {
		return actual, e
	}
	var stat unix.Stat_t
	if e = unix.Fstat(int(file.Fd()), &stat); e != nil {
		return actual, e
	}
	record.Point.Scope = "filesystem_ext4"
	record.Point.Consistency = "filesystem"
	record.FreezeState = "starting"
	record.FreezeBootID = bootID()
	record.FreezeMount = mount.Target
	record.FreezeDevice = mount.Device
	record.FreezeInode = stat.Ino
	if e = n.save(*record); e != nil {
		return actual, e
	}
	record.FreezeMethod = "lvm"
	record.FreezeState = "held"
	if e = n.save(*record); e != nil {
		return actual, e
	}
	// LVM performs the freeze itself. Its independent guard waits/reaps the
	// command and resumes the exact origin before it releases the host lock.
	actual, commandError := session.CreateOnlineRecoverySnapshot(ctx, record.Pool, record.Volume, record.Point.ID)
	releaseError := freeze.ResumeOwned(record.FreezeDevice, record.Pool, record.Volume)
	record.FreezeState = "released"
	if releaseError != nil {
		record.FreezeState = "unconfirmed"
	}
	if commandError != nil || releaseError != nil {
		record.Point.Consistency = "unknown"
	}
	if actual.Identity.UUID != "" {
		record.SnapshotUUID = actual.Identity.UUID
		if record.Point.Consistency == "unknown" {
			record.Point.State = "unverified"
		}
	}
	return actual, errors.Join(commandError, releaseError, n.save(*record))
}
func (n SystemPoints) thawOrphan(ctx context.Context, record *SystemPoint) error {
	if !lease.Held(ctx) {
		return errors.New("RECOVERY_SYSTEM_HOST_LEASE_REQUIRED")
	}
	if !freezePending(record.FreezeState) {
		return nil
	}
	if record.FreezeBootID != bootID() {
		record.FreezeState = "boot-recovered"
	} else if record.FreezeMethod == "lvm" {
		// A suspended device may prevent filesystem probes from completing.
		// Check durable owner equality and the kernel DM UUID before resuming;
		// do not require reading the frozen filesystem to authorize its thaw.
		registry, _, e := n.Ownership.Load()
		if e != nil {
			return e
		}
		poolFound, volumeFound := false, false
		for _, pool := range registry.Pools {
			poolFound = poolFound || reflect.DeepEqual(pool, record.Pool)
		}
		for _, volume := range registry.Volumes {
			volumeFound = volumeFound || reflect.DeepEqual(volume, record.Volume)
		}
		if !poolFound || !volumeFound {
			return errors.New("RECOVERY_FREEZE_OWNER_CHANGED")
		}
		if n.root != nil {
			root, err := currentRoot()
			if err != nil {
				return err
			}
			if record.Root == nil || root.TaskID != record.Root.TaskID || root.Pool != record.Pool || root.Volume != record.Volume {
				return errors.New("ROOT_RECOVERY_FREEZE_OWNER_CHANGED")
			}
			e = freeze.ResumeRootOwned(ctx, record.FreezeDevice, root)
		} else {
			e = freeze.ResumeOwned(record.FreezeDevice, record.Pool, record.Volume)
		}
		if e != nil {
			return e
		}
		record.FreezeState = "recovered"
	} else {
		_, facts, e := n.record(ctx, record.Point.SourceID, record.Point.ID)
		if e != nil {
			return e
		}
		file, e := appmount.Open(record.FreezeMount, false)
		if e != nil {
			return e
		}
		defer file.Close()
		mount, e := appmount.Location(file)
		if e != nil {
			return e
		}
		var stat unix.Stat_t
		if e = unix.Fstat(int(file.Fd()), &stat); e != nil {
			return e
		}
		if stat.Ino != record.FreezeInode || mount.Root != "/" || mount.Device != record.FreezeDevice || mount.Device != facts.Filesystem.Details["majorMinor"] {
			return errors.New("RECOVERY_FREEZE_MOUNT_CHANGED")
		}
		if e = freeze.Thaw(file); e != nil && !errors.Is(e, unix.EINVAL) {
			return e
		}
		record.FreezeState = "recovered"
	}
	if record.Deletion == nil {
		record.Point.Consistency = "unknown"
	} else {
		record.Deletion.State = "unknown"
	}
	if record.Point.State == "available" {
		record.Point.State = "unverified"
	}
	return n.save(*record)
}
func (n SystemPoints) ThawOrphans(ctx context.Context) error {
	st, _, e := n.load()
	if e != nil {
		return e
	}
	var failures []error
	for _, record := range st.Records {
		if freezePending(record.FreezeState) {
			if e = n.thawOrphan(ctx, &record); e != nil {
				failures = append(failures, e)
			}
		}
	}
	return errors.Join(failures...)
}
