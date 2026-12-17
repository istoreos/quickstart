package recovery

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/freeze"
	"github.com/istoreos/quickstart/backend/modules/storage/sandboxapp"
	"github.com/istoreos/quickstart/backend/modules/storage/sandboxboot"
)

// RootService composes the existing signed workflow, narrow native owner and
// independent display observation. Generic recovery cannot opt into this mode.
type RootService struct {
	workflow *Service
	Monitor  *RootPointMonitor
	owner    SystemPoints
	reboot   func(context.Context) error
}

func NewRootService(reader Reader, tasks *execution.Manager, guard freeze.Native) *RootService {
	owner := NewRootSystemPoints(reader, guard)
	workflow := New(reader, tasks, owner)
	workflow.rootOwner = currentRoot
	workflow.stoppedRootOwner = owner.stoppedPointBinding
	monitor := NewRootPointMonitor(reader, tasks, guard)
	workflow.afterPoint = monitor.Invalidate
	return &RootService{workflow: workflow, Monitor: monitor, owner: owner, reboot: (sandboxapp.Native{}).Reboot}
}

func (s *RootService) Preview(ctx context.Context, d Draft, allowed bool, session string) (Preview, error) {
	if d.Action == "restore" {
		return s.previewRestore(ctx, d, allowed)
	}
	if d.Action == "cleanup" {
		return s.previewCleanup(ctx, d, allowed)
	}
	return s.workflow.Preview(ctx, d, allowed, session)
}
func (s *RootService) Apply(ctx context.Context, plan execution.Plan, key, confirmation string, acknowledged, allowed bool, session string) (execution.Task, error) {
	if plan.Request.Action == "recovery-restore" {
		return s.applyRestore(ctx, plan, key, confirmation, acknowledged, allowed)
	}
	if plan.Request.Action == "recovery-cleanup" {
		return s.applyCleanup(ctx, plan, key, confirmation, acknowledged, allowed)
	}
	return s.workflow.Apply(ctx, plan, key, confirmation, acknowledged, allowed, session)
}

// Reconcile only releases already-journalled orphan freeze claims. It does not
// repeat creation, adopt consistency, or turn an interrupted task into success.
// Read external intent first: inventory probing can wait on a frozen origin.
func (s *RootService) Reconcile(ctx context.Context) error {
	if err := (sandboxboot.MaintenanceStore{}).CheckNoPending(); err != nil {
		return err
	}
	if err := s.reconcileRootRestore(ctx); err != nil {
		return err
	}
	st, _, err := s.owner.load()
	if err != nil {
		return err
	}
	pending := false
	var interrupted []string
	for _, record := range st.Records {
		pending = pending || freezePending(record.FreezeState)
		id := strings.TrimPrefix(record.TaskKey, "qs-point-")
		if record.Deletion != nil {
			id = record.Deletion.TaskID
		}
		raw, decodeError := hex.DecodeString(id)
		if decodeError != nil || len(raw) != 32 {
			continue
		} // Native probes have no signed task.
		task, err := s.workflow.tasks.Peek(id)
		if os.IsNotExist(err) {
			continue
		} // Terminal task history may have been pruned.
		if err != nil {
			return err
		}
		if task.State != "queued" && task.State != "running" {
			continue
		}
		matched := record.Deletion == nil && rootPointTaskMatches(task, record) || record.Deletion != nil && record.Deletion.RestoreTaskID == "" && rootDeleteTaskMatches(task, record)
		if record.Deletion != nil && record.Deletion.RestoreTaskID != "" {
			intent, _, e := (sandboxboot.RestoreStore{}).Load()
			if e != nil {
				return e
			}
			root, e := currentRoot()
			if e != nil {
				return e
			}
			matched = intent != nil && record.Deletion.RestoreTaskID == intent.TaskID && record.Restoration != nil && record.Restoration.TaskID == intent.TaskID && cleanupTaskBinding(task, *intent, root)
		}
		if !matched {
			return errors.New("ROOT_RECOVERY_TASK_OWNER_CHANGED")
		}
		interrupted = append(interrupted, id)
	}
	if !pending && len(interrupted) == 0 {
		return nil
	}
	err = s.workflow.tasks.WithHostLease(ctx, func(ctx context.Context) error { return s.owner.ThawOrphans(ctx) })
	if err != nil {
		return err
	}
	// The owning guard must have released the same host lease first. Reuse
	// Manager's observation-only interruption protocol; no success inference or
	// automatic acknowledgement/replay. A live worker still makes this busy.
	for _, id := range interrupted {
		if _, err = s.workflow.tasks.Reconcile(ctx, id, false, true); err != nil {
			return err
		}
	}
	s.Monitor.Invalidate()
	return nil
}

func rootPointTaskMatches(task execution.Task, record SystemPoint) bool {
	return rootTaskMatches(task, record, "create")
}

func rootDeleteTaskMatches(task execution.Task, record SystemPoint) bool {
	var p pointParameters
	if json.Unmarshal(task.Plan.Request.Parameters, &p) == nil && p.RootExitTaskID != "" {
		return stoppedDeleteTaskMatches(task, record, p.RootExitTaskID, p.RootBootID)
	}
	return record.Deletion != nil && task.ID == record.Deletion.TaskID && rootTaskMatches(task, record, "delete") &&
		json.Unmarshal(task.Plan.Request.Parameters, &p) == nil && p.Draft.PointID == record.Point.ID &&
		p.Point != nil && p.Point.ID == record.Point.ID && p.Point.SourceID == record.Volume.ID && p.Point.Scope == "root_overlay" && p.Point.Owner == "system"
}

func rootTaskMatches(task execution.Task, record SystemPoint, action string) bool {
	var p pointParameters
	return record.Root != nil && json.Unmarshal(task.Plan.Request.Parameters, &p) == nil &&
		task.Plan.Request.Action == "recovery-"+action && p.Draft.Action == action && p.Draft.Owner == "system" &&
		p.RootTaskID == record.Root.TaskID && p.RootBootID == record.FreezeBootID && p.Source.Kind == "root_overlay" &&
		p.Source.Owner == "system" && p.Source.ID == record.Volume.ID && p.Draft.SourceID == record.Volume.ID &&
		p.Source.ResourceID == "lv:"+record.Volume.UUID && len(task.Plan.Request.Targets) == 1 &&
		task.Plan.Request.Targets[0].ID == p.Source.ResourceID && task.Plan.Request.Targets[0].Mode == "maintain"
}

func (s *RootService) Run(ctx context.Context, report func(error)) {
	viewCtx, stopView := context.WithCancel(ctx)
	viewDone := make(chan struct{})
	go func() { defer close(viewDone); s.Monitor.Run(viewCtx) }()
	defer func() { stopView(); <-viewDone }()
	tick := time.NewTicker(10 * time.Second)
	defer tick.Stop()
	for ctx.Err() == nil {
		attempt, cancel := context.WithTimeout(ctx, 30*time.Second)
		err := s.Reconcile(attempt)
		cancel()
		if err != nil && ctx.Err() == nil && report != nil {
			report(err)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
