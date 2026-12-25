package execution

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/lease"
)

func TestRebootWaitingBusinessStepSurvivesNestedCommandRecords(t *testing.T) {
	reader, req := fixture()
	m := New(reader, t.TempDir())
	done := make(chan struct{})
	task, err := m.Submit(context.Background(), plan(t, m, req), "nested-reboot-original", true, []Step{
		{Name: "prepare", Run: func(ctx context.Context) error {
			return lease.Run(ctx, "initialize command", func() error { return nil })
		}},
		{Name: "reboot", Run: func(ctx context.Context) error {
			return lease.Run(ctx, "persist boot selection", func() error { return nil })
		}, Reboot: func(context.Context) error { close(done); return nil }},
	})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("no reboot callback")
	}
	m.requestReboot(task.ID, func(context.Context) error { return errors.New("request unknown") })
	waiting, err := m.Peek(task.ID)
	if err != nil || waiting.Steps[1].Error == "" || waiting.Steps[3].Error != "" {
		t.Fatal(waiting, err)
	}
	restored := New(reader, m.dir)
	result, err := restored.ReconcileReboot(context.Background(), task.ID, req.Action, func(context.Context, Plan) (BootResult, error) { return BootResult{State: "succeeded"}, nil })
	if err != nil || result.State != "succeeded" || result.Steps[1].State != "succeeded" || result.Steps[2].State != "succeeded" || result.Steps[3].State != "succeeded" {
		t.Fatal(result, err)
	}
}
func TestRebootRejectsAmbiguousOrMissingWaitingCheckpoint(t *testing.T) {
	for _, steps := range [][]StepResult{{}, {{State: "succeeded"}}, {{State: "waiting"}, {State: "waiting"}}} {
		if _, err := waitingStep(Task{Steps: steps}); err == nil {
			t.Fatal("invalid checkpoint accepted", steps)
		}
	}
}

func waitingTask(t *testing.T) (*Manager, *testReader, Task) {
	t.Helper()
	reader, req := fixture()
	m := New(reader, t.TempDir())
	done := make(chan error, 1)
	id := ""
	task, err := m.Submit(context.Background(), plan(t, m, req), "reboot-durable-original", true, []Step{{Name: "保存启动选择并等待重启核实", Run: func(ctx context.Context) error { id = lease.TaskID(ctx); return nil }, Reboot: func(ctx context.Context) error {
		stored, err := m.Get(id)
		if err == nil && (stored.State != AwaitingReboot || stored.Steps[0].State != "waiting") {
			err = errors.New("reboot preceded durable waiting checkpoint")
		}
		if err == nil && lease.Held(ctx) {
			err = errors.New("reboot retained a closed write lease")
		}
		if err == nil {
			err = m.WithHostLease(ctx, func(context.Context) error { return nil })
		}
		done <- err
		return nil
	}}})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case err = <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("reboot callback not reached")
	}
	stored := wait(t, m, task.ID)
	if stored.State != AwaitingReboot {
		t.Fatal(stored)
	}
	return m, reader, stored
}

func TestRebootWaitPersistsAcrossManagersAndOnlyOwnerCanResolve(t *testing.T) {
	m, reader, task := waitingTask(t)
	restored := New(reader, m.dir)
	if _, err := restored.Submit(context.Background(), plan(t, restored, task.Plan.Request), "different-key-during-reboot", true, []Step{{Name: "must not run", Run: func(context.Context) error { t.Error("waiting task did not serialize writes"); return nil }}}); !errors.Is(err, ErrReview) {
		t.Fatal(err)
	}
	if next, err := restored.Reconcile(context.Background(), task.ID, true, true); err != nil || next.State != AwaitingReboot {
		t.Fatal("generic acknowledgement released reboot task", next, err)
	}
	if _, err := restored.ReconcileReboot(context.Background(), task.ID, "other-owner", func(context.Context, Plan) (BootResult, error) {
		t.Error("wrong owner verifier ran")
		return BootResult{}, nil
	}); err == nil {
		t.Fatal("owner mismatch accepted")
	}
	if next, err := restored.ReconcileReboot(context.Background(), task.ID, task.Plan.Request.Action, func(ctx context.Context, p Plan) (BootResult, error) {
		if !lease.Held(ctx) || p.Request.Action != task.Plan.Request.Action {
			t.Error("unbound boot verification")
		}
		return BootResult{State: "pending"}, nil
	}); err != nil || next.State != AwaitingReboot {
		t.Fatal(next, err)
	}
	if next, err := restored.ReconcileReboot(context.Background(), task.ID, task.Plan.Request.Action, func(context.Context, Plan) (BootResult, error) {
		return BootResult{}, errors.New("boot facts unavailable")
	}); err == nil || next.State != AwaitingReboot {
		t.Fatal(next, err)
	}
	complete, err := restored.ReconcileReboot(context.Background(), task.ID, task.Plan.Request.Action, func(context.Context, Plan) (BootResult, error) {
		return BootResult{State: "succeeded", Response: json.RawMessage(`{"bootId":"verified-new-boot"}`)}, nil
	})
	if err != nil || complete.State != "succeeded" || complete.Steps[0].State != "succeeded" {
		t.Fatal(complete, err)
	}
	if _, err = restored.ReconcileReboot(context.Background(), task.ID, task.Plan.Request.Action, func(context.Context, Plan) (BootResult, error) {
		t.Error("terminal reboot task verified twice")
		return BootResult{}, nil
	}); err != nil {
		t.Fatal(err)
	}
}

func TestLateRebootErrorCannotOverwriteVerifiedOutcome(t *testing.T) {
	for _, outcome := range []string{"succeeded", "failed"} {
		t.Run(outcome, func(t *testing.T) {
			m, reader, task := waitingTask(t)
			m.requestReboot(task.ID, func(context.Context) error {
				fresh := New(reader, m.dir)
				_, err := fresh.ReconcileReboot(context.Background(), task.ID, task.Plan.Request.Action, func(context.Context, Plan) (BootResult, error) {
					return BootResult{State: outcome, Reason: "confirmed base fallback"}, nil
				})
				if err != nil {
					t.Fatal(err)
				}
				return errors.New("late request transport error")
			})
			after, err := m.Get(task.ID)
			if err != nil || after.State != outcome {
				t.Fatal("late error overwrote reconciled outcome", after, err)
			}
		})
	}
}

func TestRebootErrorAndPanicKeepOriginalTaskWaiting(t *testing.T) {
	for _, mode := range []string{"error", "panic"} {
		t.Run(mode, func(t *testing.T) {
			m, _, task := waitingTask(t)
			m.requestReboot(task.ID, func(context.Context) error {
				if mode == "panic" {
					panic("injected reboot failure")
				}
				return errors.New("injected request failure")
			})
			after, err := m.Get(task.ID)
			if err != nil || after.State != AwaitingReboot || after.Error == "" || after.Steps[0].State != "waiting" {
				t.Fatal(after, err)
			}
		})
	}
}

func TestRebootNeverRunsWhenWaitingCheckpointCannotBeSaved(t *testing.T) {
	r, req := fixture()
	dir := filepath.Join(t.TempDir(), "tasks")
	m := New(r, dir)
	var calls atomic.Int32
	task, err := m.Submit(context.Background(), plan(t, m, req), "reboot-checkpoint-failure", true, []Step{{Name: "prepare before reboot", Run: func(context.Context) error { return os.Rename(dir, dir+"-moved") }, Reboot: func(context.Context) error { calls.Add(1); return nil }}})
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		m.mu.Lock()
		degraded := m.degraded
		m.mu.Unlock()
		if degraded != nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("checkpoint failure not observed")
		}
		time.Sleep(time.Millisecond)
	}
	if calls.Load() != 0 {
		t.Fatal("reboot ran without durable waiting record")
	}
	bytes, err := os.ReadFile(filepath.Join(dir+"-moved", task.ID+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var stored Task
	if err = json.Unmarshal(bytes, &stored); err != nil {
		t.Fatal(err)
	}
	if stored.State != "running" {
		t.Fatal(stored)
	}
}

func TestRebootBoundaryMustBeFinalStep(t *testing.T) {
	r, req := fixture()
	m := New(r, t.TempDir())
	_, err := m.Submit(context.Background(), plan(t, m, req), "invalid-reboot-ordering", true, []Step{{Name: "reboot", Run: func(context.Context) error { return nil }, Reboot: func(context.Context) error { t.Error("invalid reboot ran"); return nil }}, {Name: "after reboot", Run: func(context.Context) error { t.Error("post-reboot mutation ran"); return nil }}})
	if err == nil {
		t.Fatal("accepted writes after reboot boundary")
	}
}
