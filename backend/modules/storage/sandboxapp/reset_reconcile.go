package sandboxapp

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/sandboxboot"
)

func (n Service) ReconcileReset(ctx context.Context) error {
	r, _, err := n.Maintenances.Load()
	if err != nil || r == nil || r.Action != "reset" {
		return err
	}
	task, err := n.Tasks.Peek(r.TaskID)
	if err != nil {
		return err
	}
	if !sandboxboot.MatchesMaintenanceTask(task, *r) {
		return errors.New("ROOT_RESET_ORIGINAL_TASK_CHANGED")
	}
	// A terminal result remains immutable. In particular, do not turn a later
	// base fallback into a new enable owner/resume and invalidate retained points.
	if task.State != execution.AwaitingReboot {
		return nil
	}
	_, err = n.Tasks.ReconcileReboot(ctx, task.ID, "root-sandbox-reset", func(ctx context.Context, plan execution.Plan) (execution.BootResult, error) {
		current, raw, err := n.Maintenances.Load()
		if err != nil {
			return execution.BootResult{}, err
		}
		if current == nil || !sandboxboot.MatchesMaintenanceTask(execution.Task{ID: task.ID, Plan: plan}, *current) || current.Phase != "armed" && current.Phase != "done" && current.Phase != "failed" {
			return execution.BootResult{}, errors.New("ROOT_RESET_INTENT_CHANGED")
		}
		root, _, err := n.Roots.Load()
		if err != nil {
			return execution.BootResult{}, err
		}
		if root == nil || !sandboxboot.MaintenanceRootMatches(*current, *root) {
			return execution.BootResult{}, errors.New("ROOT_RESET_ROOT_CHANGED")
		}
		actual, boot, err := n.maintenanceCurrent(n.Reader.Snapshot(ctx, true), *root)
		if err != nil {
			return execution.BootResult{}, err
		}
		if boot == current.BeforeBootID {
			return execution.BootResult{State: "pending"}, nil
		}
		state, phase := "failed", "failed"
		if current.Reset != nil && current.Reset.Phase == "prepared" && current.Reset.BootID == boot && actual.Kind == "managed-lv" && actual.ResourceID == "lv:"+root.Volume.UUID && actual.UUID == root.Volume.FSUUID {
			runtime, ok := n.Preparation.(resetRuntime)
			if !ok {
				return execution.BootResult{}, errors.New("SANDBOX_RESET_UNAVAILABLE")
			}
			if err = runtime.CheckReset(ctx, *root); err != nil {
				return execution.BootResult{}, err
			}
			if _, err = n.maintenanceFacts(ctx, n.Reader.Snapshot(ctx, true), "exit", *root); err != nil {
				return execution.BootResult{}, err
			}
			state, phase = "running", "done"
		} else if actual.Kind != "base" && actual.Kind != "managed-lv" {
			return execution.BootResult{}, errors.New("ROOT_RESET_ACTUAL_SOURCE_UNKNOWN")
		}
		history, err := n.maintenancePointHistory(*root)
		if err != nil {
			return execution.BootResult{}, err
		}
		if history != current.PointHistoryDigest {
			return execution.BootResult{}, errors.New("ROOT_RESET_POINT_HISTORY_CHANGED")
		}
		if current.Phase == "armed" && phase == "failed" && current.Reset != nil && current.Reset.Phase == "requested" {
			// A new verified base boot may have rejected Prepare before its
			// effect owner existed (for example an immutable audit failure).
			// The required durable writing record is absent: acknowledge only
			// this unstarted request, without touching or activating its root.
			if actual.Kind != "base" || actual.UUID != root.BaseUUID {
				return execution.BootResult{}, errors.New("ROOT_RESET_UNSTARTED_SOURCE_UNKNOWN")
			}
			current.Reset.Phase, current.Reset.BootID = "rejected", boot
			current.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
			raw, err = n.Maintenances.Save(*current, raw)
			if err != nil {
				return execution.BootResult{}, err
			}
		}
		if current.Phase != "armed" {
			if current.Phase != phase || current.ObservedBootID != boot {
				return execution.BootResult{}, errors.New("ROOT_RESET_RESULT_CHANGED")
			}
		} else {
			current.Phase, current.ObservedBootID, current.UpdatedAt = phase, boot, time.Now().UTC().Format(time.RFC3339Nano)
			if _, err = n.Maintenances.Save(*current, raw); err != nil {
				return execution.BootResult{}, err
			}
		}
		response, _ := json.Marshal(MaintenanceResult{Action: "reset", BootID: boot, RootTaskID: root.TaskID, ResourceID: "lv:" + root.Volume.UUID, FSUUID: root.Volume.FSUUID, State: state})
		if phase == "failed" {
			return execution.BootResult{State: "failed", Reason: "新启动未核实重置结果；保留原卷与恢复点，仅核对原任务，不自动重复清理或重启", Response: response}, nil
		}
		return execution.BootResult{State: "succeeded", Response: response}, nil
	})
	return err
}
