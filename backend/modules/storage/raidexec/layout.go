package raidexec

import (
	"errors"
	"math/big"
	"strconv"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
)

// A verified member transition authorizes only its own member-set change.
// Never project an entire new MD revision over an unapproved level, layout,
// component size, configured count or logical-capacity change.
func verifyArrayLayout(before, after inventory.Resource, growCount *uint64) error {
	for _, key := range []string{"mdLevel", "mdLayout", "mdComponentKiB"} {
		if before.Details[key] == "" || after.Details[key] != before.Details[key] {
			return errors.New("RAID_LAYOUT_CHANGED: 阵列级别、布局或成员可用尺寸未核实或发生变化")
		}
	}
	if before.Capacity.BlockBytes == nil || after.Capacity.BlockBytes == nil || before.Details["mdRaidDevices"] == "" {
		return errors.New("RAID_LAYOUT_UNKNOWN")
	}
	if growCount == nil {
		if before.Details["mdRaidDevices"] != after.Details["mdRaidDevices"] || *before.Capacity.BlockBytes != *after.Capacity.BlockBytes {
			return errors.New("RAID_LAYOUT_CHANGED: 此成员操作未批准改变配置成员数或逻辑容量")
		}
		return nil
	}
	if after.Details["mdRaidDevices"] != strconv.FormatUint(*growCount, 10) {
		return errors.New("RAID_GROW_COUNT_NOT_VERIFIED")
	}
	component, ok := new(big.Int).SetString(before.Details["mdComponentKiB"], 10)
	if !ok || component.Sign() <= 0 {
		return errors.New("RAID_COMPONENT_SIZE_UNKNOWN")
	}
	bytes := new(big.Int).Mul(component, big.NewInt(1024))
	count := *growCount
	switch before.Details["mdLevel"] {
	case "raid1":
	case "raid5":
		if count < 3 {
			return errors.New("RAID_GROW_COUNT_INVALID")
		}
		bytes.Mul(bytes, new(big.Int).SetUint64(count-1))
	case "raid6":
		if count < 4 {
			return errors.New("RAID_GROW_COUNT_INVALID")
		}
		bytes.Mul(bytes, new(big.Int).SetUint64(count-2))
	case "raid10":
		layout, err := strconv.ParseUint(before.Details["mdLayout"], 10, 32)
		copies := (layout & 255) * ((layout >> 8) & 255)
		if err != nil || copies == 0 {
			return errors.New("RAID10_LAYOUT_UNKNOWN")
		}
		bytes.Mul(bytes, new(big.Int).SetUint64(count))
		bytes.Div(bytes, new(big.Int).SetUint64(copies))
	default:
		return errors.New("RAID_GROW_LEVEL_NOT_VERIFIED")
	}
	if bytes.String() != *after.Capacity.BlockBytes {
		if *after.Capacity.BlockBytes == *before.Capacity.BlockBytes {
			if after.Details["mdSyncAction"] == "reshape" {
				return nil
			}
			// lsblk may precede the final kernel activity sample in this snapshot.
			return pendingTransition
		}
		return errors.New("RAID_GROW_CAPACITY_NOT_VERIFIED")
	}
	return nil
}

func verifyMemberArray(before, after inventory.Resource) error {
	if err := arrayUnchangedFilesystem(before, after); err != nil {
		return err
	}
	return verifyArrayLayout(before, after, nil)
}
