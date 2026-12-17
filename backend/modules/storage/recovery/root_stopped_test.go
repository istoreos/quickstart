package recovery

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
)

func TestStoppedDeleteKeepsCreationProofAndExactOriginalExitTask(t *testing.T) {
	for _, mode := range []string{"valid", "origin", "exit", "boot", "root-task", "point", "generic", "target", "writable-mode", "extra-target", "restore"} {
		t.Run(mode, func(t *testing.T) {
			r := rootPointFixture()
			r.FreezeState = "released"
			r.Point.State, r.Point.Consistency = "unverified", "filesystem"
			r.SnapshotUUID = "original-point-uuid"
			r.Deletion = &RootPointDeletion{TaskID: strings.Repeat("e", 64), State: "pending"}
			exitID, stoppedBoot := strings.Repeat("f", 64), "55555555-5555-4555-8555-555555555555"
			p := pointParameters{RootTaskID: r.Root.TaskID, RootBootID: stoppedBoot, RootExitTaskID: exitID, RootSnapshotUUID: r.SnapshotUUID, Draft: Draft{Owner: "system", SourceID: r.Volume.ID, Action: "delete", PointID: r.Point.ID}, Source: Source{Owner: "system", Kind: "root_overlay", ID: r.Volume.ID, ResourceID: "lv:" + r.Volume.UUID}, Point: &r.Point}
			targets, action := []writeguard.Target{{ID: p.Source.ResourceID, Mode: "maintain"}}, "recovery-delete"
			switch mode {
			case "origin":
				p.RootSnapshotUUID = r.Volume.UUID
			case "exit":
				p.RootExitTaskID = strings.Repeat("c", 64)
			case "boot":
				p.RootBootID = r.FreezeBootID
			case "root-task":
				p.RootTaskID = strings.Repeat("c", 64)
			case "point":
				p.Draft.PointID = strings.Repeat("c", 32)
			case "generic":
				p.Source.Kind = "system_ext4"
			case "target":
				targets[0].ID = "lv:other"
			case "writable-mode":
				targets[0].Mode = "format"
			case "extra-target":
				targets = append(targets, targets[0])
			case "restore":
				action = "recovery-restore"
			}
			raw, _ := json.Marshal(p)
			task := execution.Task{ID: r.Deletion.TaskID, Plan: execution.Plan{Request: writeguard.Request{Action: action, Targets: targets, Parameters: raw}}}
			if stoppedDeleteTaskMatches(task, r, exitID, stoppedBoot) != (mode == "valid") || !validRootDeletion(r) {
				t.Fatal(mode, "stopped deletion task binding changed")
			}
			if r.FreezeBootID == stoppedBoot || r.FreezeState != "released" {
				t.Fatal("stopped operation forged creation freeze")
			}
		})
	}
}

func TestStoppedPointWorkflowReusesSignedOwnerAndOriginalKey(t *testing.T) {
	for _, mode := range []string{"valid", "exit-changed", "create-closed", "generic-closed"} {
		t.Run(mode, func(t *testing.T) {
			s, provider, root, tasks := rootWorkflowFixture(t)
			point := Point{ID: strings.Repeat("c", 32), Owner: "system", SourceID: root.Volume.ID, Name: "retained", Scope: "root_overlay", State: "unknown", Consistency: "filesystem", Reason: rootStoppedRetained + " retained"}
			provider.points = []Point{point}
			s.rootOwner = func() (ownership.SandboxRoot, error) { return ownership.SandboxRoot{}, errors.New("not current root") }
			exitID := strings.Repeat("f", 64)
			s.stoppedRootOwner = func(_ context.Context, d Draft) (stoppedPointBinding, error) {
				if d.Action != "delete" && d.Action != "inspect" {
					return stoppedPointBinding{}, errors.New("unsupported stopped action")
				}
				return stoppedPointBinding{Root: *root, ExitTaskID: exitID, SnapshotUUID: "original-point-uuid"}, nil
			}
			d := Draft{Owner: "system", SourceID: root.Volume.ID, Action: "delete", PointID: point.ID}
			if mode == "create-closed" {
				d.Action, d.PointID = "create", ""
			}
			preview, err := s.Preview(context.Background(), d, true, "")
			if mode == "create-closed" {
				if err == nil || provider.calls.Load() != 0 {
					t.Fatal("stopped root granted create")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			var params pointParameters
			if json.Unmarshal(preview.Plan.Request.Parameters, &params) != nil || params.RootExitTaskID != exitID || params.RootTaskID != root.TaskID || params.RootSnapshotUUID != "original-point-uuid" || params.RootBootID != bootID() || provider.calls.Load() != 0 {
				t.Fatal("review mutated or lost exact stopped binding", params)
			}
			if mode == "exit-changed" {
				exitID = strings.Repeat("e", 64)
			}
			if mode == "generic-closed" {
				if _, err = New(s.reader, tasks, provider).Apply(context.Background(), preview.Plan, "stopped-original-key", preview.Confirmation, true, true, ""); err == nil {
					t.Fatal("generic endpoint accepted stopped root plan")
				}
				return
			}
			task, err := s.Apply(context.Background(), preview.Plan, "stopped-original-key", preview.Confirmation, true, true, "")
			if err != nil {
				t.Fatal(err)
			}
			finished := waitRootWorkflowTask(t, tasks, task.ID)
			if mode == "exit-changed" {
				if finished.State != "failed" || provider.calls.Load() != 0 {
					t.Fatal("changed original exit wrote", finished.State, provider.calls.Load())
				}
				return
			}
			if finished.State != "succeeded" || provider.calls.Load() != 1 {
				t.Fatal(finished.State, finished.Error, provider.calls.Load())
			}
			duplicate, err := s.Apply(context.Background(), preview.Plan, "stopped-original-key", preview.Confirmation, true, true, "")
			if err != nil || duplicate.ID != task.ID || provider.calls.Load() != 1 {
				t.Fatal("same key replayed stopped point operation", err)
			}
		})
	}
}
