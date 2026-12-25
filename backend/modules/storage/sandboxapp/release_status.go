package sandboxapp

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/lvm"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"github.com/istoreos/quickstart/backend/modules/storage/sandboxboot"
)

func (n Service) releaseMaintenanceView(status *Status, r sandboxboot.MaintenanceIntent, task execution.Task, raw []byte) *sandboxboot.MaintenanceIntent {
	var p maintenanceParameters
	if json.Unmarshal(task.Plan.Request.Parameters, &p) != nil || p.Action != "release" {
		return &r
	}
	status.Maintenance.ExitTaskID = p.ExitTaskID
	root, _, err := n.Roots.Load()
	if err != nil {
		return &r
	}
	taskRaw, _ := json.Marshal(task)
	complete, completionError := ownership.MaintenanceReleaseCompleted(raw, taskRaw)
	if complete && completionError == nil && root != nil && root.TaskID != r.Root.TaskID {
		status.Maintenance, status.Association = nil, nil
		return nil
	}
	original, err := n.peekMaintenanceOriginal(r.Root.TaskID)
	if err != nil || original.State != "succeeded" || acceptedRoot(original.Plan, r.Root) != nil {
		return &r
	}
	status.Maintenance.verified = true
	status.Association.Phase, status.Association.TaskState = "exited", original.State
	if complete && completionError == nil && root == nil {
		status.Association = nil
	}
	return &r
}

func (n Service) releaseStatus(status *Status, r sandboxboot.MaintenanceIntent) bool {
	if !status.Maintenance.verified || r.Phase != "done" || status.Maintenance.TaskState != "succeeded" || status.Association != nil {
		status.State = "unknown"
		status.Reason = "SANDBOX_RELEASE_PENDING: 保留原解除任务与EXT4文件，仅核对实际结果，不重复解除"
		status.EnableReason, status.ResumeReason, status.PointReason, status.MaintenanceReason = status.Reason, status.Reason, status.Reason, status.Reason
		return true
	}
	// The completed release is a history record, not the current root. Continue
	// ordinary base/EXT4/new-candidate observation without restoring its claim.
	return false
}

func (n Service) releaseAvailability(ctx context.Context, s inventory.Snapshot, root ownership.SandboxRoot) error {
	if err := n.RootRestores.CheckNoPending(); err != nil {
		return err
	}
	if err := n.Maintenances.CheckNoPending(); err != nil {
		return err
	}
	if root.Phase != "exited" {
		return errors.New("SANDBOX_RELEASE_STOPPED_ROOT_REQUIRED")
	}
	if _, err := n.releasePointsGone(s, root); err != nil {
		return err
	}
	if _, err := lvm.InspectStoppedRoot(s, root); err != nil {
		return err
	}
	runtime, ok := n.Preparation.(releaseRuntime)
	if !ok {
		return errors.New("SANDBOX_RELEASE_RUNTIME_UNAVAILABLE")
	}
	_, err := runtime.CheckRelease(ctx, root)
	return err
}
