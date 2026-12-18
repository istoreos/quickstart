package sandboxapp

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"github.com/istoreos/quickstart/backend/modules/storage/sandboxboot"
)

func acceptedRoot(plan execution.Plan, root ownership.SandboxRoot) error {
	var p Parameters
	if plan.Request.Action != "root-sandbox-enable" || json.Unmarshal(plan.Request.Parameters, &p) != nil || p.Pool != root.Pool || p.Volume != root.Volume || p.BeforeBootID != root.BeforeBootID || p.BaseUUID != root.BaseUUID || p.FirmwareID != root.FirmwareID {
		return errors.New("SANDBOX_ACCEPTED_INTENT_CHANGED")
	}
	return nil
}
func observedRoot(root ownership.SandboxRoot, o sandboxboot.Observation) error {
	if !bootID.MatchString(o.BootID) || o.BootID == root.BeforeBootID || o.LVUUID != root.Volume.UUID || o.VGUUID != root.Pool.VGUUID || o.FSUUID != root.Volume.FSUUID || o.Root.Upper != "/ext_overlay/upper" || o.Root.Work != "/ext_overlay/work" || o.Root.MountPoint != "/ext_overlay" || o.Root.Filesystem != "ext4" {
		return errors.New("SANDBOX_BOOT_NOT_VERIFIED")
	}
	return nil
}

// Reconcile is called by the owning startup worker, never by the GET status
// route. Unknown facts retain waiting; a new known base root is explicit failure.
func (n Service) Reconcile(ctx context.Context) error {
	if n.Tasks == nil {
		return nil
	}
	maintenance, _, maintenanceError := n.Maintenances.Load()
	if maintenanceError != nil {
		return maintenanceError
	}
	if maintenance != nil && maintenance.Action == "commit" {
		return n.ReconcileCommit(ctx)
	}
	if maintenance != nil && maintenance.Action == "reset" {
		return n.ReconcileReset(ctx)
	}
	if maintenance != nil && maintenance.Action == "release" {
		if err := n.ReconcileRelease(ctx); err != nil {
			return err
		}
		if err := n.Maintenances.CheckNoPending(); err != nil {
			return err
		}
		// A completed release is historical. A later independent sandbox still
		// receives its ordinary initialization/boot reconciliation below.
		maintenance = nil
	}
	if maintenance != nil && maintenance.Phase != "done" {
		return n.ReconcileMaintenance(ctx)
	}
	if maintenance != nil {
		task, err := n.Tasks.Peek(maintenance.TaskID)
		if err != nil {
			return err
		}
		if task.State == execution.AwaitingReboot {
			return n.ReconcileMaintenance(ctx)
		}
		if err = n.Maintenances.CheckNoPending(); err != nil {
			return err
		}
	}
	// A restore owns this boot. Never rewrite the historical enable result
	// or offer its resume path for a possibly partially restored root.
	if err := n.RootRestores.CheckNoPending(); err != nil {
		return err
	}
	root, _, err := n.Roots.Load()
	if err != nil || root == nil {
		return err
	}
	task, err := n.Tasks.Peek(root.TaskID)
	if err != nil {
		return err
	}
	if task.State == "succeeded" {
		return n.reconcileLaterBoot(ctx, *root)
	}
	if task.State != execution.AwaitingReboot {
		return nil
	}
	if err = acceptedRoot(task.Plan, *root); err != nil {
		return err
	}
	_, currentBoot, err := n.current(n.Reader.Snapshot(ctx, true))
	if err != nil {
		return err
	}
	if currentBoot == root.BeforeBootID {
		return nil
	}
	activation, ok := n.Preparation.(Activation)
	if !ok {
		return errors.New("SANDBOX_ACTIVATION_NOT_CONNECTED")
	}
	_, err = n.Tasks.ReconcileReboot(ctx, root.TaskID, "root-sandbox-enable", func(ctx context.Context, plan execution.Plan) (execution.BootResult, error) {
		current, raw, err := n.Roots.Load()
		if err != nil {
			return execution.BootResult{}, err
		}
		if current == nil || current.TaskID != root.TaskID {
			return execution.BootResult{}, errors.New("SANDBOX_INTENT_CHANGED")
		}
		if err = acceptedRoot(plan, *current); err != nil {
			return execution.BootResult{}, err
		}
		actual, boot, err := n.current(n.Reader.Snapshot(ctx, true))
		if err != nil {
			return execution.BootResult{}, err
		}
		if boot == current.BeforeBootID {
			return execution.BootResult{State: "pending"}, nil
		}
		if actual.Kind == "base" && actual.UUID == current.BaseUUID {
			current.Phase = "boot-failed"
			current.ObservedBootID = boot
			current.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
			if _, err = n.Roots.Save(*current, raw); err != nil {
				return execution.BootResult{}, err
			}
			return execution.BootResult{State: "failed", Reason: "重启后实际根仍在基础系统，沙箱未启用；保留卷和已完成阶段，不自动回滚"}, nil
		}
		observation, err := activation.Observe(ctx, *current)
		if err != nil {
			return execution.BootResult{}, err
		}
		if err = observedRoot(*current, observation); err != nil {
			return execution.BootResult{}, err
		}
		if observation.BootID != boot {
			return execution.BootResult{}, errors.New("SANDBOX_BOOT_CHANGED_DURING_READBACK")
		}
		current.Phase = "active"
		current.ObservedBootID = boot
		current.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
		if _, err = n.Roots.Save(*current, raw); err != nil {
			return execution.BootResult{}, err
		}
		response, err := json.Marshal(observation)
		return execution.BootResult{State: "succeeded", Response: response}, err
	})
	return err
}
