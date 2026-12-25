// storage-ext4-lab exercises only this task's explicitly created file-backed
// disks. No existing physical disk, loop binding, mount or config is selected.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/ext4"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/labsource"
)

const name = "m03-3d0a-smoke"

type report struct {
	Image, Device, ResourceID, TaskID, Mount string
	Preview                                  ext4.Preview
	Task                                     execution.Task
}

func must(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
func output(ctx context.Context, tool string, args ...string) string {
	raw, err := exec.CommandContext(ctx, tool, args...).CombinedOutput()
	if err != nil {
		must(fmt.Errorf("%s: %w %s", tool, err, string(raw)))
	}
	return strings.TrimSpace(string(raw))
}
func main() {
	if os.Geteuid() != 0 {
		must(fmt.Errorf("root required"))
	}
	if len(os.Args) != 2 {
		must(fmt.Errorf("usage: storage-ext4-lab smoke|inspect"))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	reader := inventory.New(inventory.SystemHost{})
	tasks := execution.New(reader, "/etc/quickstart/storage/ext4-lab-tasks-3d0a")
	service := ext4.New(reader, tasks, ext4.System{})
	path := filepath.Join(labsource.BaseDir, name+".img")
	reportPath := filepath.Join(labsource.BaseDir, name+".json")
	switch os.Args[1] {
	case "smoke":
		must(os.MkdirAll(labsource.BaseDir, 0700))
		file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
		must(err)
		must(file.Truncate(128 * 1024 * 1024))
		must(file.Sync())
		must(file.Close())
		must(labsource.Enroll(path))
		device := output(ctx, "losetup", "--find", "--show", "--partscan", path)
		if !regexp.MustCompile(`^/dev/loop[0-9]+$`).MatchString(device) {
			must(fmt.Errorf("unexpected new loop path"))
		}
		snapshot := reader.Snapshot(ctx, true)
		var selected inventory.Resource
		for _, r := range snapshot.Resources {
			if r.Kind == "disk" && r.CurrentPath == device {
				selected = r
			}
		}
		if !selected.Identity.Reliable || !strings.HasPrefix(selected.Identity.Key, "test-image:") {
			json.NewEncoder(os.Stdout).Encode(snapshot)
			must(fmt.Errorf("new task-owned source identity was not verified"))
		}
		preview, err := service.Preflight(ctx, []ext4.Draft{{Kind: "prepare-ext4-disk", ResourceID: selected.ID, MountPoint: "/mnt/quickstart-" + name}}, true)
		must(err)
		record := report{Image: path, Device: device, ResourceID: selected.ID, Mount: "/mnt/quickstart-" + name, Preview: preview}
		writeReport(reportPath, record)
		task, err := service.Apply(ctx, preview.Plan, "ext4-lab-"+name, preview.Confirmation, true, true)
		must(err)
		record.TaskID = task.ID
		writeReport(reportPath, record)
		for task.State == "queued" || task.State == "running" {
			select {
			case <-ctx.Done():
				must(ctx.Err())
			case <-time.After(200 * time.Millisecond):
			}
			task, err = tasks.Get(task.ID)
			must(err)
		}
		record.Task = task
		writeReport(reportPath, record)
		must(json.NewEncoder(os.Stdout).Encode(record))
		if task.State != "succeeded" {
			os.Exit(2)
		}
	case "mount-existing":
		raw, err := os.ReadFile(reportPath)
		must(err)
		var record report
		must(json.Unmarshal(raw, &record))
		snapshot := reader.Snapshot(ctx, true)
		var part inventory.Resource
		for _, r := range snapshot.Resources {
			if r.Kind == "partition" && len(r.Parents) == 1 && r.Parents[0] == record.ResourceID {
				if part.ID != "" {
					must(fmt.Errorf("ambiguous test partition"))
				}
				part = r
			}
		}
		if !part.Identity.Reliable {
			must(fmt.Errorf("test partition identity unavailable"))
		}
		preview, err := service.Preflight(ctx, []ext4.Draft{{Kind: "mount-existing-ext4", ResourceID: part.ID, MountPoint: record.Mount}}, true)
		must(err)
		task, err := service.Apply(ctx, preview.Plan, "ext4-lab-mount-existing-"+name, preview.Confirmation, true, true)
		must(err)
		for task.State == "queued" || task.State == "running" {
			select {
			case <-ctx.Done():
				must(ctx.Err())
			case <-time.After(200 * time.Millisecond):
			}
			task, err = tasks.Get(task.ID)
			must(err)
		}
		must(json.NewEncoder(os.Stdout).Encode(task))
		if task.State != "succeeded" {
			os.Exit(2)
		}

	case "range-512":
		rangeCase(ctx, 512, "", false)
	case "range-4096":
		rangeCase(ctx, 4096, "", false)
	case "range-512-bound":
		rangeCase(ctx, 512, "-bound", false)
	case "range-4096-bound":
		rangeCase(ctx, 4096, "-bound", false)
	case "range-512-fd-resume":
		rangeCase(ctx, 512, "-fd-v3", true)
	case "range-512-fd-v3":
		rangeCase(ctx, 512, "-fd-v3", false)
	case "range-512-fd-v2":
		rangeCase(ctx, 512, "-fd-v2", false)
	case "range-4096-fd-v2":
		rangeCase(ctx, 4096, "-fd-v2", false)
	case "range-512-fd":
		rangeCase(ctx, 512, "-fd", false)
	case "range-4096-fd":
		rangeCase(ctx, 4096, "-fd", false)
	case "range-512-final":
		rangeCase(ctx, 512, "-final", false)
	case "range-4096-final":
		rangeCase(ctx, 4096, "-final", false)
	case "restore-owned":
		restoreOwned(ctx)
	case "verify-reboot":
		verifyReboot(ctx, reader, tasks, reportPath)
	case "scope-final-check":
		scopeCase(ctx)
	case "fd-pin-current":
		fdCase(ctx, "-current")
	case "fd-pin-v4":
		fdCase(ctx, "-v4")
	case "fd-pin-v3":
		fdCase(ctx, "-v3")
	case "fd-pin-v2":
		fdCase(ctx, "-v2")
	case "fd-pin":
		fdCase(ctx, "")
	case "fault-mkfs", "fault-mount":
		faultCase(ctx, strings.TrimPrefix(os.Args[1], "fault-"))
	case "serve":
		serve()
	case "preserve":
		preserve(ctx, reportPath)
	case "inspect":
		raw, err := os.ReadFile(reportPath)
		must(err)
		var record report
		must(json.Unmarshal(raw, &record))
		task, err := tasks.Get(record.TaskID)
		must(err)
		record.Task = task
		must(json.NewEncoder(os.Stdout).Encode(record))
	default:
		must(fmt.Errorf("unknown mode"))
	}
}
func writeReport(path string, record report) {
	raw, err := json.MarshalIndent(record, "", "  ")
	must(err)
	must(os.WriteFile(path, append(raw, '\n'), 0600))
}
