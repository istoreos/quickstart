package execution

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
)

type testReader struct {
	mu sync.Mutex
	s  inventory.Snapshot
}

func (r *testReader) Snapshot(context.Context, bool) inventory.Snapshot {
	r.mu.Lock()
	defer r.mu.Unlock()
	raw, _ := json.Marshal(r.s)
	var s inventory.Snapshot
	json.Unmarshal(raw, &s)
	return s
}
func fixture() (*testReader, writeguard.Request) {
	r := &testReader{s: inventory.Snapshot{ReadState: inventory.Fresh, TopologyRevision: "t1"}}
	for _, id := range []string{"blocks", "mounts", "swap", "applications"} {
		r.s.Sources = append(r.s.Sources, inventory.Source{ID: id, ReadState: inventory.Fresh})
	}
	r.s.Resources = []inventory.Resource{{ID: "disk:one", Kind: "disk", Revision: "r1", ReadState: inventory.Fresh, Identity: inventory.Identity{Reliable: true, Key: "serial:one"}, CurrentPath: "/dev/sdb"}}
	return r, writeguard.Request{Action: "test-fixed-operation", Targets: []writeguard.Target{{ID: "disk:one", Mode: "erase"}}, Parameters: json.RawMessage(`{}`)}
}
func wait(t *testing.T, m *Manager, id string) Task {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		task, err := m.Get(id)
		if err != nil {
			t.Fatal(err)
		}
		if task.State != "queued" && task.State != "running" {
			return task
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("task stuck")
	return Task{}
}
func plan(t *testing.T, m *Manager, r writeguard.Request) Plan {
	t.Helper()
	p, err := m.Preflight(context.Background(), r, true)
	if err != nil {
		t.Fatal(err)
	}
	return p
}
func TestTerminalResultAllowsImmediateNextOperation(t *testing.T) {
	r, req := fixture()
	m := New(r, t.TempDir())
	p := plan(t, m, req)
	for i := 0; i < 32; i++ {
		fail := i%2 == 1
		task, err := m.Submit(context.Background(), p, fmt.Sprintf("terminal-next-%d", i), true, []Step{{Name: "bounded test operation", Run: func(context.Context) error {
			if fail {
				return errors.New("expected test refusal")
			}
			return nil
		}}})
		if err != nil {
			t.Fatal("terminal result preceded lease release", i, err)
		}
		done := wait(t, m, task.ID)
		want := "succeeded"
		if fail {
			want = "failed"
		}
		if done.State != want {
			t.Fatal(done)
		}
	}
}
func TestPreflightZeroSideEffectsAndApplyRevalidation(t *testing.T) {
	r, req := fixture()
	dir := filepath.Join(t.TempDir(), "not-created")
	m := New(r, dir)
	p := plan(t, m, req)
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("preflight wrote journal")
	}
	ran := false
	steps := []Step{{Name: "erase", Run: func(context.Context) error { ran = true; return nil }}}
	for _, change := range []string{"identity", "revision", "capability", "permission", "expiry", "signature"} {
		t.Run(change, func(t *testing.T) {
			local := p
			r.mu.Lock()
			r.s.Resources[0].Identity.Key = "serial:one"
			r.s.Resources[0].Revision = "r1"
			r.mu.Unlock()
			allowed := true
			switch change {
			case "identity":
				r.s.Resources[0].Identity.Reliable = false
				defer func() { r.s.Resources[0].Identity.Reliable = true }()
			case "revision":
				r.s.Resources[0].Revision = "r2"
			case "capability":
				local.Request.Capabilities = []string{"ext4"}
			case "permission":
				allowed = false
			case "expiry":
				local.ExpiresAt = time.Now().Add(-time.Minute)
				local.Signature = m.sign(local)
			case "signature":
				local.Request.Action = "tampered"
			}
			if _, err := m.Submit(context.Background(), local, "revalidate-"+change, allowed, steps); err == nil {
				t.Fatal("changed plan accepted")
			}
			if ran {
				t.Fatal("write before validation")
			}
		})
	}
}
func TestFailureStopsRemainingStepsAndPersistsPartialResult(t *testing.T) {
	r, req := fixture()
	m := New(r, t.TempDir())
	var calls []string
	steps := []Step{{Name: "partition", Run: func(context.Context) error { calls = append(calls, "partition"); return nil }}, {Name: "mkfs", Run: func(context.Context) error { calls = append(calls, "mkfs"); return errors.New("injected failure") }}, {Name: "mount", Run: func(context.Context) error { calls = append(calls, "mount"); return nil }}}
	task, err := m.Submit(context.Background(), plan(t, m, req), "failure-on-second", true, steps)
	if err != nil {
		t.Fatal(err)
	}
	done := wait(t, m, task.ID)
	if len(calls) != 2 || done.State != "failed" || done.Steps[0].State != "succeeded" || done.Steps[1].State != "failed" || done.Steps[2].State != "not-run" {
		t.Fatal(calls, done)
	}
	reopened := New(r, m.dir)
	loaded, err := reopened.Get(task.ID)
	if err != nil || loaded.State != "failed" {
		t.Fatal(loaded, err)
	}
}
func TestIdempotencyDetachedLifetimeAndHostLock(t *testing.T) {
	r, req := fixture()
	dir := t.TempDir()
	m := New(r, dir)
	p := plan(t, m, req)
	started := make(chan struct{})
	release := make(chan struct{})
	var writes atomic.Int32
	steps := []Step{{Name: "write", Run: func(ctx context.Context) error { writes.Add(1); close(started); <-release; return ctx.Err() }}}
	ctx, cancel := context.WithCancel(context.Background())
	task, err := m.Submit(ctx, p, "same-key-123", true, steps)
	if err != nil {
		t.Fatal(err)
	}
	<-started
	cancel()
	replay, err := m.Submit(context.Background(), p, "same-key-123", true, steps)
	if err != nil || replay.ID != task.ID {
		t.Fatal(replay, err)
	}
	req.Parameters = json.RawMessage(`{"different":true}`)
	conflict := plan(t, m, req)
	if _, err = m.Submit(context.Background(), conflict, "same-key-123", true, steps); err == nil {
		t.Fatal("idempotency conflict accepted")
	}
	other := New(r, dir)
	if _, err = other.Submit(context.Background(), plan(t, other, req), "other-key-456", true, steps); !errors.Is(err, ErrBusy) {
		t.Fatal("host writer bypassed lock", err)
	}
	close(release)
	done := wait(t, m, task.ID)
	if done.State != "succeeded" || writes.Load() != 1 {
		t.Fatal(done, writes.Load())
	}
	// Reopening and replaying the original key returns the stored task despite a
	// new signing key. It never reruns the destructive step.
	reopened := New(r, dir)
	if _, err = reopened.Submit(context.Background(), p, "same-key-123", true, steps); err != nil {
		t.Fatal(err)
	}
	if writes.Load() != 1 {
		t.Fatal("replayed after restart")
	}
}
func TestJournalRefusalLimitsAndInterruptedReconciliation(t *testing.T) {
	r, req := fixture()
	dir := t.TempDir()
	m := New(r, dir)
	p := plan(t, m, req)
	ran := false
	steps := []Step{{Name: "write", Run: func(context.Context) error { ran = true; return nil }}}
	task := Task{ID: hash("crashed-task"), Digest: hash(req), Plan: p, State: "running", Steps: []StepResult{{Name: "erase", State: "running"}, {Name: "mount", State: "pending"}}}
	if err := m.save(task); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Submit(context.Background(), p, "next-task-123", true, steps); !errors.Is(err, ErrReview) {
		t.Fatal(err)
	}
	observed, err := m.Reconcile(context.Background(), task.ID, false, true)
	if err != nil || observed.State != "interrupted" || observed.Steps[0].State != "unknown" || observed.ObservedTopology != "t1" {
		t.Fatal(observed, err)
	}
	if _, err = m.Reconcile(context.Background(), task.ID, true, true); err != nil {
		t.Fatal(err)
	}
	m.maxRecords = 1
	if _, err = m.Submit(context.Background(), p, "history-full-123", true, steps); err == nil {
		t.Fatal("full journal accepted")
	}
	if ran {
		t.Fatal("ran despite journal refusal")
	}
	unsafe := filepath.Join(t.TempDir(), "symlink")
	if err = os.Symlink(dir, unsafe); err != nil {
		t.Fatal(err)
	}
	bad := New(r, unsafe)
	if _, err = bad.Submit(context.Background(), plan(t, bad, req), "unsafe-path-123", true, steps); err == nil {
		t.Fatal("symlink journal accepted")
	}
}

// Kill a real worker process after a filesystem write but before its outcome
// can be committed. The parent must observe uncertainty, never replay the write.
func TestCrashAfterWriteBeforeOutcome(t *testing.T) {
	if dir := os.Getenv("STORAGE_TASK_CRASH_DIR"); dir != "" {
		r, req := fixture()
		m := New(r, dir)
		p := plan(t, m, req)
		_, err := m.Submit(context.Background(), p, "crash-window-123", true, []Step{{Name: "write", Run: func(context.Context) error {
			if err := os.WriteFile(filepath.Join(dir, "effect"), []byte("once"), 0600); err != nil {
				return err
			}
			os.Exit(73)
			return nil
		}}})
		if err != nil {
			t.Fatal(err)
		}
		select {}
	}
	dir := t.TempDir()
	cmd := exec.Command(os.Args[0], "-test.run=^TestCrashAfterWriteBeforeOutcome$")
	cmd.Env = append(os.Environ(), "STORAGE_TASK_CRASH_DIR="+dir)
	err := cmd.Run()
	if exit, ok := err.(*exec.ExitError); !ok || exit.ExitCode() != 73 {
		t.Fatal("child did not crash in window", err)
	}
	r, req := fixture()
	m := New(r, dir)
	tasks, err := m.List()
	if err != nil || len(tasks) != 1 || tasks[0].Steps[0].State != "running" {
		t.Fatal(tasks, err)
	}
	ran := false
	steps := []Step{{Name: "write", Run: func(context.Context) error { ran = true; return nil }}}
	if _, err = m.Submit(context.Background(), plan(t, m, req), "another-key-123", true, steps); !errors.Is(err, ErrReview) {
		t.Fatal(err)
	}
	task, err := m.Reconcile(context.Background(), tasks[0].ID, false, true)
	if err != nil || task.Steps[0].State != "unknown" {
		t.Fatal(task, err)
	}
	if ran {
		t.Fatal("replayed after crash")
	}
	raw, err := os.ReadFile(filepath.Join(dir, "effect"))
	if err != nil || string(raw) != "once" {
		t.Fatal("original effect changed")
	}
}

func TestInsufficientJournalCapacityRefusesBeforeEffects(t *testing.T) {
	r, req := fixture()
	m := New(r, t.TempDir())
	m.minFreeBytes = 1 << 63
	ran := false
	_, err := m.Submit(context.Background(), plan(t, m, req), "no-capacity-123", true, []Step{{Name: "write", Run: func(context.Context) error { ran = true; return nil }}})
	if err == nil || ran {
		t.Fatal("capacity refusal failed", err, ran)
	}
}

func TestFailureStopsOrdinaryCommandsButJournalsOwnedCleanup(t *testing.T) {
	r, req := fixture()
	m := New(r, t.TempDir())
	p := plan(t, m, req)
	var cleaned, continued bool
	original := errors.New("original backup failed")
	task, err := m.Submit(context.Background(), p, "owned-cleanup-after-failure", true, []Step{{Name: "owner lifetime", Run: func(ctx context.Context) error {
		err := lease.Run(ctx, "engine failed", func() error { return original })
		_ = lease.Run(ctx, "ordinary later command", func() error { continued = true; return nil })
		cleanup := lease.Run(lease.ForCleanup(context.WithoutCancel(ctx)), "release exact owned view", func() error { cleaned = true; return nil })
		return errors.Join(err, cleanup)
	}}})
	if err != nil {
		t.Fatal(err)
	}
	done := wait(t, m, task.ID)
	if done.State != "failed" || continued || !cleaned {
		t.Fatal(done.State, continued, cleaned)
	}
	if len(done.Steps) != 3 || done.Steps[1].Error != original.Error() || done.Steps[2].Name != "release exact owned view" || done.Steps[2].State != "succeeded" {
		t.Fatal(done.Steps)
	}
}

func TestLegacyCommandStagesSurviveSwallowedFailure(t *testing.T) {
	r, req := fixture()
	m := New(r, t.TempDir())
	mountRan := false
	task, err := m.Submit(context.Background(), plan(t, m, req), "legacy-stages-123", true, []Step{{Name: "legacy-format", Run: func(ctx context.Context) error {
		if err := lease.Run(ctx, "partition", func() error { return nil }); err != nil {
			return err
		}
		_ = lease.Run(ctx, "mkfs", func() error { return errors.New("failed mkfs") })
		_ = lease.Run(ctx, "mount", func() error { mountRan = true; return nil })
		return nil // The old caller mistakenly swallowed the command error.
	}, Response: func() json.RawMessage { return json.RawMessage(`{"success":0}`) }}, {Name: "verify-and-use", Run: func(context.Context) error { t.Error("later phase ran"); return nil }}})
	if err != nil {
		t.Fatal(err)
	}
	done := wait(t, m, task.ID)
	if done.State != "failed" || mountRan || len(done.Response) != 0 || len(done.Steps) != 4 || done.Steps[1].State != "not-run" || done.Steps[2].State != "succeeded" || done.Steps[3].State != "failed" {
		t.Fatal(done, mountRan)
	}
}
func TestStaleReconciliationCannotReleaseInterruption(t *testing.T) {
	r, req := fixture()
	m := New(r, t.TempDir())
	task := Task{ID: hash("stale-reconcile"), Digest: hash(req), State: "running", Plan: plan(t, m, req)}
	if err := m.save(task); err != nil {
		t.Fatal(err)
	}
	r.s.ReadState = inventory.Stale
	if _, err := m.Reconcile(context.Background(), task.ID, true, true); err == nil {
		t.Fatal("stale observation released task")
	}
	kept, err := m.Get(task.ID)
	if err != nil || kept.State != "running" {
		t.Fatal(kept, err)
	}
}

func TestPartialFailureRetainsNewDescendantFacts(t *testing.T) {
	r, req := fixture()
	m := New(r, t.TempDir())
	task, err := m.Submit(context.Background(), plan(t, m, req), "new-child-123", true, []Step{{Name: "partition", Run: func(context.Context) error {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.s.Resources = append(r.s.Resources, inventory.Resource{ID: "new-part", Kind: "partition", CurrentPath: "/dev/sdb1", Parents: []string{"disk:one"}, ReadState: inventory.Fresh})
		return nil
	}}, {Name: "mkfs", Run: func(context.Context) error { return errors.New("failed") }}})
	if err != nil {
		t.Fatal(err)
	}
	done := wait(t, m, task.ID)
	found := false
	for _, resource := range done.ObservedResources {
		if resource.ID == "new-part" {
			found = true
		}
	}
	if !found {
		t.Fatal("new partition residual omitted", done)
	}
	if task.Steps[0].State != "pending" {
		t.Fatal("submitted response mutated with worker state")
	}
}

func TestFinalReadFailureDoesNotClaimSuccess(t *testing.T) {
	r, req := fixture()
	m := New(r, t.TempDir())
	p := plan(t, m, req)
	task, err := m.Submit(context.Background(), p, "final-read-failure-123", true, []Step{{Name: "write", Run: func(context.Context) error {
		r.mu.Lock()
		r.s.ReadState = inventory.Unavailable
		r.mu.Unlock()
		return nil
	}, Response: func() json.RawMessage { return json.RawMessage(`{"success":0}`) }}, m.VerificationStep(p.Check)})
	if err != nil {
		t.Fatal(err)
	}
	done := wait(t, m, task.ID)
	if done.State != "interrupted" || len(done.Response) != 0 || done.Steps[0].State != "succeeded" || done.Steps[1].State != "failed" {
		t.Fatal(done)
	}
}
func TestMaximumAcceptedTargetsFitBoundedCommandJournal(t *testing.T) {
	r, req := fixture()
	base := r.s.Resources[0]
	r.s.Resources = nil
	req.Targets = nil
	for i := 0; i < 32; i++ {
		resource := base
		resource.ID = fmt.Sprint("disk:", i)
		resource.CurrentPath = fmt.Sprint("/dev/lab", i)
		resource.Identity.Key = fmt.Sprint("serial:", i)
		r.s.Resources = append(r.s.Resources, resource)
		req.Targets = append(req.Targets, writeguard.Target{ID: resource.ID, Mode: "erase"})
	}
	m := New(r, t.TempDir())
	writes := 0
	task, err := m.Submit(context.Background(), plan(t, m, req), "maximum-target-journal", true, []Step{{Name: "legacy-create", Run: func(ctx context.Context) error {
		for i := 0; i < 32; i++ {
			for _, name := range []string{"清除签名", "创建分区表", "创建分区"} {
				if err := lease.Run(ctx, name, func() error { writes++; return nil }); err != nil {
					return err
				}
			}
		}
		for i := 0; i < 128; i++ {
			if err := lease.Run(ctx, "保存存储配置", func() error { writes++; return nil }); err != nil {
				return err
			}
		}
		return nil
	}}})
	if err != nil {
		t.Fatal(err)
	}
	done := wait(t, m, task.ID)
	if done.State != "succeeded" || writes != 224 || len(done.Steps) > 100 {
		t.Fatal(done.State, writes, len(done.Steps))
	}
	raw, err := os.ReadFile(filepath.Join(m.dir, task.ID+".json"))
	if err != nil || len(raw) >= recordLimit {
		t.Fatal("bounded journal failed", len(raw), err)
	}
	if done.Steps[len(done.Steps)-1].CommandsSucceeded != 128 {
		t.Fatal("group lost completed outcomes")
	}
}
