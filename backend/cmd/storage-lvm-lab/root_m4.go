package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"github.com/istoreos/quickstart/backend/modules/storage/sandboxapp"
	"github.com/istoreos/quickstart/backend/modules/storage/sandboxboot"
	"github.com/istoreos/quickstart/backend/modules/storage/statefile"
)

// This fixed fixture invokes the production service and its durable task;
// there is no second formatter, startup engine or controllable device path.
type rootM4Native struct {
	sandboxapp.Native
	requested chan error
}

func (n rootM4Native) Reboot(ctx context.Context) error {
	err := n.Native.Reboot(ctx)
	n.requested <- err
	return err
}

func enableRootM4(ctx context.Context, round int) (map[string]any, error) {
	resume := round != 0
	previousTask := "8603256d767a0087be2a9949a2a6c5bc752339058556c405081b44a6c0af7158"
	if round == 3 {
		previousTask = "c0ad2f62ef9e46c8bd1c18b20639326b058d264487fc647ce222649101c9a8a9"
	}
	if round == 4 {
		previousTask = "21f119210da5fbfa435a89443619bd8ab0a9594285a705ab92fd93b9e29f215a"
		dmi, err := os.ReadFile("/sys/class/dmi/id/product_serial")
		if err != nil || strings.TrimSpace(string(dmi)) != "QS-M4-EXTRA1-FINAL-20261130" {
			return nil, errors.New("FINAL_EXTRA1_COPY_REQUIRED")
		}
	}
	if round == 5 {
		previousTask = "537781d591d6d3ad997025fa33394de99ca73c0766e152843feb7fcbd9b9efaf"
		dmi, err := os.ReadFile("/sys/class/dmi/id/product_serial")
		if err != nil || strings.TrimSpace(string(dmi)) != "QS-M4-LATERBOOT-20261130" {
			return nil, errors.New("LATERBOOT_OWNED_COPY_REQUIRED")
		}
	}
	result := map[string]any{"kind": "owned-M4-production-root-start", "rootLVEnabled": false}
	boot, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	bootID := strings.TrimSpace(string(boot))
	if err != nil || (!resume && bootID != "02f1a888-39c0-4a20-988f-c286bb453008") || (resume && (bootID == "02f1a888-39c0-4a20-988f-c286bb453008" || bootID == "29ee535b-03da-4c8e-b171-461e365a2586" || len(bootID) != 36)) {
		return result, errors.New("EXCLUSIVE_M4_BOOT_REQUIRED")
	}
	serial, err := os.ReadFile("/sys/class/block/nvme0n1/device/serial")
	if err != nil || strings.TrimSpace(string(serial)) != "QS-M4-ROOT-20261130" {
		return result, errors.New("EXCLUSIVE_M4_NVME_REQUIRED")
	}
	reader := inventory.New(inventory.SystemHost{})
	native := rootM4Native{Native: sandboxapp.Native{Reader: reader}, requested: make(chan error, 1)}
	owner := sandboxapp.Service{Reader: reader, Tasks: execution.New(reader, "/etc/quickstart/storage/tasks"), Ownership: ownership.Store{Path: ownership.Path}, Preparation: native}
	status := owner.Status(ctx)
	if status.Current == nil || status.Current.Kind != "base" || status.Current.UUID != "aeff47af-c4e3-43a2-a78b-92f13cfe5655" {
		return result, errors.New("EXCLUSIVE_M4_BASE_REQUIRED")
	}
	root, _, err := owner.Roots.Load()
	validPhase := root != nil && (root.Phase == "boot-failed" || round == 4 && root.Phase == "initializing")
	if err != nil || (!resume && root != nil) || (resume && (root == nil || root.TaskID != previousTask || !validPhase)) {
		return result, errors.New("M4_EXISTING_ROOT_INTENT: inspect original task; never initialize again")
	}
	if round == 5 {
		old, readErr := owner.Tasks.Peek(previousTask)
		if readErr != nil || old.State != "succeeded" || root.ObservedBootID != bootID {
			return result, errors.New("LATERBOOT_CURRENT_FAILURE_AND_HISTORICAL_SUCCESS_REQUIRED")
		}
	}
	registry, _, err := owner.Ownership.Load()
	if err != nil {
		return result, err
	}
	matched := false
	for _, v := range registry.Volumes {
		if v.ID == "e46b46405cae59e91dcc8aae" && v.PoolID == "ff3e1229ecab42222047d575" && v.UUID == "Bu6cgW-hw9e-XfEz-kiV8-3awg-lN1K-Vfkoa7" && v.FSUUID == "27842762-2031-43fa-86d8-03c2c07672fb" && v.ReservationBytes == "4294967296" && v.Initialization == "raw" && v.Purpose == "generic" {
			matched = true
		}
	}
	if !matched {
		return result, errors.New("M4_EXACT_EXISTING_RAW_VOLUME_REQUIRED")
	}
	kind, key, fixturePath := "enable", "m4-root-enable-20261130-r1", "/etc/quickstart/storage/m4-root-start-fixture.json"
	if resume {
		kind, key, fixturePath = "resume", "m4-root-resume-20261130-r2", "/etc/quickstart/storage/m4-root-resume-r2-fixture.json"
	}
	if round == 3 {
		key, fixturePath = "m4-root-resume-20261130-r3", "/etc/quickstart/storage/m4-root-resume-r3-fixture.json"
	}
	if round == 4 {
		key, fixturePath = "m4-root-resume-20261130-extra1", "/etc/quickstart/storage/m4-root-extra1-fixture.json"
		facts, _, proofErr := sandboxboot.Proof(reader.Snapshot(ctx, true), *root, registry)
		if proofErr != nil {
			return result, proofErr
		}
		info, infoErr := (inventory.SystemHost{}).Ext4Geometry(facts.Filesystem)
		if infoErr != nil || !info.JournalNeedsRecovery {
			return result, errors.New("FINAL_COPY_MUST_RETAIN_ORIGINAL_PENDING_JOURNAL")
		}
		result["beforeSuperblock"] = info
	}
	if round == 5 {
		key, fixturePath = "m4-root-laterboot-resume-20261130-r1", "/etc/quickstart/storage/m4-root-laterboot-r1-fixture.json"
		facts, _, proofErr := sandboxboot.Proof(reader.Snapshot(ctx, true), *root, registry)
		if proofErr != nil {
			return result, proofErr
		}
		info, infoErr := (inventory.SystemHost{}).Ext4Geometry(facts.Filesystem)
		if infoErr != nil {
			return result, infoErr
		}
		result["beforeSuperblock"] = info
	}
	preview, err := owner.Preflight(ctx, sandboxapp.Draft{Kind: kind, ResourceID: "lv:Bu6cgW-hw9e-XfEz-kiV8-3awg-lN1K-Vfkoa7"}, true)
	if err != nil {
		return result, err
	}
	if resume {
		var parameters sandboxapp.Parameters
		if err = json.Unmarshal(preview.Plan.Request.Parameters, &parameters); err != nil || parameters.AllowFormat || parameters.PreviousTaskID != root.TaskID || (round != 4 && round != 5 && parameters.FirmwareID == root.FirmwareID) {
			return result, errors.New("M4_RESUME_REQUIRES_EXISTING_FILESYSTEM_AND_NEW_FIRMWARE")
		}
	}
	result["preview"] = preview
	result["idempotencyKey"] = key
	journal := statefile.Store{Path: fixturePath, Limit: 512 * 1024}
	var previous map[string]any
	raw, err := journal.Load(&previous)
	if err != nil || raw != nil {
		return result, errors.New("M4_FIXTURE_ALREADY_RECORDED: inspect original key before any retry")
	}
	raw, err = journal.Save(result, nil)
	if err != nil {
		return result, err
	}
	task, err := owner.Apply(ctx, preview.Plan, key, sandboxapp.Confirmation, true, true)
	if err != nil {
		return result, err
	}
	result["taskId"] = task.ID
	result["productionApplyAccepted"] = true
	if _, err = journal.Save(result, raw); err != nil {
		return result, err
	}
	for {
		select {
		case err = <-native.requested:
			result["rebootRequested"] = true
			return result, err
		case <-ctx.Done():
			return result, ctx.Err()
		case <-time.After(250 * time.Millisecond):
			current, readErr := owner.Tasks.Peek(task.ID)
			if readErr != nil {
				return result, readErr
			}
			if current.State == "failed" || current.State == "interrupted" {
				result["task"] = current
				return result, errors.New("M4_START_TASK_STOPPED: " + current.Error)
			}
		}
	}
}
