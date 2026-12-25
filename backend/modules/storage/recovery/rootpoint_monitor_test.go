package recovery

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
)

func rootMonitorFixture() Status {
	return Status{Sources: []Source{{Owner: "system", ID: "root", Kind: "root_overlay", Coverage: []string{"root only"}, BlockedActions: map[string]string{"restore": "closed"}}}, Points: []Point{{ID: strings.Repeat("a", 32), Owner: "system", SourceID: "root", Scope: "root_overlay", State: "available", Consistency: "filesystem"}, {ID: strings.Repeat("b", 32), Owner: "system", SourceID: "root", Scope: "root_overlay", State: "unverified", Consistency: "unknown"}}, Retention: retention}
}

func TestRootPointStatusIsDetachedAndNeverSamplesOnRead(t *testing.T) {
	calls := 0
	m := newRootPointMonitor(func(context.Context) (Status, error) { calls++; return rootMonitorFixture(), nil })
	for i := 0; i < 20; i++ {
		if m.Status().ReadState == inventory.Fresh {
			t.Fatal("unobserved cache fresh")
		}
	}
	if calls != 0 {
		t.Fatal("GET sampled root", calls)
	}
	m.refresh(context.Background())
	first := m.Status()
	first.Sources[0].BlockedActions["restore"] = ""
	first.Sources[0].Coverage[0] = "foreign"
	first.Points[0].State = "deleted"
	second := m.Status()
	if second.Sources[0].BlockedActions["restore"] != "closed" || second.Sources[0].Coverage[0] != "root only" || second.Points[0].State != "available" || calls != 1 {
		t.Fatal(second, calls)
	}
}

func TestRootPointStatusRetainsRowsButNeverAuthorityOnFailureOrExpiry(t *testing.T) {
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	var failure error
	m := newRootPointMonitor(func(context.Context) (Status, error) { return rootMonitorFixture(), failure })
	m.now = func() time.Time { return now }
	m.refresh(context.Background())
	if m.Status().ReadState != inventory.Fresh {
		t.Fatal("complete observation not published")
	}
	failure = errors.New("SOURCE_UNKNOWN: blocks")
	m.refresh(context.Background())
	stale := m.Status()
	if len(stale.Points) != 2 || stale.ReadState != inventory.Stale || stale.Sources[0].Reason == "" || stale.Points[0].State != "unknown" || stale.Points[1].State != "unverified" || stale.Points[1].Consistency != "unknown" {
		t.Fatal(stale)
	}
	failure = nil
	m.refresh(context.Background())
	now = now.Add(91 * time.Second)
	if expired := m.Status(); expired.ReadState != inventory.Stale || len(expired.Points) != 2 || expired.Points[0].State != "unknown" {
		t.Fatal(expired)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	m.refresh(ctx)
	if m.Status().ReadState == inventory.Fresh {
		t.Fatal("cancelled observation published as fresh")
	}
}

func TestRootPointWorkerIsLazyAndPollingDoesNotWaitOrMultiplyWork(t *testing.T) {
	var calls atomic.Int32
	entered, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	m := newRootPointMonitor(func(ctx context.Context) (Status, error) {
		calls.Add(1)
		close(entered)
		select {
		case <-release:
			return rootMonitorFixture(), nil
		case <-ctx.Done():
			return Status{}, ctx.Err()
		}
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { defer close(done); m.Run(ctx) }()
	select {
	case <-entered:
		t.Fatal("unopened panel sampled root")
	case <-time.After(20 * time.Millisecond):
	}
	_ = m.Status()
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("worker did not observe interest")
	}
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			v := m.Status()
			if v.ReadState == inventory.Fresh {
				t.Error("blocked observation presented as complete")
			}
		}()
	}
	waited := make(chan struct{})
	go func() { wg.Wait(); close(waited) }()
	select {
	case <-waited:
	case <-time.After(time.Second):
		t.Fatal("GET waited for root sampling")
	}
	close(release)
	for until := time.Now().Add(time.Second); time.Now().Before(until) && m.Status().ReadState != inventory.Fresh; {
		time.Sleep(time.Millisecond)
	}
	if m.Status().ReadState != inventory.Fresh || calls.Load() != 1 {
		t.Fatal(m.Status(), calls.Load())
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("worker outlived lifecycle")
	}
}
