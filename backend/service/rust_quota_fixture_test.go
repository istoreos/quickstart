package service

import (
	"context"
	"encoding/json"
	"github.com/istoreos/quickstart/backend/models"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRustQuotaOracle(t *testing.T) {
	destination := os.Getenv("QSR_QUOTA_FIXTURE")
	if destination == "" {
		t.Skip("quota differential fixture not requested")
	}
	type row struct {
		Zone, Posix, At, Period, Action, Before, After, Start, Next string
		Used                                                        int64
		Exceeded                                                    bool
		Allowed                                                     bool
	}
	rows := []row{}
	for _, tz := range []struct{ zone, posix, at string }{{"Asia/Shanghai", "CST-8", "2026-12-31T23:59:00+08:00"}, {"America/New_York", "EST5EDT,M3.2.0/2,M11.1.0/2", "2026-03-08T12:00:00-04:00"}, {"America/New_York", "EST5EDT,M3.2.0/2,M11.1.0/2", "2026-11-01T12:00:00-05:00"}, {"Asia/Kathmandu", "NPT-5:45", "2026-12-02T10:00:00+05:45"}} {
		loc, err := time.LoadLocation(tz.zone)
		if err != nil {
			t.Fatal(err)
		}
		date, err := time.Parse(time.RFC3339, tz.at)
		if err != nil {
			t.Fatal(err)
		}
		date = date.In(loc)
		for _, period := range []string{"daily", "weekly", "monthly"} {
			for _, action := range []string{"notify", "block"} {
				policyStore := availablePolicyStore()
				module := NewTrafficInsightsModule(newTrafficInsightsFileStore(filepath.Join(t.TempDir(), "traffic.json")), newDevicePolicyModuleForTest(policyStore))
				if err := module.load(); err != nil {
					t.Fatal(err)
				}
				id := policyStore.policy.DeviceID
				module.document.Quotas[id] = &models.TrafficQuota{DeviceID: id, Enabled: true, Period: period, LimitBytes: 100, Action: action}
				start, _ := trafficQuotaPeriod(date, period)
				module.document.Daily[id] = []*models.TrafficInsightBucket{{Start: start.Format(time.RFC3339), UploadBytes: 70, DownloadBytes: 40}}
				before, err := json.Marshal(module.document)
				if err != nil {
					t.Fatal(err)
				}
				if _, err = module.reconcileQuotas(context.Background(), date); err != nil {
					t.Fatal(err)
				}
				after, err := json.Marshal(module.document)
				if err != nil {
					t.Fatal(err)
				}
				status := module.quotaStatus(id, date)
				rows = append(rows, row{Zone: tz.zone, Posix: tz.posix, At: date.Format(time.RFC3339), Period: period, Action: action, Before: string(before), After: string(after), Start: status.PeriodStart, Next: status.NextResetAt, Used: status.UsedBytes, Exceeded: status.Exceeded, Allowed: policyStore.policy.Access.NetworkAccess})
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
