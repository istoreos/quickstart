package recovery

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"github.com/istoreos/quickstart/backend/modules/storage/lvm"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"github.com/istoreos/quickstart/backend/modules/storage/sandboxapp"
	"github.com/istoreos/quickstart/backend/modules/storage/sandboxboot"
)

const rootStoppedRetained = "ROOT_STOPPED_RETAINED:"

var rootBootID = regexp.MustCompile(`^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$`)

type stoppedPointBinding struct {
	Root         ownership.SandboxRoot
	ExitTaskID   string
	SnapshotUUID string
}

func (n SystemPoints) stoppedRoot(ctx context.Context) (ownership.SandboxRoot, string, error) {
	if n.root == nil || n.Reader == nil {
		return ownership.SandboxRoot{}, "", errors.New("ROOT_STOPPED_OWNER_REQUIRED")
	}
	return (sandboxapp.Service{Reader: n.Reader, Tasks: execution.New(nil, filepath.Join(sandboxboot.BaseControl, "tasks")), Ownership: n.Ownership, Preparation: sandboxapp.Native{Reader: n.Reader}}).StoppedRoot(ctx)
}

func (n SystemPoints) stoppedRootSources(ctx context.Context) ([]Source, error) {
	root, _, err := n.stoppedRoot(ctx)
	if err != nil {
		return nil, err
	}
	source := rootPointSource(root)
	source.BlockedActions["create"] = "ROOT_STOPPED_CREATE_FORBIDDEN: 沙箱已退出，不能创建恢复点"
	source.BlockedActions["restore"] = "ROOT_STOPPED_RESTORE_FORBIDDEN: 沙箱已退出，不能使用恢复点"
	st, _, err := n.load()
	if err != nil {
		return nil, err
	}
	if rootFreezePending(st.Records, root.Volume.ID) {
		source.Reason = "RECOVERY_FREEZE_UNCONFIRMED: 先核对原恢复点"
	}
	return []Source{source}, nil
}

func (n SystemPoints) stoppedPointBinding(ctx context.Context, d Draft) (stoppedPointBinding, error) {
	var empty stoppedPointBinding
	if !lease.Held(ctx) || d.Owner != "system" || (d.Action != "delete" && d.Action != "inspect") || d.Name != "" {
		return empty, errors.New("ROOT_STOPPED_POINT_ACTION_INVALID")
	}
	root, exitID, err := n.stoppedRoot(ctx)
	if err != nil {
		return empty, err
	}
	if d.SourceID != root.Volume.ID {
		return empty, errors.New("ROOT_STOPPED_POINT_SOURCE_CHANGED")
	}
	st, _, err := n.load()
	if err != nil {
		return empty, err
	}
	if rootFreezePending(st.Records, root.Volume.ID) {
		return empty, errors.New("ROOT_RECOVERY_FREEZE_UNCONFIRMED")
	}
	if err = n.hotplugReady(ctx); err != nil {
		return empty, err
	}
	for _, r := range st.Records {
		if r.Point.ID != d.PointID || r.Point.SourceID != root.Volume.ID {
			continue
		}
		if r.Root == nil || r.Root.TaskID != root.TaskID || r.Pool != root.Pool || r.Volume != root.Volume || r.SnapshotUUID == "" || r.SnapshotUUID == root.Volume.UUID || r.Restoration != nil {
			return empty, errors.New("ROOT_STOPPED_POINT_BINDING_CHANGED")
		}
		if d.Action == "delete" {
			if r.Deletion != nil && r.Deletion.State != "retained" || (r.Point.State != "available" && r.Point.State != "unverified") {
				return empty, errors.New("ROOT_DELETE_RESULT_UNKNOWN: 仅核对原任务，不重新删除")
			}
			if _, err = lvm.InspectStoppedPointDeletion(n.Reader.Snapshot(ctx, true), root, r.Point.ID, r.SnapshotUUID); err != nil {
				return empty, err
			}
		}
		return stoppedPointBinding{Root: root, ExitTaskID: exitID, SnapshotUUID: r.SnapshotUUID}, nil
	}
	return empty, os.ErrNotExist
}

func (n SystemPoints) stoppedPointList(ctx context.Context, source Source, records []SystemPoint) ([]Point, error) {
	root, _, err := n.stoppedRoot(ctx)
	if err != nil {
		return nil, err
	}
	if source.ID != root.Volume.ID {
		return nil, errors.New("ROOT_STOPPED_POINT_SOURCE_CHANGED")
	}
	// Retained does not upgrade base/runtime restore eligibility. Only an exact
	// idle readonly snapshot gets this separate delete-only display reason.
	points := projectRootPoints(ctx, source.ID, records, root, inventory.Snapshot{}, errors.New(rootStoppedRetained+" 沙箱已退出，保留恢复点；不能用于恢复"), nil)
	snapshot := n.Reader.Snapshot(ctx, true)
	for i := range points {
		p := &points[i]
		if p.State != "unknown" || !strings.HasPrefix(p.Reason, rootStoppedRetained) {
			continue
		}
		for _, r := range records {
			if r.Point.ID != p.ID {
				continue
			}
			if r.Root == nil || r.Root.TaskID != root.TaskID || r.Pool != root.Pool || r.Volume != root.Volume {
				p.Reason = "ROOT_STOPPED_POINT_BINDING_CHANGED"
			} else if _, e := lvm.InspectStoppedPointDeletion(snapshot, root, p.ID, r.SnapshotUUID); e != nil {
				p.Reason = e.Error()
			}
		}
	}
	return points, nil
}

func stoppedDeleteTaskMatches(task execution.Task, r SystemPoint, exitID, stoppedBoot string) bool {
	var p pointParameters
	exit, err := hex.DecodeString(exitID)
	return r.Root != nil && r.Deletion != nil && r.Deletion.RestoreTaskID == "" && err == nil && len(exit) == 32 && rootBootID.MatchString(stoppedBoot) && task.ID == r.Deletion.TaskID && json.Unmarshal(task.Plan.Request.Parameters, &p) == nil && p.RootExitTaskID == exitID && p.RootBootID == stoppedBoot && p.RootTaskID == r.Root.TaskID && p.RootSnapshotUUID == r.SnapshotUUID && p.RootRestoreTaskID == "" && p.RootBase == nil && task.Plan.Request.Action == "recovery-delete" && p.Draft.Action == "delete" && p.Draft.Owner == "system" && p.Draft.PointID == r.Point.ID && p.Draft.SourceID == r.Volume.ID && p.Source.Owner == "system" && p.Source.Kind == "root_overlay" && p.Source.ID == r.Volume.ID && p.Source.ResourceID == "lv:"+r.Volume.UUID && p.Point != nil && p.Point.ID == r.Point.ID && p.Point.SourceID == r.Volume.ID && p.Point.Owner == "system" && p.Point.Scope == "root_overlay" && len(task.Plan.Request.Targets) == 1 && task.Plan.Request.Targets[0].ID == p.Source.ResourceID && task.Plan.Request.Targets[0].Mode == "maintain"
}

func (n SystemPoints) executeStoppedPoint(ctx context.Context, key string, source Source, d Draft, accepted func(string) error, st systemPointState) (any, error) {
	taskID := lease.TaskID(ctx)
	if key != "qs-point-"+taskID || len(taskID) != 64 || source.Kind != "root_overlay" {
		return nil, errors.New("ROOT_STOPPED_POINT_TASK_REQUIRED")
	}
	binding, err := n.stoppedPointBinding(ctx, d)
	if err != nil {
		return nil, err
	}
	for _, record := range st.Records {
		if record.Point.ID != d.PointID || record.Point.SourceID != source.ID {
			continue
		}
		if d.Action == "inspect" {
			return n.inspectStoppedPoint(ctx, binding, record, accepted)
		}
		stoppedBoot := bootID()
		record.Deletion = &RootPointDeletion{TaskID: taskID, State: "pending"}
		record.Point.State = "unverified"
		// Keep the original creation freeze/consistency/runtime evidence. An idle
		// origin is never labelled frozen and no suspend/resume is executed.
		if err = n.save(record); err != nil {
			return nil, err
		}
		if err = accepted(record.Point.ID); err != nil {
			return map[string]any{"point": record.Point}, err
		}
		check := func(ctx context.Context) error {
			root, exitID, e := n.stoppedRoot(ctx)
			if e != nil {
				return e
			}
			if root != binding.Root || exitID != binding.ExitTaskID || bootID() != stoppedBoot {
				return errors.New("ROOT_STOPPED_POINT_OWNER_CHANGED")
			}
			current, _, e := n.load()
			if e != nil {
				return e
			}
			for _, actual := range current.Records {
				if actual.Point.ID != record.Point.ID {
					continue
				}
				task, e := execution.New(nil, filepath.Join(sandboxboot.BaseControl, "tasks")).Peek(taskID)
				if e != nil {
					return e
				}
				if !reflect.DeepEqual(actual, record) || task.State != "running" || !stoppedDeleteTaskMatches(task, actual, binding.ExitTaskID, stoppedBoot) {
					return errors.New("ROOT_STOPPED_DELETE_INTENT_CHANGED")
				}
				return nil
			}
			return errors.New("ROOT_STOPPED_DELETE_INTENT_MISSING")
		}
		session, err := (lvm.Native{Reader: n.Reader}).OpenStoppedRootPoints(ctx, binding.Root, check)
		if err != nil {
			return map[string]any{"point": record.Point}, err
		}
		defer session.Close()
		commandError := session.DeletePoint(ctx, record.Point.ID, record.SnapshotUUID)
		record.Deletion.State = "unknown"
		var observationError error
		if root, exitID, e := n.stoppedRoot(ctx); e != nil {
			observationError = e
		} else if root != binding.Root || exitID != binding.ExitTaskID {
			observationError = errors.New("ROOT_STOPPED_POINT_OWNER_CHANGED")
		} else if _, e = lvm.RecoverySnapshot(n.Reader.Snapshot(ctx, true), root.Pool, root.Volume, record.Point.ID, record.SnapshotUUID); errors.Is(e, lvm.ErrRecoverySnapshotMissing) {
			record.Point.State, record.Deletion.State = "deleted", "done"
		} else if e != nil {
			observationError = e
		} else {
			observationError = errors.New("ROOT_DELETE_RESULT_UNKNOWN: 原点仍存在，仅核对原任务")
		}
		return map[string]any{"point": record.Point}, errors.Join(commandError, observationError, n.save(record))
	}
	return nil, os.ErrNotExist
}

func (n SystemPoints) inspectStoppedPoint(ctx context.Context, b stoppedPointBinding, record SystemPoint, accepted func(string) error) (any, error) {
	if record.Deletion == nil || record.Deletion.State == "done" {
		return nil, errors.New("ROOT_STOPPED_INSPECT_ORIGINAL_DELETE_REQUIRED")
	}
	original, err := execution.New(nil, filepath.Join(sandboxboot.BaseControl, "tasks")).Peek(record.Deletion.TaskID)
	if err != nil {
		return nil, err
	}
	var params pointParameters
	if json.Unmarshal(original.Plan.Request.Parameters, &params) != nil || !stoppedDeleteTaskMatches(original, record, b.ExitTaskID, params.RootBootID) || original.State != "failed" && original.State != "interrupted" && original.State != "succeeded" {
		return nil, errors.New("ROOT_STOPPED_DELETE_TASK_UNKNOWN")
	}
	if err = accepted(record.Point.ID); err != nil {
		return nil, err
	}
	_, err = lvm.RecoverySnapshot(n.Reader.Snapshot(ctx, true), b.Root.Pool, b.Root.Volume, record.Point.ID, record.SnapshotUUID)
	if errors.Is(err, lvm.ErrRecoverySnapshotMissing) {
		record.Point.State, record.Deletion.State = "deleted", "done"
	} else if err == nil {
		if record.Deletion.State == "done" {
			return nil, errors.New("ROOT_DELETE_COMPLETED_POINT_REAPPEARED")
		}
		record.Deletion.State, record.Point.State = "retained", "unverified"
	} else {
		return map[string]any{"point": record.Point}, err
	}
	return map[string]any{"point": record.Point}, n.save(record)
}
