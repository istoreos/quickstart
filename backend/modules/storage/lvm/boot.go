package lvm

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/appmount"
	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/ownedfile"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
	"golang.org/x/sys/unix"
)

const oldVolumeBootScript = "#!/bin/sh /etc/rc.common\n# quickstart-generic-volumes-boot-v1\nSTART=19\nboot() {\n /usr/sbin/quickstart storage-guard volume-boot\n}\n"
const standaloneVolumeBootScript = "#!/bin/sh /etc/rc.common\n# quickstart-generic-volumes-boot-v1\nSTART=19\nboot() {\n /usr/libexec/quickstart-storage-guard volume-boot\n}\n"
const volumeBootScript = "#!/bin/sh /etc/rc.common\n# quickstart-generic-volumes-boot-v2\nSTART=19\nboot() {\n /usr/sbin/quickstart storage-internal volume-boot\n}\n"

// MigrateVolumeBootSupport upgrades only the exact script published by the
// previous release. An unrelated system-owned init script is never replaced.
func MigrateVolumeBootSupport() error {
	return migrateVolumeBootScript("/etc/init.d/quickstart-volumes")
}

func migrateVolumeBootScript(path string) error {
	parent, err := appmount.Open(filepath.Dir(path), false)
	if err != nil {
		return err
	}
	defer parent.Close()
	fd, err := unix.Openat(int(parent.Fd()), filepath.Base(path), unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if errors.Is(err, unix.ENOENT) {
		return nil
	}
	if err != nil {
		return err
	}
	file := os.NewFile(uintptr(fd), path)
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0755 {
		return errors.New("LVM_BOOT_SCRIPT_UNTRUSTED")
	}
	var stat unix.Stat_t
	if err := unix.Fstat(fd, &stat); err != nil || stat.Uid != uint32(os.Geteuid()) {
		return errors.New("LVM_BOOT_SCRIPT_UNTRUSTED")
	}
	raw, err := io.ReadAll(io.LimitReader(file, int64(len(oldVolumeBootScript)+len(standaloneVolumeBootScript)+len(volumeBootScript)+1)))
	if err != nil {
		return err
	}
	if string(raw) == volumeBootScript {
		return nil
	}
	if string(raw) != oldVolumeBootScript && string(raw) != standaloneVolumeBootScript {
		return errors.New("LVM_BOOT_SCRIPT_CONFLICT")
	}
	temp, err := os.CreateTemp(filepath.Dir(path), ".quickstart-volumes-*")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	if _, err = io.Copy(temp, strings.NewReader(volumeBootScript)); err != nil {
		temp.Close()
		return err
	}
	if err = temp.Chmod(0755); err != nil {
		temp.Close()
		return err
	}
	if err = temp.Sync(); err != nil {
		temp.Close()
		return err
	}
	if err = temp.Close(); err != nil {
		return err
	}
	current, err := os.Lstat(path)
	if err != nil || !os.SameFile(info, current) {
		return errors.New("LVM_BOOT_SCRIPT_CHANGED")
	}
	if err = os.Rename(temp.Name(), path); err != nil {
		return err
	}
	return parent.Sync()
}

// The feature owns its own boot entry, not LVM, block-mount or application init.
// A service restart never remounts an explicitly unmounted generic volume.
func InstallVolumeBootSupport() error {
	if err := MigrateVolumeBootSupport(); err != nil {
		return err
	}
	if err := ownedfile.File("/etc/init.d/quickstart-volumes", volumeBootScript, 0755); err != nil {
		return err
	}
	rc, err := appmount.Open("/etc/rc.d", false)
	if err != nil {
		return err
	}
	defer rc.Close()
	const link, target = "S19quickstart-volumes", "../init.d/quickstart-volumes"
	actual, err := os.Readlink("/etc/rc.d/" + link)
	if err == nil {
		if actual != target {
			return errors.New("LVM_BOOT_LINK_CONFLICT")
		}
	} else {
		if !os.IsNotExist(err) {
			return err
		}
		if err = unix.Symlinkat(target, int(rc.Fd()), link); err != nil {
			return err
		}
		if err = rc.Sync(); err != nil {
			return err
		}
	}
	return ownedfile.File("/lib/upgrade/keep.d/quickstart-volumes", "/etc/init.d/quickstart-volumes\n/etc/rc.d/S19quickstart-volumes\n/etc/quickstart/storage/system-volumes.json\n", 0644)
}

type volumeBootBound interface {
	RestoreVolumeMount(context.Context, inventory.Resource, writeguard.FilesystemBinding, string) error
}

// RestoreAutoMounts restores only a completed, explicitly opted-in generic
// volume. Reuse current pool/LV/UUID/consumer admission and the pinned provider;
// never resume a partial task, initialize an EXT4, or rewrite configuration.
func (m *Service) RestoreAutoMounts(ctx context.Context) error {
	return m.tasks.WithHostLease(ctx, func(ctx context.Context) error {
		registry, raw, err := m.store.Load()
		if err != nil {
			return err
		}
		for _, volume := range registry.Volumes {
			if volume.Purpose != "generic" || volume.State != "ready" || !volume.AutoMount || volume.Initialization != "mount" {
				continue
			}
			snapshot := m.reader.Snapshot(ctx, true)
			req, _, err := m.compileVolume(ctx, snapshot, Draft{Kind: "mount-system-volume", ResourceID: "lv:" + volume.UUID, MountPoint: volume.MountPoint}, true)
			if err != nil {
				return err
			}
			var params Parameters
			if err = json.Unmarshal(req.Parameters, &params); err != nil || len(params.Operations) != 1 {
				return errors.New("LVM_BOOT_OPERATION_UNKNOWN")
			}
			op := params.Operations[0]
			work := &volumeWork{service: m, op: op, registry: registry, original: raw, volume: volume}
			if err = work.check(ctx); err != nil {
				return err
			}
			held := context.WithValue(ctx, volumeNamespaceKey{}, &volumeNamespace{pool: op.Pool, volume: &work.volume})
			bound, err := m.provider.Open(held, op.Source, work.check)
			if err != nil {
				return err
			}
			err = func() error {
				defer bound.Close()
				restore, ok := bound.(volumeBootBound)
				if !ok {
					return errors.New("LVM_BOOT_NOT_CONNECTED")
				}
				binding, err := ownedFilesystemBinding(snapshot, op.Target, volume)
				if err != nil {
					return err
				}
				return restore.RestoreVolumeMount(held, op.Target, binding, volume.MountPoint)
			}()
			if err != nil {
				return err
			}
		}
		return nil
	})
}

func RestoreDefaultVolumes(ctx context.Context) error {
	reader := inventory.New(inventory.SystemHost{})
	manager := execution.New(reader, "/etc/quickstart/storage/tasks")
	service := New(reader, manager, Native{Reader: reader}, ownership.Store{Path: ownership.Path})
	for {
		err := service.RestoreAutoMounts(ctx)
		if !errors.Is(err, execution.ErrBusy) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
}
