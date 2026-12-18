package recovery

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/freeze"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"github.com/istoreos/quickstart/backend/modules/storage/sandboxboot"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
)

func cleanupFixture(t *testing.T) (SystemPoint, sandboxboot.RestoreIntent, freeze.RootDeleteRequest, execution.Task) {
	t.Helper()
	p := rootPointFixture()
	root := ownership.SandboxRoot{Version: 1, Phase: "active", TaskID: p.Root.TaskID, BeforeBootID: "00000000-0000-4000-8000-000000000000", ObservedBootID: p.FreezeBootID, FirmwareID: p.Root.Base.FirmwareID, BaseUUID: p.Root.Base.BaseUUID, Pool: p.Pool, Volume: p.Volume, UpdatedAt: "2026-12-01T00:00:00Z"}
	if e := root.Validate(); e != nil {
		t.Fatal(e)
	}
	restore := sandboxboot.RestoreIntent{Version: 1, TaskID: strings.Repeat("e", 64), Root: root, PointID: p.Point.ID, SnapshotUUID: "snapshot-one", Base: p.Root.Base, BeforeBootID: root.ObservedBootID, Phase: "cleanup-pending", WriteBootID: "44444444-4444-4444-8444-444444444444", ObservedBootID: "44444444-4444-4444-8444-444444444444", SourceSHA256: strings.Repeat("f", 64), VerifiedBytes: 134217728, UpdatedAt: root.UpdatedAt}
	if e := restore.Validate(); e != nil {
		t.Fatal(e)
	}
	root.ObservedBootID = restore.ObservedBootID
	p.SnapshotUUID, p.Point.State, p.Point.Consistency, p.FreezeBootID = restore.SnapshotUUID, "unverified", "filesystem", root.ObservedBootID
	p.Restoration = &RootPointRestoration{TaskID: restore.TaskID, State: "cleanup-pending"}
	p.Deletion = &RootPointDeletion{TaskID: strings.Repeat("a", 64), State: "pending", RestoreTaskID: restore.TaskID}
	request := freeze.RootDeleteRequest{RootSnapshotRequest: freeze.RootSnapshotRequest{SnapshotRequest: freeze.SnapshotRequest{PointID: p.Point.ID, Pool: p.Pool, Volume: p.Volume, Device: p.FreezeDevice}, Root: root}, SnapshotUUID: p.SnapshotUUID, TaskID: p.Deletion.TaskID, RestoreTaskID: restore.TaskID}
	params := pointParameters{RootTaskID: root.TaskID, RootBootID: root.ObservedBootID, RootRestoreTaskID: restore.TaskID, RootSnapshotUUID: restore.SnapshotUUID, RootBase: &restore.Base, Draft: Draft{Owner: "system", SourceID: p.Volume.ID, Action: "cleanup", PointID: p.Point.ID}, Source: rootPointSource(root), Point: &p.Point}
	raw, _ := json.Marshal(params)
	task := execution.Task{ID: request.TaskID, State: "running", Plan: execution.Plan{Request: writeguard.Request{Action: "recovery-cleanup", Targets: []writeguard.Target{{ID: params.Source.ResourceID, Mode: "maintain"}}, Parameters: raw}}}
	return p, restore, request, task
}

func TestCleanupGuardRequiresVerifiedRestoreAndExactLiveCleanupTask(t *testing.T) {
	for _, change := range []string{"valid", "copy-unverified", "other-restore", "other-point", "other-snapshot", "other-root", "other-boot", "other-task", "queued", "finished", "wrong-action", "wrong-base", "extra-target", "not-frozen", "released", "no-restoration", "already-done", "request-task"} {
		t.Run(change, func(t *testing.T) {
			p, intent, request, task := cleanupFixture(t)
			var params pointParameters
			if e := json.Unmarshal(task.Plan.Request.Parameters, &params); e != nil {
				t.Fatal(e)
			}
			switch change {
			case "copy-unverified":
				intent.Phase = "copied"
			case "other-restore":
				request.RestoreTaskID = strings.Repeat("b", 64)
			case "other-point":
				request.PointID = strings.Repeat("b", 32)
			case "other-snapshot":
				request.SnapshotUUID = "other"
			case "other-root":
				request.Root.Volume.UUID = "other"
			case "other-boot":
				params.RootBootID = intent.BeforeBootID
			case "other-task":
				task.ID = strings.Repeat("b", 64)
			case "queued":
				task.State = "queued"
			case "finished":
				task.State = "succeeded"
			case "wrong-action":
				task.Plan.Request.Action = "recovery-delete"
			case "wrong-base":
				params.RootBase.Digest = strings.Repeat("1", 64)
			case "extra-target":
				task.Plan.Request.Targets = append(task.Plan.Request.Targets, task.Plan.Request.Targets[0])
			case "not-frozen":
				p.FreezeMethod = "filesystem"
			case "released":
				p.FreezeState = "released"
			case "no-restoration":
				p.Restoration = nil
			case "already-done":
				p.Deletion.State = "done"
			case "request-task":
				request.TaskID = strings.Repeat("b", 64)
			}
			task.Plan.Request.Parameters, _ = json.Marshal(params)
			if e := validateRootCleanupIntent(p, request, task, intent); (e == nil) != (change == "valid") {
				t.Fatal(change, e)
			}
			if change == "queued" && !cleanupTaskBinding(task, intent, request.Root) {
				t.Fatal("restart must recognize queued ownership without granting execution")
			}
		})
	}
}

func TestUsedPointKeepsBootOwnershipUntilActualAbsenceAndHistoryCannotRewind(t *testing.T) {
	dir, e := os.MkdirTemp("/dev/shm", "qs-cleanup-")
	if e != nil {
		t.Fatal(e)
	}
	defer os.RemoveAll(dir)
	n := NewRootSystemPoints(nil, freeze.Native{})
	n.Path = filepath.Join(dir, "points.json")
	p, intent, _, _ := cleanupFixture(t)
	p.Point.State, p.FreezeState, p.Deletion.State = "available", "released", "retained"
	if e = n.save(p); e != nil {
		t.Fatal(e)
	}
	_, raw, e := n.load()
	if e != nil {
		t.Fatal(e)
	}
	claims, e := ownership.RootPointClaims(raw)
	if e != nil || len(claims) != 1 || claims[0].SnapshotUUID != intent.SnapshotUUID {
		t.Fatal("pending cleanup lost immutable boot claim", claims, e)
	}
	view := projectRootPoints(context.Background(), p.Volume.ID, []SystemPoint{p}, ownership.SandboxRoot{}, inventory.Snapshot{}, errors.New("unavailable"), nil)
	if len(view) != 1 || view[0].State != "used" || view[0].Reason == "" {
		t.Fatal("used point exposed as restorable", view)
	}
	p.Point.State, p.Deletion.State, p.Restoration.State = "used", "done", "done"
	if e = n.save(p); e != nil {
		t.Fatal(e)
	}
	_, raw, e = n.load()
	if e != nil {
		t.Fatal(e)
	}
	claims, e = ownership.RootPointClaims(raw)
	if e != nil || len(claims) != 1 || claims[0].State != "used" {
		t.Fatal("completed cleanup lost used history marker", claims, e)
	}
	p.Restoration.State = "cleanup-pending"
	if e = n.save(p); e == nil {
		t.Fatal("completed restoration rewound")
	}
	if _, _, e = (SystemPoints{Path: n.Path}).load(); e == nil {
		t.Fatal("generic owner adopted root cleanup history")
	}
}
