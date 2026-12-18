package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/approved"
	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/labsource"
	"github.com/istoreos/quickstart/backend/modules/storage/raidexec"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
)

func diskSessionProbe(ctx context.Context, level string) (map[string]any, error) {
	createArray := level != ""
	count := 2
	if level == "5" {
		count = 3
	}
	if level == "6" || level == "10" {
		count = 4
	}
	wireLevel := "raid" + level
	kernelLevel := wireLevel
	if level == "linear" {
		wireLevel = "jbod"
		kernelLevel = "linear"
	}
	if !createArray {
		wireLevel = "raid1"
		kernelLevel = "raid1"
	}
	configBefore, err := configHash()
	if err != nil {
		return nil, err
	}
	_, preparationPins, err := memberFixtures(ctx, count)
	if err != nil {
		return nil, err
	}
	for _, pin := range preparationPins {
		pin.Close()
	}
	reader := inventory.New(inventory.SystemHost{})
	snapshot := reader.Snapshot(ctx, true)
	paths := []string{}
	targets := []writeguard.Target{}
	for _, resource := range snapshot.Resources {
		if resource.Kind != "disk" {
			continue
		}
		key, err := labsource.Verify(filepath.Base(resource.CurrentPath))
		if err != nil || key != resource.Identity.Key {
			continue
		}
		// This command accepts precisely the two existing member fixtures.
		for number := 0; number < count; number++ {
			image := filepath.Join(labsource.BaseDir, fmt.Sprintf("m04-3d0a-members-%d.img", number))
			backing, readErr := os.ReadFile("/sys/class/block/" + filepath.Base(resource.CurrentPath) + "/loop/backing_file")
			if readErr == nil && strings.TrimSpace(string(backing)) == image {
				paths = append(paths, resource.CurrentPath)
				targets = append(targets, writeguard.Target{ID: resource.ID, Mode: "erase"})
			}
		}
	}
	if len(paths) != count {
		return nil, errors.New("exact registered disk-session fixtures not found")
	}
	body, _ := json.Marshal(map[string]any{"level": wireLevel, "devicePaths": paths})
	digest := sha256.Sum256(body)
	parameters, _ := json.Marshal(map[string]string{"requestDigest": hex.EncodeToString(digest[:])})
	request := writeguard.Request{Action: "raid/create", Targets: targets, Capabilities: []string{"raid", "partition", "raid:" + kernelLevel, "ext4", "ext4-mount", "mount", "persistent-mount"}, Parameters: parameters}
	manager := execution.New(reader, "/etc/quickstart/storage/raid-lab-tasks-3d0a")
	plan, err := manager.Preflight(ctx, request, true)
	if err != nil {
		return nil, err
	}
	key := fmt.Sprintf("raid-disk-session-%d", time.Now().UnixNano())
	type result struct {
		parts           []string
		array           inventory.Resource
		duplicateCreate bool
	}
	prepared := make(chan result, 1)
	arrayPath := "/dev/md124"
	if createArray {
		config, readErr := os.ReadFile("/etc/config/mdadm")
		if readErr != nil {
			return nil, readErr
		}
		if strings.Contains(string(config), arrayPath) {
			return nil, errors.New("probe array path configured")
		}
		for _, entry := range []string{arrayPath, "/sys/class/block/md124"} {
			if _, statErr := os.Lstat(entry); !os.IsNotExist(statErr) {
				return nil, errors.New("probe array path occupied")
			}
		}
	}
	task, err := manager.Submit(ctx, plan, key, true, []execution.Step{{Name: "native RAID disk-session probe only", Run: func(taskCtx context.Context) error {
		session, err := raidexec.Open(approved.With(taskCtx, plan.Request, plan.Check, reader))
		if err != nil {
			return err
		}
		defer session.Close()
		parts := []string{}
		for _, path := range paths {
			if err = session.Erase(taskCtx, path); err != nil {
				return err
			}
		}
		for _, path := range paths {
			part, err := session.MakeRaidPart(taskCtx, path)
			if err != nil {
				return err
			}
			parts = append(parts, part)
		}
		if err = session.Erase(taskCtx, paths[0]); err == nil || !strings.Contains(err.Error(), "RAID_DISK_STAGE_INVALID") {
			return errors.New("disk session allowed repeated erase")
		}
		observed := result{parts: parts}
		if createArray {
			if err = session.CreateArray(taskCtx, arrayPath, level, parts); err != nil {
				return err
			}
			for _, r := range reader.Snapshot(taskCtx, true).Resources {
				if r.Kind == "md" && r.CurrentPath == arrayPath {
					observed.array = r
				}
			}
			if observed.array.ID == "" {
				return errors.New("created probe array not observed")
			}
			if err = session.CreateArray(taskCtx, arrayPath, level, parts); err == nil {
				return errors.New("session allowed duplicate array create")
			}
			observed.duplicateCreate = true
		}
		prepared <- observed
		return nil
	}}})
	if err != nil {
		return nil, err
	}
	for task.State == "queued" || task.State == "running" {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
		task, err = manager.Get(task.ID)
		if err != nil {
			return nil, err
		}
	}
	configAfter, err := configHash()
	if err != nil || configAfter != configBefore {
		return nil, errors.New("system configuration changed")
	}
	if task.State != "succeeded" {
		return map[string]any{"status": "failed", "task": task, "scope": "native session disk preparation only"}, errors.New(task.Error)
	}
	observed := <-prepared
	parts := observed.parts
	var cleanup map[string]any
	if createArray {
		cleanup, err = cleanupProbeArray(ctx, observed.array, parts)
		if err != nil {
			return map[string]any{"status": "failed", "task": task, "array": observed.array}, err
		}
	}
	actual := []inventory.Resource{}
	for _, r := range reader.Snapshot(ctx, true).Resources {
		for _, path := range append(append([]string{}, paths...), parts...) {
			if r.CurrentPath == path && (r.Kind == "disk" || r.Kind == "partition") {
				actual = append(actual, r)
			}
		}
	}
	return map[string]any{"status": "passed", "scope": "actual task manager plus original-approval RAID session on two owned disks; optional native RAID1 creation followed by explicit verified fixture cleanup; no EXT4/config integration yet", "task": task, "sources": paths, "members": parts, "duplicateEraseRejected": true, "array": observed.array, "duplicateCreateRejected": observed.duplicateCreate, "arrayCleanup": cleanup, "actualResources": actual, "systemConfigHashBefore": configBefore, "systemConfigHashAfter": configAfter}, nil
}
