package service

import (
	"context"
	"errors"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/istoreos/quickstart/backend/models"
)

var (
	errAuditClosed = errors.New("network audit admission closed")
	errWebhookFull = errors.New("webhook outbox full; notification not accepted")
)

// These are private persisted metadata, not changes to the shared HTTP DTOs.
// A receipt records an observed result, never a receiver-side exactly-once fact.
type webhookReceipt struct {
	ID       string `json:"id"`
	State    string `json:"state"`
	Attempts int    `json:"attempts"`
}

type quotaAuditReceipt struct {
	DeviceID    string `json:"deviceId"`
	Period      string `json:"period"`
	PeriodStart string `json:"periodStart"`
}

// RecordQuota deduplicates the normal audit/traffic two-file checkpoint window.
// Only the latest notification per device is kept, for at most 512 devices (the
// quota limit). Older removed-device receipts age out in insertion order.
func (module *NetworkAuditModule) RecordQuota(deviceID, period, periodStart string) error {
	if module == nil {
		return errors.New("network audit unavailable")
	}
	module.mu.Lock()
	defer module.mu.Unlock()
	return module.recordLocked(deviceID, "traffic_quota", "quota_exceeded", "exceeded", period,
		&quotaAuditReceipt{DeviceID: deviceID, Period: period, PeriodStart: periodStart})
}

func (module *NetworkAuditModule) prepareWriteLocked() error {
	if module.closed {
		return errAuditClosed
	}
	if err := module.loadLocked(); err != nil {
		return err
	}
	// A failed outcome checkpoint stays owned in memory. Do not admit a new
	// mutation or start another HTTP attempt until that checkpoint succeeds.
	return module.flushDeliveryCheckpointLocked()
}

func (module *NetworkAuditModule) recordLocked(deviceID, resource, action, state, reason string, quota *quotaAuditReceipt) error {
	if len(deviceID) > 128 || len(resource) > 64 || len(action) > 64 || len(state) > 128 {
		return errors.New("network audit event exceeds field limit")
	}
	if err := module.prepareWriteLocked(); err != nil {
		module.lastDeliveryError = err
		return err
	}
	if module.document.Sequence == math.MaxUint64 {
		return errors.New("network audit sequence exhausted")
	}
	if quota != nil {
		if len(quota.Period) > 16 || len(quota.PeriodStart) > 64 {
			return errors.New("invalid quota notification checkpoint")
		}
		for _, receipt := range module.document.QuotaReceipts {
			if receipt == *quota {
				module.startWorkerLocked()
				return nil
			}
		}
		if module.wantsDeliveryLocked(action) && len(module.document.Outbox) == webhookQueueLimit {
			module.lastDeliveryError = errWebhookFull
			return errWebhookFull
		}
	}
	previous := cloneNetworkAuditDocument(module.document)
	event := module.appendEventLocked(deviceID, resource, action, state, reason)
	deliveryErr := module.enqueueLocked(event)
	if quota != nil {
		kept := module.document.QuotaReceipts[:0]
		for _, receipt := range module.document.QuotaReceipts {
			if receipt.DeviceID != quota.DeviceID {
				kept = append(kept, receipt)
			}
		}
		module.document.QuotaReceipts = append(kept, *quota)
		if len(module.document.QuotaReceipts) > trafficInsightsQuotaLimit {
			module.document.QuotaReceipts = slices.Clone(module.document.QuotaReceipts[1:])
		}
	}
	if err := module.persistLocked(); err != nil {
		module.document = previous
		module.lastDeliveryError = err
		return err
	}
	module.lastDeliveryError = deliveryErr
	module.startWorkerLocked()
	return deliveryErr
}

func (module *NetworkAuditModule) wantsDeliveryLocked(action string) bool {
	config := module.document.Webhook
	return config != nil && config.Enabled && webhookEventEnabled(config, action)
}

func (module *NetworkAuditModule) enqueueLocked(event *models.NetworkAuditEvent) error {
	if event == nil || !module.wantsDeliveryLocked(event.Action) {
		return nil
	}
	if len(module.document.Outbox) >= webhookQueueLimit {
		module.appendReceiptLocked(webhookReceipt{ID: event.ID, State: "rejected_full"})
		return errWebhookFull
	}
	// Freeze the pseudonym and privacy filter together with the local event.
	// The URL continues to follow the current config, matching the old worker.
	module.document.Outbox = append(module.document.Outbox, &webhookDelivery{Event: module.webhookEventLocked(event)})
	return nil
}

func (module *NetworkAuditModule) startWorkerLocked() {
	if module.closed || len(module.document.Outbox) == 0 {
		return
	}
	module.worker.start(module.webhookWorker)
	select {
	case module.wake <- struct{}{}:
	default:
	}
}

// ResumeWebhookDelivery must be called explicitly by the eventual execution
// owner after obtaining its lease. Construction and read-only List never spawn.
// This method only resumes this scope, not undiscovered LAN files.
func (module *NetworkAuditModule) ResumeWebhookDelivery() error {
	module.mu.Lock()
	defer module.mu.Unlock()
	if err := module.prepareWriteLocked(); err != nil {
		return err
	}
	module.startWorkerLocked()
	return nil
}

// Stop admission after all HTTP/policy producers have drained. A current HTTP
// send finishes under its own five-second timeout; queued sends remain durable.
// Scope ownership stays explicit: call these methods on every instantiated
// scope before releasing the future process lease.
func (module *NetworkAuditModule) CloseWebhookDelivery() {
	if module == nil {
		return
	}
	module.mu.Lock()
	module.closed = true
	module.worker.close()
	module.mu.Unlock()
}

func (module *NetworkAuditModule) WaitWebhookDelivery(ctx context.Context) error {
	if module == nil {
		return nil
	}
	module.mu.Lock()
	closed := module.closed
	module.mu.Unlock()
	if !closed {
		return errors.New("webhook admission is not closed")
	}
	if err := module.worker.wait(ctx); err != nil {
		return err
	}
	module.mu.Lock()
	defer module.mu.Unlock()
	// Synchronous persistence cannot be cancelled halfway through. A caller
	// retains this owner if it cannot checkpoint; a timeout is not a lease exit.
	return module.flushDeliveryCheckpointLocked()
}

func (module *NetworkAuditModule) flushDeliveryCheckpointLocked() error {
	if !module.checkpointDirty {
		return nil
	}
	if err := module.persistLocked(); err != nil {
		module.lastDeliveryError = err
		return err
	}
	module.checkpointDirty = false
	module.lastDeliveryError = nil
	return nil
}

// No per-event goroutines and no timer owned by a detached retry. The single
// worker owns at most one request and all retry waits can be interrupted by stop.
func (module *NetworkAuditModule) webhookWorker(stop <-chan struct{}) {
	for {
		delay, idle := module.deliveryCycle()
		if delay < 0 {
			return
		}
		if idle {
			select {
			case <-stop:
				return
			case <-module.wake:
			}
			continue
		}
		if delay > 0 {
			timer := time.NewTimer(delay)
			select {
			case <-stop:
				timer.Stop()
				return
			case <-module.wake:
				timer.Stop()
			case <-timer.C:
			}
		}
	}
}

// Negative delay means closed. A send is admitted by reserving and persisting
// its attempt under mu; a concurrent close then joins that accepted send.
func (module *NetworkAuditModule) deliveryCycle() (time.Duration, bool) {
	module.mu.Lock()
	if module.closed {
		module.mu.Unlock()
		return -1, false
	}
	if err := module.flushDeliveryCheckpointLocked(); err != nil {
		module.mu.Unlock()
		return time.Second, false
	}
	if len(module.document.Outbox) == 0 {
		module.mu.Unlock()
		return 0, true
	}
	delivery := *module.document.Outbox[0]
	config := cloneWebhookConfig(module.document.Webhook)
	if !config.Enabled || delivery.Attempts >= webhookAttemptLimit {
		state := "attempts_exhausted"
		if !config.Enabled {
			state = "cancelled_disabled"
		}
		module.finishDeliveryLocked(delivery, state)
		module.mu.Unlock()
		return 0, false
	}
	if due, err := time.Parse(time.RFC3339Nano, delivery.NextAttemptAt); err == nil && due.After(module.now()) {
		delay := due.Sub(module.now())
		module.mu.Unlock()
		return delay, false
	}
	delivery.Attempts++
	// This is a not-before checkpoint for the NEXT request, including a crash
	// during the current request. Attempt budget survives process restarts.
	delivery.NextAttemptAt = module.now().Add(5*time.Second + module.retryDelay(delivery.Attempts)).UTC().Format(time.RFC3339Nano)
	previous := module.document.Outbox[0]
	module.document.Outbox[0] = &delivery
	if err := module.persistLocked(); err != nil {
		module.document.Outbox[0] = previous
		module.lastDeliveryError = err
		module.mu.Unlock()
		return time.Second, false
	}
	module.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	event := *delivery.Event
	err := module.sender.Send(ctx, config.URL, &event)
	cancel()
	module.mu.Lock()
	defer module.mu.Unlock()
	if err == nil {
		module.finishDeliveryLocked(delivery, "delivered")
	} else if delivery.Attempts == webhookAttemptLimit {
		module.finishDeliveryLocked(delivery, "attempts_exhausted")
	} else {
		delivery.NextAttemptAt = module.now().Add(module.retryDelay(delivery.Attempts)).UTC().Format(time.RFC3339Nano)
		module.document.Outbox[0] = &delivery
		module.checkpointDirty = true
		_ = module.flushDeliveryCheckpointLocked() // retained on failure, retried before another attempt
	}
	return 0, false
}

func (module *NetworkAuditModule) finishDeliveryLocked(delivery webhookDelivery, state string) {
	module.document.Outbox = slices.Clone(module.document.Outbox[1:])
	module.appendReceiptLocked(webhookReceipt{ID: delivery.Event.ID, State: state, Attempts: delivery.Attempts})
	module.checkpointDirty = true
	_ = module.flushDeliveryCheckpointLocked()
}

func (module *NetworkAuditModule) appendReceiptLocked(receipt webhookReceipt) {
	module.document.Receipts = append(module.document.Receipts, receipt)
	if len(module.document.Receipts) > webhookQueueLimit {
		module.document.Receipts = slices.Clone(module.document.Receipts[1:])
	}
}

func cloneNetworkAuditDocument(source networkAuditDocument) networkAuditDocument {
	copyValue := source
	copyValue.Events = slices.Clone(source.Events)
	copyValue.Outbox = slices.Clone(source.Outbox)
	copyValue.Receipts = slices.Clone(source.Receipts)
	copyValue.QuotaReceipts = slices.Clone(source.QuotaReceipts)
	copyValue.SeenDevices = maps.Clone(source.SeenDevices)
	copyValue.DeviceOnline = maps.Clone(source.DeviceOnline)
	copyValue.DeviceOrder = slices.Clone(source.DeviceOrder)
	return copyValue
}

func (module *NetworkAuditModule) validateDeliveryStateLocked() error {
	document := &module.document
	if len(document.Outbox) > webhookQueueLimit || len(document.Receipts) > webhookQueueLimit || len(document.QuotaReceipts) > trafficInsightsQuotaLimit {
		return errors.New("network audit delivery state exceeds limit")
	}
	if len(document.WebhookSecret) > 256 {
		return errors.New("stored webhook secret exceeds limit")
	}
	if document.Webhook.Enabled {
		config := cloneWebhookConfig(document.Webhook)
		if err := validateWebhookConfig(config); err != nil {
			return errors.New("invalid stored webhook config")
		}
	}
	ids := make(map[string]bool, len(document.Outbox))
	for _, delivery := range document.Outbox {
		if delivery == nil || delivery.Event == nil || !validStoredAuditEvent(delivery.Event) || delivery.Event.Reason != "" ||
			(delivery.Event.DeviceID != "" && (!strings.HasPrefix(delivery.Event.DeviceID, "device_") || len(delivery.Event.DeviceID) != 27)) ||
			delivery.Attempts < 0 || delivery.Attempts > webhookAttemptLimit || ids[delivery.Event.ID] {
			return errors.New("invalid stored webhook delivery")
		}
		ids[delivery.Event.ID] = true
		if delivery.NextAttemptAt != "" {
			if _, err := time.Parse(time.RFC3339Nano, delivery.NextAttemptAt); err != nil {
				return errors.New("invalid stored webhook retry time")
			}
		}
	}
	for _, event := range document.Events {
		if !validStoredAuditEvent(event) {
			return errors.New("invalid stored network audit event")
		}
	}
	for _, receipt := range document.Receipts {
		if receipt.ID == "" || len(receipt.ID) > 128 || receipt.Attempts < 0 || receipt.Attempts > webhookAttemptLimit ||
			(receipt.State != "delivered" && receipt.State != "attempts_exhausted" && receipt.State != "cancelled_disabled" && receipt.State != "rejected_full") {
			return errors.New("invalid stored webhook receipt")
		}
	}
	for _, receipt := range document.QuotaReceipts {
		if receipt.DeviceID == "" || len(receipt.DeviceID) > 128 || len(receipt.Period) > 16 || len(receipt.PeriodStart) > 64 {
			return errors.New("invalid stored quota notification checkpoint")
		}
	}
	return nil
}

func validStoredAuditEvent(event *models.NetworkAuditEvent) bool {
	return event != nil && event.ID != "" && len(event.ID) <= 128 && len(event.NetworkID) <= 128 && len(event.At) <= 64 &&
		len(event.DeviceID) <= 128 && len(event.Resource) <= 64 && len(event.Action) <= 64 && len(event.State) <= 128 && len(event.Reason) <= 640
}

func persistNetworkAudit(path string, raw []byte) error {
	if err := persistClassificationOverrides(path, raw); err != nil {
		return err
	}
	directory, err := os.Open(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer directory.Close()
	return directory.Sync()
}
