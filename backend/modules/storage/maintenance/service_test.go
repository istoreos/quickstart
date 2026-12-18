package maintenance

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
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
	_ = json.Unmarshal(raw, &s)
	return s
}

type testProvider struct {
	mu             sync.Mutex
	started        int
	report         Report
	startErr, busy error
}

func (p *testProvider) Read(context.Context, inventory.Resource) (Report, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.report, nil
}
func (p *testProvider) Poll(ctx context.Context, r inventory.Resource, _ Report) (Report, error) {
	return p.Read(ctx, r)
}
func (p *testProvider) Busy(context.Context, inventory.Snapshot, Binding) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.busy
}
func (p *testProvider) Start(context.Context, inventory.Resource, string) (Report, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.started++
	return p.report, p.startErr
}
func fixture(t *testing.T) (*Service, *testReader, *testProvider) {
	t.Helper()
	r := &testReader{s: inventory.Snapshot{ReadState: inventory.Fresh, Resources: []inventory.Resource{{ID: "disk:one", Kind: "disk", Revision: "r1", ReadState: inventory.Fresh, Identity: inventory.Identity{Reliable: true, Key: "serial:one"}, CurrentPath: "/dev/sdb"}}, Capabilities: []inventory.Capability{{Feature: "smart", State: "ready"}}}}
	for _, id := range []string{"blocks", "mounts", "swap", "applications"} {
		r.s.Sources = append(r.s.Sources, inventory.Source{ID: id, ReadState: inventory.Fresh})
	}
	p := &testProvider{report: Report{State: "completed", Message: "actual test result"}}
	dir, e := os.MkdirTemp("/tmp", "quickstart-maintenance-test-*")
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	s := New(r, execution.New(r, filepath.Join(dir, "tasks")), p, filepath.Join(dir, "maintenance.json"))
	s.poll = time.Millisecond
	return s, r, p
}
func waitTask(t *testing.T, s *Service, id string) execution.Task {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		task, e := s.tasks.Get(id)
		if e != nil {
			t.Fatal(e)
		}
		if task.State != "queued" && task.State != "running" {
			return task
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("task stuck")
	return execution.Task{}
}
func TestMaintenanceUsesDurableTaskAndRetainsHistoryAcrossInstances(t *testing.T) {
	s, _, p := fixture(t)
	ctx := context.Background()
	preview, e := s.Preview(ctx, "disk:one", "short", true)
	if e != nil {
		t.Fatal(e)
	}
	in := Apply{Preview: preview, Key: "maintenance-same-key", Confirm: "serial:one"}
	task, e := s.Apply(ctx, in, true)
	if e != nil {
		t.Fatal(e)
	}
	if task = waitTask(t, s, task.ID); task.State != "succeeded" {
		t.Fatal(task)
	}
	again, e := s.Apply(ctx, in, true)
	if e != nil || again.ID != task.ID || p.started != 1 {
		t.Fatal(again, e, p.started)
	}
	reopened := New(s.reader, s.tasks, p, s.store.Path)
	st, e := reopened.State()
	if e != nil || len(st.Samples) != 1 || st.Samples[0].Report.State != "completed" || len(st.Active) != 0 {
		t.Fatal(st, e)
	}
}
func TestUnknownAcceptanceNeverReplaysAndRemainsReserved(t *testing.T) {
	s, _, p := fixture(t)
	p.report = Report{State: "unknown", Message: "connection lost"}
	p.startErr = errors.New("unknown acceptance")
	preview, e := s.Preview(context.Background(), "disk:one", "short", true)
	if e != nil {
		t.Fatal(e)
	}
	in := Apply{Preview: preview, Key: "unknown-acceptance-key", Confirm: "serial:one"}
	task, e := s.Apply(context.Background(), in, true)
	if e != nil {
		t.Fatal(e)
	}
	if waitTask(t, s, task.ID).State != "failed" {
		t.Fatal("not failed")
	}
	if _, e = s.Apply(context.Background(), in, true); e != nil {
		t.Fatal(e)
	}
	st, e := s.State()
	if e != nil || len(st.Active) != 1 || p.started != 1 {
		t.Fatal(st, e, p.started)
	}
	p.mu.Lock()
	p.report = Report{State: "completed", Message: "device result observed"}
	p.mu.Unlock()
	if _, e = s.Refresh(context.Background(), "disk:one", true); e != nil {
		t.Fatal(e)
	}
	st, _ = s.State()
	if len(st.Active) != 0 {
		t.Fatal(st)
	}
}
func TestCapabilitiesPermissionsIdentityAndConfirmationAreIndependent(t *testing.T) {
	s, r, p := fixture(t)
	ctx := context.Background()
	if _, e := s.Preview(ctx, "disk:one", "short", false); e == nil {
		t.Fatal("permission bypass")
	}
	preview, e := s.Preview(ctx, "disk:one", "short", true)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.Apply(ctx, Apply{Preview: preview, Key: "bad-confirm-key", Confirm: "other"}, true); e == nil {
		t.Fatal("bad confirmation")
	}
	r.mu.Lock()
	r.s.Resources[0].Identity.Key = "serial:replacement"
	r.mu.Unlock()
	if _, e = s.Apply(ctx, Apply{Preview: preview, Key: "changed-source-key", Confirm: "serial:one"}, true); e == nil {
		t.Fatal("replacement accepted")
	}
	if p.started != 0 {
		t.Fatal("device touched")
	}
	r.mu.Lock()
	r.s.Capabilities = nil
	r.mu.Unlock()
	if _, e = s.Preview(ctx, "disk:one", "short", true); e == nil {
		t.Fatal("missing tool accepted")
	}
}
func TestDueScheduleDefersConflictThenRunsOnceWithoutBrowser(t *testing.T) {
	s, _, p := fixture(t)
	ctx := context.Background()
	now := time.Now().UTC()
	st, e := s.SaveSchedule(ctx, Schedule{Binding: Binding{ID: "disk:one"}, Action: "short", IntervalHours: 24, NextAt: now, Enabled: true}, true)
	if e != nil {
		t.Fatal(e)
	}
	p.busy = errors.New("MD rebuilding")
	if e = s.Tick(ctx, now.Add(time.Second)); e != nil {
		t.Fatal(e)
	}
	st, _ = s.State()
	if st.Schedules[0].Deferred == "" || p.started != 0 {
		t.Fatal(st)
	}
	p.busy = nil
	if e = s.Tick(ctx, now.Add(2*time.Second)); e != nil {
		t.Fatal(e)
	}
	key := "maintenance-" + st.Schedules[0].ID + "-" + st.Schedules[0].NextAt.UTC().Format("20060102T150405")
	task, e := s.tasks.LookupKey(key)
	if e != nil {
		t.Fatal(e)
	}
	waitTask(t, s, task.ID)
	if e = s.Tick(ctx, now.Add(3*time.Second)); e != nil {
		t.Fatal(e)
	}
	if p.started != 1 {
		t.Fatal("schedule replayed", p.started)
	}
	st, _ = s.State()
	if st.Schedules[0].LastTask != task.ID || !st.Schedules[0].NextAt.After(now) {
		t.Fatal(st)
	}
}

func TestActiveLimitCannotPoisonDurableState(t *testing.T) {
	s, _, _ := fixture(t)
	if e := s.update(func(st *State) error {
		for i := 0; i < 32; i++ {
			st.Active = append(st.Active, Active{Binding: Binding{ID: fmt.Sprint(i)}})
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}
	if e := s.update(func(st *State) error { st.Active = append(st.Active, Active{Binding: Binding{ID: "33"}}); return nil }); e == nil {
		t.Fatal("accepted 33rd reservation")
	}
	st, e := s.State()
	if e != nil || len(st.Active) != 32 {
		t.Fatal(st, e)
	}
}
func TestUnsupportedAbortIsRejectedBeforeAnyDeviceCommand(t *testing.T) {
	s, _, p := fixture(t)
	if _, e := s.Preview(context.Background(), "disk:one", "abort", true); e == nil {
		t.Fatal("unimplemented abort admitted")
	}
	if p.started != 0 {
		t.Fatal(p.started)
	}
}

func TestUnsupportedTransportCannotProveFirmwareIdle(t *testing.T) {
	r := inventory.Resource{Kind: "disk"}
	if idleProof(r, Report{State: "unsupported"}) {
		t.Fatal("lost transport released an unknown firmware operation")
	}
	if idleProof(r, Report{State: "sleeping", SelfState: "completed", OfflineState: "completed"}) {
		t.Fatal("sleeping device treated as idle")
	}
}
