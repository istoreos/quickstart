package service

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/istoreos/quickstart/backend/models"
)

func awaitPolicySignal(t *testing.T, signal <-chan struct{}) {
	t.Helper()
	select {
	case <-signal:
	case <-time.After(3 * time.Second):
		t.Fatal("policy fixture deadline")
	}
}
func TestPolicyWorkerOwnsAcceptedCycleAfterCloseAndWaitCancellation(t *testing.T) {
	var worker policyWorker
	started, stopped, release := make(chan struct{}), make(chan struct{}), make(chan struct{})
	if !worker.start(func(stop <-chan struct{}) { close(started); <-stop; close(stopped); <-release }) {
		t.Fatal("not started")
	}
	awaitPolicySignal(t, started)
	worker.close()
	worker.close()
	awaitPolicySignal(t, stopped)
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if !errors.Is(worker.wait(cancelled), context.Canceled) {
		t.Fatal("wait discarded in-progress worker")
	}
	if worker.start(func(<-chan struct{}) { t.Error("started after close") }) {
		t.Fatal("reopened")
	}
	close(release)
	ctx, finish := context.WithTimeout(context.Background(), 3*time.Second)
	defer finish()
	if err := worker.wait(ctx); err != nil {
		t.Fatal(err)
	}
	if err := worker.wait(cancelled); err != nil {
		t.Fatal("joined worker must stay joined", err)
	}
	var unused policyWorker
	unused.close()
	if err := unused.wait(cancelled); err != nil {
		t.Fatal(err)
	}
}
func TestQuotaCollectorCloseWaitsCurrentSampleAndNeverStartsAnotherCycle(t *testing.T) {
	module := NewTrafficInsightsModule(newTrafficInsightsFileStore(filepath.Join(t.TempDir(), "traffic.json")), nil)
	module.loaded = true
	module.document = emptyTrafficInsightsDocument()
	module.document.Quotas["mac:a"] = &models.TrafficQuota{DeviceID: "mac:a", Enabled: true, Period: "day", LimitBytes: 1 << 40, Action: "notify"}
	started, release := make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	module.AttachCollector(func(ctx context.Context) (*models.DeviceTrafficResponse, error) {
		calls.Add(1)
		close(started)
		<-release
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		return insightTraffic("mac:a", 100, 200), nil
	})
	awaitPolicySignal(t, started)
	module.CloseCollector()
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if !errors.Is(module.WaitCollector(cancelled), context.Canceled) {
		t.Fatal("sample was not retained")
	}
	close(release)
	ctx, finish := context.WithTimeout(context.Background(), 3*time.Second)
	defer finish()
	if err := module.WaitCollector(ctx); err != nil {
		t.Fatal(err)
	}
	module.mu.Lock()
	_, recorded := module.document.Baselines["mac:a"]
	module.mu.Unlock()
	if !recorded {
		t.Fatal("accepted sample was cancelled rather than finished")
	}
	module.wakeCollector()
	module.AttachCollector(func(context.Context) (*models.DeviceTrafficResponse, error) { calls.Add(100); return nil, nil })
	if calls.Load() != 1 {
		t.Fatal("collector resumed after close", calls.Load())
	}
}
func TestPolicyProducerShutdownFlushesEveryDirtyScopeAndRetriesPersistenceFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "traffic.json")
	store := newTrafficInsightsFileStore(path)
	var fail atomic.Bool
	var writes atomic.Int32
	store.persist = func(target string, raw []byte) error {
		if target == path && fail.Load() {
			return errors.New("fixture persistence failure")
		}
		writes.Add(1)
		return persistClassificationOverrides(target, raw)
	}
	module := NewTrafficInsightsModule(store, nil)
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	module.now = func() time.Time { return now }
	module.mu.Lock()
	child := module.childLocked("guest")
	module.mu.Unlock()
	ctx := context.Background()
	for _, target := range []*TrafficInsightsModule{module, child} {
		if err := target.Record(ctx, insightTraffic("mac:a", 100, 200)); err != nil {
			t.Fatal(err)
		}
	}
	now = now.Add(time.Minute)
	for _, target := range []*TrafficInsightsModule{module, child} {
		if err := target.Record(ctx, insightTraffic("mac:a", 160, 280)); err != nil {
			t.Fatal(err)
		}
	}
	now = now.Add(time.Minute)
	for _, target := range []*TrafficInsightsModule{module, child} {
		if err := target.Record(ctx, insightTraffic("mac:a", 200, 300)); err != nil {
			t.Fatal(err)
		}
	}
	if !module.dirty || !child.dirty {
		t.Fatal("fixture must contain unflushed samples")
	}
	backend := &ServiceBackend{trafficInsights: module}
	backend.ClosePolicyProducers()
	backend.ClosePolicyProducers()
	fail.Store(true)
	if err := backend.WaitPolicyProducersAndFlush(ctx); err == nil {
		t.Fatal("persistence error lost")
	}
	if !module.dirty || child.dirty {
		t.Fatal("other scopes must flush even when one fails")
	}
	doc, _, err := child.store.Load()
	if err != nil || len(doc.Hourly["mac:a"]) != 1 || doc.Hourly["mac:a"][0].UploadBytes != 100 || doc.Hourly["mac:a"][0].DownloadBytes != 100 {
		t.Fatal("child's dirty history was lost", err)
	}
	fail.Store(false)
	if err := backend.WaitPolicyProducersAndFlush(ctx); err != nil {
		t.Fatal(err)
	}
	if module.dirty {
		t.Fatal("retry did not flush")
	}
	doc, _, err = store.Load()
	if err != nil || len(doc.Hourly["mac:a"]) != 1 || doc.Hourly["mac:a"][0].UploadBytes != 100 {
		t.Fatal("root history was lost", err)
	}
	previous := writes.Load()
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if err := backend.WaitPolicyProducersAndFlush(cancelled); err != nil {
		t.Fatal(err)
	}
	if writes.Load() != previous {
		t.Fatal("duplicate close rewrote clean documents")
	}
	untouched := filepath.Join(filepath.Dir(path), "untouched.json")
	empty := &ServiceBackend{trafficInsights: NewTrafficInsightsModule(newTrafficInsightsFileStore(untouched), nil)}
	empty.ClosePolicyProducers()
	if err := empty.WaitPolicyProducersAndFlush(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(untouched); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("shutdown created unused state", err)
	}
}
func TestPolicyProducerJoinDoesNotFlushBeforeAllWorkersReallyEnd(t *testing.T) {
	module := NewTrafficInsightsModule(newTrafficInsightsFileStore(filepath.Join(t.TempDir(), "traffic.json")), nil)
	module.loaded = true
	module.document = emptyTrafficInsightsDocument()
	module.dirty = true
	var persisted atomic.Int32
	module.store.persist = func(string, []byte) error { persisted.Add(1); return nil }
	backend := &ServiceBackend{trafficInsights: module, deviceGroups: NewDeviceGroupModule(nil, nil)}
	release := make(chan struct{})
	observed := make(chan struct{})
	backend.deviceGroups.scheduler.start(func(stop <-chan struct{}) { <-stop; close(observed); <-release })
	backend.ClosePolicyProducers()
	awaitPolicySignal(t, observed)
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if err := backend.WaitPolicyProducersAndFlush(cancelled); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if persisted.Load() != 0 {
		t.Fatal("flushed while group worker remained alive")
	}
	close(release)
	ctx, finish := context.WithTimeout(context.Background(), 3*time.Second)
	defer finish()
	if err := backend.WaitPolicyProducersAndFlush(ctx); err != nil {
		t.Fatal(err)
	}
	if persisted.Load() != 1 {
		t.Fatal("dirty flush not completed")
	}
}

func TestPolicyProducerFlushPreservesBaselineOnlyResetWithoutChangingWriteCadence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "traffic.json")
	module := NewTrafficInsightsModule(newTrafficInsightsFileStore(path), nil)
	for _, counter := range []int64{200, 100} {
		if err := module.Record(context.Background(), insightTraffic("mac:a", counter, counter)); err != nil {
			t.Fatal(err)
		}
	}
	if module.dirty || !module.checkpointDirty {
		t.Fatal("baseline-only mutation not tracked separately")
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("baseline changed legacy write cadence", err)
	}
	backend := &ServiceBackend{trafficInsights: module}
	backend.ClosePolicyProducers()
	if err := backend.WaitPolicyProducersAndFlush(context.Background()); err != nil {
		t.Fatal(err)
	}
	doc, _, err := module.store.Load()
	if err != nil || doc.Baselines["mac:a"].UploadBytes != 100 || len(doc.Hourly) != 0 {
		t.Fatal("reset checkpoint lost or invented usage", err)
	}
	if module.checkpointDirty {
		t.Fatal("successful checkpoint stayed dirty")
	}
}

func TestAccessReconciliationStartupAndCloseKeepCurrentRestoreOwned(t *testing.T) {
	backend := &ServiceBackend{}
	started, release, returned := make(chan struct{}), make(chan struct{}), make(chan struct{})
	parent, cancel := context.WithCancel(context.Background())
	defer cancel()
	var calls atomic.Int32
	var interrupted atomic.Bool
	go func() {
		backend.startLANPolicyReconciliation(parent, func(ctx context.Context) error {
			calls.Add(1)
			close(started)
			<-release
			interrupted.Store(ctx.Err() != nil)
			return nil
		})
		close(returned)
	}()
	awaitPolicySignal(t, started)
	select {
	case <-returned:
		t.Fatal("startup admitted serve before first restore finished")
	default:
	}
	backend.ClosePolicyProducers()
	cancel()
	expired, stop := context.WithCancel(context.Background())
	stop()
	if err := backend.WaitPolicyProducersAndFlush(expired); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	close(release)
	awaitPolicySignal(t, returned)
	ctx, finish := context.WithTimeout(context.Background(), 3*time.Second)
	defer finish()
	if err := backend.WaitPolicyProducersAndFlush(ctx); err != nil {
		t.Fatal(err)
	}
	if interrupted.Load() {
		t.Fatal("shutdown cancelled an accepted restore")
	}
	backend.startLANPolicyReconciliation(context.Background(), func(context.Context) error { calls.Add(1); return nil })
	if calls.Load() != 1 {
		t.Fatal("reconciler restarted after close", calls.Load())
	}
}

func TestPolicyProducerOversizedScopeSetRefusesHandoverWithoutWriting(t *testing.T) {
	module := NewTrafficInsightsModule(newTrafficInsightsFileStore(filepath.Join(t.TempDir(), "traffic.json")), nil)
	module.loaded = true
	module.document = emptyTrafficInsightsDocument()
	module.dirty = true
	module.children = make(map[string]*TrafficInsightsModule)
	for index := 0; index < 65; index++ {
		module.children[string(rune('a'+index))] = nil
	}
	var writes atomic.Int32
	module.store.persist = func(string, []byte) error { writes.Add(1); return nil }
	backend := &ServiceBackend{trafficInsights: module}
	backend.ClosePolicyProducers()
	if err := backend.WaitPolicyProducersAndFlush(context.Background()); err == nil {
		t.Fatal("unbounded handover admitted")
	}
	if writes.Load() != 0 || !module.dirty || len(module.children) != 65 {
		t.Fatal("oversized input mutated or forgotten")
	}
}
