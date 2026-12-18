package inventory

import (
	"context"
	"encoding/json"
	"github.com/istoreos/quickstart/backend/modules/storage/filebacking"
	"testing"
)

type canceledRangeHost struct {
	*fixtureHost
	duringRange     func(context.Context)
	afterCollection func()
}

func (h *canceledRangeHost) Output(ctx context.Context, tool string, args ...string) ([]byte, error) {
	if tool == "parted" && h.duringRange != nil {
		h.duringRange(ctx)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return h.fixtureHost.Output(ctx, tool, args...)
}
func (h *canceledRangeHost) FileImages() (map[string]filebacking.Image, error) {
	if h.afterCollection != nil {
		h.afterCollection()
	}
	return nil, nil
}
func cancellationHost() *canceledRangeHost {
	h := host(`{"blockdevices":[{"name":"sdb","kname":"sdb","path":"/dev/sdb","maj:min":"8:16","type":"disk","size":134217728,"serial":"cancel-test","pttype":"gpt"}]}`)
	h.tools["parted"] = true
	h.outputs["parted"] = "BYT;\n/dev/sdb:262144s:scsi:512:512:gpt:Fixture:;\n1:8192s:262110s:253919s:free;\n"
	return &canceledRangeHost{fixtureHost: h}
}
func assertCanceledView(t *testing.T, s Snapshot) {
	t.Helper()
	if s.ReadState == Fresh {
		t.Fatal("canceled caller received fresh write authority")
	}
	for _, r := range s.Resources {
		if r.ReadState == Fresh {
			t.Fatal("canceled caller received fresh resource", r.ID)
		}
		for _, op := range r.Operations {
			if op.Allowed {
				t.Fatal("canceled caller retained allowed operation", r.ID, op.Name)
			}
		}
	}
}
func TestCanceledRefreshDoesNotReplaceSharedInventory(t *testing.T) {
	h := cancellationHost()
	c := New(h)
	initial := c.Snapshot(context.Background(), true)
	if initial.ReadState != Fresh {
		t.Fatal(initial.ReadState, initial.Sources)
	}
	expected, _ := json.Marshal(initial)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	h.duringRange = func(context.Context) { cancel() }
	interrupted := c.Snapshot(ctx, true)
	h.duringRange = nil
	calls := len(h.calls)
	current := c.Snapshot(context.Background(), false)
	actual, _ := json.Marshal(current)
	if string(actual) != string(expected) {
		t.Fatalf("canceled refresh poisoned the next caller: got %s, want unchanged fresh snapshot", current.ReadState)
	}
	if len(h.calls) != calls {
		t.Fatal("fresh cache unexpectedly required another probe")
	}
	assertCanceledView(t, interrupted)
}
func TestCanceledCollectorWaiterDoesNotPoisonValidCaller(t *testing.T) {
	h := cancellationHost()
	c := New(h)
	initial := c.Snapshot(context.Background(), true)
	started := make(chan struct{})
	h.duringRange = func(ctx context.Context) { close(started); <-ctx.Done() }
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	canceled := make(chan Snapshot, 1)
	go func() { canceled <- c.Snapshot(ctx, true) }()
	<-started
	valid := make(chan Snapshot, 1)
	go func() { valid <- c.Snapshot(context.Background(), false) }()
	cancel()
	interrupted := <-canceled
	current := <-valid
	if current.ReadState != Fresh || current.TopologyRevision != initial.TopologyRevision {
		t.Fatal("valid waiting caller inherited canceled inventory", current.ReadState)
	}
	assertCanceledView(t, interrupted)
}
func TestCanceledFirstInventoryCannotSeedCache(t *testing.T) {
	h := cancellationHost()
	c := New(h)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	h.duringRange = func(context.Context) { cancel() }
	result := c.Snapshot(ctx, true)
	assertCanceledView(t, result)
	if result.ReadState != Unavailable || len(result.Resources) != 0 || c.last != nil {
		t.Fatal("partial first canceled inventory was published", result.ReadState)
	}
	h.duringRange = nil
	if s := c.Snapshot(context.Background(), false); s.ReadState != Fresh {
		t.Fatal("next active caller cannot collect fresh inventory", s.ReadState)
	}
}
func TestAlreadyCanceledRequestDoesNotProbeOrUseFreshCache(t *testing.T) {
	h := cancellationHost()
	c := New(h)
	c.Snapshot(context.Background(), true)
	calls := len(h.calls)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	assertCanceledView(t, c.Snapshot(ctx, false))
	if len(h.calls) != calls {
		t.Fatal("already canceled request started another probe")
	}
}

func TestLateCancellationCannotMutateRetainedCacheFacts(t *testing.T) {
	h := cancellationHost()
	c := New(h)
	initial := c.Snapshot(context.Background(), true)
	expected, _ := json.Marshal(initial)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	delete(h.outputs, "parted")
	h.afterCollection = cancel
	interrupted := c.Snapshot(ctx, true)
	assertCanceledView(t, interrupted)
	h.afterCollection = nil
	current := c.Snapshot(context.Background(), false)
	actual, _ := json.Marshal(current)
	if string(actual) != string(expected) {
		t.Fatal("canceled retention mutated cached facts even without publishing a snapshot")
	}
}
