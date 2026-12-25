package recovery

import (
	"context"
	"encoding/json"
	"sync/atomic"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
)

func restoreParametersFixture(t *testing.T) pointParameters {
	t.Helper()
	p, r, request, _ := cleanupFixture(t)
	p.Point.State, p.Point.Reason = "available", ""
	return pointParameters{RootTaskID: r.Root.TaskID, RootBootID: request.Root.ObservedBootID, RootSnapshotUUID: p.SnapshotUUID, RootBase: &r.Base, Draft: Draft{Owner: "system", SourceID: r.Root.Volume.ID, PointID: p.Point.ID, Action: "restore"}, Source: rootPointSource(r.Root), Point: &p.Point}
}

func TestRootRestorePlanCannotBecomeCleanupGenericOrUnverifiedPoint(t *testing.T) {
	for _, change := range []string{"valid", "root-task", "boot", "snapshot", "base", "source", "owner", "point", "state", "consistency", "reason", "scope", "cleanup", "action", "mode", "extra-target", "name", "resource"} {
		t.Run(change, func(t *testing.T) {
			p := restoreParametersFixture(t)
			plan := execution.Plan{Request: writeguard.Request{Action: "recovery-restore", Targets: []writeguard.Target{{ID: p.Source.ResourceID, Mode: "maintain"}}}}
			switch change {
			case "root-task":
				p.RootTaskID = ""
			case "boot":
				p.RootBootID = ""
			case "snapshot":
				p.RootSnapshotUUID = ""
			case "base":
				p.RootBase = nil
			case "source":
				p.Source.Kind = "system_ext4"
			case "owner":
				p.Source.Owner = "lighthost"
			case "point":
				p.Point.ID = "foreign"
			case "state":
				p.Point.State = "used"
			case "consistency":
				p.Point.Consistency = "unknown"
			case "reason":
				p.Point.Reason = "base changed"
			case "scope":
				p.Point.Scope = "offline_ext4"
			case "cleanup":
				p.RootRestoreTaskID = p.RootTaskID
			case "action":
				plan.Request.Action = "recovery-cleanup"
			case "mode":
				plan.Request.Targets[0].Mode = "erase"
			case "extra-target":
				plan.Request.Targets = append(plan.Request.Targets, plan.Request.Targets[0])
			case "name":
				p.Draft.Name = "not used by restore"
			case "resource":
				plan.Request.Targets[0].ID = "lv:other"
			}
			plan.Request.Parameters, _ = json.Marshal(p)
			if _, e := restorePlanParameters(plan); (e == nil) != (change == "valid") {
				t.Fatal(change, e)
			}
		})
	}
}

func TestKnownRootRestoreKeyReturnsOriginalWithoutCompilingOrRebooting(t *testing.T) {
	w, _, root, tasks := rootWorkflowFixture(t)
	p := restoreParametersFixture(t)
	p.Source.ID, p.Source.ResourceID, p.Draft.SourceID, p.Point.SourceID = root.Volume.ID, "lv:"+root.Volume.UUID, root.Volume.ID, root.Volume.ID
	raw, _ := json.Marshal(p)
	plan, e := tasks.Preflight(context.Background(), writeguard.Request{Action: "recovery-restore", Targets: []writeguard.Target{{ID: p.Source.ResourceID, Mode: "maintain"}}, Capabilities: []string{"lvm", "thin"}, Parameters: raw}, true)
	if e != nil {
		t.Fatal(e)
	}
	var calls atomic.Int32
	original, e := tasks.Submit(context.Background(), plan, "root-restore-existing-task", true, []execution.Step{{Name: "accepted fixture only", Run: func(context.Context) error { calls.Add(1); return nil }}})
	if e != nil {
		t.Fatal(e)
	}
	if done := waitRootWorkflowTask(t, tasks, original.ID); done.State != "succeeded" {
		t.Fatal(done.Error)
	}
	s := &RootService{workflow: w, reboot: func(context.Context) error { t.Fatal("duplicate reboot"); return nil }}
	for _, allowed := range []bool{false, true} {
		found, e := s.applyRestore(context.Background(), plan, "root-restore-existing-task", rootRestoreConfirmation, true, allowed)
		if !allowed {
			if e == nil {
				t.Fatal("permission bypass")
			}
			continue
		}
		if e != nil || found.ID != original.ID || calls.Load() != 1 {
			t.Fatal(found.ID, e, calls.Load())
		}
	}
	if _, e = s.applyRestore(context.Background(), plan, "root-restore-existing-task", "确认清理", true, true); e == nil {
		t.Fatal("wrong confirmation accepted")
	}
	if _, e = New(w.reader, tasks, w.provider).Apply(context.Background(), plan, "generic-root-restore", rootRestoreConfirmation, true, true, ""); e == nil {
		t.Fatal("generic endpoint accepted root restore")
	}
}
