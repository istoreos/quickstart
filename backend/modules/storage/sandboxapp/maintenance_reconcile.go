package sandboxapp

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/sandboxboot"
)

type MaintenanceResult struct {
	Action     string `json:"action"`
	BootID     string `json:"bootId"`
	RootTaskID string `json:"rootTaskId"`
	ResourceID string `json:"resourceId"`
	FSUUID     string `json:"fsUuid"`
	State      string `json:"state"`
	BaseDigest string `json:"baseDigest,omitempty"`
}

func (n Service) ReconcileMaintenance(ctx context.Context) error {
	if err := n.RootRestores.CheckNoPending(); err != nil {
		return err
	}
	intent, _, err := n.Maintenances.Load()
	if err != nil || intent == nil {
		return err
	}
	if intent.Action == "commit" {
		return n.ReconcileCommit(ctx)
	}
	task, err := n.Tasks.Peek(intent.TaskID)
	if err != nil {
		return err
	}
	if !sandboxboot.MatchesMaintenanceTask(task, *intent) {
		return errors.New("SANDBOX_MAINTENANCE_ORIGINAL_TASK_CHANGED")
	}
	if task.State != execution.AwaitingReboot {
		return nil
	}
	_, err = n.Tasks.ReconcileReboot(ctx, task.ID, "root-sandbox-"+intent.Action, func(ctx context.Context, plan execution.Plan) (execution.BootResult, error) {
		r, raw, err := n.Maintenances.Load()
		if err != nil {
			return execution.BootResult{}, err
		}
		if r == nil || r.TaskID != intent.TaskID || !sandboxboot.MatchesMaintenanceTask(execution.Task{ID: task.ID, Plan: plan}, *r) || r.Phase != "armed" && r.Phase != "done" && r.Phase != "failed" {
			return execution.BootResult{}, errors.New("SANDBOX_MAINTENANCE_REBOOT_INTENT_CHANGED")
		}
		root, rootRaw, err := n.Roots.Load()
		if err != nil {
			return execution.BootResult{}, err
		}
		if root == nil || !sandboxboot.MaintenanceRootMatches(*r, *root) {
			return execution.BootResult{}, errors.New("SANDBOX_MAINTENANCE_ROOT_CHANGED")
		}
		pointHistory, err := n.maintenancePointHistory(*root)
		if err != nil {
			return execution.BootResult{}, err
		}
		if pointHistory != r.PointHistoryDigest {
			return execution.BootResult{}, errors.New("SANDBOX_MAINTENANCE_POINTS_CHANGED")
		}
		current, boot, err := n.maintenanceCurrent(n.Reader.Snapshot(ctx, true), *root)
		if err != nil {
			return execution.BootResult{}, err
		}
		if boot == r.BeforeBootID {
			return execution.BootResult{State: "pending"}, nil
		}
		state, phase := "failed", "failed"
		if r.Action == "exit" && current.Kind == "base" && current.UUID == root.BaseUUID {
			// Reuse the stopped admission to prove the original LV/FS and absence
			// of every mount/other consumer before acknowledging an exit.
			if _, err = n.maintenanceFacts(ctx, n.Reader.Snapshot(ctx, true), "reenter", *root); err != nil {
				return execution.BootResult{}, err
			}
			state, phase = "stopped", "done"
		} else if r.Action == "reenter" && current.Kind == "managed-lv" && current.ResourceID == "lv:"+root.Volume.UUID {
			if _, err = n.maintenanceFacts(ctx, n.Reader.Snapshot(ctx, true), "exit", *root); err != nil {
				return execution.BootResult{}, err
			}
			state, phase = "running", "done"
		} else if current.Kind != "base" && current.Kind != "managed-lv" {
			return execution.BootResult{}, errors.New("SANDBOX_MAINTENANCE_ACTUAL_ROOT_UNKNOWN")
		}
		if r.Phase != "armed" {
			if r.Phase != phase || r.ObservedBootID != boot {
				return execution.BootResult{}, errors.New("SANDBOX_MAINTENANCE_RESULT_CHANGED")
			}
		} else {
			if r.Action == "exit" && phase == "done" {
				root.ObservedBootID = boot
				root.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
				if _, err = n.Roots.Save(*root, rootRaw); err != nil {
					return execution.BootResult{}, err
				}
			}
			r.Phase, r.ObservedBootID, r.UpdatedAt = phase, boot, time.Now().UTC().Format(time.RFC3339Nano)
			if _, err = n.Maintenances.Save(*r, raw); err != nil {
				return execution.BootResult{}, err
			}
		}
		result, _ := json.Marshal(MaintenanceResult{Action: r.Action, BootID: boot, RootTaskID: root.TaskID, ResourceID: "lv:" + root.Volume.UUID, FSUUID: root.Volume.FSUUID, State: state})
		if phase == "failed" {
			return execution.BootResult{State: "failed", Reason: "新启动未完成预期切换；保留原卷与恢复点，仅核对原维护任务，不自动重试", Response: result}, nil
		}
		return execution.BootResult{State: "succeeded", Response: result}, nil
	})
	return err
}
