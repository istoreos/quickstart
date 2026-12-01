package main

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/istoreos/quickstart/backend/service"
)

type serveEvents struct {
	mu     sync.Mutex
	list   []string
	notify chan string
}

func newServeEvents() *serveEvents { return &serveEvents{notify: make(chan string, 64)} }
func (events *serveEvents) add(event string) {
	events.mu.Lock()
	events.list = append(events.list, event)
	events.mu.Unlock()
	select {
	case events.notify <- event:
	default:
	}
}
func (events *serveEvents) wait(t *testing.T, target string) {
	t.Helper()
	timer := time.NewTimer(2 * time.Second)
	defer timer.Stop()
	for {
		select {
		case event := <-events.notify:
			if event == target {
				return
			}
		case <-timer.C:
			t.Fatalf("missing lifecycle event %s", target)
		}
	}
}
func (events *serveEvents) snapshot() []string {
	events.mu.Lock()
	defer events.mu.Unlock()
	return slices.Clone(events.list)
}

func testServedBackend(events *serveEvents, handler http.Handler) servedBackend {
	return servedBackend{http: handler, local: handler,
		start:              func(context.Context) error { events.add("start"); return nil },
		closeProducers:     func() { events.add("close-producers") },
		waitProducers:      func(context.Context) error { events.add("join-producers"); return nil },
		flush:              func(context.Context) error { events.add("flush"); return nil },
		closeNotifications: func() { events.add("close-notifications") },
		waitNotifications:  func(context.Context) error { events.add("join-notifications"); return nil },
	}
}

type testServeRun struct {
	t                      *testing.T
	path, local, leasePath string
	cancel                 context.CancelFunc
	done                   chan error
	waited                 bool
	err                    error
}

func startTestServe(t *testing.T, budget time.Duration, factory func(*testServeRun) servedBackend) *testServeRun {
	t.Helper()
	dir := socketTestDir(t)
	ctx, cancel := context.WithCancel(context.Background())
	run := &testServeRun{t: t, path: filepath.Join(dir, "http.sock"), local: filepath.Join(dir, "local.sock"), leasePath: filepath.Join(dir, "policy.lock"), cancel: cancel, done: make(chan error, 1)}
	go func() {
		run.done <- runServedBackend(ctx, run.path, run.local, run.leasePath, budget, func() servedBackend { return factory(run) })
	}()
	t.Cleanup(func() {
		cancel()
		if !run.waited {
			run.wait()
		}
		var incomplete *incompleteServeShutdown
		if errors.As(run.err, &incomplete) {
			ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
			defer cancel()
			if err := incomplete.owner.drain(ctx); err != nil {
				t.Errorf("test owner retained work: %v", err)
			}
		}
	})
	return run
}
func (run *testServeRun) wait() error {
	run.t.Helper()
	if run.waited {
		return run.err
	}
	select {
	case run.err = <-run.done:
		run.waited = true
		return run.err
	case <-time.After(3 * time.Second):
		run.t.Fatal("serve owner did not report completion")
		return nil
	}
}
func (run *testServeRun) client(path string) *http.Client {
	transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", path)
	}}
	run.t.Cleanup(transport.CloseIdleConnections)
	return &http.Client{Transport: transport, Timeout: 2 * time.Second}
}
func assertLeaseBusy(t *testing.T, path string) {
	t.Helper()
	lease, err := service.AcquirePolicyExecutionLease(path)
	if lease != nil {
		_ = lease.Release()
	}
	if !errors.Is(err, service.ErrPolicyExecutorBusy) {
		t.Fatalf("lease released before actual work ended: %v", err)
	}
}
func assertLeaseReleased(t *testing.T, path string) {
	t.Helper()
	lease, err := service.AcquirePolicyExecutionLease(path)
	if err != nil {
		t.Fatalf("lease not released after joins: %v", err)
	}
	_ = lease.Release()
}

func TestServeOwnerDrainsCancelledRequestBeforeCheckpointAndRelease(t *testing.T) {
	events := newServeEvents()
	release := make(chan struct{})
	var once sync.Once
	finish := func() { once.Do(func() { close(release) }) }
	run := startTestServe(t, time.Second, func(run *testServeRun) servedBackend {
		backend := testServedBackend(events, http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
			events.add("request")
			<-release
			events.add("request-ended")
			writer.WriteHeader(204)
		}))
		backend.start = func(context.Context) error { assertLeaseBusy(t, run.leasePath); events.add("start"); return nil }
		return backend
	})
	t.Cleanup(finish)
	events.wait(t, "start")
	requestCtx, cancelRequest := context.WithCancel(context.Background())
	defer cancelRequest()
	request, err := http.NewRequestWithContext(requestCtx, http.MethodPost, "http://localhost/write", nil)
	if err != nil {
		t.Fatal(err)
	}
	requestDone := make(chan error, 1)
	go func() {
		response, err := run.client(run.path).Do(request)
		if response != nil {
			_ = response.Body.Close()
		}
		requestDone <- err
	}()
	events.wait(t, "request")
	cancelRequest()
	select {
	case err := <-requestDone:
		if err == nil {
			t.Fatal("request did not cancel")
		}
	case <-time.After(time.Second):
		t.Fatal("client cancellation blocked")
	}
	run.cancel()
	events.wait(t, "close-producers")
	assertLeaseBusy(t, run.leasePath)
	if slices.Contains(events.snapshot(), "flush") {
		t.Fatal("checkpoint raced an admitted handler")
	}
	finish()
	if err := run.wait(); err != nil {
		t.Fatal(err)
	}
	want := []string{"start", "request", "close-producers", "request-ended", "join-producers", "flush", "close-notifications", "join-notifications"}
	if got := events.snapshot(); !slices.Equal(got, want) {
		t.Fatalf("shutdown order: %v", got)
	}
	assertLeaseReleased(t, run.leasePath)
	for _, path := range []string{run.path, run.local} {
		if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("listener not cleaned: %s %v", path, err)
		}
	}
}

func TestServeOwnerFailedNotificationCheckpointRetainsLeaseAndRetries(t *testing.T) {
	events := newServeEvents()
	var fail bool = true // callbacks/changes are serialized by the completion channel.
	run := startTestServe(t, time.Second, func(_ *testServeRun) servedBackend {
		backend := testServedBackend(events, http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) { writer.WriteHeader(204) }))
		backend.waitNotifications = func(context.Context) error {
			events.add("join-notifications")
			if fail {
				return errors.New("injected notification checkpoint failure")
			}
			return nil
		}
		return backend
	})
	events.wait(t, "start")
	response, err := run.client(run.local).Get("http://localhost/read")
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	run.cancel()
	err = run.wait()
	var incomplete *incompleteServeShutdown
	if !errors.As(err, &incomplete) {
		t.Fatalf("false graceful success: %v", err)
	}
	runtime.GC()
	assertLeaseBusy(t, run.leasePath)
	fail = false
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := incomplete.owner.drain(ctx); err != nil {
		t.Fatal(err)
	}
	assertLeaseReleased(t, run.leasePath)
	if count := countEvent(events.snapshot(), "close-producers"); count != 1 {
		t.Fatalf("close repeated %d times", count)
	}
}

func countEvent(events []string, target string) int {
	count := 0
	for _, event := range events {
		if event == target {
			count++
		}
	}
	return count
}

func TestServeOwnerHijackedHandlerTimeoutJoinsProducersWithoutFlush(t *testing.T) {
	events := newServeEvents()
	release := make(chan struct{})
	var once sync.Once
	finish := func() { once.Do(func() { close(release) }) }
	run := startTestServe(t, 20*time.Millisecond, func(_ *testServeRun) servedBackend {
		return testServedBackend(events, http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
			connection, buffer, err := writer.(http.Hijacker).Hijack()
			if err != nil {
				t.Error(err)
				return
			}
			defer connection.Close()
			_, err = buffer.WriteString("HTTP/1.1 204 No Content\r\nContent-Length: 0\r\nConnection: close\r\n\r\n")
			if err != nil {
				t.Error(err)
				return
			}
			if err := buffer.Flush(); err != nil {
				t.Error(err)
				return
			}
			events.add("hijacked")
			<-release
			events.add("request-ended")
		}))
	})
	t.Cleanup(finish)
	events.wait(t, "start")
	response, err := run.client(run.local).Get("http://localhost/write")
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	events.wait(t, "hijacked")
	run.cancel()
	err = run.wait()
	var incomplete *incompleteServeShutdown
	if !errors.As(err, &incomplete) || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("hijacked work lost: %v", err)
	}
	assertLeaseBusy(t, run.leasePath)
	got := events.snapshot()
	if !slices.Contains(got, "join-producers") || slices.Contains(got, "flush") || slices.Contains(got, "close-notifications") {
		t.Fatalf("unsafe timeout cleanup order: %v", got)
	}
	finish()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := incomplete.owner.drain(ctx); err != nil {
		t.Fatal(err)
	}
	assertLeaseReleased(t, run.leasePath)
}

func TestServeOwnerStartupFailureRollsBackBeforeAdmission(t *testing.T) {
	events := newServeEvents()
	failure := errors.New("restore failed")
	run := startTestServe(t, time.Second, func(_ *testServeRun) servedBackend {
		backend := testServedBackend(events, http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("request admitted after startup failure") }))
		backend.start = func(context.Context) error { events.add("start"); return failure }
		return backend
	})
	if err := run.wait(); !errors.Is(err, failure) {
		t.Fatalf("lost startup failure: %v", err)
	}
	assertLeaseReleased(t, run.leasePath)
	want := []string{"start", "close-producers", "join-producers", "flush", "close-notifications", "join-notifications"}
	if got := events.snapshot(); !slices.Equal(got, want) {
		t.Fatalf("startup rollback: %v", got)
	}
	for _, path := range []string{run.path, run.local} {
		if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("startup left socket: %v", err)
		}
	}
}

func TestServeOwnerListenerAndLeaseFailureNeverConstructBackend(t *testing.T) {
	dir := socketTestDir(t)
	path, local, leasePath := filepath.Join(dir, "http.sock"), filepath.Join(dir, "local.sock"), filepath.Join(dir, "policy.lock")
	factory := func() servedBackend { t.Fatal("constructed before listener/lease readiness"); return servedBackend{} }
	if err := os.WriteFile(local, []byte("preserve"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := runServedBackend(context.Background(), path, local, leasePath, time.Second, factory); err == nil {
		t.Fatal("ignored second listener failure")
	}
	if _, err := os.Lstat(leasePath); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("acquired lease before listeners bound")
	}
	lease, err := service.AcquirePolicyExecutionLease(leasePath)
	if err != nil {
		t.Fatal(err)
	}
	defer lease.Release()
	if err := runServedBackend(context.Background(), path, "", leasePath, time.Second, factory); !errors.Is(err, service.ErrPolicyExecutorBusy) {
		t.Fatalf("ignored busy executor: %v", err)
	}
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("failed startup left socket")
	}
	raw, err := os.ReadFile(local)
	if err != nil || string(raw) != "preserve" {
		t.Fatal("changed unrelated local path")
	}
}

func TestRequestAdmissionCloseRejectsWithoutCallingHandler(t *testing.T) {
	gate := newRequestAdmission(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Fatal("closed handler invoked") }))
	gate.close()
	gate.close()
	server := &http.Server{Handler: gate}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()
	defer func() { _ = server.Close(); <-done }()
	response, err := http.Get("http://" + listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	_, _ = io.Copy(io.Discard, response.Body)
	if response.StatusCode != 503 || !response.Close {
		t.Fatalf("closed admission: %#v", response)
	}
	if err := waitEnded(context.Background(), gate.done); err != nil {
		t.Fatal(err)
	}
}

func TestServeOwnerSignalDuringStartupRetainsRestoreAndLease(t *testing.T) {
	events := newServeEvents()
	release := make(chan struct{})
	var once sync.Once
	finish := func() { once.Do(func() { close(release) }) }
	run := startTestServe(t, 20*time.Millisecond, func(_ *testServeRun) servedBackend {
		backend := testServedBackend(events, http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("admitted before restore ended") }))
		backend.start = func(context.Context) error {
			events.add("restore-started")
			<-release
			events.add("restore-ended")
			return nil
		}
		return backend
	})
	t.Cleanup(finish)
	events.wait(t, "restore-started")
	run.cancel()
	err := run.wait()
	var incomplete *incompleteServeShutdown
	if !errors.As(err, &incomplete) || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("startup escaped the one exit deadline: %v", err)
	}
	assertLeaseBusy(t, run.leasePath)
	got := events.snapshot()
	if !slices.Contains(got, "join-producers") || slices.Contains(got, "flush") {
		t.Fatalf("flushed while restore was running: %v", got)
	}
	finish()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := incomplete.owner.drain(ctx); err != nil {
		t.Fatal(err)
	}
	assertLeaseReleased(t, run.leasePath)
}

func TestServeOwnerTransfersFenceToProcessExitOwner(t *testing.T) {
	events := newServeEvents()
	var processLease *service.PolicyExecutionLease
	run := startTestServe(t, time.Second, func(_ *testServeRun) servedBackend {
		backend := testServedBackend(events, http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) { writer.WriteHeader(204) }))
		backend.retireLease = func(lease *service.PolicyExecutionLease) error {
			events.add("retire-fence")
			processLease = lease
			return nil
		}
		return backend
	})
	events.wait(t, "start")
	run.cancel()
	if err := run.wait(); err != nil {
		t.Fatal(err)
	}
	if processLease == nil {
		t.Fatal("lost process-exit fence owner")
	}
	defer processLease.Release()
	runtime.GC()
	assertLeaseBusy(t, run.leasePath)
	got := events.snapshot()
	if got[len(got)-1] != "retire-fence" || !slices.Contains(got, "join-notifications") {
		t.Fatalf("fence retired before checkpoints: %v", got)
	}
	if err := processLease.Release(); err != nil {
		t.Fatal(err)
	}
	assertLeaseReleased(t, run.leasePath)
}
