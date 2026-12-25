package sandboxapp

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
)

type releaseRuntime interface {
	CheckRelease(context.Context, ownership.SandboxRoot) (string, error)
}

func (n Service) releasePointHistory() ([]ownership.RootPointClaim, string, error) {
	var value any
	raw, err := n.pointHistoryStore().Load(&value)
	if err != nil {
		return nil, "", err
	}
	if raw == nil {
		return []ownership.RootPointClaim{}, digest(nil), nil
	}
	claims, err := ownership.RootPointClaims(raw)
	return claims, digest(raw), err
}

func (n Service) releasePointsGone(s inventory.Snapshot, root ownership.SandboxRoot) (string, error) {
	claims, history, err := n.releasePointHistory()
	if err != nil {
		return "", err
	}
	if !fresh(s, "root-recovery", "lvm") {
		return "", errors.New("SANDBOX_RELEASE_POINTS_UNKNOWN")
	}
	for _, c := range claims {
		if c.Volume.ID != root.Volume.ID {
			continue
		}
		if c.RootTaskID != root.TaskID || c.Volume != root.Volume || c.Pool != root.Pool {
			return "", errors.New("SANDBOX_RELEASE_POINT_OWNER_CHANGED")
		}
		if c.State != "deleted" && c.State != "used" || c.DeletionState != "done" || c.DeletionTaskID == "" {
			return "", errors.New("SANDBOX_RELEASE_POINTS_RETAINED: 请先删除仍保留的恢复点并核对原任务")
		}
		task, err := n.peekMaintenanceOriginal(c.DeletionTaskID)
		if err != nil {
			return "", err
		}
		if !releasePointTaskKnown(task, root, c) {
			return "", errors.New("SANDBOX_RELEASE_POINT_TASK_UNKNOWN: 先核对原删除或清理任务")
		}
		for _, r := range s.Resources {
			if r.Kind == "lv" && r.Details["vgUUID"] == root.Pool.VGUUID && (r.Identity.UUID == c.SnapshotUUID || r.Name == "qs_point_"+c.ID) {
				return "", errors.New("SANDBOX_RELEASE_SNAPSHOT_STILL_PRESENT")
			}
		}
	}
	for _, r := range s.Resources {
		if r.Kind == "lv" && r.Details["vgUUID"] == root.Pool.VGUUID && r.Details["origin"] == root.Volume.Name {
			return "", errors.New("SANDBOX_RELEASE_UNREGISTERED_SNAPSHOT: 原卷仍有快照引用，不能解除")
		}
	}
	return history, nil
}

func releasePointTaskKnown(task execution.Task, root ownership.SandboxRoot, c ownership.RootPointClaim) bool {
	var p struct {
		RootTaskID       string
		RootSnapshotUUID string
		Draft            struct{ Owner, Action, SourceID, PointID string }
		Source           struct{ Owner, Kind, ID, ResourceID string }
	}
	if task.ID != c.DeletionTaskID || task.State != "succeeded" && task.State != "failed" || json.Unmarshal(task.Plan.Request.Parameters, &p) != nil || p.RootTaskID != root.TaskID || p.Draft.Owner != "system" || p.Draft.SourceID != root.Volume.ID || p.Draft.PointID != c.ID || p.Source.Owner != "system" || p.Source.Kind != "root_overlay" || p.Source.ID != root.Volume.ID || p.Source.ResourceID != "lv:"+root.Volume.UUID || len(task.Plan.Request.Targets) != 1 || task.Plan.Request.Targets[0].ID != p.Source.ResourceID || task.Plan.Request.Targets[0].Mode != "maintain" {
		return false
	}
	// An explicit cleanup belongs to a used point; ordinary deletion belongs
	// to a deleted point. Failed tasks require an actual completed-point result.
	if c.State == "used" {
		restored := task.Plan.Request.Action == "recovery-restore" && p.Draft.Action == "restore"
		cleaned := task.Plan.Request.Action == "recovery-cleanup" && p.Draft.Action == "cleanup"
		if !restored && !cleaned || p.RootSnapshotUUID != c.SnapshotUUID {
			return false
		}
		var response struct{ PointID, CleanupState, RestoreState string }
		return json.Unmarshal(task.Response, &response) == nil && response.PointID == c.ID && response.CleanupState == "done" && (!restored || response.RestoreState == "verified")
	}
	if task.Plan.Request.Action != "recovery-delete" || p.Draft.Action != "delete" || p.RootSnapshotUUID != "" && p.RootSnapshotUUID != c.SnapshotUUID {
		return false
	}
	var response struct {
		Point struct{ ID, SourceID, Owner, Scope, State string }
	}
	return json.Unmarshal(task.Response, &response) == nil && response.Point.ID == c.ID && response.Point.SourceID == root.Volume.ID && response.Point.Owner == "system" && response.Point.Scope == "root_overlay" && response.Point.State == "deleted"
}

func (n Service) compileRelease(ctx context.Context, s inventory.Snapshot, d MaintenanceDraft) (maintenanceParameters, error) {
	var p maintenanceParameters
	if n.Tasks == nil || d.Action != "release" {
		return p, errors.New("SANDBOX_RELEASE_UNAVAILABLE")
	}
	if err := n.RootRestores.CheckNoPending(); err != nil {
		return p, err
	}
	if err := n.Maintenances.CheckNoPending(); err != nil {
		return p, err
	}
	root, control, err := n.Roots.Load()
	if err != nil {
		return p, err
	}
	if root == nil || root.Phase != "exited" || d.ResourceID != "lv:"+root.Volume.UUID {
		return p, errors.New("SANDBOX_RELEASE_STOPPED_ROOT_REQUIRED")
	}
	if err = n.maintenancePointReadiness(*root); err != nil {
		return p, err
	}
	history, err := n.releasePointsGone(s, *root)
	if err != nil {
		return p, err
	}
	qualified, exitID, err := n.StoppedRoot(ctx)
	if err != nil {
		return p, err
	}
	if qualified != *root {
		return p, errors.New("SANDBOX_RELEASE_CONTROL_CHANGED")
	}
	boot, err := n.maintenanceFacts(ctx, s, "reenter", *root)
	if err != nil {
		return p, err
	}
	runtime, ok := n.Preparation.(releaseRuntime)
	if !ok {
		return p, errors.New("SANDBOX_RELEASE_RUNTIME_UNAVAILABLE")
	}
	startup, err := runtime.CheckRelease(ctx, *root)
	if err != nil {
		return p, err
	}
	_, registry, err := n.Ownership.Load()
	if err != nil {
		return p, err
	}
	_, intent, err := n.Maintenances.Load()
	if err != nil {
		return p, err
	}
	if len(startup) != 64 || strings.Trim(startup, "0123456789abcdef") != "" {
		return p, errors.New("SANDBOX_RELEASE_STARTUP_UNKNOWN")
	}
	return maintenanceParameters{Action: "release", Root: *root, BeforeBootID: boot, ControlDigest: digest(control), RegistryDigest: digest(registry), MaintenanceDigest: digest(intent), PointHistoryDigest: history, ExitTaskID: exitID, StartupDigest: startup}, nil
}
