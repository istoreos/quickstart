package recovery

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"github.com/istoreos/quickstart/backend/modules/storage/sandboxboot"
)

const rootInterruptedPoints = "ROOT_RESTORE_PENDING: 恢复中断，保留原卷与恢复点，仅核对原任务；当前恢复资格未核实"

// Read only external journals, not the partially restored filesystem. A fresh
// journal view does not prove snapshot presence, consistency or write eligibility.
// The ordinary currentRoot/guard checks remain mandatory for every mutation.
func (n SystemPoints) interruptedRootPointStatus(ctx context.Context, roots ownership.SandboxStore, restores sandboxboot.RestoreStore, tasks *execution.Manager) (*Status, error) {
	intent, _, err := restores.Load()
	if err != nil || intent == nil || intent.Phase != "interrupted" {
		return nil, err
	}
	root, _, err := roots.Load()
	if err != nil {
		return nil, err
	}
	if root == nil || !sandboxboot.RestoreRootMatches(*intent, *root) {
		return nil, errors.New("ROOT_RECOVERY_INTERRUPTED_OWNER_CHANGED")
	}
	task, err := tasks.Peek(intent.TaskID)
	if err != nil {
		return nil, err
	}
	var result RootRestoreResult
	if task.State != "failed" || !sandboxboot.MatchesRestoreBinding(task, *intent) || json.Unmarshal(task.Response, &result) != nil || result.PointID != intent.PointID || result.RestoreState != "interrupted" || result.CleanupState != "not-started" {
		return nil, errors.New("ROOT_RECOVERY_INTERRUPTED_TASK_UNKNOWN")
	}
	st, raw, err := n.load()
	if err != nil {
		return nil, err
	}
	if raw == nil {
		return nil, errors.New("ROOT_RECOVERY_INTERRUPTED_HISTORY_MISSING")
	}
	if _, err := restorePointRecord(st, *intent); err != nil {
		return nil, err
	}
	return retainedRootPointStatus(ctx, *root, st.Records, rootInterruptedPoints)
}

func retainedRootPointStatus(ctx context.Context, root ownership.SandboxRoot, records []SystemPoint, reason string) (*Status, error) {
	for _, record := range records {
		if record.Point.SourceID == root.Volume.ID && (record.Root == nil || record.Root.TaskID != root.TaskID || record.Pool != root.Pool || record.Volume != root.Volume) {
			return nil, errors.New("ROOT_RECOVERY_INTERRUPTED_HISTORY_CHANGED")
		}
	}
	source := rootPointSource(root)
	source.Reason = reason
	for _, action := range []string{"create", "delete", "restore", "cleanup", "clone", "inspect", "backup"} {
		source.BlockedActions[action] = reason
	}
	points := projectRootPoints(ctx, source.ID, records, root, inventory.Snapshot{}, errors.New(reason), nil)
	return &Status{Sources: []Source{source}, Points: points, Retention: retention}, nil
}

func (n SystemPoints) maintenanceRootPointStatus(ctx context.Context, roots ownership.SandboxStore, maintenances sandboxboot.MaintenanceStore, tasks *execution.Manager) (*Status, error) {
	r, _, err := maintenances.Load()
	if err != nil || r == nil {
		return nil, err
	}
	if r.Action == "release" {
		return n.releasedRootPointStatus(ctx, roots, *r, tasks)
	}
	root, _, err := roots.Load()
	if err != nil {
		return nil, err
	}
	if root == nil || !sandboxboot.MaintenanceRootMatches(*r, *root) {
		return nil, errors.New("ROOT_RECOVERY_MAINTENANCE_OWNER_CHANGED")
	}
	task, err := tasks.Peek(r.TaskID)
	if err != nil {
		return nil, err
	}
	if !sandboxboot.MatchesMaintenanceTask(task, *r) {
		return nil, errors.New("ROOT_RECOVERY_MAINTENANCE_TASK_CHANGED")
	}
	completed := r.Action == "reenter" || r.Action == "reset" && sandboxboot.ResetTaskCompleted(task, *r) || r.Action == "commit" && sandboxboot.CommitTaskCompleted(task, *r)
	if r.Phase == "done" && task.State == "succeeded" && completed && root.Phase == "active" && root.ObservedBootID == bootID() {
		return nil, nil
	}
	st, raw, err := n.load()
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(raw)
	if hex.EncodeToString(sum[:]) != r.PointHistoryDigest {
		return nil, errors.New("ROOT_RECOVERY_MAINTENANCE_HISTORY_CHANGED")
	}
	return retainedRootPointStatus(ctx, *root, st.Records, "SANDBOX_MAINTENANCE_PENDING: 原卷与恢复点保留；退出或维护期间不可使用恢复点，仅核对原任务")
}

func (n SystemPoints) releasedRootPointStatus(ctx context.Context, roots ownership.SandboxStore, r sandboxboot.MaintenanceIntent, tasks *execution.Manager) (*Status, error) {
	task, err := tasks.Peek(r.TaskID)
	if err != nil {
		return nil, err
	}
	if !sandboxboot.MatchesMaintenanceTask(task, r) {
		return nil, errors.New("ROOT_RECOVERY_RELEASE_TASK_CHANGED")
	}
	root, _, err := roots.Load()
	if err != nil {
		return nil, err
	}
	rawIntent, _ := json.Marshal(r)
	rawTask, _ := json.Marshal(task)
	complete, err := ownership.MaintenanceReleaseCompleted(rawIntent, rawTask)
	if err != nil {
		return nil, err
	}
	if complete {
		if root == nil {
			status := emptyRootPointStatus()
			return &status, nil
		}
		if root.TaskID != r.Root.TaskID {
			return nil, nil
		}
	}
	st, raw, err := n.load()
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(raw)
	if hex.EncodeToString(sum[:]) != r.PointHistoryDigest {
		return nil, errors.New("ROOT_RECOVERY_RELEASE_HISTORY_CHANGED")
	}
	return retainedRootPointStatus(ctx, r.Root, st.Records, "SANDBOX_RELEASE_PENDING: 原EXT4和点历史保留，仅核对原解除任务")
}
