package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/ext4"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/labsource"
	qsservice "github.com/istoreos/quickstart/backend/service"
)

// This mode has no target arguments: it can only change images it exclusively
// creates and enrolls. Each sector size has its own durable evidence directory.
func aLayoutLab() {
	if os.Geteuid() != 0 {
		fmt.Fprintln(os.Stderr, "root required")
		os.Exit(1)
	}
	failed := false
	var devices []string
	defer func() {
		for _, device := range devices {
			_ = exec.Command("losetup", "-d", device).Run()
		}
	}()
	for _, sector := range []uint64{512, 4096} {
		report := map[string]any{"status": "running", "sector": sector, "checks": []string{}}
		func() {
			ctx, cancel := context.WithTimeout(context.Background(), 6*time.Minute)
			defer cancel()
			dir := filepath.Join(labsource.BaseDir, fmt.Sprintf("a-layout-%d-%d", sector, time.Now().UnixNano()))
			defer func() {
				if err := recover(); err != nil {
					report["status"] = "failed"
					report["error"] = fmt.Sprint(err)
					failed = true
				}
				raw, _ := json.MarshalIndent(report, "", "  ")
				_ = os.WriteFile(dir+".json", raw, 0600)
				fmt.Println(string(raw))
			}()
			check := func(err error) {
				if err != nil {
					panic(err)
				}
			}
			hashFile := func(path string) string {
				raw, err := os.ReadFile(path)
				check(err)
				return fmt.Sprintf("%x", sha256.Sum256(raw))
			}
			require := func(ok bool, message string) {
				if !ok {
					panic(message)
				}
			}
			pass := func(name string) { report["checks"] = append(report["checks"].([]string), name) }
			run := func(tool string, args ...string) string {
				out, err := exec.CommandContext(ctx, tool, args...).CombinedOutput()
				if err != nil {
					panic(fmt.Errorf("%s: %w: %s", tool, err, out))
				}
				return strings.TrimSpace(string(out))
			}
			check(os.MkdirAll(labsource.BaseDir, 0700))
			image := dir + ".img"
			file, err := os.OpenFile(image, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
			check(err)
			check(file.Truncate(256 * 1024 * 1024))
			check(file.Close())
			check(labsource.Enroll(image))
			device := run("losetup", "--find", "--show", "--partscan", "--sector-size", fmt.Sprint(sector), image)
			require(strings.HasPrefix(device, "/dev/loop"), "not a loop")
			report["image"], report["device"] = image, device
			devices = append(devices, device)
			run("parted", "--script", device, "mklabel", "gpt", "mkpart", "retained", "ext4", "4MiB", "36MiB")
			run("mkfs.ext4", "-F", device+"p1")
			target := "/mnt/" + filepath.Base(dir)
			check(os.Mkdir(target, 0755))
			run("mount", device+"p1", target)
			defer func() { _ = exec.Command("umount", target).Run(); _ = os.Remove(target) }()
			check(os.WriteFile(filepath.Join(target, "sentinel"), []byte("A layout retained neighbor\n"), 0600))
			hash := hashFile(filepath.Join(target, "sentinel"))
			config := hashFile("/etc/config/fstab")
			reader := inventory.New(inventory.SystemHost{})
			tasks := execution.New(reader, dir+"-tasks")
			svc := ext4.New(reader, tasks, ext4.System{})
			svc.SetMountNamer(qsservice.NewDefaultNasDiskLifecycleService().GenerateMountPoint)
			find := func(kind, path string) inventory.Resource {
				for _, r := range reader.Snapshot(ctx, true).Resources {
					if r.Kind == kind && r.CurrentPath == path {
						return r
					}
				}
				panic("resource absent " + path)
			}
			disk := find("disk", device)
			require(disk.Identity.Reliable, "untrusted fixture")
			report["identity"] = disk.Identity
			before, err := (ext4.System{}).GPT(ctx, disk)
			check(err)
			oldFS := find("filesystem", device+"p1")
			report["retainedUUID"] = oldFS.Identity.UUID
			report["sentinelSHA256"] = hash
			var free inventory.Resource
			for _, r := range reader.Snapshot(ctx, true).Resources {
				if r.Kind == "unallocated-range" && len(r.Parents) == 1 && r.Parents[0] == disk.ID {
					start, _ := strconv.ParseUint(r.Extent.StartSector, 10, 64)
					if start*sector >= 36*1024*1024 {
						free = r
						break
					}
				}
			}
			require(free.ID != "", "no free range")
			status, err := svc.InspectEditor(ctx, ext4.EditorScope{DiskID: disk.ID, RangeID: free.ID}, true)
			check(err)
			require(status.Ready != nil && status.Unmount == nil, "scoped preparation included mounted sibling")
			start, _ := strconv.ParseUint(free.Extent.StartSector, 10, 64)
			grain := 4 * 1024 * 1024 / sector
			start = (start + grain - 1) / grain * grain
			drafts := []ext4.EditorDraft{{ID: "photos", Kind: "create", StartSector: fmt.Sprint(start), Bytes: "33554432", Purpose: "files", AlignmentMiB: 4, PartitionName: `照片 与下载 "A"`, NoMount: true}, {ID: "archive", Kind: "create", StartSector: fmt.Sprint(start + 33554432/sector), Bytes: "16777216", Purpose: "files", AlignmentMiB: 4, PartitionName: `归档\资料`, NoMount: true}}
			preview, err := svc.PreflightEditor(ctx, *status.Ready, drafts, true)
			check(err)
			unchanged, err := (ext4.System{}).GPT(ctx, disk)
			check(err)
			require(unchanged.Digest == before.Digest && hashFile(filepath.Join(target, "sentinel")) == hash && hashFile("/etc/config/fstab") == config, "preflight wrote")
			pass("scoped preflight preserves mounted sibling, GPT, UUID, sentinel and configuration")
			invalid := append([]ext4.EditorDraft(nil), drafts...)
			invalid[0].PartitionName = strings.Repeat("a", 37)
			_, err = svc.PreflightEditor(ctx, *status.Ready, invalid, true)
			require(err != nil, "overlong name accepted")
			invalid[0] = drafts[0]
			invalid[0].StartSector = fmt.Sprint(start + 1)
			_, err = svc.PreflightEditor(ctx, *status.Ready, invalid, true)
			require(err != nil, "unaligned start accepted")
			pass("invalid name and unaligned sectors rejected before writes")
			key := "a-layout-" + filepath.Base(dir)
			task, err := svc.ApplyEditor(ctx, preview.Plan, key, preview.Confirmation, true, true, "")
			check(err)
			for i := 0; i < 180; i++ {
				task, err = tasks.Get(task.ID)
				check(err)
				if task.State != "queued" && task.State != "running" {
					break
				}
				time.Sleep(300 * time.Millisecond)
			}
			report["task"] = map[string]any{"id": task.ID, "state": task.State, "error": task.Error, "steps": task.Steps, "observedReadState": task.ObservedReadState}
			require(task.State == "succeeded", task.Error)
			again, err := svc.ApplyEditor(ctx, preview.Plan, key, preview.Confirmation, true, true, "")
			check(err)
			require(again.ID == task.ID, "idempotency created another task")
			pass("one real signed execution; replay returns original task")
			actual, err := (ext4.System{}).GPT(ctx, disk)
			check(err)
			check(before.Retained(actual, []uint32{2, 3}))
			parts, err := actual.Partitions()
			check(err)
			require(len(parts) == 3, "unexpected partition count")
			for i, d := range drafts {
				require(parts[i+1].Name == d.PartitionName, "GPT name readback changed")
				r := find("partition", device+"p"+fmt.Sprint(i+2))
				f := find("filesystem", r.CurrentPath)
				require(len(f.Mounts) == 0 && len(r.Mounts) == 0 && f.Filesystem == "ext4" && f.Identity.Reliable, "new EXT4 not verified or mounted")
			}
			require(find("filesystem", device+"p1").Identity.UUID == oldFS.Identity.UUID && hashFile(filepath.Join(target, "sentinel")) == hash && hashFile("/etc/config/fstab") == config, "retained neighbor changed")
			report["partitions"] = parts
			pass("Chinese, spaces, quotes and backslashes retained in raw GPT; new EXT4 remains unmounted; existing range and files unchanged")
			report["status"] = "passed"
		}()
	}
	if failed {
		os.Exit(1)
	}
}
