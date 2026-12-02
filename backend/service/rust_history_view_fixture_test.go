package service

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/istoreos/quickstart/backend/models"
)

// Exercise the real Go Get implementation and SDK serializer. No system policy
// store, collector, service, or webhook is started by this fixture.
func TestRustHistoryViewOracle(t *testing.T) {
	destination := os.Getenv("QSR_HISTORY_VIEW_FIXTURE")
	if destination == "" {
		t.Skip("history view differential fixture not requested")
	}
	type row struct {
		Name, Posix, At, Device, Range, Input string
		Response                              *models.TrafficInsightsResponse
	}
	rows := []row{}
	for _, zone := range []struct{ name, posix, at string }{
		{"Asia/Shanghai", "CST-8", "2026-12-02T10:00:00+08:00"},
		{"America/New_York", "EST5EDT,M3.2.0/2,M11.1.0/2", "2026-11-01T12:00:00-05:00"},
		{"Asia/Kathmandu", "NPT-5:45", "2026-12-02T10:00:00+05:45"},
	} {
		location, err := time.LoadLocation(zone.name)
		if err != nil {
			t.Fatal(err)
		}
		now, err := time.Parse(time.RFC3339, zone.at)
		if err != nil {
			t.Fatal(err)
		}
		now = now.In(location)
		for _, quota := range []string{"absent", "daily", "weekly", "monthly", "disabled"} {
			document := emptyTrafficInsightsDocument()
			day := localDayStart(now)
			document.Hourly["mac:a"] = []*models.TrafficInsightBucket{
				{Start: day.Add(-time.Second).Format(time.RFC3339), UploadBytes: 999, DownloadBytes: 999},
				{Start: day.Add(2 * time.Hour).Format(time.RFC3339), UploadBytes: 9007199254740993, DownloadBytes: 1},
				{Start: day.Add(time.Hour).UTC().Format(time.RFC3339), UploadBytes: 10, DownloadBytes: 20},
				{Start: "invalid", UploadBytes: 999, DownloadBytes: 999},
				{Start: day.Add(48 * time.Hour).Format(time.RFC3339), UploadBytes: 2, DownloadBytes: 3},
			}
			document.Daily["mac:a"] = []*models.TrafficInsightBucket{
				{Start: localMonthStart(now).Add(-time.Second).Format(time.RFC3339), UploadBytes: 999, DownloadBytes: 999},
				{Start: localMonthStart(now).Format(time.RFC3339), UploadBytes: 100, DownloadBytes: 200},
				{Start: day.Format(time.RFC3339), UploadBytes: 7, DownloadBytes: 9},
			}
			if quota != "absent" {
				period := quota
				if quota == "disabled" {
					period = "legacy"
				}
				document.Quotas["mac:a"] = &models.TrafficQuota{DeviceID: "mac:a", Enabled: quota != "disabled", Period: period, LimitBytes: 250, Action: "notify"}
			}
			raw, err := json.Marshal(document)
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(t.TempDir(), "traffic.json")
			if err := os.WriteFile(path, raw, 0600); err != nil {
				t.Fatal(err)
			}
			module := NewTrafficInsightsModule(newTrafficInsightsFileStore(path), nil)
			module.now = func() time.Time { return now }
			for _, device := range []string{" mac:a ", "offline-device"} {
				for _, selectedRange := range []string{"", "today", "week", "month"} {
					response, err := module.Get(context.Background(), device, selectedRange)
					if err != nil || response == nil || response.Result == nil || response.Result.Error != nil {
						t.Fatalf("Get: response=%+v err=%v", response, err)
					}
					rows = append(rows, row{Name: zone.name + "/" + quota, Posix: zone.posix, At: zone.at, Device: device, Range: selectedRange, Input: string(raw), Response: response})
				}
			}
		}
	}
	raw, err := json.Marshal(rows)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(destination, raw, 0600); err != nil {
		t.Fatal(err)
	}
}
