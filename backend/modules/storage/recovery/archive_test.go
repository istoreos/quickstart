package recovery

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

type imageEntry struct {
	name, link, body string
	kind             byte
}

func image(entries ...imageEntry) []byte {
	var b bytes.Buffer
	w := tar.NewWriter(&b)
	for _, e := range entries {
		size := int64(0)
		if e.kind == tar.TypeReg {
			size = int64(len(e.body))
		}
		_ = w.WriteHeader(&tar.Header{Name: e.name, Typeflag: e.kind, Linkname: e.link, Size: size, Mode: 0600})
		if size > 0 {
			_, _ = w.Write([]byte(e.body))
		}
	}
	_ = w.Close()
	return b.Bytes()
}
func target(t *testing.T) *os.Root {
	t.Helper()
	root, e := os.OpenRoot(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { root.Close() })
	return root
}
func TestOwnerContainerImageBecomesBoundedContainedApplicationFiles(t *testing.T) {
	root := target(t)
	raw := image(imageEntry{name: "metadata.yaml", kind: tar.TypeReg, body: "metadata"}, imageEntry{name: "rootfs/data/file", kind: tar.TypeReg, body: "retained"}, imageEntry{name: "rootfs/data/hard", kind: tar.TypeLink, link: "rootfs/data/file"}, imageEntry{name: "rootfs/data/link", kind: tar.TypeSymlink, link: "file"})
	result, e := MaterializeImage(context.Background(), bytes.NewReader(raw), root, 1024)
	if e != nil || result.Bytes != 8 {
		t.Fatal(result, e)
	}
	for _, name := range []string{"data/file", "data/hard", "data/link"} {
		file, e := root.Open(name)
		if e != nil {
			t.Fatal(e)
		}
		var body bytes.Buffer
		body.ReadFrom(file)
		file.Close()
		if body.String() != "retained" {
			t.Fatal(body.String())
		}
	}
}
func TestMaliciousArchiveCannotEscapeThroughPathsOrSymlinks(t *testing.T) {
	outside := t.TempDir()
	for _, entries := range [][]imageEntry{{{name: "rootfs/../../escape", kind: tar.TypeReg, body: "bad"}}, {{name: "/rootfs/escape", kind: tar.TypeReg, body: "bad"}}, {{name: "rootfs/link", kind: tar.TypeSymlink, link: outside}, {name: "rootfs/link/escape", kind: tar.TypeReg, body: "bad"}}, {{name: "rootfs/hard", kind: tar.TypeLink, link: "../../outside"}}} {
		if _, e := MaterializeImage(context.Background(), bytes.NewReader(image(entries...)), target(t), 1024); e == nil {
			t.Fatal("unsafe archive accepted")
		}
	}
	if _, e := os.Stat(filepath.Join(outside, "escape")); !os.IsNotExist(e) {
		t.Fatal("outside changed", e)
	}
}
func TestVMImageIsNotTreatedAsDirectoryAndBudgetsCancellationAreEnforced(t *testing.T) {
	if _, e := MaterializeImage(context.Background(), bytes.NewReader(image(imageEntry{name: "rootfs.img", kind: tar.TypeReg, body: "raw disk"})), target(t), 1024); !errors.Is(e, ErrGuestFilesystemRequired) {
		t.Fatal(e)
	}
	raw := image(imageEntry{name: "rootfs/data", kind: tar.TypeReg, body: "too much"})
	if _, e := MaterializeImage(context.Background(), bytes.NewReader(raw), target(t), 2); e == nil {
		t.Fatal("capacity ignored")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, e := MaterializeImage(ctx, bytes.NewReader(raw), target(t), 1024); !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
}
