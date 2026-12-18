package recovery

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/freeze"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"github.com/istoreos/quickstart/backend/modules/storage/lvm"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"github.com/istoreos/quickstart/backend/modules/storage/sandboxapp"
	"github.com/istoreos/quickstart/backend/modules/storage/sandboxboot"
)

type RootPointRestoration struct {
	TaskID string `json:"taskId"`
	State  string `json:"state"`
}

func validRootRestoration(r SystemPoint) bool {
	if r.Restoration == nil {
		return true
	}
	id, e := hex.DecodeString(r.Restoration.TaskID)
	return e == nil && len(id) == 32 && r.Root != nil && r.Restoration.TaskID != r.Root.TaskID && r.SnapshotUUID != "" && r.Point.Consistency == "filesystem" && (r.Restoration.State == "boot-verified" || r.Restoration.State == "cleanup-pending" || r.Restoration.State == "done") && (r.Restoration.State != "done" || r.Point.State == "used" && r.Deletion != nil && r.Deletion.State == "done" && r.Deletion.RestoreTaskID == r.Restoration.TaskID)
}
func cleanupTaskMatches(task execution.Task, intent sandboxboot.RestoreIntent, root ownership.SandboxRoot) bool {
	if task.ID == intent.TaskID {
		return sandboxboot.MatchesRestoreTask(task, intent)
	}
	return task.State == "running" && cleanupTaskBinding(task, intent, root)
}
func cleanupTaskBinding(task execution.Task, intent sandboxboot.RestoreIntent, root ownership.SandboxRoot) bool {
	var p pointParameters
	return task.Plan.Request.Action == "recovery-cleanup" && json.Unmarshal(task.Plan.Request.Parameters, &p) == nil && p.RootRestoreTaskID == intent.TaskID && p.RootSnapshotUUID == intent.SnapshotUUID && p.RootBase != nil && *p.RootBase == intent.Base && p.RootTaskID == root.TaskID && p.RootBootID == root.ObservedBootID && p.Draft.Owner == "system" && p.Draft.SourceID == root.Volume.ID && p.Draft.Action == "cleanup" && p.Draft.PointID == intent.PointID && p.Source.Owner == "system" && p.Source.Kind == "root_overlay" && p.Source.ID == root.Volume.ID && p.Source.ResourceID == "lv:"+root.Volume.UUID && p.Point != nil && p.Point.ID == intent.PointID && p.Point.Owner == "system" && p.Point.SourceID == root.Volume.ID && p.Point.Scope == "root_overlay" && p.Point.Consistency == "filesystem" && len(task.Plan.Request.Targets) == 1 && task.Plan.Request.Targets[0].ID == p.Source.ResourceID && task.Plan.Request.Targets[0].Mode == "maintain"
}
func checkCleanupOwner(ctx context.Context, restoreID, taskID, pointID string) error {
	if !lease.Held(ctx) {
		return errors.New("ROOT_CLEANUP_HOST_LEASE_REQUIRED")
	}
	intent, _, e := (sandboxboot.RestoreStore{}).Load()
	if e != nil {
		return e
	}
	root, e := currentRoot()
	if e != nil {
		return e
	}
	if intent == nil || intent.TaskID != restoreID || intent.PointID != pointID || intent.Phase != "cleanup-pending" || !sandboxboot.RestoreRootMatches(*intent, root) {
		return errors.New("ROOT_CLEANUP_INTENT_CHANGED")
	}
	task, e := execution.New(nil, filepath.Join(sandboxboot.BaseControl, "tasks")).Peek(taskID)
	if e != nil {
		return e
	}
	if !cleanupTaskMatches(task, *intent, root) {
		return errors.New("ROOT_CLEANUP_TASK_CHANGED")
	}
	return nil
}
func checkRootCleanupIntent(record SystemPoint, r freeze.RootDeleteRequest, task execution.Task) error {
	intent, _, e := (sandboxboot.RestoreStore{}).Load()
	if e != nil {
		return e
	}
	if intent == nil {
		return errors.New("ROOT_CLEANUP_INTENT_MISSING")
	}
	return validateRootCleanupIntent(record, r, task, *intent)
}
func validateRootCleanupIntent(record SystemPoint, r freeze.RootDeleteRequest, task execution.Task, saved sandboxboot.RestoreIntent) error {
	intent := &saved
	if intent.Phase != "cleanup-pending" || intent.TaskID != r.RestoreTaskID || intent.PointID != r.PointID || intent.SnapshotUUID != r.SnapshotUUID || !sandboxboot.RestoreRootMatches(*intent, r.Root) || !cleanupTaskMatches(task, *intent, r.Root) || record.Deletion == nil || record.Deletion.TaskID != r.TaskID || task.ID != r.TaskID || record.Deletion.RestoreTaskID != r.RestoreTaskID || record.Deletion.State != "pending" || record.Restoration == nil || record.Restoration.TaskID != r.RestoreTaskID || record.Restoration.State != "cleanup-pending" || record.Point.State != "unverified" || record.Point.ID != r.PointID || record.SnapshotUUID != r.SnapshotUUID || record.Root == nil || record.Root.TaskID != r.Root.TaskID || record.Pool != r.Pool || record.Volume != r.Volume || record.FreezeState != "held" || record.FreezeMethod != "lvm" || record.FreezeBootID != r.Root.ObservedBootID || record.FreezeMount != "/ext_overlay" || record.FreezeDevice != r.Device {
		return errors.New("ROOT_CLEANUP_GUARD_INTENT_CHANGED")
	}
	return nil
}
func restorePointRecord(st systemPointState, r sandboxboot.RestoreIntent) (SystemPoint, error) {
	for _, p := range st.Records {
		if p.Point.ID == r.PointID {
			if p.Root == nil || p.Root.TaskID != r.Root.TaskID || p.Root.Base != r.Base || p.Pool != r.Root.Pool || p.Volume != r.Root.Volume || p.SnapshotUUID != r.SnapshotUUID {
				return p, errors.New("ROOT_RESTORE_POINT_CHANGED")
			}
			return p, nil
		}
	}
	return SystemPoint{}, os.ErrNotExist
}
func (n SystemPoints) markRestored(r sandboxboot.RestoreIntent, state string) error {
	st, _, e := n.load()
	if e != nil {
		return e
	}
	p, e := restorePointRecord(st, r)
	if e != nil {
		return e
	}
	if p.Restoration != nil && p.Restoration.TaskID != r.TaskID {
		return errors.New("ROOT_RESTORE_POINT_REBOUND")
	}
	p.Restoration = &RootPointRestoration{TaskID: r.TaskID, State: state}
	return n.save(p)
}

// This is an owner observation, never an automatic delete retry. A pending or
// unknown delete may have finished after its parent died; fresh absence is the
// only authority for completion, and errors never stand in for absence.
func (n SystemPoints) observeRestoreCleanup(ctx context.Context, r sandboxboot.RestoreIntent) (bool, error) {
	st, _, e := n.load()
	if e != nil {
		return false, e
	}
	p, e := restorePointRecord(st, r)
	if e != nil {
		return false, e
	}
	root, e := currentRoot()
	if e != nil {
		return false, e
	}
	if !sandboxboot.RestoreRootMatches(r, root) {
		return false, errors.New("ROOT_CLEANUP_ROOT_CHANGED")
	}
	_, e = observeRootPoint(n.Reader.Snapshot(ctx, true), root, p.Point.ID, p.SnapshotUUID)
	if errors.Is(e, lvm.ErrRecoverySnapshotMissing) {
		if p.Deletion == nil || p.Deletion.RestoreTaskID != r.TaskID {
			return false, errors.New("ROOT_CLEANUP_ABSENCE_WITHOUT_INTENT")
		}
		p.Point.State = "used"
		p.Deletion.State = "done"
		p.Restoration = &RootPointRestoration{TaskID: r.TaskID, State: "done"}
		return true, n.save(p)
	}
	if e != nil {
		return false, e
	}
	if p.Deletion != nil && p.Deletion.RestoreTaskID == r.TaskID && (p.Deletion.State == "pending" || p.Deletion.State == "unknown") {
		p.Deletion.State = "retained"
		p.Point.State = "available"
		if e = n.save(p); e != nil {
			return false, e
		}
	}
	return false, nil
}

type RootRestoreResult struct {
	PointID      string                   `json:"pointId"`
	BootID       string                   `json:"bootId"`
	RestoreState string                   `json:"restoreState"`
	CleanupState string                   `json:"cleanupState"`
	Observation  *sandboxboot.Observation `json:"observation,omitempty"`
}

func (s *RootService) reconcileRootRestore(ctx context.Context) error {
	intent, _, e := (sandboxboot.RestoreStore{}).Load()
	if e != nil || intent == nil {
		return e
	}
	task, e := s.workflow.tasks.Peek(intent.TaskID)
	if e != nil {
		return e
	}
	if !sandboxboot.MatchesRestoreBinding(task, *intent) {
		return errors.New("ROOT_RESTORE_ORIGINAL_TASK_CHANGED")
	}
	if task.State != execution.AwaitingReboot {
		// A failed original task is immutable. Only observe uncertain deletion,
		// never repeat its cleanup command or manufacture a second restore task.
		if intent.Phase == "cleanup-pending" {
			return s.workflow.tasks.WithHostLease(ctx, func(ctx context.Context) error {
				if e := s.owner.ThawOrphans(ctx); e != nil {
					return e
				}
				done, e := s.owner.observeRestoreCleanup(ctx, *intent)
				if e != nil {
					return e
				}
				if done {
					st, _, e := s.owner.load()
					if e != nil {
						return e
					}
					point, e := restorePointRecord(st, *intent)
					if e != nil {
						return e
					}
					if point.Deletion != nil && point.Deletion.TaskID != intent.TaskID {
						child, e := execution.New(nil, filepath.Join(sandboxboot.BaseControl, "tasks")).Peek(point.Deletion.TaskID)
						if e != nil {
							return e
						}
						if child.State == "running" || child.State == "queued" {
							return nil
						}
					}
					current, raw, e := (sandboxboot.RestoreStore{}).Load()
					if e != nil {
						return e
					}
					if current == nil || current.TaskID != intent.TaskID {
						return errors.New("ROOT_RESTORE_INTENT_CHANGED")
					}
					current.Phase = "done"
					current.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
					_, e = (sandboxboot.RestoreStore{}).Save(*current, raw)
					if e == nil && s.workflow.afterPoint != nil {
						s.workflow.afterPoint()
					}
					return e
				}
				return nil
			})
		}
		return nil
	}
	_, e = s.workflow.tasks.ReconcileReboot(ctx, intent.TaskID, "recovery-restore", func(ctx context.Context, plan execution.Plan) (execution.BootResult, error) {
		r, raw, e := (sandboxboot.RestoreStore{}).Load()
		if e != nil {
			return execution.BootResult{}, e
		}
		if r == nil || r.TaskID != intent.TaskID || !sandboxboot.MatchesRestoreTask(execution.Task{ID: task.ID, State: execution.AwaitingReboot, Plan: plan}, *r) {
			return execution.BootResult{}, errors.New("ROOT_RESTORE_TASK_CHANGED")
		}
		if e = s.owner.ThawOrphans(ctx); e != nil {
			return execution.BootResult{}, e
		}
		if r.Phase == "done" {
			st, _, e := s.owner.load()
			if e != nil {
				return execution.BootResult{}, e
			}
			point, e := restorePointRecord(st, *r)
			if e != nil {
				return execution.BootResult{}, e
			}
			if point.Restoration == nil || point.Restoration.TaskID != r.TaskID || point.Restoration.State != "done" || point.Deletion == nil || point.Deletion.State != "done" || point.Deletion.RestoreTaskID != r.TaskID {
				return execution.BootResult{}, errors.New("ROOT_RESTORE_COMPLETION_PROOF_UNKNOWN")
			}
			response, _ := json.Marshal(RootRestoreResult{PointID: r.PointID, BootID: r.ObservedBootID, RestoreState: "verified", CleanupState: "done"})
			return execution.BootResult{State: "succeeded", Response: response}, nil
		}
		status := (sandboxapp.Service{Reader: s.workflow.reader, Ownership: ownership.Store{Path: ownership.Path}}).Status(ctx)
		if status.BootID == r.BeforeBootID {
			return execution.BootResult{State: "pending"}, nil
		}
		if status.Current == nil || status.ReadState != "fresh" {
			return execution.BootResult{}, errors.New("ROOT_RESTORE_ACTUAL_ROOT_UNKNOWN: " + status.Reason)
		}
		if status.Current.Kind == "base" && status.Current.UUID == r.Root.BaseUUID {
			if e = (sandboxboot.RestoreStore{}).RecordFailure(*r); e != nil {
				return execution.BootResult{}, e
			}
			response, _ := json.Marshal(RootRestoreResult{PointID: r.PointID, BootID: status.BootID, RestoreState: "interrupted", CleanupState: "not-started"})
			return execution.BootResult{State: "failed", Reason: "恢复未完成；当前为基础系统，原卷和恢复点保留，不能直接继续开启", Response: response}, nil
		}
		current, e := currentRoot()
		if e != nil {
			return execution.BootResult{}, e
		}
		if !sandboxboot.RestoreRootMatches(*r, current) {
			return execution.BootResult{}, errors.New("ROOT_RESTORE_CURRENT_BINDING_CHANGED")
		}
		observed, e := sandboxboot.Observe(ctx, current)
		if e != nil {
			return execution.BootResult{}, e
		}
		result := RootRestoreResult{PointID: r.PointID, BootID: observed.BootID, RestoreState: "verified", CleanupState: "pending", Observation: &observed}
		save := func() error {
			r.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
			next, e := (sandboxboot.RestoreStore{}).Save(*r, raw)
			if e == nil {
				raw = next
			}
			return e
		}
		if r.Phase == "copied" {
			if observed.BootID != r.WriteBootID {
				return execution.BootResult{}, errors.New("ROOT_RESTORE_WRITE_BOOT_CHANGED")
			}
			base, e := sandboxboot.SampleBase(ctx, current)
			if e != nil {
				return execution.BootResult{}, e
			}
			if !r.Base.Compatible(base) {
				return execution.BootResult{}, errors.New("ROOT_RESTORE_BASE_CHANGED_AFTER_BOOT")
			}
			r.Phase = "boot-verified"
			r.ObservedBootID = observed.BootID
			if e = save(); e != nil {
				return execution.BootResult{}, e
			}
		}
		if r.Phase == "boot-verified" {
			if e = s.owner.markRestored(*r, "boot-verified"); e != nil {
				return execution.BootResult{}, e
			}
			r.Phase = "cleanup-pending"
			if e = save(); e != nil {
				return execution.BootResult{}, e
			}
			if e = s.owner.markRestored(*r, "cleanup-pending"); e != nil {
				return execution.BootResult{}, e
			}
			st, _, e := s.owner.load()
			if e != nil {
				return execution.BootResult{}, e
			}
			point, e := restorePointRecord(st, *r)
			if e != nil {
				return execution.BootResult{}, e
			}
			// A durable deletion intent means a previous attempt might have run. This
			// branch is only for the first, not-yet-submitted selected-point cleanup.
			if point.Deletion == nil || point.Deletion.State == "retained" {
				_, e = s.owner.deleteRootPointOwned(ctx, rootPointSource(current), Draft{Owner: "system", SourceID: current.Volume.ID, Action: "cleanup", PointID: r.PointID}, func(string) error { return nil }, st, r.TaskID, r.TaskID)
				if e != nil {
					response, _ := json.Marshal(result)
					return execution.BootResult{State: "failed", Reason: "系统恢复已核实，但所选恢复点清理未完成；只允许单独确认清理，不重复恢复或重启", Response: response}, nil
				}
			}
		}
		if r.Phase == "cleanup-pending" {
			st, _, e := s.owner.load()
			if e != nil {
				return execution.BootResult{}, e
			}
			point, e := restorePointRecord(st, *r)
			if e != nil {
				return execution.BootResult{}, e
			}
			if point.Restoration == nil || point.Restoration.State == "boot-verified" {
				if e = s.owner.markRestored(*r, "cleanup-pending"); e != nil {
					return execution.BootResult{}, e
				}
			}
			done, e := s.owner.observeRestoreCleanup(ctx, *r)
			if e != nil {
				return execution.BootResult{}, e
			}
			if !done {
				response, _ := json.Marshal(result)
				return execution.BootResult{State: "failed", Reason: "系统恢复已核实；原清理未完成，不自动重试，请单独确认清理", Response: response}, nil
			}
			r.Phase = "done"
			if e = save(); e != nil {
				return execution.BootResult{}, e
			}
		}
		if r.Phase != "done" {
			return execution.BootResult{}, errors.New("ROOT_RESTORE_COMPLETION_UNKNOWN")
		}
		result.CleanupState = "done"
		response, _ := json.Marshal(result)
		return execution.BootResult{State: "succeeded", Response: response}, nil
	})
	if e == nil && s.workflow.afterPoint != nil {
		s.workflow.afterPoint()
	}
	return e
}
