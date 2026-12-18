package ext4

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/blockprobe"
	"golang.org/x/sys/unix"
)

func probeCommandFixture(t *testing.T, body string) (string, string) {
	t.Helper()
	dir := t.TempDir()
	started := filepath.Join(dir, "started")
	t.Setenv("QUICKSTART_PROBE_TEST_STARTED", started)
	t.Setenv("QUICKSTART_PROBE_TEST_FIFO", filepath.Join(dir, "finish"))
	if err := os.WriteFile(filepath.Join(dir, "parted"), []byte("#!/bin/sh\n: > \"$QUICKSTART_PROBE_TEST_STARTED\"\n"+body), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	return started, filepath.Join(dir, "finish")
}

// Exercise the actual command seam, not CheckIdle: a reader may arrive after
// that check. An active read must drain before any child can change the table.
func TestBlockCommandCannotStartAcrossExistingReadProbe(t *testing.T) {
	started, _ := probeCommandFixture(t, "exit 0\n")
	release, err := blockprobe.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	err = (System{}).command(ctx, "delete", "parted", nil, nil, "")
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("writer crossed active probe: %v", err)
	}
	if _, err := os.Stat(started); !os.IsNotExist(err) {
		t.Fatalf("child started while reader held its descriptor: %v", err)
	}
}

func TestBlockCommandExcludesNewReadUntilChildExits(t *testing.T) {
	started, fifo := probeCommandFixture(t, "IFS= read -r done < \"$QUICKSTART_PROBE_TEST_FIFO\"\nexit 0\n")
	if err := unix.Mkfifo(fifo, 0600); err != nil {
		t.Fatal(err)
	}
	fd, err := unix.Open(fifo, unix.O_RDWR|unix.O_NONBLOCK, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(fd)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- (System{}).command(ctx, "delete", "parted", nil, nil, "") }()
	for {
		if _, err := os.Stat(started); err == nil {
			break
		}
		select {
		case err := <-done:
			t.Fatalf("child ended early: %v", err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(time.Millisecond):
		}
	}
	readCtx, stop := context.WithTimeout(context.Background(), 50*time.Millisecond)
	release, readErr := blockprobe.Read(readCtx)
	stop()
	if release != nil {
		release()
	}
	_, _ = unix.Write(fd, []byte("done\n"))
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if !errors.Is(readErr, context.DeadlineExceeded) {
		t.Fatalf("reader entered while block writer child was alive: %v", readErr)
	}
	readCtx, stop = context.WithTimeout(context.Background(), time.Second)
	defer stop()
	release, err = blockprobe.Read(readCtx)
	if err != nil {
		t.Fatalf("writer leaked read barrier after exit: %v", err)
	}
	release()
}

func TestFailedBlockCommandReleasesReadBarrier(t *testing.T) {
	probeCommandFixture(t, "exit 1\n")
	if err := (System{}).command(context.Background(), "delete", "parted", nil, nil, ""); err == nil {
		t.Fatal("failed child accepted")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	release, err := blockprobe.Read(ctx)
	if err != nil {
		t.Fatalf("failed child leaked read barrier: %v", err)
	}
	release()
}

func TestCanceledBlockCommandReleasesReadBarrier(t *testing.T) {
	started, fifo := probeCommandFixture(t, "IFS= read -r done < \"$QUICKSTART_PROBE_TEST_FIFO\"\n")
	if err := unix.Mkfifo(fifo, 0600); err != nil {
		t.Fatal(err)
	}
	fd, err := unix.Open(fifo, unix.O_RDWR|unix.O_NONBLOCK, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(fd)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- (System{}).command(ctx, "delete", "parted", nil, nil, "") }()
	deadline := time.Now().Add(time.Second)
	for {
		if _, err := os.Stat(started); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("child did not start")
		}
		time.Sleep(time.Millisecond)
	}
	cancel()
	if err := <-done; err == nil {
		t.Fatal("canceled child accepted")
	}
	readCtx, stop := context.WithTimeout(context.Background(), time.Second)
	defer stop()
	release, err := blockprobe.Read(readCtx)
	if err != nil {
		t.Fatalf("canceled writer leaked read barrier: %v", err)
	}
	release()
}
