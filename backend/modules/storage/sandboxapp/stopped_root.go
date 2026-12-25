package sandboxapp

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"github.com/istoreos/quickstart/backend/modules/storage/sandboxboot"
)

// StoppedRoot grants no command. The root owner proves the completed exit,
// stable original owner, actual base boot, retained filesystem and no mounts or
// other consumers. Recovery may then use its separate exact-point admission.
func (n Service) StoppedRoot(ctx context.Context) (ownership.SandboxRoot, string, error) {
	var empty ownership.SandboxRoot
	if n.Reader == nil || n.Tasks == nil {
		return empty, "", errors.New("SANDBOX_STOPPED_OWNER_UNAVAILABLE")
	}
	if err := n.RootRestores.CheckNoPending(); err != nil {
		return empty, "", err
	}
	if err := n.Maintenances.CheckNoPending(); err != nil {
		return empty, "", err
	}
	root, _, err := n.Roots.Load()
	if err != nil {
		return empty, "", err
	}
	r, _, err := n.Maintenances.Load()
	if err != nil {
		return empty, "", err
	}
	if root == nil || root.Phase != "exited" || r == nil || r.Action != "exit" || r.Phase != "done" || !sandboxboot.MaintenanceRootMatches(*r, *root) || root.ObservedBootID != r.ObservedBootID {
		return empty, "", errors.New("SANDBOX_STOPPED_EXIT_NOT_VERIFIED")
	}
	task, err := n.peekMaintenanceOriginal(r.TaskID)
	if err != nil {
		return empty, "", err
	}
	var result MaintenanceResult
	if task.State != "succeeded" || !sandboxboot.MatchesMaintenanceTask(task, *r) || json.Unmarshal(task.Response, &result) != nil || result != (MaintenanceResult{Action: "exit", BootID: r.ObservedBootID, RootTaskID: root.TaskID, ResourceID: "lv:" + root.Volume.UUID, FSUUID: root.Volume.FSUUID, State: "stopped"}) {
		return empty, "", errors.New("SANDBOX_STOPPED_ORIGINAL_EXIT_CHANGED")
	}
	boot, err := n.maintenanceFacts(ctx, n.Reader.Snapshot(ctx, true), "reenter", *root)
	if err != nil {
		return empty, "", err
	}
	if boot == root.BeforeBootID || boot == r.BeforeBootID {
		return empty, "", errors.New("SANDBOX_STOPPED_ACTUAL_BASE_BOOT_REQUIRED")
	}
	return *root, r.TaskID, nil
}
