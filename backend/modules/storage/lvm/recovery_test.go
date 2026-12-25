package lvm

import (
	"context"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
)

func TestSnapshotIdentityCannotBeInferredFromNameAlone(t *testing.T) {
	p := ownership.Pool{VGUUID: "vg-uuid", PoolName: "apps", Tag: "quickstart.owner"}
	v := ownership.Volume{Name: "origin", ReservationBytes: "134217728"}
	id := "0123456789abcdef0123456789abcdef"
	size := v.ReservationBytes
	fixture := func() inventory.Resource {
		return inventory.Resource{Kind: "lv", Name: "qs_point_" + id, ReadState: inventory.Fresh, Identity: inventory.Identity{UUID: "snapshot-uuid", Reliable: true}, Owner: "system", Capacity: inventory.Capacity{BlockBytes: &size}, Details: map[string]string{"vgUUID": p.VGUUID, "systemOwnershipState": "verified", "pool_lv": p.PoolName, "origin": v.Name, "segtype": "thin", "lv_attr": "Vri---tz-k", "lv_tags": p.Tag + ",quickstart.point." + id}}
	}
	if _, e := RecoverySnapshot(inventory.Snapshot{Resources: []inventory.Resource{fixture()}}, p, v, id, "snapshot-uuid"); e != nil {
		t.Fatal(e)
	}
	for _, mutate := range []func(*inventory.Resource){func(r *inventory.Resource) { r.Identity.UUID = "other" }, func(r *inventory.Resource) { r.Details["lv_attr"] = "Vwi---tz-k" }, func(r *inventory.Resource) { r.Details["origin"] = "other" }, func(r *inventory.Resource) { r.Details["lv_tags"] = p.Tag }, func(r *inventory.Resource) { r.Details["vgUUID"] = "foreign-vg" }, func(r *inventory.Resource) { r.Identity.Reliable = false }} {
		r := fixture()
		mutate(&r)
		if _, e := RecoverySnapshot(inventory.Snapshot{Resources: []inventory.Resource{r}}, p, v, id, "snapshot-uuid"); e == nil {
			t.Fatal("changed snapshot was accepted", r)
		}
	}
}

func TestRecoveryOriginRequiresManagedThinVolumeRatherThanAnExt4Signature(t *testing.T) {
	service, f, store, tasks, pool := ownedFixture(t)
	task := runVolume(t, service, tasks, Draft{Kind: "create-system-volume", ResourceID: "lv:" + pool.PoolUUID, Purpose: "docker", Bytes: "67108864"}, "recovery-origin-boundary")
	if task.State != "succeeded" {
		t.Fatal(task)
	}
	registry, _, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	volume := registry.Volumes[0]
	snapshot := f.Snapshot(context.Background(), true)
	if _, err := InspectRecovery(snapshot, pool, volume); err != nil {
		t.Fatal("valid managed thin EXT4 rejected", err)
	}
	for _, spec := range []struct {
		name   string
		mutate func(*inventory.Resource)
	}{
		{"ordinary partition", func(r *inventory.Resource) { r.Kind = "partition"; r.Filesystem = "ext4" }},
		{"ordinary disk", func(r *inventory.Resource) { r.Kind = "disk"; r.Filesystem = "ext4" }},
		{"filesystem record", func(r *inventory.Resource) { r.Kind = "filesystem"; r.Filesystem = "ext4" }},
		{"foreign owner", func(r *inventory.Resource) { r.Owner = "foreign" }},
		{"system protected", func(r *inventory.Resource) { r.Protected = true }},
		{"no thin pool", func(r *inventory.Resource) { r.Details["pool_lv"] = "" }},
		{"wrong ownership", func(r *inventory.Resource) { r.Details["systemOwnershipState"] = "unknown" }},
		{"existing snapshot", func(r *inventory.Resource) { r.Details["origin"] = "another-volume" }},
	} {
		t.Run(spec.name, func(t *testing.T) {
			changed := snapshot
			changed.Resources = append([]inventory.Resource(nil), snapshot.Resources...)
			for i := range changed.Resources {
				if changed.Resources[i].ID == "lv:"+volume.UUID {
					original := changed.Resources[i].Details
					changed.Resources[i].Details = make(map[string]string, len(original))
					for k, v := range original {
						changed.Resources[i].Details[k] = v
					}
					spec.mutate(&changed.Resources[i])
				}
			}
			if _, err := InspectRecovery(changed, pool, volume); err == nil {
				t.Fatal("unsupported origin accepted")
			}
		})
	}
}

func TestReadOnlyVolumeFactsDoNotGrantProtectedRootRecovery(t *testing.T) {
	service, f, store, tasks, pool := ownedFixture(t)
	task := runVolume(t, service, tasks, Draft{Kind: "create-system-volume", ResourceID: "lv:" + pool.PoolUUID, Purpose: "docker", Bytes: "67108864"}, "readonly-owned-volume-facts")
	if task.State != "succeeded" {
		t.Fatal(task)
	}
	registry, _, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	volume := registry.Volumes[0]
	snapshot := f.Snapshot(context.Background(), true)
	for i := range snapshot.Resources {
		if snapshot.Resources[i].ID == "lv:"+volume.UUID {
			snapshot.Resources[i].Protected = true
		}
	}
	facts, err := InspectRegisteredVolume(snapshot, pool, volume)
	if err != nil || !facts.Origin.Protected || facts.Filesystem.Identity.UUID != volume.FSUUID {
		t.Fatal(facts, err)
	}
	if _, err = InspectRecovery(snapshot, pool, volume); err == nil {
		t.Fatal("observational proof bypassed protected-root recovery")
	}
	snapshot.Resources = append(snapshot.Resources, facts.Filesystem)
	if _, err = InspectRegisteredVolume(snapshot, pool, volume); err == nil {
		t.Fatal("ambiguous child filesystem accepted")
	}
}
