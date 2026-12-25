package freeze

import (
	"context"
	"errors"
	"os/exec"
	"sync"
	"testing"
	"time"
)

type resumeBlockedOutput struct {
	started, resumed chan struct{}
	once             sync.Once
}

func (w *resumeBlockedOutput) Write(p []byte) (int, error) {
	w.once.Do(func() { close(w.started) })
	<-w.resumed
	return len(p), nil
}

// Exercise the actual exec.Cmd wait path with completion blocked until resume,
// rather than claiming a userspace sleep reproduces uninterruptible kernel I/O.
func TestRootCommandCanResumeWhenWaitNeedsCleanupToFinish(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	w := &resumeBlockedOutput{started: make(chan struct{}), resumed: make(chan struct{})}
	var once sync.Once
	release := func() { once.Do(func() { close(w.resumed) }) }
	safety := time.AfterFunc(2*time.Second, func() { cancel(); release() })
	defer safety.Stop()
	defer release()
	cmd := exec.CommandContext(ctx, "/bin/sh", "-c", "printf x; sleep 30 & wait")
	cmd.Stdout = w
	go func() {
		select {
		case <-w.started:
			cancel()
		case <-ctx.Done():
		}
	}()
	start := time.Now()
	calls := 0
	err := superviseRootCommand(ctx, cmd, func() error { calls++; release(); return nil })
	if !errors.Is(err, context.Canceled) || calls != 2 || time.Since(start) > time.Second {
		t.Fatal("wait depended on cleanup but supervisor waited first", calls, time.Since(start), err)
	}
}

// An origin frozen by the child can prevent the child from finishing its own
// root-backed I/O. A root guard must issue SIGKILL then resume before Wait,
// followed by another resume after reaping any in-flight suspend operation.
func TestRootCommandTimeoutResumesBeforeAndAfterWait(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/bin/sh", "-c", "sleep 30 & wait")
	calls := 0
	sentinel := errors.New("resume did not confirm")
	err := superviseRootCommand(ctx, cmd, func() error {
		calls++
		if cmd.Process == nil {
			t.Error("timeout cleanup before child start")
		}
		return sentinel
	})
	if calls != 2 || cmd.ProcessState == nil {
		t.Fatalf("need cancellation and post-wait resume, then a reaped process: %d (%v)", calls, err)
	}
	if !errors.Is(err, context.DeadlineExceeded) || !errors.Is(err, sentinel) {
		t.Fatal("timeout or cleanup failure was lost", err)
	}
}

func TestRootCommandNormalAndStartFailureAlwaysCheckFinalMapping(t *testing.T) {
	for _, mode := range []string{"success", "failure", "start-failure"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, "/bin/sh", "-c", "exit 0")
			if mode == "failure" {
				cmd.Args[2] = "exit 9"
			}
			if mode == "start-failure" {
				cmd.Path = "/not-an-installed-command"
			}
			calls := 0
			err := superviseRootCommand(ctx, cmd, func() error {
				calls++
				if cmd.Process != nil && cmd.ProcessState == nil {
					t.Error("normal cleanup before wait")
				}
				return nil
			})
			if calls != 1 || (err == nil) != (mode == "success") {
				t.Fatal(calls, err)
			}
		})
	}
}
