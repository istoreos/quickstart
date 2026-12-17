package raidexec

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/ext4"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
)

// Only the just-created array's initial resync is expected while its filesystem
// is being prepared. An external check/repair/reshape is never masked here.
func (s *Session) initializationSnapshot(snapshot inventory.Snapshot, allow bool) inventory.Snapshot {
	if !allow || s.createdMD == "" {
		return snapshot
	}
	snapshot.Resources = append([]inventory.Resource{}, snapshot.Resources...)
	for i, r := range snapshot.Resources {
		if r.ID == s.createdMD && (r.Details["mdSyncAction"] == "resync" || r.Details["mdSyncAction"] == "recover") {
			details := map[string]string{}
			for k, v := range r.Details {
				details[k] = v
			}
			details["mdSyncAction"] = "idle"
			snapshot.Resources[i].Details = details
		}
	}
	return snapshot
}
func (s *Session) readTable(pin *Handle) (ext4.GPT, error) {
	r := pin.Resource
	if r.Capacity.BlockBytes == nil {
		return ext4.GPT{}, errors.New("RAID_CAPACITY_UNKNOWN")
	}
	size, err := strconv.ParseUint(*r.Capacity.BlockBytes, 10, 64)
	if err != nil {
		return ext4.GPT{}, err
	}
	sector, err := strconv.ParseUint(r.Details["logicalSectorBytes"], 10, 64)
	if err != nil {
		return ext4.GPT{}, err
	}
	return ext4.ReadGPTFrom(pin.file, sector, size)
}
func (s *Session) verifyTables(changed map[string]ext4.GPT) error {
	for _, pin := range s.pins {
		if pin.Resource.Kind != "disk" {
			continue
		}
		expected, ok := s.tables[pin.Resource.ID]
		if replacement, replace := changed[pin.Resource.ID]; replace {
			expected, ok = replacement, true
		}
		if !ok {
			continue
		}
		actual, err := s.readTable(pin)
		if err != nil {
			return err
		}
		if actual.Digest != expected.Digest {
			return errors.New("RAID_GPT_CHANGED: 已确认父盘分区表变化")
		}
	}
	return nil
}
func (s *Session) before(ctx context.Context, allowInitialization bool) (inventory.Snapshot, error) {
	snapshot := s.binding.Reader.Snapshot(ctx, true)
	check, err := writeguard.Evaluate(s.initializationSnapshot(snapshot, allowInitialization), s.request, true)
	if err != nil {
		return snapshot, err
	}
	if check.Fingerprint != s.check.Fingerprint {
		return snapshot, errors.New("RAID_SCOPE_CHANGED: 来源、范围、挂载或能力变化，停止后续步骤")
	}
	if err = s.verifyTables(nil); err != nil {
		return snapshot, err
	}
	for _, pin := range s.pins {
		current, ok := snapshot.Resource(pin.Resource.ID)
		if !ok || !current.Identity.Reliable || current.Identity.Key != pin.Resource.Identity.Key || current.CurrentPath != pin.Resource.CurrentPath {
			return snapshot, errors.New("RAID_PIN_SOURCE_CHANGED")
		}
		if err = geometry(pin.file, current); err != nil {
			return snapshot, err
		}
	}

	if err = s.memberEditPolicy(snapshot); err != nil {
		return snapshot, err
	}
	if allowInitialization && s.createdMD != "" {
		if array, ok := snapshot.Resource(s.createdMD); ok {
			if err = verifyNoFaultyMembers(snapshot, array); err != nil {
				return snapshot, err
			}
		}
	}
	return snapshot, nil
}

type transition struct {
	mutable        func(inventory.Resource) bool
	verify         func(inventory.Snapshot) error
	request        writeguard.Request
	tables         map[string]ext4.GPT
	removed        map[string]bool
	arrayID        string
	mounts         map[string][]string
	growCount      *uint64
	formattedArray string
}

var pendingTransition = errors.New("native step completed; waiting for its kernel nodes")

// Admit only the known effect of a successful native step. Eligibility is
// checked on real current facts first. To detect unrelated scope changes, only
// the specifically verified mutable resources are projected back to their
// previous facts; every other resource/capability remains from the new read.
func (s *Session) accept(ctx context.Context, before inventory.Snapshot, t transition) error {
	after := s.binding.Reader.Snapshot(ctx, true)
	deadline := time.Now().Add(8 * time.Second)
	for {
		err := t.verify(after)
		if err == nil {
			break
		}
		if !errors.Is(err, pendingTransition) {
			return err
		}
		if time.Now().After(deadline) {
			return errors.New("RAID_TRANSITION_TIMEOUT: 实际内核布局未在期限内就绪；请核对当前状态")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
		after = s.binding.Reader.Snapshot(ctx, true)
	}
	// Layout mutability is narrower than resource mutability. Every existing
	// MD keeps its static layout and filesystem unless this exact transition
	// explicitly authorizes a native grow or the new array's format.
	for _, old := range before.Resources {
		if old.Kind != "md" || t.removed[old.ID] {
			continue
		}
		current, ok := after.Resource(old.ID)
		if !ok || !t.mutable(current) {
			continue
		}
		var count *uint64
		if old.ID == t.arrayID {
			count = t.growCount
		}
		if err := verifyArrayLayout(old, current, count); err != nil {
			return err
		}
		if old.ID != t.formattedArray {
			if err := arrayUnchangedFilesystem(old, current); err != nil {
				return err
			}
		}
	}
	for _, pin := range s.pins {
		current, ok := after.Resource(pin.Resource.ID)
		if t.removed[pin.Resource.ID] {
			continue
		}
		if !ok {
			if t.removed[pin.Resource.ID] {
				continue
			}
			return errors.New("RAID_SOURCE_DISAPPEARED_DURING_STEP")
		}
		if !current.Identity.Reliable || current.Identity.Key != pin.Resource.Identity.Key || current.CurrentPath != pin.Resource.CurrentPath || current.Kind != pin.Resource.Kind {
			return errors.New("RAID_SOURCE_REPLACED_DURING_STEP")
		}
		if current.Kind != "md" && !sameStrings(current.Parents, pin.Resource.Parents) {
			return errors.New("RAID_PARENT_CHANGED_DURING_STEP")
		}
		if err := geometry(pin.file, current); err != nil {
			return err
		}
	}
	if err := s.verifyTables(t.tables); err != nil {
		return err
	}
	nextCheck, err := writeguard.Evaluate(verificationSnapshot(s.initializationSnapshot(after, true), t.arrayID), t.request, true)
	if err != nil {
		return err
	}
	oldByID := map[string]inventory.Resource{}
	for _, r := range before.Resources {
		oldByID[r.ID] = r
	}
	projected := after
	projected.Resources = []inventory.Resource{}
	restored := map[string]bool{}
	for _, r := range after.Resources {
		if t.mutable(r) {
			if original, ok := oldByID[r.ID]; ok {
				projected.Resources = append(projected.Resources, original)
				restored[r.ID] = true
			}
		} else {
			projected.Resources = append(projected.Resources, r)
		}
	}
	for _, r := range before.Resources {
		if t.mutable(r) && !restored[r.ID] {
			projected.Resources = append(projected.Resources, r)
		}
	}
	projectedCheck, err := writeguard.Evaluate(verificationSnapshot(s.initializationSnapshot(projected, true), t.arrayID), s.request, true)
	if err != nil {
		return err
	}
	if projectedCheck.Fingerprint != s.check.Fingerprint {
		return errors.New("RAID_UNEXPECTED_TRANSITION: 本次步骤之外的确认范围发生变化")
	}
	// Layout mutability does not authorize an additional mount, even though an
	// array policy permits an already mounted filesystem to stay in use.
	for _, r := range after.Resources {
		if !t.mutable(r) {
			continue
		}
		old := oldByID[r.ID]
		wanted := old.Mounts
		if explicit, ok := t.mounts[r.ID]; ok {
			wanted = explicit
		}
		if !sameStrings(r.Mounts, wanted) {
			return errors.New("RAID_MOUNT_CHANGED: 出现步骤未确认的挂载变化")
		}
	}
	s.current = after
	s.request = t.request
	s.check = nextCheck
	for path, pin := range s.pins {
		if current, ok := after.Resource(pin.Resource.ID); ok {
			pin.Resource = current
			s.pins[path] = pin
		}
	}
	for id, table := range t.tables {
		s.tables[id] = table
	}
	return nil
}

// Post-operation verification may observe recovery/reshape started by the
// just-verified member operation. This never relaxes before(), so a subsequent
// write still requires the real current activity policy to pass.
func verificationSnapshot(snapshot inventory.Snapshot, id string) inventory.Snapshot {
	if id == "" {
		return snapshot
	}
	snapshot.Resources = append([]inventory.Resource{}, snapshot.Resources...)
	for i, r := range snapshot.Resources {
		if r.ID == id && r.Details["mdActivityState"] == "fresh" {
			details := map[string]string{}
			for k, v := range r.Details {
				details[k] = v
			}
			details["mdSyncAction"] = "idle"
			snapshot.Resources[i].Details = details
		}
	}
	return snapshot
}
func sameStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	counts := map[string]int{}
	for _, v := range a {
		counts[v]++
	}
	for _, v := range b {
		counts[v]--
		if counts[v] < 0 {
			return false
		}
	}
	return true
}
