package sandboxboot

import (
	"encoding/json"
	"errors"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
)

// ResetBinding is immutable across request, boot effect and reconciliation.
// It names no snapshot and grants neither filesystem nor volume access.
type ResetBinding struct {
	Base        BaseIdentity     `json:"base"`
	Runtime     RuntimeIdentity  `json:"runtime"`
	MountConfig ResetMountConfig `json:"mountConfig,omitzero"`
}

type RootResetState struct {
	Binding  ResetBinding       `json:"binding"`
	Phase    string             `json:"phase"`
	BootID   string             `json:"bootId,omitempty"`
	Progress *rootResetProgress `json:"progress,omitempty"`
}

func (b ResetBinding) Valid(root ownership.SandboxRoot) bool {
	return b.Base.Validate() == nil && b.Base.FirmwareID == root.FirmwareID && b.Base.BaseUUID == root.BaseUUID && b.Runtime.Valid() && (b.MountConfig == (ResetMountConfig{}) || b.MountConfig.Valid())
}

func (r RootResetState) validate(root ownership.SandboxRoot, beforeBoot, phase, observed string) error {
	if !r.Binding.Valid(root) {
		return errors.New("ROOT_RESET_BINDING_INVALID")
	}
	if r.Phase == "requested" {
		if r.BootID != "" || r.Progress != nil || phase != "requested" && phase != "armed" {
			return errors.New("ROOT_RESET_EFFECT_PREMATURE")
		}
		return nil
	}
	if !baseUUIDPattern.MatchString(r.BootID) || r.BootID == beforeBoot || phase != "armed" && phase != "done" && phase != "failed" {
		return errors.New("ROOT_RESET_NEW_BOOT_REQUIRED")
	}
	if r.Progress != nil && (r.Progress.Objects > 65536 || r.Progress.RemovedObjects > r.Progress.Objects || !digestPattern.MatchString(r.Progress.ManifestSHA256)) {
		return errors.New("ROOT_RESET_PROGRESS_INVALID")
	}
	switch r.Phase {
	case "writing", "prepared", "interrupted":
		if r.Progress == nil {
			return errors.New("ROOT_RESET_PROGRESS_REQUIRED")
		}
		if r.Phase == "prepared" && r.Progress.RemovedObjects != r.Progress.Objects {
			return errors.New("ROOT_RESET_READBACK_REQUIRED")
		}
	case "rejected":
		if r.Progress != nil {
			return errors.New("ROOT_RESET_REJECTED_AFTER_EFFECT")
		}
	default:
		return errors.New("ROOT_RESET_PHASE_INVALID")
	}
	if phase == "done" && (r.Phase != "prepared" || r.BootID != observed) {
		return errors.New("ROOT_RESET_ACTUAL_BOOT_REQUIRED")
	}
	return nil
}

func sameResetBinding(a, b *RootResetState) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.Binding == b.Binding
}

func resetTransition(old, next MaintenanceIntent) error {
	if old.Reset == nil || next.Reset == nil || !sameResetBinding(old.Reset, next.Reset) {
		return errors.New("ROOT_RESET_BINDING_CHANGED")
	}
	a, b := *old.Reset, *next.Reset
	if a.Phase == b.Phase {
		ra, _ := json.Marshal(a)
		rb, _ := json.Marshal(b)
		if string(ra) != string(rb) {
			return errors.New("ROOT_RESET_PROOF_CHANGED")
		}
		return nil
	}
	if old.Phase != "armed" || next.Phase != "armed" {
		return errors.New("ROOT_RESET_EFFECT_NOT_ARMED")
	}
	allowed := a.Phase == "requested" && (b.Phase == "writing" || b.Phase == "rejected") || a.Phase == "writing" && (b.Phase == "prepared" || b.Phase == "interrupted")
	if !allowed || a.BootID != "" && a.BootID != b.BootID || (b.Phase == "prepared" || b.Phase == "interrupted") && (a.Progress == nil || b.Progress == nil || a.Progress.Objects != b.Progress.Objects || a.Progress.ManifestSHA256 != b.Progress.ManifestSHA256 || b.Progress.RemovedObjects < a.Progress.RemovedObjects) {
		return errors.New("ROOT_RESET_REPLAY_REFUSED")
	}
	return nil
}

// A completed reset must have the one successful original task and the actual
// same-LV/FS boot result. An empty upper or a prepared record alone is no proof.
func ResetTaskCompleted(task execution.Task, r MaintenanceIntent) bool {
	if r.Action != "reset" || r.Validate() != nil || r.Phase != "done" || !MatchesMaintenanceTask(task, r) || task.State != "succeeded" {
		return false
	}
	var result struct{ Action, BootID, RootTaskID, ResourceID, FSUUID, State string }
	return json.Unmarshal(task.Response, &result) == nil && result.Action == "reset" && result.BootID == r.ObservedBootID && result.RootTaskID == r.Root.TaskID && result.ResourceID == "lv:"+r.Root.Volume.UUID && result.FSUUID == r.Root.Volume.FSUUID && result.State == "running"
}

// resetBootDecision is a write/activation gate, not the reset effect. An armed
// request can clear only once in a real new immutable boot. Prepared allows
// activation in that same boot; an incomplete later boot never replays it.
func resetBootDecision(r *MaintenanceIntent, root ownership.SandboxRoot, firmware Firmware, boot string, task execution.Task) (effect bool, err error) {
	if r == nil || r.Action != "reset" {
		return false, nil
	}
	if r.Validate() != nil || !MaintenanceRootMatches(*r, root) || !firmware.RootResetCapable() || firmware.ID() != root.FirmwareID || !baseUUIDPattern.MatchString(boot) || !MatchesMaintenanceTask(task, *r) {
		return false, errors.New("ROOT_RESET_BOOT_BINDING_CHANGED")
	}
	if r.Phase == "done" && ResetTaskCompleted(task, *r) {
		return false, nil
	}
	if !firmware.RootResetConfigCapable() || !r.Reset.Binding.MountConfig.Valid() {
		return false, errors.New("ROOT_RESET_MOUNT_CONFIG_BOOT_UNAVAILABLE")
	}
	if r.Phase != "armed" || task.State != execution.AwaitingReboot || boot == r.BeforeBootID || boot == root.BeforeBootID {
		return false, errors.New("ROOT_RESET_IMMUTABLE_NEW_BOOT_REQUIRED")
	}
	if r.Reset.Phase == "requested" && root == r.Root {
		return true, nil
	}
	if r.Reset.Phase == "prepared" && r.Reset.BootID == boot {
		return false, nil
	}
	return false, errors.New("ROOT_RESET_UNFINISHED_ROOT_BLOCKED: 保留原卷与恢复点，仅核对原重置任务，不直接启用或重复清理")
}
