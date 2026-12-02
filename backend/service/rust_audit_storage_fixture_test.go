package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/istoreos/quickstart/backend/models"
)

type rustAuditFixture struct{ Before, AfterRust, AfterGo json.RawMessage }

func makeRustAuditFixture(t *testing.T) rustAuditFixture {
	t.Helper()
	module := NewNetworkAuditModule(filepath.Join(t.TempDir(), "audit.json"), nil)
	// Drive real storage/state transitions without starting a network sender.
	module.worker.close()
	t.Cleanup(func() { stopTestAudit(t, module) })
	module.now = func() time.Time {
		return time.Date(2026, 12, 2, 10, 11, 12, 123456789, time.FixedZone("UTC+8", 8*60*60))
	}
	if _, err := module.SetWebhook(&models.WebhookConfig{Enabled: true, URL: "https://example.invalid/hook?key=test#fragment", Events: []string{"new_device", "policy_changed", "quota_exceeded"}}); err != nil {
		t.Fatal(err)
	}
	module.document.WebhookSecret = "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f"
	if err := module.Record("mac:aa", "device", "new_device", "online", "private detail"); err != nil {
		t.Fatal(err)
	}
	delivery := *module.document.Outbox[0]
	delivery.Attempts = 1
	module.finishDeliveryLocked(delivery, "delivered")
	if err := module.Record("mac:aa", "device_policy", "policy_changed", "success", "private reason"); err != nil {
		t.Fatal(err)
	}
	if err := module.RecordQuota("mac:aa", "daily", "2026-12-02T00:00:00+08:00"); err != nil {
		t.Fatal(err)
	}
	module.document.Outbox[0].Attempts = 2
	module.document.Outbox[0].NextAttemptAt = "2026-12-02T10:12:12.123456789+08:00"
	encode := func() json.RawMessage {
		raw, err := json.Marshal(module.document)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	fixture := rustAuditFixture{Before: encode()}
	if err := module.RecordQuota("mac:bb", "daily", "2026-12-02T00:00:00+08:00"); err != nil {
		t.Fatal(err)
	}
	fixture.AfterRust = encode()
	restarted := NewNetworkAuditModule(module.path, nil)
	restarted.worker.close()
	restarted.now = module.now
	t.Cleanup(func() { stopTestAudit(t, restarted) })
	if err := restarted.RecordQuota("mac:cc", "daily", "2026-12-02T00:00:00+08:00"); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(restarted.document)
	if err != nil {
		t.Fatal(err)
	}
	fixture.AfterGo = raw
	return fixture
}

func TestRustAuditStorageFixture(t *testing.T) {
	fixture := makeRustAuditFixture(t)
	if output := os.Getenv("QSR_AUDIT_STORAGE_FIXTURE"); output != "" {
		raw, err := json.MarshalIndent(fixture, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(output, append(raw, '\n'), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if path := os.Getenv("QSR_AUDIT_ROUNDTRIP"); path != "" {
		lease, err := AcquirePolicyExecutionLease(os.Getenv("QSR_AUDIT_LEASE"))
		if err != nil {
			t.Fatal(err)
		}
		defer lease.Release()
		module := NewNetworkAuditModule(path, nil)
		module.worker.close()
		t.Cleanup(func() { stopTestAudit(t, module) })
		module.now = func() time.Time {
			return time.Date(2026, 12, 2, 10, 11, 12, 123456789, time.FixedZone("UTC+8", 8*60*60))
		}
		if err := module.loadLocked(); err != nil {
			t.Fatal(err)
		}
		var expected networkAuditDocument
		if err := json.Unmarshal(fixture.AfterRust, &expected); err != nil {
			t.Fatal(err)
		}
		normalized := &NetworkAuditModule{document: expected}
		normalized.normalizeDeviceStateLocked()
		expected = normalized.document
		if !reflect.DeepEqual(module.document, expected) {
			t.Fatal("Rust stored document differs from Go oracle")
		}
		if err := module.RecordQuota("mac:cc", "daily", "2026-12-02T00:00:00+08:00"); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(fixture.AfterGo, &expected); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(module.document, expected) {
			t.Fatal("Go mutation lost a Rust checkpoint")
		}
	}
}

func TestRustAuditLeaseProbe(t *testing.T) {
	path := os.Getenv("QSR_AUDIT_PROBE_LEASE")
	if path == "" {
		return
	}
	lease, err := AcquirePolicyExecutionLease(path)
	if os.Getenv("QSR_AUDIT_EXPECT_BUSY") == "1" {
		if lease != nil {
			_ = lease.Release()
		}
		if !errors.Is(err, ErrPolicyExecutorBusy) {
			t.Fatalf("expected busy executor: %v", err)
		}
		fmt.Println("policy-lease-busy")
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	if err := lease.Release(); err != nil {
		t.Fatal(err)
	}
	fmt.Println("policy-lease-free")
}

func TestNetworkAuditUnknownFieldsDoNotGetDiscardedOnWrite(t *testing.T) {
	for _, raw := range []string{`{"schemaVersion":1,"futureCheckpoint":{"token":"preserve"}}`, `{"schemaVersion":1,"events":[{"id":"event_1","futurePolicy":true}]}`} {
		path := filepath.Join(t.TempDir(), "audit.json")
		if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		module := NewNetworkAuditModule(path, nil)
		if err := module.RecordQuota("mac:a", "daily", "2026-12-02T00:00:00Z"); err == nil {
			t.Fatal("unknown data accepted then discarded")
		}
		stopTestAudit(t, module)
		after, err := os.ReadFile(path)
		if err != nil || string(after) != raw {
			t.Fatal("changed unknown document")
		}
	}
}
