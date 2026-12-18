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
	"github.com/istoreos/quickstart/backend/modules/raid/mdadmconfig"
	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/ext4"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/labsource"
	"github.com/istoreos/quickstart/backend/modules/storage/raidexec"
	"github.com/istoreos/quickstart/backend/service"
)

// A missing RAID0 member cannot be assembled. Exercise the real service's
// masked assembly failure, then restore the exact fixture and explicitly
// approve a separate recovery task; no forced assembly or data rewriting.
func autofixMissingProbe(ctx context.Context) (map[string]any, error) {
	beforeHash, err := configHash()
	if err != nil {
		return nil, err
	}
	parts, pins, err := memberFixtures(ctx, 2)
	if err != nil {
		return nil, err
	}
	for _, pin := range pins {
		pin.Close()
	}
	roots := []string{strings.TrimSuffix(parts[0], "p1"), strings.TrimSuffix(parts[1], "p1")}
	reader := inventory.New(inventory.SystemHost{})
	manager := execution.New(reader, "/etc/quickstart/storage/raid-lab-tasks-3d0a")
	body := map[string]any{"level": "raid0", "devicePaths": roots}
	var response *models.NasDiskPartitionFormatResponse
	createTask, err := runApprovedProbe(ctx, reader, manager, "raid/create", body, []probeTarget{{roots[0], "erase"}, {roots[1], "erase"}}, []string{"raid", "partition", "raid:raid0", "ext4", "ext4-mount", "mount", "persistent-mount"}, nil, func(taskCtx context.Context) error {
		raw, _ := json.Marshal(body)
		var err error
		response, err = service.RaidPostCreate(taskCtx, httptest.NewRequest("POST", "/raid/create/", bytes.NewReader(raw)))
		return err
	})
	result := map[string]any{"createTask": createTask, "status": "failed", "scope": "real production Autofix missing-member failure and explicit recovery after reattaching the same enrolled image; no forced assembly"}
	if err != nil {
		return result, err
	}
	if response == nil || response.Result == nil {
		return result, errors.New("missing create result")
	}
	partition := response.Result
	array, err := readProbeArray(ctx, reader, partition.Path)
	if err != nil {
		return result, err
	}
	wantedUUID, err := mdadmconfig.NormalizeUUID(array.Identity.UUID)
	if err != nil {
		return result, err
	}
	data := []byte("M04 RAID0 missing-member restore preserves actual EXT4 data\n")
	fileName := "missing-member-" + partition.UUID
	file, err := os.OpenFile(filepath.Join(partition.MountPoint, fileName), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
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
	system := ext4.System{}
	if err = system.Fstab(ctx, partition.UUID, partition.MountPoint, false); err != nil {
		return result, err
	}
	if err = system.Unmount(ctx, partition.MountPoint); err != nil {
		return result, err
	}
	array, err = readProbeArray(ctx, reader, partition.Path)
	if err != nil {
		return result, err
	}
	handles, err := raidexec.NewHandles()
	if err != nil {
		return result, err
	}
	md, err := handles.Pin(ctx, reader, array, false)
	if err != nil {
		handles.Close()
		return result, err
	}
	err = md.StopMD(ctx)
	handles.Close()
	if err != nil {
		return result, err
	}
	if _, err = labsource.Verify(filepath.Base(roots[1])); err != nil {
		return result, err
	}
	image := filepath.Join(labsource.BaseDir, "m04-3d0a-members-1.img")
	raw, err := os.ReadFile("/sys/class/block/" + filepath.Base(roots[1]) + "/loop/backing_file")
	if err != nil || strings.TrimSpace(string(raw)) != image {
		return result, errors.New("detach fixture origin changed")
	}
	raw, err = os.ReadFile("/sys/class/block/" + filepath.Base(roots[1]) + "/queue/logical_block_size")
	if err != nil {
		return result, err
	}
	sector := strings.TrimSpace(string(raw))
	if sector != "512" && sector != "4096" {
		return result, errors.New("detach fixture geometry unknown")
	}
	if _, err = run(ctx, nil, "losetup", "--detach", roots[1]); err != nil {
		return result, err
	}
	autoTargets, err := ownedRecoveryTargets(ctx, reader, wantedUUID)
	if err != nil || len(autoTargets) != 1 {
		return result, errors.New("missing-member discovery scope is not one owned member")
	}
	failed, taskErr := runApprovedProbe(ctx, reader, manager, "raid/autofix", map[string]any{}, autoTargets, []string{"raid"}, nil, func(taskCtx context.Context) error { _, err := service.RaidAutoFix(taskCtx); return err })
	result["missingMemberTask"] = failed
	if taskErr == nil || failed.State != "failed" {
		return result, errors.New("missing RAID0 member falsely reported recovered")
	}
	partial := false
	for _, step := range failed.Steps {
		if strings.Contains(step.Error, "PARTIAL_RAID_AUTOFIX") {
			partial = true
		}
	}
	if !partial {
		return result, errors.New("unverified activation did not retain its partial recovery result")
	}
	// Retire only the inactive slot created by this failed assembly. No member
	// metadata is cleared. Refuse any other UUID, mounted state or source.
	base := filepath.Join("/sys/class/block", filepath.Base(partition.Path))
	if _, statErr := os.Stat(base); statErr == nil {
		state, err := os.ReadFile(filepath.Join(base, "md/array_state"))
		if err != nil {
			return result, err
		}
		status := strings.TrimSpace(string(state))
		if status != "inactive" && status != "clear" {
			return result, errors.New("failed recovery unexpectedly active")
		}
		slaves, err := os.ReadDir(filepath.Join(base, "slaves"))
		if err != nil {
			return result, err
		}
		for _, slave := range slaves {
			if slave.Name() != filepath.Base(parts[0]) {
				return result, errors.New("inactive slot contains an unowned member")
			}
		}
		if status == "inactive" {
			raw, err := os.ReadFile(filepath.Join(base, "md/uuid"))
			if err != nil {
				return result, err
			}
			uuid, err := mdadmconfig.NormalizeUUID(string(raw))
			if err != nil || uuid != wantedUUID {
				return result, errors.New("inactive slot UUID changed")
			}
		}
		if _, err = run(ctx, nil, "mdadm", "--stop", partition.Path); err != nil {
			return result, err
		}
	} else if !os.IsNotExist(statErr) {
		return result, statErr
	}
	device, err := run(ctx, nil, "losetup", "--find", "--show", "--partscan", "--sector-size", sector, image)
	if err != nil {
		return result, err
	}
	if _, err = labsource.Verify(filepath.Base(device)); err != nil {
		return result, err
	}
	autoTargets, err = ownedRecoveryTargets(ctx, reader, wantedUUID)
	if err != nil || len(autoTargets) != 2 {
		return result, errors.New("restored member set is not exactly two owned sources")
	}
	recovered, err := runApprovedProbe(ctx, reader, manager, "raid/autofix", map[string]any{}, autoTargets, []string{"raid"}, nil, func(taskCtx context.Context) error { _, err := service.RaidAutoFix(taskCtx); return err })
	result["restoredMemberTask"] = recovered
	if err != nil {
		return result, err
	}
	array, err = readProbeArray(ctx, reader, partition.Path)
	if err != nil {
		return result, err
	}
	if array.Details["filesystemUUID"] != partition.UUID {
		return result, errors.New("recovery changed filesystem identity")
	}
	if len(array.Mounts) == 0 {
		if err = system.CheckMount(ctx, ext4.MountIntent{UUID: partition.UUID, Source: partition.Path, Target: partition.MountPoint}); err != nil {
			return result, err
		}
		if err = system.Mount(ctx, array, partition.MountPoint); err != nil {
			return result, err
		}
	} else if !sameProbePaths(array.Mounts, []string{partition.MountPoint}) {
		return result, errors.New("recovery mounted an unexpected target")
	}
	actual, err := os.ReadFile(filepath.Join(partition.MountPoint, fileName))
	if err != nil || !bytes.Equal(actual, data) {
		return result, errors.New("restored file data differs")
	}
	sum := sha256.Sum256(actual)
	result["fileSHA256"] = hex.EncodeToString(sum[:])
	snapshot := reader.Snapshot(ctx, true)
	members := []string{}
	targets := []probeTarget{{partition.Path, "array"}}
	for _, id := range array.Parents {
		r, ok := snapshot.Resource(id)
		if !ok {
			return result, errors.New("restored array member missing")
		}
		members = append(members, r.CurrentPath)
		targets = append(targets, probeTarget{r.CurrentPath, "array"})
	}
	deleteBody := map[string]any{"path": partition.Path, "mountPath": partition.MountPoint, "members": members}
	cleanup, err := runApprovedProbe(ctx, reader, manager, "raid/delete", deleteBody, targets, []string{"raid"}, nil, func(taskCtx context.Context) error {
		raw, _ := json.Marshal(deleteBody)
		_, err := service.RaidPostDelete(taskCtx, httptest.NewRequest("POST", "/raid/delete/", bytes.NewReader(raw)))
		return err
	})
	result["cleanupTask"] = cleanup
	if err != nil {
		return result, err
	}
	afterHash, err := configHash()
	if err != nil || afterHash != beforeHash {
		return result, errors.New("unrelated saved config changed")
	}
	result["status"] = "passed"
	result["configHashBefore"] = beforeHash
	result["configHashAfter"] = afterHash
	return result, nil
}

func ownedRecoveryTargets(ctx context.Context, reader *inventory.Collector, wanted string) ([]probeTarget, error) {
	targets := []probeTarget{}
	snapshot := reader.Snapshot(ctx, true)
	for _, r := range snapshot.Resources {
		if r.Kind == "md" {
			return nil, errors.New("recovery probe requires no active or ambiguous arrays")
		}
		if r.Filesystem != "linux_raid_member" {
			continue
		}
		uuid, err := mdadmconfig.NormalizeUUID(r.Details["filesystemUUID"])
		if err != nil || uuid != wanted || len(r.Parents) != 1 {
			return nil, errors.New("unexpected recovery member")
		}
		parent, ok := snapshot.Resource(r.Parents[0])
		if !ok {
			return nil, errors.New("recovery member parent missing")
		}
		raw, err := os.ReadFile("/sys/class/block/" + filepath.Base(parent.CurrentPath) + "/loop/backing_file")
		if err != nil {
			return nil, err
		}
		name := filepath.Base(strings.TrimSpace(string(raw)))
		if name != "m04-3d0a-members-0.img" && name != "m04-3d0a-members-1.img" {
			return nil, errors.New("recovery member outside exact fixture set")
		}
		if _, err = labsource.Verify(filepath.Base(parent.CurrentPath)); err != nil {
			return nil, err
		}
		targets = append(targets, probeTarget{r.CurrentPath, "array"})
	}
	return targets, nil
}
