// Package execution owns bounded durable storage tasks. Providers supply fixed
// steps; the HTTP lifecycle does not own the write lock or the worker lifetime.
package execution

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"sync"
	"syscall"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
)

type Reader interface {
	Snapshot(context.Context, bool) inventory.Snapshot
}
type Plan struct {
	Request   writeguard.Request `json:"request"`
	Check     writeguard.Check   `json:"check"`
	ExpiresAt time.Time          `json:"expiresAt"`
	Signature string             `json:"signature"`
}
type Step struct {
	Verify   bool
	Name     string
	Run      func(context.Context) error
	Response func() json.RawMessage
	// Reboot is permitted only on the final step. Its intent is persisted and
	// the host lease is released before calling it; acceptance is not success.
	Reboot func(context.Context) error
}
type StepResult struct {
	CommandsSucceeded int    `json:"commandsSucceeded,omitempty"`
	Name              string `json:"name"`
	State             string `json:"state"`
	Error             string `json:"error,omitempty"`
}
type Task struct {
	ID                string               `json:"id"`
	Digest            string               `json:"digest"`
	Plan              Plan                 `json:"plan"`
	State             string               `json:"state"`
	CreatedAt         time.Time            `json:"createdAt"`
	UpdatedAt         time.Time            `json:"updatedAt"`
	Steps             []StepResult         `json:"steps"`
	Error             string               `json:"error,omitempty"`
	ObservedResources []inventory.Resource `json:"observedResources,omitempty"`
	ObservedReadState inventory.State      `json:"observedReadState,omitempty"`
	ObservedTopology  string               `json:"observedTopology,omitempty"`
	Response          json.RawMessage      `json:"response,omitempty"`
}
type Manager struct {
	reader       Reader
	dir          string
	secret       [32]byte
	mu           sync.Mutex
	degraded     error
	maxRecords   int
	minFreeBytes uint64
}

var ErrBusy = errors.New("STORAGE_BUSY: 另一项存储操作仍在执行")
var ErrReview = errors.New("REVIEW_REQUIRED: 上次任务中断，必须核对事实后处理")
var keyPattern = regexp.MustCompile(`^[A-Za-z0-9_.:-]{8,128}$`)

const recordLimit = 512 * 1024

func New(reader Reader, dir string) *Manager {
	m := &Manager{reader: reader, dir: dir, maxRecords: 512, minFreeBytes: 4 * recordLimit}
	if _, err := rand.Read(m.secret[:]); err != nil {
		m.degraded = err
	}
	return m
}
func hash(v any) string {
	b, _ := json.Marshal(v)
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}
func (m *Manager) sign(p Plan) string {
	p.Signature = ""
	b, _ := json.Marshal(p)
	h := hmac.New(sha256.New, m.secret[:])
	h.Write(b)
	return hex.EncodeToString(h.Sum(nil))
}
func (m *Manager) Preflight(ctx context.Context, request writeguard.Request, allowed bool) (Plan, error) {
	// A preflight has no persistent or provider write side effects.
	check, err := writeguard.Evaluate(m.reader.Snapshot(ctx, true), request, allowed)
	if err != nil {
		return Plan{}, err
	}
	p := Plan{Request: request, Check: check, ExpiresAt: time.Now().UTC().Add(5 * time.Minute)}
	p.Signature = m.sign(p)
	return p, nil
}

// PreflightBuild compiles a domain plan against the exact snapshot committed
// by its eligibility check, avoiding a second, differently sampled geometry.
func (m *Manager) PreflightBuild(ctx context.Context, allowed bool, build func(inventory.Snapshot) (writeguard.Request, error)) (Plan, error) {
	if !allowed {
		return Plan{}, errors.New("PERMISSION_DENIED")
	}
	snapshot := m.reader.Snapshot(ctx, true)
	request, err := build(snapshot)
	if err != nil {
		return Plan{}, err
	}
	check, err := writeguard.Evaluate(snapshot, request, allowed)
	if err != nil {
		return Plan{}, err
	}
	p := Plan{Request: request, Check: check, ExpiresAt: time.Now().UTC().Add(5 * time.Minute)}
	p.Signature = m.sign(p)
	return p, nil
}

func (m *Manager) validate(ctx context.Context, p Plan, allowed bool) error {
	expected := m.sign(p)
	if !hmac.Equal([]byte(expected), []byte(p.Signature)) {
		return errors.New("INVALID_CONFIRMATION: 确认内容已改变")
	}
	if time.Now().After(p.ExpiresAt) {
		return errors.New("PLAN_EXPIRED: 请重新预检")
	}
	check, err := writeguard.Evaluate(m.reader.Snapshot(ctx, true), p.Request, allowed)
	if err != nil {
		return err
	}
	if check.Fingerprint != p.Check.Fingerprint {
		return errors.New("PLAN_CHANGED: 资源、挂载或能力已变化，请重新预检")
	}
	return nil
}

// Validate rechecks a signed, expiring preparation without creating a task.
// Domain services must additionally recheck their live occupancy evidence.
func (m *Manager) Validate(ctx context.Context, p Plan, allowed bool) error {
	return m.validate(ctx, p, allowed)
}

// LimitExpiry can shorten a locally signed plan, never extend or rebind it.
func (m *Manager) LimitExpiry(p Plan, limit time.Time) (Plan, error) {
	if !hmac.Equal([]byte(m.sign(p)), []byte(p.Signature)) {
		return Plan{}, errors.New("INVALID_CONFIRMATION")
	}
	if limit.Before(p.ExpiresAt) {
		p.ExpiresAt = limit
		p.Signature = m.sign(p)
	}
	return p, nil
}

// Submit commits intent before starting work, holding a process and host flock
// until all step outcomes have been handled. An acknowledged task never replays.
func (m *Manager) Submit(ctx context.Context, p Plan, key string, allowed bool, steps []Step) (Task, error) {
	if !allowed {
		return Task{}, errors.New("PERMISSION_DENIED")
	}
	if !keyPattern.MatchString(key) {
		return Task{}, errors.New("INVALID_IDEMPOTENCY_KEY")
	}
	if len(steps) == 0 || len(steps) > 64 {
		return Task{}, errors.New("INVALID_STEPS")
	}
	id := hash(key)
	digest := hash(p.Request)
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.degraded != nil {
		return Task{}, fmt.Errorf("JOURNAL_UNAVAILABLE: %w", m.degraded)
	}
	if old, err := m.read(id); err == nil {
		if old.Digest != digest {
			return Task{}, errors.New("IDEMPOTENCY_CONFLICT")
		}
		return old, nil
	} else if !os.IsNotExist(err) {
		return Task{}, err
	}
	lock, err := m.lock()
	if err != nil {
		return Task{}, err
	}
	accepted := false
	defer func() {
		if !accepted {
			unlock(lock)
		}
	}()
	// The lock may have been held by another process; reread after acquiring it.
	if old, err := m.read(id); err == nil {
		if old.Digest != digest {
			return Task{}, errors.New("IDEMPOTENCY_CONFLICT")
		}
		return old, nil
	} else if !os.IsNotExist(err) {
		return Task{}, err
	}
	if err = m.admitNewTask(); err != nil {
		return Task{}, err
	}
	if err = m.validate(ctx, p, allowed); err != nil {
		return Task{}, err
	}
	now := time.Now().UTC()
	task := Task{ID: id, Digest: digest, Plan: p, State: "queued", CreatedAt: now, UpdatedAt: now, Steps: []StepResult{}}
	for index, step := range steps {
		if step.Name == "" || len(step.Name) > 120 || step.Run == nil || step.Reboot != nil && index != len(steps)-1 {
			return Task{}, errors.New("INVALID_STEP")
		}
		task.Steps = append(task.Steps, StepResult{Name: step.Name, State: "pending"})
	}
	if err = m.save(task); err != nil {
		return Task{}, err
	}
	accepted = true
	workerTask := task
	workerTask.Steps = append([]StepResult(nil), task.Steps...)
	go m.run(workerTask, steps, lock)
	return task, nil
}
func (m *Manager) run(task Task, steps []Step, lock *os.File) {
	released := false
	release := func() {
		if !released {
			unlock(lock)
			released = true
		}
	}
	defer release()
	finish := func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		m.persistLocked(task)
		// Local readers must not observe completion before the worker releases
		// its lease. Other processes still serialize through the same flock.
		release()
	}
	ctx, cancel := context.WithTimeout(lease.WithTaskID(lease.WithLock(context.Background(), lock), task.ID), 24*time.Hour)
	defer cancel()
	// Panics leave a durable interrupted task, never a successful one.
	defer func() {
		if value := recover(); value != nil {
			task.State = "interrupted"
			task.Error = "执行异常，需核对实际状态"
			finish()
		}
	}()

	var commandFailure error
	observe := func(cleanup bool) lease.Observer {
		return func(name string, run func() error) error {
			if commandFailure != nil && !cleanup {
				return commandFailure
			}
			index := len(task.Steps) - 1
			merge := index >= len(steps) && task.Steps[index].Name == bounded(name, 120) && task.Steps[index].State == "succeeded"
			if !merge && len(task.Steps) >= 512 {
				commandFailure = errors.New("TASK_STEP_LIMIT: 步骤记录已达限额，停止后续操作")
				return commandFailure
			}
			if !merge {
				index = len(task.Steps)
				task.Steps = append(task.Steps, StepResult{Name: bounded(name, 120), State: "pending"})
			}
			task.Steps[index].State = "running"
			if !m.persist(task) {
				commandFailure = errors.New("JOURNAL_UNAVAILABLE: 写入前无法保存步骤")
				return commandFailure
			}
			err := run()
			task.Steps[index].State = "succeeded"
			if err == nil {
				task.Steps[index].CommandsSucceeded++
			}
			if err != nil {
				task.Steps[index].State = "failed"
				task.Steps[index].Error = bounded(err.Error(), 2048)
				if commandFailure == nil || !cleanup {
					commandFailure = err
				}
			}
			if !m.persist(task) {
				commandFailure = errors.New("JOURNAL_UNAVAILABLE: 步骤结果未持久化，停止执行")
				return commandFailure
			}
			return err
		}
	}
	ctx = lease.WithObserver(ctx, observe(false))
	ctx = lease.WithCleanupObserver(ctx, observe(true))
	task.State = "running"
	for i, step := range steps {
		task.Steps[i].State = "running"
		if !m.persist(task) {
			return
		}
		err := step.Run(ctx)
		discardResponse := err == nil && commandFailure != nil
		if err == nil && commandFailure != nil {
			err = commandFailure
			task.Response = nil
		}
		if step.Response != nil && !discardResponse {
			response := step.Response()
			if len(response) > 64*1024 {
				task.State = "interrupted"
				task.Error = "结果超出记录限额，需核对状态"
				finish()
				return
			}
			task.Response = append(json.RawMessage(nil), response...)
		}
		if err != nil {
			task.Steps[i].State = "failed"
			task.Steps[i].Error = bounded(err.Error(), 2048)
			task.State = "failed"
			task.Error = "执行失败；已完成步骤不会自动回滚"
			if step.Verify {
				task.State = "interrupted"
				task.Error = "命令已执行，但最终事实读取失败；结果待核实"
				task.Response = nil
			}
			for j := i + 1; j < len(task.Steps); j++ {
				if task.Steps[j].State == "pending" {
					task.Steps[j].State = "not-run"
				}
			}
			m.observe(ctx, &task)
			finish()
			return
		}
		if step.Reboot != nil {
			task.State = AwaitingReboot
			task.Steps[i].State = "waiting"
			if !m.persist(task) {
				return
			}
			// A second process may now reconcile the durable task. Never write
			// this local copy again after the reboot callback has started.
			release()
			m.requestReboot(task.ID, step.Reboot)
			return
		}
		task.Steps[i].State = "succeeded"
		if !m.persist(task) {
			return
		}
	}
	if err := m.observe(ctx, &task); err != nil {
		task.State = "interrupted"
		task.Error = "命令已执行，但最终事实读取失败；结果待核实"
		task.Response = nil
	} else {
		task.State = "succeeded"
	}
	finish()
}
func bounded(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}
func (m *Manager) persist(task Task) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.persistLocked(task)
}
func (m *Manager) persistLocked(task Task) bool {
	task.UpdatedAt = time.Now().UTC()
	if err := m.save(task); err != nil {
		m.degraded = err
		return false
	}
	return true
}
func (m *Manager) Get(id string) (Task, error) { m.mu.Lock(); defer m.mu.Unlock(); return m.read(id) }
func (m *Manager) List() ([]Task, error)       { m.mu.Lock(); defer m.mu.Unlock(); return m.list() }

// Reconcile is read-only toward disks. It records observations after a worker
// process disappeared. Explicit acknowledgement releases the interrupted task;
// it does not infer success, undo work, or replay any step.
func (m *Manager) Reconcile(ctx context.Context, id string, acknowledge, allowed bool) (Task, error) {
	if !allowed {
		return Task{}, errors.New("PERMISSION_DENIED")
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
	if task.State != "queued" && task.State != "running" && task.State != "interrupted" {
		return task, nil
	}
	snapshot := m.reader.Snapshot(ctx, true)
	if snapshot.ReadState != inventory.Fresh {
		return Task{}, errors.New("RECONCILE_UNAVAILABLE: 当前库存无法核对")
	}
	for _, id := range []string{"blocks", "mounts", "swap", "applications"} {
		fresh := false
		for _, source := range snapshot.Sources {
			if source.ID == id && source.ReadState == inventory.Fresh {
				fresh = true
			}
		}
		if !fresh {
			return Task{}, errors.New("RECONCILE_UNAVAILABLE: 关键来源未成功读取：" + id)
		}
	}
	for _, r := range snapshot.Resources {
		if r.ReadState != inventory.Fresh {
			return Task{}, errors.New("RECONCILE_UNAVAILABLE: 存在待核实资源")
		}
	}

	task.ObservedTopology = snapshot.TopologyRevision
	task.Response = nil
	task.State = "interrupted"
	task.Error = "任务中断；已读取当前拓扑，未重放写命令"
	for i := range task.Steps {
		if task.Steps[i].State == "running" {
			task.Steps[i].State = "unknown"
		}
		if task.Steps[i].State == "pending" {
			task.Steps[i].State = "not-run"
		}
	}
	if acknowledge {
		task.State = "failed"
		task.Error += "；已确认查看，后续操作必须重新预检"
	}
	task.UpdatedAt = time.Now().UTC()
	return task, m.save(task)
}

// LookupKey is used before re-preflighting a legacy retry: completed work may
// have deliberately changed the target and must still return its prior task.
func (m *Manager) LookupKey(key string) (Task, error) {
	if !keyPattern.MatchString(key) {
		return Task{}, errors.New("INVALID_IDEMPOTENCY_KEY")
	}
	return m.Get(hash(key))
}

// Peek reads the durable record without acknowledging interruption or creating
// a lock directory. Owning preflights use it to classify already attempted
// commands while retaining their zero-write contract.
func (m *Manager) Peek(id string) (Task, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.read(id)
}

func (m *Manager) observe(ctx context.Context, task *Task) error {
	snapshot := m.reader.Snapshot(ctx, true)
	task.ObservedTopology = snapshot.TopologyRevision
	task.ObservedReadState = snapshot.ReadState
	task.ObservedResources = []inventory.Resource{}
	paths := map[string]bool{}
	ids := map[string]bool{}
	for _, r := range task.Plan.Check.Resources {
		paths[r.CurrentPath] = true
		ids[r.ID] = true
	}
	related := map[string]bool{}
	for id := range ids {
		related[id] = true
	}
	// A confirmed range can disappear after creation. Include the live block
	// at its observed path before walking children, so readback shows new nodes.
	for _, r := range snapshot.Resources {
		if r.CurrentPath != "" && paths[r.CurrentPath] {
			related[r.ID] = true
		}
	}
	for changed := true; changed; {
		changed = false
		for _, r := range snapshot.Resources {
			if related[r.ID] {
				continue
			}
			for _, parent := range r.Parents {
				if related[parent] {
					related[r.ID] = true
					changed = true
					break
				}
			}
		}
	}

	for _, r := range snapshot.Resources {
		if related[r.ID] || (r.CurrentPath != "" && paths[r.CurrentPath]) {
			task.ObservedResources = append(task.ObservedResources, r)
			if len(task.ObservedResources) >= 32 {
				break
			}
		}
	}
	if err := freshCore(snapshot); err != nil {
		return err
	}
	for _, r := range task.ObservedResources {
		if r.ReadState != inventory.Fresh {
			return errors.New("结果来源已过期")
		}
	}
	return nil

}

func freshCore(snapshot inventory.Snapshot) error {
	if snapshot.ReadState != inventory.Fresh {
		return errors.New("当前库存尚未核实")
	}
	for _, id := range []string{"blocks", "mounts", "swap", "applications"} {
		fresh := false
		for _, source := range snapshot.Sources {
			if source.ID == id && source.ReadState == inventory.Fresh {
				fresh = true
			}
		}
		if !fresh {
			return errors.New("关键来源读取失败：" + id)
		}
	}
	return nil
}

// VerificationStep records a real final read, rather than a placeholder phase.
func (m *Manager) VerificationStep(check writeguard.Check) Step {
	return Step{Verify: true, Name: "读取执行后实际状态", Run: func(ctx context.Context) error { task := Task{Plan: Plan{Check: check}}; return m.observe(ctx, &task) }}
}

func (m *Manager) admitNewTask() error {
	history, err := m.list()
	if err != nil {
		return err
	}
	for _, old := range history {
		if old.State == "running" || old.State == "queued" || old.State == "interrupted" || old.State == AwaitingReboot {
			return ErrReview
		}
	}
	if len(history) >= m.maxRecords {
		return errors.New("HISTORY_FULL: 任务历史已满，请先导出并清理已完成记录")
	}
	var fs syscall.Statfs_t
	if err := syscall.Statfs(m.dir, &fs); err != nil {
		return err
	}
	if fs.Bavail*uint64(fs.Bsize) < m.minFreeBytes {
		return errors.New("JOURNAL_FULL: 持久任务空间不足")
	}
	return nil
}
