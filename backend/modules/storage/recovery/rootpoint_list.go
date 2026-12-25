package recovery

import (
	"context"
	"errors"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/lvm"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"github.com/istoreos/quickstart/backend/modules/storage/sandboxboot"
)

func (n SystemPoints) rootPointList(ctx context.Context, source Source, records []SystemPoint) ([]Point, error) {
	if source.Kind != "root_overlay" {
		return nil, errors.New("ROOT_RECOVERY_SOURCE_SCOPE_INVALID")
	}
	if root, _, e := (ownership.SandboxStore{}).Load(); e == nil && root != nil && root.Phase == "exited" {
		return n.stoppedPointList(ctx, source, records)
	}
	root, ownerError := currentRoot()
	if rootFreezePending(records, source.ID) {
		return projectRootPoints(ctx, source.ID, records, root, inventory.Snapshot{}, errors.New("RECOVERY_FREEZE_UNCONFIRMED: 冻结结果待所属模块核对"), nil), nil
	}
	snapshot := n.Reader.Snapshot(ctx, true)
	registry, _, registryError := n.Ownership.Load()
	if ownerError == nil && source.ID != root.Volume.ID {
		ownerError = errors.New("ROOT_RECOVERY_SOURCE_CHANGED")
	}
	if ownerError == nil {
		ownerError = registryError
	}
	if ownerError == nil {
		_, _, ownerError = sandboxboot.Proof(snapshot, root, registry)
	}
	if ownerError == nil {
		_, ownerError = lvm.InspectRootRecovery(snapshot, root)
	}
	return projectRootPoints(ctx, source.ID, records, root, snapshot, ownerError, sandboxboot.SampleBase), nil
}

// One observed root, inventory and base identity serve the whole list. The
// projector preserves journal history, never adopts an unknown point or writes
// the store, and cannot upgrade consistency after worker loss.
func projectRootPoints(ctx context.Context, sourceID string, records []SystemPoint, root ownership.SandboxRoot, snapshot inventory.Snapshot, ownerError error, sample func(context.Context, ownership.SandboxRoot) (sandboxboot.BaseIdentity, error)) []Point {
	points := []Point{}
	var base sandboxboot.BaseIdentity
	var baseError error
	sampled := false
	for _, record := range records {
		if record.Point.SourceID != sourceID {
			continue
		}
		point := record.Point
		switch point.State {
		case "preparing":
			point.State, point.Reason = "unknown", "原任务未完成登记，请核对原恢复点；不会重新创建"
		case "unverified":
			point.Reason = "冻结保护未完整确认，一致性未知；请核对原恢复点"
		case "available":
			err := ownerError
			if err == nil && (record.Root == nil || record.Root.TaskID != root.TaskID || record.Pool != root.Pool || record.Volume != root.Volume) {
				err = errors.New("ROOT_RECOVERY_BINDING_CHANGED")
			}
			if err == nil && record.SnapshotUUID == "" {
				err = errors.New("ROOT_RECOVERY_SNAPSHOT_IDENTITY_MISSING")
			}
			if err == nil {
				var actual inventory.Resource
				actual, err = lvm.RecoverySnapshot(snapshot, record.Pool, record.Volume, point.ID, record.SnapshotUUID)
				if err == nil && (actual.Details["rootRecoveryPoint"] != point.ID || actual.Details["rootRecoveryOrigin"] != record.Volume.UUID || !actual.Protected) {
					err = errors.New("ROOT_RECOVERY_SNAPSHOT_OWNER_UNKNOWN")
				}
				if err == nil && len(actual.Mounts) > 0 {
					point.Reason = "恢复点正在读取，请等待只读租约释放"
				}
			}
			if err == nil && !sampled {
				base, baseError = sample(ctx, root)
				sampled = true
			}
			if err == nil {
				err = baseError
			}
			if err == nil && !record.Root.Base.Compatible(base) {
				err = errors.New("ROOT_RECOVERY_BASE_CHANGED: 基础层内容已变化，保留原恢复点")
			}
			if err != nil {
				point.State, point.Reason = "unknown", err.Error()
			}
			if err == nil && record.Runtime == nil {
				point.State, point.Reason = "unknown", rootRuntimeUnverified
			}

		}
		if record.Deletion != nil && (record.Deletion.State == "pending" || record.Deletion.State == "unknown") {
			point.State, point.Reason = "unverified", "ROOT_DELETE_RESULT_UNKNOWN: 删除结果待核对；不会重新删除"
		}
		// Used-but-not-yet-deleted points stay internally available/unverified
		// so older immutable boot inventories still qualify their readonly UUID.
		// The product view exposes the verified use, never another restore.
		if record.Restoration != nil {
			point.State = "used"
			if record.Restoration.State != "done" {
				point.Reason = "系统已恢复，所选恢复点清理未完成"
			}
		}
		points = append(points, point)
	}
	return points
}
