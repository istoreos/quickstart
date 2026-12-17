package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/ext4"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/labsource"
)

type faultProvider struct {
	ext4.System
	fault  string
	writes []string
}

func (p *faultProvider) RunBlock(ctx context.Context, phase, tool string, source ext4.BlockIntent, args ...string) error {
	p.writes = append(p.writes, tool)
	if p.fault == "mkfs" && tool == "mkfs.ext4" {
		return errors.New("LAB_INJECTED_MKFS_FAILURE: no mkfs command was launched")
	}
	return p.System.RunBlock(ctx, phase, tool, source, args...)
}
func (p *faultProvider) Mount(ctx context.Context, r inventory.Resource, path string) error {
	p.writes = append(p.writes, "mount")
	if p.fault == "mount" {
		return errors.New("LAB_INJECTED_MOUNT_FAILURE: actual mkfs completed; mount syscall was not launched")
	}
	return p.System.Mount(ctx, r, path)
}
func faultCase(ctx context.Context, phase string) {
	caseName := "m03-3d0a-fault-" + phase
	path := filepath.Join(labsource.BaseDir, caseName+".img")
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	must(err)
	must(file.Truncate(128 * 1024 * 1024))
	must(file.Sync())
	must(file.Close())
	must(labsource.Enroll(path))
	device := output(ctx, "losetup", "--find", "--show", "--partscan", path)
	reader := inventory.New(inventory.SystemHost{})
	disk := ownedDisk(reader, ctx, device)
	tasks := execution.New(reader, "/etc/quickstart/storage/ext4-lab-tasks-3d0a")
	provider := &faultProvider{fault: phase}
	service := ext4.New(reader, tasks, provider)
	target := "/mnt/quickstart-" + caseName
	preview, err := service.Preflight(ctx, []ext4.Draft{{Kind: "prepare-ext4-disk", ResourceID: disk.ID, MountPoint: target}}, true)
	must(err)
	task, err := service.Apply(ctx, preview.Plan, "ext4-lab-"+caseName, preview.Confirmation, true, true)
	must(err)
	task, _ = waitTask(ctx, tasks, task)
	if task.State != "failed" {
		must(fmt.Errorf("injected failure not retained: %s", task.State))
	}
	calls := strings.Join(provider.writes, ",")
	if phase == "mkfs" && strings.Contains(calls, "mount") {
		must(fmt.Errorf("continued to mount after failed format"))
	}
	count := len(provider.writes)
	replay, err := service.Apply(ctx, preview.Plan, "ext4-lab-"+caseName, preview.Confirmation, true, true)
	must(err)
	if replay.ID != task.ID || len(provider.writes) != count {
		must(fmt.Errorf("failed plan replay performed writes"))
	}
	part := partition(reader, ctx, disk.ID, 1)
	nextKind := "format-ext4"
	if phase == "mount" {
		nextKind = "mount-existing-ext4"
	}
	recovery := ext4.New(reader, tasks, ext4.System{})
	next, err := recovery.Preflight(ctx, []ext4.Draft{{Kind: nextKind, ResourceID: part.ID, MountPoint: target}}, true)
	must(err)
	var recovered execution.Task
	if phase == "mount" {
		recovered, err = recovery.Apply(ctx, next.Plan, "ext4-lab-recover-"+caseName, "", true, true)
		must(err)
		recovered, err = waitTask(ctx, tasks, recovered)
		must(err)
		for _, step := range next.Steps {
			if strings.Contains(step, "格式化") {
				must(fmt.Errorf("mount-only recovery contained formatting"))
			}
		}
	}
	must(json.NewEncoder(os.Stdout).Encode(map[string]any{"status": "passed", "scope": "real registered loop partition creation; provider injects stated failure; production task and recovery paths", "phase": phase, "image": path, "device": device, "writes": provider.writes, "failedTask": task, "retrySameTaskID": replay.ID, "recoveryKind": nextKind, "freshPreflight": next, "recoveredTask": recovered}))
}
