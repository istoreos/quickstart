package raidexec

import (
	"fmt"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"strings"
	"testing"
)

func TestKernelGeometryAllowsDifferentMemberOffsetsAndNoSuperblockVersionAssumption(t *testing.T) {
	array := inventory.Resource{ID: "md", Kind: "md", Identity: inventory.Identity{UUID: "11111111:22222222:33333333:44444444"}, Parents: []string{"one", "two"}, Details: map[string]string{"majorMinor": "9:1", "mdActivityState": "fresh", "mdLevel": "raid1", "mdComponentKiB": "1000", "mdRaidDevices": "2"}}
	snapshot := inventory.Snapshot{}
	for _, id := range array.Parents {
		snapshot.Resources = append(snapshot.Resources, inventory.Resource{ID: id, ReadState: inventory.Fresh, Identity: inventory.Identity{Reliable: true}, Details: map[string]string{"kernelName": id, "logicalSectorBytes": "512"}})
	}
	read := func(path string) ([]byte, error) {
		if strings.Contains(path, "dev-one/") {
			return []byte("2048\n"), nil
		}
		if strings.Contains(path, "dev-two/") {
			return []byte("4096\n"), nil
		}
		return nil, fmt.Errorf("unexpected path %s", path)
	}
	facts, e := replacementFacts(snapshot, array, read)
	if e != nil || facts.Component512 != "2000" || facts.DataOffset512 != "4096" {
		t.Fatal(facts, e)
	}
}
