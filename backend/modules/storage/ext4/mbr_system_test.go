package ext4

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
)

func pinnedMBRFixture(t *testing.T) (*os.File, MBR) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "ordinary-mbr.img")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	image := mbrImage(512, map[int]byte{1: 0x83})
	if err = f.Truncate(image.size); err != nil {
		t.Fatal(err)
	}
	if _, err = f.WriteAt(image.segments[0], 0); err != nil {
		t.Fatal(err)
	}
	table, err := readMBR(f, 512, uint64(image.size))
	if err != nil {
		t.Fatal(err)
	}
	return f, table
}

func TestMBRNativeSignatureUsesOriginalPinnedDescriptor(t *testing.T) {
	if _, err := exec.LookPath("blkid"); err != nil {
		t.Skip("native blkid is not installed")
	}
	f, table := pinnedMBRFixture(t)
	if err := os.Rename(f.Name(), f.Name()+".original"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f.Name(), []byte("different unverified replacement"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := checkMBRSignature(context.Background(), f, table); err != nil {
		t.Fatal("probe reopened the changed pathname or native MBR was rejected", err)
	}
	if _, err := readMBRFilesystems(context.Background(), f, table); err == nil {
		t.Fatal("known MBR type with unformatted data was assumed to be EXT4")
	}
	table.Signature++
	if err := checkMBRSignature(context.Background(), f, table); err == nil {
		t.Fatal("native signature mismatch accepted")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := checkMBRSignature(ctx, f, table); err == nil {
		t.Fatal("canceled check accepted")
	}
}

func TestMBRPartitionProbeUsesExactParentFDByteRangeAndKnownUUID(t *testing.T) {
	for _, fs := range []struct {
		kind     string
		uuid     string
		typeByte byte
	}{{"ext4", "01234567-89ab-cdef-0123-456789abcdef", 0x83}, {"vfat", "1234-ABCD", 0x0c}, {"ntfs", "0123456789ABCDEF", 0x07}, {"exfat", "1234-abcd", 0x07}} {
		t.Run(fs.kind, func(t *testing.T) {
			f, table := pinnedMBRFixture(t)
			table.Partitions[0].Type = fs.typeByte
			bin := t.TempDir()
			argsFile := filepath.Join(bin, "args")
			script := fmt.Sprintf("#!/bin/sh\nprintf '%%s\\n' \"$@\" > %q\nprintf 'TYPE=%s\\nUUID=%s\\n'\n", argsFile, fs.kind, fs.uuid)
			if err := os.WriteFile(filepath.Join(bin, "blkid"), []byte(script), 0700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", bin)
			actual, err := readMBRFilesystems(context.Background(), f, table)
			if err != nil || actual.Partitions[0].Filesystem != fs.kind || actual.Partitions[0].UUID != fs.uuid || actual.Digest != table.Digest {
				t.Fatal(actual, err)
			}
			if table.Partitions[0].Filesystem != "" {
				t.Fatal("probe mutated the original raw evidence")
			}
			raw, err := os.ReadFile(argsFile)
			expected := []string{"-p", "-o", "export", "-O", "2097152", "-S", "1048576", "/proc/self/fd/3"}
			if err != nil || !reflect.DeepEqual(strings.Split(strings.TrimSpace(string(raw)), "\n"), expected) {
				t.Fatal("probe did not use exact approved range", string(raw), err)
			}
			table.Partitions[0].Type = 0x82
			if _, err = readMBRFilesystems(context.Background(), f, table); err == nil {
				t.Fatal("actual data signature overrode a protected raw slot")
			}
		})
	}
	for _, value := range []struct{ kind, uuid string }{{"ext4", "1234-ABCD"}, {"vfat", "12345678"}, {"ntfs", "1234-ABCD"}, {"exfat", "1234-XYZ0"}, {"crypto_LUKS", "01234567-89ab-cdef-0123-456789abcdef"}} {
		if dataFilesystemUUID(value.kind, value.uuid) {
			t.Fatal("unverified filesystem UUID accepted", value)
		}
	}
}

func TestMBRSignatureAmbiguityAndIncompleteEvidenceStop(t *testing.T) {
	f, table := pinnedMBRFixture(t)
	for name, output := range map[string]string{
		"whole-filesystem": "PTTYPE=dos\nPTUUID=1234abcd\nTYPE=ext4\n",
		"wrong-table":      "PTTYPE=gpt\nPTUUID=1234abcd\n",
		"missing-uuid":     "PTTYPE=dos\n",
		"duplicate-type":   "PTTYPE=dos\nPTTYPE=dos\nPTUUID=1234abcd\n",
		"malformed":        "PTTYPE=dos\nPTUUID=1234abcd\nunknown\n",
		"empty":            "",
	} {
		t.Run(name, func(t *testing.T) {
			bin := t.TempDir()
			if err := os.WriteFile(filepath.Join(bin, "blkid"), []byte("#!/bin/sh\nprintf '%s' '"+output+"'\n"), 0700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", bin)
			if err := checkMBRSignature(context.Background(), f, table); err == nil {
				t.Fatal("incomplete or conflicting probe accepted")
			}
		})
	}
}

func TestMBRNativeProbeRejectsRegularAndSymlinkSources(t *testing.T) {
	f, _ := pinnedMBRFixture(t)
	size := "134217728"
	disk := inventory.Resource{Kind: "disk", CurrentPath: f.Name(), Identity: inventory.Identity{Key: "serial:fixture", Reliable: true}, Capacity: inventory.Capacity{BlockBytes: &size}, Details: map[string]string{"logicalSectorBytes": "512", "majorMinor": "0:0"}}
	if _, err := (System{}).MBR(context.Background(), disk); err == nil {
		t.Fatal("regular fixture was promoted to a trusted block device")
	}
	if err := os.Symlink(f.Name(), f.Name()+".link"); err != nil {
		t.Fatal(err)
	}
	disk.CurrentPath += ".link"
	if _, err := (System{}).MBR(context.Background(), disk); err == nil {
		t.Fatal("symlink source accepted")
	}
}
