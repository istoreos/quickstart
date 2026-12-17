package lvm

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/storage/ext4"
	"github.com/istoreos/quickstart/backend/modules/storage/ext4info"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"golang.org/x/sys/unix"
)

var lvmUUID = regexp.MustCompile(`^[A-Za-z0-9-]{1,64}$`)
var fsUUID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func validVolume(p ownership.Pool, v ownership.Volume) error {
	if err := validPool(p); err != nil {
		return err
	}
	if v.PoolID != p.ID || p.State != "ready" {
		return errors.New("LVM_VOLUME_POOL_MISMATCH")
	}
	return (ownership.Registry{Version: 1, Pools: []ownership.Pool{p}, Volumes: []ownership.Volume{v}}).Validate()
}
func volumeSize(size uint64) error {
	if size < 16*1024*1024 || size >= 1<<44 || size%extentBytes != 0 {
		return errors.New("LVM_VOLUME_SIZE_UNVALIDATED")
	}
	return nil
}
func (s *Session) CreateVolume(ctx context.Context, p ownership.Pool, v ownership.Volume, size uint64) error {
	if err := s.volumeAllowed(p, v); err != nil {
		return err
	}
	if err := validVolume(p, v); err != nil {
		return err
	}
	if err := volumeSize(size); err != nil {
		return err
	}
	args := []string{"--yes", "--type", "thin", "--virtualsize", strconv.FormatUint(size/512, 10) + "s", "--thinpool", p.PoolName, "--name", v.Name, "--addtag", p.Tag, "--monitor", "n", "--devices", s.alias, "--nohints"}
	if v.Purpose == "generic" {
		args = append(args, "--addtag", ownership.VolumeTag(v.ID))
	}
	args = append(args, p.VGName)
	_, err := s.run(ctx, "创建未接入的系统应用卷", "lvcreate", args...)
	return err
}
func (s *Session) GrowVolume(ctx context.Context, p ownership.Pool, v ownership.Volume, size uint64) error {
	if err := s.volumeAllowed(p, v); err != nil {
		return err
	}
	if err := validVolume(p, v); err != nil {
		return err
	}
	if err := volumeSize(size); err != nil {
		return err
	}
	if !lvmUUID.MatchString(v.UUID) || !lvmUUID.MatchString(p.VGUUID) {
		return errors.New("LVM_VOLUME_UUID_INVALID")
	}
	return s.growByIdentity(ctx, p, v, size)
}
func (s *Session) DeleteVolume(ctx context.Context, p ownership.Pool, v ownership.Volume) error {
	if err := s.volumeAllowed(p, v); err != nil {
		return err
	}
	if err := validVolume(p, v); err != nil {
		return err
	}
	if !lvmUUID.MatchString(v.UUID) || !lvmUUID.MatchString(p.VGUUID) {
		return errors.New("LVM_VOLUME_UUID_INVALID")
	}
	if v.Purpose == "generic" {
		if err := s.verify(ctx); err != nil {
			return err
		}
		system := ext4.System{}
		if err := system.CheckNoPendingFstab(ctx); err != nil {
			return err
		}
		if err := system.CheckNoFstabUUID(ctx, v.FSUUID); err != nil {
			return err
		}
	}
	_, err := s.run(ctx, "删除无使用者的已登记LV", "lvremove", "--yes", "--select", "lv_uuid="+v.UUID+"&&vg_uuid="+p.VGUUID, "--devices", s.alias, "--nohints", p.VGName)
	return err
}

func (s *Session) withVolume(ctx context.Context, r inventory.Resource, run func(*os.File, string) error) error {
	if err := s.volumeResourceAllowed(r); err != nil {
		return err
	}
	admit := func(r inventory.Resource) error {
		if r.Kind != "lv" || r.Owner != "system" || r.Protected || r.ReadOnly || r.ReadState != inventory.Fresh || !r.Identity.Reliable || r.Details["segtype"] != "thin" || r.Details["systemOwnershipState"] != "verified" {
			return errors.New("LVM_OWNED_THIN_VOLUME_REQUIRED")
		}
		return nil
	}
	return s.withPinnedVolume(ctx, r, admit, run)
}

// Both owners share the same descriptor/alias/geometry checks. Admission is
// private: the generic caller above always rejects a protected root.
func (s *Session) withPinnedVolume(ctx context.Context, r inventory.Resource, admit func(inventory.Resource) error, run func(*os.File, string) error) error {
	if err := s.verify(ctx); err != nil {
		return err
	}
	if err := admit(r); err != nil {
		return err
	}
	fd, err := unix.Open(r.CurrentPath, unix.O_RDWR|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	f := os.NewFile(uintptr(fd), r.CurrentPath)
	defer f.Close()
	if err = sourceGeometry(f, r); err != nil {
		return err
	}
	alias := filepath.Join(s.dir, "volume")
	if err = os.Link(r.CurrentPath, alias); err != nil {
		return err
	}
	defer os.Remove(alias)
	var original, linked unix.Stat_t
	if err = unix.Fstat(fd, &original); err != nil {
		return err
	}
	if err = unix.Lstat(alias, &linked); err != nil || linked.Mode&unix.S_IFMT != unix.S_IFBLK || original.Dev != linked.Dev || original.Ino != linked.Ino || original.Rdev != linked.Rdev {
		return errors.New("LVM_VOLUME_ALIAS_CHANGED")
	}
	actual, ok := s.reader.Snapshot(ctx, true).Resource(r.ID)
	if !ok || actual.Revision != r.Revision || actual.CurrentPath != r.CurrentPath || actual.Identity != r.Identity || admit(actual) != nil {
		return errors.New("LVM_VOLUME_CHANGED_AFTER_OPEN")
	}
	if err = sourceGeometry(f, actual); err != nil {
		return err
	}
	return run(f, alias)
}
func (s *Session) FormatVolume(ctx context.Context, r inventory.Resource, uuid string) error {
	if !fsUUID.MatchString(uuid) {
		return errors.New("LVM_FILESYSTEM_UUID_INVALID")
	}
	return s.withVolume(ctx, r, func(f *os.File, alias string) error {
		// Freshly created, zeroed thin blocks must not have a prior signature.
		cmd := exec.CommandContext(ctx, "blkid", "-p", "-o", "export", alias)
		out, diagnostic := &output{}, &output{}
		cmd.Stdout = out
		cmd.Stderr = diagnostic
		err := cmd.Run()
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 2 || strings.TrimSpace(out.String()) != "" || strings.TrimSpace(diagnostic.String()) != "" {
			return fmt.Errorf("LVM_NEW_VOLUME_SIGNATURE_UNEXPECTED: %v; %s", err, diagnostic.String())
		}
		_, err = s.runWithFiles(ctx, []*os.File{f}, "格式化新建卷为EXT4", "mkfs.ext4", "-F", "-b", "4096", "-E", "nodiscard,lazy_itable_init=1", "-U", uuid, alias)
		return err
	})
}

// ReformatVolume is deliberately separate from FormatVolume: it accepts only
// the registered old EXT4 and a fresh UUID, never a blank or foreign device.
func (s *Session) ReformatVolume(ctx context.Context, r inventory.Resource, oldUUID, newUUID string) error {
	if !fsUUID.MatchString(oldUUID) || !fsUUID.MatchString(newUUID) || oldUUID == newUUID || len(r.Mounts) != 0 {
		return errors.New("LVM_REFORMAT_IDENTITY_INVALID")
	}
	if ns := s.volumeNamespace; ns == nil || ns.volume == nil || ns.volume.FSUUID != oldUUID || ns.volume.PendingFSUUID != newUUID || ns.volume.State != "reformatting" {
		return errors.New("LVM_REFORMAT_INTENT_REQUIRED")
	}
	return s.withVolume(ctx, r, func(f *os.File, alias string) error {
		size, err := blockBytes(r)
		if err != nil {
			return err
		}
		if _, err = ext4info.Read(f, size, oldUUID); err != nil {
			return errors.New("LVM_OLD_FILESYSTEM_CHANGED")
		}
		system := ext4.System{}
		if err = system.CheckNoPendingFstab(ctx); err != nil {
			return err
		}
		if err = system.CheckNoFstabUUID(ctx, oldUUID); err != nil {
			return err
		}
		_, err = s.runWithFiles(ctx, []*os.File{f}, "重新格式化已登记卷为EXT4", "mkfs.ext4", "-F", "-b", "4096", "-E", "nodiscard,lazy_itable_init=1", "-U", newUUID, alias)
		return err
	})
}

// VerifyFilesystem is read-only and requires the same pinned LV/PV identity
// as initialization. An interrupted initializer may adopt its complete EXT4;
// it must not repeat mkfs merely because the task's completion was lost.
func (s *Session) VerifyFilesystem(ctx context.Context, r inventory.Resource, uuid string) error {
	if !fsUUID.MatchString(uuid) || len(r.Mounts) != 0 {
		return errors.New("LVM_OFFLINE_FILESYSTEM_REQUIRED")
	}
	return s.withVolume(ctx, r, func(f *os.File, alias string) error {
		size, err := blockBytes(r)
		if err != nil {
			return err
		}
		if _, err = ext4info.Read(f, size, uuid); err != nil {
			return err
		}
		_, err = s.runWithFiles(ctx, []*os.File{f}, "只读核实已有EXT4完整性", "e2fsck", "-f", "-n", alias)
		return err
	})
}

// FilesystemInfo reads the same pinned LV used by the owning workflow. Journal
// flags are facts only; this method neither mounts nor repairs the filesystem.
func (s *Session) FilesystemInfo(ctx context.Context, r inventory.Resource, uuid string) (ext4info.Info, error) {
	var info ext4info.Info
	if !fsUUID.MatchString(uuid) || len(r.Mounts) != 0 {
		return info, errors.New("LVM_OFFLINE_FILESYSTEM_REQUIRED")
	}
	err := s.withVolume(ctx, r, func(f *os.File, _ string) error {
		size, err := blockBytes(r)
		if err != nil {
			return err
		}
		info, err = ext4info.Read(f, size, uuid)
		return err
	})
	return info, err
}
func (s *Session) GrowFilesystem(ctx context.Context, r inventory.Resource, uuid string) error {
	return s.withVolume(ctx, r, func(f *os.File, alias string) error {
		size, err := blockBytes(r)
		if err != nil {
			return err
		}
		info, err := ext4info.Read(f, size, uuid)
		if err != nil {
			return err
		}
		if info.State&2 != 0 {
			return errors.New("EXT4_NEEDS_CHECK: 文件系统记录错误，请先处理检查，不自动修复")
		}
		if len(r.Mounts) == 0 && !info.OfflineResizeReady {
			return errors.New("EXT4_CHECK_REQUIRED: 离线扩容前需要文件系统检查，不强制跳过")
		}
		if len(r.Mounts) > 0 {
			feature, e := os.ReadFile("/sys/fs/ext4/features/meta_bg_resize")
			if e != nil || strings.TrimSpace(string(feature)) != "supported" {
				return errors.New("EXT4_ONLINE_RESIZE_UNKNOWN")
			}
			if len(r.Mounts) != 1 {
				return errors.New("EXT4_GROW_SINGLE_MOUNT_REQUIRED")
			}
			return ext4.GrowMounted(ctx, f, r.Mounts[0], uuid, size)
		}
		_, err = s.runWithFiles(ctx, []*os.File{f}, "单独扩展EXT4文件系统", "resize2fs", alias)
		return err
	})
}
