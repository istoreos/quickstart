package recovery

import (
	"context"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"

	"github.com/istoreos/quickstart/backend/modules/storage/appmount"
	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/freeze"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"github.com/istoreos/quickstart/backend/modules/storage/lvm"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"github.com/istoreos/quickstart/backend/modules/storage/sandboxboot"
	"golang.org/x/sys/unix"
)

// Creation identity remains immutable. A separate intent binds only this
// deletion, so an unknown result can be inspected without replaying a command.
type RootPointDeletion struct {
	TaskID        string `json:"taskId"`
	State         string `json:"state"`
	RestoreTaskID string `json:"restoreTaskId,omitempty"`
}

func validRootDeletion(r SystemPoint) bool {
	if r.Deletion == nil {
		return true
	}
	id, err := hex.DecodeString(r.Deletion.TaskID)
	state := r.Deletion.State
	if r.Deletion.RestoreTaskID != "" && (r.Restoration == nil || r.Restoration.TaskID != r.Deletion.RestoreTaskID) {
		return false
	}
	return err == nil && len(id) == 32 && r.SnapshotUUID != "" && r.SnapshotUUID != r.Volume.UUID &&
		(state == "pending" || state == "unknown" || state == "done" || state == "retained") &&
		(state != "done" || r.Point.State == "deleted" && r.Deletion.RestoreTaskID == "" || r.Point.State == "used" && r.Deletion.RestoreTaskID != "")
}

// Absence is a fact only in a fresh, owner-verified inventory frame.
func observeRootPoint(s inventory.Snapshot, root ownership.SandboxRoot, id, uuid string) (inventory.Resource, error) {
	if _, err := lvm.InspectRootRecovery(s, root); err != nil {
		return inventory.Resource{}, err
	}
	return lvm.RecoverySnapshot(s, root.Pool, root.Volume, id, uuid)
}

func checkRootDeleteIntent(record SystemPoint, r freeze.RootDeleteRequest, task execution.Task) error {
	if record.Deletion == nil || record.Deletion.TaskID != r.TaskID || record.Deletion.State != "pending" || record.Point.State != "unverified" ||
		record.Point.ID != r.PointID || record.SnapshotUUID != r.SnapshotUUID || record.Root == nil || record.Root.TaskID != r.Root.TaskID || record.Pool != r.Pool || record.Volume != r.Volume ||
		record.FreezeState != "held" || record.FreezeMethod != "lvm" || record.FreezeBootID != r.Root.ObservedBootID || record.FreezeMount != "/ext_overlay" || record.FreezeDevice != r.Device ||
		task.ID != r.TaskID || task.State != "running" || !rootDeleteTaskMatches(task, record) {
		return errors.New("ROOT_DELETE_INTENT_CHANGED")
	}
	return nil
}

func CheckRootDeleteIntent(ctx context.Context, r freeze.RootDeleteRequest) error {
	if r.RestoreTaskID == "" {
		if err := sandboxboot.CheckNoPendingRootChange(); err != nil {
			return err
		}
	}

	if !lease.Held(ctx) {
		return errors.New("ROOT_RECOVERY_HOST_LEASE_REQUIRED")
	}
	n := NewRootSystemPoints(nil, freeze.Native{})
	st, _, err := n.load()
	if err != nil {
		return err
	}
	m := execution.New(nil, filepath.Join(sandboxboot.BaseControl, "tasks"))
	task, err := m.Peek(r.TaskID)
	if err != nil {
		return err
	}
	for _, record := range st.Records {
		if record.Point.ID == r.PointID {
			if r.RestoreTaskID != "" {
				return checkRootCleanupIntent(record, r, task)
			}
			return checkRootDeleteIntent(record, r, task)
		}
	}
	return errors.New("ROOT_DELETE_INTENT_MISSING")
}

func (n SystemPoints) deleteRootPoint(ctx context.Context, key string, source Source, d Draft, accepted func(string) error, st systemPointState) (any, error) {
	taskID := lease.TaskID(ctx)
	if key != "qs-point-"+taskID || len(taskID) != 64 {
		return nil, errors.New("ROOT_DELETE_TASK_REQUIRED")
	}
	return n.deleteRootPointOwned(ctx, source, d, accepted, st, taskID, "")
}
func (n SystemPoints) deleteRootPointOwned(ctx context.Context, source Source, d Draft, accepted func(string) error, st systemPointState, taskID, restoreTaskID string) (any, error) {
	for _, other := range st.Records {
		if freezePending(other.FreezeState) {
			return nil, errors.New("ROOT_RECOVERY_FREEZE_UNCONFIRMED")
		}
	}
	for _, record := range st.Records {
		if record.Point.ID != d.PointID || record.Point.SourceID != source.ID {
			continue
		}
		if record.Deletion != nil && record.Deletion.State != "retained" {
			return map[string]any{"point": record.Point}, errors.New("ROOT_DELETE_ALREADY_ACCEPTED: 仅核对原任务，不重新删除")
		}
		if record.Point.State != "available" && record.Point.State != "unverified" {
			return nil, errors.New("RECOVERY_POINT_UNAVAILABLE")
		}
		root, err := currentRoot()
		if err != nil {
			return nil, err
		}
		if record.Root == nil || record.Root.TaskID != root.TaskID || record.Pool != root.Pool || record.Volume != root.Volume {
			return nil, errors.New("ROOT_RECOVERY_OWNER_CHANGED")
		}
		var facts lvm.RecoveryFacts
		if restoreTaskID == "" {
			_, _, facts, err = n.rootOwned(ctx, source.ID)
		} else {
			if err = checkCleanupOwner(ctx, restoreTaskID, taskID, record.Point.ID); err != nil {
				return nil, err
			}
			_, _, facts, err = n.rootOwnedForRestore(ctx, source.ID)
		}
		if err != nil {
			return nil, err
		}
		if _, err = lvm.InspectRootPointDeletion(n.Reader.Snapshot(ctx, true), root, record.Point.ID, record.SnapshotUUID); err != nil {
			return nil, err
		}
		if err = n.hotplugReady(ctx); err != nil {
			return nil, err
		}
		if restoreTaskID == "" {
			err = n.root.guard.RootDeleteAvailable(ctx)
		} else {
			err = n.root.guard.RootCleanupAvailable(ctx)
		}
		if err != nil {
			return nil, err
		}
		check := func(ctx context.Context) error { _, err := sandboxboot.Observe(ctx, root); return err }
		session, err := (lvm.Native{Reader: n.Reader}).OpenRootRecovery(ctx, root, check, n.root.guard)
		if err != nil {
			return nil, err
		}
		defer session.Close()
		file, err := openFreezeMount(facts)
		if err != nil {
			return nil, err
		}
		defer file.Close()
		mount, err := appmount.Location(file)
		var stat unix.Stat_t
		if err != nil || mount.Target != "/ext_overlay" || unix.Fstat(int(file.Fd()), &stat) != nil {
			return nil, errors.New("ROOT_RECOVERY_MOUNT_CHANGED")
		}
		record.Deletion = &RootPointDeletion{TaskID: taskID, State: "pending", RestoreTaskID: restoreTaskID}
		record.Point.State = "unverified"
		record.FreezeState, record.FreezeMethod, record.FreezeBootID = "held", "lvm", bootID()
		record.FreezeMount, record.FreezeDevice, record.FreezeInode = mount.Target, mount.Device, stat.Ino
		if err = n.save(record); err != nil {
			return nil, err
		}
		if err = accepted(record.Point.ID); err != nil {
			return map[string]any{"point": record.Point}, err
		}
		var commandError error
		if restoreTaskID == "" {
			commandError = session.DeletePoint(ctx, record.Point.ID, record.SnapshotUUID, taskID)
		} else {
			commandError = session.CleanupUsedPoint(ctx, record.Point.ID, record.SnapshotUUID, taskID, restoreTaskID)
		}
		releaseError := freeze.ResumeRootOwned(ctx, record.FreezeDevice, root)
		record.FreezeState = "released"
		if releaseError != nil {
			record.FreezeState = "unconfirmed"
		}
		record.Deletion.State = "unknown"
		var observationError error
		if releaseError == nil {
			_, observationError = observeRootPoint(n.Reader.Snapshot(ctx, true), root, record.Point.ID, record.SnapshotUUID)
			if errors.Is(observationError, lvm.ErrRecoverySnapshotMissing) {
				record.Point.State, record.Deletion.State = "deleted", "done"
				if restoreTaskID != "" {
					record.Point.State = "used"
					record.Restoration.State = "done"
				}
				observationError = nil
			} else if observationError == nil && commandError == nil {
				observationError = errors.New("ROOT_DELETE_RESULT_UNKNOWN: 恢复点仍存在，请核对原任务")
			}
		}
		if restoreTaskID != "" && record.Deletion.State != "done" && releaseError == nil && observationError == nil {
			record.Deletion.State = "retained"
		}
		saveError := n.save(record)
		return map[string]any{"point": record.Point}, errors.Join(commandError, releaseError, observationError, saveError)
	}
	return nil, os.ErrNotExist
}
