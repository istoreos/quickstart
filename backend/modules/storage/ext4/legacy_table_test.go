package ext4

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLegacyWholeDeviceAcceptsKnownEXT4WithoutCallingItBlank(t *testing.T) {
	const size = 64 * 1024 * 1024
	const uuid = "11111111-2222-3333-4444-555555555555"
	path := filepath.Join(t.TempDir(), "whole-ext4.img")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err = file.Truncate(size); err != nil {
		t.Fatal(err)
	}
	if _, err = file.WriteAt([]byte("EXT4 data"), 1080); err != nil {
		t.Fatal(err)
	}
	if _, err = file.WriteAt([]byte("file contents"), size-512); err != nil {
		t.Fatal(err)
	}
	fields := map[string]string{"TYPE": "ext4", "USAGE": "filesystem", "UUID": uuid}
	table, err := readLegacyWholeDevice(file, size, 512, uuid, fields)
	if err != nil || !strings.HasPrefix(table.Digest, "empty:legacy:") || table.Total != size/512 || len(table.Entries) != 16384 {
		t.Fatal("verified old EXT4 was not admitted", table, err)
	}
	for _, tc := range []struct{ name, key, value string }{
		{"changed UUID", "UUID", "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"},
		{"partition table", "PTTYPE", "gpt"},
		{"different filesystem", "TYPE", "btrfs"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			changed := map[string]string{}
			for key, value := range fields {
				changed[key] = value
			}
			changed[tc.key] = tc.value
			if _, err := readLegacyWholeDevice(file, size, 512, uuid, changed); err == nil {
				t.Fatal("changed source was accepted")
			}
		})
	}
	if _, err = file.WriteAt([]byte{0x55, 0xaa}, 510); err != nil {
		t.Fatal(err)
	}
	if _, err = readLegacyWholeDevice(file, size, 512, uuid, fields); err == nil {
		t.Fatal("MBR signature was accepted")
	}
	if _, err = file.WriteAt([]byte{0, 0}, 510); err != nil {
		t.Fatal(err)
	}
	if _, err = file.WriteAt([]byte("EFI PART"), size-512); err != nil {
		t.Fatal(err)
	}
	if _, err = readLegacyWholeDevice(file, size, 512, uuid, fields); err == nil {
		t.Fatal("backup GPT signature was accepted")
	}
}

func TestLegacyWholeDeviceSupports4KSectorsAndAnotherUUID(t *testing.T) {
	const size = 64 * 1024 * 1024
	const uuid = "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
	file, err := os.Create(filepath.Join(t.TempDir(), "whole-ext4-4k.img"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err = file.Truncate(size); err != nil {
		t.Fatal(err)
	}
	if _, err = file.WriteAt([]byte("old EXT4 data"), 1080); err != nil {
		t.Fatal(err)
	}
	table, err := readLegacyWholeDevice(file, size, 4096, uuid, map[string]string{"TYPE": "ext4", "USAGE": "filesystem", "UUID": strings.ToUpper(uuid)})
	if err != nil || table.Sector != 4096 || table.Total != size/4096 || table.First != 6 || table.Last != size/4096-6 {
		t.Fatal("4K whole-device EXT4 was not admitted", table, err)
	}
	if _, err = file.WriteAt([]byte("EFI PART"), 4096); err != nil {
		t.Fatal(err)
	}
	if _, err = readLegacyWholeDevice(file, size, 4096, uuid, map[string]string{"TYPE": "ext4", "USAGE": "filesystem", "UUID": uuid}); err == nil {
		t.Fatal("4K primary GPT signature was accepted")
	}
}
