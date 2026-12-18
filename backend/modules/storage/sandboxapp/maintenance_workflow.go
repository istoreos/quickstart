package sandboxapp

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"github.com/istoreos/quickstart/backend/modules/storage/sandboxboot"
)

type maintenanceWork struct {
	service    Service
	parameters maintenanceParameters
}

func (w maintenanceWork) intent(ctx context.Context) error {
	n, p := w.service, w.parameters
	if err := n.maintenancePointReadiness(p.Root); err != nil {
		return err
	}
	fresh, err := n.compileMaintenance(ctx, n.Reader.Snapshot(ctx, true), MaintenanceDraft{Action: p.Action, ResourceID: "lv:" + p.Root.Volume.UUID})
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(fresh, p) {
		return errors.New("SANDBOX_MAINTENANCE_PLAN_CHANGED")
	}
	return lease.Run(ctx, "保存独立维护意图，保留原沙箱归属", func() error {
		_, raw, err := n.Maintenances.Load()
		if err != nil {
			return err
		}
		if digest(raw) != p.MaintenanceDigest {
			return errors.New("SANDBOX_MAINTENANCE_STATE_CHANGED")
		}
		r := sandboxboot.MaintenanceIntent{Version: 1, TaskID: lease.TaskID(ctx), Action: p.Action, Root: p.Root, BeforeBootID: p.BeforeBootID, PointHistoryDigest: p.PointHistoryDigest, Phase: "requested", UpdatedAt: time.Now().UTC().Format(time.RFC3339Nano)}
		if p.Action == "reset" {
			if p.Reset == nil {
				return errors.New("SANDBOX_RESET_BINDING_REQUIRED")
			}
			r.Reset = &sandboxboot.RootResetState{Binding: *p.Reset, Phase: "requested"}
		}
		if p.Action == "commit" {
			if p.Commit == nil {
				return errors.New("ROOT_COMMIT_BINDING_REQUIRED")
			}
			r.Commit = &sandboxboot.RootCommitState{Binding: *p.Commit, Phase: "requested"}
		}
		_, err = n.Maintenances.Save(r, raw)
		return err
	})
}
func (w maintenanceWork) arm(ctx context.Context) error {
	n, p := w.service, w.parameters
	pointHistory, err := n.maintenancePointHistory(p.Root)
	if err != nil {
		return err
	}
	if pointHistory != p.PointHistoryDigest {
		return errors.New("SANDBOX_MAINTENANCE_POINTS_CHANGED")
	}
	if err := n.RootRestores.CheckNoPending(); err != nil {
		return err
	}
	r, intentRaw, err := n.Maintenances.Load()
	if err != nil {
		return err
	}
	if r == nil || r.TaskID != lease.TaskID(ctx) || r.Root != p.Root || r.Action != p.Action || r.BeforeBootID != p.BeforeBootID || r.PointHistoryDigest != p.PointHistoryDigest || r.Phase != "requested" {
		return errors.New("SANDBOX_MAINTENANCE_INTENT_CHANGED")
	}
	root, raw, err := n.Roots.Load()
	if err != nil {
		return err
	}
	if root == nil || *root != p.Root || digest(raw) != p.ControlDigest {
		return errors.New("SANDBOX_MAINTENANCE_ROOT_CHANGED")
	}
	_, registryRaw, err := n.Ownership.Load()
	if err != nil {
		return err
	}
	if digest(registryRaw) != p.RegistryDigest {
		return errors.New("SANDBOX_MAINTENANCE_REGISTRY_CHANGED")
	}
	action := p.Action
	if action == "reset" || action == "commit" {
		action = "exit"
	}
	snapshot := n.Reader.Snapshot(ctx, true)
	boot, err := n.maintenanceFacts(ctx, snapshot, action, *root)
	if err != nil {
		return err
	}
	if boot != p.BeforeBootID {
		return errors.New("SANDBOX_MAINTENANCE_BOOT_CHANGED")
	}
	if p.Action == "reset" {
		runtime, ok := n.Preparation.(resetRuntime)
		if !ok || p.Reset == nil {
			return errors.New("SANDBOX_RESET_UNAVAILABLE")
		}
		binding, e := runtime.InspectReset(ctx, *root)
		if e != nil {
			return e
		}
		if binding != *p.Reset {
			return errors.New("SANDBOX_RESET_BASE_OR_RUNTIME_CHANGED")
		}
		if err = n.resetHeadroom(snapshot, *root); err != nil {
			return err
		}
	}
	if p.Action == "commit" {
		runtime, ok := n.Preparation.(commitRuntime)
		if !ok || p.Commit == nil || r.Commit == nil || r.Commit.Binding != *p.Commit {
			return errors.New("ROOT_COMMIT_UNAVAILABLE")
		}
		binding, e := runtime.InspectCommit(ctx, *root)
		if e != nil {
			return e
		}
		if binding != *p.Commit {
			return errors.New("ROOT_COMMIT_BASE_RUNTIME_OR_CONFIG_CHANGED")
		}
		if err = n.resetHeadroom(snapshot, *root); err != nil {
			return err
		}
	}
	return lease.Run(ctx, "保存下一启动选择；不改原卷或恢复点", func() error {
		updated := time.Now().UTC().Format(time.RFC3339Nano)
		if p.Action != "reset" && p.Action != "commit" {
			root.Phase = "exited"
			if p.Action == "reenter" {
				root.Phase = "active"
			}
			root.UpdatedAt = updated
			if _, err = n.Roots.Save(*root, raw); err != nil {
				return err
			}
		}
		// If this second persistence fails, the original task stops here. Never
		// infer reboot acceptance, roll back the control, or replay this stage.
		r.Phase = "armed"
		r.UpdatedAt = updated
		_, err = n.Maintenances.Save(*r, intentRaw)
		return err
	})
}
func (n Service) ApplyMaintenance(ctx context.Context, plan execution.Plan, key, confirmation string, acknowledged, allowed bool) (execution.Task, error) {
	var empty execution.Task
	if !allowed {
		return empty, errors.New("PERMISSION_DENIED")
	}
	var p maintenanceParameters
	if n.Tasks == nil || json.Unmarshal(plan.Request.Parameters, &p) != nil || maintenanceConfirmation(p.Action) == "" || plan.Request.Action != "root-sandbox-"+p.Action || p.Root.Validate() != nil || !bootID.MatchString(p.BeforeBootID) || len(plan.Request.Targets) != 1 || plan.Request.Targets[0].ID != "lv:"+p.Root.Volume.UUID || plan.Request.Targets[0].Mode != "maintain" || plan.Request.RootSandboxClaim != nil || len(plan.Request.MountBindings) != 0 {
		return empty, errors.New("SANDBOX_MAINTENANCE_PLAN_INVALID")
	}
	if !acknowledged || confirmation != maintenanceConfirmation(p.Action) {
		return empty, errors.New("CONFIRMATION_REQUIRED")
	}
	if p.Action == "reset" && (p.Reset == nil || !p.Reset.Valid(p.Root)) || p.Action != "reset" && p.Reset != nil {
		return empty, errors.New("SANDBOX_RESET_BINDING_INVALID")
	}
	if p.Action == "commit" && (p.Commit == nil || !p.Commit.Valid(p.Root)) || p.Action != "commit" && p.Commit != nil {
		return empty, errors.New("ROOT_COMMIT_BINDING_INVALID")
	}
	runtime, ok := n.Preparation.(maintenanceRuntime)
	if !ok {
		return empty, errors.New("SANDBOX_MAINTENANCE_UNAVAILABLE")
	}
	if _, err := n.Tasks.LookupKey(key); err == nil {
		return n.Tasks.Submit(ctx, plan, key, allowed, []execution.Step{{Name: "返回原维护任务", Run: func(context.Context) error { return nil }}})
	} else if !os.IsNotExist(err) {
		return empty, err
	}
	if p.Action == "reset" && !p.Reset.MountConfig.Valid() {
		return empty, errors.New("ROOT_RESET_MOUNT_CONFIG_PLAN_REQUIRED")
	}
	w := maintenanceWork{service: n, parameters: p}
	if p.Action == "release" {
		var result MaintenanceResult
		steps := []execution.Step{{Name: "核对原根并保存独立解除任务", Run: w.intent}, {Name: "核实解除启动关联及保留原文件结果", Run: func(ctx context.Context) error {
			var err error
			result, err = w.release(ctx)
			return err
		}, Response: func() json.RawMessage {
			if result.Action == "" {
				return nil
			}
			raw, _ := json.Marshal(result)
			return raw
		}}}
		return n.Tasks.Submit(ctx, plan, key, allowed, steps)
	}
	steps := []execution.Step{{Name: "核对原根并保存独立维护任务", Run: w.intent}, {Name: "核实下一启动选择并等待新启动结果", Run: w.arm, Reboot: runtime.Reboot}}
	return n.Tasks.Submit(ctx, plan, key, allowed, steps)
}
