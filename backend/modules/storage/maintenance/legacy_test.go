package maintenance

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/istoreos/quickstart/backend/models"
)

func legacyRequest() models.SmartConfigRequest {
	return models.SmartConfigRequest{Global: &models.SmartConfigGlobal{Enable: true, Powermode: "standby", TmpDiff: 5, TmpMax: 50}, Devices: []*models.SmartConfigDevice{{DevicePath: "/dev/sdb", TmpDiff: 4, TmpMax: 44}}, Tasks: []*models.SmartConfigTask{{DevicePath: "/dev/sdb", Type: "short", Month: "*", DayPerMonth: "*", DayPerWeek: "*", Hour: "8"}}}
}
func configure(t *testing.T, s *Service, req models.SmartConfigRequest, apply func() error) error {
	t.Helper()
	return s.WithLease(context.Background(), func(ctx context.Context) error { return s.ConfigureLegacy(ctx, req, apply) })
}
func TestLegacySettingsAndCalendarFollowIdentityAndKeepOriginalDueSlot(t *testing.T) {
	s, r, _ := fixture(t)
	req := legacyRequest()
	if e := configure(t, s, req, func() error { return nil }); e != nil {
		t.Fatal(e)
	}
	st, e := s.State()
	if e != nil || len(st.Schedules) != 1 || len(st.DevicePreferences) != 1 {
		t.Fatal(st, e)
	}
	original := st.Schedules[0].NextAt
	r.mu.Lock()
	r.s.Resources[0].CurrentPath = "/dev/sdz"
	r.mu.Unlock()
	model := &models.SmartConfigResponseResult{}
	if e = s.ProjectLegacy(context.Background(), model); e != nil {
		t.Fatal(e)
	}
	if model.Devices[0].DevicePath != "/dev/sdz" || model.Devices[0].TmpMax != 44 || model.Tasks[0].DevicePath != "/dev/sdz" {
		t.Fatal(model)
	}
	req.Devices = model.Devices
	req.Tasks = model.Tasks
	if e = configure(t, s, req, func() error { return nil }); e != nil {
		t.Fatal(e)
	}
	st, _ = s.State()
	if !st.Schedules[0].NextAt.Equal(original) {
		t.Fatal("hotplug skipped a due slot")
	}
}
func TestFailedLegacyConfigCannotRunUncommittedSchedules(t *testing.T) {
	s, _, p := fixture(t)
	req := legacyRequest()
	if e := configure(t, s, req, func() error { return errors.New("smartd reload failed") }); e == nil {
		t.Fatal("failure hidden")
	}
	st, e := s.State()
	if e != nil || !st.PendingLegacy || len(st.Schedules) != 0 {
		t.Fatal(st, e)
	}
	if e = s.Tick(context.Background(), time.Now().Add(24*time.Hour)); e == nil || p.started != 0 {
		t.Fatal("pending configuration executed", e)
	}
	if e = configure(t, s, req, func() error { return nil }); e != nil {
		t.Fatal(e)
	}
	st, _ = s.State()
	if st.PendingLegacy || len(st.Schedules) != 1 {
		t.Fatal(st)
	}
}
func TestMissingLegacyDeviceRecordsRemainAndGlobalDisableApplies(t *testing.T) {
	s, r, _ := fixture(t)
	req := legacyRequest()
	if e := configure(t, s, req, func() error { return nil }); e != nil {
		t.Fatal(e)
	}
	r.mu.Lock()
	r.s.Resources = nil
	r.mu.Unlock()
	req.Devices = nil
	req.Tasks = nil
	req.Global.Enable = false
	if e := configure(t, s, req, func() error { return nil }); e != nil {
		t.Fatal(e)
	}
	st, e := s.State()
	if e != nil || len(st.Schedules) != 1 || len(st.DevicePreferences) != 1 || st.Schedules[0].Enabled {
		t.Fatal(st, e)
	}
}
func TestCalendarUsesLocalDayAndNeverAcceptsImpossibleNextDate(t *testing.T) {
	task := &models.SmartConfigTask{Month: "2", DayPerMonth: "29", DayPerWeek: "*", Hour: "8"}
	next, e := calendarNext(task, time.Date(2026, 11, 22, 8, 0, 0, 0, time.FixedZone("fixture", 8*3600)))
	if e != nil || next.Year() != 2028 || next.Month() != 2 || next.Day() != 29 || next.Hour() != 8 {
		t.Fatal(next, e)
	}
}
