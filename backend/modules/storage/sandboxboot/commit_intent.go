package sandboxboot

import (
	"encoding/json"
	"errors"
	"reflect"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
)

// CommitBinding qualifies the old base and current management/configuration.
// It grants no path, copy command, format or snapshot operation.
type CommitBinding struct {
	Base               BaseIdentity    `json:"base"`
	Runtime            RuntimeIdentity `json:"runtime"`
	CurrentFstabSHA256 string          `json:"currentFstabSHA256"`
}

func (b CommitBinding) Valid(root ownership.SandboxRoot) bool {
	return b.Base.Validate() == nil && b.Base.FirmwareID == root.FirmwareID && b.Base.BaseUUID == root.BaseUUID && b.Runtime.Valid() && digestPattern.MatchString(b.CurrentFstabSHA256)
}

// The future immutable owner scans its source and stages a complete result
// before writing base content. VerifiedObjects means read back, not attempted.
type RootCommitProgress struct {
	SourceSHA256    string        `json:"sourceSHA256"`
	TargetSHA256    string        `json:"targetSHA256"`
	ResultBase      *BaseIdentity `json:"resultBase,omitempty"`
	Objects         uint64        `json:"objects"`
	VerifiedObjects uint64        `json:"verifiedObjects"`
}

type RootCommitState struct {
	Binding  CommitBinding       `json:"binding"`
	Phase    string              `json:"phase"`
	BootID   string              `json:"bootId,omitempty"`
	Progress *RootCommitProgress `json:"progress,omitempty"`
	Cleanup  *rootResetProgress  `json:"cleanup,omitempty"`
}

func (r RootCommitState) BaseVerified() bool {
	return r.Progress != nil && r.Progress.ResultBase != nil && r.Progress.Objects > 0 && r.Progress.VerifiedObjects == r.Progress.Objects && (r.Phase == "base-verified" || r.Phase == "clearing" || r.Phase == "prepared" || r.Phase == "interrupted" && r.Cleanup != nil)
}

func (r RootCommitState) validate(root ownership.SandboxRoot, beforeBoot, phase, observed string) error {
	if !r.Binding.Valid(root) {
		return errors.New("ROOT_COMMIT_BINDING_INVALID")
	}
	if r.Phase == "requested" {
		if r.BootID != "" || r.Progress != nil || r.Cleanup != nil || phase != "requested" && phase != "armed" {
			return errors.New("ROOT_COMMIT_EFFECT_PREMATURE")
		}
		return nil
	}
	if !baseUUIDPattern.MatchString(r.BootID) || r.BootID == beforeBoot || phase != "armed" && phase != "done" && phase != "failed" {
		return errors.New("ROOT_COMMIT_NEW_BOOT_REQUIRED")
	}
	if p := r.Progress; p != nil {
		if !digestPattern.MatchString(p.SourceSHA256) || !digestPattern.MatchString(p.TargetSHA256) || p.Objects == 0 || p.Objects > 65536 || p.VerifiedObjects > p.Objects {
			return errors.New("ROOT_COMMIT_PROGRESS_INVALID")
		}
		if p.ResultBase == nil {
			if p.VerifiedObjects != 0 {
				return errors.New("ROOT_COMMIT_RESULT_MISSING")
			}
		} else if p.ResultBase.Validate() != nil || p.ResultBase.FirmwareID != root.FirmwareID || p.ResultBase.BaseUUID != root.BaseUUID || p.ResultBase.Digest == r.Binding.Base.Digest || p.Objects != uint64(p.ResultBase.Objects) {
			return errors.New("ROOT_COMMIT_RESULT_INVALID")
		}
	}
	if c := r.Cleanup; c != nil {
		if c.Objects > 65536 || c.RemovedObjects > c.Objects || !digestPattern.MatchString(c.ManifestSHA256) {
			return errors.New("ROOT_COMMIT_CLEANUP_INVALID")
		}
	}
	switch r.Phase {
	case "rejected", "staging":
		if r.Progress != nil || r.Cleanup != nil {
			return errors.New("ROOT_COMMIT_EFFECT_PREMATURE")
		}
	case "writing", "base-verified":
		if r.Progress == nil || r.Cleanup != nil || r.Phase == "writing" && r.Progress.ResultBase != nil || r.Phase == "base-verified" && !r.BaseVerified() {
			return errors.New("ROOT_COMMIT_BASE_READBACK_REQUIRED")
		}
	case "clearing", "prepared":
		if !r.BaseVerified() || r.Cleanup == nil || r.Phase == "prepared" && r.Cleanup.RemovedObjects != r.Cleanup.Objects {
			return errors.New("ROOT_COMMIT_CLEANUP_READBACK_REQUIRED")
		}
	case "interrupted":
		if r.Cleanup != nil && !r.BaseVerified() {
			return errors.New("ROOT_COMMIT_CLEAR_BEFORE_VERIFIED_BASE")
		}
	default:
		return errors.New("ROOT_COMMIT_PHASE_INVALID")
	}
	if phase == "done" && (r.Phase != "prepared" || r.BootID != observed) {
		return errors.New("ROOT_COMMIT_ACTUAL_BOOT_REQUIRED")
	}
	return nil
}

func sameCommitBinding(a, b *RootCommitState) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.Binding == b.Binding
}

func commitTransition(old, next MaintenanceIntent) error {
	if old.Commit == nil || next.Commit == nil || !sameCommitBinding(old.Commit, next.Commit) {
		return errors.New("ROOT_COMMIT_BINDING_CHANGED")
	}
	a, b := *old.Commit, *next.Commit
	if a.Phase == b.Phase {
		if !reflect.DeepEqual(a, b) {
			return errors.New("ROOT_COMMIT_PROOF_CHANGED")
		}
		return nil
	}
	if old.Phase != "armed" || next.Phase != "armed" {
		return errors.New("ROOT_COMMIT_EFFECT_NOT_ARMED")
	}
	allowed := a.Phase == "requested" && (b.Phase == "staging" || b.Phase == "rejected") || a.Phase == "staging" && (b.Phase == "writing" || b.Phase == "interrupted") || a.Phase == "writing" && (b.Phase == "base-verified" || b.Phase == "interrupted") || a.Phase == "base-verified" && b.Phase == "clearing" || a.Phase == "clearing" && (b.Phase == "prepared" || b.Phase == "interrupted")
	if !allowed || a.BootID != "" && a.BootID != b.BootID {
		return errors.New("ROOT_COMMIT_REPLAY_REFUSED")
	}
	if a.Progress != nil {
		if b.Progress == nil || a.Progress.SourceSHA256 != b.Progress.SourceSHA256 || a.Progress.TargetSHA256 != b.Progress.TargetSHA256 || a.Progress.Objects != b.Progress.Objects || b.Progress.VerifiedObjects < a.Progress.VerifiedObjects {
			return errors.New("ROOT_COMMIT_SOURCE_OR_RESULT_CHANGED")
		}
	}
	if a.Progress != nil && b.Progress != nil {
		if a.Progress.ResultBase != nil && !reflect.DeepEqual(a.Progress.ResultBase, b.Progress.ResultBase) {
			return errors.New("ROOT_COMMIT_RESULT_CHANGED")
		}
		if a.Progress.ResultBase == nil && b.Progress.ResultBase != nil && (a.Phase != "writing" || b.Phase != "base-verified") {
			return errors.New("ROOT_COMMIT_RESULT_PREMATURE")
		}
	}
	if a.Cleanup != nil && (b.Cleanup == nil || a.Cleanup.Objects != b.Cleanup.Objects || a.Cleanup.ManifestSHA256 != b.Cleanup.ManifestSHA256 || b.Cleanup.RemovedObjects < a.Cleanup.RemovedObjects) {
		return errors.New("ROOT_COMMIT_CLEANUP_CHANGED")
	}
	return nil
}

func CommitTaskCompleted(task execution.Task, r MaintenanceIntent) bool {
	if r.Action != "commit" || r.Validate() != nil || r.Phase != "done" || !MatchesMaintenanceTask(task, r) || task.State != "succeeded" {
		return false
	}
	var result struct{ Action, BootID, RootTaskID, ResourceID, FSUUID, State, BaseDigest string }
	return json.Unmarshal(task.Response, &result) == nil && result.Action == "commit" && result.BootID == r.ObservedBootID && result.RootTaskID == r.Root.TaskID && result.ResourceID == "lv:"+r.Root.Volume.UUID && result.FSUUID == r.Root.Volume.FSUUID && result.State == "running" && result.BaseDigest == r.Commit.Progress.ResultBase.Digest
}

// A future owner may stage once in a new boot. Partial base or cleanup never
// grants root activation, even if an earlier phase happened to finish bytes.
func commitBootDecision(r *MaintenanceIntent, root ownership.SandboxRoot, firmware Firmware, boot string, task execution.Task) (bool, error) {
	if r == nil || r.Action != "commit" {
		return false, nil
	}
	if r.Validate() != nil || !MaintenanceRootMatches(*r, root) || !firmware.RootCommitCapable() || firmware.ID() != root.FirmwareID || !baseUUIDPattern.MatchString(boot) || !MatchesMaintenanceTask(task, *r) {
		return false, errors.New("ROOT_COMMIT_BOOT_BINDING_CHANGED")
	}
	if r.Phase == "done" && CommitTaskCompleted(task, *r) {
		return false, nil
	}
	if r.Phase != "armed" || task.State != execution.AwaitingReboot || boot == r.BeforeBootID || boot == root.BeforeBootID {
		return false, errors.New("ROOT_COMMIT_IMMUTABLE_NEW_BOOT_REQUIRED")
	}
	if r.Commit.Phase == "requested" && root == r.Root {
		return true, nil
	}
	if r.Commit.Phase == "prepared" && r.Commit.BootID == boot {
		return false, nil
	}
	return false, errors.New("ROOT_COMMIT_UNFINISHED_ROOT_BLOCKED: 保留原卷与恢复点，仅核对原回写任务，不直接启用或重复回写、清理或重启")
}
