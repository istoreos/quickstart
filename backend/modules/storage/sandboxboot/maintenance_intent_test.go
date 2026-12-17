package sandboxboot

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
)

func maintenanceFixture(t *testing.T) MaintenanceIntent {
	r, _ := restoreFixture(t)
	return MaintenanceIntent{Version: 1, TaskID: strings.Repeat("e", 64), Action: "exit", Root: r.Root, BeforeBootID: r.Root.ObservedBootID, PointHistoryDigest: strings.Repeat("a", 64), Phase: "requested", UpdatedAt: r.UpdatedAt}
}
func maintenanceTaskFixture(r MaintenanceIntent) execution.Task {
	raw, _ := json.Marshal(struct {
		Action             string `json:"action"`
		Root               any    `json:"root"`
		BeforeBootID       string `json:"beforeBootId"`
		PointHistoryDigest string `json:"pointHistoryDigest"`
	}{r.Action, r.Root, r.BeforeBootID, r.PointHistoryDigest})
	return execution.Task{ID: r.TaskID, State: "succeeded", Digest: "fixture", Plan: execution.Plan{Request: writeguard.Request{Action: "root-sandbox-" + r.Action, Targets: []writeguard.Target{{ID: "lv:" + r.Root.Volume.UUID, Mode: "maintain"}}, Parameters: raw}}}
}
func TestMaintenanceIntentPreservesRootBindingAndNeverReplays(t *testing.T) {
	dir := restoreStateTestDir(t)
	store := MaintenanceStore{Path: filepath.Join(dir, "root-maintenance.json")}
	r := maintenanceFixture(t)
	before, _ := json.Marshal(r.Root)
	raw, err := store.Save(r, nil)
	if err != nil {
		t.Fatal(err)
	}
	if store.CheckNoPending() == nil {
		t.Fatal("unverified task granted mutation")
	}
	for _, change := range []string{"action", "task", "root", "boot", "skip", "premature-boot"} {
		next := r
		switch change {
		case "action":
			next.Action = "reenter"
		case "task":
			next.TaskID = strings.Repeat("f", 64)
		case "root":
			next.Root.Volume.UUID = "other"
		case "boot":
			next.BeforeBootID = "55555555-5555-4555-8555-555555555555"
		case "skip":
			next.Phase = "done"
			next.ObservedBootID = "55555555-5555-4555-8555-555555555555"
		case "premature-boot":
			next.ObservedBootID = "55555555-5555-4555-8555-555555555555"
		}
		if _, e := store.Save(next, raw); e == nil {
			t.Fatal("rebound/skipped intent", change)
		}
	}
	r.Phase = "armed"
	raw, err = store.Save(r, raw)
	if err != nil {
		t.Fatal(err)
	}
	r.Phase = "done"
	r.ObservedBootID = "55555555-5555-4555-8555-555555555555"
	raw, err = store.Save(r, raw)
	if err != nil {
		t.Fatal(err)
	}
	if store.CheckNoPending() == nil {
		t.Fatal("completed intent without final task unlocked")
	}
	if err = os.Mkdir(filepath.Join(dir, "tasks"), 0700); err != nil {
		t.Fatal(err)
	}
	task := maintenanceTaskFixture(r)
	taskRaw, _ := json.Marshal(task)
	if err = os.WriteFile(filepath.Join(dir, "tasks", r.TaskID+".json"), taskRaw, 0600); err != nil {
		t.Fatal(err)
	}
	if err = store.CheckNoPending(); err != nil {
		t.Fatal(err)
	}
	for _, phase := range []string{"armed", "requested", "failed"} {
		next := r
		next.Phase = phase
		if _, e := store.Save(next, raw); e == nil {
			t.Fatal("replayed", phase)
		}
	}
	if _, err = store.Save(r, nil); err == nil {
		t.Fatal("CAS ignored")
	}
	after, _ := json.Marshal(r.Root)
	if !bytes.Equal(before, after) {
		t.Fatal("original root rebound")
	}
	next := r
	next.TaskID = strings.Repeat("f", 64)
	next.Action = "reenter"
	next.Root.Phase = "exited"
	next.BeforeBootID = r.ObservedBootID
	next.ObservedBootID = ""
	next.Phase = "requested"
	if _, err = store.Save(next, raw); err != nil {
		t.Fatal("next distinct task on retained root rejected", err)
	}
	if !MaintenanceRootMatches(r, next.Root) {
		t.Fatal("retained root identity lost")
	}
}

func TestMaintenanceIntentInvalidFieldsAndTaskCannotGrantWrites(t *testing.T) {
	for _, change := range []string{"valid", "version", "root-task", "action", "phase", "same-boot", "invalid-time", "root-phase", "task-target", "task-owner", "task-root", "extra-target"} {
		t.Run(change, func(t *testing.T) {
			r := maintenanceFixture(t)
			task := maintenanceTaskFixture(r)
			switch change {
			case "version":
				r.Version = 2
			case "root-task":
				r.TaskID = r.Root.TaskID
			case "action":
				r.Action = "reset"
			case "phase":
				r.Phase = "copied"
			case "same-boot":
				r.Phase = "done"
				r.ObservedBootID = r.BeforeBootID
			case "invalid-time":
				r.UpdatedAt = "bad"
			case "root-phase":
				r.Root.Phase = "initializing"
			case "task-target":
				task.Plan.Request.Targets[0].ID = "lv:other"
			case "task-owner":
				task.Plan.Request.Action = "recovery-restore"
			case "task-root":
				r.Root.Volume.Name = "other"
			case "extra-target":
				task.Plan.Request.Targets = append(task.Plan.Request.Targets, task.Plan.Request.Targets[0])
			}
			validIntent := change == "valid" || strings.HasPrefix(change, "task-") || change == "extra-target"
			if (r.Validate() == nil) != validIntent {
				t.Fatal(change, r.Validate())
			}
			if (r.Validate() == nil && MatchesMaintenanceTask(task, r)) != (change == "valid") {
				t.Fatal("unbound task accepted", change)
			}
		})
	}
}
