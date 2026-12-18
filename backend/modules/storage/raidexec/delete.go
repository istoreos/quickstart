package raidexec

import (
	"context"
	"errors"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/raid/mdadmconfig"
	"github.com/istoreos/quickstart/backend/modules/storage/ext4"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
)

func (s *Session) ArrayUUID(ctx context.Context, path string) (string, error) {
	if _, err := s.before(ctx, s.createdMD != ""); err != nil {
		return "", err
	}
	array, err := s.arraySource(path)
	if err != nil {
		return "", err
	}
	return mdadmconfig.NormalizeUUID(array.Resource.Identity.UUID)
}
func (s *Session) Unmount(ctx context.Context, target string) error {
	if s.binding.Request.Action != "raid/delete" {
		return errors.New("RAID_UNMOUNT_NOT_APPROVED")
	}
	before, err := s.before(ctx, false)
	if err != nil {
		return err
	}
	array, err := s.arraySource(s.arrayPath)
	if err != nil {
		return err
	}
	mutable := descendants(before, array.Resource.ID)
	allowed := false
	mounts := map[string][]string{}
	for _, r := range before.Resources {
		if !mutable[r.ID] {
			continue
		}
		remaining := []string{}
		for _, mount := range r.Mounts {
			if mount == target {
				allowed = true
			} else {
				remaining = append(remaining, mount)
			}
		}
		mounts[r.ID] = remaining
	}
	if !allowed {
		return errors.New("RAID_UNMOUNT_SCOPE_CHANGED")
	}
	if err = (ext4.System{}).Unmount(ctx, target); err != nil {
		return err
	}
	return s.accept(ctx, before, transition{request: s.request, mounts: mounts, mutable: func(r inventory.Resource) bool { return mutable[r.ID] }, verify: func(after inventory.Snapshot) error {
		for _, r := range after.Resources {
			if mutable[r.ID] {
				for _, mount := range r.Mounts {
					if mount == target {
						return errors.New("RAID_UNMOUNT_NOT_VERIFIED")
					}
				}
			}
		}
		return nil
	}})
}

func (s *Session) Delete(ctx context.Context, path string, members []string) error {
	if s.binding.Request.Action != "raid/delete" || s.deleteStarted {
		return errors.New("RAID_DELETE_NOT_APPROVED_OR_ALREADY_STARTED")
	}
	before, err := s.before(ctx, false)
	if err != nil {
		return err
	}
	array, err := s.arraySource(path)
	if err != nil {
		return err
	}
	uuid, err := mdadmconfig.NormalizeUUID(array.Resource.Identity.UUID)
	if err != nil {
		return err
	}
	memberIDs := []string{}
	pins := []*Handle{}
	for _, member := range members {
		pin := s.pins[member]
		if pin == nil || (pin.Resource.Kind != "disk" && pin.Resource.Kind != "partition") || pin.referenceOnly {
			return errors.New("RAID_DELETE_MEMBER_NOT_PINNED")
		}
		pins = append(pins, pin)
		memberIDs = append(memberIDs, pin.Resource.ID)
	}
	if !sameStrings(memberIDs, array.Resource.Parents) {
		return errors.New("RAID_DELETE_MEMBER_SET_CHANGED")
	}
	mutable := descendants(before, array.Resource.ID)
	// Partitioned arrays are managed by the shared disk editor. Removing the
	// array before its data partitions would orphan filesystem, pool and volume
	// references even if no filesystem is mounted right now.
	if err := requireEmptyArrayLayout(before, mutable); err != nil {
		return err
	}
	for _, r := range before.Resources {
		if mutable[r.ID] && len(r.Mounts) != 0 {
			return errors.New("RAID_UNMOUNT_FIRST: 先卸载阵列上的文件系统")
		}
	}
	for _, id := range memberIDs {
		mutable[id] = true
	}
	fsUUID := array.Resource.Details["filesystemUUID"]
	if fsUUID != "" {
		if !filesystemUUID.MatchString(fsUUID) {
			return errors.New("RAID_FILESYSTEM_UUID_NOT_VERIFIED")
		}
		for _, r := range before.Resources {
			if r.Details["filesystemUUID"] == fsUUID && !mutable[r.ID] {
				return errors.New("RAID_FILESYSTEM_UUID_AMBIGUOUS")
			}
		}
		if err = (ext4.System{}).Fstab(ctx, fsUUID, "", false); err != nil {
			return err
		}
		before, err = s.before(ctx, false)
		if err != nil {
			return err
		}
	}
	s.deleteStarted = true
	if err = array.StopMD(ctx); err != nil {
		return err
	}
	memberRequest := s.request
	memberRequest.Targets = []writeguard.Target{}
	for _, id := range memberIDs {
		memberRequest.Targets = append(memberRequest.Targets, writeguard.Target{ID: id, Mode: "array"})
	}
	for _, pin := range pins {
		current := s.binding.Reader.Snapshot(ctx, true)
		if _, err := writeguard.Evaluate(current, memberRequest, true); err != nil {
			return err
		}
		resource, ok := current.Resource(pin.Resource.ID)
		if !ok || resource.Identity.Key != pin.Resource.Identity.Key || !resource.Identity.Reliable || resource.Protected || resource.ReadOnly || len(resource.Mounts) != 0 {
			return errors.New("RAID_MEMBER_CHANGED_AFTER_STOP")
		}
		for _, consumer := range resource.Consumers {
			if strings.HasPrefix(consumer.ID, "holder:") || strings.HasPrefix(consumer.ID, "app:") || strings.HasPrefix(consumer.ID, "fstab-label:") {
				return errors.New("RAID_MEMBER_BECAME_BUSY_AFTER_STOP")
			}
		}
		actual, err := mdadmconfig.NormalizeUUID(resource.Details["filesystemUUID"])
		if err != nil || actual != uuid || resource.Filesystem != "linux_raid_member" {
			return errors.New("RAID_MEMBER_SIGNATURE_CHANGED_AFTER_STOP")
		}
		if err = geometry(pin.file, resource); err != nil {
			return err
		}
		if err = s.verifyTables(nil); err != nil {
			return err
		}
		if _, err = s.handles.Run(ctx, "清除本次确认成员的RAID元数据", "mdadm", "--zero-superblock", pin.Alias()); err != nil {
			return err
		}
	}
	request := s.request
	request.Targets = []writeguard.Target{}
	for _, id := range memberIDs {
		request.Targets = append(request.Targets, writeguard.Target{ID: id, Mode: "array"})
	}
	removed := map[string]bool{array.Resource.ID: true}
	err = s.accept(ctx, before, transition{request: request, removed: removed, mutable: func(r inventory.Resource) bool { return mutable[r.ID] }, verify: func(after inventory.Snapshot) error {
		if active, ok := after.Resource(array.Resource.ID); ok && active.Identity.Reliable {
			return errors.New("RAID_ARRAY_STILL_ACTIVE_AFTER_STOP")
		}
		for _, id := range memberIDs {
			r, ok := after.Resource(id)
			if !ok {
				return errors.New("RAID_MEMBER_DISAPPEARED_AFTER_CLEAR")
			}
			if r.Filesystem == "linux_raid_member" || strings.HasSuffix(r.Filesystem, "_raid_member") {
				return errors.New("RAID_MEMBER_METADATA_CLEAR_NOT_VERIFIED")
			}
			for child := range descendants(after, id) {
				mutable[child] = true
			}
		}
		return nil
	}})
	if err == nil {
		delete(s.pins, path)
	}
	return err
}

func requireEmptyArrayLayout(snapshot inventory.Snapshot, descendants map[string]bool) error {
	for _, resource := range snapshot.Resources {
		if descendants[resource.ID] && resource.Kind == "partition" {
			return errors.New("RAID_PARTITIONS_EXIST: 请先在硬盘与分区中释放用途并删除阵列分区")
		}
	}
	return nil
}
