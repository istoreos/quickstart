package loopdisk

import (
	"context"
	"errors"
	"fmt"
	"github.com/istoreos/quickstart/backend/modules/storage/appmount"
	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/ext4"
	"github.com/istoreos/quickstart/backend/modules/storage/ext4info"
	"github.com/istoreos/quickstart/backend/modules/storage/filebacking"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"github.com/istoreos/quickstart/backend/modules/storage/ownedfile"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
	"golang.org/x/sys/unix"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const BootScript = "#!/bin/sh /etc/rc.common\n# quickstart-file-images-boot-v1\nSTART=18\nstart() {\n /usr/sbin/quickstart loop-restore\n}\n"

// The feature owns exactly this hook. Never overwrite another administrator's script.
func InstallBootSupport() error {
	if e := installOwnedFile("/etc/init.d/quickstart-loop", BootScript, 0755); e != nil {
		return fmt.Errorf("LOOP_BOOT_HOOK_CONFLICT: %w", e)
	}
	rc, e := appmount.Open("/etc/rc.d", false)
	if e != nil {
		return e
	}
	defer rc.Close()
	link := "/etc/rc.d/S18quickstart-loop"
	target := "../init.d/quickstart-loop"
	actual, e := os.Readlink(link)
	if e == nil {
		if actual != target {
			return errors.New("LOOP_BOOT_LINK_CONFLICT")
		}
	} else {
		if !os.IsNotExist(e) {
			return e
		}
		if e = unix.Symlinkat(target, int(rc.Fd()), filepath.Base(link)); e != nil {
			return e
		}
		if e = rc.Sync(); e != nil {
			return e
		}
	}
	return installKeepFile()
}
func installKeepFile() error {
	path := "/lib/upgrade/keep.d/quickstart-loop"
	content := "/etc/init.d/quickstart-loop\n/etc/rc.d/S18quickstart-loop\n/etc/quickstart/storage/file-images.json\n"
	return installOwnedFile(path, content, 0644)
}

// Fixed feature files are created once, checked through no-follow descriptors,
// and never replaced if an administrator has changed their content or mode.
func installOwnedFile(path, content string, mode os.FileMode) error {
	return ownedfile.File(path, content, mode)
}

// RestoreDefault only restores explicitly enrolled images. It never resumes a write task.
func RestoreDefault(ctx context.Context) error {
	store := filebacking.Store{Path: filebacking.RegistryPath}
	state, _, e := store.Load()
	if e != nil {
		return e
	}
	if len(state.Images) == 0 {
		return nil
	}
	reader := inventory.New(inventory.SystemHost{})
	manager := execution.New(reader, "/etc/quickstart/storage/tasks")
	service := New(reader, manager, Native{Reader: reader}, store)
	return restoreWithRetry(ctx, func() error { return service.Restore(ctx) })
}

// Early boot owners may still hold the shared writer lease. Wait for that lease
// within the caller's deadline; do not bypass it, or retry a failed disk command.
func restoreWithRetry(ctx context.Context, run func() error) error {
	for {
		e := run()
		if !errors.Is(e, execution.ErrBusy) {
			return e
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
}
func fstab(ctx context.Context) ([]inventory.FstabMount, error) {
	raw, e := (inventory.SystemHost{}).Output(ctx, "uci", "-q", "export", "fstab")
	if e != nil {
		return nil, e
	}
	return inventory.ParseFstab(raw)
}
func approvedMount(ctx context.Context, reader Reader, r inventory.Resource, target string) error {
	if !lease.Held(ctx) {
		return errors.New("LOOP_LEASE_REQUIRED")
	}
	if !appmount.Clean(target) || !strings.HasPrefix(target, "/mnt/") || r.Protected || r.ReadOnly || r.Kind != "filesystem" || r.Filesystem != "ext4" || r.Identity.UUID == "" || !r.Identity.Reliable || r.ReadState != inventory.Fresh {
		return errors.New("LOOP_BOOT_MOUNT_UNVERIFIED")
	}
	snapshot := reader.Snapshot(ctx, true)
	count := 0
	for _, other := range snapshot.Resources {
		if other.Kind == "filesystem" && other.Identity.UUID == r.Identity.UUID {
			count++
		}
	}
	if count != 1 {
		return errors.New("LOOP_BOOT_UUID_NOT_UNIQUE")
	}
	entries, e := fstab(ctx)
	if e != nil {
		return e
	}
	found := false
	for _, entry := range entries {
		if entry.Enabled == "0" {
			continue
		}
		if entry.Target == target && entry.UUID != r.Identity.UUID {
			return errors.New("LOOP_BOOT_TARGET_CONFLICT")
		}
		if entry.UUID != r.Identity.UUID {
			continue
		}
		if entry.Target != target || entry.Label != "" || entry.Device != "" || entry.Options != "" && entry.Options != "rw" && entry.Options != "rw,noatime" && entry.Options != "noatime" {
			return errors.New("LOOP_BOOT_FSTAB_UNSUPPORTED")
		}
		found = true
	}
	if !found {
		return errors.New("LOOP_BOOT_FSTAB_REQUIRED")
	}
	if e = writeguard.ValidateMountDestination(snapshot, r.CurrentPath, target); e != nil {
		return e
	}
	for _, mount := range r.Mounts {
		if mount == target {
			return nil
		}
	}
	fd, e := unix.Open(r.CurrentPath, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if e != nil {
		return e
	}
	block := os.NewFile(uintptr(fd), r.CurrentPath)
	defer block.Close()
	var stat unix.Stat_t
	if e = unix.Fstat(fd, &stat); e != nil || stat.Mode&unix.S_IFMT != unix.S_IFBLK || fmt.Sprintf("%d:%d", unix.Major(uint64(stat.Rdev)), unix.Minor(uint64(stat.Rdev))) != r.Details["majorMinor"] {
		return errors.New("LOOP_BOOT_SOURCE_CHANGED")
	}
	if _, e = ext4info.Read(block, math.MaxUint64, r.Identity.UUID); e != nil {
		return e
	}
	// Keep the checked block descriptor pinned through the mount operation.
	return (ext4.System{}).Mount(ctx, r, target)
}

// A missing carrier is never replaced by an empty directory on overlay.
func (n Native) PrepareCarrier(ctx context.Context, image filebacking.Image) error {
	if e := InstallBootSupport(); e != nil {
		return e
	}
	if n.Reader == nil {
		return errors.New("LOOP_READER_REQUIRED")
	}
	snapshot := n.Reader.Snapshot(ctx, true)
	r, ok := snapshot.Resource(image.Carrier.ResourceID)
	if !ok || r.Identity.UUID != image.Carrier.UUID || r.Identity.Key != image.Carrier.Identity {
		return errors.New("LOOP_BOOT_CARRIER_MISSING")
	}
	byID := map[string]inventory.Resource{}
	for _, r := range snapshot.Resources {
		byID[r.ID] = r
	}
	for _, binding := range image.Carrier.Ancestry {
		id, key, ok := strings.Cut(binding, "|")
		if !ok || byID[id].Identity.Key != key {
			return errors.New("LOOP_BOOT_CARRIER_CHANGED")
		}
	}
	return approvedMount(ctx, n.Reader, r, image.Carrier.MountPoint)
}
func (n Native) BootMounts(ctx context.Context, image filebacking.Image) error {
	if n.Reader == nil {
		return errors.New("LOOP_READER_REQUIRED")
	}
	snapshot := n.Reader.Snapshot(ctx, true)
	related := map[string]bool{}
	for _, r := range snapshot.Resources {
		if r.Kind == "disk" && r.Identity.Key == "file-image:"+image.ID {
			related[r.ID] = true
		}
	}
	for changed := true; changed; {
		changed = false
		for _, r := range snapshot.Resources {
			for _, parent := range r.Parents {
				if related[parent] && !related[r.ID] {
					related[r.ID] = true
					changed = true
				}
			}
		}
	}
	mounts, e := fstab(ctx)
	if e != nil {
		return e
	}
	for _, r := range snapshot.Resources {
		if !related[r.ID] || r.Kind != "filesystem" || r.Filesystem != "ext4" {
			continue
		}
		for _, entry := range mounts {
			if entry.UUID != r.Identity.UUID || entry.Enabled == "0" {
				continue
			}
			if e = approvedMount(ctx, n.Reader, r, entry.Target); e != nil {
				return fmt.Errorf("LOOP_BOOT_FILESYSTEM: %w", e)
			}
		}
	}
	return nil
}
