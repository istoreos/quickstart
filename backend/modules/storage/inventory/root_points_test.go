package inventory

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
)

func TestRootSnapshotProtectionNeedsRegisteredUUIDAndActualMetadata(t *testing.T) {
	var root ownership.SandboxRoot
	if err := json.Unmarshal(sandboxRecord(t), &root); err != nil {
		t.Fatal(err)
	}
	id := strings.Repeat("a", 32)
	record := map[string]any{"point": map[string]any{"id": id, "owner": "system", "sourceId": root.Volume.ID, "scope": "root_overlay", "state": "available"}, "pool": root.Pool, "volume": root.Volume, "root": map[string]any{"taskId": root.TaskID}, "snapshotUuid": "snapshot-one", "freezeState": "released"}
	raw, _ := json.Marshal(map[string]any{"version": 1, "records": []any{record}})
	for _, change := range []string{"valid", "wrong-uuid", "wrong-origin", "missing-tag", "corrupt-store", "absent-store"} {
		h := host("")
		h.files[ownership.RootRecoveryPath] = string(raw)
		r := Resource{Kind: "lv", Name: "qs_point_" + id, Owner: "system", Identity: Identity{UUID: "snapshot-one", Reliable: true}, Details: map[string]string{"vgUUID": root.Pool.VGUUID, "pool_lv": root.Pool.PoolName, "segtype": "thin", "origin": root.Volume.Name, "lv_tags": root.Pool.Tag + ",quickstart.point." + id}}
		switch change {
		case "wrong-uuid":
			r.Identity.UUID = "other"
		case "wrong-origin":
			r.Details["origin"] = "other"
		case "missing-tag":
			r.Details["lv_tags"] = root.Pool.Tag
		case "corrupt-store":
			h.files[ownership.RootRecoveryPath] = "broken"
		case "absent-store":
			delete(h.files, ownership.RootRecoveryPath)
		}
		s := Snapshot{Resources: []Resource{r}}
		New(h).rootPointProtection(&s)
		if (s.Resources[0].Details["rootRecoveryPoint"] == id) != (change == "valid") {
			t.Fatal(change, s.Resources[0])
		}
		if change == "corrupt-store" && (sourceState(s, "root-recovery") == Fresh || s.Resources[0].Details["recoveryFreezeState"] != "unknown") {
			t.Fatal("bad root history became safe", s)
		}
		if change == "absent-store" && sourceState(s, "root-recovery") != Fresh {
			t.Fatal("verified absence marked corrupt", s)
		}
	}
}
