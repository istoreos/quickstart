package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/labsource"
)

// Invoked only by this task's temporary S10 hook, before native S11fstab.
// No mounting, UCI updates or task execution happens here.
func restoreOwned(ctx context.Context) {
	results := []map[string]string{}
	for _, item := range []struct {
		name   string
		sector int
	}{{name, 512}, {"m03-3d0a-range-512", 512}, {"m03-3d0a-range-4096", 4096}} {
		path := filepath.Join(labsource.BaseDir, item.name+".img")
		expected, err := labsource.VerifyImage(path)
		must(err)
		bindings := output(ctx, "losetup", "-j", path)
		device := ""
		if bindings != "" {
			lines := strings.Split(bindings, "\n")
			if len(lines) != 1 {
				must(fmt.Errorf("ambiguous owned image attachment"))
			}
			device = strings.SplitN(lines[0], ":", 2)[0]
		} else {
			device = output(ctx, "losetup", "--find", "--show", "--partscan", "--sector-size", strconv.Itoa(item.sector), path)
		}
		if !regexp.MustCompile(`^/dev/loop[0-9]+$`).MatchString(device) {
			must(fmt.Errorf("unexpected attachment"))
		}
		actual, err := labsource.Verify(filepath.Base(device))
		must(err)
		if actual != expected {
			must(fmt.Errorf("attachment identity changed"))
		}
		results = append(results, map[string]string{"image": path, "device": device, "identity": actual})
	}
	must(json.NewEncoder(os.Stdout).Encode(results))
}
func verifyReboot(ctx context.Context, reader *inventory.Collector, tasks *execution.Manager, recordPath string) {
	raw, err := os.ReadFile(recordPath)
	must(err)
	var record report
	must(json.Unmarshal(raw, &record))
	part, fs, err := ownPartition(reader.Snapshot(ctx, true), record)
	must(err)
	if len(fs.Mounts) != 1 || fs.Mounts[0] != record.Mount {
		must(fmt.Errorf("native UUID fstab did not mount expected filesystem"))
	}
	raw, err = os.ReadFile(filepath.Join(labsource.BaseDir, name+"-preserve.json"))
	must(err)
	var before struct {
		FileHashAfter string
		FSUUIDAfter   string
	}
	must(json.Unmarshal(raw, &before))
	hash := fileHash(filepath.Join(record.Mount, "m03-sentinel.txt"))
	if hash != before.FileHashAfter || fs.Identity.UUID != before.FSUUIDAfter {
		must(fmt.Errorf("reboot content or UUID mismatch"))
	}
	task, err := tasks.Get(record.TaskID)
	must(err)
	raw, err = os.ReadFile("/proc/sys/kernel/random/boot_id")
	must(err)
	must(json.NewEncoder(os.Stdout).Encode(map[string]any{"status": "passed", "scope": "actual VM reboot; temporary hook only reattaches enrolled images before native S11fstab; production UUID config mounts unchanged filesystem", "bootID": strings.TrimSpace(string(raw)), "resourceID": part.ID, "UUID": fs.Identity.UUID, "mount": fs.Mounts[0], "fileHash": hash, "originalFailedTaskState": task.State, "originalTaskID": task.ID}))
}
