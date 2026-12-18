package raid

import (
	"encoding/json"
	"github.com/istoreos/quickstart/backend/models"
	"testing"
)

func TestLegacySuccessAndUnmountedFieldsAreOmittedOnWire(t *testing.T) {
	value := models.RaidListResponse{Result: &models.RaidListResponseResult{Disks: []*models.NasDiskInfo{{Path: "/dev/md0", Level: "raid1", Status: "clean", Members: []string{"/dev/a1", "/dev/b1"}, Childrens: []*models.PartitionInfo{{Path: "/dev/md0", Filesystem: "ext4"}}}}}}
	raw, e := json.Marshal(value)
	if e != nil {
		t.Fatal(e)
	}
	var decoded map[string]json.RawMessage
	if e = json.Unmarshal(raw, &decoded); e != nil {
		t.Fatal(e)
	}
	if _, present := decoded["success"]; present {
		t.Fatal("legacy wire zero must stay omitted; consumers must handle it")
	}
	var result struct {
		Disks []struct {
			Childrens []map[string]any `json:"childrens"`
		} `json:"disks"`
	}
	if e = json.Unmarshal(decoded["result"], &result); e != nil {
		t.Fatal(e)
	}
	if _, present := result.Disks[0].Childrens[0]["mountPoint"]; present {
		t.Fatal("unmounted field omission changed")
	}
}
