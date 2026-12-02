package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/istoreos/quickstart/backend/server"
	"github.com/istoreos/quickstart/backend/service"
)

// A narrow assembly seam lets lifecycle tests exercise real HTTP sockets and
// flock without constructing the device's hardware services.
type servedBackend struct {
	http, local        http.Handler
	start              func(context.Context) error
	closeProducers     func()
	waitProducers      func(context.Context) error
	flush              func(context.Context) error
	closeNotifications func()
	waitNotifications  func(context.Context) error
	retireLease        func(*service.PolicyExecutionLease) error
}

func assembleServedBackend() servedBackend {
	backend := service.NewServiceBackend()
	return servedBackend{
		http: server.RouterInit(backend), local: server.UnixRouterInit(backend),
		start: func(ctx context.Context) error {
			if err := backend.ResumePolicyNotifications(); err != nil {
				return err
			}
			return backend.StartLANPolicyReconciliation(ctx)
		},
		closeProducers:     backend.ClosePolicyProducers,
		waitProducers:      backend.WaitPolicyProducers,
		flush:              backend.FlushPolicyCheckpoints,
		closeNotifications: backend.ClosePolicyNotifications,
		waitNotifications:  backend.WaitPolicyNotifications,
	}
}

// The gate tracks handlers as well as net/http connections (including a handler
// that has hijacked a connection). Admission closes for both sockets together.
// Work detached by legacy handlers is outside this counter and needs its own
// owner; the known policy producers/notifications are joined separately below.
type requestAdmission struct {
	mu     sync.Mutex
	closed bool
	active int
	done   chan struct{}
	next   http.Handler
}

func newRequestAdmission(next http.Handler) *requestAdmission {
	return &requestAdmission{next: next, done: make(chan struct{})}
}
func (gate *requestAdmission) ServeHTTP(writer http.ResponseWriter, request *http.Request) {
	gate.mu.Lock()
	if gate.closed {
		gate.mu.Unlock()
		writer.Header().Set("Connection", "close")
		http.Error(writer, "service shutting down", http.StatusServiceUnavailable)
		return
	}
	gate.active++
	gate.mu.Unlock()
	defer func() {
		gate.mu.Lock()
		gate.active--
		if gate.closed && gate.active == 0 {
			close(gate.done)
		}
		gate.mu.Unlock()
	}()
	gate.next.ServeHTTP(writer, request)
}
func (gate *requestAdmission) close() {
	gate.mu.Lock()
	defer gate.mu.Unlock()
	if gate.closed {
		return
	}
	gate.closed = true
	if gate.active == 0 {
		close(gate.done)
	}
}
func waitEnded(ctx context.Context, done <-chan struct{}) error {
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

type ownedHTTP struct {
	server *http.Server
	gate   *requestAdmission
	done   chan struct{}
}
type serveOwner struct {
	lease        *service.PolicyExecutionLease
	backend      servedBackend
	listeners    []*net.UnixListener // max 2
	http         []*ownedHTTP        // max 2
	stopPolicies context.CancelFunc
	closed       bool
	startDone    chan struct{}
	startErr     error // immutable after startDone closes
	leaseRetired bool
}

// The returned error retains the actual owner and its lease. CLI main exits
// nonzero with this error; until process exit or successful retry, GC cannot
// finalize the file and let another executor in while old work is still alive.
type incompleteServeShutdown struct {
	owner *serveOwner
	cause error
}

func (err *incompleteServeShutdown) Error() string {
	return "policy service FailedToStop: " + err.cause.Error()
}
func (err *incompleteServeShutdown) Unwrap() error { return err.cause }

func (owner *serveOwner) drain(ctx context.Context) error {
	if !owner.closed {
		owner.closed = true
		for _, entry := range owner.http {
			entry.gate.close()
		}
		for _, listener := range owner.listeners {
			_ = listener.Close()
		}
		owner.backend.closeProducers()
		owner.stopPolicies()
	}
	var failures []error
	for index, entry := range owner.http {
		if err := entry.server.Shutdown(ctx); err != nil {
			failures = append(failures, fmt.Errorf("HTTP %d connection drain: %w", index, err))
		}
		if err := waitEnded(ctx, entry.gate.done); err != nil {
			failures = append(failures, fmt.Errorf("HTTP %d handler drain: %w", index, err))
		}
		if entry.done != nil {
			if err := waitEnded(ctx, entry.done); err != nil {
				failures = append(failures, fmt.Errorf("HTTP %d serve join: %w", index, err))
			}
		}
	}
	if err := waitEnded(ctx, owner.startDone); err != nil {
		failures = append(failures, fmt.Errorf("startup restore join: %w", err))
	}
	// Always attempt the independent joins, even if a connection/handler wait
	// failed. Flush/notification close depend on all writers actually ending.
	if err := owner.backend.waitProducers(ctx); err != nil {
		failures = append(failures, fmt.Errorf("policy producer join: %w", err))
	}
	if len(failures) > 0 {
		return errors.Join(failures...)
	}
	if err := owner.backend.flush(ctx); err != nil {
		return fmt.Errorf("policy checkpoint flush: %w", err)
	}
	owner.backend.closeNotifications()
	if err := owner.backend.waitNotifications(ctx); err != nil {
		return fmt.Errorf("Webhook join/checkpoint: %w", err)
	}
	if owner.leaseRetired {
		return nil
	}
	if owner.backend.retireLease != nil {
		if err := owner.backend.retireLease(owner.lease); err != nil {
			return err
		}
		owner.leaseRetired = true
		return nil
	}
	return owner.lease.Release()
}

func runServedBackend(ctx context.Context, httpAddr, unixAddr, leasePath string, shutdownBudget time.Duration, factory func() servedBackend) error {
	// Both listeners must bind before assembly starts any device work.
	listener, err := listenUnix(httpAddr)
	if err != nil {
		return err
	}
	listeners := []*net.UnixListener{listener}
	if unixAddr != "" {
		local, err := listenUnix(unixAddr)
		if err != nil {
			_ = listener.Close()
			return err
		}
		listeners = append(listeners, local)
	}
	lease, err := service.AcquirePolicyExecutionLease(leasePath)
	if err != nil {
		for _, listener := range listeners {
			_ = listener.Close()
		}
		return err
	}
	if err := service.CheckPolicyTakeover(); err != nil {
		for _, listener := range listeners {
			_ = listener.Close()
		}
		return errors.Join(err, lease.Release())
	}
	if err := ctx.Err(); err != nil {
		for _, listener := range listeners {
			_ = listener.Close()
		}
		return errors.Join(err, lease.Release())
	}
	policyContext, stopPolicies := context.WithCancel(ctx)
	owner := &serveOwner{lease: lease, listeners: listeners, backend: factory(), stopPolicies: stopPolicies, startDone: make(chan struct{})}
	handlers := []http.Handler{owner.backend.http}
	if len(listeners) == 2 {
		handlers = append(handlers, owner.backend.local)
	}
	for index, handler := range handlers {
		gate := newRequestAdmission(handler)
		server := &http.Server{Handler: gate, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 32 * 1024}
		if index == 0 {
			server.ReadTimeout = 30 * time.Second
			server.SetKeepAlivesEnabled(false)
		}
		owner.http = append(owner.http, &ownedHTTP{server: server, gate: gate})
	}
	go func() {
		defer close(owner.startDone)
		owner.startErr = owner.backend.start(policyContext)
	}()
	select {
	case <-owner.startDone:
	case <-ctx.Done():
	}
	var runErr error
	if ctx.Err() == nil && owner.startErr == nil {
		events := make(chan error, 2)
		for index, entry := range owner.http {
			entry.done = make(chan struct{})
			go func(entry *ownedHTTP, listener net.Listener) {
				defer close(entry.done)
				events <- entry.server.Serve(listener)
			}(entry, listeners[index])
		}
		select {
		case <-ctx.Done():
		case runErr = <-events:
			if errors.Is(runErr, http.ErrServerClosed) {
				runErr = nil
			}
		}
	}
	// A single absolute deadline for every stage. A cancelled signal context
	// cannot cancel accepted requests' cleanup or extend the budget on repeats.
	drainCtx, cancel := context.WithTimeout(context.Background(), shutdownBudget)
	defer cancel()
	if err := owner.drain(drainCtx); err != nil {
		return &incompleteServeShutdown{owner: owner, cause: errors.Join(owner.startupResult(), runErr, err)}
	}
	return errors.Join(owner.startupResult(), runErr)
}

func (owner *serveOwner) startupResult() error {
	select {
	case <-owner.startDone:
		return owner.startErr
	default:
		return nil
	}
}
