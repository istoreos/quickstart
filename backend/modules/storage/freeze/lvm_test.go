package freeze

import (
	"context"
	"errors"
	"os/exec"
	"testing"
	"time"
)

func TestSnapshotCommandAlwaysWaitsThenCleansUp(t *testing.T) {
	for _, mode := range []string{"success", "failure", "timeout", "start-failure"} {
		t.Run(mode, func(t *testing.T) {
			deadline := 3 * time.Second
			if mode == "timeout" {
				deadline = 30 * time.Millisecond
			}
			ctx, cancel := context.WithTimeout(context.Background(), deadline)
			defer cancel()
			args := []string{"-c", "exit 0"}
			if mode == "failure" {
				args[1] = "exit 9"
			}
			if mode == "timeout" {
				args[1] = "sleep 5 & wait"
			}
			cmd := exec.CommandContext(ctx, "/bin/sh", args...)
			if mode == "start-failure" {
				cmd.Path = "/not-an-installed-command"
			}
			cleaned := false
			started := time.Now()
			err := superviseCommand(ctx, cmd, func() error {
				cleaned = true
				if cmd.Process != nil && cmd.ProcessState == nil {
					t.Error("cleanup preceded child wait")
				}
				return nil
			})
			if !cleaned || mode == "success" && err != nil || mode != "success" && err == nil {
				t.Fatal(cleaned, err)
			}
			if mode == "timeout" && (!errors.Is(err, context.DeadlineExceeded) || time.Since(started) > time.Second) {
				t.Fatal("late child outlived snapshot deadline", time.Since(started), err)
			}
		})
	}
}
func TestSnapshotCommandDoesNotSuppressCleanupFailure(t *testing.T) {
	sentinel := errors.New("origin resume unconfirmed")
	if e := superviseCommand(context.Background(), exec.CommandContext(context.Background(), "/bin/sh", "-c", "exit 0"), func() error { return sentinel }); !errors.Is(e, sentinel) {
		t.Fatal(e)
	}
}
