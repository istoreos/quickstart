package ownership

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestRootPointClaimRequiresExternalOwnerAndNeverTrustsNameAlone(t *testing.T) {
	r := rootFixture()
	makeRecord := func() map[string]any {
		return map[string]any{"point": map[string]any{"id": strings.Repeat("a", 32), "owner": "system", "sourceId": r.Volume.ID, "scope": "root_overlay", "state": "available"}, "pool": r.Pool, "volume": r.Volume, "root": map[string]any{"taskId": r.TaskID}, "snapshotUuid": "point-uuid", "freezeState": "released"}
	}
	for _, change := range []string{"valid", "delete-pending", "bad-delete-state", "bad-delete-task", "no-owner", "ordinary", "bad-uuid", "bad-freeze", "duplicate", "loop"} {
		record := makeRecord()
		point := record["point"].(map[string]any)
		switch change {
		case "no-owner":
			delete(record, "root")
		case "ordinary":
			point["scope"] = "filesystem_ext4"
		case "bad-uuid":
			record["snapshotUuid"] = "../../other"
		case "bad-freeze":
			record["freezeState"] = "maybe"
		case "loop":
			p := r.Pool
			p.Source.Key = "loop:other"
			record["pool"] = p
		case "delete-pending":
			record["deletion"] = map[string]any{"taskId": strings.Repeat("e", 64), "state": "pending"}
		case "bad-delete-state":
			record["deletion"] = map[string]any{"taskId": strings.Repeat("e", 64), "state": "gone"}
		case "bad-delete-task":
			record["deletion"] = map[string]any{"taskId": "unknown", "state": "pending"}
		}
		records := []any{record}
		if change == "duplicate" {
			records = append(records, record)
		}
		raw, _ := json.Marshal(map[string]any{"version": 1, "records": records})
		claims, err := RootPointClaims(raw)
		if (err == nil) != (change == "valid" || change == "delete-pending") {
			t.Fatal(change, claims, err)
		}
		if change == "delete-pending" && claims[0].DeletionState != "pending" {
			t.Fatal("pending point deletion disappeared from protection")
		}
	}
}
