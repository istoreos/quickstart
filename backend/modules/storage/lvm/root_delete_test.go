package lvm

import (
	"context"
	"strings"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
)

func TestRootPointDeleteRequiresExactReadOnlyIdentityAndNoConsumers(t *testing.T) {
	for _, change := range []string{"valid", "origin UUID", "other UUID", "missing", "writable", "foreign tag", "other origin", "unprotected", "mounted", "consumer", "filesystem mounted", "filesystem consumer", "stale root"} {
		t.Run(change, func(t *testing.T) {
			snapshot, root := rootRecoveryFixture(t)
			id, uuid := strings.Repeat("c", 32), "lMpjjn-KmSm-4AE0-LviE-icOX-OWB8-yKE8BX"
			point := inventory.Resource{ID: "lv:" + uuid, Kind: "lv", Name: "qs_point_" + id, Owner: "system", Protected: true, ReadOnly: true, ReadState: inventory.Fresh, Identity: inventory.Identity{UUID: uuid, Reliable: true}, Capacity: inventory.Capacity{BlockBytes: &root.Volume.ReservationBytes}, Details: map[string]string{"vgUUID": root.Pool.VGUUID, "systemOwnershipState": "verified", "pool_lv": root.Pool.PoolName, "origin": root.Volume.Name, "segtype": "thin", "lv_tags": root.Pool.Tag + ",quickstart.point." + id, "lv_attr": "Vri---tz-k", "rootRecoveryPoint": id, "rootRecoveryOrigin": root.Volume.UUID}}
			switch change {
			case "origin UUID":
				uuid = root.Volume.UUID
			case "other UUID":
				uuid = "OHHvEv-FM60-hHTY-I8vk-0Qd6-eSDD-brYyRP"
			case "writable":
				point.Details["lv_attr"] = "Vwi---tz-k"
			case "foreign tag":
				point.Details["lv_tags"] = "other"
			case "other origin":
				point.Details["origin"] = "other"
			case "unprotected":
				point.Protected = false
			case "mounted":
				point.Mounts = []string{"/read"}
			case "consumer":
				point.Consumers = []inventory.Consumer{{ID: "reader"}}
			case "filesystem mounted":
				snapshot.Resources = append(snapshot.Resources, inventory.Resource{ID: "fs:point", Parents: []string{point.ID}, Mounts: []string{"/read"}})
			case "filesystem consumer":
				snapshot.Resources = append(snapshot.Resources, inventory.Resource{ID: "fs:point", Parents: []string{point.ID}, Consumers: []inventory.Consumer{{ID: "reader"}}})
			case "stale root":
				snapshot.Sources[len(snapshot.Sources)-1].ReadState = inventory.Stale
			}
			if change != "missing" {
				snapshot.Resources = append(snapshot.Resources, point)
			}
			if _, err := InspectRootPointDeletion(snapshot, root, id, uuid); (err == nil) != (change == "valid") {
				t.Fatal(change, err)
			}
		})
	}
	if err := (&RootRecoverySession{}).DeletePoint(context.Background(), "", "", ""); err == nil {
		t.Fatal("delete without task/host lease accepted")
	}
}
