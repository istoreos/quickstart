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
	"strings"

	"github.com/istoreos/quickstart/backend/models"
	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/ext4"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/service"
)

// Uses the real legacy facades, including the actual configuration transaction.
// Only newly created, enrolled fixtures are selected. It never restarts mdadm.
func facadeProbe(ctx context.Context, autofix bool, level string, leaveForReboot bool) (map[string]any, error) {
	beforeHash, err := configHash()
	if err != nil {
		return nil, err
	}
	count := 2
	if level == "raid5" {
		count = 3
	}
	if level == "raid6" || level == "raid10" {
		count = 4
	}
	members, pins, err := memberFixtures(ctx, count)
	if err != nil {
		return nil, err
	}
	for _, pin := range pins {
		pin.Close()
	}
	roots := []string{}
	targets := []probeTarget{}
	for _, part := range members {
		root := strings.TrimSuffix(part, "p1")
		roots = append(roots, root)
		targets = append(targets, probeTarget{root, "erase"})
	}
	reader := inventory.New(inventory.SystemHost{})
	manager := execution.New(reader, "/etc/quickstart/storage/raid-lab-tasks-3d0a")
	body := map[string]any{"level": level, "devicePaths": roots}
	var response *models.NasDiskPartitionFormatResponse
	createTask, err := runApprovedProbe(ctx, reader, manager, "raid/create", body, targets, []string{"raid", "partition", "raid:" + map[string]string{"jbod": "linear", "raid0": "raid0", "raid1": "raid1", "raid5": "raid5", "raid6": "raid6", "raid10": "raid10"}[level], "ext4", "ext4-mount", "mount", "persistent-mount"}, nil, func(taskCtx context.Context) error {
		raw, _ := json.Marshal(body)
		var callErr error
		response, callErr = service.RaidPostCreate(taskCtx, httptest.NewRequest("POST", "/raid/create/", bytes.NewReader(raw)))
		return callErr
	})
	result := map[string]any{"scope": "real signed task and production legacy facade; actual MD config transaction; only owned enrolled images; no global service restart", "createTask": createTask, "systemConfigHashBefore": beforeHash}
	if err != nil {
		result["status"] = "failed"
		return result, err
	}
	if response == nil || response.Result == nil {
		return result, errors.New("create facade returned no partition")
	}
	partition := response.Result
	array, err := readProbeArray(ctx, reader, partition.Path)
	if err != nil {
		return result, err
	}
	if array.Filesystem != "ext4" || array.Details["filesystemUUID"] != partition.UUID || !sameProbePaths(array.Mounts, []string{partition.MountPoint}) {
		return result, errors.New("facade result differs from actual mounted filesystem")
	}
	snapshot := reader.Snapshot(ctx, true)
	actualMembers := []string{}
	for _, id := range array.Parents {
		r, ok := snapshot.Resource(id)
		if !ok {
			return result, errors.New("facade member missing")
		}
		actualMembers = append(actualMembers, r.CurrentPath)
	}
	if !sameStringsForProbe(actualMembers, members) {
		return result, errors.New("facade selected unapproved members")
	}
	data := []byte("quickstart M04 production facade mounted EXT4 data\n")
	file, err := os.OpenFile(filepath.Join(partition.MountPoint, "sentinel-"+partition.UUID), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return result, err
	}
	_, err = file.Write(data)
	if err == nil {
		err = file.Sync()
	}
	file.Close()
	if err != nil {
		return result, err
	}
	actual, err := os.ReadFile(filepath.Join(partition.MountPoint, "sentinel-"+partition.UUID))
	if err != nil {
		return result, err
	}
	if !bytes.Equal(data, actual) {
		return result, errors.New("facade file content mismatch")
	}
	sum := sha256.Sum256(actual)
	result["partition"] = partition
	result["fileSHA256"] = hex.EncodeToString(sum[:])
	result["arrayBeforeDelete"] = array
	if leaveForReboot {
		record, err := saveRaidReboot(ctx, reader, manager, array, partition, hex.EncodeToString(sum[:]))
		result["rebootRecord"] = record
		result["status"] = "prepared-for-reboot"
		return result, err
	}
	if autofix {
		// All real MD/member sources must be exactly this newly created array.
		// The saved, unrelated md0 record has no matching attached member and is
		// preserved by UUID. Never restart when another actual array is present.
		expectedUUID := strings.ReplaceAll(array.Identity.UUID, "-", "")
		autoTargets := []probeTarget{}
		for _, r := range snapshot.Resources {
			if r.Kind != "md" && r.Filesystem != "linux_raid_member" {
				continue
			}
			actualUUID := r.Identity.UUID
			if r.Kind != "md" {
				actualUUID = r.Details["filesystemUUID"]
			}
			normalized := strings.ReplaceAll(strings.ReplaceAll(actualUUID, "-", ""), ":", "")
			if normalized != expectedUUID {
				return result, errors.New("autofix test refuses another actual array/member")
			}
			if r.Kind != "md" && !sameStringsForProbe([]string{r.CurrentPath}, []string{members[0]}) && !sameStringsForProbe([]string{r.CurrentPath}, []string{members[1]}) {
				return result, errors.New("autofix member is not an enrolled fixture")
			}
			autoTargets = append(autoTargets, probeTarget{r.CurrentPath, "array"})
		}
		if len(autoTargets) != 3 {
			return result, errors.New("autofix test scope incomplete")
		}
		system := ext4.System{}
		if err = system.Fstab(ctx, partition.UUID, partition.MountPoint, false); err != nil {
			return result, err
		}
		if err = system.Unmount(ctx, partition.MountPoint); err != nil {
			return result, err
		}
		autoTask, autoErr := runApprovedProbe(ctx, reader, manager, "raid/autofix", map[string]any{}, autoTargets, []string{"raid"}, nil, func(taskCtx context.Context) error { _, callErr := service.RaidAutoFix(taskCtx); return callErr })
		result["autofixTask"] = autoTask
		if autoErr != nil {
			result["status"] = "failed"
			return result, autoErr
		}
		array, err = readProbeArray(ctx, reader, partition.Path)
		if err != nil {
			return result, err
		}
		if array.Details["filesystemUUID"] != partition.UUID || array.Identity.Key != snapshotArrayKey(snapshot, partition.Path) {
			return result, errors.New("autofix changed array or filesystem identity")
		}
		if err = system.CheckMount(ctx, ext4.MountIntent{UUID: partition.UUID, Source: partition.Path, Target: partition.MountPoint}); err != nil {
			return result, err
		}
		if err = system.Mount(ctx, array, partition.MountPoint); err != nil {
			return result, err
		}
		actual, err = os.ReadFile(filepath.Join(partition.MountPoint, "sentinel-"+partition.UUID))
		if err != nil {
			return result, err
		}
		if !bytes.Equal(actual, data) {
			return result, errors.New("autofix file hash mismatch")
		}
		result["filePreservedAfterActualServiceRestart"] = true
	}
	deleteBody := map[string]any{"path": partition.Path, "mountPath": partition.MountPoint, "members": actualMembers}
	deleteTargets := []probeTarget{{partition.Path, "array"}}
	for _, part := range actualMembers {
		deleteTargets = append(deleteTargets, probeTarget{part, "array"})
	}
	deleteTask, err := runApprovedProbe(ctx, reader, manager, "raid/delete", deleteBody, deleteTargets, []string{"raid"}, nil, func(taskCtx context.Context) error {
		raw, _ := json.Marshal(deleteBody)
		_, callErr := service.RaidPostDelete(taskCtx, httptest.NewRequest("POST", "/raid/delete/", bytes.NewReader(raw)))
		return callErr
	})
	result["deleteTask"] = deleteTask
	if err != nil {
		result["status"] = "failed"
		return result, err
	}
	// Production Delete is responsible for retiring its UUID mount entry.
	rawFstab, readErr := run(ctx, nil, "uci", "-q", "export", "fstab")
	if readErr != nil {
		return result, readErr
	}
	mounts, readErr := inventory.ParseFstab([]byte(rawFstab))
	if readErr != nil {
		return result, readErr
	}
	for _, mount := range mounts {
		if mount.UUID == partition.UUID && mount.Enabled != "0" {
			return result, errors.New("production Delete left its UUID mount enabled")
		}
	}
	afterHash, err := configHash()
	if err != nil {
		return result, err
	}
	result["systemConfigHashAfter"] = afterHash
	result["status"] = "passed"
	return result, nil
}

func sameStringsForProbe(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	set := map[string]int{}
	for _, s := range a {
		set[s]++
	}
	for _, s := range b {
		set[s]--
		if set[s] < 0 {
			return false
		}
	}
	return true
}

func snapshotArrayKey(s inventory.Snapshot, path string) string {
	for _, r := range s.Resources {
		if r.Kind == "md" && r.CurrentPath == path {
			return r.Identity.Key
		}
	}
	return ""
}
