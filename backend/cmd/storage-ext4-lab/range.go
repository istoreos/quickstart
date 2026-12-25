package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/ext4"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/labsource"
)

type protectedReplica struct {
	reader     *inventory.Collector
	disk, part string
}

func (r protectedReplica) Snapshot(ctx context.Context, force bool) inventory.Snapshot {
	s := r.reader.Snapshot(ctx, force)
	for i := range s.Resources {
		resource := &s.Resources[i]
		if resource.ID == r.disk || resource.ID == r.part || (resource.Kind == "filesystem" && len(resource.Parents) == 1 && resource.Parents[0] == r.part) {
			resource.Protected = true
			resource.Owner = "system"
		}
	}
	return s
}
func ownedDisk(reader *inventory.Collector, ctx context.Context, device string) inventory.Resource {
	for _, r := range reader.Snapshot(ctx, true).Resources {
		if r.Kind == "disk" && r.CurrentPath == device && r.Identity.Reliable && strings.HasPrefix(r.Identity.Key, "test-image:") {
			return r
		}
	}
	must(fmt.Errorf("task-created test disk identity not verified"))
	return inventory.Resource{}
}
func partition(reader *inventory.Collector, ctx context.Context, parent string, number uint32) inventory.Resource {
	for _, r := range reader.Snapshot(ctx, true).Resources {
		if r.Kind == "partition" && len(r.Parents) == 1 && r.Parents[0] == parent && r.Details["partitionNumber"] == strconv.FormatUint(uint64(number), 10) && r.Identity.Reliable {
			return r
		}
	}
	must(fmt.Errorf("test partition %d not observed", number))
	return inventory.Resource{}
}
func hashRange(path string, size int64) string {
	file, err := os.Open(path)
	must(err)
	defer file.Close()
	sum := sha256.New()
	n, err := io.Copy(sum, io.LimitReader(file, size))
	must(err)
	if n != size {
		must(fmt.Errorf("short range read"))
	}
	return hex.EncodeToString(sum.Sum(nil))
}
func fileHash(path string) string {
	raw, err := os.ReadFile(path)
	must(err)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}
func rangeCase(ctx context.Context, sector uint64, suffix string, resumeBlank bool) {
	caseName := fmt.Sprintf("m03-3d0a-range-%d", sector) + suffix
	path := filepath.Join(labsource.BaseDir, caseName+".img")
	must(os.MkdirAll(labsource.BaseDir, 0700))
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	device := ""
	rawReader := inventory.New(inventory.SystemHost{})
	if os.IsExist(err) && resumeBlank {
		_, err = labsource.VerifyImage(path)
		must(err)
		bindings := strings.Split(output(ctx, "losetup", "-j", path), "\n")
		if len(bindings) != 1 {
			must(fmt.Errorf("ambiguous existing test image"))
		}
		device = strings.SplitN(bindings[0], ":", 2)[0]
		existing := ownedDisk(rawReader, ctx, device)
		if existing.Filesystem != "" || existing.PartitionTable != "" {
			must(fmt.Errorf("resume requires a still-blank verified test image"))
		}
		for _, r := range rawReader.Snapshot(ctx, true).Resources {
			for _, parent := range r.Parents {
				if parent == existing.ID {
					must(fmt.Errorf("resume image already has children"))
				}
			}
		}
	} else {
		must(err)
		must(file.Truncate(256 * 1024 * 1024))
		must(file.Sync())
		must(file.Close())
		must(labsource.Enroll(path))
		device = output(ctx, "losetup", "--find", "--show", "--partscan", "--sector-size", strconv.FormatUint(sector, 10), path)
	}
	if !regexp.MustCompile(`^/dev/loop[0-9]+$`).MatchString(device) {
		must(fmt.Errorf("unexpected new loop path"))
	}
	disk := ownedDisk(rawReader, ctx, device)
	// Fixture preparation touches only the verified new test image.
	output(ctx, "parted", "--script", device, "mklabel", "gpt")
	output(ctx, "parted", "--script", "--align", "none", device, "unit", "s", "mkpart", "preserved-system-replica", "ext4", fmt.Sprint(1024*1024/sector)+"s", fmt.Sprint(33*1024*1024/sector-1)+"s")
	output(ctx, "parted", "--script", "--align", "none", device, "unit", "s", "mkpart", "untouched-neighbor", fmt.Sprint(33*1024*1024/sector)+"s", fmt.Sprint(65*1024*1024/sector-1)+"s")
	first := partition(rawReader, ctx, disk.ID, 1)
	second := partition(rawReader, ctx, disk.ID, 2)
	output(ctx, "mkfs.ext4", "-F", "-b", "4096", "-E", "nodiscard,lazy_itable_init=1", first.CurrentPath)
	preserveMount := "/mnt/quickstart-" + caseName + "-preserved"
	system := ext4.System{}
	must(system.Mount(ctx, first, preserveMount))
	sentinel := filepath.Join(preserveMount, "system-replica-sentinel.txt")
	handle, err := os.OpenFile(sentinel, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	must(err)
	_, err = handle.WriteString("task-owned mounted protected-replica content\n")
	must(err)
	must(handle.Sync())
	must(handle.Close())
	neighbor, err := os.OpenFile(second.CurrentPath, os.O_WRONLY, 0)
	must(err)
	_, err = neighbor.WriteAt([]byte(strings.Repeat("M03-neighbor-preserved\n", 4096)), 0)
	must(err)
	must(neighbor.Sync())
	must(neighbor.Close())
	beforeHash := fileHash(sentinel)
	beforeNeighbor := hashRange(second.CurrentPath, 32*1024*1024)
	beforeGPT, err := system.GPT(ctx, ownedDisk(rawReader, ctx, device))
	must(err)
	reader := protectedReplica{rawReader, disk.ID, first.ID}
	tasks := execution.New(reader, "/etc/quickstart/storage/ext4-lab-tasks-3d0a")
	service := ext4.New(reader, tasks, system)
	snapshot := reader.Snapshot(ctx, true)
	var free inventory.Resource
	for _, r := range snapshot.Resources {
		if r.Kind == "unallocated-range" && len(r.Parents) == 1 && r.Parents[0] == disk.ID && r.Extent != nil {
			start, _ := strconv.ParseUint(r.Extent.StartSector, 10, 64)
			if start >= 65*1024*1024/sector {
				free = r
			}
		}
	}
	if free.ID == "" {
		must(fmt.Errorf("verified tail range not found"))
	}
	target := "/mnt/quickstart-" + caseName + "-files"
	preview, err := service.Preflight(ctx, []ext4.Draft{{Kind: "create-ext4-in-range", ResourceID: free.ID, MountPoint: target}}, true)
	must(err)
	// Preflight must not update either GPT or any existing file/range.
	still, err := system.GPT(ctx, ownedDisk(rawReader, ctx, device))
	must(err)
	if still.Digest != beforeGPT.Digest || fileHash(sentinel) != beforeHash || hashRange(second.CurrentPath, 32*1024*1024) != beforeNeighbor {
		must(fmt.Errorf("preflight modified fixture"))
	}
	task, err := service.Apply(ctx, preview.Plan, "ext4-range-create-"+caseName, preview.Confirmation, true, true)
	must(err)
	task, err = waitTask(ctx, tasks, task)
	if err != nil {
		_ = json.NewEncoder(os.Stdout).Encode(task)
		must(err)
	}
	third := partition(rawReader, ctx, disk.ID, 3)
	afterGPT, err := system.GPT(ctx, ownedDisk(rawReader, ctx, device))
	must(err)
	afterHash := fileHash(sentinel)
	afterNeighbor := hashRange(second.CurrentPath, 32*1024*1024)
	if beforeHash != afterHash || beforeNeighbor != afterNeighbor {
		must(fmt.Errorf("preserved data changed"))
	}
	// Exercise actual unmount and deletion of only the newly created partition.
	unmountPreview, err := service.Preflight(ctx, []ext4.Draft{{Kind: "unmount", ResourceID: third.ID}}, true)
	must(err)
	unmountTask, err := service.Apply(ctx, unmountPreview.Plan, "ext4-range-unmount-"+caseName, "", true, true)
	must(err)
	unmountTask, err = waitTask(ctx, tasks, unmountTask)
	must(err)
	deletion, err := service.Preflight(ctx, []ext4.Draft{{Kind: "delete-unused-partition", ResourceID: third.ID}}, true)
	must(err)
	deleteTask, err := service.Apply(ctx, deletion.Plan, "ext4-range-delete-"+caseName, deletion.Confirmation, true, true)
	must(err)
	deleteTask, err = waitTask(ctx, tasks, deleteTask)
	if err != nil {
		_ = json.NewEncoder(os.Stdout).Encode(deleteTask)
		must(err)
	}
	if fileHash(sentinel) != beforeHash || hashRange(second.CurrentPath, 32*1024*1024) != beforeNeighbor {
		must(fmt.Errorf("delete changed preserved data"))
	}
	result := map[string]any{"status": "passed", "scope": "actual task-owned loop GPT/files; system-protection flags simulated on its mounted partition; no VM system disk writes", "sectorBytes": sector, "image": path, "device": device, "protectedPartition": first.CurrentPath, "neighborPartition": second.CurrentPath, "fileHashBefore": beforeHash, "fileHashAfter": afterHash, "neighborRangeHashBefore": beforeNeighbor, "neighborRangeHashAfter": afterNeighbor, "gptBefore": beforeGPT.Digest, "gptAfterCreate": afterGPT.Digest, "preflight": preview, "createTask": task, "unmountTask": unmountTask, "deleteTask": deleteTask}
	raw, err := json.MarshalIndent(result, "", "  ")
	must(err)
	must(os.WriteFile(filepath.Join(labsource.BaseDir, caseName+".json"), append(raw, '\n'), 0600))
	must(json.NewEncoder(os.Stdout).Encode(result))
}
