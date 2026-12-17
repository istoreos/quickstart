package lvm

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/storage/ext4"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
)

func (m *Service) availableVolumeBytes(s inventory.Snapshot, target inventory.Resource) (string, error) {
	registry, _, err := m.store.Load()
	if err != nil {
		return "", err
	}
	for _, pool := range registry.Pools {
		if target.Identity.UUID == pool.PoolUUID {
			if err = validateContents(s, registry, pool, ""); err != nil {
				return "", err
			}
			if err = checkReservation(s, registry, pool, "", 0); err != nil {
				return "", err
			}
			left, err := blockBytes(target)
			if err != nil {
				return "", err
			}
			for _, volume := range registry.Volumes {
				if volume.PoolID == pool.ID {
					reserved, err := number(volume.ReservationBytes)
					if err != nil || reserved > left {
						return "", errors.New("LVM_RESERVATION_UNKNOWN")
					}
					left -= reserved
				}
			}
			return fmt.Sprint(left / extentBytes * extentBytes), nil
		}
	}
	return "", errors.New("LVM_REGISTERED_OWNER_REQUIRED")
}

// Optional seam preserves providers for legacy format-only requests. Generic
// plans that need mounting fail before admission if this seam is unavailable.
type volumeFilesystemProvider interface {
	CheckVolumeMount(context.Context, ext4.MountIntent) error
}
type volumeFilesystemBound interface {
	MountVolume(context.Context, inventory.Resource, writeguard.FilesystemBinding, string, bool) error
	UnmountVolume(context.Context, inventory.Resource, writeguard.FilesystemBinding, string) error
}
type volumeMountPolicyReleaser interface {
	ReleaseVolumeMount(context.Context, inventory.Resource, writeguard.FilesystemBinding, string) error
}

func initializesVolume(kind string) bool {
	return kind == "create-system-volume" || kind == "finish-system-volume" || kind == "initialize-system-volume"
}
func mountsVolume(op Operation) bool {
	return op.Volume.Purpose == "generic" && op.Volume.Initialization == "mount" && (initializesVolume(op.Kind) || op.Kind == "mount-system-volume")
}

func defaultVolumeMount(id string) string { return "/mnt/volume-" + id }

func setInitialization(v *ownership.Volume, d Draft) error {
	init := d.Initialization
	if init == "" {
		init = "mount"
	}
	if init != "raw" && init != "format" && init != "mount" {
		return errors.New("LVM_INITIALIZATION_INVALID")
	}
	v.Initialization, v.MountPoint, v.AutoMount = init, "", false
	if init != "mount" {
		if d.MountPoint != "" || d.AutoMount != nil && *d.AutoMount {
			return errors.New("LVM_INITIALIZATION_MOUNT_CONFLICT")
		}
		return nil
	}
	v.MountPoint = strings.TrimSpace(d.MountPoint)
	if v.MountPoint == "" {
		v.MountPoint = defaultVolumeMount(v.ID)
	}
	if !strings.HasPrefix(v.MountPoint, "/mnt/") || filepath.Clean(v.MountPoint) != v.MountPoint || strings.ContainsAny(v.MountPoint, "\x00\r\n") {
		return errors.New("MOUNT_PATH_INVALID: 挂载目录须位于 /mnt 下")
	}
	v.AutoMount = d.AutoMount == nil || *d.AutoMount
	return nil
}

func (m *Service) checkVolumeMount(ctx context.Context, s inventory.Snapshot, op Operation, strict bool) error {
	v := op.Volume
	if v.Initialization != "mount" {
		return nil
	}
	provider, ok := m.provider.(volumeFilesystemProvider)
	if !ok {
		return errors.New("LVM_MOUNT_NOT_CONNECTED")
	}
	if err := writeguard.ValidateMountDestination(s, op.Target.CurrentPath, v.MountPoint); err != nil {
		return err
	}
	if !strict {
		return nil
	}
	return provider.CheckVolumeMount(ctx, ext4.MountIntent{UUID: v.FSUUID, Source: op.Target.CurrentPath, Target: v.MountPoint, Mounted: len(op.Filesystem.Mounts) == 1 && op.Filesystem.Mounts[0] == v.MountPoint})
}

// Only the owning LVM workflow may construct this binding, after checking the
// registry, LV UUID, pool ancestry and source. Ordinary UUID eligibility stays
// restricted to its existing disk/partition policy.
func ownedFilesystemBinding(s inventory.Snapshot, lv inventory.Resource, v ownership.Volume) (writeguard.FilesystemBinding, error) {
	var b writeguard.FilesystemBinding
	fs, ok := volumeFS(s, lv)
	if !ok || fs.ReadState != inventory.Fresh || !fs.Identity.Reliable || fs.Protected || fs.ReadOnly || fs.Filesystem != "ext4" || fs.Identity.UUID != v.FSUUID || fs.CurrentPath != lv.CurrentPath || lv.Kind != "lv" || lv.Details["segtype"] != "thin" || !lv.Identity.Reliable || lv.Protected || lv.ReadOnly || lv.Identity.UUID != v.UUID || lv.Owner != "system" || lv.Details["systemOwnershipState"] != "verified" || lv.Details["majorMinor"] == "" || lv.Capacity.BlockBytes == nil || fs.Details["majorMinor"] != "" && fs.Details["majorMinor"] != lv.Details["majorMinor"] {
		return b, errors.New("LVM_FILESYSTEM_PROOF_REQUIRED")
	}
	for _, other := range s.Resources {
		if other.Kind == "filesystem" && other.ID != fs.ID && strings.EqualFold(other.Identity.UUID, v.FSUUID) {
			return b, errors.New("FILESYSTEM_IDENTITY_AMBIGUOUS")
		}
	}
	if len(fs.Mounts) > 1 || strings.Contains(fs.Details["mountRecords"], "\n") {
		return b, errors.New("MOUNT_SCOPE_UNSUPPORTED")
	}
	return writeguard.FilesystemBinding{BlockID: lv.ID, FilesystemID: fs.ID, UUID: v.FSUUID, Path: lv.CurrentPath, MajorMinor: lv.Details["majorMinor"], Bytes: *lv.Capacity.BlockBytes, BootID: lv.Details["bootID"], MountRecords: fs.Details["mountRecords"]}, nil
}

func genericVolumeSteps(op Operation) []string {
	if op.Kind == "unmount-system-volume" {
		return []string{"核对所属卷、文件系统与实际使用者", "正常卸载；不强制或延迟卸载", "核对 UUID 与实际结果，保留文件和开机配置"}
	}
	if op.Kind == "release-system-volume-mount" {
		return volumeSteps(op.Kind)
	}
	if op.Kind == "grow-system-volume" || op.Kind == "grow-system-filesystem" || op.Kind == "delete-system-volume" || op.Kind == "reformat-system-volume" || op.Kind == "finish-reformat-system-volume" {
		return volumeSteps(op.Kind)
	}
	steps := []string{"核对卷来源、容量和初始化目标"}
	if op.ReconcilesUUID {
		steps = append(steps, "核对创建专属标记并登记已发现的 LV UUID，不重新创建")
	}
	if op.Kind == "create-system-volume" {
		steps = append(steps, "持久保存卷意图，创建并登记真实 LV UUID")
	}
	if op.Volume.InitialAlias != "" {
		steps = append(steps, "保存显示名称，不改变内部卷名、UUID或目录")
	}
	if initializesVolume(op.Kind) && op.Volume.Initialization != "raw" && op.Filesystem.ID == "" {
		steps = append(steps, "仅初始化已确认未格式化卷，核实 EXT4 与 UUID")
	}
	if mountsVolume(op) {
		steps = append(steps, "保留文件挂载至 "+op.Volume.MountPoint, "按选择核对开机自动挂载设置")
	}
	return append(steps, "读回实际结果，保存已完成阶段；失败不自动回滚")
}
