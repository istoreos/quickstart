package service

import (
	"context"
	"errors"
	"fmt"
)

// CloseCollector only quiesces the recurring producer. Callers must first drain
// HTTP/configuration admission; this is not an execution-lease release.
func (module *TrafficInsightsModule) CloseCollector() {
	if module == nil {
		return
	}
	if module.root != nil {
		module.root.CloseCollector()
		return
	}
	module.collectWorker.close()
}
func (module *TrafficInsightsModule) WaitCollector(ctx context.Context) error {
	if module == nil {
		return nil
	}
	if module.root != nil {
		return module.root.WaitCollector(ctx)
	}
	return module.collectWorker.wait(ctx)
}

// FlushDirty never loads untouched files or clears quota-owned access rules.
// Call only after producers and request writers have actually drained. A failed
// save stays dirty so another wait/flush attempt can finish the same ownership.
func (module *TrafficInsightsModule) FlushDirty(ctx context.Context) error {
	if module == nil {
		return nil
	}
	if module.root != nil {
		return module.root.FlushDirty(ctx)
	}
	if !module.collectWorker.stopping() {
		return errors.New("traffic producer is not quiesced")
	}
	if err := module.collectWorker.wait(ctx); err != nil {
		return err
	}
	module.mu.Lock()
	// A handover snapshot has its own explicit collection budget. Refuse an
	// oversized legacy scope set without modifying or deleting its documents.
	if len(module.children) > 64 {
		module.mu.Unlock()
		return errors.New("policy scope handover limit reached")
	}
	children := make([]*TrafficInsightsModule, 0, len(module.children))
	for _, child := range module.children {
		children = append(children, child)
	}
	module.mu.Unlock()
	var failures []error
	flush := func(target *TrafficInsightsModule) {
		target.mu.Lock()
		defer target.mu.Unlock()
		if !target.loaded || !target.dirty && !target.checkpointDirty {
			return
		}
		if err := ctx.Err(); err != nil {
			failures = append(failures, err)
			return
		}
		err := target.persist(target.now())
		if err != nil {
			failures = append(failures, fmt.Errorf("persist traffic insights: %w", err))
			return
		}
	}
	flush(module)
	for _, child := range children {
		flush(child)
	}
	return errors.Join(failures...)
}

// ClosePolicyProducers stops future quota/schedule/reconcile cycles. It does
// not cancel accepted transactions, remove kernel rules, or stop Webhook work.
func (backend *ServiceBackend) ClosePolicyProducers() {
	backend.mu.Lock()
	groups, traffic := backend.deviceGroups, backend.trafficInsights
	backend.mu.Unlock()
	backend.accessBindingsWorker.close()
	if groups != nil {
		groups.CloseScheduler()
	}
	if traffic != nil {
		traffic.CloseCollector()
	}
}

// WaitPolicyProducersAndFlush is retryable after a caller's wait times out. A
// join error never skips other joins; persistence begins only when every
// producer has ended. The eventual handover owner must also drain Webhooks and
// release its OS lease last; success here alone is not permission to take over.
func (backend *ServiceBackend) WaitPolicyProducersAndFlush(ctx context.Context) error {
	if err := backend.WaitPolicyProducers(ctx); err != nil {
		return err
	}
	return backend.FlushPolicyCheckpoints(ctx)
}

// WaitPolicyProducers can join independent producers even when HTTP drain has
// failed. It never snapshots state while an admitted request may still write.
func (backend *ServiceBackend) WaitPolicyProducers(ctx context.Context) error {
	backend.mu.Lock()
	groups, traffic := backend.deviceGroups, backend.trafficInsights
	backend.mu.Unlock()
	var failures []error
	if err := backend.accessBindingsWorker.wait(ctx); err != nil {
		failures = append(failures, err)
	}
	if groups != nil {
		if err := groups.WaitScheduler(ctx); err != nil {
			failures = append(failures, err)
		}
	}
	if traffic != nil {
		if err := traffic.WaitCollector(ctx); err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}

// FlushPolicyCheckpoints requires actual HTTP/config writer drain, then all
// producer joins. Keeping this separate avoids a false checkpoint on timeout.
func (backend *ServiceBackend) FlushPolicyCheckpoints(ctx context.Context) error {
	backend.mu.Lock()
	traffic := backend.trafficInsights
	backend.mu.Unlock()
	return traffic.FlushDirty(ctx)
}
