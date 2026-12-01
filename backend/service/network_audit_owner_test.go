package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/istoreos/quickstart/backend/models"
)

// A schema-1 saved queue fixture, using the production event/privacy encoder.
// No sender is started while preparing the interrupted-process documents.
func seedAuditOutbox(t *testing.T, path, network string) {
	t.Helper()
	module := NewNetworkAuditModule(path, nil)
	module.networkID = network
	module.mu.Lock()
	defer module.mu.Unlock()
	if err := module.loadLocked(); err != nil {
		t.Fatal(err)
	}
	module.document.Webhook = &models.WebhookConfig{Enabled: true, URL: "https://example.invalid/hook", Events: []string{"policy_changed"}}
	event := module.appendEventLocked("mac:private", "policy", "policy_changed", "success", "private reason")
	if err := module.enqueueLocked(event); err != nil {
		t.Fatal(err)
	}
	if err := module.persistLocked(); err != nil {
		t.Fatal(err)
	}
}

func TestWebhookSavedScopeResumeAndJoin(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.json")
	guestPath := lanStatePath(path, "guest")
	seedAuditOutbox(t, path, "")
	seedAuditOutbox(t, guestPath, "guest")
	sender := &controlledWebhookSender{calls: make(chan webhookCall, 4)}
	root := NewNetworkAuditModule(path, sender)
	t.Cleanup(func() {
		root.CloseAllWebhookDeliveries()
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()
		if err := root.WaitAllWebhookDeliveries(ctx); err != nil {
			t.Error(err)
		}
	})
	if err := root.ResumeSavedWebhookDeliveries(); err != nil {
		t.Fatal(err)
	}
	first, second := nextWebhookCall(t, sender), nextWebhookCall(t, sender)
	if first.event.NetworkID == second.event.NetworkID || len(root.scopes) != 1 {
		t.Fatal("saved LAN queue not resumed independently")
	}
	root.CloseAllWebhookDeliveries()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := root.WaitAllWebhookDeliveries(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("lost a scope owner: %v", err)
	}
	rejected := root.forContext(withLANScope(context.Background(), &models.LANScope{NetworkID: "later"}))
	if err := rejected.Record("mac:a", "policy", "policy_changed", "success", ""); !errors.Is(err, errAuditClosed) {
		t.Fatalf("new scope reopened admission: %v", err)
	}
	if _, err := rejected.List("", 10); !errors.Is(err, errAuditClosed) {
		t.Fatalf("rejected scope read default LAN: %v", err)
	}
	first.result <- nil
	second.result <- nil
	ctx, cancel = context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := root.WaitAllWebhookDeliveries(ctx); err != nil {
		t.Fatal(err)
	}
	for _, scopePath := range []string{path, guestPath} {
		document := readAuditDocument(t, scopePath)
		if len(document.Outbox) != 0 || len(document.Receipts) != 1 || document.Receipts[0].State != "delivered" {
			t.Fatalf("scope not checkpointed: %s", scopePath)
		}
	}
}

func TestWebhookSavedScopeValidationFailureStartsNoNewWorker(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.json")
	guestPath := lanStatePath(path, "guest")
	seedAuditOutbox(t, path, "")
	seedAuditOutbox(t, guestPath, "guest")
	if err := os.WriteFile(guestPath, []byte("invalid"), 0600); err != nil {
		t.Fatal(err)
	}
	sender := &capturingWebhookSender{events: make(chan *models.NetworkAuditEvent, 4)}
	root := NewNetworkAuditModule(path, sender)
	t.Cleanup(func() {
		root.CloseAllWebhookDeliveries()
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if err := root.WaitAllWebhookDeliveries(ctx); err != nil {
			t.Error(err)
		}
	})
	if err := root.ResumeSavedWebhookDeliveries(); err == nil {
		t.Fatal("invalid saved queue accepted")
	}
	root.worker.mu.Lock()
	started := root.worker.started
	root.worker.mu.Unlock()
	if started {
		t.Fatal("root sender started before all scopes validated")
	}
	// Replace the rejected file only; the unstarted owners remain reusable.
	if err := os.Remove(guestPath); err != nil {
		t.Fatal(err)
	}
	seedAuditOutbox(t, guestPath, "guest")
	if err := root.ResumeSavedWebhookDeliveries(); err != nil {
		t.Fatal(err)
	}
	first, second := receiveWebhookEvent(t, sender), receiveWebhookEvent(t, sender)
	if first.NetworkID == second.NetworkID {
		t.Fatal("startup retry skipped a saved scope")
	}
}

func TestWebhookScopeBudgetsRefuseWithoutDeletingSavedQueues(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.json")
	for index := 0; index <= networkAuditScopeLimit; index++ {
		candidate := lanStatePath(path, fmt.Sprintf("lan%d", index))
		if err := os.MkdirAll(filepath.Dir(candidate), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(candidate, []byte("preserve"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	root := NewNetworkAuditModule(path, nil)
	if err := root.ResumeSavedWebhookDeliveries(); err == nil {
		t.Fatal("unbounded saved scope allocation")
	}
	if len(root.scopes) != 0 {
		t.Fatal("started partial discovery before limit check")
	}
	for index := 0; index <= networkAuditScopeLimit; index++ {
		raw, err := os.ReadFile(lanStatePath(path, fmt.Sprintf("lan%d", index)))
		if err != nil || string(raw) != "preserve" {
			t.Fatal("removed legacy saved scope")
		}
	}
	for index := 0; index < networkAuditScopeLimit; index++ {
		child := root.forContext(withLANScope(context.Background(), &models.LANScope{NetworkID: fmt.Sprintf("lan%d", index)}))
		if child.scopeError != nil {
			t.Fatal(child.scopeError)
		}
	}
	rejected := root.forContext(withLANScope(context.Background(), &models.LANScope{NetworkID: "extra"}))
	if _, err := rejected.List("", 10); err == nil || len(root.scopes) != networkAuditScopeLimit {
		t.Fatal("scope overflow fell back to default or grew map")
	}
	root.CloseAllWebhookDeliveries()
	if err := root.WaitAllWebhookDeliveries(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestQuotaAuditDedupeCheckpointIsBounded(t *testing.T) {
	module := NewNetworkAuditModule(filepath.Join(t.TempDir(), "audit.json"), nil)
	module.persist = func(string, []byte) error { return nil }
	for index := 0; index <= trafficInsightsQuotaLimit; index++ {
		if err := module.RecordQuota(fmt.Sprintf("mac:%d", index), "daily", "2026-12-01T00:00:00Z"); err != nil {
			t.Fatal(err)
		}
	}
	sequence := module.document.Sequence
	if len(module.document.QuotaReceipts) != trafficInsightsQuotaLimit || module.document.QuotaReceipts[0].DeviceID != "mac:1" {
		t.Fatal("unbounded or incorrectly aged quota checkpoints")
	}
	if err := module.RecordQuota(fmt.Sprintf("mac:%d", trafficInsightsQuotaLimit), "daily", "2026-12-01T00:00:00Z"); err != nil {
		t.Fatal(err)
	}
	if module.document.Sequence != sequence {
		t.Fatal("same quota checkpoint created another event")
	}
	stopTestAudit(t, module)
}
