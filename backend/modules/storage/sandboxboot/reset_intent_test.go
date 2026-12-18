package sandboxboot

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
)

func resetIntentFixture(t *testing.T) MaintenanceIntent {
	t.Helper()
	r := maintenanceFixture(t)
	restore, _ := restoreFixture(t)
	r.Action = "reset"
	r.Reset = &RootResetState{Binding: ResetBinding{MountConfig: ResetMountConfig{Version: 1, SHA256: strings.Repeat("e", 64)}, Base: restore.Base, Runtime: RuntimeIdentity{Protocol: RuntimeProtocol, BackendSHA256: strings.Repeat("a", 64), GuardSHA256: strings.Repeat("b", 64), ServiceSHA256: strings.Repeat("c", 64), WebSHA256: strings.Repeat("d", 64)}}, Phase: "requested"}
	if err := r.Validate(); err != nil {
		t.Fatal(err)
	}
	return r
}

func copyResetIntent(r MaintenanceIntent) MaintenanceIntent {
	raw, _ := json.Marshal(r)
	var v MaintenanceIntent
	json.Unmarshal(raw, &v)
	return v
}

func TestResetIntentKeepsOriginalOwnerBaseAndRuntimeAndNeverRewindsEffect(t *testing.T) {
	dir := restoreStateTestDir(t)
	store := MaintenanceStore{Path: filepath.Join(dir, "root-maintenance.json")}
	r := resetIntentFixture(t)
	original, _ := json.Marshal(r.Root)
	raw, err := store.Save(r, nil)
	if err != nil {
		t.Fatal(err)
	}
	if store.CheckNoPending() == nil {
		t.Fatal("request unlocked root")
	}
	r.Phase = "armed"
	raw, err = store.Save(r, raw)
	if err != nil {
		t.Fatal(err)
	}
	for _, mutation := range []string{"skip-writing", "premature-boot", "foreign-base", "foreign-runtime", "foreign-config", "foreign-task"} {
		n := copyResetIntent(r)
		switch mutation {
		case "skip-writing":
			n.Reset.Phase = "prepared"
			n.Reset.BootID = "55555555-5555-4555-8555-555555555555"
			n.Reset.Progress = &rootResetProgress{Objects: 3, RemovedObjects: 3, ManifestSHA256: strings.Repeat("f", 64)}
		case "premature-boot":
			n.Reset.BootID = r.BeforeBootID
		case "foreign-base":
			n.Reset.Binding.Base.Digest = strings.Repeat("1", 64)
		case "foreign-runtime":
			n.Reset.Binding.Runtime.BackendSHA256 = strings.Repeat("e", 64)
		case "foreign-config":
			n.Reset.Binding.MountConfig.SHA256 = strings.Repeat("f", 64)
		case "foreign-task":
			n.TaskID = strings.Repeat("f", 64)
		}
		if _, e := store.Save(n, raw); e == nil {
			t.Fatal("unbound/skipped reset accepted", mutation)
		}
	}
	r.Reset.Phase = "writing"
	r.Reset.BootID = "55555555-5555-4555-8555-555555555555"
	r.Reset.Progress = &rootResetProgress{Objects: 3, ManifestSHA256: strings.Repeat("f", 64)}
	raw, err = store.Save(r, raw)
	if err != nil {
		t.Fatal(err)
	}
	for _, mutation := range []string{"rewind", "unknown-readback", "changed-manifest", "changed-count", "changed-write-boot"} {
		n := copyResetIntent(r)
		switch mutation {
		case "rewind":
			n.Reset.Phase = "requested"
			n.Reset.BootID = ""
			n.Reset.Progress = nil
		case "unknown-readback":
			n.Reset.Phase = "prepared"
			n.Reset.Progress.RemovedObjects = 2
		case "changed-manifest":
			n.Reset.Phase = "interrupted"
			n.Reset.Progress.ManifestSHA256 = strings.Repeat("e", 64)
		case "changed-count":
			n.Reset.Phase = "interrupted"
			n.Reset.Progress.Objects = 4
		case "changed-write-boot":
			n.Reset.Phase = "interrupted"
			n.Reset.BootID = "66666666-6666-4666-8666-666666666666"
		}
		if _, e := store.Save(n, raw); e == nil {
			t.Fatal("reset proof rebound/replayed", mutation)
		}
	}
	r.Reset.Phase = "prepared"
	r.Reset.Progress.RemovedObjects = 3
	raw, err = store.Save(r, raw)
	if err != nil {
		t.Fatal(err)
	}
	r.Phase = "done"
	r.ObservedBootID = r.Reset.BootID
	raw, err = store.Save(r, raw)
	if err != nil {
		t.Fatal(err)
	}
	if store.CheckNoPending() == nil {
		t.Fatal("prepared record without canonical final task unlocked root")
	}
	task := maintenanceTaskFixture(r)
	var params map[string]any
	json.Unmarshal(task.Plan.Request.Parameters, &params)
	params["reset"] = r.Reset.Binding
	task.Plan.Request.Parameters, _ = json.Marshal(params)
	task.Response, _ = json.Marshal(map[string]string{"action": "reset", "bootId": r.ObservedBootID, "rootTaskId": r.Root.TaskID, "resourceId": "lv:" + r.Root.Volume.UUID, "fsUuid": r.Root.Volume.FSUUID, "state": "running"})
	if !ResetTaskCompleted(task, r) {
		t.Fatal("exact original task and actual same-root boot rejected")
	}
	if err = os.Mkdir(filepath.Join(dir, "tasks"), 0700); err != nil {
		t.Fatal(err)
	}
	taskRaw, _ := json.Marshal(task)
	if err = os.WriteFile(filepath.Join(dir, "tasks", r.TaskID+".json"), taskRaw, 0600); err != nil {
		t.Fatal(err)
	}
	if err = store.CheckNoPending(); err != nil {
		t.Fatal(err)
	}
	for _, state := range []string{"failed", "interrupted", "awaiting-reboot"} {
		changed := task
		changed.State = state
		if ResetTaskCompleted(changed, r) {
			t.Fatal("unknown/failed original task invented success", state)
		}
	}
	for _, phase := range []string{"writing", "requested", "interrupted"} {
		next := copyResetIntent(r)
		next.Reset.Phase = phase
		if _, err = store.Save(next, raw); err == nil {
			t.Fatal("completed effect replayed", phase)
		}
	}
	after, _ := json.Marshal(r.Root)
	if string(original) != string(after) {
		t.Fatal("stable original root mutated")
	}
}

func TestResetInterruptedEffectKeepsItsWriteBootAndCannotBeRetriedAsNewRequest(t *testing.T) {
	r := resetIntentFixture(t)
	store := MaintenanceStore{Path: filepath.Join(restoreStateTestDir(t), "root-maintenance.json")}
	raw, err := store.Save(r, nil)
	if err != nil {
		t.Fatal(err)
	}
	r.Phase = "armed"
	raw, err = store.Save(r, raw)
	if err != nil {
		t.Fatal(err)
	}
	r.Reset.Phase = "writing"
	r.Reset.BootID = "55555555-5555-4555-8555-555555555555"
	r.Reset.Progress = &rootResetProgress{Objects: 300, ManifestSHA256: strings.Repeat("a", 64)}
	raw, err = store.Save(r, raw)
	if err != nil {
		t.Fatal(err)
	}
	r.Reset.Phase = "interrupted"
	r.Reset.Progress.RemovedObjects = 256
	raw, err = store.Save(r, raw)
	if err != nil {
		t.Fatal(err)
	}
	next := copyResetIntent(r)
	next.TaskID = strings.Repeat("f", 64)
	next.Phase = "requested"
	next.Reset.Phase = "requested"
	next.Reset.BootID = ""
	next.Reset.Progress = nil
	if _, err = store.Save(next, raw); err == nil {
		t.Fatal("new key bypassed interrupted original effect")
	}
	if store.CheckNoPending() == nil {
		t.Fatal("partial root was unprotected")
	}
	r.Phase = "failed"
	r.ObservedBootID = "66666666-6666-4666-8666-666666666666"
	if _, err = store.Save(r, raw); err != nil {
		t.Fatal("known later base failure lost original write boot", err)
	}
}

func TestLegacyMaintenanceOmitsResetAndRuntimeKeepsExistingHexProtocol(t *testing.T) {
	r := maintenanceFixture(t)
	raw, _ := json.Marshal(r)
	if strings.Contains(string(raw), "\"reset\"") {
		t.Fatal("legacy schema changed")
	}
	runtime := resetIntentFixture(t).Reset.Binding.Runtime
	runtime.BackendSHA256 = strings.ToUpper(runtime.BackendSHA256)
	if !runtime.Valid() {
		t.Fatal("existing archived hexadecimal digest changed validity")
	}
	r.Reset = resetIntentFixture(t).Reset
	if r.Validate() == nil {
		t.Fatal("exit adopted a reset effect")
	}
}

func TestResetBootGateNeedsNewImmutableCapabilityAndExactOriginalArmedTask(t *testing.T) {
	for _, mode := range []string{"valid", "same-boot", "unarmed", "v2", "other-firmware", "other-root", "other-task", "wrong-target", "missing-reset", "failed-task"} {
		t.Run(mode, func(t *testing.T) {
			r := resetIntentFixture(t)
			_, firmware := firmwareFixture(t)
			firmware.Version = 4
			r.Root.FirmwareID = firmware.ID()
			r.Reset.Binding.Base.FirmwareID = r.Root.FirmwareID
			r.Phase = "armed"
			task := maintenanceTaskFixture(r)
			task.State = execution.AwaitingReboot
			var p map[string]any
			json.Unmarshal(task.Plan.Request.Parameters, &p)
			p["reset"] = r.Reset.Binding
			task.Plan.Request.Parameters, _ = json.Marshal(p)
			root := r.Root
			boot := "55555555-5555-4555-8555-555555555555"
			switch mode {
			case "same-boot":
				boot = r.BeforeBootID
			case "unarmed":
				r.Phase = "requested"
			case "v2":
				firmware.Version = 2
			case "other-firmware":
				firmware.Files[GuardPath] = strings.Repeat("a", 64)
			case "other-root":
				root.Volume.UUID = "other-root"
			case "other-task":
				task.ID = strings.Repeat("f", 64)
			case "wrong-target":
				task.Plan.Request.Targets[0].Mode = "erase"
			case "missing-reset":
				delete(p, "reset")
				task.Plan.Request.Parameters, _ = json.Marshal(p)
			case "failed-task":
				task.State = "failed"
			}
			effect, err := resetBootDecision(&r, root, firmware, boot, task)
			if (err == nil) != (mode == "valid") || effect != (mode == "valid") {
				t.Fatal(mode, effect, err)
			}
		})
	}
}

func TestResetBootGateNeverReplaysPartialOrAlreadyPreparedEffect(t *testing.T) {
	r := resetIntentFixture(t)
	_, firmware := firmwareFixture(t)
	firmware.Version = 4
	r.Root.FirmwareID = firmware.ID()
	r.Reset.Binding.Base.FirmwareID = r.Root.FirmwareID
	r.Phase = "armed"
	r.Reset.BootID = "55555555-5555-4555-8555-555555555555"
	r.Reset.Progress = &rootResetProgress{Objects: 3, RemovedObjects: 3, ManifestSHA256: strings.Repeat("f", 64)}
	task := maintenanceTaskFixture(r)
	task.State = execution.AwaitingReboot
	var params map[string]any
	json.Unmarshal(task.Plan.Request.Parameters, &params)
	params["reset"] = r.Reset.Binding
	task.Plan.Request.Parameters, _ = json.Marshal(params)
	for _, phase := range []string{"writing", "interrupted", "prepared"} {
		r.Reset.Phase = phase
		for _, boot := range []string{r.Reset.BootID, "66666666-6666-4666-8666-666666666666"} {
			effect, err := resetBootDecision(&r, r.Root, firmware, boot, task)
			if effect || (err == nil) != (phase == "prepared" && boot == r.Reset.BootID) {
				t.Fatal("partial effect enabled/replayed", phase, boot, effect, err)
			}
		}
	}
	r.Reset.Phase = "prepared"
	r.Phase = "done"
	r.ObservedBootID = r.Reset.BootID
	task.State = "succeeded"
	task.Response, _ = json.Marshal(map[string]string{"action": "reset", "bootId": r.ObservedBootID, "rootTaskId": r.Root.TaskID, "resourceId": "lv:" + r.Root.Volume.UUID, "fsUuid": r.Root.Volume.FSUUID, "state": "running"})
	root := r.Root
	root.ObservedBootID = "66666666-6666-4666-8666-666666666666"
	if effect, err := resetBootDecision(&r, root, firmware, "77777777-7777-4777-8777-777777777777", task); err != nil || effect {
		t.Fatal("completed historical reset replayed or blocked normal later boot", effect, err)
	}
}

func TestFirmwareVersionsDoNotGrantResetRetroactively(t *testing.T) {
	_, f := firmwareFixture(t)
	for _, version := range []int{1, 2, 3, 4} {
		f.Version = version
		if f.Validate() != nil || f.RootRestoreCapable() != (version >= 2) || f.RootResetCapable() != (version >= 3) || f.RootResetConfigCapable() != (version == 4) {
			t.Fatal(version, f)
		}
	}
}

func TestV3ResetHistoryIsReadableWithoutGrantingNewUnprotectedReset(t *testing.T) {
	r := resetIntentFixture(t)
	_, fw := firmwareFixture(t)
	fw.Version = 3
	r.Root.FirmwareID = fw.ID()
	r.Reset.Binding.Base.FirmwareID = r.Root.FirmwareID
	r.Reset.Binding.MountConfig = ResetMountConfig{}
	raw, _ := json.Marshal(r.Reset.Binding)
	if strings.Contains(string(raw), "mountConfig") {
		t.Fatal("legacy binding acquired a new field")
	}
	r.Phase = "armed"
	task := maintenanceTaskFixture(r)
	task.State = execution.AwaitingReboot
	var params map[string]any
	json.Unmarshal(task.Plan.Request.Parameters, &params)
	params["reset"] = r.Reset.Binding
	task.Plan.Request.Parameters, _ = json.Marshal(params)
	boot := "55555555-5555-4555-8555-555555555555"
	if effect, err := resetBootDecision(&r, r.Root, fw, boot, task); effect || err == nil {
		t.Fatal("v3 gained independent-config protection retroactively", effect, err)
	}
	r.Reset.Phase = "prepared"
	r.Reset.BootID = boot
	r.Reset.Progress = &rootResetProgress{Objects: 1, RemovedObjects: 1, ManifestSHA256: strings.Repeat("f", 64)}
	r.Phase = "done"
	r.ObservedBootID = boot
	task.State = "succeeded"
	task.Response, _ = json.Marshal(map[string]string{"action": "reset", "bootId": boot, "rootTaskId": r.Root.TaskID, "resourceId": "lv:" + r.Root.Volume.UUID, "fsUuid": r.Root.Volume.FSUUID, "state": "running"})
	if !ResetTaskCompleted(task, r) {
		t.Fatal("original v3 success certificate was invalidated")
	}
	if effect, err := resetBootDecision(&r, r.Root, fw, "66666666-6666-4666-8666-666666666666", task); effect || err != nil {
		t.Fatal("completed v3 history blocked a normal boot", effect, err)
	}
}
