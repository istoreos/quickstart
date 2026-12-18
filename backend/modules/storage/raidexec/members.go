package raidexec

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
)

func (s *Session) incomingMember(ctx context.Context, snapshot inventory.Snapshot, path string) (*Handle, error) {
	pin := s.pins[path]
	if pin == nil || (pin.Resource.Kind != "partition" && pin.Resource.Kind != "disk") {
		return nil, errors.New("RAID_INCOMING_MEMBER_NOT_PINNED")
	}
	current, ok := snapshot.Resource(pin.Resource.ID)
	if !ok {
		return nil, errors.New("RAID_INCOMING_MEMBER_MISSING")
	}
	var parameters map[string]string
	_ = json.Unmarshal(s.binding.Request.Parameters, &parameters)
	parentID := current.ID
	if current.Kind == "partition" {
		if len(current.Parents) != 1 {
			return nil, errors.New("RAID_MEMBER_PARENT_NOT_UNIQUE")
		}
		parentID = current.Parents[0]
	}
	approved := false
	for _, target := range s.binding.Request.Targets {
		if target.ID != parentID {
			continue
		}
		if target.Mode == "erase" && s.diskStage[parentID] == "partitioned" {
			approved = true
		}
		if target.Mode == "array" && parameters["existingRaidMember"] != "" {
			parent, _ := snapshot.Resource(parentID)
			approved = parent.CurrentPath == parameters["existingRaidMember"] && current.Filesystem == "linux_raid_member"
		}
	}
	if !approved {
		return nil, errors.New("RAID_MEMBER_BRANCH_NOT_APPROVED")
	}
	array, err := s.arraySource(s.arrayPath)
	if err != nil {
		return nil, err
	}
	if parameters["existingRaidMember"] != "" {
		if err := s.existingMemberPolicy(ctx, snapshot, array.Resource, current, parentID); err != nil {
			return nil, err
		}
	}

	for _, consumer := range current.Consumers {
		if strings.HasPrefix(consumer.ID, "holder:") && consumer.ID != "holder:"+array.Resource.Details["kernelName"] {
			return nil, errors.New("RAID_MEMBER_USED_BY_ANOTHER_BLOCK_DEVICE")
		}
	}
	return pin, nil
}
func (s *Session) joinedRequest(member *Handle) writeguard.Request {
	request := s.request
	request.Targets = append([]writeguard.Target{}, s.request.Targets...)
	parent := member.Resource.ID
	if member.Resource.Kind == "partition" && len(member.Resource.Parents) == 1 {
		parent = member.Resource.Parents[0]
	}
	for i := range request.Targets {
		if request.Targets[i].ID == parent {
			request.Targets[i].Mode = "array"
		}
	}
	return request
}
func uniqueMember(ids []string, id string) []string {
	result := append([]string{}, ids...)
	for _, old := range result {
		if old == id {
			return result
		}
	}
	return append(result, id)
}

func (s *Session) addMember(ctx context.Context, path, member string, recover bool) error {
	action := "raid/add"
	if recover {
		action = "raid/recover"
	}
	if s.binding.Request.Action != action || s.addedMember != "" {
		return errors.New("RAID_MEMBER_ADD_NOT_APPROVED_OR_ALREADY_STARTED")
	}
	before, err := s.before(ctx, false)
	if err != nil {
		return err
	}
	array, err := s.arraySource(path)
	if err != nil {
		return err
	}
	incoming, err := s.incomingMember(ctx, before, member)
	if err != nil {
		return err
	}
	expected := uniqueMember(array.Resource.Parents, incoming.Resource.ID)
	mutable := descendants(before, array.Resource.ID)
	mutable[incoming.Resource.ID] = true
	if incoming.Resource.Kind == "partition" {
		mutable[incoming.Resource.Parents[0]] = true
	}
	// Mark before native dispatch: a failed command may already have changed
	// metadata, and this session must not retry it against a new current state.
	s.addedMember = incoming.Resource.ID
	phase := "将已核实的新成员加入阵列"
	if recover {
		phase = "按原恢复流程加入已核实成员"
	}
	if _, err = s.handles.Run(ctx, phase, "mdadm", "--add", array.Alias(), incoming.Alias()); err != nil {
		return err
	}
	oldArray := array.Resource
	err = s.accept(ctx, before, transition{request: s.joinedRequest(incoming), arrayID: array.Resource.ID, mutable: func(r inventory.Resource) bool { return mutable[r.ID] }, verify: func(after inventory.Snapshot) error {
		current, ok := after.Resource(oldArray.ID)
		if !ok {
			return errors.New("RAID_ARRAY_DISAPPEARED_AFTER_ADD")
		}
		if err := verifyMemberArray(oldArray, current); err != nil {
			return err
		}
		return verifyMembers(after, current, expected)
	}})
	if err == nil {
		s.memberAccepted = true
	}
	return err
}
func (s *Session) Add(ctx context.Context, path, member string) (string, error) {
	err := s.addMember(ctx, path, member, false)
	if err != nil {
		return err.Error(), err
	}
	return "", nil
}
func (s *Session) Recover(ctx context.Context, path, member string) error {
	return s.addMember(ctx, path, member, true)
}

func (s *Session) Grow(ctx context.Context, path string, count uint64) error {
	if s.binding.Request.Action != "raid/add" || s.addedMember == "" || !s.memberAccepted || s.growStarted || s.activeBeforeAdd == 0 || count != s.activeBeforeAdd+1 {
		return errors.New("RAID_GROW_NOT_APPROVED_OR_ALREADY_STARTED")
	}
	before, err := s.before(ctx, false)
	if err != nil {
		return err
	}
	array, err := s.arraySource(path)
	if err != nil {
		return err
	}
	currentCount, err := mdNumber(array, "raid_disks")
	if err != nil || currentCount != s.activeBeforeAdd {
		return errors.New("RAID_CONFIGURED_COUNT_CHANGED")
	}
	s.growStarted = true
	if _, err = s.handles.Run(ctx, "扩充阵列配置成员数", "mdadm", "--grow", array.Alias(), "--raid-devices="+strconv.FormatUint(count, 10)); err != nil {
		return err
	}
	oldArray := array.Resource
	mutable := descendants(before, oldArray.ID)
	return s.accept(ctx, before, transition{request: s.request, arrayID: oldArray.ID, growCount: &count, mutable: func(r inventory.Resource) bool { return mutable[r.ID] }, verify: func(after inventory.Snapshot) error {
		current, ok := after.Resource(oldArray.ID)
		if !ok {
			return errors.New("RAID_ARRAY_DISAPPEARED_AFTER_GROW")
		}
		actual, err := mdNumber(array, "raid_disks")
		if err != nil || actual != count {
			return errors.New("RAID_GROW_COUNT_NOT_VERIFIED")
		}
		if err := arrayUnchangedFilesystem(oldArray, current); err != nil {
			return err
		}
		if err := verifyArrayLayout(oldArray, current, &count); err != nil {
			return err
		}
		return verifyMembers(after, current, oldArray.Parents)
	}})
}

func (s *Session) Remove(ctx context.Context, path, member string) error {
	if s.binding.Request.Action != "raid/remove" || s.removeStarted {
		return errors.New("RAID_REMOVE_NOT_APPROVED")
	}
	before, err := s.before(ctx, false)
	if err != nil {
		return err
	}
	array, err := s.arraySource(path)
	if err != nil {
		return err
	}
	selected := s.pins[member]
	if selected == nil {
		return errors.New("RAID_REMOVE_MEMBER_NOT_PINNED")
	}
	approved := false
	for _, target := range s.binding.Request.Targets {
		if target.ID == selected.Resource.ID && target.Mode == "array" {
			approved = true
		}
	}
	expected := []string{}
	found := false
	for _, id := range array.Resource.Parents {
		if id == selected.Resource.ID {
			found = true
		} else {
			expected = append(expected, id)
		}
	}
	if !approved || !found {
		return errors.New("RAID_REMOVE_MEMBER_CHANGED")
	}
	s.removeStarted = true
	if _, err = s.handles.Run(ctx, "将确认的成员标记失效", "mdadm", "--manage", array.Alias(), "--fail", selected.Alias()); err != nil {
		return err
	}

	oldArray := array.Resource
	mutable := descendants(before, oldArray.ID)
	mutable[selected.Resource.ID] = true
	if err = s.accept(ctx, before, transition{request: s.request, arrayID: oldArray.ID, mutable: func(r inventory.Resource) bool { return mutable[r.ID] }, verify: func(after inventory.Snapshot) error {
		current, ok := after.Resource(oldArray.ID)
		if !ok {
			return errors.New("RAID_ARRAY_DISAPPEARED_AFTER_FAIL")
		}
		if err := verifyMemberArray(oldArray, current); err != nil {
			return err
		}
		if err := verifyMembers(after, current, oldArray.Parents); err != nil {
			return err
		}
		return s.verifyFailedMember(after, current)
	}}); err != nil {
		return err
	}
	s.memberFailed = true
	before, err = s.before(ctx, false)
	if err != nil {
		return err
	}
	oldArray = array.Resource
	if _, err = s.handles.Run(ctx, "从确认阵列移除该成员", "mdadm", "--manage", array.Alias(), "--remove", selected.Alias()); err != nil {
		return err
	}
	return s.accept(ctx, before, transition{request: s.request, arrayID: oldArray.ID, mutable: func(r inventory.Resource) bool { return mutable[r.ID] }, verify: func(after inventory.Snapshot) error {
		current, ok := after.Resource(oldArray.ID)
		if !ok {
			return errors.New("RAID_ARRAY_DISAPPEARED_AFTER_REMOVE")
		}
		if err := verifyMemberArray(oldArray, current); err != nil {
			return err
		}
		return verifyMembers(after, current, expected)
	}})
}
