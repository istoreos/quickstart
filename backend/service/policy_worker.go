package service

import (
	"context"
	"sync"
)

// policyWorker owns one recurring producer. Closing stops new cycles, not an
// already admitted policy transaction. The done channel stays owned here even
// when a caller cancels its wait. No join bridge goroutine is required.
type policyWorker struct {
	mu      sync.Mutex
	stop    chan struct{}
	done    chan struct{}
	started bool
	closed  bool
}

func (worker *policyWorker) initLocked() {
	if worker.stop == nil {
		worker.stop = make(chan struct{})
		worker.done = make(chan struct{})
	}
}
func (worker *policyWorker) start(run func(<-chan struct{})) bool {
	worker.mu.Lock()
	defer worker.mu.Unlock()
	worker.initLocked()
	if worker.closed || worker.started {
		return false
	}
	worker.started = true
	stop, done := worker.stop, worker.done
	go func() { defer close(done); run(stop) }()
	return true
}
func (worker *policyWorker) close() {
	worker.mu.Lock()
	defer worker.mu.Unlock()
	worker.initLocked()
	if worker.closed {
		return
	}
	worker.closed = true
	close(worker.stop)
	if !worker.started {
		close(worker.done)
	}
}
func (worker *policyWorker) stopping() bool {
	worker.mu.Lock()
	defer worker.mu.Unlock()
	return worker.closed
}
func (worker *policyWorker) wait(ctx context.Context) error {
	worker.mu.Lock()
	worker.initLocked()
	done := worker.done
	worker.mu.Unlock()
	// An already joined worker stays joined even if the retry context expired.
	select {
	case <-done:
		return nil
	default:
	}
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
