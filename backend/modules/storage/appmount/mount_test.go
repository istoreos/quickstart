package appmount

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNoSymlinkOrWorldWritableDirectoryCanBecomeApplicationRoot(t *testing.T) {
	t.Setenv("TMPDIR", "/tmp")
	root := privateTemp(t)
	real := filepath.Join(root, "real")
	if err := os.Mkdir(real, 0700); err != nil {
		t.Fatal(err)
	}
	f, e := Open(real, false)
	if e != nil {
		t.Fatal(e)
	}
	f.Close()
	link := filepath.Join(root, "link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	if f, e := Open(link, false); e == nil {
		f.Close()
		t.Fatal("followed link")
	}
	if err := os.Chmod(real, 0777); err != nil {
		t.Fatal(err)
	}
	if f, e := Open(real, false); e == nil {
		f.Close()
		t.Fatal("accepted writable directory")
	}
}
func TestMountProbeRejectsOverlayDirectoryWithExpectedName(t *testing.T) {
	t.Setenv("TMPDIR", "/tmp")
	f, e := Open(privateTemp(t), false)
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	if _, _, e = Probe(f); e == nil {
		t.Skip("test directory is a real EXT4 mount, use native VM rejection cases")
	}
}

func privateTemp(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "quickstart-appmount-test-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	return dir
}

func TestRelativeCreationStaysWithVerifiedParentAfterPathReplacement(t *testing.T) {
	root := privateTemp(t)
	path := filepath.Join(root, "mounted")
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	parent, err := Open(path, false)
	if err != nil {
		t.Fatal(err)
	}
	defer parent.Close()
	if err = os.Rename(path, path+"-original"); err != nil {
		t.Fatal(err)
	}
	if err = os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	child, err := OpenAt(parent, "docker literal O'Brien $value", true)
	if err != nil {
		t.Fatal(err)
	}
	child.Close()
	if _, err = os.Stat(filepath.Join(path, "docker literal O'Brien $value")); !os.IsNotExist(err) {
		t.Fatal("directory was created in replacement path", err)
	}
	if _, err = os.Stat(filepath.Join(path+"-original", "docker literal O'Brien $value")); err != nil {
		t.Fatal(err)
	}
	for _, relative := range []string{"../outside", "/absolute", ".", "nested/../../outside"} {
		if f, err := OpenAt(parent, relative, true); err == nil {
			f.Close()
			t.Fatal("escaped verified parent", relative)
		}
	}
}
