package ext4

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestNormalizeEditorResidualsLimitsSupportedSignatures(t *testing.T) {
	bound := Bounds{8192, 73727}
	for _, filesystem := range []string{"ext4", "btrfs"} {
		residual := EditorResidual{Bounds: bound, Filesystem: filesystem, UUID: "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"}
		if _, err := normalizeEditorResiduals([]EditorResidual{residual}, []Bounds{bound}); err != nil {
			t.Fatal(filesystem, err)
		}
	}
	for _, residual := range []EditorResidual{
		{Bounds: bound, Filesystem: "xfs", UUID: "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"},
		{Bounds: bound, Filesystem: "btrfs", UUID: "invalid"},
	} {
		if _, err := normalizeEditorResiduals([]EditorResidual{residual}, []Bounds{bound}); err == nil || !strings.Contains(err.Error(), "EDITOR_RESIDUAL_UNSUPPORTED") {
			t.Fatal("unsupported residual accepted", residual, err)
		}
	}
}

func TestProbeFilesystemRangeFindsOnlyBoundedOffsetExt4(t *testing.T) {
	if _, err := exec.LookPath("blkid"); err != nil {
		t.Skip("blkid unavailable")
	}
	mkfs, err := exec.LookPath("mkfs.ext4")
	if err != nil {
		t.Skip("mkfs.ext4 unavailable")
	}
	dir := t.TempDir()
	partPath := filepath.Join(dir, "partition.img")
	part, err := os.OpenFile(partPath, os.O_CREATE|os.O_RDWR|os.O_EXCL, 0600)
	if err != nil {
		t.Fatal(err)
	}
	if err = part.Truncate(16 * 1024 * 1024); err != nil {
		t.Fatal(err)
	}
	part.Close()
	const uuid = "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
	if raw, e := exec.Command(mkfs, "-q", "-F", "-U", uuid, partPath).CombinedOutput(); e != nil {
		t.Fatalf("mkfs.ext4: %v: %s", e, raw)
	}
	part, err = os.Open(partPath)
	if err != nil {
		t.Fatal(err)
	}
	defer part.Close()
	diskPath := filepath.Join(dir, "disk.img")
	disk, err := os.OpenFile(diskPath, os.O_CREATE|os.O_RDWR|os.O_EXCL, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer disk.Close()
	if err = disk.Truncate(32 * 1024 * 1024); err != nil {
		t.Fatal(err)
	}
	if _, err = io.Copy(io.NewOffsetWriter(disk, 4*1024*1024), part); err != nil {
		t.Fatal(err)
	}
	fields, found, err := probeFilesystemRange(context.Background(), disk, 4*1024*1024, 16*1024*1024)
	if err != nil || !found || fields["TYPE"] != "ext4" || fields["UUID"] != uuid {
		t.Fatal("bounded residual not found", fields, found, err)
	}
	if _, found, err = probeFilesystemRange(context.Background(), disk, 20*1024*1024, 12*1024*1024); err != nil || found {
		t.Fatal("blank range reported a signature", found, err)
	}
}
