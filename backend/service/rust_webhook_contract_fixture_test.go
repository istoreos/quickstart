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
	"time"
)

// Actual Go mutators and serializers, not a manually transcribed Rust DTO.
func TestRustWebhookContractFixture(t *testing.T) {
	module := NewNetworkAuditModule(filepath.Join(t.TempDir(), "network-audit.json"), nil)
	defer func() {
		module.CloseAllWebhookDeliveries()
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if err := module.WaitAllWebhookDeliveries(ctx); err != nil {
			t.Fatal(err)
		}
	}()
	configs := []struct {
		name   string
		config *models.WebhookConfig
	}{
		{"disabled", &models.WebhookConfig{Enabled: false, URL: "ignored", Events: []string{"ignored"}}},
		{"badURL", &models.WebhookConfig{Enabled: true, URL: "https://user:pass@example.test/hook", Events: []string{"policy_changed"}}},
		{"badEvent", &models.WebhookConfig{Enabled: true, URL: "https://example.test/hook", Events: []string{"bad"}}},
		{"emptyEvents", &models.WebhookConfig{Enabled: true, URL: "https://example.test/hook"}},
		{"enabled", &models.WebhookConfig{Enabled: true, URL: "https://example.test/hook", Events: []string{"policy_changed", "policy_changed"}}},
	}
	fixtures := map[string]*models.AdvancedNetworkResponse{}
	for _, test := range configs {
		result, err := module.SetWebhook(test.config)
		if err != nil {
			t.Fatal(err)
		}
		fixtures[test.name] = result
	}
	raw, err := json.MarshalIndent(fixtures, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if path := os.Getenv("QSR_WEBHOOK_CONTRACT_FIXTURE"); path != "" {
		if err := os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	// Exported file is deterministic and contains no sender work/outbound calls.
	if len(module.document.Outbox) != 0 {
		t.Fatal("fixture unexpectedly queued a notification")
	}
}

// The Rust process test invokes this after each real SIGKILL/resume. Reading
// through the actual Go module validates its private state and doesn't rewrite.
func TestRustWebhookDeliveryOracle(t *testing.T) {
	path := os.Getenv("QSR_WEBHOOK_DELIVERY_FILE")
	if path == "" {
		t.Skip("Rust delivery oracle not requested")
	}
	lease, err := AcquirePolicyExecutionLease(os.Getenv("QSR_AUDIT_LEASE"))
	if err != nil {
		t.Fatal(err)
	}
	defer lease.Release()
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	module := NewNetworkAuditModule(path, nil)
	module.mu.Lock()
	err = module.prepareWriteLocked()
	module.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if len(module.document.Outbox) != 0 || len(module.document.Receipts) != 1 || module.document.Receipts[0].State != "delivered" || module.document.Receipts[0].Attempts != 2 {
		t.Fatal("Rust delivery state incompatible")
	}
	listed, err := module.List("", 20)
	if err != nil || len(listed.Result.Events) != 1 || listed.Result.Webhook.URL != "configured" {
		t.Fatal("Rust delivery view incompatible", err)
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("Go read modified Rust document")
	}
	fmt.Println("webhook-delivery-oracle-accepted")
}
