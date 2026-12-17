package raidexec

import (
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"testing"
)

func layoutFixture() inventory.Resource {
	size := "1024000"
	return inventory.Resource{Details: map[string]string{"mdLevel": "raid1", "mdLayout": "0", "mdRaidDevices": "2", "mdComponentKiB": "1000"}, Capacity: inventory.Capacity{BlockBytes: &size}}
}
func TestMemberOperationRejectsUnapprovedStaticLayoutChanges(t *testing.T) {
	before := layoutFixture()
	for _, key := range []string{"mdLevel", "mdLayout", "mdRaidDevices", "mdComponentKiB", "capacity"} {
		t.Run(key, func(t *testing.T) {
			after := layoutFixture()
			if key == "capacity" {
				size := "2048000"
				after.Capacity.BlockBytes = &size
			} else {
				after.Details[key] = "changed"
			}
			if err := verifyMemberArray(before, after); err == nil {
				t.Fatal("unapproved field admitted", key)
			}
		})
	}
	if err := verifyMemberArray(before, layoutFixture()); err != nil {
		t.Fatal(err)
	}
}
func TestGrowAllowsOnlyExpectedCountAndCapacity(t *testing.T) {
	before := layoutFixture()
	before.Details["mdLevel"] = "raid5"
	before.Details["mdRaidDevices"] = "3"
	oldSize := "2048000"
	before.Capacity.BlockBytes = &oldSize
	after := layoutFixture()
	after.Details["mdLevel"] = "raid5"
	after.Details["mdRaidDevices"] = "4"
	size := "3072000"
	after.Capacity.BlockBytes = &size
	count := uint64(4)
	if err := verifyArrayLayout(before, after, &count); err != nil {
		t.Fatal(err)
	}
	oldCapacity := *before.Capacity.BlockBytes
	after.Capacity.BlockBytes = &oldCapacity
	after.Details["mdSyncAction"] = "reshape"
	if err := verifyArrayLayout(before, after, &count); err != nil {
		t.Fatal("background reshape keeps old capacity until complete", err)
	}
	after.Capacity.BlockBytes = &size
	after.Details["mdSyncAction"] = "idle"
	after.Details["mdLayout"] = "2"
	if err := verifyArrayLayout(before, after, &count); err == nil {
		t.Fatal("grow approved changed layout")
	}
	after.Details["mdLayout"] = "0"
	size = "4096000"
	if err := verifyArrayLayout(before, after, &count); err == nil {
		t.Fatal("grow approved unrelated capacity")
	}
}
