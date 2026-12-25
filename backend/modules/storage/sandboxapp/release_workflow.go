package sandboxapp

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"github.com/istoreos/quickstart/backend/modules/storage/sandboxboot"
)

func (n Service) releaseFacts(ctx context.Context, s inventory.Snapshot, p maintenanceParameters, missing bool) (string, error) {
	if p.Action != "release" || p.Root.Validate() != nil || p.Root.Phase != "exited" || p.ExitTaskID == "" {
		return "", errors.New("SANDBOX_RELEASE_SCOPE_INVALID")
	}
	if err := n.RootRestores.CheckNoPending(); err != nil {
		return "", err
	}
	root, raw, err := n.Roots.Load()
	if err != nil {
		return "", err
	}
	if root == nil && !missing || root != nil && (*root != p.Root || digest(raw) != p.ControlDigest) {
		return "", errors.New("SANDBOX_RELEASE_CONTROL_CHANGED")
	}
	previous, err := n.peekMaintenanceOriginal(p.ExitTaskID)
	if err != nil {
		return "", err
	}
	var previousPlan maintenanceParameters
	var previousResult MaintenanceResult
	if previous.State != "succeeded" || previous.Plan.Request.Action != "root-sandbox-exit" || json.Unmarshal(previous.Plan.Request.Parameters, &previousPlan) != nil || previousPlan.Action != "exit" || !sandboxboot.MaintenanceRootMatches(sandboxboot.MaintenanceIntent{Root: previousPlan.Root}, p.Root) || json.Unmarshal(previous.Response, &previousResult) != nil || previousResult != (MaintenanceResult{Action: "exit", BootID: p.Root.ObservedBootID, RootTaskID: p.Root.TaskID, ResourceID: "lv:" + p.Root.Volume.UUID, FSUUID: p.Root.Volume.FSUUID, State: "stopped"}) {
		return "", errors.New("SANDBOX_RELEASE_ORIGINAL_EXIT_CHANGED")
	}
	history, err := n.releasePointsGone(s, p.Root)
	if err != nil {
		return "", err
	}
	if history != p.PointHistoryDigest {
		return "", errors.New("SANDBOX_RELEASE_POINTS_CHANGED")
	}
	_, registry, err := n.Ownership.Load()
	if err != nil || digest(registry) != p.RegistryDigest {
		return "", errors.New("SANDBOX_RELEASE_REGISTRY_CHANGED")
	}
	boot, err := n.maintenanceFacts(ctx, s, "reenter", p.Root)
	if err != nil {
		return "", err
	}
	if !missing && boot != p.BeforeBootID {
		return "", errors.New("SANDBOX_RELEASE_BOOT_CHANGED")
	}
	runtime, ok := n.Preparation.(releaseRuntime)
	if !ok {
		return "", errors.New("SANDBOX_RELEASE_RUNTIME_UNAVAILABLE")
	}
	startup, err := runtime.CheckRelease(ctx, p.Root)
	if err != nil {
		return "", err
	}
	if startup != p.StartupDigest {
		return "", errors.New("SANDBOX_RELEASE_STARTUP_CHANGED")
	}
	return boot, nil
}

func (w maintenanceWork) release(ctx context.Context) (MaintenanceResult, error) {
	n, p := w.service, w.parameters
	var empty MaintenanceResult
	r, intentRaw, err := n.Maintenances.Load()
	if err != nil {
		return empty, err
	}
	if r == nil || r.TaskID != lease.TaskID(ctx) || r.Action != "release" || r.Root != p.Root || r.BeforeBootID != p.BeforeBootID || r.PointHistoryDigest != p.PointHistoryDigest || r.Phase != "requested" {
		return empty, errors.New("SANDBOX_RELEASE_INTENT_CHANGED")
	}
	if _, err = n.releaseFacts(ctx, n.Reader.Snapshot(ctx, true), p, false); err != nil {
		return empty, err
	}
	root, raw, err := n.Roots.Load()
	if err != nil || root == nil {
		return empty, errors.New("SANDBOX_RELEASE_CONTROL_MISSING")
	}
	err = lease.Run(ctx, "解除已核实的启动关联；保留原EXT4与文件", func() error {
		return n.Roots.RemoveExited(p.Root, raw)
	})
	if err != nil {
		return empty, err
	}
	r.Phase, r.UpdatedAt = "armed", time.Now().UTC().Format(time.RFC3339Nano)
	if _, err = n.Maintenances.Save(*r, intentRaw); err != nil {
		return empty, err
	}
	return n.finishRelease(ctx, p, r.TaskID)
}

func (n Service) finishRelease(ctx context.Context, p maintenanceParameters, taskID string) (MaintenanceResult, error) {
	var empty MaintenanceResult
	r, raw, err := n.Maintenances.Load()
	if err != nil {
		return empty, err
	}
	if r == nil || r.TaskID != taskID || r.Action != "release" || r.Root != p.Root || r.BeforeBootID != p.BeforeBootID || r.PointHistoryDigest != p.PointHistoryDigest || r.Phase != "requested" && r.Phase != "armed" && r.Phase != "done" {
		return empty, errors.New("SANDBOX_RELEASE_INTENT_CHANGED")
	}
	root, _, err := n.Roots.Load()
	if err != nil {
		return empty, err
	}
	if root != nil {
		return empty, errors.New("SANDBOX_RELEASE_CONTROL_STILL_PRESENT")
	}
	boot, err := n.releaseFacts(ctx, n.Reader.Snapshot(ctx, true), p, true)
	if err != nil {
		return empty, err
	}
	if r.Phase != "done" {
		// This is only an observation after the fixed control has already gone.
		// Never remove a remaining control, recreate one, or replay any step here.
		if r.Phase == "requested" {
			r.Phase, r.UpdatedAt = "armed", time.Now().UTC().Format(time.RFC3339Nano)
			if raw, err = n.Maintenances.Save(*r, raw); err != nil {
				return empty, err
			}
		}
		r.Phase, r.ObservedBootID, r.UpdatedAt = "done", boot, time.Now().UTC().Format(time.RFC3339Nano)
		if _, err = n.Maintenances.Save(*r, raw); err != nil {
			return empty, err
		}
	}
	return MaintenanceResult{Action: "release", BootID: r.ObservedBootID, RootTaskID: p.Root.TaskID, ResourceID: "lv:" + p.Root.Volume.UUID, FSUUID: p.Root.Volume.FSUUID, State: "off"}, nil
}

func (n Service) ReconcileRelease(ctx context.Context) error {
	r, _, err := n.Maintenances.Load()
	if err != nil || r == nil || r.Action != "release" {
		return err
	}
	task, err := n.Tasks.Peek(r.TaskID)
	if err != nil {
		return err
	}
	if !sandboxboot.MatchesMaintenanceTask(task, *r) {
		return errors.New("SANDBOX_RELEASE_ORIGINAL_TASK_CHANGED")
	}
	if task.State == "failed" || task.State == "succeeded" {
		return nil
	}
	observed, err := n.Tasks.ReconcileObserved(ctx, r.TaskID, "root-sandbox-release", func(ctx context.Context, plan execution.Plan) (json.RawMessage, bool, error) {
		var p maintenanceParameters
		if json.Unmarshal(plan.Request.Parameters, &p) != nil || !reflect.DeepEqual(p.Root, r.Root) || p.Action != "release" {
			return nil, false, errors.New("SANDBOX_RELEASE_ORIGINAL_PLAN_CHANGED")
		}
		root, _, err := n.Roots.Load()
		if err != nil {
			return nil, false, err
		}
		if root != nil {
			return nil, false, nil
		}
		result, err := n.finishRelease(ctx, p, r.TaskID)
		if err != nil {
			return nil, false, err
		}
		raw, err := json.Marshal(result)
		return raw, true, err
	})
	if err == nil && (observed.State == "queued" || observed.State == "running") {
		// Acquiring the host lease proved the old worker is gone. A remaining
		// control is incomplete, so record interruption without removing it.
		_, err = n.Tasks.Reconcile(ctx, r.TaskID, false, true)
	}
	return err
}
