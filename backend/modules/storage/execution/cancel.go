package execution

import (
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
)

// CancelUnaccepted reserves an idempotency key without executing work. The
// same host lock as Submit closes the late-arrival race. Accepted tasks are
// returned unchanged; their execution is never cancelled by this operation.
func (m *Manager) CancelUnaccepted(key string, allowed bool) (Task, error) {
	if !allowed {
		return Task{}, errors.New("PERMISSION_DENIED")
	}
	if !keyPattern.MatchString(key) {
		return Task{}, errors.New("INVALID_IDEMPOTENCY_KEY")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.degraded != nil {
		return Task{}, fmt.Errorf("JOURNAL_UNAVAILABLE: %w", m.degraded)
	}
	id := hash(key)
	if old, err := m.read(id); err == nil {
		return old, nil
	} else if !os.IsNotExist(err) {
		return Task{}, err
	}
	lock, err := m.lock()
	if err != nil {
		return Task{}, err
	}
	defer unlock(lock)
	if old, err := m.read(id); err == nil {
		return old, nil
	} else if !os.IsNotExist(err) {
		return Task{}, err
	}
	if err = m.admitNewTask(); err != nil {
		return Task{}, err
	}
	now := time.Now().UTC()
	request := writeguard.Request{Action: "cancelled-submission"}
	task := Task{ID: id, Digest: hash(request), Plan: Plan{Request: request, Check: writeguard.Check{Resources: []inventory.Resource{}, LockKeys: []string{}}}, State: "failed", CreatedAt: now, UpdatedAt: now, Steps: []StepResult{{Name: "撤销未接收的提交；未执行存储命令", State: "succeeded"}}, Error: "SUBMISSION_CANCELLED: 此提交标识已撤销；迟到请求不能执行"}
	if err = m.save(task); err != nil {
		return Task{}, err
	}
	return task, nil
}
