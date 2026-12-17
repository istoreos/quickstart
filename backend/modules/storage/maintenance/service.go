package maintenance

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"github.com/istoreos/quickstart/backend/modules/storage/statefile"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
)

type Service struct {
	reader   Reader
	tasks    *execution.Manager
	provider Provider
	store    statefile.Store
	mu       sync.Mutex
	poll     time.Duration
}

func New(r Reader, m *execution.Manager, p Provider, path string) *Service {
	return &Service{reader: r, tasks: m, provider: p, store: statefile.Store{Path: path, Limit: 512 * 1024}, poll: 5 * time.Second}
}
func validState(st State) bool {
	return st.Version == 1 && len(st.Schedules) <= 64 && len(st.Active) <= 32 && len(st.Samples) <= 128 && len(st.Events) <= 256 && len(st.DevicePreferences) <= 128
}
func (s *Service) load() (State, []byte, error) {
	var st State
	raw, e := s.store.Load(&st)
	if e != nil {
		return st, nil, e
	}
	if raw == nil {
		st = State{Version: 1, Schedules: []Schedule{}, Active: []Active{}, Samples: []Sample{}, Events: []Event{}}
	}
	if !validState(st) {
		return st, nil, errors.New("MAINTENANCE_STATE_INVALID")
	}
	return st, raw, nil
}
func (s *Service) State() (State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, _, e := s.load()
	return st, e
}
func (s *Service) update(run func(*State) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, raw, e := s.load()
	if e != nil {
		return e
	}
	if e = run(&st); e != nil {
		return e
	}
	if !validState(st) {
		return errors.New("MAINTENANCE_STATE_LIMIT: 保留现有记录，不能接受更多维护")
	}
	_, e = s.store.Save(st, raw)
	return e
}
func event(st *State, id, state, message, task string) {
	st.Events = append(st.Events, Event{At: time.Now().UTC(), ResourceID: id, State: state, Message: message, TaskID: task})
	if len(st.Events) > 256 {
		st.Events = st.Events[len(st.Events)-256:]
	}
}
func bind(snapshot inventory.Snapshot, id string) (inventory.Resource, Binding, error) {
	r, ok := snapshot.Resource(id)
	if !ok || r.ReadState != inventory.Fresh || !r.Identity.Reliable || r.Identity.Key == "" || (r.Kind != "disk" && r.Kind != "md") {
		return r, Binding{}, errors.New("MAINTENANCE_IDENTITY_UNKNOWN")
	}
	b := Binding{ID: r.ID, Identity: r.Identity.Key, Physical: []string{}}
	seen := map[string]bool{}
	var visit func(string) error
	visit = func(id string) error {
		if seen[id] {
			return nil
		}
		seen[id] = true
		x, ok := snapshot.Resource(id)
		if !ok || !x.Identity.Reliable || x.ReadState != inventory.Fresh {
			return errors.New("MAINTENANCE_PHYSICAL_SOURCE_UNKNOWN")
		}
		if x.Kind == "disk" {
			b.Physical = append(b.Physical, x.ID+"|"+x.Identity.Key)
		}
		for _, p := range x.Parents {
			if e := visit(p); e != nil {
				return e
			}
		}
		return nil
	}
	if e := visit(id); e != nil {
		return r, b, e
	}
	sort.Strings(b.Physical)
	if len(b.Physical) == 0 {
		return r, b, errors.New("MAINTENANCE_PHYSICAL_SOURCE_UNKNOWN")
	}
	return r, b, nil
}
func hashValue(v any) string {
	raw, _ := json.Marshal(v)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:16])
}
func same(a, b Binding) bool {
	return a.ID == b.ID && a.Identity == b.Identity && slices.Equal(a.Physical, b.Physical)
}
func (s *Service) resolve(ctx context.Context, b Binding) (inventory.Resource, inventory.Snapshot, error) {
	snapshot := s.reader.Snapshot(ctx, true)
	r, current, e := bind(snapshot, b.ID)
	if e != nil {
		return r, snapshot, e
	}
	if !same(b, current) {
		return r, snapshot, errors.New("MAINTENANCE_SOURCE_CHANGED")
	}
	return r, snapshot, nil
}
func validAction(kind, action string) bool {
	if kind == "md" {
		return action == "check" || action == "repair"
	}
	return kind == "disk" && (action == "short" || action == "long" || action == "conveyance" || action == "offline")
}
func impact(action string) string {
	if action == "repair" {
		return "校验并请求内核修正冗余差异；会写入阵列，不能修复文件内容，请先备份"
	}
	if action == "check" {
		return "检查冗余一致性；会产生重I/O，内核处理读错误可能写入，不承诺绝对只读或文件内容修复"
	}
	return "提交设备自检；可能影响性能或唤醒设备。请求成功不等于自检通过"
}
func (s *Service) Preview(ctx context.Context, id, action string, allowed bool) (Preview, error) {
	var result Preview
	if err := s.admitHistory(); err != nil {
		return result, err
	}
	p, e := s.tasks.PreflightBuild(ctx, allowed, func(snapshot inventory.Snapshot) (writeguard.Request, error) {
		r, b, e := bind(snapshot, id)
		if e != nil {
			return writeguard.Request{}, e
		}
		if !validAction(r.Kind, action) {
			return writeguard.Request{}, errors.New("MAINTENANCE_ACTION_UNSUPPORTED")
		}
		if r.ReadOnly {
			return writeguard.Request{}, errors.New("MAINTENANCE_READONLY")
		}
		if e = s.provider.Busy(ctx, snapshot, b); e != nil {
			return writeguard.Request{}, e
		}
		observed, err := s.provider.Read(ctx, r)
		if err != nil {
			return writeguard.Request{}, err
		}
		if r.Kind == "md" && observed.Degraded != nil && *observed.Degraded != "0" {
			return writeguard.Request{}, errors.New("MAINTENANCE_DEGRADED: 阵列降级，先核对成员恢复")
		}
		if observed.State == "unsupported" || observed.State == "sleeping" {
			return writeguard.Request{}, errors.New("MAINTENANCE_UNAVAILABLE: " + observed.Message)
		}
		result = Preview{Binding: b, Action: action, Impact: impact(action)}
		params, _ := json.Marshal(struct {
			Binding Binding `json:"binding"`
			Action  string  `json:"action"`
		}{b, action})
		caps := []string{"smart"}
		if r.Kind == "md" {
			caps = []string{"raid"}
		}
		return writeguard.Request{Action: "storage-maintenance", Targets: []writeguard.Target{{ID: id, Mode: "maintain"}}, Capabilities: caps, Parameters: params}, nil
	})
	result.Plan = p
	return result, e
}
func (s *Service) Apply(ctx context.Context, in Apply, allowed bool) (execution.Task, error) {
	if !allowed {
		return execution.Task{}, errors.New("PERMISSION_DENIED")
	}
	if in.Preview.Plan.Request.Action != "storage-maintenance" || len(in.Preview.Plan.Request.Targets) != 1 || in.Preview.Plan.Request.Targets[0].ID != in.Preview.Binding.ID || in.Preview.Plan.Request.Targets[0].Mode != "maintain" {
		return execution.Task{}, errors.New("MAINTENANCE_PLAN_INVALID")
	}
	var params struct {
		Binding Binding `json:"binding"`
		Action  string  `json:"action"`
	}
	if json.Unmarshal(in.Preview.Plan.Request.Parameters, &params) != nil || !same(params.Binding, in.Preview.Binding) || params.Action != in.Preview.Action || in.Confirm != params.Binding.Identity {
		return execution.Task{}, errors.New("MAINTENANCE_CONFIRMATION_REQUIRED")
	}
	var report Report
	task, e := s.tasks.Submit(ctx, in.Preview.Plan, in.Key, allowed, []execution.Step{{Name: "提交并跟踪维护真实结果", Run: func(ctx context.Context) error {
		var e error
		report, e = s.run(ctx, params.Binding, params.Action, in.Key)
		return e
	}, Response: func() json.RawMessage { raw, _ := json.Marshal(report); return raw }}})
	return task, e
}
func terminal(state string) bool {
	return state == "completed" || state == "failed" || state == "aborted" || state == "unsupported"
}
func (s *Service) record(b Binding, report Report) error {
	return s.update(func(st *State) error {
		for i := range st.Active {
			if same(st.Active[i].Binding, b) {
				st.Active[i].Report = report
			}
		}
		return nil
	})
}
func sample(st *State, b Binding, r Report) {
	for i := range st.Samples {
		if same(st.Samples[i].Binding, b) {
			st.Samples[i].Report = r
			return
		}
	}
	st.Samples = append(st.Samples, Sample{b, r})
	if len(st.Samples) > 128 {
		st.Samples = st.Samples[len(st.Samples)-128:]
	}
}
func (s *Service) finish(b Binding, report Report, clear bool) error {
	return s.update(func(st *State) error {
		sample(st, b, report)
		for i := range st.Active {
			if same(st.Active[i].Binding, b) {
				st.Active[i].Report = report
			}
		}
		taskID := ""
		for _, a := range st.Active {
			if same(a.Binding, b) {
				taskID = a.TaskID
			}
		}
		if clear {
			st.Active = slices.DeleteFunc(st.Active, func(a Active) bool { return same(a.Binding, b) })
		}
		event(st, b.ID, report.State, report.Message, taskID)
		return nil
	})
}

// Refresh persists observations under the same host lease, without starting a
// test. Missing tools/source keep old samples available and active work blocked.
func (s *Service) Refresh(ctx context.Context, id string, allowed bool) (Report, error) {
	if !allowed {
		return Report{}, errors.New("PERMISSION_DENIED")
	}
	var result Report
	e := s.tasks.WithHostLease(ctx, func(ctx context.Context) error {
		r, b, e := bind(s.reader.Snapshot(ctx, true), id)
		if e != nil {
			return e
		}
		st, e := s.State()
		if e != nil {
			return e
		}
		previous := Report{}
		for _, a := range st.Active {
			if same(a.Binding, b) {
				previous = a.Report
				if previous.RequestedAction == "" {
					previous.RequestedAction = a.Action
				}
			}
		}
		if previous.RequestedAction != "" || previous.EvidenceCursor != "" {
			result, e = s.provider.Poll(ctx, r, previous)
		} else {
			result, e = s.provider.Read(ctx, r)
		}
		if e != nil {
			return e
		}
		return s.finish(b, result, terminal(result.State))
	})
	return result, e
}
func (s *Service) SaveSchedule(ctx context.Context, entry Schedule, allowed bool) (State, error) {
	if !allowed {
		return State{}, errors.New("PERMISSION_DENIED")
	}
	e := s.tasks.WithHostLease(ctx, func(ctx context.Context) error {
		r, b, e := bind(s.reader.Snapshot(ctx, true), entry.Binding.ID)
		if e != nil {
			return e
		}
		if entry.Calendar != nil || !validAction(r.Kind, entry.Action) || entry.Action == "abort" || entry.IntervalHours < 1 || entry.IntervalHours > 24*366 || entry.NextAt.Before(time.Now().Add(-time.Minute)) || entry.NextAt.After(time.Now().Add(366*24*time.Hour)) {
			return errors.New("MAINTENANCE_SCHEDULE_INVALID")
		}
		entry.Binding = b
		sum := sha256.Sum256([]byte(b.Identity + "|" + entry.Action))
		id := hex.EncodeToString(sum[:16])
		if entry.ID != "" && entry.ID != id {
			return errors.New("MAINTENANCE_SCHEDULE_IDENTITY_CHANGED")
		}
		entry.ID = id
		return s.update(func(st *State) error {
			for i := range st.Schedules {
				if st.Schedules[i].ID == id {
					entry.LastTask = st.Schedules[i].LastTask
					st.Schedules[i] = entry
					return nil
				}
			}
			if len(st.Schedules) >= 64 {
				return errors.New("MAINTENANCE_SCHEDULE_FULL")
			}
			st.Schedules = append(st.Schedules, entry)
			return nil
		})
	})
	if e != nil {
		return State{}, e
	}
	return s.State()
}

// Tick runs in the server, independently of browsers. A due slot has a stable
// idempotency key; restart looks up that original task, never starts it twice.
func (s *Service) Tick(ctx context.Context, now time.Time) error {
	st, e := s.State()
	if e != nil {
		return e
	}
	if st.PendingLegacy {
		return errors.New("SMART_CONFIG_PENDING: 配置更新未确认，请重新核对保存")
	}
	for _, entry := range st.Schedules {
		if !entry.Enabled || entry.NextAt.After(now) {
			continue
		}
		key := "maintenance-" + entry.ID + "-" + entry.NextAt.UTC().Format("20060102T150405")
		task, lookup := s.tasks.LookupKey(key)
		if os.IsNotExist(lookup) {
			r, _, resolve := s.resolve(ctx, entry.Binding)
			_ = r
			if resolve != nil {
				e = resolve
			} else {
				var p Preview
				p, e = s.Preview(ctx, entry.Binding.ID, entry.Action, true)
				if e == nil {
					task, e = s.Apply(ctx, Apply{Preview: p, Key: key, Confirm: entry.Binding.Identity}, true)
				}
			}
		} else {
			e = lookup
		}
		errText := ""
		if e != nil {
			errText = e.Error()
		}
		save := s.tasks.WithHostLease(ctx, func(ctx context.Context) error {
			return s.update(func(current *State) error {
				for i := range current.Schedules {
					v := &current.Schedules[i]
					if v.ID != entry.ID || !v.NextAt.Equal(entry.NextAt) {
						continue
					}
					if e != nil {
						if v.Deferred != errText {
							event(current, entry.Binding.ID, "deferred", errText, "")
						}
						v.Deferred = errText
					} else {
						v.LastTask = task.ID
						v.Deferred = ""
						v.NextAt = now.Add(time.Duration(v.IntervalHours) * time.Hour)
						if v.Calendar != nil {
							next, err := calendarNext(v.Calendar, now)
							if err != nil {
								return err
							}
							v.NextAt = next.UTC()
						}
					}
				}
				return nil
			})
		})
		if save != nil && !errors.Is(save, execution.ErrBusy) {
			return save
		}
	}
	return nil
}
func (s *Service) Run(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		_ = s.Tick(ctx, time.Now().UTC())
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *Service) run(ctx context.Context, binding Binding, action, key string) (Report, error) {
	r, snapshot, e := s.resolve(ctx, binding)
	if e != nil {
		return Report{}, e
	}
	if !validAction(r.Kind, action) || r.ReadOnly {
		return Report{}, errors.New("MAINTENANCE_ACTION_UNAVAILABLE")
	}
	if e = s.provider.Busy(ctx, snapshot, binding); e != nil {
		return Report{}, e
	}
	if e = s.admitHistory(); e != nil {
		return Report{}, e
	}
	e = s.update(func(st *State) error {
		for _, a := range st.Active {
			if same(a.Binding, binding) {
				return errors.New("MAINTENANCE_ALREADY_ACTIVE")
			}
		}
		st.Active = append(st.Active, Active{Binding: binding, Action: action, Key: key, StartedAt: time.Now().UTC(), TaskID: lease.TaskID(ctx), Report: Report{State: "unknown", Message: "请求接收结果待核实"}})
		event(st, binding.ID, "submitted", "维护意图已持久保存", lease.TaskID(ctx))
		return nil
	})
	if e != nil {
		return Report{}, e
	}
	report, e := s.provider.Start(ctx, r, action)
	if e != nil {
		if report.State == "" {
			report = Report{State: "unknown", Message: "请求接收结果待核实：" + e.Error(), SampledAt: time.Now().UTC()}
		}
		_ = s.finish(binding, report, false)
		return report, e
	}
	if report.State == "submitted" || report.State == "running" {
		for {
			if e = s.record(binding, report); e != nil {
				return report, e
			}
			select {
			case <-ctx.Done():
				return report, ctx.Err()
			case <-time.After(s.poll):
			}
			r, _, e = s.resolve(ctx, binding)
			if e != nil {
				return report, e
			}
			report, e = s.provider.Poll(ctx, r, report)
			if e != nil {
				return report, e
			}
			if report.State != "running" && report.State != "submitted" {
				break
			}
		}
	}
	if e = s.finish(binding, report, terminal(report.State)); e != nil {
		return report, e
	}
	if report.State != "completed" && report.State != "aborted" {
		return report, fmt.Errorf("维护结果 %s: %s", report.State, report.Message)
	}
	return report, nil
}

func (s *Service) admitHistory() error {
	st, e := s.State()
	if e != nil {
		return e
	}
	raw, e := json.Marshal(st)
	if e != nil {
		return e
	}
	if len(raw) > s.store.Limit-64*1024 {
		return errors.New("MAINTENANCE_HISTORY_FULL: 保留已有记录，需先导出并处理历史容量，暂停接受新维护")
	}
	return nil
}
