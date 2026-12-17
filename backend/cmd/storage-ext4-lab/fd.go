package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/ext4"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/labsource"
)

func fdCase(ctx context.Context, suffix string) {
	caseName := "m03-3d0a-fd" + suffix
	paths := []string{}
	for _, suffix := range []string{"selected", "replacement"} {
		path := filepath.Join(labsource.BaseDir, caseName+"-"+suffix+".img")
		file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
		must(err)
		must(file.Truncate(64 * 1024 * 1024))
		_, err = file.WriteString("distinct task-owned " + suffix + " content")
		must(err)
		must(file.Sync())
		must(file.Close())
		must(labsource.Enroll(path))
		paths = append(paths, path)
	}
	before := hashRange(paths[1], 64*1024*1024)
	device := output(ctx, "losetup", "--find", "--show", paths[0])
	reader := inventory.New(inventory.SystemHost{})
	disk := ownedDisk(reader, ctx, device)
	tools := filepath.Join(labsource.BaseDir, caseName+"-tools")
	must(os.Mkdir(tools, 0700))
	actual, err := exec.LookPath("mkfs.ext4")
	must(err)
	script := `#!/bin/sh
for argument do
 [ "$argument" = '-n' ] && exec "$QUICKSTART_LAB_ACTUAL_MKFS" "$@"
done
for argument do
 case "$argument" in /proc/self/fd/[0-9]*) printf '%s\n' "$argument" >"$QUICKSTART_LAB_FD_TOOLS/operand" ;; esac
done
: >"$QUICKSTART_LAB_FD_TOOLS/ready"
count=0
while [ ! -e "$QUICKSTART_LAB_FD_TOOLS/release" ]; do
 [ -e "$QUICKSTART_LAB_FD_TOOLS/abort" ] && exit 43
 count=$((count+1)); [ "$count" -gt 300 ] && exit 44
 sleep 0.1
done
exec "$QUICKSTART_LAB_ACTUAL_MKFS" "$@"
`
	must(os.WriteFile(filepath.Join(tools, "mkfs.ext4"), []byte(script), 0700))
	originalPath := os.Getenv("PATH")
	must(os.Setenv("QUICKSTART_LAB_ACTUAL_MKFS", actual))
	must(os.Setenv("QUICKSTART_LAB_FD_TOOLS", tools))
	must(os.Setenv("PATH", tools+":"+originalPath))
	tasks := execution.New(reader, "/etc/quickstart/storage/ext4-lab-tasks-3d0a")
	service := ext4.New(reader, tasks, ext4.System{})
	preview, err := service.Preflight(ctx, []ext4.Draft{{Kind: "format-ext4", ResourceID: disk.ID, MountPoint: "/mnt/quickstart-" + caseName}}, true)
	must(err)
	task, err := service.Apply(ctx, preview.Plan, "ext4-lab-"+caseName, preview.Confirmation, true, true)
	must(err)
	deadline := time.Now().Add(15 * time.Second)
	for {
		if _, err = os.Stat(filepath.Join(tools, "ready")); err == nil {
			break
		}
		if time.Now().After(deadline) {
			must(fmt.Errorf("pinned command did not reach pause"))
		}
		time.Sleep(50 * time.Millisecond)
	}
	operand, err := os.ReadFile(filepath.Join(tools, "operand"))
	must(err)
	if !strings.HasPrefix(string(operand), "/proc/self/fd/") {
		must(fmt.Errorf("writer reopened mutable device path"))
	}
	// Detach becomes autoclear while the verified descriptor is open. A new
	// image must not replace this binding before the child closes its handle.
	output(ctx, "losetup", "-d", device)
	attempt := exec.CommandContext(ctx, "losetup", device, paths[1])
	stderr, replaceErr := attempt.CombinedOutput()
	if replaceErr == nil {
		must(os.WriteFile(filepath.Join(tools, "abort"), nil, 0600))
		must(fmt.Errorf("held loop was rebound unexpectedly"))
	}
	must(os.WriteFile(filepath.Join(tools, "release"), nil, 0600))
	task, _ = waitTask(ctx, tasks, task)
	if task.State == "succeeded" {
		must(fmt.Errorf("detached source falsely reported ready"))
	}
	must(os.Setenv("PATH", originalPath))
	after := hashRange(paths[1], 64*1024*1024)
	if before != after {
		must(fmt.Errorf("replacement data was modified"))
	}
	attached := output(ctx, "losetup", "--find", "--show", paths[0])
	verified := ownedDisk(reader, ctx, attached)
	if verified.Identity.Key != disk.Identity.Key {
		must(fmt.Errorf("original identity changed"))
	}
	uuid := output(ctx, "blkid", "-p", "-s", "UUID", "-o", "value", attached)
	if len(uuid) != 36 {
		must(fmt.Errorf("selected image was not formatted through the pinned descriptor"))
	}
	replay, err := service.Apply(ctx, preview.Plan, "ext4-lab-"+caseName, preview.Confirmation, true, true)
	must(err)
	if replay.ID != task.ID {
		must(fmt.Errorf("failed task replay did not retain identity"))
	}
	must(json.NewEncoder(os.Stdout).Encode(map[string]any{"status": "passed", "scope": "real registered loop; mkfs child paused after verified FD inheritance, detach/rebind attempt refused while descriptor open; only selected image formatted; task truthfully fails after media removal", "operand": strings.TrimSpace(string(operand)), "replacementHashBefore": before, "replacementHashAfter": after, "rebindError": strings.TrimSpace(string(stderr)), "selectedUUID": uuid, "task": task, "sameKeyTaskID": replay.ID}))
}
