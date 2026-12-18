package sandboxboot

import (
	"encoding/json"
	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func commitFixture(t *testing.T) (MaintenanceIntent, Firmware) {
	t.Helper()
	r := resetIntentFixture(t)
	_, fw := firmwareFixture(t)
	fw.Version = 5
	r.Root.FirmwareID = fw.ID()
	b := r.Reset.Binding
	b.Base.FirmwareID = r.Root.FirmwareID
	r.Reset = nil
	r.Action = "commit"
	r.Commit = &RootCommitState{Binding: CommitBinding{Base: b.Base, Runtime: b.Runtime, CurrentFstabSHA256: b.MountConfig.SHA256}, Phase: "requested"}
	if err := r.Validate(); err != nil {
		t.Fatal(err)
	}
	return r, fw
}
func commitTaskFixture(r MaintenanceIntent) execution.Task {
	task := maintenanceTaskFixture(r)
	var p map[string]any
	json.Unmarshal(task.Plan.Request.Parameters, &p)
	p["commit"] = r.Commit.Binding
	task.Plan.Request.Parameters, _ = json.Marshal(p)
	return task
}
func commitProgress(r MaintenanceIntent) *RootCommitProgress {
	return &RootCommitProgress{SourceSHA256: strings.Repeat("8", 64), TargetSHA256: strings.Repeat("6", 64), Objects: 3}
}
func commitStage(r MaintenanceIntent, phase string) MaintenanceIntent {
	r = copyResetIntent(r)
	r.Phase = "armed"
	r.Commit.Phase = phase
	if phase != "requested" {
		r.Commit.BootID = "55555555-5555-4555-8555-555555555555"
	}
	if phase == "writing" || phase == "base-verified" || phase == "clearing" || phase == "prepared" {
		r.Commit.Progress = commitProgress(r)
	}
	if phase == "base-verified" || phase == "clearing" || phase == "prepared" {
		r.Commit.Progress.VerifiedObjects = 3
		result := r.Commit.Binding.Base
		result.Digest = strings.Repeat("7", 64)
		result.Objects = 3
		r.Commit.Progress.ResultBase = &result
	}
	if phase == "clearing" || phase == "prepared" {
		r.Commit.Cleanup = &rootResetProgress{Objects: 4, ManifestSHA256: strings.Repeat("9", 64)}
	}
	if phase == "prepared" {
		r.Commit.Cleanup.RemovedObjects = 4
	}
	return r
}
func TestCommitStagesRequireVerifiedBaseBeforeAnyRootClearAndNeverRewind(t *testing.T) {
	r, _ := commitFixture(t)
	original, _ := json.Marshal(r.Root)
	store := MaintenanceStore{Path: filepath.Join(restoreStateTestDir(t), "root-maintenance.json")}
	raw, err := store.Save(r, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, phase := range []string{"requested", "staging", "writing", "base-verified", "clearing", "prepared"} {
		next := commitStage(r, phase)
		if phase != "requested" {
			for _, bad := range []string{"prepared", "requested", "foreign-result", "foreign-root"} {
				m := copyResetIntent(next)
				switch bad {
				case "prepared":
					m = commitStage(r, "prepared")
				case "requested":
					m = commitStage(r, "requested")
				case "foreign-result":
					if m.Commit.Progress != nil {
						m.Commit.Progress.TargetSHA256 = strings.Repeat("1", 64)
					} else {
						m.Commit.Binding.Base.Digest = strings.Repeat("1", 64)
					}
				case "foreign-root":
					m.Root.Volume.UUID = "foreign-root"
				}
				if bad == "prepared" && phase == "prepared" || bad == "requested" && r.Commit.Phase == "requested" || bad == "foreign-result" && next.Commit.Progress != nil && r.Commit.Progress == nil {
					continue
				}
				if _, e := store.Save(m, raw); e == nil {
					t.Fatal("skipped/rebound effect", phase, bad)
				}
			}
		}
		raw, err = store.Save(next, raw)
		if err != nil {
			t.Fatal(phase, err)
		}
		r = next
		if store.CheckNoPending() == nil {
			t.Fatal("effect released without actual original result", phase)
		}
	}
	r.Phase = "done"
	r.ObservedBootID = r.Commit.BootID
	raw, err = store.Save(r, raw)
	if err != nil {
		t.Fatal(err)
	}
	task := commitTaskFixture(r)
	task.Response, _ = json.Marshal(map[string]string{"Action": "commit", "BootID": r.ObservedBootID, "RootTaskID": r.Root.TaskID, "ResourceID": "lv:" + r.Root.Volume.UUID, "FSUUID": r.Root.Volume.FSUUID, "State": "running", "BaseDigest": r.Commit.Progress.ResultBase.Digest})
	if !CommitTaskCompleted(task, r) {
		t.Fatal("verified original completion refused")
	}
	dir := filepath.Join(filepath.Dir(store.Path), "tasks")
	os.Mkdir(dir, 0700)
	taskRaw, _ := json.Marshal(task)
	if err = os.WriteFile(filepath.Join(dir, r.TaskID+".json"), taskRaw, 0600); err != nil {
		t.Fatal(err)
	}
	if err = store.CheckNoPending(); err != nil {
		t.Fatal(err)
	}
	for _, state := range []string{"awaiting-reboot", "failed", "interrupted"} {
		n := task
		n.State = state
		if CommitTaskCompleted(n, r) {
			t.Fatal("unverified task invented success", state)
		}
	}
	wrong := task
	wrong.Response, _ = json.Marshal(map[string]string{"Action": "commit", "BootID": r.ObservedBootID, "RootTaskID": r.Root.TaskID, "ResourceID": "lv:" + r.Root.Volume.UUID, "FSUUID": r.Root.Volume.FSUUID, "State": "running", "BaseDigest": r.Commit.Binding.Base.Digest})
	if CommitTaskCompleted(wrong, r) {
		t.Fatal("old base claimed new completion")
	}
	after, _ := json.Marshal(r.Root)
	if string(after) != string(original) {
		t.Fatal("original root association rewritten")
	}
	if _, e := store.Save(commitStage(r, "writing"), raw); e == nil {
		t.Fatal("completed task rewound")
	}
}
func TestCommitPartialBaseAndPartialCleanupOnlyKeepOriginalTask(t *testing.T) {
	for _, phase := range []string{"staging", "writing", "base-verified", "clearing"} {
		t.Run(phase, func(t *testing.T) {
			r, fw := commitFixture(t)
			store := MaintenanceStore{Path: filepath.Join(restoreStateTestDir(t), "root-maintenance.json")}
			raw, e := store.Save(r, nil)
			if e != nil {
				t.Fatal(e)
			}
			for _, stage := range []string{"requested", "staging", "writing", "base-verified", "clearing"} {
				r = commitStage(r, stage)
				raw, e = store.Save(r, raw)
				if e != nil {
					t.Fatal(stage, e)
				}
				if stage == phase {
					break
				}
			}
			if phase != "base-verified" {
				r.Commit.Phase = "interrupted"
				if r.Commit.Cleanup != nil {
					r.Commit.Cleanup.RemovedObjects = 2
				}
				raw, e = store.Save(r, raw)
				if e != nil {
					t.Fatal(e)
				}
			}
			if r.Commit.BaseVerified() != (phase == "base-verified" || phase == "clearing") {
				t.Fatal("base truth conflated with cleanup", phase)
			}
			r.Phase = "failed"
			r.ObservedBootID = "66666666-6666-4666-8666-666666666666"
			raw, e = store.Save(r, raw)
			if e != nil {
				t.Fatal(e)
			}
			if store.CheckNoPending() == nil {
				t.Fatal("failure unprotected")
			}
			task := commitTaskFixture(r)
			task.State = "failed"
			effect, e := commitBootDecision(&r, r.Root, fw, r.ObservedBootID, task)
			if e == nil || effect {
				t.Fatal("failed root activated or replayed")
			}
			n := copyResetIntent(r)
			n.TaskID = strings.Repeat("f", 64)
			n.Phase = "requested"
			n.ObservedBootID = ""
			n.Commit = &RootCommitState{Binding: r.Commit.Binding, Phase: "requested"}
			if _, e = store.Save(n, raw); e == nil {
				t.Fatal("new key bypassed interrupted owner")
			}
		})
	}
}
func TestCommitBindingRejectsForeignScopeAndIncompleteReadback(t *testing.T) {
	r, _ := commitFixture(t)
	for _, change := range []string{"missing", "foreign-reset", "base", "runtime", "fstab", "before-boot", "premature", "partial-base", "cleanup", "count", "old-base", "foreign-task-scope"} {
		t.Run(change, func(t *testing.T) {
			n := commitStage(r, "prepared")
			switch change {
			case "missing":
				n.Commit = nil
			case "foreign-reset":
				n.Reset = resetIntentFixture(t).Reset
			case "base":
				n.Commit.Binding.Base.BaseUUID = "11111111-1111-4111-8111-111111111111"
			case "runtime":
				n.Commit.Binding.Runtime.Protocol = "other"
			case "fstab":
				n.Commit.Binding.CurrentFstabSHA256 = "bad"
			case "before-boot":
				n.Commit.BootID = n.BeforeBootID
			case "premature":
				n.Phase = "requested"
			case "partial-base":
				n.Commit.Progress.VerifiedObjects = 2
			case "cleanup":
				n.Commit.Cleanup.RemovedObjects = 3
			case "count":
				n.Commit.Progress.Objects = 2
			case "old-base":
				n.Commit.Progress.ResultBase = &n.Commit.Binding.Base
			case "foreign-task-scope":
				task := commitTaskFixture(n)
				var p map[string]any
				json.Unmarshal(task.Plan.Request.Parameters, &p)
				p["reset"] = resetIntentFixture(t).Reset.Binding
				task.Plan.Request.Parameters, _ = json.Marshal(p)
				if MatchesMaintenanceTask(task, n) {
					t.Fatal("mixed effect scopes")
				}
				return
			}
			if n.Validate() == nil {
				t.Fatal("invalid proof accepted")
			}
		})
	}
	for _, a := range []string{"exit", "reenter", "release", "reset"} {
		n := copyResetIntent(r)
		n.Action = a
		if n.Validate() == nil {
			t.Fatal("foreign action acquired commit scope", a)
		}
	}
}
func TestCommitBootGateRequiresOriginalArmedTaskNewV5BootAndNoPartialActivation(t *testing.T) {
	for _, mode := range []string{"valid", "v4", "same-boot", "unarmed", "wrong-task", "wrong-target", "root-claim", "missing", "prepared", "prepared-later", "partial"} {
		t.Run(mode, func(t *testing.T) {
			r, fw := commitFixture(t)
			r = commitStage(r, "requested")
			boot := "55555555-5555-4555-8555-555555555555"
			task := commitTaskFixture(r)
			task.State = execution.AwaitingReboot
			switch mode {
			case "v4":
				fw.Version = 4
			case "same-boot":
				boot = r.BeforeBootID
			case "unarmed":
				r.Phase = "requested"
			case "wrong-task":
				task.ID = strings.Repeat("f", 64)
			case "wrong-target":
				task.Plan.Request.Targets[0].ID = "lv:other"
			case "root-claim":
				task.Plan.Request.RootSandboxClaim = &writeguard.RootSandboxClaim{VolumeID: r.Root.Volume.ID, TaskID: r.Root.TaskID}
			case "missing":
				r.Commit = nil
			case "prepared", "prepared-later":
				r = commitStage(r, "prepared")
				if mode == "prepared-later" {
					boot = "66666666-6666-4666-8666-666666666666"
				}
			case "partial":
				r = commitStage(r, "clearing")
			}
			effect, e := commitBootDecision(&r, r.Root, fw, boot, task)
			if mode == "valid" {
				if e != nil || !effect {
					t.Fatal(e)
				}
			} else if mode == "prepared" {
				if e != nil || effect {
					t.Fatal("same boot prepared activation refused", e)
				}
			} else if e == nil || effect {
				t.Fatal("unqualified boot acquired effect", mode)
			}
		})
	}
}

func TestCommitCapabilityDoesNotUpgradeOldImmutableFirmware(t *testing.T) {
	_, fw := firmwareFixture(t)
	for version := 1; version <= 6; version++ {
		fw.Version = version
		if fw.RootCommitCapable() != (version == 5) {
			t.Fatal("commit capability", version)
		}
		if fw.RootResetConfigCapable() != (version == 4 || version == 5) {
			t.Fatal("reset compatibility", version)
		}
	}
}
