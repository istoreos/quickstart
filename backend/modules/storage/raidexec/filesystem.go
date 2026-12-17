package raidexec

import (
	"context"
	"errors"
	"regexp"
	"strconv"

	"github.com/istoreos/quickstart/backend/modules/storage/ext4"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
)

var filesystemUUID = regexp.MustCompile(`^[a-fA-F0-9]{8}-[a-fA-F0-9]{4}-[a-fA-F0-9]{4}-[a-fA-F0-9]{4}-[a-fA-F0-9]{12}$`)

func (s *Session) FormatCreated(ctx context.Context, path string) (inventory.Resource, error) {
	if s.binding.Request.Action != "raid/create" || s.arrayStage != "created" {
		return inventory.Resource{}, errors.New("RAID_NEW_FILESYSTEM_NOT_APPROVED")
	}
	before, err := s.before(ctx, true)
	if err != nil {
		return inventory.Resource{}, err
	}
	array, err := s.arraySource(path)
	if err != nil {
		return inventory.Resource{}, err
	}
	if array.Resource.Capacity.BlockBytes == nil {
		return inventory.Resource{}, errors.New("RAID_CAPACITY_UNKNOWN")
	}
	size, err := strconv.ParseUint(*array.Resource.Capacity.BlockBytes, 10, 64)
	if err != nil {
		return inventory.Resource{}, err
	}
	if err = (ext4.System{}).ValidateFormat(ctx, size); err != nil {
		return inventory.Resource{}, err
	}
	s.arrayStage = "formatting"
	if _, err = s.handles.Run(ctx, "格式化本次新阵列EXT4", "mkfs.ext4", "-F", "-b", "4096", "-E", "nodiscard,lazy_itable_init=1", array.Alias()); err != nil {
		return inventory.Resource{}, err
	}
	oldArray := array.Resource
	mutable := descendants(before, oldArray.ID)
	err = s.accept(ctx, before, transition{request: s.request, arrayID: oldArray.ID, formattedArray: oldArray.ID, mutable: func(r inventory.Resource) bool { return mutable[r.ID] }, verify: func(after inventory.Snapshot) error {
		current, ok := after.Resource(oldArray.ID)
		if !ok {
			return errors.New("RAID_ARRAY_DISAPPEARED_AFTER_FORMAT")
		}
		if err := verifyArrayLayout(oldArray, current, nil); err != nil {
			return err
		}
		if current.Filesystem != "ext4" || !filesystemUUID.MatchString(current.Details["filesystemUUID"]) {
			return pendingTransition
		}
		if err := verifyMembers(after, current, oldArray.Parents); err != nil {
			return err
		}
		if err := verifyNoFaultyMembers(after, current); err != nil {
			return err
		}
		for id := range descendants(after, current.ID) {
			mutable[id] = true
		}
		return nil
	}})
	if err != nil {
		return inventory.Resource{}, err
	}
	s.arrayStage = "formatted"
	return array.Resource, nil
}

func (s *Session) MountCreated(ctx context.Context, path, target string) error {
	if s.arrayStage != "formatted" {
		return errors.New("RAID_NEW_MOUNT_NOT_READY")
	}
	before, err := s.before(ctx, true)
	if err != nil {
		return err
	}
	array, err := s.arraySource(path)
	if err != nil {
		return err
	}
	if err = writeguard.ValidateMountDestination(before, path, target); err != nil {
		return err
	}
	intent := ext4.MountIntent{UUID: array.Resource.Details["filesystemUUID"], Source: path, Target: target}
	system := ext4.System{}
	if err = system.CheckMount(ctx, intent); err != nil {
		return err
	}
	bound := array.Resource
	bound.CurrentPath = array.Alias()
	s.arrayStage = "mounting"
	if err = system.Mount(ctx, bound, target); err != nil {
		return err
	}
	oldArray := array.Resource
	mutable := descendants(before, oldArray.ID)
	mounts := map[string][]string{}
	err = s.accept(ctx, before, transition{request: s.request, arrayID: oldArray.ID, mounts: mounts, mutable: func(r inventory.Resource) bool { return mutable[r.ID] }, verify: func(after inventory.Snapshot) error {
		current, ok := after.Resource(oldArray.ID)
		if !ok {
			return errors.New("RAID_ARRAY_DISAPPEARED_AFTER_MOUNT")
		}
		if err := verifyMemberArray(oldArray, current); err != nil {
			return err
		}
		if !sameStrings(current.Mounts, []string{target}) {
			return pendingTransition
		}
		for id := range descendants(after, current.ID) {
			mutable[id] = true
		}
		for _, r := range after.Resources {
			if mutable[r.ID] && (r.Kind == "md" || r.Kind == "filesystem") {
				mounts[r.ID] = []string{target}
				if !sameStrings(r.Mounts, []string{target}) {
					return errors.New("RAID_FILESYSTEM_MOUNT_NOT_VERIFIED")
				}
			}
		}
		return verifyMembers(after, current, oldArray.Parents)
	}})
	if err == nil {
		s.arrayStage = "mounted"
	}
	return err
}

func (s *Session) PersistCreatedMount(ctx context.Context, path, target string) error {
	if s.arrayStage != "mounted" {
		return errors.New("RAID_MOUNT_NOT_VERIFIED")
	}
	before, err := s.before(ctx, true)
	if err != nil {
		return err
	}
	array, err := s.arraySource(path)
	if err != nil {
		return err
	}
	uuid := array.Resource.Details["filesystemUUID"]
	system := ext4.System{}
	if err = system.CheckMount(ctx, ext4.MountIntent{UUID: uuid, Source: path, Target: target, Mounted: true}); err != nil {
		return err
	}
	if err = system.Fstab(ctx, uuid, target, true); err != nil {
		return err
	}
	if err = system.CheckFstab(ctx, uuid, target); err != nil {
		return err
	}
	oldArray := array.Resource
	mutable := descendants(before, oldArray.ID)
	return s.accept(ctx, before, transition{request: s.request, arrayID: oldArray.ID, mutable: func(r inventory.Resource) bool { return mutable[r.ID] }, verify: func(after inventory.Snapshot) error {
		current, ok := after.Resource(oldArray.ID)
		if !ok || current.Details["filesystemUUID"] != uuid || !sameStrings(current.Mounts, []string{target}) {
			return errors.New("RAID_PERSISTED_MOUNT_NOT_VERIFIED")
		}
		return nil
	}})
}

// Resolve and validate the generated target before clearing any source.
func (s *Session) CheckCreateMount(ctx context.Context, path, target string) error {
	if s.binding.Request.Action != "raid/create" {
		return errors.New("RAID_CREATE_MOUNT_NOT_APPROVED")
	}
	snapshot, err := s.before(ctx, false)
	if err != nil {
		return err
	}
	if err = writeguard.ValidateMountDestination(snapshot, path, target); err != nil {
		return err
	}
	return (ext4.System{}).CheckMount(ctx, ext4.MountIntent{Source: path, Target: target})
}
