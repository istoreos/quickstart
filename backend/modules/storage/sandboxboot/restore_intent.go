package sandboxboot

import (
	"bytes"
	"errors"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"github.com/istoreos/quickstart/backend/modules/storage/statefile"
)

var restorePointPattern = regexp.MustCompile(`^[a-f0-9]{32}$`)
var restoreLVPattern = regexp.MustCompile(`^[A-Za-z0-9-]{1,64}$`)

const RestoreIntentPath = ownership.RootRestorePath

// RestoreIntent is external authority, never part of the restored LV. This
// store grants no write/boot permission: the immutable owner also verifies the
// original task, point journal, actual base, devices and boot before execution.
type RestoreIntent struct {
	Version        int                   `json:"version"`
	TaskID         string                `json:"taskId"`
	Root           ownership.SandboxRoot `json:"root"`
	PointID        string                `json:"pointId"`
	SnapshotUUID   string                `json:"snapshotUuid"`
	Base           BaseIdentity          `json:"base"`
	BeforeBootID   string                `json:"beforeBootId"`
	WriteBootID    string                `json:"writeBootId,omitempty"`
	ObservedBootID string                `json:"observedBootId,omitempty"`
	Phase          string                `json:"phase"`
	SourceSHA256   string                `json:"sourceSHA256,omitempty"`
	ChangedBytes   uint64                `json:"changedBytes"`
	WrittenBytes   uint64                `json:"writtenBytes"`
	VerifiedBytes  uint64                `json:"verifiedBytes"`
	UpdatedAt      string                `json:"updatedAt"`
}

func (r RestoreIntent) Validate() error {
	if r.Version != 1 || !digestPattern.MatchString(r.TaskID) || r.Root.Validate() != nil || r.Root.Phase != "active" || r.TaskID == r.Root.TaskID || !restorePointPattern.MatchString(r.PointID) || !restoreLVPattern.MatchString(r.SnapshotUUID) || r.SnapshotUUID == r.Root.Volume.UUID || r.Base.Validate() != nil || r.Base.FirmwareID != r.Root.FirmwareID || r.Base.BaseUUID != r.Root.BaseUUID || r.BeforeBootID != r.Root.ObservedBootID {
		return errors.New("ROOT_RESTORE_INTENT_INVALID")
	}
	if _, e := time.Parse(time.RFC3339Nano, r.UpdatedAt); e != nil {
		return errors.New("ROOT_RESTORE_TIME_INVALID")
	}
	size, e := strconv.ParseUint(r.Root.Volume.ReservationBytes, 10, 64)
	if e != nil || (r.SourceSHA256 == "" && r.ChangedBytes != 0) || r.ChangedBytes > size || r.ChangedBytes%(64*1024) != 0 || r.WrittenBytes > r.ChangedBytes || r.WrittenBytes%(64*1024) != 0 || r.VerifiedBytes > size || r.VerifiedBytes%(64*1024) != 0 || r.SourceSHA256 != "" && !digestPattern.MatchString(r.SourceSHA256) {
		return errors.New("ROOT_RESTORE_PROGRESS_INVALID")
	}
	switch r.Phase {
	case "requested", "rejected":
		if r.WriteBootID != "" || r.ObservedBootID != "" || r.WrittenBytes != 0 || r.VerifiedBytes != 0 {
			return errors.New("ROOT_RESTORE_NOT_STARTED")
		}
	case "writing", "interrupted", "copied", "boot-verified", "cleanup-pending", "done":
		if !baseUUIDPattern.MatchString(r.WriteBootID) || r.WriteBootID == r.BeforeBootID || !digestPattern.MatchString(r.SourceSHA256) {
			return errors.New("ROOT_RESTORE_WRITE_BOOT_INVALID")
		}
		if r.Phase == "writing" && r.VerifiedBytes != 0 {
			return errors.New("ROOT_RESTORE_UNVERIFIED_WRITE")
		}
		if r.Phase != "writing" && r.Phase != "interrupted" && (r.WrittenBytes != r.ChangedBytes || r.VerifiedBytes != size) {
			return errors.New("ROOT_RESTORE_READBACK_REQUIRED")
		}
		if r.Phase == "boot-verified" || r.Phase == "cleanup-pending" || r.Phase == "done" {
			if r.ObservedBootID != r.WriteBootID {
				return errors.New("ROOT_RESTORE_ACTUAL_BOOT_REQUIRED")
			}
		} else if r.ObservedBootID != "" {
			return errors.New("ROOT_RESTORE_BOOT_PREMATURE")
		}
	default:
		return errors.New("ROOT_RESTORE_PHASE_INVALID")
	}
	return nil
}

type RestoreStore struct{ Path string }

func (s RestoreStore) store() statefile.Store {
	p := s.Path
	if p == "" {
		p = RestoreIntentPath
	}
	return statefile.Store{Path: p, Limit: 96 * 1024}
}
func (s RestoreStore) Load() (*RestoreIntent, []byte, error) {
	var r RestoreIntent
	raw, e := s.store().Load(&r)
	if e != nil || raw == nil {
		return nil, raw, e
	}
	if e = r.Validate(); e != nil {
		return nil, raw, e
	}
	return &r, raw, nil
}
func sameRestoreBinding(a, b RestoreIntent) bool {
	return a.Version == b.Version && a.TaskID == b.TaskID && reflect.DeepEqual(a.Root, b.Root) && a.PointID == b.PointID && a.SnapshotUUID == b.SnapshotUUID && a.Base == b.Base && a.BeforeBootID == b.BeforeBootID
}
func restoreTransition(old, next RestoreIntent) error {
	if !sameRestoreBinding(old, next) {
		return errors.New("ROOT_RESTORE_BINDING_CHANGED")
	}
	if old.SourceSHA256 != "" && (old.SourceSHA256 != next.SourceSHA256 || old.ChangedBytes != next.ChangedBytes) || old.WriteBootID != "" && old.WriteBootID != next.WriteBootID || old.ObservedBootID != "" && old.ObservedBootID != next.ObservedBootID || next.WrittenBytes < old.WrittenBytes || next.VerifiedBytes < old.VerifiedBytes {
		return errors.New("ROOT_RESTORE_PROGRESS_CHANGED")
	}
	allowed := map[string][]string{"requested": {"requested", "writing", "rejected"}, "writing": {"writing", "copied", "interrupted"}, "copied": {"copied", "boot-verified", "interrupted"}, "boot-verified": {"boot-verified", "cleanup-pending", "done"}, "cleanup-pending": {"cleanup-pending", "done"}, "done": {"done"}, "interrupted": {"interrupted"}, "rejected": {"rejected"}}
	for _, p := range allowed[old.Phase] {
		if p == next.Phase {
			return nil
		}
	}
	return errors.New("ROOT_RESTORE_PHASE_REPLAY_REFUSED")
}
func (s RestoreStore) Save(next RestoreIntent, previous []byte) ([]byte, error) {
	if e := next.Validate(); e != nil {
		return nil, e
	}
	old, actual, e := s.Load()
	if e != nil {
		return nil, e
	}
	if !bytes.Equal(actual, previous) {
		return nil, errors.New("ROOT_RESTORE_STATE_CHANGED")
	}
	if old == nil {
		if next.Phase != "requested" {
			return nil, errors.New("ROOT_RESTORE_INITIAL_REQUEST_REQUIRED")
		}
	} else if old.Phase == "done" && next.TaskID != old.TaskID {
		if next.Phase != "requested" {
			return nil, errors.New("ROOT_RESTORE_INITIAL_REQUEST_REQUIRED")
		}
	} else if e = restoreTransition(*old, next); e != nil {
		return nil, e
	}
	return s.store().Save(next, previous)
}

// Keep the exact root reservation; current boot observations may advance while
// this immutable restore request and its creation evidence never get rebound.
func RestoreRootMatches(intent RestoreIntent, root ownership.SandboxRoot) bool {
	return root.Validate() == nil && root.Phase == "active" && intent.Root.TaskID == root.TaskID && intent.Root.FirmwareID == root.FirmwareID && intent.Root.BaseUUID == root.BaseUUID && intent.Root.Pool == root.Pool && intent.Root.Volume == root.Volume && intent.Root.BeforeBootID == root.BeforeBootID
}

func restoreBootDecision(intent *RestoreIntent, root ownership.SandboxRoot, firmware Firmware, boot string) error {
	if intent == nil {
		return nil
	}
	if intent.Validate() != nil || !RestoreRootMatches(*intent, root) || !firmware.RootRestoreCapable() || firmware.ID() != root.FirmwareID || !baseUUIDPattern.MatchString(boot) {
		return errors.New("ROOT_RESTORE_BOOT_BINDING_UNKNOWN")
	}
	switch intent.Phase {
	case "done", "boot-verified", "cleanup-pending":
		return nil
	case "copied":
		if intent.WriteBootID == boot {
			return nil
		}
	case "requested":
		return errors.New("ROOT_RESTORE_OFFLINE_EXECUTOR_NOT_READY")
	}
	return errors.New("ROOT_RESTORE_INCOMPLETE_ROOT_BLOCKED")
}

// Runtime writes must not bypass a pending restore through an old point plan.
// Read-only lists/task lookup remain separate and never call this as a mutation.
func CheckNoPendingRestore() error { return (RestoreStore{}).CheckNoPending() }
func (s RestoreStore) CheckNoPending() error {
	r, _, e := s.Load()
	if e != nil {
		return e
	}
	if r != nil && r.Phase != "done" {
		return errors.New("ROOT_RESTORE_PENDING: 仅核对原恢复任务，其他沙箱修改暂停")
	}
	if r != nil {
		task, err := execution.New(nil, filepath.Join(filepath.Dir(s.store().Path), "tasks")).Peek(r.TaskID)
		if err != nil {
			return errors.New("ROOT_RESTORE_TASK_RESULT_UNKNOWN")
		}
		if !MatchesRestoreBinding(task, *r) || task.State != "succeeded" && task.State != "failed" {
			return errors.New("ROOT_RESTORE_TASK_FINALIZING")
		}
	}
	return nil
}

// Failure observes the durable state after uncertain persistence. A caller's
// locally changed phase can never authorize replay or imply successful copy.
func (s RestoreStore) RecordFailure(binding RestoreIntent) error {
	actual, raw, e := s.Load()
	if e != nil {
		return e
	}
	if actual == nil || !sameRestoreBinding(*actual, binding) {
		return errors.New("ROOT_RESTORE_FAILURE_STATE_UNKNOWN")
	}
	switch actual.Phase {
	case "requested":
		actual.Phase = "rejected"
	case "writing", "copied":
		actual.Phase = "interrupted"
	default:
		return nil
	}
	actual.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	_, e = s.Save(*actual, raw)
	return e
}
