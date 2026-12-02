package service

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/istoreos/quickstart/backend/models"
	"os"
	"path/filepath"
	"testing"
)

type rustPolicyCodecCase struct {
	Name      string
	Input     string
	Canonical string
	Version   string `json:",omitempty"`
}
type rustPolicyCodecFixtures struct {
	Groups  []rustPolicyCodecCase
	Traffic []rustPolicyCodecCase
}

func actualPolicyCodecFixtures(t *testing.T) rustPolicyCodecFixtures {
	t.Helper()
	root := t.TempDir()
	result := rustPolicyCodecFixtures{}
	denied := false
	groupCases := []struct {
		name     string
		document deviceGroupDocument
	}{
		{"empty", emptyDeviceGroupDocument()},
		{"normalized", deviceGroupDocument{SchemaVersion: 1, GlobalPolicy: &models.GroupPolicy{Access: &denied, TargetID: "gateway<&>\u2028x"}, Groups: []*models.DeviceGroup{
			{ID: " grp_1 ", Name: " 家<&>\u2028\u2029x ", Priority: -4, Members: []string{" mac:b ", "mac:a", "mac:a"}, Policy: &models.GroupPolicy{Schedules: []*models.GroupSchedule{{ID: "night", Enabled: true, Days: []int{0, 6}, StartMinute: 1380, EndMinute: 360, Action: "block"}}, Speed: &models.GroupSpeedPolicy{Enabled: true, UploadSpeed: 9007199254740993, DownloadSpeed: 9223372036854775807}, Quota: &models.GroupQuotaPolicy{Enabled: true, Period: "monthly", LimitBytes: 9223372036854775807, Action: "notify"}}},
			{ID: "nil_policy", Name: "Nil policy", Members: nil, Policy: nil},
		}, DevicePolicies: map[string]*models.GroupPolicy{"opaque<&>\u2028x": {Access: &denied, Schedules: []*models.GroupSchedule{}}}}},
	}
	for i, tc := range groupCases {
		raw, err := json.MarshalIndent(tc.document, "", " ")
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(root, fmt.Sprintf("group%d.json", i))
		if err := os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
		store := newJSONDeviceGroupStore(path)
		_, canonical, err := store.readDocument()
		if err != nil {
			t.Fatal(err)
		}
		state, err := store.Read(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		result.Groups = append(result.Groups, rustPolicyCodecCase{Name: tc.name, Input: string(raw), Canonical: string(canonical), Version: state.Version})
	}
	nullRaw := []byte(`{"schemaVersion":1,"globalPolicy":null,"groups":[{"id":"nil_bits","name":"Defaults","priority":null,"members":null,"policy":{"access":null,"targetId":null,"speed":{"enabled":null,"uploadSpeed":null,"downloadSpeed":null},"schedules":[{"id":"s","enabled":null,"days":[null,6],"startMinute":null,"endMinute":60,"action":"block"}]}}],"devicePolicies":{}}`)
	nullPath := filepath.Join(root, "group-null.json")
	if err := os.WriteFile(nullPath, nullRaw, 0600); err != nil {
		t.Fatal(err)
	}
	nullStore := newJSONDeviceGroupStore(nullPath)
	_, nullCanonical, err := nullStore.readDocument()
	if err != nil {
		t.Fatal(err)
	}
	nullState, err := nullStore.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	result.Groups = append(result.Groups, rustPolicyCodecCase{Name: "null_scalars", Input: string(nullRaw), Canonical: string(nullCanonical), Version: nullState.Version})

	full := emptyTrafficInsightsDocument()
	full.Hourly["mac:a"] = []*models.TrafficInsightBucket{{Start: "2026-12-02T10:00:00+08:00", UploadBytes: 9007199254740993, DownloadBytes: 9223372036854775807}}
	full.Daily["mac:a"] = []*models.TrafficInsightBucket{{Start: "2026-12-02T00:00:00+08:00", UploadBytes: 27, DownloadBytes: 31}}
	full.Monthly["mac:a"] = nil
	full.Baselines["mac:a"] = trafficCounterBaseline{Epoch: "epoch<&>\u2028x", UploadBytes: 9223372036854775807, DownloadBytes: 9007199254740993}
	full.BaselineSeen["mac:a"] = "2026-12-02T02:11:12.123456789Z"
	full.Quotas["mac:a"] = &models.TrafficQuota{DeviceID: "mac:a", Enabled: true, Period: "weekly", LimitBytes: 9007199254740993, Action: "block"}
	full.Quotas["mac:nil"] = nil
	full.QuotaRuntime["mac:a"] = trafficQuotaRuntime{PeriodStart: "2026-11-30T00:00:00+08:00", Blocked: true, RestoreAccess: false, Notified: true}
	legacy := []byte(`{"schemaVersion":1,"hourly":null,"daily":null,"baselines":{"mac:nil":null},"baselineSeen":{"mac:nil":null},"quotaRuntime":{"mac:nil":null}}`)
	fullRaw, _ := json.MarshalIndent(full, "", " ")
	for i, tc := range []struct {
		name string
		raw  []byte
	}{{"legacy_nil", legacy}, {"full", fullRaw}, {"empty", []byte(`{"schemaVersion":1}`)}} {
		path := filepath.Join(root, fmt.Sprintf("traffic%d.json", i))
		if err := os.WriteFile(path, tc.raw, 0600); err != nil {
			t.Fatal(err)
		}
		store := newTrafficInsightsFileStore(path)
		loaded, _, err := store.Load()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := store.Save(&loaded); err != nil {
			t.Fatal(err)
		}
		canonical, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		result.Traffic = append(result.Traffic, rustPolicyCodecCase{Name: tc.name, Input: string(tc.raw), Canonical: string(canonical)})
	}
	return result
}
func TestRustPolicyCodecFixture(t *testing.T) {
	fixture := actualPolicyCodecFixtures(t)
	if destination := os.Getenv("QSR_POLICY_CODEC_FIXTURE"); destination != "" {
		raw, err := json.MarshalIndent(fixture, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(destination, raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
}
func TestRustPolicyCodecOracle(t *testing.T) {
	root := os.Getenv("QSR_POLICY_CODEC_DIR")
	if root == "" {
		t.Skip("Rust codec oracle not requested")
	}
	fixture := actualPolicyCodecFixtures(t)
	for _, kind := range []string{"groups", "traffic"} {
		cases := fixture.Groups
		if kind == "traffic" {
			cases = fixture.Traffic
		}
		for _, tc := range cases {
			path := filepath.Join(root, kind+"-"+tc.Name+".json")
			before, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(before, []byte(tc.Canonical)) {
				t.Fatalf("%s/%s is not actual Go canonical JSON", kind, tc.Name)
			}
			if kind == "groups" {
				store := newJSONDeviceGroupStore(path)
				state, err := store.Read(context.Background())
				if err != nil || state.Version != tc.Version {
					t.Fatalf("Go group version mismatch: %v", err)
				}
				document, _, err := store.readDocument()
				if err != nil {
					t.Fatal(err)
				}
				if _, err := store.Replace(document, state.Version); err != nil {
					t.Fatal(err)
				}
			} else {
				store := newTrafficInsightsFileStore(path)
				document, _, err := store.Load()
				if err != nil {
					t.Fatal(err)
				}
				if _, err := store.Save(&document); err != nil {
					t.Fatal(err)
				}
			}
			after, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(before, after) {
				t.Fatal("Go save changed Rust canonical bytes", err)
			}
		}
	}
	fmt.Println("policy-codec-oracle-ok")
}
