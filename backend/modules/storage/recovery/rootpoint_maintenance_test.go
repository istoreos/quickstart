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

func TestMaintenancePointViewRetainsRowsWithoutInspectingExitedRoot(t *testing.T) {
	for _, mode := range []string{"valid", "missing-history", "task-changed", "root-changed"} {
		t.Run(mode, func(t *testing.T) {
			dir, err := os.MkdirTemp("/dev/shm", "qs-maintenance-points-")
			if err != nil {
				t.Fatal(err)
			}
			defer os.RemoveAll(dir)
			reader := &countedReader{}
			n := NewRootSystemPoints(reader, freeze.Native{})
			n.Path = filepath.Join(dir, "points.json")
			point, intent, _, _ := cleanupFixture(t)
			point.Point.State, point.FreezeState, point.Deletion, point.Restoration = "available", "released", nil, nil
			point.Point.Name = "preserved A"
			if err = n.save(point); err != nil {
				t.Fatal(err)
			}
			_, raw, err := n.load()
			if err != nil {
				t.Fatal(err)
			}
			sum := sha256.Sum256(raw)
			r := sandboxboot.MaintenanceIntent{Version: 1, TaskID: strings.Repeat("e", 64), Action: "exit", Root: intent.Root, BeforeBootID: intent.Root.ObservedBootID, PointHistoryDigest: hex.EncodeToString(sum[:]), Phase: "requested", UpdatedAt: intent.UpdatedAt}
			store := sandboxboot.MaintenanceStore{Path: filepath.Join(dir, "maintenance.json")}
			stateRaw, err := store.Save(r, nil)
			if err != nil {
				t.Fatal(err)
			}
			r.Phase = "armed"
			stateRaw, err = store.Save(r, stateRaw)
			if err != nil {
				t.Fatal(err)
			}
			r.Phase = "done"
			r.ObservedBootID = "55555555-5555-4555-8555-555555555555"
			if _, err = store.Save(r, stateRaw); err != nil {
				t.Fatal(err)
			}
			root := r.Root
			root.Phase = "exited"
			root.ObservedBootID = r.ObservedBootID
			if mode == "root-changed" {
				root.Volume.UUID = "other"
			}
			roots := ownership.SandboxStore{Path: filepath.Join(dir, "root.json")}
			if _, err = roots.Save(root, nil); err != nil {
				t.Fatal(err)
			}
			parameters, _ := json.Marshal(struct {
				Action             string                `json:"action"`
				Root               ownership.SandboxRoot `json:"root"`
				BeforeBootID       string                `json:"beforeBootId"`
				PointHistoryDigest string                `json:"pointHistoryDigest"`
			}{r.Action, r.Root, r.BeforeBootID, r.PointHistoryDigest})
			task := execution.Task{ID: r.TaskID, State: "succeeded", Digest: "fixture", Plan: execution.Plan{Request: writeguard.Request{Action: "root-sandbox-exit", Targets: []writeguard.Target{{ID: "lv:" + r.Root.Volume.UUID, Mode: "maintain"}}, Parameters: parameters}}}
			if mode == "task-changed" {
				task.Plan.Request.Action = "recovery-delete"
			}
			encoded, _ := json.Marshal(task)
			if err = os.WriteFile(filepath.Join(dir, r.TaskID+".json"), encoded, 0600); err != nil {
				t.Fatal(err)
			}
			if mode == "missing-history" {
				if err = os.Remove(n.Path); err != nil {
					t.Fatal(err)
				}
			}
			for restart := 0; restart < 2; restart++ {
				view, err := n.maintenanceRootPointStatus(context.Background(), roots, store, execution.New(nil, dir))
				if mode != "valid" {
					if err == nil {
						t.Fatal("unbound history accepted", mode)
					}
					continue
				}
				if err != nil || view == nil || view.Partial || len(view.Points) != 1 || view.Points[0].Name != "preserved A" || view.Points[0].State != "unknown" || view.Sources[0].BlockedActions["delete"] == "" || reader.calls != 0 {
					t.Fatal(view, err, reader.calls)
				}
			}
		})
	}
}
