package hostapp

import (
	"context"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
)

func TestPoolCheckAcceptsBootScopedPartitionReidentification(t *testing.T) {
	pool := Pool{SourceID: "partition:old", Identity: "disk:old-boot-id:source-partuuid", PVUUID: "pv-uuid", VGUUID: "vg-uuid", VGName: "qs_host_test", ThinUUID: "thin-uuid"}
	partition := inventory.Resource{ID: "partition:new", Kind: "partition", Identity: inventory.Identity{Key: "disk:new-boot-id:source-partuuid", UUID: "source-partuuid", Scope: "boot", Reliable: true}, ReadState: inventory.Fresh, Details: map[string]string{"pvUUID": pool.PVUUID, "vgUUID": pool.VGUUID}}
	vg := inventory.Resource{ID: "vg:stable", Kind: "vg", Name: pool.VGName, Identity: inventory.Identity{UUID: pool.VGUUID}, ReadState: inventory.Fresh}
	thin := inventory.Resource{ID: "thin:stable", Kind: "thin-pool", Parents: []string{vg.ID}, Identity: inventory.Identity{UUID: pool.ThinUUID}, ReadState: inventory.Fresh}
	r := &reader{s: inventory.Snapshot{Resources: []inventory.Resource{partition, vg, thin}}}
	if err := (Native{Reader: r}).CheckPool(context.Background(), pool); err != nil {
		t.Fatalf("stable partition, PV, VG and thin pool rejected after reboot: %v", err)
	}
	r.s.Resources[0].Identity.UUID = "other-partuuid"
	if err := (Native{Reader: r}).CheckPool(context.Background(), pool); err == nil {
		t.Fatal("different partition UUID accepted")
	}
	r.s.Resources[0].Identity.UUID = "source-partuuid"
	r.s.Resources = append(r.s.Resources, partition)
	if err := (Native{Reader: r}).CheckPool(context.Background(), pool); err == nil {
		t.Fatal("ambiguous partition source accepted")
	}
}
