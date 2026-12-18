package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/ext4"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/labsource"
)

type ordinaryOnly struct{ reader *inventory.Collector }

func (r ordinaryOnly) Snapshot(ctx context.Context, force bool) inventory.Snapshot {
	s := r.reader.Snapshot(ctx, force)
	for i := range s.Capabilities {
		if s.Capabilities[i].Feature == "lvm" || s.Capabilities[i].Feature == "thin" || s.Capabilities[i].Feature == "lighthost" {
			s.Capabilities[i].State = "missing"
			s.Capabilities[i].ReasonCode = "LAB_SIMULATED_ABSENCE"
		}
	}
	return s
}
func waitTask(ctx context.Context, tasks *execution.Manager, task execution.Task) (execution.Task, error) {
	for task.State == "queued" || task.State == "running" {
		select {
		case <-ctx.Done():
			return task, ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
		var err error
		task, err = tasks.Get(task.ID)
		if err != nil {
			return task, err
		}
	}
	if task.State != "succeeded" {
		return task, fmt.Errorf("task %s ended %s", task.ID, task.State)
	}
	return task, nil
}
func ownPartition(s inventory.Snapshot, record report) (inventory.Resource, inventory.Resource, error) {
	parent, ok := s.Resource(record.ResourceID)
	if !ok || !parent.Identity.Reliable || !strings.HasPrefix(parent.Identity.Key, "test-image:") || record.Image != filepath.Join(labsource.BaseDir, name+".img") || record.Mount != "/mnt/quickstart-"+name {
		return inventory.Resource{}, inventory.Resource{}, fmt.Errorf("test source ownership mismatch")
	}
	var part, fs inventory.Resource
	for _, r := range s.Resources {
		if r.Kind == "partition" && len(r.Parents) == 1 && r.Parents[0] == parent.ID {
			if part.ID != "" {
				return part, fs, fmt.Errorf("ambiguous test partition")
			}
			part = r
		}
	}
	for _, r := range s.Resources {
		if r.Kind == "filesystem" && len(r.Parents) == 1 && r.Parents[0] == part.ID {
			fs = r
		}
	}
	if !part.Identity.Reliable || !fs.Identity.Reliable || fs.Identity.UUID == "" || fs.Filesystem != "ext4" {
		return part, fs, fmt.Errorf("test filesystem identity unavailable")
	}
	return part, fs, nil
}
func preserve(ctx context.Context, recordPath string) {
	raw, err := os.ReadFile(recordPath)
	must(err)
	var record report
	must(json.Unmarshal(raw, &record))
	reader := ordinaryOnly{inventory.New(inventory.SystemHost{})}
	tasks := execution.New(reader, "/etc/quickstart/storage/ext4-lab-tasks-3d0a")
	service := ext4.New(reader, tasks, ext4.System{})
	part, fs, err := ownPartition(reader.Snapshot(ctx, true), record)
	must(err)
	if len(fs.Mounts) != 1 || fs.Mounts[0] != record.Mount {
		must(fmt.Errorf("test filesystem not at its exclusive mount"))
	}
	sentinel := filepath.Join(record.Mount, "m03-sentinel.txt")
	data := make([]byte, 64*1024)
	_, err = rand.Read(data)
	must(err)
	file, err := os.OpenFile(sentinel, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	must(err)
	_, err = file.Write(data)
	must(err)
	must(file.Sync())
	must(file.Close())
	sum := sha256.Sum256(data)
	before := hex.EncodeToString(sum[:])
	uuid := fs.Identity.UUID
	run := func(kind, key string) execution.Task {
		preview, err := service.Preflight(ctx, []ext4.Draft{{Kind: kind, ResourceID: part.ID, MountPoint: record.Mount}}, true)
		must(err)
		task, err := service.Apply(ctx, preview.Plan, key, preview.Confirmation, true, true)
		must(err)
		task, err = waitTask(ctx, tasks, task)
		must(err)
		return task
	}
	unmounted := run("unmount", "ext4-preserve-unmount-"+name)
	if _, err = os.ReadFile(sentinel); !os.IsNotExist(err) {
		must(fmt.Errorf("sentinel unexpectedly accessible outside its actual filesystem"))
	}
	mounted := run("mount-existing-ext4", "ext4-preserve-remount-"+name)
	afterData, err := os.ReadFile(sentinel)
	must(err)
	afterSum := sha256.Sum256(afterData)
	after := hex.EncodeToString(afterSum[:])
	_, afterFS, err := ownPartition(reader.Snapshot(ctx, true), record)
	must(err)
	if before != after || uuid != afterFS.Identity.UUID {
		must(fmt.Errorf("preserved file hash or UUID changed"))
	}
	result := map[string]any{"status": "passed", "scope": "real task-owned loop filesystem; LVM/thin/LightHost absence simulated in capability rows only", "fileHashBefore": before, "fileHashAfter": after, "fsUUIDBefore": uuid, "fsUUIDAfter": afterFS.Identity.UUID, "mount": record.Mount, "unmountTask": unmounted, "mountTask": mounted}
	raw, err = json.MarshalIndent(result, "", "  ")
	must(err)
	must(os.WriteFile(filepath.Join(labsource.BaseDir, name+"-preserve.json"), append(raw, '\n'), 0600))
	must(json.NewEncoder(os.Stdout).Encode(result))
}
