package attention

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/maintenance"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
)

type snapshotReader struct{ s inventory.Snapshot }

func (r snapshotReader) Snapshot(context.Context, bool) inventory.Snapshot { return r.s }

func TestUnreadableOwnerRegistrationIsPartialRatherThanCompleteCoverage(t *testing.T) {
	s, _, _ := setup(t)
	bad := filepath.Join(filepath.Dir(s.store.Path), "invalid-owner.json")
	require(t, os.WriteFile(bad, []byte("{"), 0600))
	n := NativeSource{Reader: snapshotReader{inventory.Snapshot{ReadState: inventory.Fresh}}, DockerStatePath: filepath.Join(filepath.Dir(bad), "absent.json"), HostStatePath: bad}
	o, e := n.Observe(context.Background())
	require(t, e)
	if !o.Partial {
		t.Fatal("invalid owner registration treated as complete observation")
	}
}

func TestStaleThinLowValueCannotRecoverExistingPressure(t *testing.T) {
	s, f, _ := setup(t)
	ctx := context.Background()
	data, meta := 90.0, 80.0
	f.o.Snapshot.Resources = append(f.o.Snapshot.Resources, inventory.Resource{ID: "pool:a", Kind: "thin-pool", ReadState: inventory.Fresh, Identity: inventory.Identity{Key: "pool:UUID", Reliable: true}, Details: map[string]string{"thinStatusState": "fresh"}, Capacity: inventory.Capacity{DataUsedPercent: &data, MetadataUsedPercent: &meta}})
	require(t, s.Sample(ctx))
	data, meta = 10, 5
	f.o.Snapshot.Resources[1].Details["thinStatusState"] = "stale"
	require(t, s.Sample(ctx))
	st, _ := s.State()
	if len(st.Events) != 2 {
		t.Fatal(st)
	}
	for _, event := range st.Events {
		if !event.Active {
			t.Fatal("historical low value recovered", event)
		}
	}
	f.o.Snapshot.Resources[1].Details["thinStatusState"] = "fresh"
	require(t, s.Sample(ctx))
	st, _ = s.State()
	for _, event := range st.Events {
		if event.Active {
			t.Fatal("fresh healthy value did not recover", event)
		}
	}
}
func TestDuplicateSerialWithChangedInventoryIDsIsUnknownNotMissing(t *testing.T) {
	s, f, _ := setup(t)
	ctx := context.Background()
	require(t, s.Sample(ctx))
	f.o.Snapshot.Resources = []inventory.Resource{{ID: "disk:path-a", Kind: "disk", ReadState: inventory.Fresh, Identity: inventory.Identity{Key: "serial:PRIVATE:/dev/sda", Serial: "PRIVATE", Reason: "DUPLICATE_IDENTITY"}}, {ID: "disk:path-b", Kind: "disk", ReadState: inventory.Fresh, Identity: inventory.Identity{Key: "serial:PRIVATE:/dev/sdb", Serial: "PRIVATE", Reason: "DUPLICATE_IDENTITY"}}}
	require(t, s.Sample(ctx))
	st, _ := s.State()
	if len(st.Events) != 0 {
		t.Fatal("duplicate identity became missing", st)
	}
	f.o.Snapshot.Resources = nil
	require(t, s.Sample(ctx))
	st, _ = s.State()
	if len(st.Events) != 1 || !st.Events[0].Active {
		t.Fatal("actual absence not recorded", st)
	}
}
func TestLatestMaintenanceReportAcrossChangedPhysicalMembersWins(t *testing.T) {
	s, f, _ := setup(t)
	ctx := context.Background()
	b := maintenance.Binding{ID: "md:a", Identity: "md:UUID", Physical: []string{"old"}}
	m := maintenance.State{Samples: []maintenance.Sample{{Binding: b, Report: maintenance.Report{State: "failed", SampledAt: time.Date(2026, 11, 23, 0, 0, 0, 0, time.UTC)}}}}
	f.o.Signals = maintenanceSignals(m)
	require(t, s.Sample(ctx))
	b.Physical = []string{"new"}
	m.Samples = append(m.Samples, maintenance.Sample{Binding: b, Report: maintenance.Report{State: "completed", SampledAt: m.Samples[0].Report.SampledAt.Add(time.Hour)}})
	f.o.Signals = maintenanceSignals(m)
	require(t, s.Sample(ctx))
	require(t, s.Sample(ctx))
	st, _ := s.State()
	if len(st.Events) != 1 || st.Events[0].Active || st.Events[0].Occurrence != 1 || len(st.Deliveries) != 2 {
		t.Fatal(st)
	}
}
func TestBackupFailureUsesOriginalConfirmedIdentityEvenWhenTargetMissing(t *testing.T) {
	s, f, _ := setup(t)
	ctx := context.Background()
	original := f.o.Snapshot.Resources[0]
	task := execution.Task{State: "failed", UpdatedAt: s.now(), Plan: execution.Plan{Request: writeguard.Request{Action: "backup-run", Targets: []writeguard.Target{{ID: original.ID}}}, Check: writeguard.Check{Resources: []inventory.Resource{original}}}}
	f.o.Snapshot.Resources = nil
	f.o.Snapshot.ReadState = inventory.Stale
	f.o.Signals = backupSignals([]execution.Task{task})
	require(t, s.Sample(ctx))
	st, _ := s.State()
	if len(st.Events) != 1 || !st.Events[0].Active || st.Events[0].Binding.Identity != original.Identity.Key {
		t.Fatal(st)
	}
	replacement := task
	replacement.Plan.Check.Resources = append([]inventory.Resource{}, task.Plan.Check.Resources...)
	replacement.Plan.Check.Resources[0].Identity.Key = "replacement"
	replacement.State = "succeeded"
	replacement.UpdatedAt = task.UpdatedAt.Add(time.Hour)
	f.o.Snapshot.ReadState = inventory.Fresh
	f.o.Signals = backupSignals([]execution.Task{task, replacement})
	require(t, s.Sample(ctx))
	st, _ = s.State()
	if len(st.Events) != 1 || !st.Events[0].Active || st.Events[0].Binding.Identity == "replacement" {
		t.Fatal("old result transferred/cleared by replacement", st)
	}
}

func TestCancelledBackupDoesNotCreateOrResolveFailure(t *testing.T) {
	s, f, _ := setup(t)
	original := f.o.Snapshot.Resources[0]
	previous := execution.Task{State: "failed", UpdatedAt: s.now(), Plan: execution.Plan{Request: writeguard.Request{Action: "backup-create", Targets: []writeguard.Target{{ID: original.ID}}}, Check: writeguard.Check{Resources: []inventory.Resource{original}}}}
	cancelled := previous
	cancelled.UpdatedAt = previous.UpdatedAt.Add(time.Hour)
	cancelled.Response = []byte(`{"state":"cancelled"}`)
	if signals := backupSignals([]execution.Task{cancelled}); len(signals) != 0 {
		t.Fatal("user cancellation created a failure signal", signals)
	}
	for _, state := range []string{"failed", "succeeded"} {
		previous.State = state
		signals := backupSignals([]execution.Task{previous, cancelled})
		if len(signals) != 1 || !signals[0].Known || signals[0].Active != (state == "failed") {
			t.Fatal("cancellation changed prior result", state, signals)
		}
	}
}
