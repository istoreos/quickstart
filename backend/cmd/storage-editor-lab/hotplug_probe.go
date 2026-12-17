package main

// Diagnostic harness for the extra-round owned VM only. It never partitions,
// formats, unmounts or selects a user disk. The fixture runner owns setup.
import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/istoreos/quickstart/backend/modules/storage/ext4"
	"github.com/istoreos/quickstart/backend/modules/storage/hotplug"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

func hotplugProbe(slot string, withPolicy bool) {
	if os.Geteuid() != 0 || (slot != "1" && slot != "2" && slot != "3") {
		must(fmt.Errorf("owned hotplug probe slot required"))
	}
	dmi, err := os.ReadFile("/sys/class/dmi/id/product_serial")
	must(err)
	if strings.TrimSpace(string(dmi)) != "QS-M5-GPT-20261202" {
		must(fmt.Errorf("owned VM DMI required"))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	reader := inventory.New(inventory.SystemHost{})
	snapshot := reader.Snapshot(ctx, true)
	var disk, part, fs inventory.Resource
	for _, r := range snapshot.Resources {
		if r.Kind == "disk" && r.Identity.Key == "serial:QS-M5-GPT-PROBE" {
			disk = r
		}
	}
	if disk.ID == "" || disk.Protected || disk.ReadOnly || disk.Capacity.BlockBytes == nil || *disk.Capacity.BlockBytes != "268435456" {
		must(fmt.Errorf("dedicated 256MiB probe only"))
	}
	path := disk.CurrentPath + "p" + slot
	for _, r := range snapshot.Resources {
		if r.Kind == "partition" && r.CurrentPath == path && len(r.Parents) == 1 && r.Parents[0] == disk.ID {
			part = r
		}
	}
	for _, r := range snapshot.Resources {
		if r.Kind == "filesystem" && len(r.Parents) == 1 && r.Parents[0] == part.ID {
			fs = r
		}
	}
	if part.ID == "" || fs.ID == "" || part.Protected || part.ReadOnly || fs.Filesystem != "ext4" || !fs.Identity.Reliable || len(fs.Mounts) != 0 {
		must(fmt.Errorf("unmounted trusted owned EXT4 probe required"))
	}
	table, err := (ext4.System{}).GPT(ctx, disk)
	must(err)
	beforePolicy := checksum("/etc/config/fstab")
	if withPolicy {
		target := "/mnt/qs-m5-probe-negative-" + slot
		must((ext4.System{}).ConfigureMount(ctx, fs.Identity.UUID, target, false))
		must((ext4.System{}).CheckFstabMode(ctx, fs.Identity.UUID, target, false))
	}
	beforeConfig := checksum("/etc/config/fstab")
	lock, err := hotplug.BeginEditor([]string{filepath.Base(disk.CurrentPath), filepath.Base(part.CurrentPath)})
	must(err)
	defer lock.Close()
	suppressed, err := hotplug.EditorSuppressed(filepath.Base(part.CurrentPath))
	must(err)
	if !suppressed {
		must(fmt.Errorf("native editor scope not held"))
	}
	started := time.Now()
	cmd := exec.CommandContext(ctx, "/sbin/hotplug-call", "block")
	cmd.Env = append(os.Environ(), "ACTION=add", "SUBSYSTEM=block", "DEVTYPE=partition", "DEVNAME="+filepath.Base(part.CurrentPath), "DEVPATH=/devices/virtual/owned-probe/"+filepath.Base(part.CurrentPath))
	output, runErr := cmd.CombinedOutput()
	after := reader.Snapshot(ctx, true)
	var mounts []string
	for _, r := range after.Resources {
		if r.Kind == "filesystem" && r.Identity.UUID == fs.Identity.UUID {
			mounts = r.Mounts
		}
	}
	actualTable, err := (ext4.System{}).GPT(ctx, disk)
	must(err)
	r := map[string]any{"scopeHeld": true, "disabledPolicy": withPolicy, "policyChangedFstab": beforePolicy != beforeConfig, "slot": slot, "diskSerial": "QS-M5-GPT-PROBE", "path": path, "fsUUID": fs.Identity.UUID, "mountsBefore": fs.Mounts, "mountsAfter": mounts, "elapsedMilliseconds": time.Since(started).Milliseconds(), "fstabUnchanged": beforeConfig == checksum("/etc/config/fstab"), "gptUnchanged": table.Digest == actualTable.Digest, "expectedUnmounted": len(mounts) == 0, "hookSucceeded": runErr == nil, "hookOutputBytes": len(output)}
	raw, err := json.Marshal(r)
	must(err)
	fmt.Println(string(raw))
	if runErr != nil || len(mounts) > 0 {
		os.Exit(1)
	}
}
