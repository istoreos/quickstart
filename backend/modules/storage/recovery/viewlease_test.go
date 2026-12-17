package recovery

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/lease"
)

type fixtureViews struct {
	prepare func(context.Context, string, *ViewRecord, func() error) error
	cleanup func(context.Context) error
	cleaned int
}

func (d *fixtureViews) Guard(context.Context) error { return nil }
func (d *fixtureViews) Prepare(ctx context.Context, path string, r *ViewRecord, save func() error) error {
	if d.prepare != nil {
		return d.prepare(ctx, path, r, save)
	}
	return os.WriteFile(filepath.Join(path, "file"), []byte("immutable point data"), 0600)
}
func (d *fixtureViews) Cleanup(ctx context.Context, _ string, _ ViewRecord) error {
	d.cleaned++
	if d.cleanup != nil {
		return d.cleanup(ctx)
	}
	return nil
}

func TestFailedPrepareCleanupKeepsHostLeaseAndCleanupJournal(t *testing.T) {
	lock, err := os.CreateTemp(t.TempDir(), "host-lease")
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	ctx, cancel := context.WithCancel(lease.WithLock(context.Background(), lock))
	defer cancel()
	journaled := false
	ctx = lease.WithObserver(ctx, func(string, func() error) error { return errors.New("ordinary operation already failed") })
	ctx = lease.WithCleanupObserver(ctx, func(_ string, run func() error) error { journaled = true; return run() })
	driver := &fixtureViews{prepare: func(context.Context, string, *ViewRecord, func() error) error {
		cancel()
		return errors.New("prepare failed")
	}, cleanup: func(ctx context.Context) error {
		if !lease.Held(ctx) || ctx.Err() != nil {
			return errors.New("cleanup lost host lease or retained cancelled context")
		}
		return lease.Run(ctx, "release exact view", func() error { return nil })
	}}
	manager := fixtureManager(t, driver)
	_, err = manager.Acquire(ctx, Source{ID: "source", Owner: "lighthost"}, Point{ID: "point", Owner: "lighthost", SourceID: "source", State: "available"})
	if err == nil || driver.cleaned != 1 || !journaled {
		t.Fatal(err, driver.cleaned, journaled)
	}
}
func fixtureManager(t *testing.T, d *fixtureViews) *Views {
	t.Helper()
	root, e := os.MkdirTemp("/tmp", "quickstart-view-test-*")
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { os.RemoveAll(root) })
	return &Views{Root: root, Driver: d, TTL: time.Millisecond}
}
func acquireFixture(t *testing.T, m *Views) *ViewLease {
	t.Helper()
	v, e := m.Acquire(context.Background(), Source{ID: "source", Owner: "lighthost"}, Point{ID: "point", Owner: "lighthost", SourceID: "source", State: "available"})
	if e != nil {
		t.Fatal(e)
	}
	return v
}
func TestExpiredActiveViewIsNeverCollected(t *testing.T) {
	d := &fixtureViews{}
	m := fixtureManager(t, d)
	v := acquireFixture(t, m)
	defer v.Close(context.Background())
	removed, e := m.Collect(context.Background(), time.Now().Add(time.Hour))
	if e != nil || len(removed) != 0 || d.cleaned != 0 {
		t.Fatal(removed, e, d.cleaned)
	}
	if e = v.Renew(context.Background()); e != nil {
		t.Fatal(e)
	}
	if e = v.Close(context.Background()); e != nil {
		t.Fatal(e)
	}
	if _, e = os.Stat(v.Path); !os.IsNotExist(e) {
		t.Fatal("view payload retained", e)
	}
	if e = v.Close(context.Background()); e != nil || d.cleaned != 1 {
		t.Fatal("release was not idempotent", e, d.cleaned)
	}
}
func TestReaderChildKeepsLeaseAfterWorkerCrash(t *testing.T) {
	d := &fixtureViews{}
	m := fixtureManager(t, d)
	v := acquireFixture(t, m)
	cmd := exec.Command("/bin/sh", "-c", "read quickstart_line")
	stdin, e := cmd.StdinPipe()
	if e != nil {
		t.Fatal(e)
	}
	if e = v.Attach(cmd); e != nil {
		t.Fatal(e)
	}
	if e = cmd.Start(); e != nil {
		t.Fatal(e)
	}
	defer func() { stdin.Close(); cmd.Process.Kill(); cmd.Wait() }()
	// Losing the worker's only descriptor simulates its abrupt exit; there is
	// no deferred cleanup on this path. The child's inherited lease survives.
	v.file.Close()
	v.file = nil
	removed, e := m.Collect(context.Background(), time.Now().Add(time.Hour))
	if e != nil || len(removed) != 0 {
		t.Fatal("active child view was reclaimed", removed, e)
	}
	stdin.Write([]byte("finish\n"))
	stdin.Close()
	if e = cmd.Wait(); e != nil {
		t.Fatal(e)
	}
	removed, e = m.Collect(context.Background(), time.Now().Add(time.Hour))
	if e != nil || len(removed) != 1 || removed[0] != v.Record.ID {
		t.Fatal("orphan not reclaimed", removed, e)
	}
}
func TestPrepareFailureAndCancellationReleaseView(t *testing.T) {
	for _, cancelled := range []bool{false, true} {
		t.Run(map[bool]string{false: "failure", true: "cancellation"}[cancelled], func(t *testing.T) {
			d := &fixtureViews{prepare: func(ctx context.Context, path string, r *ViewRecord, save func() error) error {
				if e := os.WriteFile(filepath.Join(path, "partial"), []byte("not a ready view"), 0600); e != nil {
					return e
				}
				if cancelled {
					return ctx.Err()
				}
				return errors.New("export failed")
			}}
			m := fixtureManager(t, d)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if cancelled {
				cancel()
			}
			v, e := m.Acquire(ctx, Source{ID: "source", Owner: "lighthost"}, Point{ID: "point", Owner: "lighthost", SourceID: "source", State: "available"})
			if e == nil || v != nil || d.cleaned != 1 {
				t.Fatal(v, e, d.cleaned)
			}
			entries, e := os.ReadDir(m.Root)
			if e != nil {
				t.Fatal(e)
			}
			for _, entry := range entries {
				if entry.IsDir() || filepath.Ext(entry.Name()) == ".json" {
					t.Fatal("partial view retained", entry.Name())
				}
			}
		})
	}
}
func TestRebootCollectsOrphanEvenBeforeOldWallClockExpiry(t *testing.T) {
	d := &fixtureViews{}
	m := fixtureManager(t, d)
	v := acquireFixture(t, m)
	v.Record.BootID = "previous-boot"
	v.Record.ExpiresAt = time.Now().Add(time.Hour)
	if e := v.save(); e != nil {
		t.Fatal(e)
	}
	v.file.Close()
	v.file = nil
	removed, e := m.Collect(context.Background(), time.Now())
	if e != nil || len(removed) != 1 {
		t.Fatal(removed, e)
	}
}
func TestCorruptLeaseAndUnknownDirectoryArePreserved(t *testing.T) {
	d := &fixtureViews{}
	m := fixtureManager(t, d)
	v := acquireFixture(t, m)
	v.file.Close()
	v.file = nil
	if e := os.WriteFile(m.store(v.Record.ID).Path, []byte(`{"version":99}`), 0600); e != nil {
		t.Fatal(e)
	}
	if e := os.Mkdir(filepath.Join(m.Root, "user-directory"), 0700); e != nil {
		t.Fatal(e)
	}
	_, e := m.Collect(context.Background(), time.Now().Add(time.Hour))
	if e == nil || d.cleaned != 0 {
		t.Fatal("untrusted record was deleted", e, d.cleaned)
	}
	if _, e = os.Stat(v.Path); e != nil {
		t.Fatal(e)
	}
}
