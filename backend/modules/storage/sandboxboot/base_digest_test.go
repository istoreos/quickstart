package sandboxboot

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"golang.org/x/sys/unix"
)

type baseMutationContext struct {
	context.Context
	once         sync.Once
	first, later string
}

func (c *baseMutationContext) Err() error {
	fds, _ := os.ReadDir("/proc/self/fd")
	for _, fd := range fds {
		target, _ := os.Readlink("/proc/self/fd/" + fd.Name())
		if target == c.later {
			c.once.Do(func() { _ = os.WriteFile(c.first, []byte("modified after it was sampled"), 0600) })
		}
	}
	return c.Context.Err()
}

func TestBaseIdentityRejectsEarlierLeafChangedDuringLaterLeaf(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	if err := os.WriteFile(a, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(b, []byte("later leaf"), 0600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	ctx := &baseMutationContext{Context: context.Background(), first: a, later: b}
	if _, err = digestBaseTree(ctx, f, baseTreeLimits{objects: 65536, bytes: 4 << 30, depth: 64}); err == nil {
		t.Fatal("a previously sampled file changed without invalidating the base proof")
	}
}

func sampleBaseTree(t *testing.T, path string) (string, error) {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sample, err := digestBaseTree(context.Background(), f, baseTreeLimits{objects: 65536, bytes: 4 << 30, depth: 64})
	return sample.digest, err
}

func TestBaseContentIdentityExcludesOnlyExternalControlAndReadTimestamps(t *testing.T) {
	dir := t.TempDir()
	for _, p := range []string{"etc/config", "etc/quickstart/storage", "etc/quickstart/sandbox"} {
		if err := os.MkdirAll(filepath.Join(dir, p), 0755); err != nil {
			t.Fatal(err)
		}
	}
	config := filepath.Join(dir, "etc/config/network")
	if err := os.WriteFile(config, []byte("original configuration"), 0600); err != nil {
		t.Fatal(err)
	}
	before, err := sampleBaseTree(t, dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"etc/quickstart/storage/task.json", "etc/quickstart/sandbox/root.json"} {
		if err := os.WriteFile(filepath.Join(dir, p), []byte("changed control"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.ReadFile(config); err != nil {
		t.Fatal(err)
	}
	after, err := sampleBaseTree(t, dir)
	if err != nil || before != after {
		t.Fatal("control/read activity changed base identity", err)
	}
	if err = os.WriteFile(config, []byte("new configuration"), 0600); err != nil {
		t.Fatal(err)
	}
	changed, err := sampleBaseTree(t, dir)
	if err != nil || changed == before {
		t.Fatal("real base content change was missed", err)
	}
}

func TestBaseIdentityIncludesPermissionsLinksAndOverlayAttributes(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	if err := os.WriteFile(a, []byte("same bytes"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(a, b); err != nil {
		t.Fatal(err)
	}
	before, err := sampleBaseTree(t, dir)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(a, 0640); err != nil {
		t.Fatal(err)
	}
	mode, err := sampleBaseTree(t, dir)
	if err != nil || mode == before {
		t.Fatal("mode change missed", err)
	}
	if err = unix.Setxattr(a, "user.overlay-test", []byte("opaque"), 0); err != nil {
		t.Fatal(err)
	}
	xattr, err := sampleBaseTree(t, dir)
	if err != nil || xattr == mode {
		t.Fatal("xattr change missed", err)
	}
	if err = os.Remove(b); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(b, []byte("same bytes"), 0640); err != nil {
		t.Fatal(err)
	}
	if err = unix.Setxattr(b, "user.overlay-test", []byte("opaque"), 0); err != nil {
		t.Fatal(err)
	}
	separate, err := sampleBaseTree(t, dir)
	if err != nil || separate == xattr {
		t.Fatal("hardlink topology change missed", err)
	}
}

func TestBaseIdentityNeverFollowsLinksOrReadsSpecialDevices(t *testing.T) {
	dir, external := t.TempDir(), t.TempDir()
	outside := filepath.Join(external, "private")
	if err := os.WriteFile(outside, []byte("outside data"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(external, filepath.Join(dir, "outside")); err != nil {
		t.Fatal(err)
	}
	if err := unix.Mkfifo(filepath.Join(dir, "fifo"), 0600); err != nil {
		t.Fatal(err)
	}
	before, err := sampleBaseTree(t, dir)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(outside, []byte("outside changed"), 0600); err != nil {
		t.Fatal(err)
	}
	after, err := sampleBaseTree(t, dir)
	if err != nil || after != before {
		t.Fatal("followed an external symlink", err)
	}
}

func TestBaseIdentityRejectsUnboundedOrCancelledWalks(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "data"), make([]byte, 32), 0600); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"bytes", "objects", "depth", "cancel"} {
		t.Run(mode, func(t *testing.T) {
			f, err := os.Open(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			limits := baseTreeLimits{objects: 65536, bytes: 4 << 30, depth: 64}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			switch mode {
			case "bytes":
				limits.bytes = 16
			case "objects":
				limits.objects = 1
			case "depth":
				limits.depth = 0
			case "cancel":
				cancel()
			}
			if _, err = digestBaseTree(ctx, f, limits); err == nil {
				t.Fatal("unverified walk produced an identity")
			}
		})
	}
}
