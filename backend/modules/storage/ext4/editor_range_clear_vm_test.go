package ext4

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"golang.org/x/sys/unix"
)

// Run only on an explicitly selected disposable VM. The test owns a newly
// created image and loop mapping; it never accepts an existing device path.
func TestEditorClearsRealRangeBeforePartitionIsVisible(t *testing.T) {
	if os.Getenv("QS_PREVISIBLE_VM_TEST") != "1" {
		t.Skip("requires an explicitly selected disposable VM")
	}
	if os.Geteuid() != 0 {
		t.Fatal("root required")
	}
	for _, tool := range []string{"losetup", "parted", "mkfs.ext4", "mkfs.btrfs", "blkid"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	run := func(tool string, args ...string) string {
		t.Helper()
		raw, err := exec.CommandContext(ctx, tool, args...).CombinedOutput()
		if err != nil {
			t.Fatalf("%s %v: %v: %s", tool, args, err, raw)
		}
		return strings.TrimSpace(string(raw))
	}
	image, err := os.CreateTemp(t.TempDir(), "previsible-*.img")
	if err != nil {
		t.Fatal(err)
	}
	if err = image.Truncate(384 * 1024 * 1024); err != nil {
		t.Fatal(err)
	}
	image.Close()
	device := run("losetup", "--find", "--show", "--partscan", image.Name())
	if !strings.HasPrefix(device, "/dev/loop") {
		t.Fatal("unexpected loop device", device)
	}
	t.Cleanup(func() { _ = exec.Command("losetup", "-d", device).Run() })
	run("parted", "--script", device, "mklabel", "gpt", "mkpart", "retained", "ext4", "4MiB", "36MiB", "mkpart", "old", "btrfs", "64MiB", "320MiB")
	run("mkfs.ext4", "-q", "-F", device+"p1")
	run("mkfs.btrfs", "-f", device+"p2")
	retainedUUID := run("blkid", "-s", "UUID", "-o", "value", device+"p1")
	retained, err := os.ReadFile(device + "p1")
	if err != nil {
		t.Fatal(err)
	}
	retainedHash := sha256.Sum256(retained)
	oldUUID := run("blkid", "-s", "UUID", "-o", "value", device+"p2")
	run("parted", "--script", device, "rm", "2")
	for i := 0; i < 30 && fileExists(device+"p2"); i++ {
		time.Sleep(100 * time.Millisecond)
	}
	if fileExists(device + "p2") {
		t.Fatal("old partition node still visible")
	}
	file, err := os.OpenFile(device, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	var stat unix.Stat_t
	if err = unix.Fstat(int(file.Fd()), &stat); err != nil {
		t.Fatal(err)
	}
	sector := uint64(512)
	size := uint64(384 * 1024 * 1024)
	table, err := readGPT(file, sector, size)
	if err != nil {
		t.Fatal(err)
	}
	bound := Bounds{64 * 1024 * 1024 / sector, 320*1024*1024/sector - 1}
	fields, found, err := probeFilesystemRange(ctx, file, bound.Start*sector, (bound.End-bound.Start+1)*sector)
	if err != nil || !found || fields["TYPE"] != "btrfs" || !strings.EqualFold(fields["UUID"], oldUUID) {
		t.Fatal("old Btrfs signature not established", fields, found, err)
	}
	start := int64(bound.Start * sector)
	sentinel := []byte("quickstart-preserve-offset-16MiB")
	if _, err = file.WriteAt(sentinel, start+16*1024*1024); err != nil {
		t.Fatal(err)
	}
	if err = file.Sync(); err != nil {
		t.Fatal(err)
	}
	blockBytes := strconv.FormatUint(size, 10)
	disk := inventory.Resource{Kind: "disk", CurrentPath: device, Identity: inventory.Identity{Key: "test-image:" + filepath.Base(image.Name()), Reliable: true}, Capacity: inventory.Capacity{BlockBytes: &blockBytes}, Details: map[string]string{"majorMinor": fmt.Sprintf("%d:%d", unix.Major(stat.Rdev), unix.Minor(stat.Rdev)), "logicalSectorBytes": "512"}}
	intent := EditorRangeClear{Disk: disk, Bounds: bound, GPTDigest: table.Digest, Expected: &EditorResidual{Bounds: bound, Filesystem: "btrfs", UUID: oldUUID}}
	if err = (System{}).ClearEditorRange(context.WithValue(ctx, editorExecutionKey{}, true), intent); err != nil {
		t.Fatal(err)
	}
	cleared := make([]byte, 16*1024*1024)
	if _, err = file.ReadAt(cleared, start); err != nil || !bytes.Equal(cleared, make([]byte, len(cleared))) {
		t.Fatal("planned partition's first 16 MiB were not fully zero", err)
	}
	boundary := make([]byte, len(sentinel))
	if _, err = file.ReadAt(boundary, start+16*1024*1024); err != nil || !bytes.Equal(boundary, sentinel) {
		t.Fatal("clear wrote beyond the planned 16 MiB", err)
	}
	if fileExists(device + "p2") {
		t.Fatal("clear made partition node visible before mkpart")
	}
	if _, found, err = probeFilesystemRange(ctx, file, bound.Start*sector, (bound.End-bound.Start+1)*sector); err != nil || found {
		t.Fatal("old signature remained before mkpart", found, err)
	}
	after, err := readGPT(file, sector, size)
	retained, readErr := os.ReadFile(device + "p1")
	if err != nil || readErr != nil || after.Digest != table.Digest || run("blkid", "-s", "UUID", "-o", "value", device+"p1") != retainedUUID || sha256.Sum256(retained) != retainedHash {
		t.Fatal("previsible clear changed GPT or retained partition", err)
	}
	run("parted", "--script", device, "mkpart", "new", "ext4", "64MiB", "320MiB")
	if !fileExists(device + "p2") {
		t.Fatal("new partition node missing")
	}
	if _, found, err = probeFilesystemRange(ctx, file, bound.Start*sector, (bound.End-bound.Start+1)*sector); err != nil || found {
		t.Fatal("filesystem appeared when new partition became visible", found, err)
	}
	run("mkfs.ext4", "-q", "-F", device+"p2")
	ext4UUID := run("blkid", "-s", "UUID", "-o", "value", device+"p2")
	run("parted", "--script", device, "rm", "2")
	for i := 0; i < 30 && fileExists(device+"p2"); i++ {
		time.Sleep(100 * time.Millisecond)
	}
	if fileExists(device + "p2") {
		t.Fatal("old EXT4 partition node still visible")
	}
	table, err = readGPT(file, sector, size)
	if err != nil {
		t.Fatal(err)
	}
	legacy := LayoutRangeClear{Disk: disk, Bounds: bound, GPTDigest: table.Digest, Action: "ordinary-layout"}
	if err = (System{}).ClearLayoutRange(ctx, legacy); err == nil {
		t.Fatal("unsigned old EXT4 UUID was accepted")
	}
	if _, found, err = probeFilesystemRange(ctx, file, bound.Start*sector, (bound.End-bound.Start+1)*sector); err != nil || !found {
		t.Fatal("rejected clear modified old EXT4 signature", found, err)
	}
	legacy.OldUUIDs = []string{ext4UUID}
	if err = (System{}).ClearLayoutRange(ctx, legacy); err != nil {
		t.Fatal(err)
	}
	if fileExists(device + "p2") {
		t.Fatal("EXT4 clear made partition node visible before mkpart")
	}
	if _, found, err = probeFilesystemRange(ctx, file, bound.Start*sector, (bound.End-bound.Start+1)*sector); err != nil || found {
		t.Fatal("old EXT4 signature remained before mkpart", found, err)
	}
	run("parted", "--script", device, "mkpart", "new-ext4", "ext4", "64MiB", "320MiB")
	if !fileExists(device + "p2") {
		t.Fatal("recreated EXT4 partition node missing")
	}
	if _, found, err = probeFilesystemRange(ctx, file, bound.Start*sector, (bound.End-bound.Start+1)*sector); err != nil || found {
		t.Fatal("old EXT4 filesystem reappeared with new node", found, err)
	}
	retained, readErr = os.ReadFile(device + "p1")
	if readErr != nil || sha256.Sum256(retained) != retainedHash {
		t.Fatal("retained partition changed while clearing EXT4", readErr)
	}
	t.Logf("previsible Btrfs and EXT4 clear passed on %s; retained UUID %s; old UUIDs %s, %s", device, retainedUUID, oldUUID, ext4UUID)
}

func fileExists(path string) bool { _, err := os.Stat(path); return err == nil }
