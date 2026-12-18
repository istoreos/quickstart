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
	"github.com/istoreos/quickstart/backend/modules/storage/lvm"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
)

func TestRootDeletionIntentCannotChangeTaskPointOrTarget(t *testing.T) {
	for _, change := range []string{"valid", "other task", "terminal task", "other action", "other point", "other UUID", "origin UUID", "other boot", "other target", "wrong mode", "completed intent", "missing intent"} {
		t.Run(change, func(t *testing.T) {
			r := rootPointFixture()
			r.SnapshotUUID, r.Point.State = "snapshot-uuid", "unverified"
			r.Deletion = &RootPointDeletion{TaskID: strings.Repeat("e", 64), State: "pending"}
			root := ownership.SandboxRoot{TaskID: r.Root.TaskID, Pool: r.Pool, Volume: r.Volume, ObservedBootID: r.FreezeBootID}
			request := freeze.RootDeleteRequest{RootSnapshotRequest: freeze.RootSnapshotRequest{SnapshotRequest: freeze.SnapshotRequest{PointID: r.Point.ID, Pool: r.Pool, Volume: r.Volume, Device: r.FreezeDevice}, Root: root}, SnapshotUUID: r.SnapshotUUID, TaskID: r.Deletion.TaskID}
			p := pointParameters{RootTaskID: root.TaskID, RootBootID: root.ObservedBootID, Draft: Draft{Owner: "system", SourceID: r.Volume.ID, Action: "delete", PointID: r.Point.ID}, Source: Source{Owner: "system", Kind: "root_overlay", ID: r.Volume.ID, ResourceID: "lv:" + r.Volume.UUID}, Point: &r.Point}
			task := execution.Task{ID: r.Deletion.TaskID, State: "running", Plan: execution.Plan{Request: writeguard.Request{Action: "recovery-delete", Targets: []writeguard.Target{{ID: p.Source.ResourceID, Mode: "maintain"}}}}}
			switch change {
			case "other task":
				task.ID = strings.Repeat("f", 64)
			case "terminal task":
				task.State = "failed"
			case "other action":
				p.Draft.Action = "create"
			case "other point":
				p.Draft.PointID = strings.Repeat("f", 32)
			case "other UUID":
				request.SnapshotUUID = "other"
			case "origin UUID":
				request.SnapshotUUID = r.Volume.UUID
			case "other boot":
				p.RootBootID = "other"
			case "other target":
				task.Plan.Request.Targets[0].ID = "foreign"
			case "wrong mode":
				task.Plan.Request.Targets[0].Mode = "delete"
			case "completed intent":
				r.Deletion.State = "done"
			case "missing intent":
				r.Deletion = nil
			}
			task.Plan.Request.Parameters, _ = json.Marshal(p)
			if err := checkRootDeleteIntent(r, request, task); (err == nil) != (change == "valid") {
				t.Fatal(change, err)
			}
		})
	}
}

func TestUnverifiedInventoryNeverProvesRootPointAbsent(t *testing.T) {
	_, err := observeRootPoint(inventory.Snapshot{ReadState: inventory.Unavailable}, ownership.SandboxRoot{}, strings.Repeat("a", 32), "known-snapshot")
	if err == nil || errors.Is(err, lvm.ErrRecoverySnapshotMissing) {
		t.Fatal("unavailable inventory interpreted as deleted", err)
	}
}

func TestRootDeleteJournalKeepsOriginalCreationAndSnapshotIdentity(t *testing.T) {
	dir, err := os.MkdirTemp("/dev/shm", "qs-root-delete-journal-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	n := NewRootSystemPoints(nil, freeze.Native{})
	n.Path = filepath.Join(dir, "points.json")
	r := rootPointFixture()
	r.SnapshotUUID, r.Point.State, r.Point.Consistency, r.FreezeState = "snapshot-uuid", "available", "filesystem", "released"
	if err = n.save(r); err != nil {
		t.Fatal(err)
	}
	for _, change := range []string{"task", "snapshot", "root base"} {
		changed := r
		switch change {
		case "task":
			changed.TaskKey = "new-create-task"
		case "snapshot":
			changed.SnapshotUUID = "other-snapshot"
		case "root base":
			info := *r.Root
			info.Base.Digest = strings.Repeat("f", 64)
			changed.Root = &info
		}
		if err = n.save(changed); err == nil {
			t.Fatal("immutable root point identity changed", change)
		}
	}
	r.Deletion = &RootPointDeletion{TaskID: strings.Repeat("e", 64), State: "unknown"}
	r.Point.State = "unverified"
	if err = n.save(r); err != nil {
		t.Fatal(err)
	}
	_, raw, err := n.load()
	claims, claimError := ownership.RootPointClaims(raw)
	if err != nil || claimError != nil || len(claims) != 1 || claims[0].SnapshotUUID != r.SnapshotUUID || claims[0].State != "unverified" {
		t.Fatal("unknown deletion lost protected snapshot ownership", claims, err, claimError)
	}
	if _, _, err = (SystemPoints{Path: n.Path}).load(); err == nil {
		t.Fatal("generic point owner accepted root deletion intent")
	}
}

func TestRootDeletePreviewAllowsKnownOldBaseButBlocksUnknownDeletion(t *testing.T) {
	for _, reason := range []string{"", "ROOT_RECOVERY_BASE_CHANGED: 已变化", "ROOT_DELETE_RESULT_UNKNOWN: 待核对", "sampling failed"} {
		s, provider, _, _ := rootWorkflowFixture(t)
		point := Point{ID: "point", Owner: "system", SourceID: "root", State: "available", Scope: "root_overlay", Consistency: "filesystem", Reason: reason}
		if reason != "" {
			point.State = "unknown"
		}
		if strings.HasPrefix(reason, "ROOT_DELETE_RESULT_UNKNOWN:") {
			point.State = "unverified"
		}
		provider.points = []Point{point}
		_, err := s.compile(context.Background(), "", Draft{Owner: "system", SourceID: "root", PointID: "point", Action: "delete"})
		want := reason == "" || strings.HasPrefix(reason, "ROOT_RECOVERY_BASE_CHANGED:")
		if (err == nil) != want || provider.calls.Load() != 0 {
			t.Fatal(reason, err)
		}
	}
}
