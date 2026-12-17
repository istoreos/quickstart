package attention

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
)

type fixtureSource struct {
	o   Observation
	err error
}

func (f *fixtureSource) Observe(context.Context) (Observation, error) { return f.o, f.err }

type fixtureLock struct{}

func (fixtureLock) WithHostLease(ctx context.Context, f func(context.Context) error) error {
	return f(ctx)
}

type fixtureSender struct {
	calls []Payload
	err   error
}

func (f *fixtureSender) Send(_ context.Context, _ Channel, p Payload) error {
	f.calls = append(f.calls, p)
	return f.err
}
func setup(t *testing.T) (*Service, *fixtureSource, *fixtureSender) {
	t.Helper()
	dir, e := os.MkdirTemp("/tmp", "quickstart-attention-test-*")
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	f := &fixtureSource{o: Observation{Snapshot: inventory.Snapshot{ReadState: inventory.Fresh, Resources: []inventory.Resource{{ID: "disk:a", Kind: "disk", ReadState: inventory.Fresh, CurrentPath: "/dev/old", Identity: inventory.Identity{Key: "serial:PRIVATE", Reliable: true}}}}}}
	p := &fixtureSender{}
	s := New(f, fixtureLock{}, p, filepath.Join(dir, "attention.json"))
	clock := time.Date(2026, 11, 23, 1, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return clock }
	return s, f, p
}
func require(t *testing.T, e error) {
	t.Helper()
	if e != nil {
		t.Fatal(e)
	}
}
func TestLifecycleDedupReadUnknownRecoveryAndRecurrenceSurviveReload(t *testing.T) {
	s, f, _ := setup(t)
	ctx := context.Background()
	require(t, s.Sample(ctx))
	original := f.o.Snapshot.Resources
	f.o.Snapshot.Resources = nil
	require(t, s.Sample(ctx))
	st, e := s.State()
	require(t, e)
	if len(st.Events) != 1 || !st.Events[0].Active {
		t.Fatal(st)
	}
	id := st.Events[0].ID
	require(t, s.MarkRead(ctx, id, true))
	require(t, s.Sample(ctx))
	st, _ = s.State()
	if len(st.Events) != 1 || !st.Events[0].Read || !st.Events[0].Active {
		t.Fatal(st)
	}
	f.o.Snapshot.ReadState = inventory.Stale
	f.o.Snapshot.Resources = original
	require(t, s.Sample(ctx))
	st, _ = s.State()
	if !st.Events[0].Active {
		t.Fatal("stale read recovered alert")
	}
	f.o.Snapshot.ReadState = inventory.Fresh
	require(t, s.Sample(ctx))
	st, _ = s.State()
	if st.Events[0].Active || st.Events[0].RecoveredAt == nil {
		t.Fatal(st)
	}
	reloaded := New(f, fixtureLock{}, &fixtureSender{}, s.store.Path)
	reloaded.now = s.now
	f.o.Snapshot.Resources = nil
	require(t, reloaded.Sample(ctx))
	st, _ = reloaded.State()
	if len(st.Events) != 1 || st.Events[0].Read || st.Events[0].Occurrence != 2 || st.Events[0].RecoveredAt != nil {
		t.Fatal(st)
	}
}
func TestAllRequiredKindsAndThinThresholds(t *testing.T) {
	s, f, _ := setup(t)
	ctx := context.Background()
	binding := Binding{"disk:a", "serial:PRIVATE"}
	for _, kind := range []string{"md-degraded", "md-maintenance-failed", "mount-failed", "backup-failed"} {
		f.o.Signals = append(f.o.Signals, Signal{binding, kind, true, true, "problem"})
	}
	data, meta := 90.0, 80.0
	f.o.Snapshot.Resources = append(f.o.Snapshot.Resources, inventory.Resource{ID: "pool:a", Kind: "thin-pool", ReadState: inventory.Fresh, Identity: inventory.Identity{Key: "pool:UUID", Reliable: true}, Capacity: inventory.Capacity{DataUsedPercent: &data, MetadataUsedPercent: &meta}, Details: map[string]string{"thinStatusState": "fresh"}})
	require(t, s.Sample(ctx))
	st, _ := s.State()
	if len(st.Events) != 6 {
		t.Fatal(st)
	}
	for i := range f.o.Signals {
		f.o.Signals[i].Known = false
		f.o.Signals[i].Active = false
	}
	f.o.Snapshot.Resources[1].Capacity = inventory.Capacity{}
	require(t, s.Sample(ctx))
	st, _ = s.State()
	for _, e := range st.Events {
		if !e.Active {
			t.Fatal("unknown cleared", e)
		}
	}
}
func TestDeliveryFailureRetryStableIDAndAcceptedDoesNotClaimDelivered(t *testing.T) {
	s, _, sender := setup(t)
	ctx := context.Background()
	require(t, s.Configure(ctx, ChannelUpdate{Enabled: true, URL: "http://192.168.30.7:9219/events"}, true))
	id, e := s.Test(ctx, true)
	require(t, e)
	sender.err = errors.New("secret target must not leak")
	require(t, s.Deliver(ctx))
	st, _ := s.State()
	if st.Deliveries[0].State != "pending" || strings.Contains(st.Deliveries[0].Message, "secret") {
		t.Fatal(st)
	}
	clock := s.now().Add(3 * time.Minute)
	s.now = func() time.Time { return clock }
	sender.err = nil
	require(t, s.Deliver(ctx))
	st, _ = s.State()
	if st.Deliveries[0].State != "accepted" || len(sender.calls) != 2 || sender.calls[0].DeliveryID != id || sender.calls[1].DeliveryID != id {
		t.Fatal(st, sender.calls)
	}
	if s.Retry(ctx, id, true) == nil {
		t.Fatal("accepted delivery resent")
	}
}
func TestInterruptedSendingReservationReusesDeliveryIDAfterExpiry(t *testing.T) {
	s, _, sender := setup(t)
	ctx := context.Background()
	require(t, s.Configure(ctx, ChannelUpdate{Enabled: true, URL: "http://192.168.30.7:9219/events"}, true))
	id, e := s.Test(ctx, true)
	require(t, e)
	require(t, s.update(ctx, func(d *document) error {
		d.Deliveries[0].State = "sending"
		d.Deliveries[0].Attempts = 1
		d.Deliveries[0].NextAt = s.now().Add(time.Minute)
		return nil
	}))
	require(t, s.Deliver(ctx))
	if len(sender.calls) != 0 {
		t.Fatal("live reservation stolen")
	}
	now := s.now().Add(2 * time.Minute)
	s.now = func() time.Time { return now }
	require(t, s.Deliver(ctx))
	if len(sender.calls) != 1 || sender.calls[0].DeliveryID != id {
		t.Fatal(sender.calls)
	}
}
func TestAliasesFollowIdentityNotPathAndRejectDuplicates(t *testing.T) {
	s, f, _ := setup(t)
	ctx := context.Background()
	b := Binding{"disk:a", "serial:PRIVATE"}
	require(t, s.SaveAlias(ctx, b, "工作盘", true))
	f.o.Snapshot.Resources[0].CurrentPath = "/dev/new"
	require(t, s.SaveAlias(ctx, b, "工作盘改名", true))
	st, _ := s.State()
	if len(st.Aliases) != 1 || st.Aliases[0].Binding != b {
		t.Fatal(st)
	}
	f.o.Snapshot.Resources = append(f.o.Snapshot.Resources, f.o.Snapshot.Resources[0])
	if s.SaveAlias(ctx, b, "ambiguous", true) == nil {
		t.Fatal("duplicate identity accepted")
	}
	f.o.Snapshot.Resources = f.o.Snapshot.Resources[:1]
	f.o.Snapshot.Resources[0].Identity.Key = "replacement"
	if s.SaveAlias(ctx, b, "replacement", true) == nil {
		t.Fatal("identity transferred")
	}
}
func TestDiagnosticsWhitelistAndPartialFailureExcludeSecretsAndPaths(t *testing.T) {
	s, f, _ := setup(t)
	ctx := context.Background()
	require(t, s.Configure(ctx, ChannelUpdate{Enabled: true, URL: "https://192.168.30.7/private-token", Secret: "PRIVATE-CREDENTIAL"}, true))
	require(t, s.SaveAlias(ctx, Binding{"disk:a", "serial:PRIVATE"}, "PRIVATE-ALIAS", true))
	r := &f.o.Snapshot.Resources[0]
	r.Model = "PRIVATE-MODEL"
	r.Details = map[string]string{"command": "PRIVATE-COMMAND", "environment": "PRIVATE-ENV"}
	r.Capacity.Source = "PRIVATE-SOURCE"
	f.o.Snapshot.ReadState = inventory.Stale
	d, e := s.Diagnostics(ctx, nil)
	require(t, e)
	raw, e := json.Marshal(d)
	require(t, e)
	if !d.Partial || len(d.Resources) != 1 {
		t.Fatal(d)
	}
	for _, secret := range []string{"PRIVATE", "/dev/old", "192.168.30.7", "private-token", "command", "environment"} {
		if strings.Contains(string(raw), secret) {
			t.Fatalf("leaked %q: %s", secret, raw)
		}
	}
	st, _ := s.State()
	public, _ := json.Marshal(st)
	if strings.Contains(string(public), "PRIVATE-CREDENTIAL") || strings.Contains(string(public), "private-token") {
		t.Fatal("configuration credential exposed")
	}
}
func TestChannelAddressAndCredentialRules(t *testing.T) {
	for _, target := range []string{"http://127.0.0.1/a", "http://[::1]/a", "http://169.254.169.254/a", "http://localhost/a", "http://router.localhost/a", "file:///etc/passwd", "http://user:pass@example.com/a", "https://example.com/a?token=secret", "http://0.0.0.0/a", "http://224.0.0.1/a", "http://192.168.30.7:0/a"} {
		if ValidateChannel(Channel{Enabled: true, URL: target}) == nil {
			t.Fatal("accepted", target)
		}
	}
	if ValidateChannel(Channel{Enabled: true, URL: "http://192.168.30.7/a", Secret: "token"}) == nil {
		t.Fatal("insecure credential")
	}
	require(t, ValidateChannel(Channel{Enabled: true, URL: "https://example.com/a", Secret: "token"}))
}

func TestRebuildStoppedWhileDegradedKeepsDistinctFailureUntilHealthy(t *testing.T) {
	s, f, _ := setup(t)
	ctx := context.Background()
	r := inventory.Resource{ID: "md:a", Kind: "md", ReadState: inventory.Fresh, Identity: inventory.Identity{Key: "md:UUID", Reliable: true}, Details: map[string]string{"mdActivityState": "fresh", "mdDegraded": "1", "mdSyncAction": "recover"}}
	f.o.Snapshot.Resources = append(f.o.Snapshot.Resources, r)
	require(t, s.Sample(ctx))
	f.o.Snapshot.Resources[1].Details["mdSyncAction"] = "idle"
	require(t, s.Sample(ctx))
	st, _ := s.State()
	found := false
	for _, event := range st.Events {
		if event.Kind == "md-rebuild-failed" && event.Active {
			found = true
		}
	}
	if !found {
		t.Fatal(st)
	}
	f.o.Snapshot.Resources[1].Details["mdActivityState"] = "unknown"
	f.o.Snapshot.Resources[1].Details["mdDegraded"] = "0"
	require(t, s.Sample(ctx))
	st, _ = s.State()
	for _, event := range st.Events {
		if event.Kind == "md-rebuild-failed" && !event.Active {
			t.Fatal("unknown recovered rebuild")
		}
	}
	f.o.Snapshot.Resources[1].Details["mdActivityState"] = "fresh"
	require(t, s.Sample(ctx))
	st, _ = s.State()
	for _, event := range st.Events {
		if event.Kind == "md-rebuild-failed" && (event.Active || event.RecoveredAt == nil) {
			t.Fatal(st)
		}
	}
}

func TestFilesystemCarrierProjectionIsNotAClonedDiskOrArray(t *testing.T) {
	s, f, _ := setup(t)
	ctx := context.Background()
	r := inventory.Resource{ID: "md:a", Kind: "md", ReadState: inventory.Fresh, Identity: inventory.Identity{Key: "md:UUID", Reliable: true}, Details: map[string]string{"mdActivityState": "fresh", "mdDegraded": "1", "mdSyncAction": "idle"}}
	fs := r
	fs.ID = "filesystem:a"
	fs.Kind = "filesystem"
	fs.Parents = []string{r.ID}
	f.o.Snapshot.Resources = append(f.o.Snapshot.Resources, r, fs)
	require(t, s.Sample(ctx))
	st, _ := s.State()
	if len(st.Events) != 1 || st.Events[0].Kind != "md-degraded" {
		t.Fatal(st)
	}
	require(t, s.SaveAlias(ctx, Binding{r.ID, r.Identity.Key}, "阵列", true))
	clone := r
	clone.ID = "md:clone"
	f.o.Snapshot.Resources = append(f.o.Snapshot.Resources, clone)
	if s.SaveAlias(ctx, Binding{r.ID, r.Identity.Key}, "clone", true) == nil {
		t.Fatal("same-kind clone accepted")
	}
}

func TestManualRetryKeepsCumulativeAttemptsAfterBoundedAutomaticFailures(t *testing.T) {
	s, _, sender := setup(t)
	ctx := context.Background()
	require(t, s.Configure(ctx, ChannelUpdate{Enabled: true, URL: "http://192.168.30.7:9219/events"}, true))
	id, e := s.Test(ctx, true)
	require(t, e)
	sender.err = errors.New("not accepted")
	clock := s.now()
	s.now = func() time.Time { return clock }
	for i := 0; i < 5; i++ {
		require(t, s.Deliver(ctx))
		clock = clock.Add(time.Hour)
	}
	st, _ := s.State()
	if st.Deliveries[0].State != "failed" || st.Deliveries[0].Attempts != 5 {
		t.Fatal(st)
	}
	require(t, s.Deliver(ctx))
	if len(sender.calls) != 5 {
		t.Fatal("unbounded automatic retries")
	}
	require(t, s.Retry(ctx, id, true))
	sender.err = nil
	require(t, s.Deliver(ctx))
	st, _ = s.State()
	if st.Deliveries[0].State != "accepted" || st.Deliveries[0].Attempts != 6 || sender.calls[5].DeliveryID != id {
		t.Fatal(st)
	}
}

func TestSharedEXT4OwnersCannotInventRecoveryOrRecurrenceEveryPoll(t *testing.T) {
	s, f, _ := setup(t)
	ctx := context.Background()
	b := Binding{"disk:a", "serial:PRIVATE"}
	f.o.Signals = []Signal{{b, "mount-failed", true, false, "Docker healthy"}, {b, "mount-failed", true, true, "LightHost missing"}}
	require(t, s.Sample(ctx))
	require(t, s.MarkRead(ctx, hash(b.ID+"|"+b.Identity+"|mount-failed"), true))
	require(t, s.Sample(ctx))
	st, _ := s.State()
	if len(st.Events) != 1 || len(st.Deliveries) != 1 || st.Events[0].Occurrence != 1 || !st.Events[0].Read || !st.Events[0].Active || st.Events[0].Message != "LightHost missing" {
		t.Fatal(st)
	}
	f.o.Signals[1].Active = false
	f.o.Signals[1].Known = false
	require(t, s.Sample(ctx))
	st, _ = s.State()
	if !st.Events[0].Active {
		t.Fatal("unknown owner cleared shared failure")
	}
	f.o.Signals[1].Known = true
	require(t, s.Sample(ctx))
	st, _ = s.State()
	if st.Events[0].Active || len(st.Deliveries) != 2 {
		t.Fatal(st)
	}
}
func TestPermissionsAndHistoryLimitKeepOldDocumentReadable(t *testing.T) {
	s, _, _ := setup(t)
	ctx := context.Background()
	if s.SaveAlias(ctx, Binding{}, "x", false) == nil || s.MarkRead(ctx, "x", false) == nil || s.Configure(ctx, ChannelUpdate{}, false) == nil {
		t.Fatal("write permission bypass")
	}
	require(t, s.update(ctx, func(d *document) error {
		for i := 0; i < 256; i++ {
			d.Aliases = append(d.Aliases, Alias{Binding{randomID(), randomID()}, "x"})
		}
		return nil
	}))
	if s.SaveAlias(ctx, Binding{"disk:a", "serial:PRIVATE"}, "overflow", true) == nil {
		t.Fatal("limit bypass")
	}
	st, e := s.State()
	require(t, e)
	if len(st.Aliases) != 256 {
		t.Fatal(st)
	}
}
