package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/istoreos/quickstart/backend/models"
	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/labsource"
	"github.com/istoreos/quickstart/backend/service"
)

const raidRebootRecord = labsource.BaseDir + "/m04-3d0a-reboot.json"

type rebootImage struct {
	Path, Identity string
	Sector         uint64
}
type raidBootRecord struct {
	BootID, ArrayUUID, FSUUID, MDPath, Mount, File, Hash, FailedTask string
	Images                                                           []rebootImage
}

func saveRaidReboot(ctx context.Context, reader *inventory.Collector, manager *execution.Manager, array inventory.Resource, part *models.PartitionInfo, hash string) (raidBootRecord, error) {
	raw, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if err != nil {
		return raidBootRecord{}, err
	}
	record := raidBootRecord{BootID: strings.TrimSpace(string(raw)), ArrayUUID: array.Identity.UUID, FSUUID: part.UUID, MDPath: part.Path, Mount: part.MountPoint, File: "sentinel-" + part.UUID, Hash: hash}
	for _, r := range reader.Snapshot(ctx, true).Resources {
		if r.Kind != "disk" || !strings.HasPrefix(r.Identity.Key, "test-image:") {
			continue
		}
		raw, err := os.ReadFile("/sys/class/block/" + filepath.Base(r.CurrentPath) + "/loop/backing_file")
		if err != nil {
			return record, err
		}
		image := strings.TrimSpace(string(raw))
		key, err := labsource.VerifyImage(image)
		if err != nil || key != r.Identity.Key {
			return record, errors.New("reboot image identity not enrolled")
		}
		sector, err := strconv.ParseUint(r.Details["logicalSectorBytes"], 10, 64)
		if err != nil || (sector != 512 && sector != 4096) {
			return record, errors.New("reboot image geometry unknown")
		}
		record.Images = append(record.Images, rebootImage{Path: image, Identity: key, Sector: sector})
	}
	if len(record.Images) < 4 || len(record.Images) > 32 {
		return record, errors.New("reboot fixture set incomplete")
	}
	tasks, err := manager.List()
	if err != nil {
		return record, err
	}
	for _, task := range tasks {
		if task.State == "failed" {
			for _, step := range task.Steps {
				if strings.Contains(step.Error, "injected-grow-failure") {
					record.FailedTask = task.ID
				}
			}
		}
	}
	if record.FailedTask == "" {
		return record, errors.New("no persisted partial grow failure to verify after reboot")
	}
	encoded, err := json.Marshal(record)
	if err != nil {
		return record, err
	}
	file, err := os.OpenFile(raidRebootRecord, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return record, err
	}
	_, err = file.Write(encoded)
	if err == nil {
		err = file.Sync()
	}
	file.Close()
	return record, err
}

func readRaidBootRecord() (raidBootRecord, error) {
	info, err := os.Lstat(raidRebootRecord)
	if err != nil {
		return raidBootRecord{}, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > 32768 {
		return raidBootRecord{}, errors.New("unsafe reboot record")
	}
	raw, err := os.ReadFile(raidRebootRecord)
	if err != nil {
		return raidBootRecord{}, err
	}
	var record raidBootRecord
	if err = json.Unmarshal(raw, &record); err != nil {
		return record, err
	}
	if !regexp.MustCompile(`^/dev/md[0-9]+$`).MatchString(record.MDPath) || len(record.Images) < 4 || len(record.Images) > 32 || record.File != "sentinel-"+record.FSUUID || !strings.HasPrefix(record.Mount, "/mnt/") {
		return record, errors.New("invalid reboot record")
	}
	return record, nil
}

// The temporary boot hook only reattaches the exact enrolled test images,
// before native S10mdadm and S11fstab. It does not assemble, mount or replay.
func restoreRaidReboot(ctx context.Context) (map[string]any, error) {
	record, err := readRaidBootRecord()
	if err != nil {
		return nil, err
	}
	devices := []string{}
	for _, image := range record.Images {
		key, err := labsource.VerifyImage(image.Path)
		if err != nil || key != image.Identity {
			return nil, errors.New("boot image enrollment changed")
		}
		attached, err := run(ctx, nil, "losetup", "-j", image.Path)
		if err != nil {
			return nil, err
		}
		device := ""
		if attached != "" {
			if strings.Count(attached, "\n") != 0 {
				return nil, errors.New("boot image has multiple mappings")
			}
			device = strings.SplitN(attached, ":", 2)[0]
		} else {
			device, err = run(ctx, nil, "losetup", "--find", "--show", "--partscan", "--sector-size", strconv.FormatUint(image.Sector, 10), image.Path)
			if err != nil {
				return nil, err
			}
		}
		if !regexp.MustCompile(`^/dev/loop[0-9]+$`).MatchString(device) {
			return nil, errors.New("invalid boot loop device")
		}
		actual, err := labsource.Verify(filepath.Base(device))
		if err != nil || actual != image.Identity {
			return nil, errors.New("boot loop identity mismatch")
		}
		devices = append(devices, device)
	}
	return map[string]any{"status": "passed", "scope": "reattach registered images only; native system services assemble and mount", "devices": devices}, nil
}

func verifyRaidReboot(ctx context.Context, cleanup bool) (map[string]any, error) {
	record, err := readRaidBootRecord()
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if err != nil {
		return nil, err
	}
	bootID := strings.TrimSpace(string(raw))
	if bootID == record.BootID {
		return nil, errors.New("VM has not rebooted")
	}
	reader := inventory.New(inventory.SystemHost{})
	array, err := readProbeArray(ctx, reader, record.MDPath)
	if err != nil {
		return nil, err
	}
	if array.Identity.UUID != record.ArrayUUID || array.Details["filesystemUUID"] != record.FSUUID || !sameProbePaths(array.Mounts, []string{record.Mount}) {
		return nil, errors.New("native boot array, UUID or mount mismatch")
	}
	data, err := os.ReadFile(filepath.Join(record.Mount, record.File))
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != record.Hash {
		return nil, errors.New("reboot file content changed")
	}
	manager := execution.New(reader, "/etc/quickstart/storage/raid-lab-tasks-3d0a")
	failed, err := manager.Get(record.FailedTask)
	if err != nil || failed.State != "failed" {
		return nil, errors.New("partial failure task did not survive reboot")
	}
	result := map[string]any{"status": "passed", "scope": "actual VM reboot; native S10mdadm config assembly and native S11fstab UUID mount; preserved failed task; no task replay", "bootIDBefore": record.BootID, "bootIDAfter": bootID, "array": array, "fileSHA256": record.Hash, "failedTask": failed}
	if !cleanup {
		return result, nil
	}
	snapshot := reader.Snapshot(ctx, true)
	members := []string{}
	targets := []probeTarget{{array.CurrentPath, "array"}}
	for _, id := range array.Parents {
		part, ok := snapshot.Resource(id)
		if !ok || len(part.Parents) != 1 {
			return result, errors.New("cleanup boot member missing")
		}
		parent, ok := snapshot.Resource(part.Parents[0])
		if !ok || !strings.HasPrefix(parent.Identity.Key, "test-image:") {
			return result, errors.New("cleanup boot parent not owned")
		}
		members = append(members, part.CurrentPath)
		targets = append(targets, probeTarget{part.CurrentPath, "array"})
	}
	body := map[string]any{"path": record.MDPath, "mountPath": record.Mount, "members": members}
	task, err := runApprovedProbe(ctx, reader, manager, "raid/delete", body, targets, []string{"raid"}, nil, func(taskCtx context.Context) error {
		raw, _ := json.Marshal(body)
		_, err := service.RaidPostDelete(taskCtx, httptest.NewRequest("POST", "/raid/delete/", bytes.NewReader(raw)))
		return err
	})
	result["cleanupTask"] = task
	return result, err
}
