package service

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/istoreos/quickstart/backend/models"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func policyStoreFixturePaths(root, scope string) (string, string) {
	base := filepath.Join(root, "data")
	if scope != "lan" {
		base = filepath.Join(base, "networks", scope)
	}
	return filepath.Join(base, "traffic-insights.json"), filepath.Join(base, "device-groups.json")
}
func TestRustPolicyStoreSeed(t *testing.T) {
	root := os.Getenv("QSR_POLICY_STORE_ROOT")
	if root == "" {
		t.Skip("Rust store seed not requested")
	}
	if err := os.MkdirAll(filepath.Join(root, "config"), 0700); err != nil {
		t.Fatal(err)
	}
	lease, err := AcquirePolicyExecutionLease(filepath.Join(root, "policy.lock"))
	if err != nil {
		t.Fatal(err)
	}
	defer lease.Release()
	_, release, err := lockNetworkConfiguration(context.Background(), filepath.Join(root, "config"))
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	fixture := actualPolicyCodecFixtures(t)
	for _, scope := range []string{"lan", "guest"} {
		traffic, groups := policyStoreFixturePaths(root, scope)
		if err := os.MkdirAll(filepath.Dir(traffic), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(traffic, []byte(fixture.Traffic[1].Canonical), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(groups, []byte(fixture.Groups[1].Canonical), 0600); err != nil {
			t.Fatal(err)
		}
		// Persist through actual Go stores, not only exported fixtures.
		store := newTrafficInsightsFileStore(traffic)
		doc, _, err := store.Load()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := store.Save(&doc); err != nil {
			t.Fatal(err)
		}
		groupStore := newJSONDeviceGroupStore(groups)
		docGroup, _, err := groupStore.readDocument()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := groupStore.Replace(docGroup, ""); err != nil {
			t.Fatal(err)
		}
	}
	fmt.Println("policy-store-seed-ok")
}
func TestRustPolicyStoreOracle(t *testing.T) {
	root := os.Getenv("QSR_POLICY_STORE_ROOT")
	if root == "" {
		t.Skip("Rust store oracle not requested")
	}
	lease, err := AcquirePolicyExecutionLease(filepath.Join(root, "policy.lock"))
	if err != nil {
		t.Fatal(err)
	}
	defer lease.Release()
	ctx, release, err := lockNetworkConfiguration(context.Background(), filepath.Join(root, "config"))
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	for _, scope := range []string{"lan", "guest"} {
		trafficPath, groupsPath := policyStoreFixturePaths(root, scope)
		traffic := newTrafficInsightsFileStore(trafficPath)
		doc, _, err := traffic.Load()
		if err != nil {
			t.Fatal(err)
		}
		if doc.Quotas["mac:new"] == nil || doc.Quotas["mac:new"].LimitBytes != 9007199254740993 || !doc.QuotaRuntime["mac:a"].Blocked || doc.QuotaRuntime["mac:a"].RestoreAccess || doc.Hourly["mac:a"][0].UploadBytes != 9007199254740993 {
			t.Fatal("Rust lost traffic precision or restore responsibility")
		}
		doc.BaselineSeen["mac:go"] = "2026-12-02T04:05:06Z"
		if _, err := traffic.Save(&doc); err != nil {
			t.Fatal(err)
		}
		groups := newJSONDeviceGroupStore(groupsPath)
		state, err := groups.Read(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if state.GlobalPolicy == nil || state.GlobalPolicy.TargetID != "native" || state.DevicePolicies["mac:new"] == nil || state.DevicePolicies["mac:new"].Access == nil || *state.DevicePolicies["mac:new"].Access {
			t.Fatal("Rust device policy incompatible")
		}
		if _, err := groups.Mutate(ctx, &models.DeviceGroupMutationRequest{Action: "set_global_policy", GlobalPolicy: &models.GroupPolicy{TargetID: "default"}}, state.Version); err != nil {
			t.Fatal(err)
		}
	}
	fmt.Println("policy-store-oracle-ok")
}
func TestRustPolicyConfigLockProbe(t *testing.T) {
	root := os.Getenv("QSR_POLICY_STORE_ROOT")
	if root == "" {
		t.Skip("Rust config lock probe not requested")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	_, release, err := lockNetworkConfiguration(ctx, filepath.Join(root, "config"))
	if os.Getenv("QSR_POLICY_EXPECT_BUSY") == "1" {
		if err == nil {
			release()
			t.Fatal("Rust failed to hold common Go config lock")
		}
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatal(err)
		}
	} else {
		if err != nil {
			t.Fatal(err)
		}
		release()
	}
	fmt.Println("policy-config-probe-ok")
}
func TestRustPolicyConfigLockHolder(t *testing.T) {
	root := os.Getenv("QSR_POLICY_STORE_ROOT")
	if root == "" {
		t.Skip("Rust config lock holder not requested")
	}
	_, release, err := lockNetworkConfiguration(context.Background(), filepath.Join(root, "config"))
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	fmt.Println("policy-config-ready")
	if _, err := bufio.NewReader(os.Stdin).ReadString('\n'); err != nil {
		t.Fatal(err)
	}
}
func TestRustPolicyStoreRecoveryOracle(t *testing.T) {
	root := os.Getenv("QSR_POLICY_STORE_ROOT")
	if root == "" {
		t.Skip("Rust recovery oracle not requested")
	}
	lease, err := AcquirePolicyExecutionLease(filepath.Join(root, "policy.lock"))
	if err != nil {
		t.Fatal(err)
	}
	defer lease.Release()

	if _, err := os.Stat(filepath.Join(root, "data", "traffic-insights.json")); errors.Is(err, os.ErrNotExist) {
		state, err := newJSONDeviceGroupStore(filepath.Join(root, "data", "device-groups.json")).Read(context.Background())
		if err != nil || state.DevicePolicies["mac:new"] == nil || state.DevicePolicies["mac:new"].Access == nil || *state.DevicePolicies["mac:new"].Access {
			t.Fatal("Rust recovery groups incompatible", err)
		}
	} else {
		doc, _, err := newTrafficInsightsFileStore(filepath.Join(root, "data", "traffic-insights.json")).Load()
		if err != nil {
			t.Fatal(err)
		}
		if doc.Quotas["mac:new"] == nil || doc.Quotas["mac:new"].LimitBytes != 9007199254740993 {
			t.Fatal("Rust recovery traffic incompatible")
		}
		raw, err := json.Marshal(doc)
		if err != nil || len(raw) > trafficInsightsBudget {
			t.Fatal(err)
		}
	}
	fmt.Println("policy-store-recovery-ok")
}
