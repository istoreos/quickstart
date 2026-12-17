package sandboxapp

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"github.com/istoreos/quickstart/backend/modules/storage/sandboxboot"
)

// Activation stays internal to the owning workflow. HTTP and generic storage
// callers cannot choose a mount path, filesystem UUID, command or reboot phase.
type Activation interface {
	Preparation
	Initialize(context.Context, ownership.SandboxRoot, bool, func(context.Context) error) error
	Reboot(context.Context) error
	Observe(context.Context, ownership.SandboxRoot) (sandboxboot.Observation, error)
}
type startWork struct {
	service    Service
	parameters Parameters
	root       *ownership.SandboxRoot
}

func (w *startWork) check(ctx context.Context) error {
	p, n := w.parameters, w.service
	if err := n.RootRestores.CheckNoPending(); err != nil {
		return err
	}
	if err := n.Maintenances.CheckNoPending(); err != nil {
		return err
	}
	current, boot, err := n.current(n.Reader.Snapshot(ctx, true))
	if err != nil {
		return err
	}
	if current.Kind != "base" || boot != p.BeforeBootID || current.UUID != p.BaseUUID {
		return errors.New("SANDBOX_CURRENT_ROOT_CHANGED")
	}
	_, raw, err := n.Ownership.Load()
	if err != nil {
		return err
	}
	if digest(raw) != p.RegistryDigest {
		return errors.New("SANDBOX_OWNERSHIP_CHANGED")
	}
	root, raw, err := n.Roots.Load()
	if err != nil {
		return err
	}
	if w.root == nil {
		validExisting := p.Kind == "resume" && root != nil && root.TaskID == p.PreviousTaskID && root.Pool == p.Pool && root.Volume == p.Volume
		if digest(raw) != p.ControlDigest || (p.Kind == "enable" && root != nil) || (p.Kind == "resume" && !validExisting) {
			return errors.New("SANDBOX_INTENT_CHANGED")
		}
	} else {
		if root == nil || root.TaskID != lease.TaskID(ctx) || root.TaskID != w.root.TaskID || root.Pool != p.Pool || root.Volume != p.Volume || root.BeforeBootID != p.BeforeBootID || root.BaseUUID != p.BaseUUID || root.FirmwareID != p.FirmwareID {
			return errors.New("SANDBOX_INTENT_CHANGED")
		}
		if root.Phase != "initializing" && root.Phase != "prepared" && root.Phase != "boot-requested" {
			return errors.New("SANDBOX_INTENT_PHASE_CHANGED")
		}
	}
	s := n.Reader.Snapshot(ctx, true)
	source, ok := s.Resource(p.SourceID)
	if !ok || source.ReadState != inventory.Fresh || source.CurrentPath != p.SourcePath || source.Revision != p.SourceRevision || source.Protected || source.ReadOnly {
		return errors.New("SANDBOX_SOURCE_CHANGED")
	}
	base, ok := s.Resource(current.ResourceID)
	if !ok {
		return errors.New("SANDBOX_BASE_UNKNOWN")
	}
	firmware, err := n.Preparation.Check(ctx, source, base)
	if err != nil {
		return err
	}
	if firmware != p.FirmwareID {
		return errors.New("SANDBOX_FIRMWARE_CHANGED")
	}
	return nil
}
func (w *startWork) intent(ctx context.Context) error {
	if err := w.check(ctx); err != nil {
		return err
	}
	p := w.parameters
	root := ownership.SandboxRoot{Version: 1, Phase: "initializing", TaskID: lease.TaskID(ctx), BeforeBootID: p.BeforeBootID, FirmwareID: p.FirmwareID, BaseUUID: p.BaseUUID, Pool: p.Pool, Volume: p.Volume, UpdatedAt: time.Now().UTC().Format(time.RFC3339Nano)}
	return lease.Run(ctx, "持久保存沙箱独占关联；尚未格式化", func() error {
		_, raw, err := w.service.Roots.Load()
		if err != nil {
			return err
		}
		if digest(raw) != p.ControlDigest {
			return errors.New("SANDBOX_INTENT_CHANGED")
		}
		if _, err := w.service.Roots.Save(root, raw); err != nil {
			return err
		}
		w.root = &root
		return nil
	})
}
func (w *startWork) phase(ctx context.Context, phase string) error {
	if err := w.check(ctx); err != nil {
		return err
	}
	return lease.Run(ctx, "保存沙箱阶段："+phase, func() error {
		root, raw, err := w.service.Roots.Load()
		if err != nil {
			return err
		}
		if root == nil {
			return errors.New("SANDBOX_INTENT_MISSING")
		}
		root.Phase = phase
		root.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
		if _, err = w.service.Roots.Save(*root, raw); err != nil {
			return err
		}
		w.root = root
		return nil
	})
}
func (n Service) Apply(ctx context.Context, plan execution.Plan, key, confirmation string, acknowledged, allowed bool) (execution.Task, error) {
	var empty execution.Task
	if !allowed {
		return empty, errors.New("PERMISSION_DENIED")
	}
	if !acknowledged || confirmation != Confirmation {
		return empty, errors.New("CONFIRMATION_REQUIRED: 请核对初始化和重启范围后确认")
	}
	if plan.Request.Action != "root-sandbox-enable" || n.Tasks == nil {
		return empty, errors.New("SANDBOX_PLAN_INVALID")
	}
	if err := n.RootRestores.CheckNoPending(); err != nil {
		return empty, err
	}
	if err := n.Maintenances.CheckNoPending(); err != nil {
		return empty, err
	}
	var p Parameters
	if err := json.Unmarshal(plan.Request.Parameters, &p); err != nil {
		return empty, err
	}
	if (p.Kind != "enable" && p.Kind != "resume") || len(plan.Request.Targets) != 1 || plan.Request.Targets[0].ID != "lv:"+p.Volume.UUID || plan.Request.Targets[0].Mode != "use" {
		return empty, errors.New("SANDBOX_PLAN_INVALID")
	}
	if p.Kind == "enable" && (plan.Request.RootSandboxClaim != nil || p.PreviousTaskID != "") {
		return empty, errors.New("SANDBOX_PLAN_INVALID")
	}
	if p.Kind == "resume" {
		claim := plan.Request.RootSandboxClaim
		if claim == nil || claim.VolumeID != p.Volume.ID || claim.TaskID != p.PreviousTaskID {
			return empty, errors.New("SANDBOX_PLAN_INVALID")
		}
	}
	activation, ok := n.Preparation.(Activation)
	if !ok {
		return empty, errors.New("SANDBOX_ACTIVATION_NOT_CONNECTED")
	}
	// A known repeat must return its accepted record before rechecking the
	// now-changed claim, including after a backend restart/signing-key change.
	if _, err := n.Tasks.LookupKey(key); err == nil {
		return n.Tasks.Submit(ctx, plan, key, allowed, []execution.Step{{Name: "return original task", Run: func(context.Context) error { return nil }}})
	} else if !os.IsNotExist(err) {
		return empty, err
	}
	if p.Kind == "resume" {
		if err := n.Tasks.Validate(ctx, plan, allowed); err != nil {
			return empty, err
		}
		old, err := n.Tasks.Peek(p.PreviousTaskID)
		if err != nil {
			return empty, err
		}
		if old.State == execution.AwaitingReboot {
			return empty, errors.New("SANDBOX_REBOOT_RECONCILIATION_REQUIRED")
		}
		if old.State == "queued" || old.State == "running" || old.State == "interrupted" {
			if _, err = n.Tasks.Reconcile(ctx, p.PreviousTaskID, true, allowed); err != nil {
				return empty, err
			}
		}
	}
	w := &startWork{service: n, parameters: p}
	steps := []execution.Step{
		{Name: "核对来源并保存原卷初始化意图", Run: w.intent},
		{Name: "初始化原卷并正常卸载准备挂载", Run: func(ctx context.Context) error {
			if err := w.check(ctx); err != nil {
				return err
			}
			return activation.Initialize(ctx, *w.root, p.AllowFormat, w.check)
		}},
		{Name: "核实初始化结果并保存待启动阶段", Run: func(ctx context.Context) error { return w.phase(ctx, "prepared") }},
		{Name: "请求重启；新启动核实前不记成功", Run: func(ctx context.Context) error { return w.phase(ctx, "boot-requested") }, Reboot: activation.Reboot},
	}
	return n.Tasks.Submit(ctx, plan, key, allowed, steps)
}
