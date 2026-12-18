package raidexec

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strconv"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/storage/ext4"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
)

func descendants(snapshot inventory.Snapshot, root string) map[string]bool {
	ids := map[string]bool{root: true}
	for changed := true; changed; {
		changed = false
		for _, r := range snapshot.Resources {
			if ids[r.ID] {
				continue
			}
			for _, parent := range r.Parents {
				if ids[parent] {
					ids[r.ID] = true
					changed = true
					break
				}
			}
		}
	}
	return ids
}
func (s *Session) eraseSource(path, stage string) (*Handle, error) {
	pin := s.pins[path]
	if pin == nil || pin.Resource.Kind != "disk" || s.diskStage[pin.Resource.ID] != stage {
		return nil, errors.New("RAID_DISK_STAGE_INVALID: 不重复清空或跳过已验证步骤")
	}
	allowed := false
	for _, target := range s.binding.Request.Targets {
		if target.ID == pin.Resource.ID && target.Mode == "erase" {
			allowed = true
		}
	}
	if !allowed {
		return nil, errors.New("RAID_ERASE_NOT_APPROVED")
	}
	return pin, nil
}

func (s *Session) Erase(ctx context.Context, path string) error {
	pin, err := s.eraseSource(path, "initial")
	if err != nil {
		return err
	}
	before, err := s.before(ctx, false)
	if err != nil {
		return err
	}
	if err = s.replacementPolicy(ctx, before); err != nil {
		return err
	}
	if pin.Resource.Capacity.BlockBytes == nil {
		return errors.New("RAID_CAPACITY_UNKNOWN")
	}
	size, err := strconv.ParseUint(*pin.Resource.Capacity.BlockBytes, 10, 64)
	if err != nil || size < 48*1024*1024 {
		return errors.New("RAID_DISK_TOO_SMALL: 本流程需容纳16MiB起始保留区及可用成员空间")
	}
	s.diskStage[pin.Resource.ID] = "erase-started"
	// Preserve the original first-32-MiB clearing scope while writing through
	// the already verified descriptor. The later RAID partition starts at 16 MiB,
	// but that prefix does NOT preserve old data: clearing also overwrites the
	// first 16 MiB of the future member. This is not a secure/full-disk wipe and
	// does not promise to remove signatures near the disk tail. A short write or
	// fsync failure leaves a partially changed disk; never replay this phase.
	err = lease.Run(ctx, "清除已确认来源前32MiB签名区域", func() error {
		zero := make([]byte, 1024*1024)
		for offset := int64(0); offset < 32*1024*1024; offset += int64(len(zero)) {
			if err := ctx.Err(); err != nil {
				return err
			}
			n, err := pin.file.WriteAt(zero, offset)
			if err != nil {
				return err
			}
			if n != len(zero) {
				return io.ErrShortWrite
			}
		}
		return pin.file.Sync()
	})
	if err != nil {
		return err
	}
	if _, err = s.handles.Run(ctx, "建立已确认空GPT", "parted", "--script", "--align", "optimal", pin.Alias(), "mklabel", "gpt"); err != nil {
		return err
	}
	mutable := descendants(before, pin.Resource.ID)
	tables := map[string]ext4.GPT{}
	err = s.accept(ctx, before, transition{request: s.request, tables: tables, mutable: func(r inventory.Resource) bool { return mutable[r.ID] }, verify: func(after inventory.Snapshot) error {
		parent, ok := after.Resource(pin.Resource.ID)
		if !ok || !strings.EqualFold(parent.PartitionTable, "gpt") || parent.Filesystem != "" {
			return errors.New("RAID_EMPTY_GPT_NOT_VERIFIED")
		}
		table, err := s.readTable(pin)
		if err != nil {
			return err
		}
		for offset := 0; offset < len(table.Entries); offset += int(table.EntrySize) {
			if !bytes.Equal(table.Entries[offset:offset+16], make([]byte, 16)) {
				return errors.New("RAID_GPT_NOT_EMPTY")
			}
		}
		current := descendants(after, pin.Resource.ID)
		for _, r := range after.Resources {
			if !current[r.ID] || r.ID == pin.Resource.ID {
				continue
			}
			if r.Kind != "unallocated-range" {
				if mutable[r.ID] && r.Kind == "partition" {
					return pendingTransition
				}
				return errors.New("RAID_UNEXPECTED_RESOURCE_AFTER_ERASE")
			}
		}
		for id := range current {
			mutable[id] = true
		}
		tables[pin.Resource.ID] = table
		return nil
	}})
	if err == nil {
		s.diskStage[pin.Resource.ID] = "erased"
	}
	return err
}

func (s *Session) MakeRaidPart(ctx context.Context, path string) (string, error) {
	// Only the approved create/add/new-disk Recover path reaches this stage.
	// Returning old members take the non-erasing Recover branch and retain their
	// existing GPT and superblock; ordinary disk and LVM layouts use other flows.
	pin, err := s.eraseSource(path, "erased")
	if err != nil {
		return "", err
	}
	before, err := s.before(ctx, false)
	if err != nil {
		return "", err
	}
	s.diskStage[pin.Resource.ID] = "partition-started"
	if _, err = s.handles.Run(ctx, "建立已确认的单一RAID成员分区", "parted", "--script", "--align", "optimal", pin.Alias(), "mkpart", "primary", "ext4", "16MiB", "100%", "set", "1", "raid", "on"); err != nil {
		return "", err
	}
	mutable := descendants(before, pin.Resource.ID)
	tables := map[string]ext4.GPT{}
	var selected inventory.Resource
	err = s.accept(ctx, before, transition{request: s.request, tables: tables, mutable: func(r inventory.Resource) bool { return mutable[r.ID] }, verify: func(after inventory.Snapshot) error {
		parent, ok := after.Resource(pin.Resource.ID)
		if !ok {
			return errors.New("RAID_PARENT_DISAPPEARED")
		}
		table, err := s.readTable(pin)
		if err != nil {
			return err
		}
		partPath, err := SelectPartition(after, parent, table)
		if err != nil {
			return err
		}
		if partPath == "" {
			return pendingTransition
		}
		current := descendants(after, parent.ID)
		for _, r := range after.Resources {
			if !current[r.ID] {
				continue
			}
			if r.ID != parent.ID && r.Kind != "partition" && r.Kind != "unallocated-range" {
				return errors.New("RAID_NEW_MEMBER_HAS_UNEXPECTED_STRUCTURE")
			}
			if r.CurrentPath == partPath && r.Kind == "partition" {
				if r.Filesystem != "" {
					return errors.New("RAID_NEW_MEMBER_SIGNATURE_UNEXPECTED")
				}
				selected = r
			}
		}
		if selected.ID == "" {
			return pendingTransition
		}
		for id := range current {
			mutable[id] = true
		}
		tables[parent.ID] = table
		return nil
	}})
	if err != nil {
		return "", err
	}
	part, err := s.handles.Pin(ctx, s.binding.Reader, selected, false)
	if err != nil {
		return "", err
	}
	s.pins[selected.CurrentPath] = part
	s.diskStage[pin.Resource.ID] = "partitioned"
	return selected.CurrentPath, nil
}
