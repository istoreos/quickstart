package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/ext4info"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/labsource"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"golang.org/x/sys/unix"
)

const bootRecordPath = "/etc/quickstart/storage/m05-3d0a-reboot.json"

type bootImage struct{ Path, Key, Sector string }
type bootFact struct{ ID, Kind, Name, Owner, UUID, Bytes, FilesystemBytes, VGFree, PoolID, VolumeState string }
type bootFile struct {
	LVUUID string `json:"volumeUUID"`
	FSUUID string `json:"fsUUID"`
	File   string `json:"file"`
	Hash   string `json:"sha256"`
	Mount  string `json:"mount,omitempty"`
}
type bootRecord struct {
	BootID, RegistryHash, LVMConfigHash, MDConfigHash string
	Images                                            []bootImage
	Facts                                             []bootFact
	Tasks                                             map[string]map[string]string
	Plain, Retained                                   bootFile
}

func sha(raw []byte) string                { h := sha256.Sum256(raw); return hex.EncodeToString(h[:]) }
func hashFile(path string) (string, error) { raw, err := os.ReadFile(path); return sha(raw), err }
func bootFacts(s inventory.Snapshot) []bootFact {
	selected := map[string]bool{}
	for _, r := range s.Resources {
		if r.Owner == "system" && r.Details["systemOwnershipState"] == "verified" {
			selected[r.ID] = true
		}
	}
	result := []bootFact{}
	for _, r := range s.Resources {
		keep := selected[r.ID]
		if r.Kind == "filesystem" && len(r.Parents) == 1 && selected[r.Parents[0]] {
			keep = true
		}
		if !keep {
			continue
		}
		bytes, fs, free := "", "", ""
		if r.Capacity.BlockBytes != nil {
			bytes = *r.Capacity.BlockBytes
		}
		if r.Capacity.FilesystemBytes != nil {
			fs = *r.Capacity.FilesystemBytes
		}
		if r.Capacity.VGFreeBytes != nil {
			free = *r.Capacity.VGFreeBytes
		}
		result = append(result, bootFact{r.ID, r.Kind, r.Name, r.Owner, r.Identity.UUID, bytes, fs, free, r.Details["systemPoolID"], r.Details["systemVolumeState"]})
	}
	sort.Slice(result, func(i, j int) bool { return result[i].ID < result[j].ID })
	return result
}
func bootReady(s inventory.Snapshot) error {
	for _, r := range s.Resources {
		if r.Owner != "system" || r.Details["systemOwnershipState"] != "verified" {
			continue
		}
		if r.ReadState != inventory.Fresh {
			return errors.New("boot registered resource stale: " + r.ID)
		}
		if r.Kind == "thin-pool" && (r.Details["thinStatusState"] != "fresh" || r.Details["thinMode"] != "rw" || r.Details["thinNeedsCheck"] != "-") {
			return errors.New("boot registered pool not active and healthy: " + r.ID)
		}
	}
	return nil
}
func bootTasks(reader *inventory.Collector) (map[string]map[string]string, error) {
	result := map[string]map[string]string{}
	for _, dir := range []string{"/etc/quickstart/storage/lvm-lab-tasks-3d0a", "/etc/quickstart/storage/lvm-browser-tasks-3d0a"} {
		list, err := execution.New(reader, dir).List()
		if err != nil {
			return nil, err
		}
		states := map[string]string{}
		for _, t := range list {
			if t.State == "running" || t.State == "queued" || t.State == "interrupted" {
				return nil, errors.New("boot proof requires terminal reviewed tasks")
			}
			states[t.ID] = t.State
		}
		result[dir] = states
	}
	return result, nil
}
func saveBoot(ctx context.Context) (map[string]any, error) {
	r := map[string]any{"kind": "m05-reboot-preparation", "physicalHardware": false}
	reader := inventory.New(inventory.SystemHost{})
	s := reader.Snapshot(ctx, true)
	if err := bootReady(s); err != nil {
		return r, err
	}
	raw, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if err != nil {
		return r, err
	}
	record := bootRecord{BootID: strings.TrimSpace(string(raw)), Facts: bootFacts(s)}
	_, registry, err := (ownership.Store{Path: ownership.Path}).Load()
	if err != nil {
		return r, err
	}
	record.RegistryHash = sha(registry)
	record.LVMConfigHash, err = hashFile("/etc/lvm/lvm.conf")
	if err != nil {
		return r, err
	}
	record.MDConfigHash, err = hashFile("/etc/config/mdadm")
	if err != nil {
		return r, err
	}
	record.Tasks, err = bootTasks(reader)
	if err != nil {
		return r, err
	}
	for _, v := range s.Resources {
		if v.Kind != "disk" || !strings.HasPrefix(v.Identity.Key, "test-image:") {
			continue
		}
		raw, e := os.ReadFile("/sys/class/block/" + filepath.Base(v.CurrentPath) + "/loop/backing_file")
		if e != nil {
			return r, e
		}
		path := strings.TrimSpace(string(raw))
		key, e := labsource.VerifyImage(path)
		if e != nil || key != v.Identity.Key {
			return r, errors.New("boot image source not enrolled")
		}
		sector := v.Details["logicalSectorBytes"]
		if sector != "512" && sector != "4096" {
			return r, errors.New("boot image sector unvalidated")
		}
		record.Images = append(record.Images, bootImage{path, key, sector})
	}
	if len(record.Images) < 25 || len(record.Images) > 64 || len(record.Facts) < 10 {
		return r, errors.New("boot fixture inventory incomplete")
	}
	raw, err = os.ReadFile("/etc/quickstart/storage/m05-3d0a-retention-proof.json")
	if err != nil {
		return r, err
	}
	if err = json.Unmarshal(raw, &record.Retained); err != nil {
		return r, err
	}
	if record.Retained.File != "m05-retained.txt" || !fsUUIDPattern.MatchString(record.Retained.FSUUID) {
		return r, errors.New("retention file proof invalid")
	}
	mount := "/mnt/m05-3d0a-purpose-layout-512"
	var fs, block inventory.Resource
	for _, v := range s.Resources {
		if v.Kind == "filesystem" && slicesContains(v.Mounts, mount) && enrolledAncestry(s, v.ID) && v.Identity.Reliable {
			fs = v
			break
		}
	}
	if fs.ID == "" || len(fs.Parents) != 1 {
		return r, errors.New("plain UUID-mounted fixture unavailable")
	}
	block, _ = s.Resource(fs.Parents[0])
	fd, err := fixtureDirectory(mount, block.Details["majorMinor"])
	if err != nil {
		return r, err
	}
	defer unix.Close(fd)
	name := "m05-reboot-sentinel.txt"
	content := []byte("M05 ordinary EXT4 and LVM ownership survive an actual VM reboot\n")
	fileFD, err := unix.Openat(fd, name, unix.O_CREAT|unix.O_EXCL|unix.O_WRONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0600)
	if err != nil {
		return r, err
	}
	file := os.NewFile(uintptr(fileFD), name)
	_, err = file.Write(content)
	if err == nil {
		err = file.Sync()
	}
	file.Close()
	if err != nil {
		return r, err
	}
	if err = unix.Syncfs(fd); err != nil {
		return r, err
	}
	record.Plain = bootFile{FSUUID: fs.Identity.UUID, File: name, Hash: sha(content), Mount: mount}
	raw, err = json.Marshal(record)
	if err != nil {
		return r, err
	}
	file, err = os.OpenFile(bootRecordPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return r, err
	}
	_, err = file.Write(raw)
	if err == nil {
		err = file.Sync()
	}
	file.Close()
	if err != nil {
		return r, err
	}
	r["record"], r["restoreScope"] = record, "only enrolled loop reattachment; native S11fstab and S15lvm2 handle mounts/activation; no task replay"
	return r, nil
}
func readBootRecord() (bootRecord, error) {
	var record bootRecord
	info, err := os.Lstat(bootRecordPath)
	if err != nil {
		return record, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > 512*1024 {
		return record, errors.New("boot proof unsafe")
	}
	raw, err := os.ReadFile(bootRecordPath)
	if err != nil {
		return record, err
	}
	if err = json.Unmarshal(raw, &record); err != nil {
		return record, err
	}
	if len(record.Images) < 25 || len(record.Images) > 64 || record.Retained.File != "m05-retained.txt" || record.Plain.File != "m05-reboot-sentinel.txt" {
		return record, errors.New("boot proof schema invalid")
	}
	return record, nil
}
func restoreBoot(ctx context.Context) (map[string]any, error) {
	r := map[string]any{"kind": "enrolled-loop-only-boot-restore", "noActivationMountOrTaskReplay": true}
	record, err := readBootRecord()
	if err != nil {
		return r, err
	}
	devices := []string{}
	for _, image := range record.Images {
		key, err := labsource.VerifyImage(image.Path)
		if err != nil || key != image.Key || (image.Sector != "512" && image.Sector != "4096") {
			return r, errors.New("boot source identity or sector changed")
		}
		mapped, err := command(ctx, "losetup", "-j", image.Path)
		if err != nil {
			return r, err
		}
		device := ""
		if mapped != "" {
			if strings.Contains(mapped, "\n") {
				return r, errors.New("boot source multiply attached")
			}
			device, _, _ = strings.Cut(mapped, ":")
		} else {
			device, err = command(ctx, "losetup", "--find", "--show", "--partscan", "--sector-size", image.Sector, image.Path)
			if err != nil {
				return r, err
			}
		}
		if !regexp.MustCompile(`^/dev/loop[0-9]+$`).MatchString(device) {
			return r, errors.New("boot restore did not return loop")
		}
		actual, err := labsource.Verify(filepath.Base(device))
		if err != nil || actual != image.Key {
			return r, errors.New("boot restored source mismatch")
		}
		devices = append(devices, device)
	}
	r["devices"] = devices
	return r, nil
}

var fsUUIDPattern = regexp.MustCompile(`^[0-9a-f-]{36}$`)

func slicesContains(values []string, value string) bool {
	for _, v := range values {
		if v == value {
			return true
		}
	}
	return false
}
func readRetainedAfterBoot(ctx context.Context, reader *inventory.Collector, proof bootFile) (string, error) {
	s := reader.Snapshot(ctx, true)
	lv, ok := s.Resource("lv:" + proof.LVUUID)
	if !ok || lv.Owner != "system" || lv.Details["systemOwnershipState"] != "verified" || lv.ReadState != inventory.Fresh || !enrolledAncestry(s, lv.ID) {
		return "", errors.New("boot retained volume ownership unavailable")
	}
	var fs inventory.Resource
	for _, v := range s.Resources {
		if v.Kind == "filesystem" && len(v.Parents) == 1 && v.Parents[0] == lv.ID && v.Identity.UUID == proof.FSUUID && v.Identity.Reliable {
			fs = v
		}
	}
	if fs.ID == "" {
		return "", errors.New("boot retained filesystem UUID unavailable")
	}
	path := ""
	cleanup := false
	var source *os.File
	if len(fs.Mounts) > 0 {
		path = fs.Mounts[0]
	} else {
		fd, err := unix.Open(lv.CurrentPath, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		if err != nil {
			return "", err
		}
		source = os.NewFile(uintptr(fd), lv.CurrentPath)
		defer source.Close()
		var stat unix.Stat_t
		if err = unix.Fstat(fd, &stat); err != nil {
			return "", err
		}
		if fmt.Sprintf("%d:%d", unix.Major(uint64(stat.Rdev)), unix.Minor(uint64(stat.Rdev))) != lv.Details["majorMinor"] {
			return "", errors.New("boot retained block changed")
		}
		size, err := strconv.ParseUint(*lv.Capacity.BlockBytes, 10, 64)
		if err != nil {
			return "", err
		}
		if _, err = ext4info.Read(source, size, proof.FSUUID); err != nil {
			return "", err
		}
		path, err = os.MkdirTemp("/mnt", "quickstart-m05-boot-")
		if err != nil {
			return "", err
		}
		defer os.Remove(path)
		target, err := unix.Open(path, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		if err != nil {
			return "", err
		}
		defer unix.Close(target)
		if err = unix.Mount(fmt.Sprintf("/proc/self/fd/%d", fd), fmt.Sprintf("/proc/self/fd/%d", target), "ext4", unix.MS_RDONLY, "noload"); err != nil {
			return "", err
		}
		cleanup = true
	}
	if cleanup {
		defer unix.Unmount(path, unix.UMOUNT_NOFOLLOW)
	}
	dir, err := fixtureDirectory(path, lv.Details["majorMinor"])
	if err != nil {
		return "", err
	}
	defer unix.Close(dir)
	fd, err := unix.Openat(dir, proof.File, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return "", err
	}
	f := os.NewFile(uintptr(fd), proof.File)
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, 8193))
	if err != nil || len(raw) > 8192 {
		return "", errors.New("boot retained file unreadable or oversized")
	}
	return sha(raw), nil
}
func verifyBoot(ctx context.Context) (map[string]any, error) {
	r := map[string]any{"kind": "actual-vm-reboot-verification", "physicalHardware": false, "noTaskReplay": true}
	record, err := readBootRecord()
	if err != nil {
		return r, err
	}
	raw, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if err != nil {
		return r, err
	}
	id := strings.TrimSpace(string(raw))
	if id == record.BootID {
		return r, errors.New("VM has not rebooted")
	}
	r["bootIDBefore"], r["bootIDAfter"] = record.BootID, id
	reader := inventory.New(inventory.SystemHost{})
	s := reader.Snapshot(ctx, true)
	facts := bootFacts(s)
	if err = bootReady(s); err != nil {
		return r, err
	}
	before, _ := json.Marshal(record.Facts)
	after, _ := json.Marshal(facts)
	r["factsBefore"], r["factsAfter"] = record.Facts, facts
	if string(before) != string(after) {
		return r, errors.New("boot source ownership or block/FS capacity differs")
	}
	_, registry, err := (ownership.Store{Path: ownership.Path}).Load()
	if err != nil {
		return r, err
	}
	if sha(registry) != record.RegistryHash {
		return r, errors.New("boot ownership registry changed")
	}
	for _, v := range []struct{ path, want string }{{"/etc/lvm/lvm.conf", record.LVMConfigHash}, {"/etc/config/mdadm", record.MDConfigHash}} {
		actual, e := hashFile(v.path)
		if e != nil || actual != v.want {
			return r, errors.New("unrelated boot config changed: " + v.path)
		}
	}
	tasks, err := bootTasks(reader)
	if err != nil {
		return r, err
	}
	before, _ = json.Marshal(record.Tasks)
	after, _ = json.Marshal(tasks)
	if string(before) != string(after) {
		return r, errors.New("task states changed or replayed across boot")
	}
	r["taskStates"] = tasks
	fsFound := false
	for _, v := range s.Resources {
		if v.Kind == "filesystem" && v.Identity.UUID == record.Plain.FSUUID && slicesContains(v.Mounts, record.Plain.Mount) && v.Identity.Reliable {
			fsFound = true
		}
	}
	if !fsFound {
		return r, errors.New("native UUID boot mount unavailable")
	}
	raw, err = os.ReadFile(filepath.Join(record.Plain.Mount, record.Plain.File))
	if err != nil || sha(raw) != record.Plain.Hash {
		return r, errors.New("ordinary boot file hash differs")
	}
	r["ordinaryFileHash"] = record.Plain.Hash
	retained, err := readRetainedAfterBoot(ctx, reader, record.Retained)
	if err != nil {
		return r, err
	}
	if retained != record.Retained.Hash {
		return r, errors.New("retained LVM file hash differs")
	}
	r["retainedFileHash"], r["ownershipRegistryUnchanged"], r["unrelatedConfigsUnchanged"], r["inventoryAfter"] = retained, true, true, reader.Snapshot(ctx, true)
	return r, nil
}
