package lease

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestChildRetainsHostLockAfterWorkerDies(t *testing.T) {
	if dir := os.Getenv("STORAGE_LEASE_CHILD_DIR"); dir != "" {
		file, err := os.OpenFile(filepath.Join(dir, "writer.lock"), os.O_CREATE|os.O_RDWR, 0600)
		if err != nil {
			os.Exit(1)
		}
		if syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
			os.Exit(2)
		}
		cmd := exec.Command("sh", "-c", "sleep 1; printf completed > "+filepath.Join(dir, "effect"))
		Attach(WithLock(context.Background(), file), cmd)
		if cmd.Start() != nil {
			os.Exit(3)
		}
		os.Exit(74)
	}
	dir := t.TempDir()
	cmd := exec.Command(os.Args[0], "-test.run=^TestChildRetainsHostLockAfterWorkerDies$")
	cmd.Env = append(os.Environ(), "STORAGE_LEASE_CHILD_DIR="+dir)
	if err := cmd.Run(); err == nil {
		t.Fatal("worker did not exit")
	}
	file, err := os.OpenFile(filepath.Join(dir, "writer.lock"), os.O_RDWR, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err = syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err == nil {
		t.Fatal("orphan command lost lock")
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if err = syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err == nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err != nil {
		t.Fatal("lock was not released when child completed", err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "effect"))
	if err != nil || string(raw) != "completed" {
		t.Fatal("child effect not verified", err)
	}
}
