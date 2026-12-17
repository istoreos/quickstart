package sandboxapp

import (
	"errors"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/lvm"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
)

func (n Service) resumeFormatAllowed(s inventory.Snapshot, f lvm.RecoveryFacts, root ownership.SandboxRoot) (bool, error) {
	if !fresh(s, "blocks", "mounts", "applications", "lvm", "system-ownership", "system-volumes") {
		return false, errors.New("SANDBOX_RESUME_FACTS_UNKNOWN")
	}
	if err := initializationScope(f, root); err != nil {
		return false, err
	}
	if err := lvm.CheckPoolWrite(f.Pool); err != nil {
		return false, err
	}
	if f.Origin.Capacity.BlockBytes == nil || *f.Origin.Capacity.BlockBytes != root.Volume.ReservationBytes {
		return false, errors.New("SANDBOX_RESUME_SIZE_CHANGED")
	}
	for _, mount := range f.Filesystem.Mounts {
		if mount != prepareMount {
			return false, errors.New("SANDBOX_OTHER_MOUNT")
		}
	}
	task, err := n.Tasks.Peek(root.TaskID)
	if err != nil {
		return false, err
	}
	if err = acceptedRoot(task.Plan, root); err != nil {
		return false, err
	}
	if task.State == execution.AwaitingReboot {
		return false, errors.New("SANDBOX_REBOOT_RECONCILIATION_REQUIRED")
	}
	if task.State == "succeeded" {
		// The original enable remains a historical success. Only a later
		// observed base boot permits a new attempt, and its filesystem must
		// still be present: missing bytes never authorize reformatting.
		if root.Phase != "boot-failed" || !bootID.MatchString(root.ObservedBootID) || root.ObservedBootID == root.BeforeBootID || f.Filesystem.ID == "" {
			return false, errors.New("SANDBOX_REBOOT_RECONCILIATION_REQUIRED")
		}
		return false, nil
	}
	if f.Filesystem.ID != "" {
		return false, nil
	}
	if root.Phase != "initializing" || f.Origin.Filesystem != "" {
		return false, errors.New("SANDBOX_PREVIOUS_FILESYSTEM_MISSING")
	}
	for _, step := range task.Steps {
		if step.Name == "格式化新建卷为EXT4" && step.State != "not-run" {
			return false, errors.New("SANDBOX_FORMAT_OUTCOME_UNKNOWN: 原格式化命令可能已执行，文件系统尚未核实；保留卷，不重复格式化")
		}
	}
	return true, nil
}
