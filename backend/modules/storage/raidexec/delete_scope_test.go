package raidexec

import (
	"strings"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
)

func TestDeleteArrayRequiresItsDataPartitionsReleased(t *testing.T) {
	snapshot := inventory.Snapshot{Resources: []inventory.Resource{
		{ID: "array", Kind: "md"},
		{ID: "partition", Kind: "partition", Parents: []string{"array"}},
		{ID: "filesystem", Kind: "filesystem", Parents: []string{"partition"}},
	}}
	if err := requireEmptyArrayLayout(snapshot, descendants(snapshot, "array")); err == nil || !strings.Contains(err.Error(), "RAID_PARTITIONS_EXIST") {
		t.Fatal("array with an unmounted data partition could be stopped", err)
	}
	snapshot.Resources = snapshot.Resources[:1]
	snapshot.Resources = append(snapshot.Resources, inventory.Resource{ID: "filesystem", Kind: "filesystem", Parents: []string{"array"}})
	if err := requireEmptyArrayLayout(snapshot, descendants(snapshot, "array")); err != nil {
		t.Fatal("legacy whole-array filesystem should follow the existing unmount check", err)
	}
}
