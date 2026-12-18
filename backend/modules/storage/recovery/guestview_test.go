package recovery

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"golang.org/x/sys/unix"
)

func TestGuestScopeKeepsContainerRootBackupSemantics(t *testing.T) {
	count := 2
	container := Source{Owner: "lighthost", Kind: "system_container"}
	point := Point{Scope: "legacy_root_config", ManagedDiskCount: &count}
	if !imagePointScope(container, point) {
		t.Fatal("container root backup must retain its declared external-volume exclusions")
	}
	container.Kind = "virtual_machine"
	if imagePointScope(container, point) {
		t.Fatal("multi-disk VM incorrectly accepted")
	}
	count = 0
	point.Scope = "complete_collection"
	if !imagePointScope(container, point) {
		t.Fatal("single-root owner collection not accepted")
	}
	point.ManagedDiskCount = nil
	if imagePointScope(container, point) {
		t.Fatal("unknown collection count treated as zero")
	}
}

func TestPrivateVMCopyRequiresExactOwnershipAndStoppedState(t *testing.T) {
	id := strings.Repeat("a", 32)
	source := "00000000-0000-7000-8000-000000000001"
	point := "00000000-0000-7000-8000-000000000002"
	r := ViewRecord{ID: id, Source: Source{Owner: "lighthost", Kind: "virtual_machine", ID: source}, Point: Point{Owner: "lighthost", SourceID: source, ID: point, Scope: "legacy_root_config"}, TemporaryInstance: "qv-" + id}
	base := guestCopy{Name: r.TemporaryInstance, Type: "virtual-machine", Status: "Stopped", Config: map[string]string{"user.quickstart.view": id, "user.quickstart.source": source, "user.quickstart.point": point, "boot.autostart": "false"}}
	if err := validGuestCopy(base, r); err != nil {
		t.Fatal(err)
	}
	for _, mutate := range []func(*guestCopy){func(c *guestCopy) { c.Name = "lh-" + strings.ReplaceAll(source, "-", "") }, func(c *guestCopy) { c.Status = "Running" }, func(c *guestCopy) { c.Config["boot.autostart"] = "true" }, func(c *guestCopy) { c.Config["user.quickstart.point"] = "foreign" }, func(c *guestCopy) { c.Config["user.quickstart.source"] = "foreign" }, func(c *guestCopy) { c.Config["user.lighthost.environment_id"] = source }} {
		actual := base
		actual.Config = map[string]string{}
		for k, v := range base.Config {
			actual.Config[k] = v
		}
		mutate(&actual)
		if err := validGuestCopy(actual, r); err == nil {
			t.Fatal("unowned or running copy accepted", actual)
		}
	}
}

func TestGuestConversionDeadlineReapsDescendantsAndReleasesInheritedLease(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "qemu-img")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nsleep 30 &\nwait\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	lock, err := os.OpenFile(filepath.Join(dir, "host.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		t.Fatal(err)
	}
	if err = unix.Flock(int(lock.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	source, err := os.CreateTemp(dir, "source")
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()
	destination, err := os.CreateTemp(dir, "destination")
	if err != nil {
		t.Fatal(err)
	}
	defer destination.Close()
	ctx, cancel := context.WithTimeout(lease.WithLock(context.Background(), lock), 100*time.Millisecond)
	defer cancel()
	started := time.Now()
	err = convertGuestCopy(ctx, source, destination)
	lock.Close()
	if !errors.Is(err, context.DeadlineExceeded) || time.Since(started) > time.Second {
		t.Fatal("conversion deadline not bounded", err)
	}
	probe, err := os.OpenFile(filepath.Join(dir, "host.lock"), os.O_RDWR, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer probe.Close()
	if err = unix.Flock(int(probe.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		t.Fatal("conversion child retained host lease after timeout", err)
	}
}
