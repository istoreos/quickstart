package recovery

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/freeze"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"github.com/istoreos/quickstart/backend/modules/storage/sandboxboot"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
)

func TestCompletedCommitHandsPointsBackToActualBaseQualificationOnly(t *testing.T) {
	for _, mode := range []string{"completed", "later-boot", "missing-result", "foreign-base", "foreign-boot", "failed-task", "stale-root", "partial-base", "partial-cleanup"} {
		t.Run(mode, func(t *testing.T) {
			dir, err := os.MkdirTemp("/dev/shm", "qs-commit-points-")
			if err != nil {
				t.Fatal(err)
			}
			defer os.RemoveAll(dir)
			reader := &countedReader{}
			n := NewRootSystemPoints(reader, freeze.Native{})
			n.Path = filepath.Join(dir, "points.json")
			point, prior, _, _ := cleanupFixture(t)
			point.Point.State, point.FreezeState, point.Deletion, point.Restoration = "available", "released", nil, nil
			if err = n.save(point); err != nil {
				t.Fatal(err)
			}
			_, history, err := n.load()
			if err != nil {
				t.Fatal(err)
			}
			sum := sha256.Sum256(history)
			root := prior.Root
			current := bootID()
			completed := current
			if mode == "later-boot" {
				completed = "55555555-5555-4555-8555-555555555555"
			}
			base := point.Root.Base
			resultBase := base
			resultBase.Digest = strings.Repeat("7", 64)
			runtime := sandboxboot.RuntimeIdentity{Protocol: "quickstart-root-runtime-v1", BackendSHA256: strings.Repeat("1", 64), GuardSHA256: strings.Repeat("2", 64), ServiceSHA256: strings.Repeat("3", 64), WebSHA256: strings.Repeat("4", 64)}
			r := sandboxboot.MaintenanceIntent{Version: 1, TaskID: strings.Repeat("e", 64), Action: "commit", Root: root, BeforeBootID: root.ObservedBootID, PointHistoryDigest: hex.EncodeToString(sum[:]), Phase: "done", ObservedBootID: completed, UpdatedAt: prior.UpdatedAt}
			binding := sandboxboot.CommitBinding{Base: base, Runtime: runtime, CurrentFstabSHA256: strings.Repeat("5", 64)}
			state := map[string]any{"binding": binding, "phase": "prepared", "bootId": completed, "progress": sandboxboot.RootCommitProgress{SourceSHA256: strings.Repeat("6", 64), TargetSHA256: strings.Repeat("8", 64), ResultBase: &resultBase, Objects: uint64(resultBase.Objects), VerifiedObjects: uint64(resultBase.Objects)}, "cleanup": map[string]any{"objects": 2, "removedObjects": 2, "manifestSHA256": strings.Repeat("9", 64)}}
			encoded, _ := json.Marshal(state)
			if err = json.Unmarshal(encoded, &r.Commit); err != nil {
				t.Fatal(err)
			}
			response := map[string]any{"action": "commit", "bootId": completed, "rootTaskId": root.TaskID, "resourceId": "lv:" + root.Volume.UUID, "fsUuid": root.Volume.FSUUID, "state": "running", "baseDigest": resultBase.Digest}
			task := execution.Task{ID: r.TaskID, State: "succeeded", Digest: "accepted-fixture", Plan: execution.Plan{Request: writeguard.Request{Action: "root-sandbox-commit", Targets: []writeguard.Target{{ID: "lv:" + root.Volume.UUID, Mode: "maintain"}}}}}
			switch mode {
			case "missing-result":
				delete(response, "baseDigest")
			case "foreign-base":
				response["baseDigest"] = base.Digest
			case "foreign-boot":
				response["bootId"] = root.ObservedBootID
			case "failed-task":
				task.State = "failed"
			case "partial-base":
				r.Phase, r.ObservedBootID, r.Commit.Phase, r.Commit.Cleanup = "armed", "", "writing", nil
				r.Commit.Progress.ResultBase, r.Commit.Progress.VerifiedObjects = nil, 0
				task.State = execution.AwaitingReboot
			case "partial-cleanup":
				r.Phase, r.Commit.Phase = "failed", "interrupted"
				partial, _ := json.Marshal(map[string]any{"objects": 2, "removedObjects": 1, "manifestSHA256": strings.Repeat("9", 64)})
				if err = json.Unmarshal(partial, &r.Commit.Cleanup); err != nil {
					t.Fatal(err)
				}
				task.State = "failed"
			}
			if err = r.Validate(); err != nil {
				t.Fatal(err)
			}
			task.Plan.Request.Parameters, _ = json.Marshal(map[string]any{"action": "commit", "root": r.Root, "beforeBootId": r.BeforeBootID, "pointHistoryDigest": r.PointHistoryDigest, "commit": binding})
			task.Response, _ = json.Marshal(response)
			roots := ownership.SandboxStore{Path: filepath.Join(dir, "root.json")}
			root.ObservedBootID = current
			if mode == "stale-root" {
				root.ObservedBootID = "66666666-6666-4666-8666-666666666666"
			}
			if _, err = roots.Save(root, nil); err != nil {
				t.Fatal(err)
			}
			store := sandboxboot.MaintenanceStore{Path: filepath.Join(dir, "maintenance.json")}
			for path, value := range map[string]any{store.Path: r, filepath.Join(dir, r.TaskID+".json"): task} {
				raw, _ := json.Marshal(value)
				if err = os.WriteFile(path, raw, 0600); err != nil {
					t.Fatal(err)
				}
			}
			view, err := n.maintenanceRootPointStatus(context.Background(), roots, store, execution.New(nil, dir))
			if err != nil || reader.calls != 0 {
				t.Fatal(view, err, reader.calls)
			}
			if mode == "completed" || mode == "later-boot" {
				if view != nil {
					t.Fatal("completed original commit still masks actual point/base qualification", view)
				}
			} else if view == nil || len(view.Points) != 1 || view.Points[0].State != "unknown" || view.Sources[0].BlockedActions["restore"] == "" {
				t.Fatal("unverified commit released point mutation", view)
			}
			_, after, err := n.load()
			if err != nil || string(after) != string(history) {
				t.Fatal("qualification rewrote original point history", err)
			}
		})
	}
}
