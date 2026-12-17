package sandboxboot

import (
	"bytes"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"github.com/istoreos/quickstart/backend/modules/storage/statefile"
)

// MaintenanceIntent records a separate task without rebinding the original
// sandbox or its points. It contains no filesystem command, path or format flag.
type MaintenanceIntent struct {
	Version            int                   `json:"version"`
	TaskID             string                `json:"taskId"`
	Action             string                `json:"action"`
	Root               ownership.SandboxRoot `json:"root"`
	BeforeBootID       string                `json:"beforeBootId"`
	PointHistoryDigest string                `json:"pointHistoryDigest"`
	ObservedBootID     string                `json:"observedBootId,omitempty"`
	Phase              string                `json:"phase"`
	UpdatedAt          string                `json:"updatedAt"`
	Reset              *RootResetState       `json:"reset,omitempty"`
	Commit             *RootCommitState      `json:"commit,omitempty"`
}

func (r MaintenanceIntent) Validate() error {
	if r.Version != 1 || !digestPattern.MatchString(r.TaskID) || !digestPattern.MatchString(r.PointHistoryDigest) || r.TaskID == r.Root.TaskID || r.Root.Validate() != nil || !baseUUIDPattern.MatchString(r.BeforeBootID) || r.Action != "exit" && r.Action != "reenter" && r.Action != "release" && r.Action != "reset" && r.Action != "commit" || (r.Action == "exit" || r.Action == "reset" || r.Action == "commit") && (r.Root.Phase != "active" || r.Root.ObservedBootID != r.BeforeBootID) || (r.Action == "reenter" || r.Action == "release") && r.Root.Phase != "exited" {
		return errors.New("SANDBOX_MAINTENANCE_INTENT_INVALID")
	}
	if r.Action == "reset" {
		if r.Reset == nil {
			return errors.New("ROOT_RESET_BINDING_REQUIRED")
		}
		if err := r.Reset.validate(r.Root, r.BeforeBootID, r.Phase, r.ObservedBootID); err != nil {
			return err
		}
	} else if r.Reset != nil {
		return errors.New("ROOT_RESET_FOREIGN_MAINTENANCE")
	}
	if r.Action == "commit" {
		if r.Commit == nil {
			return errors.New("ROOT_COMMIT_BINDING_REQUIRED")
		}
		if err := r.Commit.validate(r.Root, r.BeforeBootID, r.Phase, r.ObservedBootID); err != nil {
			return err
		}
	} else if r.Commit != nil {
		return errors.New("ROOT_COMMIT_FOREIGN_MAINTENANCE")
	}
	if _, err := time.Parse(time.RFC3339Nano, r.UpdatedAt); err != nil {
		return errors.New("SANDBOX_MAINTENANCE_TIME_INVALID")
	}
	switch r.Phase {
	case "requested", "armed":
		if r.ObservedBootID != "" {
			return errors.New("SANDBOX_MAINTENANCE_BOOT_PREMATURE")
		}
	case "done", "failed":
		if !baseUUIDPattern.MatchString(r.ObservedBootID) || r.Action != "release" && r.ObservedBootID == r.BeforeBootID {
			return errors.New("SANDBOX_MAINTENANCE_NEW_BOOT_REQUIRED")
		}
	default:
		return errors.New("SANDBOX_MAINTENANCE_PHASE_INVALID")
	}
	return nil
}

type MaintenanceStore struct{ Path string }

func CheckNoPendingRootChange() error {
	if err := (RestoreStore{}).CheckNoPending(); err != nil {
		return err
	}
	return (MaintenanceStore{}).CheckNoPending()
}

func (s MaintenanceStore) store() statefile.Store {
	p := s.Path
	if p == "" {
		p = ownership.RootMaintenancePath
	}
	return statefile.Store{Path: p, Limit: 96 * 1024}
}
func (s MaintenanceStore) Load() (*MaintenanceIntent, []byte, error) {
	var r MaintenanceIntent
	raw, err := s.store().Load(&r)
	if err != nil || raw == nil {
		return nil, raw, err
	}
	if err = r.Validate(); err != nil {
		return nil, raw, err
	}
	return &r, raw, nil
}
func sameMaintenanceBinding(a, b MaintenanceIntent) bool {
	return a.Version == b.Version && a.TaskID == b.TaskID && a.Action == b.Action && a.Root == b.Root && a.BeforeBootID == b.BeforeBootID && a.PointHistoryDigest == b.PointHistoryDigest && sameResetBinding(a.Reset, b.Reset) && sameCommitBinding(a.Commit, b.Commit)
}
func (s MaintenanceStore) Save(next MaintenanceIntent, previous []byte) ([]byte, error) {
	if err := next.Validate(); err != nil {
		return nil, err
	}
	old, actual, err := s.Load()
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(actual, previous) {
		return nil, errors.New("SANDBOX_MAINTENANCE_STATE_CHANGED")
	}
	if old == nil || old.Phase == "done" && old.TaskID != next.TaskID {
		if next.Phase != "requested" {
			return nil, errors.New("SANDBOX_MAINTENANCE_REQUEST_REQUIRED")
		}
		if old != nil && (old.Action == "release" && (next.Action != "exit" && next.Action != "reset" && next.Action != "commit" || next.Root.TaskID == old.Root.TaskID) || old.Action != "release" && (old.Action == next.Action && next.Action != "reset" && next.Action != "commit" || !MaintenanceRootMatches(*old, next.Root))) {
			return nil, errors.New("SANDBOX_MAINTENANCE_SEQUENCE_CHANGED")
		}
	} else {
		if !sameMaintenanceBinding(*old, next) {
			return nil, errors.New("SANDBOX_MAINTENANCE_BINDING_CHANGED")
		}
		allowed := old.Phase == next.Phase && old.ObservedBootID == next.ObservedBootID || old.Phase == "requested" && next.Phase == "armed" || old.Phase == "armed" && (next.Phase == "done" || next.Phase == "failed")
		if !allowed {
			return nil, errors.New("SANDBOX_MAINTENANCE_REPLAY_REFUSED")
		}
		if next.Action == "reset" {
			if err = resetTransition(*old, next); err != nil {
				return nil, err
			}
		}
		if next.Action == "commit" {
			if err = commitTransition(*old, next); err != nil {
				return nil, err
			}
		}
	}
	return s.store().Save(next, previous)
}
func MaintenanceRootMatches(r MaintenanceIntent, root ownership.SandboxRoot) bool {
	return root.Validate() == nil && r.Root.TaskID == root.TaskID && r.Root.BeforeBootID == root.BeforeBootID && r.Root.FirmwareID == root.FirmwareID && r.Root.BaseUUID == root.BaseUUID && r.Root.Pool == root.Pool && r.Root.Volume == root.Volume
}
func MatchesMaintenanceTask(task execution.Task, r MaintenanceIntent) bool {
	var p struct {
		Action             string                `json:"action"`
		Root               ownership.SandboxRoot `json:"root"`
		BeforeBootID       string                `json:"beforeBootId"`
		PointHistoryDigest string                `json:"pointHistoryDigest"`
		Reset              *ResetBinding         `json:"reset,omitempty"`
		Commit             *CommitBinding        `json:"commit,omitempty"`
	}
	if task.ID != r.TaskID || task.Plan.Request.Action != "root-sandbox-"+r.Action || len(task.Plan.Request.Targets) != 1 || task.Plan.Request.Targets[0].ID != "lv:"+r.Root.Volume.UUID || task.Plan.Request.Targets[0].Mode != "maintain" || json.Unmarshal(task.Plan.Request.Parameters, &p) != nil || p.Action != r.Action || !reflect.DeepEqual(p.Root, r.Root) || p.BeforeBootID != r.BeforeBootID || p.PointHistoryDigest != r.PointHistoryDigest {
		return false
	}
	if r.Action == "commit" {
		return r.Commit != nil && p.Commit != nil && *p.Commit == r.Commit.Binding && p.Reset == nil && task.Plan.Request.RootSandboxClaim == nil && len(task.Plan.Request.MountBindings) == 0
	}
	if p.Commit != nil {
		return false
	}
	return r.Action != "reset" && p.Reset == nil || r.Action == "reset" && r.Reset != nil && p.Reset != nil && *p.Reset == r.Reset.Binding && task.Plan.Request.RootSandboxClaim == nil && len(task.Plan.Request.MountBindings) == 0
}
func (s MaintenanceStore) CheckNoPending() error {
	r, raw, err := s.Load()
	if err != nil || r == nil {
		return err
	}
	if r.Phase != "done" {
		return errors.New("SANDBOX_MAINTENANCE_PENDING: 仅核对原维护任务，其他沙箱修改暂停")
	}
	task, err := execution.New(nil, filepath.Join(filepath.Dir(s.store().Path), "tasks")).Peek(r.TaskID)
	if err != nil || !MatchesMaintenanceTask(task, *r) || task.State != "succeeded" {
		return errors.New("SANDBOX_MAINTENANCE_TASK_FINALIZING")
	}
	if r.Action == "release" {
		taskRaw, e := json.Marshal(task)
		if e != nil {
			return e
		}
		complete, e := ownership.MaintenanceReleaseCompleted(raw, taskRaw)
		if e != nil || !complete {
			return errors.New("SANDBOX_RELEASE_RESULT_UNKNOWN: 保留原解除任务，其他修改暂停")
		}
	}
	if r.Action == "reset" && !ResetTaskCompleted(task, *r) {
		return errors.New("ROOT_RESET_RESULT_UNKNOWN: 保留原重置任务，其他修改暂停")
	}
	if r.Action == "commit" && !CommitTaskCompleted(task, *r) {
		return errors.New("ROOT_COMMIT_RESULT_UNKNOWN: 保留原回写任务，其他修改暂停")
	}
	return nil
}
