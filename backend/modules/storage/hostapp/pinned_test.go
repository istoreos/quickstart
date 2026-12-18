package hostapp

import (
	"context"
	"errors"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestPinnedSourceWorker(t *testing.T) {
	if os.Getenv("QUICKSTART_M07_PIN_WORKER") != "1" {
		return
	}
	dir := os.Getenv("QUICKSTART_M07_PIN_DIR")
	source, e := os.Open(filepath.Join(dir, "source"))
	if e != nil {
		os.Exit(2)
	}
	lock, e := os.OpenFile(filepath.Join(dir, "lock"), os.O_RDWR, 0600)
	if e != nil {
		os.Exit(2)
	}
	if e = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); e != nil {
		os.Exit(2)
	}
	_, e = pinnedCommand(lease.WithLock(context.Background(), lock), source, "/bin/sh", "-c", `echo "$PPID" > "$1"; while [ ! -e "$2" ];do sleep 0.02;done`, "quickstart-owner-fixture", filepath.Join(dir, "supervisor"), filepath.Join(dir, "done"))
	if e != nil {
		os.Exit(3)
	}
	os.Exit(0)
}
func TestSourceAndHostLeaseSurviveWorkerDeathUntilOwnerReply(t *testing.T) {
	dir, e := os.MkdirTemp("/tmp", "quickstart-pin-lifetime-*")
	if e != nil {
		t.Fatal(e)
	}
	defer os.RemoveAll(dir)
	for _, f := range []string{"source", "lock"} {
		if e = os.WriteFile(filepath.Join(dir, f), []byte("source-pin-content"), 0600); e != nil {
			t.Fatal(e)
		}
	}
	worker := exec.Command(os.Args[0], "-test.run=^TestPinnedSourceWorker$")
	worker.Env = append(os.Environ(), "QUICKSTART_M07_PIN_WORKER=1", "QUICKSTART_M07_PIN_DIR="+dir)
	if e = worker.Start(); e != nil {
		t.Fatal(e)
	}
	defer worker.Process.Kill()
	defer os.WriteFile(filepath.Join(dir, "done"), nil, 0600)
	var pid string
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		raw, _ := os.ReadFile(filepath.Join(dir, "supervisor"))
		pid = strings.TrimSpace(string(raw))
		if pid != "" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if pid == "" {
		t.Fatal("no supervisor")
	}
	if e = worker.Process.Kill(); e != nil {
		t.Fatal(e)
	}
	_ = worker.Wait()
	raw, e := os.ReadFile("/proc/" + pid + "/fd/3")
	if e != nil || string(raw) != "source-pin-content" {
		t.Fatal("source descriptor lost", string(raw), e)
	}
	lock, e := os.OpenFile(filepath.Join(dir, "lock"), os.O_RDWR, 0600)
	if e != nil {
		t.Fatal(e)
	}
	defer lock.Close()
	if e = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); !errors.Is(e, syscall.EWOULDBLOCK) {
		t.Fatal("lease released before owner reply", e)
	}
	if e = os.WriteFile(filepath.Join(dir, "done"), nil, 0600); e != nil {
		t.Fatal(e)
	}
	deadline = time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		e = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if e == nil {
			syscall.Flock(int(lock.Fd()), syscall.LOCK_UN)
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("lease not released after completed owner reply")
}
