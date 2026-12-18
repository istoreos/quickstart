package lvm

import (
	"strings"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
)

func TestQualifiedMDPartitionSource(t *testing.T) {
	md := baseResource("md:array", "md", "md1")
	md.Owner = "system"
	md.PartitionTable = "gpt"
	md.Identity.UUID = "array-uuid"
	md.Details = map[string]string{"mdActivityState": "fresh", "mdDegraded": "0", "mdArrayState": "clean", "mdSyncAction": "idle"}
	part := baseResource("partition:source", "partition", "md1p1")
	part.Parents = []string{md.ID}
	part.Capacity.BlockBytes = str(32 * 1024 * 1024)
	part.Extent = &inventory.Extent{StartSector: "8192", LengthSectors: "65536", LogicalSectorBytes: "512"}
	part.Details = map[string]string{"logicalSectorBytes": "512", "kernelRangeState": "fresh", "kernelStart512": "8192", "kernelLength512": "65536"}
	s := inventory.Snapshot{Resources: []inventory.Resource{md, part}}
	proof, err := QualifiedSource(s, part)
	if err != nil || proof.ParentKey != md.Identity.Key {
		t.Fatal(proof, err)
	}
	md.Details["mdDegraded"] = "1"
	s.Resources[0] = md
	if _, err := QualifiedSource(s, part); err == nil || !strings.Contains(err.Error(), "LVM_GPT_REQUIRED") {
		t.Fatal("degraded MD parent admitted", err)
	}
}
