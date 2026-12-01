package service

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/istoreos/quickstart/backend/models"
	"golang.org/x/sys/unix"
)

type webhookCall struct {
	event  *models.NetworkAuditEvent
	result chan error
}
type controlledWebhookSender struct{ calls chan webhookCall }

func (sender *controlledWebhookSender) Send(ctx context.Context, _ string, event *models.NetworkAuditEvent) error {
	copyValue := *event
	call := webhookCall{event: &copyValue, result: make(chan error, 1)}
	select {
	case sender.calls <- call:
	case <-ctx.Done():
		return ctx.Err()
	}
	select {
	case err := <-call.result:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func nextWebhookCall(t *testing.T, sender *controlledWebhookSender) webhookCall {
	t.Helper()
	select {
	case call := <-sender.calls:
		return call
	case <-time.After(2 * time.Second):
		t.Fatal("no owned webhook request")
		return webhookCall{}
	}
}
func stopTestAudit(t *testing.T, module *NetworkAuditModule) {
	t.Helper()
	module.CloseWebhookDelivery()
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	if err := module.WaitWebhookDelivery(ctx); err != nil {
		t.Errorf("join/checkpoint audit: %v", err)
	}
}
func enableTestWebhook(t *testing.T, module *NetworkAuditModule) {
	t.Helper()
	response, err := module.SetWebhook(&models.WebhookConfig{Enabled: true, URL: "https://example.invalid/hook", Events: []string{"policy_changed", "quota_exceeded"}})
	if err != nil || response.Result.Error != nil {
		t.Fatalf("enable: response=%#v err=%v", response, err)
	}
}
func readAuditDocument(t *testing.T, path string) networkAuditDocument {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var document networkAuditDocument
	if err := json.Unmarshal(raw, &document); err != nil {
		t.Fatal(err)
	}
	return document
}

func TestWebhookDurableAdmissionCloseAndResume(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.json")
	sender := &controlledWebhookSender{calls: make(chan webhookCall, 4)}
	module := NewNetworkAuditModule(path, sender)
	t.Cleanup(func() { stopTestAudit(t, module) })
	enableTestWebhook(t, module)
	if err := module.Record("mac:private", "policy", "policy_changed", "success", "private reason"); err != nil {
		t.Fatal(err)
	}
	first := nextWebhookCall(t, sender)
	if err := module.Record("mac:private", "policy", "policy_changed", "success", "other private reason"); err != nil {
		t.Fatal(err)
	}
	document := readAuditDocument(t, path)
	if len(document.Outbox) != 2 || document.Outbox[0].Attempts != 1 || document.Outbox[1].Attempts != 0 ||
		document.Outbox[0].Event.Reason != "" || document.Outbox[0].Event.DeviceID != first.event.DeviceID || document.Events[0].DeviceID != "mac:private" {
		t.Fatalf("durable private admission: %#v", document.Outbox)
	}
	secondID := document.Outbox[1].Event.ID
	module.CloseWebhookDelivery()
	module.CloseWebhookDelivery()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := module.WaitWebhookDelivery(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("wait abandoned accepted request: %v", err)
	}
	if err := module.Record("mac:new", "policy", "policy_changed", "success", ""); !errors.Is(err, errAuditClosed) {
		t.Fatalf("closed admission: %v", err)
	}
	first.result <- nil
	stopTestAudit(t, module)
	document = readAuditDocument(t, path)
	if len(document.Outbox) != 1 || len(document.Receipts) != 1 || document.Receipts[0].State != "delivered" {
		t.Fatalf("shutdown checkpoint: %#v", document)
	}
	select {
	case <-sender.calls:
		t.Fatal("started another request after close")
	default:
	}
	resumed := NewNetworkAuditModule(path, sender)
	t.Cleanup(func() { stopTestAudit(t, resumed) })
	if _, err := resumed.List("", 10); err != nil {
		t.Fatal(err)
	}
	select {
	case <-sender.calls:
		t.Fatal("constructor/read path spawned sender")
	default:
	}
	if err := resumed.ResumeWebhookDelivery(); err != nil {
		t.Fatal(err)
	}
	second := nextWebhookCall(t, sender)
	if second.event.ID != secondID || second.event.DeviceID != first.event.DeviceID || second.event.Reason != "" {
		t.Fatalf("resume changed payload: %#v", second.event)
	}
	second.result <- nil
	stopTestAudit(t, resumed)
	document = readAuditDocument(t, path)
	if len(document.Outbox) != 0 || len(document.Receipts) != 2 {
		t.Fatalf("resume did not checkpoint: %#v", document)
	}
}

func TestWebhookAdmissionFailureAndSaturationAreExplicit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.json")
	sender := &controlledWebhookSender{calls: make(chan webhookCall, 4)}
	module := NewNetworkAuditModule(path, sender)
	t.Cleanup(func() { stopTestAudit(t, module) })
	enableTestWebhook(t, module)
	diskFailure := errors.New("injected disk failure")
	module.persist = func(string, []byte) error { return diskFailure }
	if err := module.Record("mac:a", "policy", "policy_changed", "success", ""); !errors.Is(err, diskFailure) {
		t.Fatalf("false durable success: %v", err)
	}
	if len(module.document.Events) != 0 || len(module.document.Outbox) != 0 {
		t.Fatal("failed admission retained mutable partial event")
	}
	select {
	case <-sender.calls:
		t.Fatal("sent without durable acceptance")
	default:
	}
	module.persist = persistNetworkAudit
	if err := module.Record("mac:a", "policy", "policy_changed", "success", ""); err != nil {
		t.Fatal(err)
	}
	first := nextWebhookCall(t, sender)
	for index := 1; index < webhookQueueLimit; index++ {
		if err := module.Record(fmt.Sprintf("mac:%d", index), "policy", "policy_changed", "success", ""); err != nil {
			t.Fatal(err)
		}
	}
	if err := module.Record("mac:overflow", "policy", "policy_changed", "success", ""); !errors.Is(err, errWebhookFull) {
		t.Fatalf("full queue returned success: %v", err)
	}
	if err := module.RecordQuota("mac:quota", "daily", "2026-12-01T00:00:00Z"); !errors.Is(err, errWebhookFull) {
		t.Fatalf("quota consumed notification bit on rejection: %v", err)
	}
	module.CloseWebhookDelivery()
	first.result <- nil
	stopTestAudit(t, module)
	document := readAuditDocument(t, path)
	if len(document.Outbox) != webhookQueueLimit-1 || len(document.QuotaReceipts) != 0 || len(document.Events) != webhookQueueLimit+1 ||
		len(document.Receipts) != 2 || document.Receipts[0].State != "rejected_full" {
		t.Fatalf("saturation lost accepted work or local audit: %#v", document)
	}
}

func TestWebhookOutcomeCheckpointFailureRetainsOwner(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.json")
	sender := &controlledWebhookSender{calls: make(chan webhookCall, 4)}
	module := NewNetworkAuditModule(path, sender)
	t.Cleanup(func() { stopTestAudit(t, module) })
	enableTestWebhook(t, module)
	var failing atomic.Bool
	failing.Store(true)
	checkpointFailed := make(chan struct{}, 1)
	module.persist = func(path string, raw []byte) error {
		var document networkAuditDocument
		if err := json.Unmarshal(raw, &document); err != nil {
			return err
		}
		if len(document.Receipts) > 0 && failing.Load() {
			select {
			case checkpointFailed <- struct{}{}:
			default:
			}
			return errors.New("outcome checkpoint unavailable")
		}
		return persistNetworkAudit(path, raw)
	}
	if err := module.Record("mac:a", "policy", "policy_changed", "success", ""); err != nil {
		t.Fatal(err)
	}
	first := nextWebhookCall(t, sender)
	if err := module.Record("mac:b", "policy", "policy_changed", "success", ""); err != nil {
		t.Fatal(err)
	}
	first.result <- nil
	select {
	case <-checkpointFailed:
	case <-time.After(2 * time.Second):
		t.Fatal("no outcome checkpoint")
	}
	module.CloseWebhookDelivery()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := module.WaitWebhookDelivery(ctx); err == nil {
		t.Fatal("released owner with unsaved outcome")
	}
	select {
	case <-sender.calls:
		t.Fatal("new request after failed checkpoint")
	default:
	}
	failing.Store(false)
	stopTestAudit(t, module)
	document := readAuditDocument(t, path)
	if len(document.Outbox) != 1 || len(document.Receipts) != 1 || document.Receipts[0].ID != first.event.ID {
		t.Fatalf("checkpoint retry: %#v", document)
	}
	resumed := NewNetworkAuditModule(path, sender)
	t.Cleanup(func() { stopTestAudit(t, resumed) })
	if err := resumed.ResumeWebhookDelivery(); err != nil {
		t.Fatal(err)
	}
	second := nextWebhookCall(t, sender)
	if second.event.ID == first.event.ID {
		t.Fatal("replayed an acknowledged checkpoint")
	}
	second.result <- nil
}

type failingWebhookSender struct{ calls atomic.Int32 }

func (sender *failingWebhookSender) Send(context.Context, string, *models.NetworkAuditEvent) error {
	sender.calls.Add(1)
	return errors.New("synthetic rejection")
}

func TestWebhookRetryBudgetSurvivesRestartAndStopsDuringDelay(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.json")
	firstSender := &controlledWebhookSender{calls: make(chan webhookCall, 4)}
	module := NewNetworkAuditModule(path, firstSender)
	t.Cleanup(func() { stopTestAudit(t, module) })
	module.retryDelay = func(int) time.Duration { return time.Hour }
	enableTestWebhook(t, module)
	if err := module.Record("mac:a", "policy", "policy_changed", "success", ""); err != nil {
		t.Fatal(err)
	}
	first := nextWebhookCall(t, firstSender)
	first.result <- errors.New("synthetic timeout")
	stopTestAudit(t, module)
	document := readAuditDocument(t, path)
	if len(document.Outbox) != 1 || document.Outbox[0].Attempts != 1 {
		t.Fatalf("retry checkpoint: %#v", document.Outbox)
	}
	due, err := time.Parse(time.RFC3339Nano, document.Outbox[0].NextAttemptAt)
	if err != nil || due.Before(time.Now().Add(30*time.Minute)) {
		t.Fatalf("lost retry deadline: %v %v", due, err)
	}
	sender := &failingWebhookSender{}
	resumed := NewNetworkAuditModule(path, sender)
	t.Cleanup(func() { stopTestAudit(t, resumed) })
	resumed.now = func() time.Time { return due.Add(time.Second) }
	resumed.retryDelay = func(int) time.Duration { return 0 }
	finished := make(chan struct{}, 1)
	resumed.persist = func(path string, raw []byte) error {
		if err := persistNetworkAudit(path, raw); err != nil {
			return err
		}
		var document networkAuditDocument
		if err := json.Unmarshal(raw, &document); err != nil {
			return err
		}
		if len(document.Receipts) > 0 {
			select {
			case finished <- struct{}{}:
			default:
			}
		}
		return nil
	}
	if err := resumed.ResumeWebhookDelivery(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-finished:
	case <-time.After(2 * time.Second):
		t.Fatal("retry budget did not terminate")
	}
	stopTestAudit(t, resumed)
	document = readAuditDocument(t, path)
	if sender.calls.Load() != webhookAttemptLimit-1 || len(document.Outbox) != 0 || len(document.Receipts) != 1 ||
		document.Receipts[0].State != "attempts_exhausted" || document.Receipts[0].Attempts != webhookAttemptLimit || document.Receipts[0].ID != first.event.ID {
		t.Fatalf("false delivery success or replenished attempt budget: calls=%d document=%#v", sender.calls.Load(), document)
	}
}

func TestWebhookDisableAndConfigFailurePreserveAcceptedWork(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.json")
	sender := &controlledWebhookSender{calls: make(chan webhookCall, 4)}
	module := NewNetworkAuditModule(path, sender)
	t.Cleanup(func() { stopTestAudit(t, module) })
	enableTestWebhook(t, module)
	var fail atomic.Bool
	module.persist = func(path string, raw []byte) error {
		if fail.Load() {
			return errors.New("config save unavailable")
		}
		return persistNetworkAudit(path, raw)
	}
	if err := module.Record("mac:a", "policy", "policy_changed", "success", ""); err != nil {
		t.Fatal(err)
	}
	first := nextWebhookCall(t, sender)
	if err := module.Record("mac:b", "policy", "policy_changed", "success", ""); err != nil {
		t.Fatal(err)
	}
	fail.Store(true)
	if _, err := module.SetWebhook(&models.WebhookConfig{}); err == nil {
		t.Fatal("failed config returned success")
	}
	response, err := module.List("", 10)
	if err != nil || !response.Result.Webhook.Enabled || response.Result.Webhook.URL != "configured" {
		t.Fatalf("failed config published: %#v %v", response, err)
	}
	fail.Store(false)
	if _, err := module.SetWebhook(&models.WebhookConfig{}); err != nil {
		t.Fatal(err)
	}
	module.CloseWebhookDelivery()
	first.result <- nil
	stopTestAudit(t, module)
	resumed := NewNetworkAuditModule(path, sender)
	t.Cleanup(func() { stopTestAudit(t, resumed) })
	finished := make(chan struct{}, 1)
	resumed.persist = func(path string, raw []byte) error {
		if err := persistNetworkAudit(path, raw); err != nil {
			return err
		}
		var document networkAuditDocument
		if err := json.Unmarshal(raw, &document); err != nil {
			return err
		}
		if len(document.Outbox) == 0 {
			select {
			case finished <- struct{}{}:
			default:
			}
		}
		return nil
	}
	if err := resumed.ResumeWebhookDelivery(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-finished:
	case <-time.After(2 * time.Second):
		t.Fatal("disabled queue not checkpointed")
	}
	stopTestAudit(t, resumed)
	document := readAuditDocument(t, path)
	if len(document.Receipts) != 2 || document.Receipts[1].State != "cancelled_disabled" || document.Receipts[1].Attempts != 0 {
		t.Fatalf("disabled queue: %#v", document.Receipts)
	}
	select {
	case <-sender.calls:
		t.Fatal("disabled webhook sent queued event")
	default:
	}
}

func TestQuotaAuditAcceptanceRetriesWithoutUndoingBlockAndDeduplicates(t *testing.T) {
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	policyStore := availablePolicyStore()
	policy := newDevicePolicyModuleForTest(policyStore)
	id := policyStore.policy.DeviceID
	path := filepath.Join(t.TempDir(), "traffic.json")
	auditPath := filepath.Join(t.TempDir(), "audit.json")
	audit := NewNetworkAuditModule(auditPath, nil)
	audit.persist = func(string, []byte) error { return errors.New("audit save unavailable") }
	module := NewTrafficInsightsModule(newTrafficInsightsFileStore(path), policy)
	module.now = func() time.Time { return now }
	module.AttachAudit(audit)
	if _, err := module.SetQuota(context.Background(), &models.TrafficQuotaRequest{DeviceID: id, Enabled: true, Period: "daily", LimitBytes: 100, Action: "block"}); err != nil {
		t.Fatal(err)
	}
	if err := module.Record(context.Background(), insightTraffic(id, 0, 0)); err != nil {
		t.Fatal(err)
	}
	now = now.Add(time.Minute)
	if err := module.Record(context.Background(), insightTraffic(id, 60, 50)); err != nil {
		t.Fatal(err)
	}
	state := module.document.QuotaRuntime[id]
	if !state.Blocked || state.Notified || policyStore.policy.Access.NetworkAccess {
		t.Fatalf("audit failure rolled back block or marked notified: %#v", state)
	}
	audit.persist = persistNetworkAudit
	if err := module.Record(context.Background(), insightTraffic(id, 60, 50)); err != nil {
		t.Fatal(err)
	}
	if !module.document.QuotaRuntime[id].Notified {
		t.Fatal("durably accepted audit not checkpointed")
	}
	document := readAuditDocument(t, auditPath)
	if len(document.Events) != 1 || len(document.QuotaReceipts) != 1 {
		t.Fatalf("audit retry: %#v", document)
	}
	// Simulate a crash after audit acceptance but before traffic runtime save.
	interrupted := cloneTrafficInsightsDocument(module.document)
	state = interrupted.QuotaRuntime[id]
	state.Notified = false
	interrupted.QuotaRuntime[id] = state
	if _, err := module.store.Save(&interrupted); err != nil {
		t.Fatal(err)
	}
	stopTestAudit(t, audit)
	resumed := NewTrafficInsightsModule(newTrafficInsightsFileStore(path), policy)
	resumed.now = module.now
	restoredAudit := NewNetworkAuditModule(auditPath, nil)
	resumed.AttachAudit(restoredAudit)
	if err := resumed.Record(context.Background(), insightTraffic(id, 60, 50)); err != nil {
		t.Fatal(err)
	}
	after := readAuditDocument(t, auditPath)
	if len(after.Events) != 1 || after.Events[0].ID != document.Events[0].ID || !resumed.document.QuotaRuntime[id].Notified || policyStore.policy.Access.NetworkAccess {
		t.Fatal("two-file restart duplicated event or undid enforcement")
	}
	stopTestAudit(t, restoredAudit)
}

func TestWebhookStoredDeliveryBudgetsRejectWithoutMutation(t *testing.T) {
	for _, kind := range []string{"bytes", "outbox", "null", "private", "receipt"} {
		t.Run(kind, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "audit.json")
			document := networkAuditDocument{SchemaVersion: 1, Webhook: &models.WebhookConfig{}, Events: []*models.NetworkAuditEvent{}}
			valid := &webhookDelivery{Event: &models.NetworkAuditEvent{ID: "event_1"}}
			switch kind {
			case "outbox":
				document.Outbox = make([]*webhookDelivery, webhookQueueLimit+1)
			case "null":
				document.Events = []*models.NetworkAuditEvent{nil}
			case "private":
				valid.Event.DeviceID = "mac:private"
				document.Outbox = []*webhookDelivery{valid}
			case "receipt":
				document.Receipts = []webhookReceipt{{ID: "event_1", State: "sent_maybe"}}
			}
			raw, err := json.Marshal(document)
			if err != nil {
				t.Fatal(err)
			}
			if kind == "bytes" {
				raw = []byte(strings.Repeat(" ", networkAuditByteLimit+1))
			}
			if err := os.WriteFile(path, raw, 0600); err != nil {
				t.Fatal(err)
			}
			module := NewNetworkAuditModule(path, nil)
			if err := module.ResumeWebhookDelivery(); err == nil {
				t.Fatal("malformed/oversized delivery state admitted")
			}
			stopTestAudit(t, module)
			after, err := os.ReadFile(path)
			if err != nil || string(after) != string(raw) {
				t.Fatal("rejected file rewritten")
			}
		})
	}
}

func TestWebhookHTTPRetryUsesStablePrivateWirePayload(t *testing.T) {
	events := make(chan *models.NetworkAuditEvent, 2)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodPost || request.Header.Get("Content-Type") != "application/json" {
			t.Error("changed webhook HTTP contract")
		}
		var event models.NetworkAuditEvent
		if err := json.NewDecoder(request.Body).Decode(&event); err != nil {
			t.Error(err)
		}
		events <- &event
		if calls.Add(1) == 1 {
			writer.WriteHeader(http.StatusServiceUnavailable)
		} else {
			writer.WriteHeader(http.StatusNoContent)
		}
	}))
	defer server.Close()
	path := filepath.Join(t.TempDir(), "audit.json")
	module := NewNetworkAuditModule(path, nil)
	t.Cleanup(func() { stopTestAudit(t, module) })
	module.retryDelay = func(int) time.Duration { return 0 }
	if _, err := module.SetWebhook(&models.WebhookConfig{Enabled: true, URL: server.URL, Events: []string{"policy_changed"}}); err != nil {
		t.Fatal(err)
	}
	if err := module.Record("mac:secret", "policy", "policy_changed", "success", "private reason"); err != nil {
		t.Fatal(err)
	}
	first := receiveWebhookEvent(t, &capturingWebhookSender{events: events})
	second := receiveWebhookEvent(t, &capturingWebhookSender{events: events})
	stopTestAudit(t, module)
	if *first != *second || first.ID == "" || first.Reason != "" || !strings.HasPrefix(first.DeviceID, "device_") {
		t.Fatalf("unsafe retry payload: %#v %#v", first, second)
	}
	document := readAuditDocument(t, path)
	if len(document.Receipts) != 1 || document.Receipts[0].State != "delivered" || document.Receipts[0].Attempts != 2 {
		t.Fatalf("HTTP outcome: %#v", document.Receipts)
	}
}

func TestWebhookRejectsNonRegularAuditFiles(t *testing.T) {
	for _, kind := range []string{"symlink", "fifo", "directory"} {
		t.Run(kind, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "audit.json")
			switch kind {
			case "symlink":
				target := path + ".target"
				if err := os.WriteFile(target, []byte("preserve"), 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(target, path); err != nil {
					t.Fatal(err)
				}
			case "fifo":
				if err := unix.Mkfifo(path, 0600); err != nil {
					t.Fatal(err)
				}
			case "directory":
				if err := os.Mkdir(path, 0700); err != nil {
					t.Fatal(err)
				}
			}
			module := NewNetworkAuditModule(path, nil)
			if err := module.ResumeWebhookDelivery(); err == nil {
				t.Fatal("non-regular audit file accepted")
			}
			stopTestAudit(t, module)
			if kind == "symlink" {
				raw, err := os.ReadFile(path + ".target")
				if err != nil || string(raw) != "preserve" {
					t.Fatal("followed/replaced audit symlink")
				}
			}
		})
	}
}

func TestWebhookCrashFixture(t *testing.T) {
	if os.Getenv("QUICKSTART_AUDIT_CRASH_FIXTURE") != "1" {
		return
	}
	sender := &controlledWebhookSender{calls: make(chan webhookCall, 1)}
	module := NewNetworkAuditModule(os.Getenv("QUICKSTART_AUDIT_CRASH_PATH"), sender)
	enableTestWebhook(t, module)
	if err := module.Record("mac:private", "policy", "policy_changed", "success", "private reason"); err != nil {
		t.Fatal(err)
	}
	_ = nextWebhookCall(t, sender)
	// The worker can only call Send after both acceptance and attempt checkpoints
	// have completed. Parent kills this process before any HTTP result exists.
	fmt.Println("audit-checkpoint-ready")
	select {}
}

func TestWebhookSIGKILLResumesSameAcceptedEvent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.json")
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, binary, "-test.run=^TestWebhookCrashFixture$")
	command.Env = append(os.Environ(), "QUICKSTART_AUDIT_CRASH_FIXTURE=1", "QUICKSTART_AUDIT_CRASH_PATH="+path)
	stdout, err := command.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if command.ProcessState == nil {
			_ = command.Process.Kill()
			_ = command.Wait()
		}
	}()
	line, err := bufio.NewReaderSize(stdout, 256).ReadSlice('\n')
	if err != nil || string(line) != "audit-checkpoint-ready\n" {
		t.Fatalf("child checkpoint handshake: %q %v", line, err)
	}
	before := readAuditDocument(t, path)
	if len(before.Outbox) != 1 || before.Outbox[0].Attempts != 1 {
		t.Fatal("child checkpoint absent")
	}
	if err := command.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	if err := command.Wait(); err == nil {
		t.Fatal("expected killed child, not a graceful exit")
	}
	sender := &controlledWebhookSender{calls: make(chan webhookCall, 2)}
	resumed := NewNetworkAuditModule(path, sender)
	t.Cleanup(func() { stopTestAudit(t, resumed) })
	due, err := time.Parse(time.RFC3339Nano, before.Outbox[0].NextAttemptAt)
	if err != nil {
		t.Fatal(err)
	}
	resumed.now = func() time.Time { return due.Add(time.Second) }
	if err := resumed.ResumeWebhookDelivery(); err != nil {
		t.Fatal(err)
	}
	call := nextWebhookCall(t, sender)
	if *call.event != *before.Outbox[0].Event || call.event.Reason != "" {
		t.Fatal("crash recovery changed accepted payload")
	}
	call.result <- nil
	stopTestAudit(t, resumed)
	after := readAuditDocument(t, path)
	if len(after.Outbox) != 0 || len(after.Receipts) != 1 || after.Receipts[0].State != "delivered" || after.Receipts[0].Attempts != 2 {
		t.Fatalf("crash recovery checkpoint: %#v", after.Receipts)
	}
}
