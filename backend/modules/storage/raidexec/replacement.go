package raidexec

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/raidmetadata"
)

// The existing-member Recover branch is unchanged. New-member qualification
// happens before its original erase/preparation steps, using actual sectors.
func (s *Session) replacementPolicy(ctx context.Context, snapshot inventory.Snapshot) error {
	if s.binding.Request.Action != "raid/recover" && s.binding.Request.Action != "raid/add" {
		return nil
	}
	var params map[string]string
	if json.Unmarshal(s.binding.Request.Parameters, &params) != nil {
		return errors.New("RAID_REPLACEMENT_REQUEST_INVALID")
	}
	if params["existingRaidMember"] != "" {
		return nil
	}
	array, ok := snapshot.Resource(s.pins[s.arrayPath].Resource.ID)
	if !ok {
		return errors.New("RAID_REPLACEMENT_ARRAY_MISSING")
	}
	facts, e := KernelReplacementFacts(snapshot, array)
	if e != nil {
		return e
	}
	for _, target := range s.binding.Request.Targets {
		if target.Mode != "erase" {
			continue
		}
		candidate, ok := snapshot.Resource(target.ID)
		if !ok {
			return errors.New("RAID_REPLACEMENT_SOURCE_MISSING")
		}
		result := raidmetadata.QualifyReplacement(candidate, facts, nil)
		if !result.Eligible {
			return errors.New("RAID_REPLACEMENT_INELIGIBLE: " + strings.Join(result.Reasons, "；"))
		}
	}
	return nil
}

func (s *Session) existingMemberPolicy(ctx context.Context, snapshot inventory.Snapshot, array, current inventory.Resource, parentID string) error {
	facts, e := KernelReplacementFacts(snapshot, array)
	if e != nil {
		return e
	}
	raw, e := s.handles.Inspect(ctx, s.binding.Reader, current, false)
	if e != nil {
		return e
	}
	incoming, parseErr := raidmetadata.ParseMember(current, raw)
	parent, ok := snapshot.Resource(parentID)
	if !ok {
		return errors.New("RAID_EXISTING_MEMBER_PARENT_MISSING")
	}
	if parseErr != nil {
		result := raidmetadata.LegacyExisting(parent, facts, current, incoming.Metadata)
		if !result.Eligible {
			return errors.New("RAID_EXISTING_MEMBER_INELIGIBLE: " + strings.Join(result.Reasons, "；"))
		}
		return nil
	}
	known := false
	facts.RolesVerified = true
	var highest uint64
	for _, id := range array.Parents {
		r, ok := snapshot.Resource(id)
		if !ok || r.ID == current.ID {
			continue
		}
		out, e := s.handles.Inspect(ctx, s.binding.Reader, r, false)
		if e != nil {
			return e
		}
		m, e := raidmetadata.ParseMember(r, out)
		if e != nil || m.UUID != facts.UUID || m.Reason != "" {
			facts.RolesVerified = false
			continue
		}
		facts.Members = append(facts.Members, m)
		value, e := strconv.ParseUint(m.Events, 10, 64)
		if e == nil && (!known || value > highest) {
			known = true
			highest = value
		}
	}
	if !known {
		return errors.New("RAID_EXISTING_MEMBER_TARGET_EVENTS_UNKNOWN")
	}
	facts.Events = strconv.FormatUint(highest, 10)
	result := raidmetadata.QualifyReplacement(parent, facts, &incoming)
	if !result.Eligible {
		return errors.New("RAID_EXISTING_MEMBER_INELIGIBLE: " + strings.Join(result.Reasons, "；"))
	}
	return nil
}
