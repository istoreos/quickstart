package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/istoreos/quickstart/backend/service"
	"github.com/istoreos/quickstart/backend/utils"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/istoreos/quickstart/backend/modules/raid/mdadmconfig"
	"github.com/istoreos/quickstart/backend/modules/raid/writecommands"
	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/raidexec"
	"golang.org/x/sys/unix"
)

func readProbeArray(ctx context.Context, reader *inventory.Collector, path string) (inventory.Resource, error) {
	for _, r := range reader.Snapshot(ctx, true).Resources {
		if r.Kind == "md" && r.CurrentPath == path {
			return r, nil
		}
	}
	return inventory.Resource{}, errors.New("probe array absent")
}
func waitProbeSync(ctx context.Context, path string) error {
	deadline := time.Now().Add(30 * time.Second)
	for {
		raw, err := os.ReadFile(filepath.Join("/sys/class/block", filepath.Base(path), "md/sync_action"))
		if err != nil {
			return err
		}
		if strings.TrimSpace(string(raw)) == "idle" {
			return nil
		}
		if time.Now().After(deadline) {
			return errors.New("probe synchronization timeout")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
}
func probeArrayData(expected inventory.Resource, write bool) (string, error) {
	flags := unix.O_RDONLY | unix.O_NOFOLLOW | unix.O_CLOEXEC
	if write {
		flags = unix.O_RDWR | unix.O_NOFOLLOW | unix.O_CLOEXEC
	}
	fd, err := unix.Open(expected.CurrentPath, flags, 0)
	if err != nil {
		return "", err
	}
	file := os.NewFile(uintptr(fd), expected.CurrentPath)
	defer file.Close()
	var stat unix.Stat_t
	if err = unix.Fstat(fd, &stat); err != nil {
		return "", err
	}
	majorMinor := fmt.Sprintf("%d:%d", unix.Major(uint64(stat.Rdev)), unix.Minor(uint64(stat.Rdev)))
	if stat.Mode&unix.S_IFMT != unix.S_IFBLK || majorMinor != expected.Details["majorMinor"] {
		return "", errors.New("sentinel block source changed")
	}
	raw, err := os.ReadFile(filepath.Join("/sys/dev/block", majorMinor, "md/uuid"))
	if err != nil {
		return "", err
	}
	actual, err := mdadmconfig.NormalizeUUID(string(raw))
	if err != nil {
		return "", err
	}
	wanted, err := mdadmconfig.NormalizeUUID(expected.Identity.UUID)
	if err != nil || actual != wanted {
		return "", errors.New("sentinel array UUID changed")
	}
	hash := sha256.New()
	for _, sample := range []struct {
		offset int64
		size   int
	}{{0, 6 * 1024 * 1024}, {32 * 1024 * 1024, 256 * 1024}} {
		data := make([]byte, sample.size)
		if write {
			pattern := bytes.Repeat([]byte("quickstart-m04-owned-raid-data\n"), sample.size/28+1)
			copy(data, pattern)
			if _, err = file.WriteAt(data, sample.offset); err != nil {
				return "", err
			}
			if err = file.Sync(); err != nil {
				return "", err
			}
		}
		if _, err = file.ReadAt(data, sample.offset); err != nil {
			return "", err
		}
		hash.Write(data)
	}
	sum := hash.Sum(nil)
	return hex.EncodeToString(sum), nil
}
func memberSessionProbe(ctx context.Context, level string, faultGrow bool) (map[string]any, error) {
	beforeHash, err := configHash()
	if err != nil {
		return nil, err
	}
	md := "/dev/md124"
	config, err := os.ReadFile("/etc/config/mdadm")
	if err != nil {
		return nil, err
	}
	if strings.Contains(string(config), md) {
		return nil, errors.New("probe MD configured")
	}
	for _, entry := range []string{md, "/sys/class/block/md124"} {
		if _, err = os.Lstat(entry); !os.IsNotExist(err) {
			return nil, errors.New("probe MD occupied")
		}
	}
	count := 2
	if level == "raid5" {
		count = 3
	}
	members, preparationPins, err := memberFixtures(ctx, count+1)
	if err != nil {
		return nil, err
	}
	for _, pin := range preparationPins {
		pin.Close()
	}
	roots := []string{}
	for _, member := range members {
		roots = append(roots, strings.TrimSuffix(member, "p1"))
	}
	reader := inventory.New(inventory.SystemHost{})
	manager := execution.New(reader, "/etc/quickstart/storage/raid-lab-tasks-3d0a")
	tasks := []execution.Task{}
	hashes := map[string]string{}
	fail := func(err error) (map[string]any, error) {
		return map[string]any{"status": "failed", "scope": "native session member lifecycle only; no production facade/config/EXT4 integration", "tasks": tasks, "hashes": hashes}, err
	}
	createdParts := make(chan []string, 1)
	createTargets := []probeTarget{}
	for _, root := range roots[:count] {
		createTargets = append(createTargets, probeTarget{root, "erase"})
	}
	task, err := runSessionProbe(ctx, reader, manager, "raid/create", map[string]any{"level": level, "devicePaths": roots[:count]}, createTargets, []string{"raid", "partition", "raid:" + level, "ext4", "ext4-mount", "mount", "persistent-mount"}, nil, func(taskCtx context.Context, s *raidexec.Session) error {
		parts := []string{}
		for _, root := range roots[:count] {
			if err := s.Erase(taskCtx, root); err != nil {
				return err
			}
			part, err := s.MakeRaidPart(taskCtx, root)
			if err != nil {
				return err
			}
			parts = append(parts, part)
		}
		if err := s.CreateArray(taskCtx, md, writecommands.NormalizeLevel(level), parts); err != nil {
			return err
		}
		createdParts <- parts
		return nil
	})
	tasks = append(tasks, task)
	if err != nil {
		return fail(err)
	}
	parts := <-createdParts
	if err = waitProbeSync(ctx, md); err != nil {
		return fail(err)
	}
	array, err := readProbeArray(ctx, reader, md)
	if err != nil {
		return fail(err)
	}
	hashes["before-add"], err = probeArrayData(array, true)
	if err != nil {
		return fail(err)
	}
	if faultGrow {
		tool, err := exec.LookPath("mdadm")
		if err != nil {
			return fail(err)
		}
		dir, err := os.MkdirTemp("/tmp", "quickstart-m04-grow-fault-")
		if err != nil {
			return fail(err)
		}
		defer os.RemoveAll(dir)
		script := "#!/bin/sh\nif [ \"$1\" = --grow ] || [ \"$1\" = -G ]; then echo injected-grow-failure >&2; exit 91; fi\nexec " + utils.ShellQuote(tool) + " \"$@\"\n"
		if err = os.WriteFile(filepath.Join(dir, "mdadm"), []byte(script), 0700); err != nil {
			return fail(err)
		}
		oldPath := os.Getenv("PATH")
		if err = os.Setenv("PATH", dir+":"+oldPath); err != nil {
			return fail(err)
		}
		defer os.Setenv("PATH", oldPath)
		key := "m04-grow-failure-" + strings.ReplaceAll(array.Identity.UUID, "-", "")
		faultCtx := context.WithValue(ctx, probeKey{}, key)
		body := map[string]any{"path": md, "memberPath": roots[count]}
		failedTask, taskErr := runApprovedProbe(faultCtx, reader, manager, "raid/add", body, []probeTarget{{md, "array"}, {roots[count], "erase"}}, []string{"raid", "partition"}, nil, func(taskCtx context.Context) error {
			raw, _ := json.Marshal(body)
			_, callErr := service.RaidPostAdd(taskCtx, httptest.NewRequest("POST", "/raid/add/", bytes.NewReader(raw)))
			return callErr
		})
		tasks = append(tasks, failedTask)
		if taskErr == nil || failedTask.State != "failed" {
			return fail(errors.New("injected grow failure was reported as success"))
		}
		partial := false
		clears := 0
		for _, step := range failedTask.Steps {
			if strings.Contains(step.Error, "PARTIAL_RAID_ADD") {
				partial = true
			}
			if step.Name == "清除已确认来源前32MiB签名区域" {
				clears += step.CommandsSucceeded
			}
		}
		if !partial || clears != 1 {
			return fail(errors.New("partial result or exact once member erase was lost"))
		}
		array, err = readProbeArray(ctx, reader, md)
		if err != nil {
			return fail(err)
		}
		if len(array.Parents) != count+1 || array.Details["mdRaidDevices"] != strconv.Itoa(count) {
			return fail(errors.New("failed grow did not retain added spare and original configured count"))
		}
		hashes["after-failed-grow"], err = probeArrayData(array, false)
		if err != nil {
			return fail(err)
		}
		if hashes["after-failed-grow"] != hashes["before-add"] {
			return fail(errors.New("existing logical data changed after failed grow"))
		}
		replayCalled := false
		replay, err := execution.New(reader, "/etc/quickstart/storage/raid-lab-tasks-3d0a").Submit(ctx, failedTask.Plan, key, true, []execution.Step{{Name: "must never replay", Run: func(context.Context) error { replayCalled = true; return nil }}})
		if err != nil || replay.ID != failedTask.ID || replayCalled || replay.State != "failed" {
			return fail(errors.New("failed task replay reran or lost its result"))
		}
		if _, err = manager.Preflight(ctx, failedTask.Plan.Request, true); err == nil {
			return fail(errors.New("a new erase plan accepted the already joined member"))
		}
		parts = append(parts, roots[count]+"p1")
		cleanup, err := cleanupProbeArray(ctx, array, parts)
		if err != nil {
			return fail(err)
		}
		return map[string]any{"status": "passed", "scope": "real production Add facade with native successful member join and injected grow-only exit 91; actual block state/data, persistent failed-task replay and refusal to erase joined member verified", "tasks": tasks, "hashes": hashes, "clears": clears, "replayTask": replay, "replayExecuted": replayCalled, "newErasePlanRejected": true, "cleanup": cleanup}, nil
	}
	addedPart := make(chan string, 1)
	task, err = runSessionProbe(ctx, reader, manager, "raid/add", map[string]any{"path": md, "memberPath": roots[count]}, []probeTarget{{md, "array"}, {roots[count], "erase"}}, []string{"raid", "partition"}, nil, func(taskCtx context.Context, s *raidexec.Session) error {
		count, err := s.ActiveDeviceCount(taskCtx, md)
		if err != nil {
			return err
		}
		if err = s.Erase(taskCtx, roots[count]); err != nil {
			return err
		}
		part, err := s.MakeRaidPart(taskCtx, roots[count])
		if err != nil {
			return err
		}
		if _, err = s.Add(taskCtx, md, part); err != nil {
			return err
		}
		if err = s.Grow(taskCtx, md, count+1); err != nil {
			return err
		}
		addedPart <- part
		return nil
	})
	tasks = append(tasks, task)
	if err != nil {
		return fail(err)
	}
	part := <-addedPart
	parts = append(parts, part)
	if err = waitProbeSync(ctx, md); err != nil {
		return fail(err)
	}
	array, err = readProbeArray(ctx, reader, md)
	if err != nil {
		return fail(err)
	}
	hashes["after-grow"], err = probeArrayData(array, false)
	if err != nil {
		return fail(err)
	}
	task, err = runSessionProbe(ctx, reader, manager, "raid/remove", map[string]any{"path": md, "memberPath": part}, []probeTarget{{md, "array"}, {part, "array"}}, []string{"raid"}, nil, func(taskCtx context.Context, s *raidexec.Session) error { return s.Remove(taskCtx, md, part) })
	tasks = append(tasks, task)
	if err != nil {
		return fail(err)
	}
	array, err = readProbeArray(ctx, reader, md)
	if err != nil {
		return fail(err)
	}
	hashes["after-remove"], err = probeArrayData(array, false)
	if err != nil {
		return fail(err)
	}
	task, err = runSessionProbe(ctx, reader, manager, "raid/recover", map[string]any{"path": md, "memberPath": roots[count], "checkRaidPartition": true}, []probeTarget{{md, "array"}, {roots[count], "array"}}, []string{"raid"}, map[string]string{"existingRaidMember": roots[count]}, func(taskCtx context.Context, s *raidexec.Session) error { return s.Recover(taskCtx, md, part) })
	tasks = append(tasks, task)
	if err != nil {
		return fail(err)
	}
	if err = waitProbeSync(ctx, md); err != nil {
		return fail(err)
	}
	array, err = readProbeArray(ctx, reader, md)
	if err != nil {
		return fail(err)
	}
	hashes["after-existing-member-recovery"], err = probeArrayData(array, false)
	if err != nil {
		return fail(err)
	}
	for phase, hash := range hashes {
		if hash != hashes["before-add"] {
			return fail(errors.New("logical data changed at " + phase))
		}
	}
	cleanup, err := cleanupProbeArray(ctx, array, parts)
	if err != nil {
		return fail(err)
	}
	afterHash, err := configHash()
	if err != nil || afterHash != beforeHash {
		return fail(errors.New("system configuration changed"))
	}
	return map[string]any{"status": "passed", "scope": "native session create/add/grow/remove/existing-member recover on registered images, with actual logical-data hash preservation; no production facade/config/EXT4 integration yet", "level": level, "tasks": tasks, "hashes": hashes, "arrayBeforeExplicitCleanup": array, "cleanup": cleanup, "systemConfigHashBefore": beforeHash, "systemConfigHashAfter": afterHash}, nil
}
