package recovery

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/freeze"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"github.com/istoreos/quickstart/backend/modules/storage/sandboxboot"
)

const RootPointCachePath = "/overlay/upper/etc/quickstart/storage/root-point-status.json"

type RootPointStatus struct {
	Status
	ReadState inventory.State `json:"readState"`
	SampledAt string          `json:"sampledAt,omitempty"`
}

// RootPointMonitor owns the display observation only. GET reads a detached
// memory snapshot and signals interest; only Run samples under the host lease.
// No GET adopts points, resumes mappings, creates tasks or replays commands.
type RootPointMonitor struct {
	mu                               sync.Mutex
	current                          RootPointStatus
	lastDemand, lastAttempt, sampled time.Time
	wake                             chan struct{}
	now                              func() time.Time
	observe                          func(context.Context) (Status, error)
}

func NewRootPointMonitor(reader Reader, tasks *execution.Manager, guard freeze.Native) *RootPointMonitor {
	owner := NewRootSystemPoints(reader, guard)
	service := New(reader, tasks, owner).WithCache(RootPointCachePath)
	m := newRootPointMonitor(func(ctx context.Context) (Status, error) {
		var status Status
		err := tasks.WithHostLease(ctx, func(ctx context.Context) error {
			view, err := owner.interruptedRootPointStatus(ctx, ownership.SandboxStore{}, sandboxboot.RestoreStore{}, tasks)
			if err != nil {
				return err
			}
			if view != nil {
				status = *view
				return ctx.Err()
			}
			// The completed exit remains a separate owner. Fresh actual stopped
			// facts allow only the stopped point provider, never currentRoot.
			if root, _, e := (ownership.SandboxStore{}).Load(); e == nil && root != nil && root.Phase == "exited" {
				if _, _, e = owner.stoppedRoot(ctx); e == nil {
					status = service.Status(ctx, "")
					return ctx.Err()
				}
			}
			view, err = owner.maintenanceRootPointStatus(ctx, ownership.SandboxStore{}, sandboxboot.MaintenanceStore{}, tasks)
			if err != nil {
				return err
			}
			if view != nil {
				status = *view
				return ctx.Err()
			}
			if _, err := currentRoot(); err != nil {
				return err
			}
			status = service.Status(ctx, "")
			return ctx.Err()
		})
		return status, err
	})
	var saved struct {
		Version int    `json:"version"`
		Status  Status `json:"status"`
	}
	if raw, err := service.cache.Load(&saved); err == nil && raw != nil && saved.Version == 1 && len(saved.Status.Sources) <= 256 && len(saved.Status.Points) <= 8192 {
		m.current.Status = saved.Status
		m.current = unknownRootPointStatus(m.current, "ROOT_POINTS_CHECKING: 上次记录待后台核实")
	}
	return m
}

func emptyRootPointStatus() Status {
	return Status{Sources: []Source{}, Points: []Point{}, Retention: retention}
}

func newRootPointMonitor(observe func(context.Context) (Status, error)) *RootPointMonitor {
	return &RootPointMonitor{current: RootPointStatus{Status: emptyRootPointStatus(), ReadState: inventory.Unavailable}, wake: make(chan struct{}, 1), now: time.Now, observe: observe}
}

func cloneRootPointStatus(v RootPointStatus) RootPointStatus {
	raw, _ := json.Marshal(v)
	var clone RootPointStatus
	_ = json.Unmarshal(raw, &clone)
	return clone
}

func unknownRootPointStatus(v RootPointStatus, reason string) RootPointStatus {
	if reason == "" {
		reason = "ROOT_POINTS_UNKNOWN: 保留原记录，等待后台核实"
	}
	v = cloneRootPointStatus(v)
	v.ReadState = inventory.Stale
	v.Partial, v.Reason = true, reason
	for i := range v.Sources {
		v.Sources[i].Reason = reason
	}
	for i := range v.Points {
		if v.Points[i].State == "available" {
			v.Points[i].State = "unknown"
			v.Points[i].Reason = reason
		}
	}
	return v
}

func (m *RootPointMonitor) Status() RootPointStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	m.lastDemand = now
	select {
	case m.wake <- struct{}{}:
	default:
	}
	v := cloneRootPointStatus(m.current)
	if m.sampled.IsZero() || now.Sub(m.sampled) > 90*time.Second {
		v = unknownRootPointStatus(v, "ROOT_POINTS_CHECKING: 保留原记录，等待后台核实")
	}
	return v
}

// A completed owner task requests new observation without clearing old rows.
func (m *RootPointMonitor) Invalidate() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.lastAttempt = time.Time{}
	m.lastDemand = m.now()
	select {
	case m.wake <- struct{}{}:
	default:
	}
}

func (m *RootPointMonitor) refresh(ctx context.Context) {
	status, err := m.observe(ctx)
	m.mu.Lock()
	defer m.mu.Unlock()
	m.lastAttempt = m.now()
	if err != nil {
		m.current = unknownRootPointStatus(m.current, err.Error())
		return
	}
	if ctx.Err() != nil {
		m.current = unknownRootPointStatus(m.current, ctx.Err().Error())
		return
	}
	if status.Partial {
		// The service's durable display cache retains rows across source loss.
		// For monitors without a cache, keep the last complete rows as well.
		if len(status.Points) == 0 && len(m.current.Points) > 0 {
			status.Points = m.current.Points
		}
		if len(status.Sources) == 0 && len(m.current.Sources) > 0 {
			status.Sources = m.current.Sources
		}
		m.current = unknownRootPointStatus(RootPointStatus{Status: status, SampledAt: m.current.SampledAt}, status.Reason)
		return
	}
	m.sampled = m.now()
	m.current = cloneRootPointStatus(RootPointStatus{Status: status, ReadState: inventory.Fresh, SampledAt: m.sampled.UTC().Format(time.RFC3339Nano)})
}

// Observation is lazy: an unopened sandbox panel causes no recurring base
// hashing or write-lease contention. Requests never wait for this worker.
func (m *RootPointMonitor) Run(ctx context.Context) {
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-m.wake:
		case <-tick.C:
		}
		m.mu.Lock()
		now := m.now()
		wanted := !m.lastDemand.IsZero() && now.Sub(m.lastDemand) <= 90*time.Second && (m.lastAttempt.IsZero() || now.Sub(m.lastAttempt) >= 30*time.Second)
		m.mu.Unlock()
		if !wanted {
			continue
		}
		attempt, cancel := context.WithTimeout(ctx, 45*time.Second)
		m.refresh(attempt)
		cancel()
	}
}
