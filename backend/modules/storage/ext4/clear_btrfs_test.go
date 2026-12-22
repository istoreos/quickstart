package ext4

import (
	"context"
	"os"
	"testing"
)

func TestClearBtrfsSignaturesKeepsOtherBytes(t *testing.T) {
	file, err := os.CreateTemp(t.TempDir(), "btrfs-partition-")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err = file.Truncate(128 * 1024 * 1024); err != nil {
		t.Fatal(err)
	}
	for _, offset := range []int64{64*1024 + 0x40, 64*1024*1024 + 0x40} {
		if _, err = file.WriteAt([]byte("_BHRfS_M"), offset); err != nil {
			t.Fatal(err)
		}
		if _, err = file.WriteAt([]byte("kept"), offset+8); err != nil {
			t.Fatal(err)
		}
	}
	if err = clearBtrfsSignatures(context.Background(), file); err != nil {
		t.Fatal(err)
	}
	for _, offset := range []int64{64*1024 + 0x40, 64*1024*1024 + 0x40} {
		bytes := make([]byte, 12)
		if _, err = file.ReadAt(bytes, offset); err != nil {
			t.Fatal(err)
		}
		if string(bytes) != "\x00\x00\x00\x00\x00\x00\x00\x00kept" {
			t.Fatalf("unexpected contents at %d: %q", offset, bytes)
		}
	}
	if err = clearBtrfsSignatures(context.Background(), file); err == nil {
		t.Fatal("missing primary Btrfs signature was accepted")
	}
}
