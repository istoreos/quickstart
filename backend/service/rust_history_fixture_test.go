package service

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"github.com/istoreos/quickstart/backend/models"
	"os"
	"path/filepath"
	"testing"
	"time"
	_ "time/tzdata"
)

type rustHistoryStep struct {
	At, Device, Epoch, State string
	Upload, Download         int64
	Canonical                string
	Writes                   int
}
type rustHistoryCase struct {
	Name, Zone, Posix string
	Steps             []rustHistoryStep
}

func TestRustHistoryOracle(t *testing.T) {
	destination := os.Getenv("QSR_HISTORY_FIXTURE")
	if destination == "" {
		t.Skip("Rust history differential oracle not requested")
	}
	root := t.TempDir()
	config := filepath.Join(root, "config")
	if err := os.Mkdir(config, 0700); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte(config))
	defer os.Remove(filepath.Join("/var/lock", fmt.Sprintf("quickstart-network-%d-%x.lock", os.Getuid(), sum[:8])))
	original := deviceRestrictionConfigDir
	deviceRestrictionConfigDir = func() string { return config }
	defer func() { deviceRestrictionConfigDir = original }()
	cases := []rustHistoryCase{
		{Name: "year-boundary-epoch-reset-partial", Zone: "Asia/Shanghai", Posix: "CST-8", Steps: []rustHistoryStep{
			{At: "2026-12-31T23:59:00+08:00", Device: "mac:a", Epoch: "e1", State: "warming_up"},
			{At: "2026-12-31T23:59:03+08:00", Device: "mac:a", Epoch: "e1", State: "ready", Upload: 100, Download: 200},
			{At: "2026-12-31T23:59:06+08:00", Device: "mac:a", Epoch: "e1", State: "ready", Upload: 160, Download: 250},
			{At: "2027-01-01T00:00:03+08:00", Device: "mac:a", Epoch: "e1", State: "ready", Upload: 200, Download: 300},
			{At: "2027-01-01T00:00:06+08:00", Device: "mac:a", Epoch: "e2", State: "warming_up"},
			{At: "2027-01-01T00:00:09+08:00", Device: "mac:a", Epoch: "e2", State: "ready", Upload: 10, Download: 30},
			{At: "2027-01-01T00:00:12+08:00", Device: "mac:a", Epoch: "e2", State: "partial", Upload: 999, Download: 999},
			{At: "2027-01-01T00:00:15+08:00", Device: "mac:a", Epoch: "e2", State: "ready", Upload: 20, Download: 40},
			{At: "2027-01-01T00:00:18+08:00", Device: "mac:a", Epoch: "e2", State: "ready", Upload: 5, Download: 5},
			{At: "2027-01-01T00:00:21+08:00", Device: "mac:a", Epoch: "e2", State: "ready", Upload: 10, Download: 20},
		}},
		{Name: "dst-repeat-hour", Zone: "America/New_York", Posix: "EST5EDT,M3.2.0/2,M11.1.0/2", Steps: []rustHistoryStep{
			{At: "2026-11-01T01:59:00-04:00", Device: "mac:a", Epoch: "e", State: "ready", Upload: 100},
			{At: "2026-11-01T01:59:03-04:00", Device: "mac:a", Epoch: "e", State: "ready", Upload: 200},
			{At: "2026-11-01T01:00:03-05:00", Device: "mac:a", Epoch: "e", State: "ready", Upload: 250},
			{At: "2026-11-02T00:00:03-05:00", Device: "mac:a", Epoch: "e", State: "ready", Upload: 300},
		}},
		{Name: "dst-skip-hour", Zone: "America/New_York", Posix: "EST5EDT,M3.2.0/2,M11.1.0/2", Steps: []rustHistoryStep{
			{At: "2026-03-08T01:59:00-05:00", Device: "mac:a", Epoch: "e", State: "ready", Upload: 100},
			{At: "2026-03-08T03:00:03-04:00", Device: "mac:a", Epoch: "e", State: "ready", Upload: 200},
			{At: "2026-03-09T00:00:03-04:00", Device: "mac:a", Epoch: "e", State: "ready", Upload: 250},
		}},
		{Name: "quarter-hour-and-precision", Zone: "Asia/Kathmandu", Posix: "NPT-5:45", Steps: []rustHistoryStep{
			{At: "2026-12-02T10:00:00+05:45", Device: "mac:a", Epoch: "e", State: "warming_up"},
			{At: "2026-12-02T10:00:03+05:45", Device: "mac:a", Epoch: "e", State: "ready", Upload: 9007199254740993},
			{At: "2026-12-02T10:05:03+05:45", Device: "mac:a", Epoch: "e", State: "ready", Upload: 9007199254741093},
		}},
		{Name: "retention-and-devices", Zone: "UTC", Posix: "UTC0", Steps: []rustHistoryStep{
			{At: "2024-01-01T00:00:00Z", Device: "mac:a", Epoch: "e", State: "ready", Upload: 100},
			{At: "2024-01-01T00:00:03Z", Device: "mac:a", Epoch: "e", State: "ready", Upload: 200},
			{At: "2026-12-02T00:00:03Z", Device: "mac:a", Epoch: "e", State: "ready", Upload: 300},
			{At: "2026-12-02T00:00:06Z", Device: "mac:b", Epoch: "e", State: "ready", Upload: 1000},
			{At: "2026-12-02T00:00:09Z", Device: "mac:b", Epoch: "e", State: "ready", Upload: 1100},
		}},
	}
	for i := range cases {
		tc := &cases[i]
		loc, err := time.LoadLocation(tc.Zone)
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(root, fmt.Sprintf("case%d.json", i))
		store := newTrafficInsightsFileStore(path)
		writes := 0
		store.persist = func(path string, raw []byte) error { writes++; return persistClassificationOverrides(path, raw) }
		module := NewTrafficInsightsModule(store, nil)
		for j := range tc.Steps {
			step := &tc.Steps[j]
			at, err := time.Parse(time.RFC3339Nano, step.At)
			if err != nil {
				t.Fatal(err)
			}
			at = at.In(loc)
			module.now = func() time.Time { return at }
			response := &models.DeviceTrafficResponse{Result: &models.DeviceTrafficResult{Items: []*models.DeviceTrafficItem{{DeviceID: step.Device, CounterEpoch: step.Epoch, State: step.State, UploadBytes: step.Upload, DownloadBytes: step.Download}}}}
			if err := module.Record(context.Background(), response); err != nil {
				t.Fatal(err)
			}
			raw, err := json.Marshal(module.document)
			if err != nil {
				t.Fatal(err)
			}
			step.Canonical = string(raw)
			step.Writes = writes
		}
	}
	raw, err := json.Marshal(cases)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(destination, raw, 0600); err != nil {
		t.Fatal(err)
	}
	fmt.Println("history-oracle-ok")
}

func TestRustHistoryRecoveryOracle(t *testing.T) {
	root := os.Getenv("QSR_HISTORY_RECOVERY_ROOT")
	if root == "" {
		t.Skip("history recovery oracle not requested")
	}
	lease, err := AcquirePolicyExecutionLease(filepath.Join(root, "policy.lock"))
	if err != nil {
		t.Fatal(err)
	}
	defer lease.Release()
	document, _, err := newTrafficInsightsFileStore(filepath.Join(root, "data", "traffic-insights.json")).Load()
	if err != nil {
		t.Fatal(err)
	}
	var upload int64
	for _, bucket := range document.Hourly["mac:a"] {
		upload += bucket.UploadBytes
	}
	if fmt.Sprint(upload) != os.Getenv("QSR_HISTORY_EXPECTED_UPLOAD") || document.Baselines["mac:a"].UploadBytes != 210 {
		t.Fatal("recovery duplicated a historical baseline")
	}
	fmt.Println("history-recovery-ok")
}
