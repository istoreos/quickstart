package raidexec

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	raidinventory "github.com/istoreos/quickstart/backend/modules/raid/inventory"
	"github.com/istoreos/quickstart/backend/modules/raid/mdadmconfig"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
)

func (s *Session) arraySource(path string) (*Handle, error) {
	pin := s.pins[path]
	if path != s.arrayPath || pin == nil || pin.Resource.Kind != "md" {
		return nil, errors.New("RAID_ARRAY_NOT_PINNED")
	}
	return pin, nil
}
func mdText(pin *Handle, field string) (string, error) {
	raw, err := os.ReadFile(filepath.Join("/sys/dev/block", pin.Resource.Details["majorMinor"], "md", field))
	if err != nil {
		return "", err
	}
	value := strings.TrimSpace(string(raw))
	if value == "" {
		return "", errors.New("RAID_KERNEL_VALUE_UNKNOWN")
	}
	return value, nil
}
func mdNumber(pin *Handle, field string) (uint64, error) {
	value, err := mdText(pin, field)
	if err != nil {
		return 0, err
	}
	return strconv.ParseUint(value, 10, 64)
}

// The original member-edit restrictions apply at the provider as well as the
// UI, before clearing an incoming disk. Recovery deliberately keeps its own
// existing behavior and does not reuse this Add/Remove-only policy.
func (s *Session) memberEditPolicy(snapshot inventory.Snapshot) error {
	if s.binding.Request.Action != "raid/add" && s.binding.Request.Action != "raid/remove" {
		return nil
	}
	array, err := s.arraySource(s.arrayPath)
	if err != nil {
		return err
	}
	level, err := mdText(array, "level")
	if err != nil {
		return err
	}
	if level == "raid0" || level == "linear" {
		return errors.New("RAID_MEMBER_EDIT_UNSUPPORTED: 现有规则不允许该级别扩充或移除成员")
	}
	degraded, err := mdNumber(array, "degraded")
	if err != nil {
		return errors.New("RAID_DEGRADED_STATE_UNKNOWN")
	}
	if s.binding.Request.Action == "raid/remove" && s.memberFailed && degraded == 1 {
		return s.verifyFailedMember(snapshot, array.Resource)
	}
	if degraded != 0 {
		return errors.New("RAID_MEMBER_EDIT_DEGRADED: 请先恢复阵列成员")
	}
	return nil
}
func (s *Session) ActiveDeviceCount(ctx context.Context, path string) (uint64, error) {
	if s.binding.Request.Action != "raid/add" {
		return 0, errors.New("RAID_COUNT_NOT_REQUESTED")
	}
	if _, err := s.before(ctx, false); err != nil {
		return 0, err
	}
	array, err := s.arraySource(path)
	if err != nil {
		return 0, err
	}
	if err = verifyArrayLayout(array.Resource, array.Resource, nil); err != nil {
		return 0, err
	}
	readCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	out, err := s.handles.Run(readCtx, "读取当前活动成员数", "mdadm", "--detail", array.Alias())
	if err != nil {
		return 0, err
	}
	value := raidinventory.ParseMDDetail(path, out)["Active Devices"]
	count, err := strconv.ParseUint(strings.TrimSpace(value), 10, 32)
	if err != nil || count == 0 {
		return 0, errors.New("RAID_ACTIVE_COUNT_UNKNOWN")
	}
	s.activeBeforeAdd = count
	return count, nil
}
func arrayUnchangedFilesystem(before, after inventory.Resource) error {
	if before.Filesystem != after.Filesystem || before.Details["filesystemUUID"] != after.Details["filesystemUUID"] {
		return errors.New("RAID_FILESYSTEM_CHANGED_DURING_MEMBER_OPERATION")
	}
	return nil
}
func verifyMembers(snapshot inventory.Snapshot, array inventory.Resource, ids []string) error {
	if !sameStrings(array.Parents, ids) {
		return errors.New("RAID_MEMBER_SET_NOT_VERIFIED")
	}
	uuid, err := mdadmconfig.NormalizeUUID(array.Identity.UUID)
	if err != nil {
		return err
	}
	for _, id := range ids {
		part, ok := snapshot.Resource(id)
		if !ok {
			return errors.New("RAID_MEMBER_MISSING_AFTER_OPERATION")
		}
		memberUUID, err := mdadmconfig.NormalizeUUID(part.Details["filesystemUUID"])
		if err != nil || memberUUID != uuid || part.Filesystem != "linux_raid_member" {
			return errors.New("RAID_MEMBER_METADATA_NOT_VERIFIED")
		}
	}
	return nil
}

func verifyNoFaultyMembers(snapshot inventory.Snapshot, array inventory.Resource) error {
	return verifyNoFaultyMembersExcept(snapshot, array, "")
}
func verifyNoFaultyMembersExcept(snapshot inventory.Snapshot, array inventory.Resource, except string) error {
	for _, id := range array.Parents {
		if id == except {
			continue
		}
		part, ok := snapshot.Resource(id)
		if !ok || part.Details["kernelName"] == "" {
			return errors.New("RAID_MEMBER_STATE_UNKNOWN")
		}
		raw, err := os.ReadFile(filepath.Join("/sys/dev/block", array.Details["majorMinor"], "md", "dev-"+part.Details["kernelName"], "state"))
		if err != nil {
			return err
		}
		state := strings.TrimSpace(string(raw))
		if state == "" {
			return errors.New("RAID_MEMBER_STATE_UNKNOWN")
		}
		for _, flag := range strings.Split(state, ",") {
			switch flag {
			case "faulty", "blocked", "write_error", "want_replacement":
				return errors.New("RAID_CREATED_MEMBER_UNHEALTHY: 新阵列成员出现异常，暂停文件准备")
			}
		}
	}
	return nil
}

func (s *Session) verifyFailedMember(snapshot inventory.Snapshot, array inventory.Resource) error {
	selected := ""
	for _, target := range s.binding.Request.Targets {
		if target.ID == array.ID {
			continue
		}
		if part, ok := snapshot.Resource(target.ID); ok && (part.Kind == "partition" || part.Kind == "disk") {
			if selected != "" {
				return errors.New("RAID_REMOVE_MEMBER_NOT_UNIQUE")
			}
			selected = part.ID
		}
	}
	part, ok := snapshot.Resource(selected)
	if !ok {
		return errors.New("RAID_FAILED_MEMBER_DISAPPEARED")
	}
	raw, err := os.ReadFile(filepath.Join("/sys/dev/block", array.Details["majorMinor"], "md", "dev-"+part.Details["kernelName"], "state"))
	if err != nil {
		return err
	}
	faulty := false
	for _, flag := range strings.Split(strings.TrimSpace(string(raw)), ",") {
		if flag == "faulty" {
			faulty = true
		}
	}
	if !faulty {
		return errors.New("RAID_MEMBER_FAIL_NOT_VERIFIED")
	}
	return verifyNoFaultyMembersExcept(snapshot, array, selected)
}
