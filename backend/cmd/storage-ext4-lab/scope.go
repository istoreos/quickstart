package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/istoreos/quickstart/backend/modules/storage/ext4"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/labsource"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
)

func scopeCase(ctx context.Context) {
	const caseName = "m03-3d0a-scope"
	const size = 128 * 1024 * 1024
	lock, err := os.OpenFile("/etc/quickstart/storage/ext4-lab-tasks-3d0a/writer.lock", os.O_RDWR, 0600)
	must(err)
	defer lock.Close()
	must(syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB))
	defer syscall.Flock(int(lock.Fd()), syscall.LOCK_UN)
	ctx = lease.WithLock(ctx, lock)
	path := filepath.Join(labsource.BaseDir, caseName+".img")
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	must(err)
	must(file.Truncate(size))
	must(file.Sync())
	must(file.Close())
	must(labsource.Enroll(path))
	device := output(ctx, "losetup", "--find", "--show", "--partscan", path)
	reader := inventory.New(inventory.SystemHost{})
	disk := ownedDisk(reader, ctx, device)
	output(ctx, "parted", "--script", device, "mklabel", "gpt")
	output(ctx, "parted", "--script", device, "unit", "s", "mkpart", "selected", "ext4", "2048s", "133119s")
	part := partition(reader, ctx, disk.ID, 1)
	output(ctx, "mkfs.ext4", "-F", "-b", "4096", "-E", "nodiscard,lazy_itable_init=0", part.CurrentPath)
	system := ext4.System{}
	target := "/mnt/quickstart-" + caseName
	baseline := func() (ext4.BlockIntent, string) {
		s := reader.Snapshot(ctx, true)
		parent, ok := s.Resource(disk.ID)
		if !ok {
			must(fmt.Errorf("owned parent missing"))
		}
		selected := partition(reader, ctx, disk.ID, 1)
		request := writeguard.Request{Action: "ordinary-ext4", Targets: []writeguard.Target{{ID: selected.ID, Mode: "erase"}}, Capabilities: []string{"partition"}}
		check, err := writeguard.Evaluate(s, request, true)
		must(err)
		table, err := system.GPT(ctx, parent)
		must(err)
		return ext4.BlockIntent{Source: parent, Request: request, Fingerprint: check.Fingerprint, GPTDigest: table.Digest}, selected.ID
	}
	attempt := func(intent ext4.BlockIntent) error {
		return system.RunBlock(ctx, "验证分区最终范围拒绝", "parted", intent, "--script", device, "rm", "1")
	}
	// Fresh read can see a child mount although parent block facts are unchanged.
	mountedIntent, _ := baseline()
	must(system.Mount(ctx, part, target))
	sentinel := filepath.Join(target, "scope-sentinel.txt")
	must(os.WriteFile(sentinel, []byte("selected partition content must remain"), 0600))
	beforeFile := fileHash(sentinel)
	mountedErr := attempt(mountedIntent)
	if mountedErr == nil || !strings.Contains(mountedErr.Error(), "MOUNTED") || fileHash(sentinel) != beforeFile {
		must(fmt.Errorf("mounted child was not protected"))
	}
	must(system.Unmount(ctx, target))
	// GPT entry name changes preserve source identity/range and parent revision;
	// raw digest from the held descriptor must still reject stale confirmation.
	metadataIntent, _ := baseline()
	output(ctx, "parted", "--script", device, "name", "1", "externally-renamed")
	beforeMetadata := hashRange(path, size)
	metadataErr := attempt(metadataIntent)
	afterMetadata := hashRange(path, size)
	if metadataErr == nil || !strings.Contains(metadataErr.Error(), "GPT_CHANGED_AFTER_OPEN") || afterMetadata != beforeMetadata {
		must(fmt.Errorf("changed raw GPT escaped held-descriptor verification: %v", metadataErr))
	}
	// Same number, new PARTUUID and another range: parent disk remains identical.
	replacedIntent, originalID := baseline()
	output(ctx, "parted", "--script", device, "rm", "1")
	output(ctx, "parted", "--script", device, "unit", "s", "mkpart", "replacement", "ext4", "163840s", "245759s")
	replacement := partition(reader, ctx, disk.ID, 1)
	if originalID == replacement.ID {
		must(fmt.Errorf("counterexample did not replace partition identity"))
	}
	beforeReplacement := hashRange(path, size)
	replacedErr := attempt(replacedIntent)
	if replacedErr == nil || !strings.Contains(replacedErr.Error(), "RESOURCE_MISSING") || hashRange(path, size) != beforeReplacement {
		must(fmt.Errorf("replacement partition was removed"))
	}
	if ownedDisk(reader, ctx, device).Revision != replacedIntent.Source.Revision {
		must(fmt.Errorf("counterexample changed parent revision"))
	}
	after := partition(reader, ctx, disk.ID, 1)
	if after.ID != replacement.ID {
		must(fmt.Errorf("replacement partition changed after rejected write"))
	}
	must(json.NewEncoder(os.Stdout).Encode(map[string]any{"status": "passed", "scope": "actual task-created registered loop; external child mount, raw GPT metadata mutation, same-number PARTUUID/range replacement; production provider final checks reject before parted dispatch", "image": path, "device": device, "mountedChildError": mountedErr.Error(), "fileHashBefore": beforeFile, "fileHashAfter": beforeFile, "metadataError": metadataErr.Error(), "metadataImageHashBefore": beforeMetadata, "metadataImageHashAfter": afterMetadata, "replacementError": replacedErr.Error(), "originalPartitionID": originalID, "replacementPartitionID": replacement.ID, "replacementImageHashBefore": beforeReplacement, "replacementImageHashAfter": hashRange(path, size), "parentRevisionBefore": replacedIntent.Source.Revision, "parentRevisionAfter": ownedDisk(reader, ctx, device).Revision}))
}
