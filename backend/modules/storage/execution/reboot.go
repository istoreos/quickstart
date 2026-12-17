package execution

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/lease"
)

const AwaitingReboot = "awaiting-reboot"

// A verification error means facts are still unknown. Only the owning
// service's explicit, verified result can finish a task after a reboot.
type BootResult struct {
	State    string // pending, succeeded, failed
	Reason   string
	Response json.RawMessage
}

func callReboot(run func(context.Context) error) (err error) {
	defer func() {
		if recover() != nil {
			err = errors.New("REBOOT_REQUEST_UNKNOWN: 重启请求结果待核实")
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return run(ctx)
}
func (m *Manager) requestReboot(id string, run func(context.Context) error) {
	err := callReboot(run)
	if err == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	lock, lockErr := m.lock()
	if lockErr != nil {
		return
	}
	defer unlock(lock)
	current, readErr := m.read(id)
	if readErr != nil || current.State != AwaitingReboot {
		return
	}
	current.Error = "重启请求尚未确认；保留原任务，不重复初始化"
	if len(current.Steps) > 0 {
		if index, phaseErr := waitingStep(current); phaseErr == nil {
			current.Steps[index].Error = bounded(err.Error(), 2048)
		}
	}
	m.persistLocked(current)
}

func waitingStep(task Task) (int, error) {
	index := -1
	for i, step := range task.Steps {
		if step.State == "waiting" {
			if index >= 0 {
				return -1, errors.New("REBOOT_TASK_PHASE_INVALID")
			}
			index = i
		}
	}
	if index < 0 {
		return -1, errors.New("REBOOT_TASK_PHASE_INVALID")
	}
	return index, nil
}

// ReconcileReboot is an internal owning-service seam, never a generic HTTP
// completion endpoint. Verify receives the accepted plan under the host lease;
// it must prove the new boot and exact domain outcome, without replaying work.
func (m *Manager) ReconcileReboot(ctx context.Context, id, action string, verify func(context.Context, Plan) (BootResult, error)) (Task, error) {
	if action == "" || verify == nil {
		return Task{}, errors.New("REBOOT_OWNER_REQUIRED")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	lock, err := m.lock()
	if err != nil {
		return Task{}, err
	}
	defer unlock(lock)
	task, err := m.read(id)
	if err != nil {
		return Task{}, err
	}
	if task.Plan.Request.Action != action {
		return Task{}, errors.New("REBOOT_TASK_OWNER_CHANGED")
	}
	if task.State != AwaitingReboot {
		return task, nil
	}
	index, err := waitingStep(task)
	if err != nil {
		return Task{}, err
	}
	result, err := verify(lease.WithLock(ctx, lock), task.Plan)
	if err != nil {
		return task, err
	}
	if result.State == "pending" {
		return task, nil
	}
	if result.State != "succeeded" && result.State != "failed" {
		return task, errors.New("REBOOT_RESULT_INVALID")
	}
	if len(result.Response) > 64*1024 || len(result.Response) > 0 && !json.Valid(result.Response) {
		return task, errors.New("REBOOT_RESULT_INVALID")
	}
	if err = m.observe(ctx, &task); err != nil {
		return task, fmt.Errorf("REBOOT_OBSERVATION_UNKNOWN: %w", err)
	}
	task.State = result.State
	task.Steps[index].State = result.State
	task.Response = append(json.RawMessage(nil), result.Response...)
	task.Error = ""
	task.Steps[index].Error = ""
	if result.State == "failed" {
		task.Error = bounded(result.Reason, 2048)
		if task.Error == "" {
			task.Error = "重启后未完成预期切换，保留实际阶段"
		}
		task.Steps[index].Error = task.Error
	}
	if !m.persistLocked(task) {
		return task, errors.New("JOURNAL_UNAVAILABLE: 重启结果未持久化")
	}
	return task, nil
}
