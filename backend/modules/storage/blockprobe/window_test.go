package blockprobe

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestIdleDrainsReadProbesAndBlocksNewOnesWithoutIgnoringProcesses(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	release, err := Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	entered, finish, done := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() {
		unlock, err := Idle(ctx)
		if err != nil {
			done <- err
			return
		}
		close(entered)
		<-finish
		unlock()
		done <- nil
	}()
	select {
	case <-entered:
		t.Fatal("idle overlapped a read probe")
	case <-time.After(10 * time.Millisecond):
	}
	release()
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	blocked, stop := context.WithTimeout(ctx, 10*time.Millisecond)
	defer stop()
	if unlock, err := Read(blocked); !errors.Is(err, context.DeadlineExceeded) {
		if unlock != nil {
			unlock()
		}
		t.Fatalf("new probe entered idle window: %v", err)
	}
	close(finish)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	unlock, err := Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	unlock()
}
