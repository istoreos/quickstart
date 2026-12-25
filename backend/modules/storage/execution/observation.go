package execution

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/lease"
)

// ReconcileObserved finishes only an interrupted/unknown owner operation from
// independently verified final facts. It executes no original step, never
// rewrites a failed terminal result, and is not exposed as a generic HTTP verb.
func (m *Manager) ReconcileObserved(ctx context.Context, id, action string, verify func(context.Context, Plan) (json.RawMessage, bool, error)) (Task, error) {
	if action == "" || verify == nil {
		return Task{}, errors.New("OBSERVATION_OWNER_REQUIRED")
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
		return Task{}, errors.New("OBSERVATION_TASK_OWNER_CHANGED")
	}
	if task.State != "queued" && task.State != "running" && task.State != "interrupted" {
		return task, nil
	}
	response, done, err := verify(lease.WithLock(ctx, lock), task.Plan)
	if err != nil || !done {
		return task, err
	}
	if len(response) == 0 || len(response) > 64*1024 || !json.Valid(response) || len(task.Steps) >= 64 {
		return task, errors.New("OBSERVATION_RESULT_INVALID")
	}
	if err = m.observe(ctx, &task); err != nil {
		return task, err
	}
	// Keep any unknown original stage visible. A new explicit read-only proof
	// records completion without claiming that the old process returned.
	task.Steps = append(task.Steps, StepResult{Name: "所属模块只读核实原操作实际结果", State: "succeeded"})
	task.State, task.Error, task.Response = "succeeded", "", append(json.RawMessage(nil), response...)
	task.UpdatedAt = time.Now().UTC()
	if !m.persistLocked(task) {
		return task, errors.New("JOURNAL_UNAVAILABLE: 原操作实际结果未持久化")
	}
	return task, nil
}
