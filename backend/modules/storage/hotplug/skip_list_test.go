package hotplug

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestSkipListPublishesExactNamesAndOnlyOwnerClears(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "skip.list")
	token, err := publishSkipList(path, "sdd", []string{"sdd", "sdd1", "nvme0n1p2"})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil || !strings.HasSuffix(string(raw), "\nsdd\nsdd1\nnvme0n1p2\n") {
		t.Fatal("published scope changed", string(raw), err)
	}
	if err = clearSkipList(path, "another-owner"); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(path); err != nil {
		t.Fatal("another task removed the scope", err)
	}
	if err = clearSkipList(path, token); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("owned scope was not removed", err)
	}
	if _, err = publishSkipList(path, "sdd", []string{"sdd", "sdd"}); err == nil {
		t.Fatal("duplicate device names accepted")
	}
}

func TestRestartKeepsListWhileInheritedEditorLockLives(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	list, lock := filepath.Join(dir, "skip.list"), filepath.Join(dir, "editor.lock")
	if _, err := publishSkipList(list, "sdd1", []string{"sdd1"}); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(lock, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err = unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	done := make(chan struct{})
	go func() {
		reconcileSkipListWithSettle(ctx, list, lock, func(context.Context, string) error { return nil })
		close(done)
	}()
	select {
	case <-done:
		t.Fatal("startup cleared a live writer's scope")
	case <-time.After(30 * time.Millisecond):
	}
	if err = unix.Flock(int(f.Fd()), unix.LOCK_UN); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("stale scope was not cleared after writer exit")
	}
	if _, err = os.Stat(list); !os.IsNotExist(err) {
		t.Fatal("stale scope remains", err)
	}
}
