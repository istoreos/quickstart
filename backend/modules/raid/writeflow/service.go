package writeflow

import (
	"context"
	"errors"
	"fmt"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"regexp"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/raid/writecommands"
	"github.com/istoreos/quickstart/backend/utils"
)

type Partition struct {
	MountPoint string
	Path       string
	IsRaidOn   bool
}

type Disk struct {
	Path       string
	Partitions []Partition
}

type CreateInput struct {
	Level       string
	DevicePaths []string
}

type DeleteInput struct {
	Path      string
	MountPath string
	Members   []string
}

type MemberInput struct {
	Path       string
	MemberPath string
}

type RecoverInput struct {
	Path               string
	MemberPath         string
	CheckRaidPartition bool
}

type Store interface {
	ReadDisk(ctx context.Context, name string) (*Disk, error)
	Unmount(ctx context.Context, mountPoint string) error
	Erase(ctx context.Context, path string) error
	MakeRaidPart(ctx context.Context, path string) (string, error)
	WaitAfterPartition(ctx context.Context)
	WaitAfterCreate(ctx context.Context)
	FindFreeMd(min int) int
	CheckCreateDestination(context.Context, string) error
	RunCreate(ctx context.Context, path, level string, members []string) error
	InitializeNewArrayGPT(ctx context.Context, path string) error
	ArrayUUID(ctx context.Context, path string) (string, error)
	GenerateMdadmConfig(ctx context.Context, removedUUID string) error
	UnmountMountPath(ctx context.Context, mountPath string) error
	RunDelete(ctx context.Context, path string, members []string) error
	RemoveDeletedDevice(ctx context.Context, path string)
	ActiveDeviceCount(ctx context.Context, path string) (uint64, error)
	RunAdd(ctx context.Context, path, member string) (string, error)
	Grow(ctx context.Context, path string, count uint64) error
	RunRemove(ctx context.Context, path, member string) error
	RunRecover(ctx context.Context, path, member string) error
}

type Service struct {
	store Store
}

func NewService(store Store) *Service {
	return &Service{store: store}
}

func (svc *Service) Create(ctx context.Context, input CreateInput) (string, error) {
	level := writecommands.NormalizeLevel(input.Level)
	if err := writecommands.ValidateMemberCount(level, len(input.DevicePaths)); err != nil {
		return "", err
	}

	diskPartPaths := make([]string, 0, len(input.DevicePaths))
	disks := make([]*Disk, 0, len(input.DevicePaths))
	seen := make(map[string]bool)
	for _, devicePath := range input.DevicePaths {
		if !utils.ValidDevicePath(devicePath) || seen[devicePath] {
			return "", errors.New("无效或重复的成员设备")
		}
		seen[devicePath] = true
		name := deviceNameFromPath(devicePath)
		disk, err := svc.store.ReadDisk(ctx, name)
		if err != nil {
			return "", err
		}
		if disk == nil || disk.Path != devicePath {
			return "", errors.New("disk not found")
		}
		for _, part := range disk.Partitions {
			if strings.HasPrefix(part.MountPoint, "Raid Member:") {
				return "", errors.New(part.MountPoint + " already found")
			}
		}
		disks = append(disks, disk)
	}
	idx := svc.store.FindFreeMd(0)
	if idx == -1 {
		return "", errors.New("生成raid路径失败")
	}
	path := fmt.Sprintf("/dev/md%v", idx)
	if err := svc.store.CheckCreateDestination(ctx, path); err != nil {
		return "", err
	}
	// Validate every member and finish all unmounts before erasing any disk.
	for _, disk := range disks {
		for _, part := range disk.Partitions {
			if len(part.MountPoint) > 0 && part.MountPoint != "" {
				if err := svc.store.Unmount(ctx, part.MountPoint); err != nil {
					return "", err
				}
			}
		}
	}
	for _, disk := range disks {
		if err := svc.store.Erase(ctx, disk.Path); err != nil {
			return "", err
		}
		partPath, err := svc.store.MakeRaidPart(ctx, disk.Path)
		if err != nil {
			return "", err
		}
		diskPartPaths = append(diskPartPaths, partPath)
	}
	svc.store.WaitAfterPartition(ctx)

	if err := svc.store.RunCreate(ctx, path, level, diskPartPaths); err != nil {
		return "", fmt.Errorf("raid创建失败；请先核对当前阵列与任务，不要重复清盘: %w", err)
	}
	if err := svc.store.GenerateMdadmConfig(ctx, ""); err != nil {
		return "", err
	}
	// The newly created MD may expose old bytes from its former member disks.
	// Give it an empty GPT while the signed RAID create scope is still held;
	// otherwise the partition editor correctly refuses to treat it as blank.
	if err := svc.store.InitializeNewArrayGPT(ctx, path); err != nil {
		return "", fmt.Errorf("PARTIAL_RAID_CREATE: 阵列与启动配置已建立，但阵列分区表初始化失败；请核对原任务，不要重新清盘: %w", err)
	}

	svc.store.WaitAfterCreate(ctx)
	return path, nil
}

func (svc *Service) Delete(ctx context.Context, input DeleteInput) error {
	uuid, err := svc.store.ArrayUUID(ctx, input.Path)
	if err != nil || uuid == "" {
		return fmt.Errorf("删除前无法核实阵列UUID: %v", err)
	}
	if input.MountPath != "" {
		if err := svc.store.UnmountMountPath(ctx, input.MountPath); err != nil {
			return errors.New("卸载磁盘失败" + err.Error())
		}
	}

	if err := svc.store.RunDelete(ctx, input.Path, input.Members); err != nil {
		return errors.New("raid删除失败" + err.Error())
	}

	svc.store.RemoveDeletedDevice(ctx, input.Path)
	return svc.store.GenerateMdadmConfig(ctx, uuid)
}

func (svc *Service) Add(ctx context.Context, input MemberInput) error {
	count, err := svc.store.ActiveDeviceCount(ctx, input.Path)
	if err != nil {
		return fmt.Errorf("读取当前阵列成员数失败: %w", err)
	}
	if count == 0 || count == ^uint64(0) {
		return errors.New("当前阵列成员数未核实，尚未修改新成员")
	}
	if err := svc.store.Erase(ctx, input.MemberPath); err != nil {
		return err
	}
	partPath, err := svc.store.MakeRaidPart(ctx, input.MemberPath)
	if err != nil {
		return err
	}
	svc.store.WaitAfterPartition(ctx)

	count += 1
	stderr, err := svc.store.RunAdd(ctx, input.Path, partPath)
	if err != nil {
		return errors.New("扩充成员失败 " + stderr)
	}
	if err := svc.store.Grow(ctx, input.Path, count); err != nil {
		return fmt.Errorf("PARTIAL_RAID_ADD: 成员已加入，但阵列扩展失败；请核对当前状态，不要重新清空成员: %w", err)
	}
	return nil
}

func (svc *Service) Remove(ctx context.Context, input MemberInput) error {
	if err := svc.store.RunRemove(ctx, input.Path, input.MemberPath); err != nil {
		return fmt.Errorf("移除成员失败；请核对已完成步骤和当前成员状态: %w", err)
	}
	return nil
}

func (svc *Service) Recover(ctx context.Context, input RecoverInput) error {
	memberPath := input.MemberPath
	checkRaidPart := false
	if input.CheckRaidPartition {
		disk, _ := svc.store.ReadDisk(ctx, input.MemberPath)
		if disk != nil && len(disk.Partitions) == 1 {
			part := disk.Partitions[0]
			if part.IsRaidOn {
				memberPath = part.Path
				checkRaidPart = true
			}
		}
	}

	if confirmed, required := lease.ExistingRaidMember(ctx); required && (!checkRaidPart || confirmed != input.MemberPath) {
		return errors.New("RAID_MEMBER_CHANGED: 已有成员信息变化，拒绝退回清盘分支")
	}
	if !checkRaidPart {
		if err := svc.store.Erase(ctx, input.MemberPath); err != nil {
			return err
		}
		partPath, err := svc.store.MakeRaidPart(ctx, input.MemberPath)
		if err != nil {
			return err
		}
		memberPath = partPath
	}

	svc.store.WaitAfterPartition(ctx)

	if err := svc.store.RunRecover(ctx, input.Path, memberPath); err != nil {
		return fmt.Errorf("恢复失败；请核对当前成员状态: %w", err)
	}
	return nil
}

func deviceNameFromPath(path string) string {
	match := regexp.MustCompile(`/dev/(\w+)`).FindStringSubmatch(path)
	if match == nil {
		return ""
	}
	return match[1]
}
