package recovery

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"github.com/istoreos/quickstart/backend/modules/storage/lvm"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"github.com/istoreos/quickstart/backend/modules/storage/sandboxboot"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
)

const rootRestoreConfirmation = "确认使用恢复点"

func (n SystemPoints) rootRestoreReady(ctx context.Context, root ownership.SandboxRoot) error {
	f, e := sandboxboot.Audit(false)
	if e != nil {
		return e
	}
	if !f.RootRestoreCapable() || f.ID() != root.FirmwareID {
		return errors.New("ROOT_RESTORE_FIRMWARE_UNAVAILABLE: 当前固件尚未核实离线根恢复能力")
	}
	if e = n.root.guard.RootRestoreAvailable(ctx); e != nil {
		return e
	}
	return n.root.guard.RootCleanupAvailable(ctx)
}

func (s *RootService) compileRestore(ctx context.Context, d Draft) (pointParameters, error) {
	if !lease.Held(ctx) || d.Owner != "system" || d.Action != "restore" || d.Name != "" || !viewID.MatchString(d.PointID) {
		return pointParameters{}, errors.New("ROOT_RESTORE_REQUEST_INVALID")
	}
	// Reuse the existing root-source/list binding and base-aware observation.
	// Inspect itself grants no restore permission; exact eligibility follows.
	inspect := d
	inspect.Action = "inspect"
	p, e := s.workflow.compile(ctx, "", inspect)
	if e != nil {
		return p, e
	}
	if reason := p.Source.BlockedActions["restore"]; reason != "" {
		return p, errors.New(reason)
	}
	if p.Point == nil || p.Point.State != "available" || p.Point.Consistency != "filesystem" || p.Point.Reason != "" || p.Point.Scope != "root_overlay" {
		return p, errors.New("ROOT_RESTORE_POINT_UNAVAILABLE")
	}
	root, e := currentRoot()
	if e != nil {
		return p, e
	}
	if e = s.owner.rootRestoreReady(ctx, root); e != nil {
		return p, e
	}
	if _, e = sandboxboot.Observe(ctx, root); e != nil {
		return p, e
	}
	st, _, e := s.owner.load()
	if e != nil {
		return p, e
	}
	var selected *SystemPoint
	for i := range st.Records {
		if st.Records[i].Point.ID == d.PointID {
			selected = &st.Records[i]
			break
		}
	}
	if selected == nil || selected.Root == nil || selected.Root.TaskID != root.TaskID || selected.Pool != root.Pool || selected.Volume != root.Volume || selected.Point.State != "available" || selected.Point.Consistency != "filesystem" || selected.Runtime == nil || selected.Restoration != nil || selected.Deletion != nil && selected.Deletion.State != "retained" {
		return p, errors.New("ROOT_RESTORE_POINT_BINDING_CHANGED")
	}
	if rootFreezePending(st.Records, root.Volume.ID) {
		return p, errors.New("ROOT_RESTORE_FREEZE_UNKNOWN")
	}
	if _, e = lvm.InspectRootPointDeletion(s.workflow.reader.Snapshot(ctx, true), root, d.PointID, selected.SnapshotUUID); e != nil {
		return p, e
	}
	p.Draft = d
	p.RootSnapshotUUID = selected.SnapshotUUID
	base := selected.Root.Base
	p.RootBase = &base
	delete(p.Source.BlockedActions, "restore")
	return p, nil
}

func (s *RootService) previewRestore(ctx context.Context, d Draft, allowed bool) (Preview, error) {
	if !allowed {
		return Preview{}, errors.New("PERMISSION_DENIED")
	}
	if !lease.Held(ctx) {
		var result Preview
		e := s.workflow.tasks.WithHostLease(ctx, func(ctx context.Context) error { var e error; result, e = s.previewRestore(ctx, d, allowed); return e })
		return result, e
	}
	p, e := s.compileRestore(ctx, d)
	if e != nil {
		return Preview{}, e
	}
	raw, e := json.Marshal(p)
	if e != nil {
		return Preview{}, e
	}
	plan, e := s.workflow.tasks.Preflight(ctx, writeguard.Request{Action: "recovery-restore", Targets: []writeguard.Target{{ID: p.Source.ResourceID, Mode: "maintain"}}, Capabilities: []string{"lvm", "thin"}, Parameters: raw}, allowed)
	return Preview{Plan: plan, Source: p.Source, Point: p.Point, Confirmation: rootRestoreConfirmation, Impact: "重启后在原根卷未挂载时恢复此点的内容，此后的系统改动会丢失。仅清理所选恢复点，其他点和独立挂载数据保留。失败不承诺自动回滚。", Retention: retention}, e
}

func restorePlanParameters(plan execution.Plan) (pointParameters, error) {
	var p pointParameters
	if plan.Request.Action != "recovery-restore" || json.Unmarshal(plan.Request.Parameters, &p) != nil || p.Draft.Action != "restore" || p.Draft.Owner != "system" || p.Draft.Name != "" || p.RootRestoreTaskID != "" || len(p.RootTaskID) != 64 || len(p.RootBootID) != 36 || !viewID.MatchString(p.Draft.PointID) || p.RootSnapshotUUID == "" || p.RootBase == nil || p.RootBase.Validate() != nil || p.Source.Kind != "root_overlay" || p.Source.Owner != "system" || p.Source.ID != p.Draft.SourceID || p.Point == nil || p.Point.ID != p.Draft.PointID || p.Point.Owner != "system" || p.Point.SourceID != p.Draft.SourceID || p.Point.Scope != "root_overlay" || p.Point.State != "available" || p.Point.Consistency != "filesystem" || p.Point.Reason != "" || len(plan.Request.Targets) != 1 || plan.Request.Targets[0].ID != p.Source.ResourceID || plan.Request.Targets[0].Mode != "maintain" {
		return p, errors.New("ROOT_RESTORE_PLAN_INVALID")
	}
	return p, nil
}

func (s *RootService) applyRestore(ctx context.Context, plan execution.Plan, key, confirmation string, acknowledged, allowed bool) (execution.Task, error) {
	var empty execution.Task
	if !allowed {
		return empty, errors.New("PERMISSION_DENIED")
	}
	if !acknowledged || confirmation != rootRestoreConfirmation {
		return empty, errors.New("CONFIRMATION_REQUIRED")
	}
	p, e := restorePlanParameters(plan)
	if e != nil {
		return empty, e
	}
	if _, e = s.workflow.tasks.LookupKey(key); e == nil {
		return s.workflow.tasks.Submit(ctx, plan, key, allowed, []execution.Step{{Name: "返回原恢复任务", Run: func(context.Context) error { return nil }}})
	} else if !os.IsNotExist(e) {
		return empty, e
	}
	var accepted *sandboxboot.RestoreIntent
	steps := []execution.Step{{Name: "核实原根和恢复点，保存外部恢复意图", Run: func(ctx context.Context) error {
		fresh, e := s.compileRestore(ctx, p.Draft)
		if e != nil {
			return e
		}
		if !reflect.DeepEqual(fresh, p) {
			return errors.New("ROOT_RESTORE_PLAN_CHANGED")
		}
		root, e := currentRoot()
		if e != nil {
			return e
		}
		next := sandboxboot.RestoreIntent{Version: 1, TaskID: lease.TaskID(ctx), Root: root, PointID: p.Draft.PointID, SnapshotUUID: p.RootSnapshotUUID, Base: *p.RootBase, BeforeBootID: p.RootBootID, Phase: "requested", UpdatedAt: time.Now().UTC().Format(time.RFC3339Nano)}
		if !sandboxboot.MatchesRestoreBinding(execution.Task{ID: next.TaskID, Plan: plan}, next) {
			return errors.New("ROOT_RESTORE_ACCEPTANCE_BINDING_CHANGED")
		}
		return lease.Run(ctx, "持久保存原任务的离线恢复请求", func() error {
			store := sandboxboot.RestoreStore{}
			if e := store.CheckNoPending(); e != nil {
				return e
			}
			_, raw, e := store.Load()
			if e != nil {
				return e
			}
			if _, e = store.Save(next, raw); e != nil {
				return e
			}
			accepted = &next
			return nil
		})
	}}, {Name: "等待真实重启和不可变入口恢复，尚未确认完成", Run: func(ctx context.Context) error {
		current, _, e := (sandboxboot.RestoreStore{}).Load()
		if e != nil {
			return e
		}
		if accepted == nil || current == nil || !reflect.DeepEqual(*accepted, *current) || current.Phase != "requested" || current.TaskID != lease.TaskID(ctx) {
			return errors.New("ROOT_RESTORE_REQUEST_CHANGED")
		}
		root, e := currentRoot()
		if e != nil {
			return e
		}
		if !sandboxboot.RestoreRootMatches(*current, root) || root.ObservedBootID != current.BeforeBootID {
			return errors.New("ROOT_RESTORE_BOOT_CHANGED")
		}
		_, e = sandboxboot.Observe(ctx, root)
		return e
	}, Reboot: s.reboot}}
	return s.workflow.tasks.Submit(ctx, plan, key, allowed, steps)
}
