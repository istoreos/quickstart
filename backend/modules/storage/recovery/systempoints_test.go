package recovery

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
)

type countedReader struct{ calls int }

func TestSystemRecoveryRefusesUnprotectedHotplugBeforeAnyMutation(t *testing.T) {
	reader := &countedReader{}
	provider := SystemPoints{Reader: reader, HotplugReady: func(context.Context) error { return errors.New("RECOVERY_HOTPLUG_GUARD_UNAVAILABLE") }}
	for _, action := range []string{"create", "restore", "delete"} {
		accepted := false
		_, err := provider.ExecutePoint(context.Background(), "", "stable-task", Source{Owner: "system"}, Draft{Action: action}, func(string) error { accepted = true; return nil })
		if err == nil || err.Error() != "RECOVERY_HOTPLUG_GUARD_UNAVAILABLE" || accepted || reader.calls != 0 {
			t.Fatal(action, accepted, reader.calls, err)
		}
	}
}

func TestSystemRecoveryRefusesMissingSnapshotTargetBeforeAnyMutation(t *testing.T) {
	reader := &countedReader{}
	provider := SystemPoints{Reader: reader, HotplugReady: func(context.Context) error { return nil }, SnapshotReady: func(context.Context) error { return errors.New("RECOVERY_SNAPSHOT_TARGET_UNAVAILABLE") }}
	accepted := false
	_, err := provider.ExecutePoint(context.Background(), "", "stable-task", Source{Owner: "system"}, Draft{Action: "create"}, func(string) error { accepted = true; return nil })
	if err == nil || err.Error() != "RECOVERY_SNAPSHOT_TARGET_UNAVAILABLE" || accepted || reader.calls != 0 {
		t.Fatal(accepted, reader.calls, err)
	}
}

func (r *countedReader) Snapshot(context.Context, bool) inventory.Snapshot {
	r.calls++
	return inventory.Snapshot{ReadState: inventory.Fresh}
}

func TestSystemPointReadsUseOneInventoryFramePerBatch(t *testing.T) {
	dir, e := os.MkdirTemp("/tmp", "quickstart-system-points-test-")
	if e != nil {
		t.Fatal(e)
	}
	defer os.RemoveAll(dir)
	registry := ownership.Registry{Version: 1, Pools: []ownership.Pool{{ID: "pool1", Source: ownership.Source{Key: "test-image:one", Bytes: "536870912", Sector: "512"}, Tag: "quickstart.one", VGName: "qs_one", PoolName: "apps", PVUUID: "pv-one", VGUUID: "vg-one", PoolUUID: "lv-pool", State: "ready"}}, Volumes: []ownership.Volume{}}
	for i := 0; i < 5; i++ {
		id := fmt.Sprintf("vol%d", i)
		registry.Volumes = append(registry.Volumes, ownership.Volume{ID: id, UUID: "lv-" + id, FSUUID: "fs-" + id, PoolID: "pool1", Name: id, Purpose: "docker", State: "ready", ReservationBytes: "67108864"})
	}
	store := ownership.Store{Path: filepath.Join(dir, "volumes.json")}
	if e = store.Save(registry, nil); e != nil {
		t.Fatal(e)
	}
	reader := &countedReader{}
	provider := SystemPoints{Reader: reader, Ownership: store, Path: filepath.Join(dir, "points.json"), HotplugReady: func(context.Context) error { return nil }, SnapshotReady: func(context.Context) error { return errors.New("RECOVERY_SNAPSHOT_TARGET_UNAVAILABLE") }}
	sources, e := provider.Sources(context.Background(), "")
	if e != nil || len(sources) != 5 || reader.calls != 1 {
		t.Fatal(len(sources), reader.calls, e)
	}
	if sources[0].BlockedActions["create"] != "RECOVERY_SNAPSHOT_TARGET_UNAVAILABLE" {
		t.Fatal("missing snapshot target must block creation", sources[0].BlockedActions)
	}
	for i := 0; i < 4; i++ {
		record := SystemPoint{Point: Point{ID: fmt.Sprintf("%032x", i+1), SourceID: registry.Volumes[0].ID, Owner: "system", State: "available", Scope: "offline_ext4"}, Pool: registry.Pools[0], Volume: registry.Volumes[0]}
		if e = provider.save(record); e != nil {
			t.Fatal(e)
		}
	}
	reader.calls = 0
	points, e := provider.Points(context.Background(), "", sources[0])
	if e != nil || len(points) != 4 || reader.calls != 1 {
		t.Fatal(len(points), reader.calls, e)
	}
	for _, point := range points {
		if point.State != "unknown" || point.Reason == "" {
			t.Fatal("missing live evidence must preserve the point as unknown", point)
		}
	}
}
