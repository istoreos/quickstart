package sandboxapp

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/sandboxboot"
)

func (n Service) ReconcileCommit(ctx context.Context) error {
	r, _, err := n.Maintenances.Load()
	if err != nil || r == nil || r.Action != "commit" {
		return err
	}
	if err = n.RootRestores.CheckNoPending(); err != nil {
		return err
	}
	task, err := n.Tasks.Peek(r.TaskID)
	if err != nil {
		return err
	}
	if !sandboxboot.MatchesMaintenanceTask(task, *r) {
		return errors.New("ROOT_COMMIT_ORIGINAL_TASK_CHANGED")
	}
	// A later ordinary boot can never rewrite this certificate or replay effects.
	if task.State != execution.AwaitingReboot {
		return nil
	}
	_, err = n.Tasks.ReconcileReboot(ctx, task.ID, "root-sandbox-commit", func(ctx context.Context, plan execution.Plan) (execution.BootResult, error) {
		pending := execution.BootResult{}
		current, raw, err := n.Maintenances.Load()
		if err != nil {
			return pending, err
		}
		if current == nil || !sandboxboot.MatchesMaintenanceTask(execution.Task{ID: task.ID, Plan: plan}, *current) || current.Phase != "armed" && current.Phase != "done" && current.Phase != "failed" {
			return pending, errors.New("ROOT_COMMIT_INTENT_CHANGED")
		}
		root, _, err := n.Roots.Load()
		if err != nil {
			return pending, err
		}
		if root == nil || !sandboxboot.MaintenanceRootMatches(*current, *root) {
			return pending, errors.New("ROOT_COMMIT_ROOT_CHANGED")
		}
		actual, boot, err := n.maintenanceCurrent(n.Reader.Snapshot(ctx, true), *root)
		if err != nil {
			return pending, err
		}
		if boot == current.BeforeBootID {
			return execution.BootResult{State: "pending"}, nil
		}
		state, phase := "failed", "failed"
		if current.Commit.Phase == "prepared" && current.Commit.BootID == boot && actual.Kind == "managed-lv" && actual.ResourceID == "lv:"+root.Volume.UUID && actual.UUID == root.Volume.FSUUID {
			runtime, ok := n.Preparation.(commitRuntime)
			if !ok {
				return pending, errors.New("ROOT_COMMIT_UNAVAILABLE")
			}
			if _, err = n.maintenanceFacts(ctx, n.Reader.Snapshot(ctx, true), "exit", *root); err != nil {
				return pending, err
			}
			observed, err := runtime.InspectCommit(ctx, *root)
			if err != nil {
				return pending, err
			}
			if current.Commit.Progress.ResultBase == nil || !current.Commit.Progress.ResultBase.Compatible(observed.Base) || observed.Runtime != current.Commit.Binding.Runtime || observed.CurrentFstabSHA256 != current.Commit.Binding.CurrentFstabSHA256 {
				return pending, errors.New("ROOT_COMMIT_NEW_BASE_RUNTIME_OR_CONFIG_UNVERIFIED")
			}
			state, phase = "running", "done"
		} else if actual.Kind != "base" || actual.UUID != root.BaseUUID {
			if actual.Kind != "managed-lv" || actual.ResourceID != "lv:"+root.Volume.UUID || actual.UUID != root.Volume.FSUUID {
				return pending, errors.New("ROOT_COMMIT_ACTUAL_SOURCE_UNKNOWN")
			}
		}
		history, err := n.maintenancePointHistory(*root)
		if err != nil {
			return pending, err
		}
		if history != current.PointHistoryDigest {
			return pending, errors.New("ROOT_COMMIT_POINT_HISTORY_CHANGED")
		}
		if current.Phase == "armed" && phase == "failed" && current.Commit.Phase == "requested" {
			if actual.Kind != "base" || actual.UUID != root.BaseUUID {
				return pending, errors.New("ROOT_COMMIT_UNSTARTED_SOURCE_UNKNOWN")
			}
			current.Commit.Phase, current.Commit.BootID = "rejected", boot
			current.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
			raw, err = n.Maintenances.Save(*current, raw)
			if err != nil {
				return pending, err
			}
		}
		if current.Phase != "armed" {
			if current.Phase != phase || current.ObservedBootID != boot {
				return pending, errors.New("ROOT_COMMIT_RESULT_CHANGED")
			}
		} else {
			current.Phase, current.ObservedBootID, current.UpdatedAt = phase, boot, time.Now().UTC().Format(time.RFC3339Nano)
			if _, err = n.Maintenances.Save(*current, raw); err != nil {
				return pending, err
			}
		}
		result := MaintenanceResult{Action: "commit", BootID: boot, RootTaskID: root.TaskID, ResourceID: "lv:" + root.Volume.UUID, FSUUID: root.Volume.FSUUID, State: state}
		if current.Commit.BaseVerified() {
			result.BaseDigest = current.Commit.Progress.ResultBase.Digest
		}
		response, _ := json.Marshal(result)
		if phase == "failed" {
			reason := "基础写入未完整核实，可能已部分变化；保留原卷、恢复点与原任务，仅查询，不自动回写、清理或重启"
			if current.Commit.BaseVerified() {
				reason = "基础写入已核实，原沙箱清理或启动未完成；保留原卷与恢复点，仅查询原任务，不重复回写、清理或重启"
			}
			return execution.BootResult{State: "failed", Reason: reason, Response: response}, nil
		}
		return execution.BootResult{State: "succeeded", Response: response}, nil
	})
	return err
}
