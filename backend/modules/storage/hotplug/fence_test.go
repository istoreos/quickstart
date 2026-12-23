package hotplug

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestFenceWaitsForMatchingAcknowledgmentBeforeClearingScope(t *testing.T) {
	root := t.TempDir()
	if err := os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	list, request, ack := filepath.Join(root, "skip"), filepath.Join(root, "request"), filepath.Join(root, "ack")
	sysroot := filepath.Join(root, "sys")
	event := filepath.Join(sysroot, "class/block/sdd/uevent")
	if err := os.MkdirAll(filepath.Dir(event), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(sysroot, "kernel"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(event, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sysroot, "kernel/uevent_seqnum"), []byte("123\n"), 0600); err != nil {
		t.Fatal(err)
	}
	token, err := publishSkipList(list, "sdd", []string{"sdd1", "sdd"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	go func() {
		for ctx.Err() == nil {
			data, readErr := os.ReadFile(request)
			if readErr == nil && string(data) == "sdd 123 "+token+"\n" {
				_ = os.WriteFile(ack, []byte("wrong\n"), 0600)
				time.Sleep(60 * time.Millisecond)
				_ = os.WriteFile(ack, []byte(token+"\n"), 0600)
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
	}()
	start := time.Now()
	if err := settleSkipList(ctx, list, request, ack, sysroot, token); err != nil {
		t.Fatal(err)
	}
	if time.Since(start) < 50*time.Millisecond {
		t.Fatal("accepted an unrelated acknowledgment")
	}
	raw, err := os.ReadFile(event)
	if err != nil || strings.TrimSpace(string(raw)) != "change" {
		t.Fatal("change event was not requested", string(raw), err)
	}
	if _, err := os.Stat(list); err != nil {
		t.Fatal("scope removed before caller cleared it", err)
	}
	if err := clearSkipList(list, token); err != nil {
		t.Fatal(err)
	}
}
