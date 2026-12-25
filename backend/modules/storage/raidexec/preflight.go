package raidexec

import (
	"errors"
	"golang.org/x/sys/unix"
	"strconv"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
)

// Validate every erase source before the first disk is touched. The physical
// provider still verifies the actual held descriptor geometry at admission.
func ValidateSources(snapshot inventory.Snapshot, request writeguard.Request) error {
	if !strings.HasPrefix(request.Action, "raid/") {
		return nil
	}
	for _, target := range request.Targets {
		if target.Mode != "erase" {
			continue
		}
		r, ok := snapshot.Resource(target.ID)
		if !ok || r.Kind != "disk" || r.Capacity.BlockBytes == nil {
			return errors.New("RAID_WHOLE_DISK_CAPACITY_UNKNOWN")
		}
		bytes, err := strconv.ParseUint(*r.Capacity.BlockBytes, 10, 64)
		if err != nil || bytes < 48*1024*1024 {
			return errors.New("RAID_DISK_TOO_SMALL: 全部清空目标都需容纳16MiB起始保留区及可用成员空间；尚未修改任何硬盘")
		}
	}
	return nil
}

func checkMDReservationSupport() error {
	fd, err := unix.Open("/sys/module/md_mod/parameters/new_array", unix.O_WRONLY|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if err != nil {
		return errors.New("RAID_CREATE_KERNEL_INTERFACE_UNAVAILABLE: 当前内核无法使用已验证的新阵列创建接口，尚未清空来源")
	}
	return unix.Close(fd)
}
