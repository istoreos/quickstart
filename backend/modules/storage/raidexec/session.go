package raidexec

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/storage/approved"
	"github.com/istoreos/quickstart/backend/modules/storage/ext4"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
)

type Session struct {
	binding         approved.Binding
	handles         *Handles
	pins            map[string]*Handle
	tables          map[string]ext4.GPT
	initial         inventory.Snapshot
	current         inventory.Snapshot
	request         writeguard.Request
	check           writeguard.Check
	createdMD       string
	diskStage       map[string]string
	arrayStage      string
	arrayPath       string
	activeBeforeAdd uint64
	addedMember     string
	memberAccepted  bool
	growStarted     bool
	removeStarted   bool
	memberFailed    bool
	deleteStarted   bool
}

func originalScope(binding approved.Binding, snapshot inventory.Snapshot) error {
	check, err := writeguard.Evaluate(snapshot, binding.Request, true)
	if err != nil {
		return err
	}
	if check.Fingerprint != binding.Check.Fingerprint {
		return errors.New("RAID_PLAN_CHANGED: 原确认来源、布局或使用者已变化，请重新核对")
	}
	return nil
}

// Open is an execution admission, never a preflight. It pins original physical
// parents, active arrays and existing member partitions before any mutation,
// then repeats the full approved scope check after the last descriptor opens.
// Typed operation transitions are implemented on this same session; callers
// cannot refresh an approval merely by changing their current device paths.
func Open(ctx context.Context) (*Session, error) {
	binding, ok := approved.From(ctx)
	if !ok || !strings.HasPrefix(binding.Request.Action, "raid/") {
		return nil, errors.New("RAID_APPROVAL_REQUIRED")
	}
	if binding.Request.Action == "raid/autofix" {
		return nil, errors.New("RAID_AUTOFIX_REQUIRES_CONFIG_SESSION")
	}
	snapshot := binding.Reader.Snapshot(ctx, true)
	if err := originalScope(binding, snapshot); err != nil {
		return nil, err
	}
	if binding.Request.Action == "raid/create" {
		if err := checkMDReservationSupport(); err != nil {
			return nil, err
		}
	}
	if err := ValidateSources(snapshot, binding.Request); err != nil {
		return nil, err
	}
	handles, err := NewHandles()
	if err != nil {
		return nil, err
	}
	s := &Session{binding: binding, handles: handles, pins: map[string]*Handle{}, tables: map[string]ext4.GPT{}, initial: snapshot, diskStage: map[string]string{}}
	accepted := false
	defer func() {
		if !accepted {
			s.Close()
		}
	}()
	erase := map[string]bool{}
	direct := map[string]bool{}
	wholeMembers := map[string]bool{}
	for _, target := range binding.Request.Targets {
		direct[target.ID] = true
		if r, ok := snapshot.Resource(target.ID); ok && r.Kind == "md" {
			for _, id := range r.Parents {
				if parent, ok := snapshot.Resource(id); ok && parent.Kind == "disk" {
					wholeMembers[id] = true
				}
			}
			if s.arrayPath != "" && s.arrayPath != r.CurrentPath {
				return nil, errors.New("RAID_ARRAY_TARGET_NOT_UNIQUE")
			}
			s.arrayPath = r.CurrentPath
		}
		if target.Mode == "erase" {
			source, ok := snapshot.Resource(target.ID)
			if !ok || source.Kind != "disk" {
				return nil, errors.New("RAID_WHOLE_DISK_REQUIRED")
			}
			erase[target.ID] = true
			s.diskStage[target.ID] = "initial"
		}
	}
	ids := map[string]bool{}
	for _, id := range binding.Check.LockKeys {
		ids[id] = true
	}
	// The existing-member recovery branch may name a whole disk whose unique
	// RAID partition is a descendant rather than an ancestor in LockKeys.
	var parameters map[string]string
	if json.Unmarshal(binding.Request.Parameters, &parameters) != nil {
		return nil, errors.New("RAID_APPROVAL_INVALID")
	}
	if path := parameters["existingRaidMember"]; path != "" {
		for _, r := range snapshot.Resources {
			if r.Kind == "disk" && r.CurrentPath == path {
				for _, part := range snapshot.Resources {
					if part.Kind == "partition" && len(part.Parents) == 1 && part.Parents[0] == r.ID {
						ids[part.ID] = true
					}
				}
			}
		}
	}
	// Physical references open first. Existing exact member/MD references are
	// read-only descriptors: native mdadm opens its own approved private alias.
	for _, kind := range []string{"disk", "partition", "md"} {
		for _, r := range snapshot.Resources {
			if !ids[r.ID] || r.Kind != kind {
				continue
			}
			var pin *Handle
			var err error
			if kind == "disk" && !direct[r.ID] && !wholeMembers[r.ID] {
				pin, err = handles.pinReference(ctx, binding.Reader, r)
			} else {
				pin, err = handles.Pin(ctx, binding.Reader, r, erase[r.ID])
			}
			if err != nil {
				return nil, err
			}
			s.pins[r.CurrentPath] = pin
			if kind == "disk" && strings.EqualFold(r.PartitionTable, "gpt") {
				sector, err := strconv.ParseUint(r.Details["logicalSectorBytes"], 10, 64)
				if err != nil || r.Capacity.BlockBytes == nil {
					return nil, errors.New("RAID_GEOMETRY_UNKNOWN")
				}
				size, err := strconv.ParseUint(*r.Capacity.BlockBytes, 10, 64)
				if err != nil {
					return nil, err
				}
				table, err := ext4.ReadGPTFrom(pin.file, sector, size)
				if err != nil {
					return nil, err
				}
				s.tables[r.ID] = table
			}
		}
	}
	if len(s.pins) == 0 {
		return nil, errors.New("RAID_SOURCES_NOT_BOUND")
	}
	if binding.Request.Action != "raid/create" && s.arrayPath == "" {
		return nil, errors.New("RAID_ARRAY_TARGET_REQUIRED")
	}
	if err = originalScope(binding, binding.Reader.Snapshot(ctx, true)); err != nil {
		return nil, err
	}
	s.current = snapshot
	s.request = binding.Request
	s.check = binding.Check
	if s.arrayPath != "" {
		array, err := s.arraySource(s.arrayPath)
		if err != nil {
			return nil, err
		}
		if err = verifyArrayLayout(array.Resource, array.Resource, nil); err != nil {
			return nil, err
		}
	}
	if err = s.memberEditPolicy(snapshot); err != nil {
		return nil, err
	}
	accepted = true
	return s, nil
}
func (s *Session) Close() {
	if s.handles != nil {
		s.handles.Close()
	}
}

// Snapshot rechecks the current approved transition before read adapters or
// configuration persistence proceed. It never grants a new scope.
func (s *Session) Snapshot(ctx context.Context) (inventory.Snapshot, error) {
	return s.before(ctx, true)
}
