package main

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"syscall"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/appmount"
	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/guestfs"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"github.com/istoreos/quickstart/backend/modules/storage/recovery"
)

const vmFixturePath = "/mnt/quickstart-m07-3d0a/m10-3d0a/vm-image"
const vmFixtureAlias = "quickstart-m10-3d0a-ext4-vm"
const vmFixtureImageID = "00000000-0000-7000-8000-000000001010"

func fixtureGuestEnvironment() string {
	raw, e := os.ReadFile(filepath.Join(toolsDir, "vm-environment.json"))
	if e != nil {
		return ""
	}
	var v struct {
		Environment string `json:"environment"`
		Marker      string `json:"marker"`
	}
	if json.Unmarshal(raw, &v) != nil || v.Marker != "quickstart-m10-3d0a-ext4-vm" || !regexp.MustCompile(`^[a-f0-9-]{36}$`).MatchString(v.Environment) {
		return ""
	}
	return v.Environment
}

func fixtureGuestImage(ctx context.Context) (any, error) {
	reader := inventory.New(inventory.SystemHost{})
	tasks := execution.New(reader, "/etc/quickstart/storage/tasks")
	var result any
	err := tasks.WithHostLease(ctx, func(ctx context.Context) error {
		var resource string
		for _, r := range reader.Snapshot(ctx, true).Resources {
			if r.Kind == "filesystem" && r.Identity.UUID == "937f5bb8-9827-4809-ba8f-17a605c73175" {
				resource = r.ID
			}
		}
		if resource == "" {
			return errors.New("exact M07 management filesystem absent")
		}
		if e := os.Mkdir(vmFixturePath, 0700); e != nil {
			return e
		}
		binding, _, e := recovery.BindDirectory(ctx, reader, resource, vmFixturePath)
		if e != nil {
			return e
		}
		root, _, e := recovery.OpenDirectory(ctx, reader, binding)
		if e != nil {
			return e
		}
		defer root.Close()
		for _, name := range []string{"seed/data", "seed/etc"} {
			dir, e := appmount.OpenAt(root, name, true)
			if e != nil {
				return e
			}
			dir.Close()
		}
		payload := []byte("quickstart-m10-3d0a-vm-ext4-retained\n")
		if e = os.WriteFile(filepath.Join(vmFixturePath, "seed/data/sentinel"), payload, 0640); e != nil {
			return e
		}
		if e = os.WriteFile(filepath.Join(vmFixturePath, "seed/data/payload"), bytes.Repeat([]byte{0xa5}, 1<<20), 0600); e != nil {
			return e
		}
		if e = os.WriteFile(filepath.Join(vmFixturePath, "seed/etc/os-release"), []byte("NAME=QuickStartEXT4Fixture\nID=linux\n"), 0644); e != nil {
			return e
		}
		if e = os.Symlink("sentinel", filepath.Join(vmFixturePath, "seed/data/link")); e != nil {
			return e
		}
		if e = os.Link(filepath.Join(vmFixturePath, "seed/data/sentinel"), filepath.Join(vmFixturePath, "seed/data/hard")); e != nil {
			return e
		}
		disk, e := os.OpenFile(filepath.Join(vmFixturePath, "guest.raw"), os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
		if e != nil {
			return e
		}
		defer disk.Close()
		if e = disk.Truncate(1 << 30); e != nil {
			return e
		}
		if e = fixtureGPT(disk, 1<<30); e != nil {
			return e
		}
		invoke := func(name string, files []*os.File, arguments func(int) []string) ([]byte, error) {
			cmd := exec.CommandContext(ctx, name)
			lease.Attach(ctx, cmd)
			base := 3 + len(cmd.ExtraFiles)
			cmd.ExtraFiles = append(cmd.ExtraFiles, files...)
			cmd.Args = append([]string{name}, arguments(base)...)
			return cmd.CombinedOutput()
		}
		// Only this newly created O_EXCL regular-file FD is passed to mkfs. No
		// physical block path or pre-existing filesystem can be selected.
		if out, e := invoke("mkfs.ext4", []*os.File{disk}, func(fd int) []string {
			return []string{"-F", "-q", "-b", "4096", "-E", "offset=16777216", "-d", filepath.Join(vmFixturePath, "seed"), fmt.Sprintf("/proc/self/fd/%d", fd), "65536"}
		}); e != nil {
			return fmt.Errorf("fixture mkfs failed: %w (%s)", e, out)
		}
		if e = disk.Sync(); e != nil {
			return e
		}
		layout, e := guestfs.Inspect(disk, 1<<30)
		if e != nil {
			return e
		}
		qcow := filepath.Join(vmFixturePath, "disk.qcow2")
		if _, e = os.Lstat(qcow); !os.IsNotExist(e) {
			return errors.New("fixture qcow destination already exists")
		}
		if out, e := invoke("qemu-img", []*os.File{disk}, func(fd int) []string {
			return []string{"convert", "-f", "raw", "-O", "qcow2", fmt.Sprintf("/proc/self/fd/%d", fd), qcow}
		}); e != nil {
			return fmt.Errorf("fixture conversion failed: %w (%s)", e, out)
		}
		metadata, e := os.OpenFile(filepath.Join(vmFixturePath, "metadata.tar"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if e != nil {
			return e
		}
		body := []byte("architecture: x86_64\ncreation_date: 1795392000\nproperties:\n  os: Linux\n  description: QuickStart M10 GPT EXT4 file-backup fixture\n  requirements.secureboot: 'false'\n")
		tarWriter := tar.NewWriter(metadata)
		e = tarWriter.WriteHeader(&tar.Header{Name: "metadata.yaml", Mode: 0644, Size: int64(len(body)), ModTime: time.Unix(1795392000, 0)})
		if e == nil {
			_, e = tarWriter.Write(body)
		}
		e = errors.Join(e, tarWriter.Close(), metadata.Sync(), metadata.Close())
		if e != nil {
			return e
		}
		hashFile := func(path string) (string, error) {
			f, e := os.Open(path)
			if e != nil {
				return "", e
			}
			defer f.Close()
			h := sha256.New()
			_, e = io.Copy(h, f)
			return hex.EncodeToString(h.Sum(nil)), e
		}
		rawHash, e := hashFile(disk.Name())
		if e != nil {
			return e
		}
		qcowHash, e := hashFile(qcow)
		if e != nil {
			return e
		}
		if out, e := invoke("/usr/bin/incus", nil, func(int) []string {
			return []string{"image", "import", metadata.Name(), qcow, "--alias", vmFixtureAlias}
		}); e != nil {
			return fmt.Errorf("fixture image import failed: %w (%s)", e, out)
		}
		out, e := invoke("/usr/bin/incus", nil, func(int) []string { return []string{"query", "/1.0/images/aliases/" + vmFixtureAlias} })
		if e != nil {
			return e
		}
		var image struct {
			Fingerprint string `json:"target"`
			Type        string `json:"type"`
		}
		if json.Unmarshal(out, &image) != nil || image.Type != "virtual-machine" || len(image.Fingerprint) != 64 {
			return errors.New("fixture image identity invalid")
		}
		result = map[string]any{"status": "created-real-gpt-ext4-vm-image", "imageId": vmFixtureImageID, "alias": vmFixtureAlias, "fingerprint": image.Fingerprint, "layout": layout, "rawSHA256": rawHash, "qcowSHA256": qcowHash, "rootDataSHA256": fmt.Sprintf("%x", sha256.Sum256(payload)), "scope": "real GPT/EXT4 disk, not a bootable OS qualification; new regular file only"}
		return os.WriteFile(filepath.Join(toolsDir, "vm-image.json"), mustJSON(result), 0600)
	})
	return result, err
}

func fixtureGPT(file *os.File, size uint64) error {
	last := size/512 - 1
	entries := make([]byte, 128*128)
	kind, _ := hex.DecodeString("af3dc60f838472478e793d69d8477de4")
	copy(entries[:16], kind)
	copy(entries[16:32], "m10-vm-root-uuid1")
	binary.LittleEndian.PutUint64(entries[32:], 32768)
	binary.LittleEndian.PutUint64(entries[40:], 32768+524288-1)
	mbr := make([]byte, 512)
	mbr[510], mbr[511], mbr[450] = 0x55, 0xaa, 0xee
	binary.LittleEndian.PutUint32(mbr[454:], 1)
	binary.LittleEndian.PutUint32(mbr[458:], uint32(last))
	if _, e := file.WriteAt(mbr, 0); e != nil {
		return e
	}
	for _, v := range []struct{ at, other, table uint64 }{{1, last, 2}, {last, 1, last - 32}} {
		h := make([]byte, 512)
		copy(h, "EFI PART")
		binary.LittleEndian.PutUint32(h[8:], 0x10000)
		binary.LittleEndian.PutUint32(h[12:], 92)
		binary.LittleEndian.PutUint64(h[24:], v.at)
		binary.LittleEndian.PutUint64(h[32:], v.other)
		binary.LittleEndian.PutUint64(h[40:], 34)
		binary.LittleEndian.PutUint64(h[48:], last-33)
		copy(h[56:72], "m10-vm-disk-uuid1")
		binary.LittleEndian.PutUint64(h[72:], v.table)
		binary.LittleEndian.PutUint32(h[80:], 128)
		binary.LittleEndian.PutUint32(h[84:], 128)
		binary.LittleEndian.PutUint32(h[88:], crc32.ChecksumIEEE(entries))
		binary.LittleEndian.PutUint32(h[16:], crc32.ChecksumIEEE(h[:92]))
		if _, e := file.WriteAt(h, int64(v.at*512)); e != nil {
			return e
		}
		if _, e := file.WriteAt(entries, int64(v.table*512)); e != nil {
			return e
		}
	}
	return nil
}

func fixtureGuestViewProof(ctx context.Context) (any, error) {
	if fixtureGuestEnvironment() == "" {
		return nil, errors.New("VM fixture environment missing")
	}
	root := "/mnt/quickstart-m07-3d0a/m10-3d0a/api-workspace-1/.quickstart-recovery-views"
	files, e := os.ReadDir(root)
	if e != nil {
		return nil, e
	}
	var proof any
	for _, file := range files {
		if !regexp.MustCompile(`^[a-f0-9]{32}\.json$`).MatchString(file.Name()) {
			continue
		}
		raw, e := os.ReadFile(filepath.Join(root, file.Name()))
		if e != nil {
			return nil, e
		}
		var record recovery.ViewRecord
		if json.Unmarshal(raw, &record) != nil {
			return nil, errors.New("view record invalid")
		}
		if record.Source.ID != fixtureGuestEnvironment() {
			continue
		}
		if record.Source.Kind != "virtual_machine" || record.State != "ready" || record.Guest == nil || proof != nil {
			return nil, errors.New("expected exactly one ready guest view")
		}
		path := filepath.Join(root, record.ID)
		mount, e := guestfs.CheckMount(path, *record.Guest)
		if e != nil {
			return nil, e
		}
		boot, e := os.ReadFile("/proc/sys/kernel/random/boot_id")
		if e != nil {
			return nil, e
		}
		dir, e := guestfs.Directory(path, *record.Guest, record.MountID, record.BootID, string(bytes.TrimSpace(boot)))
		if e != nil {
			return nil, e
		}
		data, e := os.ReadFile(filepath.Join(dir, "data/sentinel"))
		if e != nil {
			return nil, e
		}
		if string(data) != "quickstart-m10-3d0a-vm-ext4-retained\n" {
			return nil, errors.New("VM source sentinel changed")
		}
		writable, e := os.OpenFile(filepath.Join(dir, "data/sentinel"), os.O_WRONLY, 0)
		if e == nil {
			writable.Close()
			return nil, errors.New("VM source unexpectedly writable")
		}
		if !errors.Is(e, os.ErrPermission) && !errors.Is(e, syscall.EROFS) {
			return nil, e
		}
		proof = map[string]any{"status": "passed", "record": record, "mount": mount, "writeRejected": true, "sentinelSHA256": fmt.Sprintf("%x", sha256.Sum256(data)), "scope": "actual ready loop-backed EXT4 mount, immutable copy identity checked; no source write performed"}
	}
	if proof == nil {
		return nil, errors.New("no ready VM view")
	}
	return proof, ctx.Err()
}

func fixtureGuestMountSmoke(ctx context.Context) (any, error) {
	reader := inventory.New(inventory.SystemHost{})
	tasks := execution.New(reader, "/etc/quickstart/storage/tasks")
	var result any
	err := tasks.WithHostLease(ctx, func(ctx context.Context) error {
		f, e := os.Open(filepath.Join(vmFixturePath, "guest.raw"))
		if e != nil {
			return e
		}
		defer f.Close()
		layout, e := guestfs.Inspect(f, 1<<30)
		if e != nil {
			return e
		}
		record, e := guestfs.Describe(f, layout)
		if e != nil {
			return e
		}
		if e = os.Mkdir(filepath.Join(vmFixturePath, "view"), 0700); e != nil {
			return e
		}
		if e = guestfs.Mount(vmFixturePath, "3d0a0000000000000000000000001010", record); e != nil {
			return e
		}
		mount, e := guestfs.CheckMount(vmFixturePath, record)
		if e != nil {
			return e
		}
		boot, e := os.ReadFile("/proc/sys/kernel/random/boot_id")
		if e != nil {
			return e
		}
		bootID := string(bytes.TrimSpace(boot))
		data, e := os.ReadFile(filepath.Join(vmFixturePath, "view/data/sentinel"))
		if e != nil {
			return e
		}
		unmount := guestfs.Unmount(vmFixturePath, record, mount.ID, bootID, bootID)
		result = map[string]any{"layout": layout, "mount": mount, "sentinelSHA256": fmt.Sprintf("%x", sha256.Sum256(data)), "unmounted": unmount == nil}
		return unmount
	})
	return result, err
}
