package recovery

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/freeze"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"github.com/istoreos/quickstart/backend/modules/storage/sandboxboot"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
)

func TestInterruptedRootPointDisplayWithoutCacheNeverReadsPartialRootOrGrantsWrites(t *testing.T) {
	for _, mode := range []string{"valid", "missing-root", "root-binding", "missing-task", "task-binding", "task-state", "task-result", "selected-snapshot", "sibling-binding", "missing-history", "damaged-history", "damaged-root", "damaged-intent"} {
		t.Run(mode, func(t *testing.T) {
			dir, err := os.MkdirTemp("/dev/shm", "qs-interrupted-display-")
			if err != nil {
				t.Fatal(err)
			}
			defer os.RemoveAll(dir)
			reader := &countedReader{}
			owner := NewRootSystemPoints(reader, freeze.Native{})
			owner.Path = filepath.Join(dir, "points.json")
			roots := ownership.SandboxStore{Path: filepath.Join(dir, "root.json")}
			restores := sandboxboot.RestoreStore{Path: filepath.Join(dir, "restore.json")}
			p, intent, _, _ := cleanupFixture(t)
			intent.Phase, intent.ObservedBootID, intent.VerifiedBytes = "interrupted", "", 0
			root := intent.Root
			p.Point.Name, p.Point.State, p.Point.Consistency = "original A", "available", "filesystem"
			p.Deletion, p.Restoration, p.FreezeState = nil, nil, "released"
			sibling := p
			sibling.Point.ID, sibling.Point.Name, sibling.SnapshotUUID = strings.Repeat("1", 32), "original B", "snapshot-two"
			params := pointParameters{RootTaskID: root.TaskID, RootBootID: intent.BeforeBootID, RootSnapshotUUID: intent.SnapshotUUID, RootBase: &intent.Base, Draft: Draft{Owner: "system", SourceID: root.Volume.ID, PointID: p.Point.ID, Action: "restore"}, Source: rootPointSource(root), Point: &p.Point}
			task := execution.Task{ID: intent.TaskID, State: "failed", Digest: "accepted-fixture"}
			task.Plan.Request.Action = "recovery-restore"
			task.Plan.Request.Targets = []writeguard.Target{{ID: params.Source.ResourceID, Mode: "maintain"}}
			task.Plan.Request.Parameters, _ = json.Marshal(params)
			task.Response, _ = json.Marshal(RootRestoreResult{PointID: intent.PointID, BootID: intent.WriteBootID, RestoreState: "interrupted", CleanupState: "not-started"})
			switch mode {
			case "root-binding":
				root.Volume.Name = "other-root"
			case "task-binding":
				task.Plan.Request.Targets[0].ID = "lv:other"
			case "task-state":
				task.State = "queued"
			case "task-result":
				task.Response = json.RawMessage(`{"restoreState":"verified"}`)
			case "selected-snapshot":
				p.SnapshotUUID = "other-snapshot"
			case "sibling-binding":
				sibling.Volume.Name = "other-root"
			}
			if mode != "missing-root" {
				if _, err = roots.Save(root, nil); err != nil {
					t.Fatal(err)
				}
			}
			write := func(path string, value any) {
				t.Helper()
				raw, e := json.Marshal(value)
				if e != nil {
					t.Fatal(e)
				}
				if e = os.WriteFile(path, raw, 0600); e != nil {
					t.Fatal(e)
				}
			}
			write(restores.Path, intent)
			taskPath := filepath.Join(dir, intent.TaskID+".json")
			if mode != "missing-task" {
				write(taskPath, task)
			}
			if mode != "missing-history" {
				if err = owner.save(p); err != nil {
					t.Fatal(err)
				}
				if err = owner.save(sibling); err != nil {
					t.Fatal(err)
				}
			}
			for name, path := range map[string]string{"damaged-history": owner.Path, "damaged-root": roots.Path, "damaged-intent": restores.Path} {
				if mode == name {
					if err = os.WriteFile(path, []byte("{"), 0600); err != nil {
						t.Fatal(err)
					}
				}
			}
			proof := func() map[string]string {
				t.Helper()
				files, e := os.ReadDir(dir)
				if e != nil {
					t.Fatal(e)
				}
				out := map[string]string{}
				for _, file := range files {
					raw, e := os.ReadFile(filepath.Join(dir, file.Name()))
					if e != nil {
						t.Fatal(e)
					}
					out[file.Name()] = string(raw)
				}
				return out
			}
			before := proof()
			// New managers and monitors model a process restart with no display cache.
			for restart := 0; restart < 2; restart++ {
				tasks := execution.New(nil, dir)
				monitor := newRootPointMonitor(func(ctx context.Context) (Status, error) {
					view, e := owner.interruptedRootPointStatus(ctx, roots, restores, tasks)
					if e != nil {
						return emptyRootPointStatus(), e
					}
					if view == nil {
						t.Fatal("interrupted owner silently fell through to active-root reads")
					}
					return *view, nil
				})
				monitor.refresh(context.Background())
				view := monitor.Status()
				if mode != "valid" {
					if view.ReadState == inventory.Fresh || len(view.Points) != 0 {
						t.Fatal("unbound history exposed", view)
					}
					continue
				}
				if view.ReadState != inventory.Fresh || view.Partial || len(view.Sources) != 1 || len(view.Points) != 2 {
					t.Fatal(view)
				}
				if view.Points[0].Name != "original A" || view.Points[1].Name != "original B" {
					t.Fatal(view.Points)
				}
				for _, point := range view.Points {
					if point.State != "unknown" || point.Reason != rootInterruptedPoints || point.Consistency != "filesystem" {
						t.Fatal("journal view granted qualification", point)
					}
				}
				for _, action := range []string{"create", "delete", "restore", "cleanup", "clone", "inspect", "backup"} {
					if view.Sources[0].Reason == "" || view.Sources[0].BlockedActions[action] == "" {
						t.Fatal("write available", action)
					}
				}
				view.Points[0].Name = "changed display copy"
				if monitor.Status().Points[0].Name != "original A" {
					t.Fatal("display alias")
				}
				monitor.refresh(context.Background())
				if monitor.Status().ReadState != inventory.Fresh {
					t.Fatal("refresh lost rows")
				}
			}
			if reader.calls != 0 || !reflect.DeepEqual(before, proof()) {
				t.Fatal("display probed filesystem or changed persisted evidence", reader.calls)
			}
		})
	}
}
