package lvm

import (
	"context"
	"errors"
	"os"

	"github.com/istoreos/quickstart/backend/modules/storage/freeze"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
)

// This admission never authorizes deleting the origin. Both parent and guard
// independently prove the exact registered, read-only point and its consumers.
func InspectRootPointDeletion(s inventory.Snapshot, root ownership.SandboxRoot, id, uuid string) (inventory.Resource, error) {
	if !lvmUUID.MatchString(uuid) || uuid == root.Volume.UUID {
		return inventory.Resource{}, errors.New("ROOT_DELETE_SNAPSHOT_UUID_REQUIRED")
	}
	facts, err := InspectRootRecovery(s, root)
	if err != nil {
		return inventory.Resource{}, err
	}
	if err = checkPoolDeletion(facts.Pool); err != nil {
		return inventory.Resource{}, err
	}
	return inspectRootPointDeletion(s, root, id, uuid)
}

func inspectRootPointDeletion(s inventory.Snapshot, root ownership.SandboxRoot, id, uuid string) (inventory.Resource, error) {
	point, err := RecoverySnapshot(s, root.Pool, root.Volume, id, uuid)
	if err != nil {
		return point, err
	}
	if !point.Protected || point.Details["rootRecoveryPoint"] != id || point.Details["rootRecoveryOrigin"] != root.Volume.UUID {
		return point, errors.New("ROOT_DELETE_POINT_OWNER_UNKNOWN")
	}
	if len(point.Mounts) > 0 || len(point.Consumers) > 0 {
		return point, errors.New("RECOVERY_SNAPSHOT_BUSY")
	}
	for _, resource := range s.Resources {
		for _, parent := range resource.Parents {
			if parent != point.ID {
				continue
			}
			if len(resource.Mounts) > 0 {
				return point, errors.New("RECOVERY_SNAPSHOT_BUSY")
			}
			for _, consumer := range resource.Consumers {
				if consumer.ID != "signature" {
					return point, errors.New("RECOVERY_SNAPSHOT_BUSY")
				}
			}
		}
	}
	return point, nil
}

func (r *RootRecoverySession) DeletePoint(ctx context.Context, id, uuid, taskID string) error {
	if !lease.Held(ctx) || taskID == "" || taskID != lease.TaskID(ctx) {
		return errors.New("ROOT_DELETE_TASK_REQUIRED")
	}
	return r.deleteOwnedPoint(ctx, id, uuid, taskID, "")
}
func (r *RootRecoverySession) CleanupUsedPoint(ctx context.Context, id, uuid, taskID, restoreTaskID string) error {
	if !lease.Held(ctx) || taskID == "" || restoreTaskID == "" {
		return errors.New("ROOT_CLEANUP_TASK_REQUIRED")
	}
	return r.deleteOwnedPoint(ctx, id, uuid, taskID, restoreTaskID)
}
func (r *RootRecoverySession) deleteOwnedPoint(ctx context.Context, id, uuid, taskID, restoreTaskID string) error {

	s, root := r.session, r.root
	facts, err := InspectRootRecovery(s.reader.Snapshot(ctx, true), root)
	if err != nil {
		return err
	}
	admit := func(actual inventory.Resource) error {
		fresh, err := InspectRootRecovery(s.reader.Snapshot(ctx, true), root)
		if err != nil {
			return err
		}
		if actual.ID != fresh.Origin.ID || actual.Identity != fresh.Origin.Identity || actual.Revision != fresh.Origin.Revision {
			return errors.New("ROOT_RECOVERY_PIN_CHANGED")
		}
		_, err = InspectRootPointDeletion(s.reader.Snapshot(ctx, true), root, id, uuid)
		return err
	}
	return s.withPinnedVolume(ctx, facts.Origin, admit, func(_ *os.File, _ string) error {
		return lease.Run(ctx, "删除已登记的根只读恢复点并核实解除", func() error {
			return r.guard.RootDelete(ctx, freeze.RootDeleteRequest{RootSnapshotRequest: freeze.RootSnapshotRequest{SnapshotRequest: freeze.SnapshotRequest{Pool: root.Pool, Volume: root.Volume, PointID: id, PVPath: s.alias, Device: facts.Filesystem.Details["majorMinor"]}, Root: root}, SnapshotUUID: uuid, TaskID: taskID, RestoreTaskID: restoreTaskID}, s.file, s.parent)
		})
	})
}
