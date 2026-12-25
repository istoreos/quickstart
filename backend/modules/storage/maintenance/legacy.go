package maintenance

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/istoreos/quickstart/backend/models"
	smartconfig "github.com/istoreos/quickstart/backend/modules/smart/config"
	"github.com/istoreos/quickstart/backend/modules/storage/approved"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
)

// LegacyTest shares the same workflow inside the original route's durable task.
func (s *Service) LegacyTest(ctx context.Context, req models.SmartTestRequest) (Report, error) {
	permission, ok := approved.From(ctx)
	if !ok || permission.Request.Action != "smart/test" || !lease.Held(ctx) {
		return Report{}, errors.New("SMART_APPROVAL_REQUIRED")
	}
	snapshot := s.reader.Snapshot(ctx, true)
	for _, r := range snapshot.Resources {
		if r.Kind != "disk" || r.CurrentPath != req.DevicePath {
			continue
		}
		matched := false
		for _, old := range permission.Check.Resources {
			if old.ID == r.ID && old.Identity.Key == r.Identity.Key && old.Revision == r.Revision {
				matched = true
			}
		}
		if !matched {
			return Report{}, errors.New("SMART_APPROVED_SOURCE_CHANGED")
		}
		_, b, e := bind(snapshot, r.ID)
		if e != nil {
			return Report{}, e
		}
		return s.run(ctx, b, req.Type, "legacy-"+time.Now().UTC().Format("20060102T150405.000000000"))
	}
	return Report{}, errors.New("SMART_SOURCE_MISSING")
}

func calendarNext(task *models.SmartConfigTask, after time.Time) (time.Time, error) {
	match := func(text string, value int) bool {
		if text == "*" || text == "" {
			return true
		}
		n, e := strconv.Atoi(text)
		return e == nil && n == value
	}
	candidate := after.Truncate(time.Hour).Add(time.Hour)
	for i := 0; i < 24*366*5; i++ {
		weekday := int(candidate.Weekday())
		if weekday == 0 {
			weekday = 7
		}
		if match(task.Month, int(candidate.Month())) && match(task.DayPerMonth, candidate.Day()) && match(task.DayPerWeek, weekday) && match(task.Hour, candidate.Hour()) {
			return candidate, nil
		}
		candidate = candidate.Add(time.Hour)
	}
	return time.Time{}, errors.New("SMART_CALENDAR_HAS_NO_VERIFIED_NEXT_TIME")
}

// SyncLegacy runs before smartd config replacement, under its admitted lease.
// smartd keeps temperature monitoring, while this service owns all -s work.
func (s *Service) ConfigureLegacy(ctx context.Context, req models.SmartConfigRequest, apply func() error) error {
	if err := smartconfig.Validate(&req); err != nil {
		return err
	}
	if !lease.Held(ctx) || req.Global == nil {
		return errors.New("SMART_CONFIG_LEASE_REQUIRED")
	}
	snapshot := s.reader.Snapshot(ctx, true)
	entries := []Schedule{}
	for _, task := range req.Tasks {
		if task == nil {
			return errors.New("SMART_TASK_INVALID")
		}
		var r inventory.Resource
		found := false
		for _, candidate := range snapshot.Resources {
			if candidate.Kind == "disk" && candidate.CurrentPath == task.DevicePath {
				r = candidate
				found = true
				break
			}
		}
		if !found {
			return errors.New("SMART_TASK_SOURCE_MISSING: 保留原配置，请先核对离线设备")
		}
		_, b, e := bind(snapshot, r.ID)
		if e != nil {
			return e
		}
		next, e := calendarNext(task, time.Now())
		if e != nil {
			return e
		}
		calendar := *task
		entries = append(entries, Schedule{ID: legacyScheduleID(b, calendar), Binding: b, Action: task.Type, IntervalHours: 1, NextAt: next.UTC(), Enabled: req.Global.Enable, Calendar: &calendar})
	}
	prefs := []DevicePreference{}
	for _, device := range req.Devices {
		if device == nil {
			return errors.New("SMART_DEVICE_INVALID")
		}
		found := false
		for _, r := range snapshot.Resources {
			if r.Kind == "disk" && r.CurrentPath == device.DevicePath {
				_, b, e := bind(snapshot, r.ID)
				if e != nil {
					return e
				}
				prefs = append(prefs, DevicePreference{Binding: b, TmpDiff: device.TmpDiff, TmpMax: device.TmpMax})
				found = true
				break
			}
		}
		if !found {
			return errors.New("SMART_CONFIG_SOURCE_MISSING")
		}
	}

	old, e := s.State()
	if e != nil {
		return e
	}
	for i := range entries {
		for _, prior := range old.Schedules {
			if entries[i].ID == prior.ID && same(entries[i].Binding, prior.Binding) {
				entries[i].NextAt = prior.NextAt
				entries[i].LastTask = prior.LastTask
				entries[i].Deferred = prior.Deferred
			}
		}
	}
	for _, prior := range old.Schedules {
		if prior.Calendar == nil {
			entries = append(entries, prior)
		} else if current, exists := snapshot.Resource(prior.Binding.ID); !exists || current.Identity.Key != prior.Binding.Identity {
			prior.Enabled = req.Global.Enable
			entries = append(entries, prior)
		}
	}
	for _, prior := range old.DevicePreferences {
		if current, exists := snapshot.Resource(prior.Binding.ID); !exists || current.Identity.Key != prior.Binding.Identity {
			prefs = append(prefs, prior)
		}
	}
	prospective := old
	prospective.Schedules = entries
	prospective.DevicePreferences = prefs
	if !validState(prospective) {
		return errors.New("MAINTENANCE_CONFIG_LIMIT")
	}
	raw, e := json.Marshal(prospective)
	if e != nil || len(raw) > s.store.Limit-8192 {
		return errors.New("MAINTENANCE_CONFIG_TOO_LARGE")
	}
	e = s.update(func(st *State) error {
		st.PendingLegacy = true
		event(st, "smart-config", "unknown", "SMART配置更新中；提交完成前暂停调度", "")
		return nil
	})
	if e != nil {
		return e
	}
	if e = apply(); e != nil {
		return e
	}
	return s.update(func(st *State) error {
		st.Schedules = entries
		st.DevicePreferences = prefs
		st.PendingLegacy = false
		event(st, "smart-config", "configured", "SMART计划已绑定稳定设备身份；由服务端调度，smartd只监控温度", "")
		return nil
	})
}
func legacyScheduleID(b Binding, c models.SmartConfigTask) string {
	c.DevicePath = b.Identity
	return "legacy-" + hashValue(c)
}

// ProjectLegacy maps retained settings through stable identity, never the old
// device pathname. Missing entries remain in State for viewing, not reassigned.
func (s *Service) ProjectLegacy(ctx context.Context, model *models.SmartConfigResponseResult) error {
	st, e := s.State()
	if e != nil {
		return e
	}
	if len(st.DevicePreferences) == 0 && len(st.Schedules) == 0 {
		return nil
	}
	snapshot := s.reader.Snapshot(ctx, true)
	devices := []*models.SmartConfigDevice{}
	tasks := []*models.SmartConfigTask{}
	for _, p := range st.DevicePreferences {
		r, b, e := bind(snapshot, p.Binding.ID)
		if e == nil && same(b, p.Binding) {
			devices = append(devices, &models.SmartConfigDevice{DevicePath: r.CurrentPath, TmpDiff: p.TmpDiff, TmpMax: p.TmpMax})
		}
	}
	for _, entry := range st.Schedules {
		if entry.Calendar == nil {
			continue
		}
		r, b, e := bind(snapshot, entry.Binding.ID)
		if e == nil && same(b, entry.Binding) {
			task := *entry.Calendar
			task.DevicePath = r.CurrentPath
			tasks = append(tasks, &task)
		}
	}
	model.Devices = devices
	model.Tasks = tasks
	return nil
}
func (s *Service) WithLease(ctx context.Context, run func(context.Context) error) error {
	return s.tasks.WithHostLease(ctx, run)
}
