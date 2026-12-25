package labsource

import (
	"encoding/json"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestEnrolledImageCannotBeReplacedResizedOrAliased(t *testing.T) {
	dir, err := os.MkdirTemp(os.Getenv("BUILD_CACHE_USER_DIR"), "storage-labsource-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	base := filepath.Join(dir, "images")
	if err := os.Mkdir(base, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(base, "one.img")
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if err != nil {
		t.Fatal(err)
	}
	if err = file.Truncate(32 * 1024 * 1024); err != nil {
		t.Fatal(err)
	}
	file.Close()
	token := "0123456789abcdef0123456789abcdef"
	if err = syscall.Setxattr(path, attribute, []byte(token), 1); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	stat := info.Sys().(*syscall.Stat_t)
	raw, err := json.Marshal(map[string]Record{path: {token, uint64(stat.Dev), stat.Ino, info.Size()}})
	if err != nil {
		t.Fatal(err)
	}
	registry := filepath.Join(dir, "registry.json")
	if err = os.WriteFile(registry, raw, 0600); err != nil {
		t.Fatal(err)
	}
	verify := func() error { _, e := verifyFile(path, registry, base, uint32(os.Geteuid())); return e }
	if err = verify(); err != nil {
		t.Fatal("valid image refused", err)
	}
	if err = os.Truncate(path, 40*1024*1024); err != nil {
		t.Fatal(err)
	}
	if verify() == nil {
		t.Fatal("resized image trusted")
	}
	if err = os.Truncate(path, 32*1024*1024); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(base, "alias.img")
	if err = os.Link(path, alias); err != nil {
		t.Fatal(err)
	}
	if verify() == nil {
		t.Fatal("hardlinked image trusted")
	}
	os.Remove(alias)
	if err = syscall.Setxattr(path, attribute, []byte("different nonce"), 0); err != nil {
		t.Fatal(err)
	}
	if verify() == nil {
		t.Fatal("changed identity trusted")
	}
	if err = os.Rename(path, path+".old"); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink(path+".old", path); err != nil {
		t.Fatal(err)
	}
	if verify() == nil {
		t.Fatal("symlink image trusted")
	}
}
