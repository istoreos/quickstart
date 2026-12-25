package execution

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

func TestCancellationReservesKeyAgainstLateSubmissionAcrossRestart(t *testing.T) {
	reader, req := fixture()
	dir := t.TempDir()
	manager := New(reader, dir)
	preview := plan(t, manager, req)
	if _, err := manager.CancelUnaccepted("pending-123", false); err == nil {
		t.Fatal("unauthorized cancellation accepted")
	}
	cancelled, err := manager.CancelUnaccepted("pending-123", true)
	if err != nil || cancelled.Plan.Request.Action != "cancelled-submission" {
		t.Fatal(cancelled, err)
	}
	var writes atomic.Int32
	for _, instance := range []*Manager{manager, New(reader, dir)} {
		_, err = instance.Submit(context.Background(), preview, "pending-123", true, []Step{{Name: "write", Run: func(context.Context) error { writes.Add(1); return nil }}})
		if err == nil || !strings.Contains(err.Error(), "IDEMPOTENCY_CONFLICT") {
			t.Fatal("late submission was not rejected", err)
		}
	}
	if writes.Load() != 0 {
		t.Fatal("cancelled request executed")
	}
}
func TestAcceptedTaskIsNeverCancelledAndConcurrentArrivalExecutesAtMostOnce(t *testing.T) {
	for i := 0; i < 12; i++ {
		reader, req := fixture()
		manager := New(reader, t.TempDir())
		preview := plan(t, manager, req)
		var writes atomic.Int32
		var group sync.WaitGroup
		group.Add(2)
		go func() { defer group.Done(); _, _ = manager.CancelUnaccepted("arrival-123", true) }()
		go func() {
			defer group.Done()
			_, _ = manager.Submit(context.Background(), preview, "arrival-123", true, []Step{{Name: "write", Run: func(context.Context) error { writes.Add(1); return nil }}})
		}()
		group.Wait()
		task, err := manager.LookupKey("arrival-123")
		if err != nil {
			t.Fatal(err)
		}
		if task.Plan.Request.Action == "cancelled-submission" {
			if writes.Load() != 0 {
				t.Fatal("cancelled intent wrote")
			}
			continue
		}
		task = wait(t, manager, task.ID)
		again, err := manager.CancelUnaccepted("arrival-123", true)
		if err != nil || again.ID != task.ID || again.State != "succeeded" || writes.Load() != 1 {
			t.Fatal(task, again, err, writes.Load())
		}
	}
}
