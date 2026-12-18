package ownership

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestReleaseCompletionNeedsOriginalSuccessfulTaskAndExactResult(t *testing.T) {
	for _, mode := range []string{"valid", "later-boot", "failed", "interrupted", "other-root", "other-task", "other-fs", "other-action", "other-exit", "no-startup-proof", "mount-scope", "extra-target"} {
		t.Run(mode, func(t *testing.T) {
			root := rootFixture()
			root.Phase = "exited"
			root.ObservedBootID = "44444444-4444-4444-8444-444444444444"
			r := MaintenanceReservation{Version: 1, TaskID: strings.Repeat("c", 64), Action: "release", Root: root, Phase: "done", PointHistoryDigest: strings.Repeat("d", 64), BeforeBootID: root.ObservedBootID, ObservedBootID: root.ObservedBootID}
			if mode == "later-boot" {
				r.ObservedBootID = "55555555-5555-4555-8555-555555555555"
			}
			params := map[string]any{"action": "release", "root": root, "beforeBootId": r.BeforeBootID, "pointHistoryDigest": r.PointHistoryDigest, "exitTaskId": strings.Repeat("e", 64), "startupDigest": strings.Repeat("f", 64), "controlDigest": strings.Repeat("a", 64), "registryDigest": strings.Repeat("a", 64), "maintenanceDigest": strings.Repeat("a", 64)}
			request := map[string]any{"action": "root-sandbox-release", "parameters": params, "targets": []any{map[string]string{"id": "lv:" + root.Volume.UUID, "mode": "maintain"}}}
			response := map[string]any{"action": "release", "state": "off", "bootId": r.ObservedBootID, "rootTaskId": root.TaskID, "resourceId": "lv:" + root.Volume.UUID, "fsUuid": root.Volume.FSUUID}
			task := map[string]any{"id": r.TaskID, "state": "succeeded", "plan": map[string]any{"request": request}, "response": response}
			switch mode {
			case "failed", "interrupted":
				task["state"] = mode
			case "other-root":
				changed := root
				changed.TaskID = strings.Repeat("f", 64)
				params["root"] = changed
			case "other-task":
				task["id"] = strings.Repeat("f", 64)
			case "other-fs":
				response["fsUuid"] = "55555555-5555-4555-8555-555555555555"
			case "other-action":
				request["action"] = "root-sandbox-exit"
			case "other-exit":
				params["exitTaskId"] = "unknown"
			case "no-startup-proof":
				delete(params, "startupDigest")
			case "mount-scope":
				request["mountBindings"] = []any{map[string]string{"path": "/mnt/other"}}
			case "extra-target":
				request["targets"] = []any{map[string]string{"id": "lv:" + root.Volume.UUID, "mode": "maintain"}, map[string]string{"id": "lv:other", "mode": "maintain"}}
			}
			ri, _ := json.Marshal(r)
			rt, _ := json.Marshal(task)
			complete, err := MaintenanceReleaseCompleted(ri, rt)
			if complete != (mode == "valid" || mode == "later-boot") {
				t.Fatal(mode, complete, err)
			}
		})
	}
}
