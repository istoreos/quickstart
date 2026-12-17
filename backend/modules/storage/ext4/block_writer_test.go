package ext4

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
)

func TestBlockWriterRejectsRegularAndSymlinkSourcesWithoutChangingFiles(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data")
	if err := os.WriteFile(path, []byte("preserved user data"), 0600); err != nil {
		t.Fatal(err)
	}
	alias := path + "-alias"
	if err := os.Symlink(path, alias); err != nil {
		t.Fatal(err)
	}
	for _, source := range []string{path, alias} {
		err := (System{}).RunBlock(context.Background(), "format", "mkfs.ext4", BlockIntent{Source: inventory.Resource{CurrentPath: source, Details: map[string]string{"majorMinor": "0:0"}}}, "-F", source)
		if err == nil {
			t.Fatal("non-block source accepted")
		}
	}
	raw, err := os.ReadFile(path)
	if err != nil || string(raw) != "preserved user data" {
		t.Fatal(string(raw), err)
	}
	if err := (System{}).Run(context.Background(), "format", "mkfs.ext4", "-F", path); err == nil {
		t.Fatal("unbound block command accepted")
	}
}
func TestChildUsesPinnedSourceAfterPathReplacementAlongsideTaskLease(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "source")
	out := filepath.Join(dir, "copied")
	if err := os.WriteFile(path, []byte("selected source"), 0600); err != nil {
		t.Fatal(err)
	}
	source, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()
	lock, err := os.Create(filepath.Join(dir, "lock"))
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if err = os.Rename(path, path+"-original"); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, []byte("replacement source"), 0600); err != nil {
		t.Fatal(err)
	}
	err = (System{}).command(lease.WithLock(context.Background(), lock), "read pinned fixture", "/bin/sh", []string{"-c", `/bin/cat "$1" >"$2"`, "fixture", path, out}, source, path)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(out)
	if err != nil || string(raw) != "selected source" {
		t.Fatal("child reopened replaced path", string(raw), err)
	}
}
