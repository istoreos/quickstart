package sandboxboot

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
)

func TestRestoreBootRequiresOriginalWaitingTaskAndExactPointBase(t *testing.T) {
	r, _ := restoreFixture(t)
	for _, change := range []string{"valid", "id", "state", "action", "target", "extra-target", "mode", "root-task", "boot", "snapshot", "base", "draft-action", "draft-point", "source-owner", "source-resource", "point-consistency", "point-state", "point-scope", "point-missing"} {
		t.Run(change, func(t *testing.T) {
			p := map[string]any{"rootTaskId": r.Root.TaskID, "rootBootId": r.BeforeBootID, "rootSnapshotUuid": r.SnapshotUUID, "rootBase": r.Base, "draft": map[string]any{"owner": "system", "sourceId": r.Root.Volume.ID, "action": "restore", "pointId": r.PointID}, "source": map[string]any{"owner": "system", "id": r.Root.Volume.ID, "resourceId": "lv:" + r.Root.Volume.UUID, "kind": "root_overlay"}, "point": map[string]any{"id": r.PointID, "owner": "system", "sourceId": r.Root.Volume.ID, "scope": "root_overlay", "consistency": "filesystem", "state": "available"}}
			task := execution.Task{ID: r.TaskID, State: execution.AwaitingReboot, Plan: execution.Plan{Request: writeguard.Request{Action: "recovery-restore", Targets: []writeguard.Target{{ID: "lv:" + r.Root.Volume.UUID, Mode: "maintain"}}}}}
			switch change {
			case "id":
				task.ID = strings.Repeat("1", 64)
			case "state":
				task.State = "running"
			case "action":
				task.Plan.Request.Action = "recovery-create"
			case "target":
				task.Plan.Request.Targets[0].ID = "lv:other"
			case "extra-target":
				task.Plan.Request.Targets = append(task.Plan.Request.Targets, writeguard.Target{ID: "other", Mode: "maintain"})
			case "mode":
				task.Plan.Request.Targets[0].Mode = "erase"
			case "root-task":
				p["rootTaskId"] = strings.Repeat("1", 64)
			case "boot":
				p["rootBootId"] = r.Root.BeforeBootID
			case "snapshot":
				p["rootSnapshotUuid"] = "other"
			case "base":
				b := r.Base
				b.Digest = strings.Repeat("1", 64)
				p["rootBase"] = b
			case "draft-action":
				p["draft"].(map[string]any)["action"] = "delete"
			case "draft-point":
				p["draft"].(map[string]any)["pointId"] = strings.Repeat("1", 32)
			case "source-owner":
				p["source"].(map[string]any)["owner"] = "incus"
			case "source-resource":
				p["source"].(map[string]any)["resourceId"] = "lv:other"
			case "point-consistency":
				p["point"].(map[string]any)["consistency"] = "unknown"
			case "point-state":
				p["point"].(map[string]any)["state"] = "deleted"
			case "point-scope":
				p["point"].(map[string]any)["scope"] = "filesystem_ext4"
			case "point-missing":
				delete(p, "point")
			}
			task.Plan.Request.Parameters, _ = json.Marshal(p)
			if MatchesRestoreTask(task, r) != (change == "valid") {
				t.Fatal("foreign or incomplete task accepted", change)
			}
		})
	}
}
