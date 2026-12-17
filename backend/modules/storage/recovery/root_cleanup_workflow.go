package recovery

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"github.com/istoreos/quickstart/backend/modules/storage/lvm"
	"github.com/istoreos/quickstart/backend/modules/storage/sandboxboot"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
)

const rootCleanupConfirmation = "确认清理"

func (s *RootService) compileCleanup(ctx context.Context, d Draft) (pointParameters, error) {
	return s.owner.compileCleanup(ctx, d)
}
func (n SystemPoints) compileCleanup(ctx context.Context, d Draft) (pointParameters, error) {
	p := pointParameters{Draft: d}
	if !lease.Held(ctx) || d.Owner != "system" || d.Action != "cleanup" || d.Name != "" {
		return p, errors.New("ROOT_CLEANUP_REQUEST_INVALID")
	}
	intent, _, e := (sandboxboot.RestoreStore{}).Load()
	if e != nil {
		return p, e
	}
	root, e := currentRoot()
	if e != nil {
		return p, e
	}
	if intent == nil || intent.Phase != "cleanup-pending" || intent.PointID != d.PointID || root.Volume.ID != d.SourceID || !sandboxboot.RestoreRootMatches(*intent, root) {
		return p, errors.New("ROOT_CLEANUP_SOURCE_CHANGED")
	}
	original, e := execution.New(nil, filepath.Join(sandboxboot.BaseControl, "tasks")).Peek(intent.TaskID)
	if e != nil {
		return p, e
	}
	if original.State != "failed" || !sandboxboot.MatchesRestoreBinding(original, *intent) {
		return p, errors.New("ROOT_CLEANUP_ORIGINAL_TASK_UNCONFIRMED")
	}
	st, _, e := n.load()
	if e != nil {
		return p, e
	}
	if rootFreezePending(st.Records, d.SourceID) {
		return p, errors.New("ROOT_CLEANUP_FREEZE_UNCONFIRMED")
	}
	record, e := restorePointRecord(st, *intent)
	if e != nil {
		return p, e
	}
	if record.Restoration == nil || record.Restoration.TaskID != intent.TaskID || record.Restoration.State != "cleanup-pending" || record.Deletion != nil && record.Deletion.State != "retained" {
		return p, errors.New("ROOT_CLEANUP_RESULT_STILL_UNKNOWN")
	}
	if _, e = sandboxboot.Observe(ctx, root); e != nil {
		return p, e
	}
	if _, e = lvm.InspectRootPointDeletion(n.Reader.Snapshot(ctx, true), root, d.PointID, intent.SnapshotUUID); e != nil {
		return p, e
	}
	if e = n.root.guard.RootCleanupAvailable(ctx); e != nil {
		return p, e
	}
	if e = n.rootRuntimeReady(ctx); e != nil {
		return p, e
	}
	point := record.Point
	point.State = "used"
	point.Reason = "系统恢复已核实，仅清理所选恢复点"
	p.RootTaskID = root.TaskID
	p.RootBootID = root.ObservedBootID
	p.RootRestoreTaskID = intent.TaskID
	p.RootSnapshotUUID = intent.SnapshotUUID
	p.RootBase = &intent.Base
	p.Source = rootPointSource(root)
	p.Source.BlockedActions["cleanup"] = ""
	p.Point = &point
	return p, nil
}
func (s *RootService) previewCleanup(ctx context.Context, d Draft, allowed bool) (Preview, error) {
	if !allowed {
		return Preview{}, errors.New("PERMISSION_DENIED")
	}
	if !lease.Held(ctx) {
		var result Preview
		e := s.workflow.tasks.WithHostLease(ctx, func(ctx context.Context) error { var e error; result, e = s.previewCleanup(ctx, d, allowed); return e })
		return result, e
	}
	p, e := s.compileCleanup(ctx, d)
	if e != nil {
		return Preview{}, e
	}
	raw, e := json.Marshal(p)
	if e != nil {
		return Preview{}, e
	}
	plan, e := s.workflow.tasks.Preflight(ctx, writeguard.Request{Action: "recovery-cleanup", Targets: []writeguard.Target{{ID: p.Source.ResourceID, Mode: "maintain"}}, Capabilities: []string{"lvm", "thin"}, Parameters: raw}, allowed)
	return Preview{Plan: plan, Source: p.Source, Point: p.Point, Confirmation: rootCleanupConfirmation, Impact: "仅清理这个已用于恢复的点，不再次恢复或重启。当前系统、独立数据和其他恢复点保持现状。", Retention: "保留已用于恢复的历史记录"}, e
}
func (s *RootService) applyCleanup(ctx context.Context, plan execution.Plan, key, confirmation string, acknowledged, allowed bool) (execution.Task, error) {
	var empty execution.Task
	if !allowed {
		return empty, errors.New("PERMISSION_DENIED")
	}
	if !acknowledged || confirmation != rootCleanupConfirmation {
		return empty, errors.New("CONFIRMATION_REQUIRED")
	}
	var p pointParameters
	if plan.Request.Action != "recovery-cleanup" || json.Unmarshal(plan.Request.Parameters, &p) != nil || p.Draft.Action != "cleanup" || p.Draft.Owner != "system" || p.RootRestoreTaskID == "" || p.RootSnapshotUUID == "" || p.RootBase == nil || len(plan.Request.Targets) != 1 || plan.Request.Targets[0].ID != p.Source.ResourceID || plan.Request.Targets[0].Mode != "maintain" {
		return empty, errors.New("ROOT_CLEANUP_PLAN_INVALID")
	}
	if _, e := s.workflow.tasks.LookupKey(key); e == nil {
		return s.workflow.tasks.Submit(ctx, plan, key, allowed, []execution.Step{{Name: "返回原清理任务", Run: func(context.Context) error { return nil }}})
	} else if !os.IsNotExist(e) {
		return empty, e
	}
	var response json.RawMessage
	steps := []execution.Step{{Name: "仅清理已用于恢复的点，不再复制或重启", Run: func(ctx context.Context) error {
		fresh, e := s.compileCleanup(ctx, p.Draft)
		if e != nil {
			return e
		}
		if fresh.RootTaskID != p.RootTaskID || fresh.RootBootID != p.RootBootID || fresh.RootRestoreTaskID != p.RootRestoreTaskID || fresh.RootSnapshotUUID != p.RootSnapshotUUID || fresh.RootBase == nil || *fresh.RootBase != *p.RootBase {
			return errors.New("ROOT_CLEANUP_PLAN_CHANGED")
		}
		st, _, e := s.owner.load()
		if e != nil {
			return e
		}
		_, e = s.owner.deleteRootPointOwned(ctx, p.Source, p.Draft, func(string) error { return nil }, st, lease.TaskID(ctx), p.RootRestoreTaskID)
		if e != nil {
			return e
		}
		intent, _, e := (sandboxboot.RestoreStore{}).Load()
		if e != nil || intent == nil {
			return errors.Join(e, errors.New("ROOT_CLEANUP_INTENT_MISSING"))
		}
		done, e := s.owner.observeRestoreCleanup(ctx, *intent)
		if e != nil {
			return e
		}
		if !done {
			return errors.New("ROOT_CLEANUP_RESULT_UNKNOWN")
		}
		response, _ = json.Marshal(map[string]any{"pointId": p.Draft.PointID, "restoreTaskId": p.RootRestoreTaskID, "cleanupState": "done"})
		if s.workflow.afterPoint != nil {
			s.workflow.afterPoint()
		}
		return nil
	}, Response: func() json.RawMessage { return response }}}
	return s.workflow.tasks.Submit(ctx, plan, key, allowed, steps)
}
