package lvm

import (
	"context"
	"strings"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
)

func TestSharedPoolAllowsOnlyOwnerVerifiedReadOnlyRootSnapshots(t *testing.T) {
	s, f, store, tasks, p := ownedFixture(t)
	s.SetInitialAlias(func(context.Context, string, string, string) error { return nil })
	task := runVolume(t, s, tasks, Draft{Kind: "create-system-volume", ResourceID: "lv:" + p.PoolUUID, Bytes: "67108864", Initialization: "format", Name: "根卷"}, "root-snapshot-shared-pool")
	if task.State != "succeeded" {
		t.Fatal(task)
	}
	registry, _, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	registry.Volumes[0].Initialization = "raw"
	v := registry.Volumes[0]
	base := f.Snapshot(context.Background(), true)
	base.Sources = append(base.Sources, inventory.Source{ID: "root-recovery", ReadState: inventory.Fresh})
	id := strings.Repeat("a", 32)
	for _, change := range []string{"valid", "unknown", "writable", "wrong-origin", "wrong-tag", "history-unknown"} {
		point := inventory.Resource{ID: "lv:point-one", Kind: "lv", Name: "qs_point_" + id, Owner: "system", ReadState: inventory.Fresh, Protected: true, Identity: inventory.Identity{UUID: "point-one", Reliable: true}, Capacity: inventory.Capacity{BlockBytes: &v.ReservationBytes}, Details: map[string]string{"vgUUID": p.VGUUID, "systemOwnershipState": "verified", "pool_lv": p.PoolName, "segtype": "thin", "origin": v.Name, "lv_attr": "Vri---tz-k", "lv_tags": p.Tag + ",quickstart.point." + id, "rootRecoveryPoint": id, "rootRecoveryOrigin": v.UUID}}
		changed := base
		changed.Resources = append(append([]inventory.Resource(nil), base.Resources...), point)
		changed.Sources = append([]inventory.Source(nil), base.Sources...)
		r := &changed.Resources[len(changed.Resources)-1]
		switch change {
		case "unknown":
			delete(r.Details, "rootRecoveryPoint")
		case "writable":
			r.Details["lv_attr"] = "Vwi---tz-k"
		case "wrong-origin":
			r.Details["origin"] = "other"
		case "wrong-tag":
			r.Details["lv_tags"] = p.Tag
		case "history-unknown":
			changed.Sources[len(changed.Sources)-1].ReadState = inventory.Unavailable
		}
		if err := validateContents(changed, registry, p, ""); (err == nil) != (change == "valid") {
			t.Fatal(change, err)
		}
	}
}
