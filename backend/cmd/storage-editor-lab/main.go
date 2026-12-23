// storage-editor-lab owns a newly created, registered file-backed test disk.
// It never accepts a device argument or selects an existing user disk.
package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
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
	qsservice "github.com/istoreos/quickstart/backend/service"
)

func must(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
func command(ctx context.Context, tool string, args ...string) string {
	raw, err := exec.CommandContext(ctx, tool, args...).CombinedOutput()
	if err != nil {
		must(fmt.Errorf("%s: %w %s", tool, err, raw))
	}
	return strings.TrimSpace(string(raw))
}
func checksum(path string) string {
	raw, err := os.ReadFile(path)
	must(err)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}
func main() {
	if len(os.Args) == 2 && (os.Args[1] == "delete-open-control" || os.Args[1] == "delete-open-control2" || os.Args[1] == "delete-open-held" || os.Args[1] == "delete-open-fixed" || os.Args[1] == "delete-open-fixed2") {
		deleteOpenProbe(strings.TrimPrefix(os.Args[1], "delete-open-"))
		return
	}
	if len(os.Args) == 2 && (os.Args[1] == "delete-readback-probe" || os.Args[1] == "delete-readback-probe-quiescent" || os.Args[1] == "delete-readback-probe-concurrent") {
		deleteReadbackProbe(strings.TrimPrefix(os.Args[1], "delete-readback-probe"))
		return
	}
	if (len(os.Args) == 3 || len(os.Args) == 4 && os.Args[3] == "disabled-policy") && os.Args[1] == "hotplug-probe" {
		hotplugProbe(os.Args[2], len(os.Args) == 4)
		return
	}
	if len(os.Args) == 2 && os.Args[1] == "a-layout" {
		aLayoutLab()
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "namespace-child" {
		namespaceChild()
		return
	}
	if len(os.Args) == 2 && os.Args[1] == "namespace" {
		namespaceLab()
		return
	}
	if os.Geteuid() != 0 || len(os.Args) != 2 || (os.Args[1] != "prepare" && os.Args[1] != "apply") {
		must(fmt.Errorf("usage (root): storage-editor-lab prepare|apply"))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
	defer cancel()
	name := "ds01-" + time.Now().UTC().Format("20060102T150405")
	must(os.MkdirAll(labsource.BaseDir, 0700))
	path := filepath.Join(labsource.BaseDir, name+".img")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	must(err)
	must(f.Truncate(256 * 1024 * 1024))
	must(f.Close())
	must(labsource.Enroll(path))
	device := command(ctx, "losetup", "--find", "--show", "--partscan", path)
	if !strings.HasPrefix(device, "/dev/loop") {
		must(fmt.Errorf("unexpected loop result"))
	}
	// Fixture setup only. Product operations below use the production service.
	command(ctx, "parted", "--script", device, "mklabel", "gpt", "mkpart", "quickstart", "ext4", "4MiB", "68MiB")
	part := device + "p1"
	command(ctx, "mkfs.ext4", "-F", part)
	target := "/mnt/quickstart-" + name
	must(os.Mkdir(target, 0755))
	command(ctx, "mount", part, target)
	sentinel := filepath.Join(target, "sentinel.txt")
	must(os.WriteFile(sentinel, []byte("DS01: retain this file, UUID, partition and boot config\n"), 0600))
	beforeFile := checksum(sentinel)
	beforeConfig := checksum("/etc/config/fstab")
	reader := inventory.New(inventory.SystemHost{})
	tasks := execution.New(reader, filepath.Join(labsource.BaseDir, name+"-tasks"))
	service := ext4.New(reader, tasks, ext4.System{})
	service.SetMountNamer(qsservice.NewDefaultNasDiskLifecycleService().GenerateMountPoint)
	find := func(kind, dev string) inventory.Resource {
		for _, r := range reader.Snapshot(ctx, true).Resources {
			if r.Kind == kind && r.CurrentPath == dev {
				return r
			}
		}
		must(fmt.Errorf("resource absent: %s %s", kind, dev))
		return inventory.Resource{}
	}
	disk := find("disk", device)
	fs := find("filesystem", part)
	if !disk.Identity.Reliable || !strings.HasPrefix(disk.Identity.Key, "test-image:") {
		must(fmt.Errorf("unverified test identity"))
	}
	beforeGPT, err := (ext4.System{}).GPT(ctx, disk)
	must(err)
	status, err := service.InspectEditor(ctx, ext4.EditorScope{DiskID: disk.ID}, true)
	must(err)
	if status.Unmount == nil || status.Ready != nil {
		must(fmt.Errorf("mounted scope did not require confirmation"))
	}
	task, err := service.Apply(ctx, status.Unmount.Plan, name+"-unmount", status.Unmount.Confirmation, true, true)
	must(err)
	for task.State == "queued" || task.State == "running" {
		time.Sleep(200 * time.Millisecond)
		task, err = tasks.Get(task.ID)
		must(err)
	}
	if task.State != "succeeded" {
		must(fmt.Errorf("unmount task %s: %+v", task.State, task.Steps))
	}
	status, err = service.InspectEditor(ctx, status.Scope, true)
	must(err)
	if status.Ready == nil {
		must(fmt.Errorf("unmounted idle disk not ready"))
	}
	block := find("partition", part)
	preview, err := service.PreflightEditor(ctx, *status.Ready, []ext4.EditorDraft{
		{ID: "old", Kind: "delete", ResourceID: block.ID},
		{ID: "first", Kind: "create", StartSector: "8192", Bytes: "33554432", MountPoint: target + "-first"},
		{ID: "second", Kind: "create", StartSector: "73728", Bytes: "16777216", MountPoint: target + "-second"},
	}, true)
	must(err)
	afterGPT, err := (ext4.System{}).GPT(ctx, find("disk", device))
	must(err)
	afterFS := find("filesystem", part)
	if len(afterFS.Mounts) != 0 || fs.Identity.UUID != afterFS.Identity.UUID || beforeGPT.Digest != afterGPT.Digest || beforeConfig != checksum("/etc/config/fstab") {
		must(fmt.Errorf("unmount changed layout/UUID/config or remained mounted"))
	}
	command(ctx, "mount", part, target)
	if beforeFile != checksum(sentinel) {
		must(fmt.Errorf("file changed"))
	}
	command(ctx, "umount", target)
	var layoutTask *execution.Task
	if os.Args[1] == "apply" {
		applied, e := service.ApplyEditor(ctx, preview.Plan, name+"-layout", preview.Confirmation, true, true, "")
		must(e)
		for applied.State == "queued" || applied.State == "running" {
			time.Sleep(200 * time.Millisecond)
			applied, e = tasks.Get(applied.ID)
			must(e)
		}
		if applied.State != "succeeded" {
			must(fmt.Errorf("layout task %s: %+v", applied.State, applied.Steps))
		}
		for _, op := range preview.Operations {
			if op.Kind != "create" {
				continue
			}
			fs := find("filesystem", op.ExpectedPath)
			if fs.Identity.UUID != op.FSUUID || len(fs.Mounts) != 1 || fs.Mounts[0] != op.MountPoint {
				must(fmt.Errorf("layout actual filesystem/mount mismatch"))
			}
			probe := filepath.Join(op.MountPoint, "after-apply.txt")
			must(os.WriteFile(probe, []byte("new EXT4 verified\n"), 0600))
			if checksum(probe) == "" {
				must(fmt.Errorf("new file unreadable"))
			}
		}
		count := len(applied.Steps)
		retry, e := service.ApplyEditor(ctx, preview.Plan, name+"-layout", preview.Confirmation, true, true, "")
		must(e)
		if retry.ID != applied.ID || len(retry.Steps) != count {
			must(fmt.Errorf("idempotent retry changed task"))
		}
		layoutTask = &applied
	}
	must(json.NewEncoder(os.Stdout).Encode(map[string]any{"status": "passed", "mode": os.Args[1], "image": path, "device": device, "identity": disk.Identity, "uuid": fs.Identity.UUID, "fileSHA256": beforeFile, "gptDigest": beforeGPT.Digest, "fstabSHA256": beforeConfig, "unmountTask": task, "ready": status.Ready, "preview": preview, "preflightLayoutWrites": 0, "layoutTask": layoutTask, "leftUnmounted": layoutTask == nil}))
}
