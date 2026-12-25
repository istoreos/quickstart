package lvm

import (
	"context"
	"errors"
	"github.com/istoreos/quickstart/backend/modules/storage/appmount"
	"github.com/istoreos/quickstart/backend/modules/storage/ext4"
	"github.com/istoreos/quickstart/backend/modules/storage/ext4info"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
	"os"
	"strings"
)

func (n Native) CheckVolumeMount(ctx context.Context, intent ext4.MountIntent) error {
	return (ext4.System{}).CheckMount(ctx, intent)
}

func verifyMountedVolume(path, device string) error {
	f, err := appmount.Open(path, false)
	if err != nil {
		return err
	}
	defer f.Close()
	m, _, err := appmount.Probe(f)
	if err != nil {
		return err
	}
	if m.Target != path || m.Root != "/" || m.Device != device {
		return errors.New("LVM_MOUNT_SOURCE_CHANGED")
	}
	return nil
}

func (s *Session) MountVolume(ctx context.Context, lv inventory.Resource, b writeguard.FilesystemBinding, path string, auto bool) error {
	if auto {
		if err := InstallVolumeBootSupport(); err != nil {
			return err
		}
	}
	return s.mountVolume(ctx, lv, b, path, auto, true)
}

func (s *Session) RestoreVolumeMount(ctx context.Context, lv inventory.Resource, b writeguard.FilesystemBinding, path string) error {
	return s.mountVolume(ctx, lv, b, path, true, false)
}

func (s *Session) mountVolume(ctx context.Context, lv inventory.Resource, b writeguard.FilesystemBinding, path string, auto, persist bool) error {
	return s.withVolume(ctx, lv, func(file *os.File, _ string) error {
		size, err := blockBytes(lv)
		if err != nil {
			return err
		}
		if _, err = ext4info.Read(file, size, b.UUID); err != nil {
			return err
		}
		current := s.reader.Snapshot(ctx, true)
		if err = writeguard.ValidateMountDestination(current, lv.CurrentPath, path); err != nil {
			return err
		}
		fs, ok := volumeFS(current, lv)
		if !ok || fs.Identity.UUID != b.UUID || !fs.Identity.Reliable || len(fs.Mounts) > 1 {
			return errors.New("LVM_FILESYSTEM_CHANGED")
		}
		system := ext4.System{}
		if !persist {
			if err = system.CheckFstabMode(ctx, b.UUID, path, true); err != nil {
				return err
			}
		}
		if err = system.CheckMount(ctx, ext4.MountIntent{UUID: b.UUID, Source: lv.CurrentPath, Target: path, Mounted: len(fs.Mounts) == 1 && fs.Mounts[0] == path}); err != nil {
			return err
		}
		if len(fs.Mounts) == 0 {
			if err = system.MountFilesystem(ctx, lv, path, b); err != nil {
				return err
			}
		} else if fs.Mounts[0] != path {
			return errors.New("LVM_MOUNT_STATE_CHANGED")
		}
		if err = verifyMountedVolume(path, b.MajorMinor); err != nil {
			return err
		}
		// Explicitly disabling automatic mount also reconciles an old UUID entry.
		if persist {
			if err = system.ConfigureMount(ctx, b.UUID, path, auto); err != nil {
				return err
			}
		}
		return system.CheckFstabMode(ctx, b.UUID, path, auto)
	})
}

func (s *Session) UnmountVolume(ctx context.Context, lv inventory.Resource, b writeguard.FilesystemBinding, path string) error {
	return s.withVolume(ctx, lv, func(_ *os.File, _ string) error {
		if err := verifyMountedVolume(path, b.MajorMinor); err != nil {
			return err
		}
		// The shared native path checks the pinned UUID and exact kernel mount
		// records, uses normal umount (never lazy/force), and leaves fstab intact.
		return (ext4.System{}).UnmountFilesystem(ctx, lv, path, b)
	})
}

func (s *Session) ReleaseVolumeMount(ctx context.Context, lv inventory.Resource, b writeguard.FilesystemBinding, path string) error {
	return s.withVolume(ctx, lv, func(_ *os.File, _ string) error {
		current := s.reader.Snapshot(ctx, true)
		actual, ok := current.Resource(lv.ID)
		if !ok || actual.Identity != lv.Identity || len(actual.Mounts) != 0 || len(actual.Consumers) != 0 {
			return errors.New("LVM_OFFLINE_VOLUME_REQUIRED")
		}
		fs, ok := volumeFS(current, actual)
		if !ok || fs.Identity.UUID != b.UUID || len(fs.Mounts) != 0 || len(fs.Consumers) != 0 || fs.Details["configuredMount"] != path || fs.Details["fstabState"] == "ambiguous" || fs.Details["fstabSection"] == "" || strings.HasPrefix(fs.Details["fstabSection"], "@") {
			return errors.New("LVM_MOUNT_POLICY_UNVERIFIED")
		}
		return (ext4.System{}).ReleaseMountPolicy(ctx, b.UUID, path)
	})
}
