package raidexec

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/raid/mdadmconfig"
	"github.com/istoreos/quickstart/backend/modules/raid/writecommands"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
)

var newMDPath = regexp.MustCompile(`^/dev/md[0-9]+$`)

// CheckCreateDestination runs before erasing the selected members. Creating
// an array no longer reserves a filesystem mount path, so only the MD kernel
// slot must be free here; CreateArray repeats this check immediately before
// mdadm --create.
func (s *Session) CheckCreateDestination(ctx context.Context, path string) error {
	if s.binding.Request.Action != "raid/create" || !newMDPath.MatchString(path) {
		return errors.New("RAID_NEW_PATH_INVALID")
	}
	before, err := s.before(ctx, false)
	if err != nil {
		return err
	}
	for _, resource := range before.Resources {
		if resource.CurrentPath == path {
			return errors.New("RAID_NEW_PATH_OCCUPIED")
		}
	}
	for _, entry := range []string{path, filepath.Join("/sys/class/block", filepath.Base(path))} {
		if _, err := os.Lstat(entry); !os.IsNotExist(err) {
			return errors.New("RAID_NEW_PATH_OCCUPIED")
		}
	}
	return nil
}

func (s *Session) CreateArray(ctx context.Context, path, level string, members []string) error {
	if s.binding.Request.Action != "raid/create" || s.arrayStage != "" {
		return errors.New("RAID_CREATE_NOT_APPROVED_OR_ALREADY_STARTED")
	}
	if !newMDPath.MatchString(path) {
		return errors.New("RAID_NEW_PATH_INVALID")
	}
	kernelLevel := "raid" + level
	if level == "linear" {
		kernelLevel = "linear"
	}
	if writecommands.NormalizeLevel(kernelLevel) != level {
		return errors.New("RAID_LEVEL_INVALID")
	}
	if err := writecommands.ValidateMemberCount(level, len(members)); err != nil {
		return err
	}
	confirmedLevel := false
	for _, feature := range s.request.Capabilities {
		if feature == "raid:"+kernelLevel {
			confirmedLevel = true
		}
	}
	if !confirmedLevel {
		return errors.New("RAID_LEVEL_CHANGED")
	}
	before, err := s.before(ctx, false)
	if err != nil {
		return err
	}
	for _, entry := range []string{path, filepath.Join("/sys/class/block", filepath.Base(path))} {
		if _, err = os.Lstat(entry); !os.IsNotExist(err) {
			return errors.New("RAID_NEW_PATH_OCCUPIED")
		}
	}
	aliases := []string{}
	partIDs := []string{}
	parents := map[string]bool{}
	mutable := map[string]bool{}
	for _, member := range members {
		pin := s.pins[member]
		if pin == nil || pin.Resource.Kind != "partition" || len(pin.Resource.Parents) != 1 {
			return errors.New("RAID_MEMBER_NOT_PINNED")
		}
		parent := pin.Resource.Parents[0]
		if parents[parent] || s.diskStage[parent] != "partitioned" {
			return errors.New("RAID_MEMBER_SOURCE_CHANGED")
		}
		parents[parent] = true
		aliases = append(aliases, pin.Alias())
		partIDs = append(partIDs, pin.Resource.ID)
		for id := range descendants(before, parent) {
			mutable[id] = true
		}
	}
	if len(parents) != len(s.binding.Request.Targets) {
		return errors.New("RAID_MEMBER_SET_CHANGED")
	}
	args := []string{"--create", path, "--run", "--quiet", "--homehost=any", "--raid-devices=" + strconv.Itoa(len(members)), "--level=" + level}
	args = append(args, aliases...)
	s.arrayStage = "creating"
	s.arrayPath = path
	if err = reserveMD(ctx, path); err != nil {
		return err
	}
	if _, err = s.handles.Run(ctx, "按正常初始化策略建立阵列", "mdadm", args...); err != nil {
		return err
	}
	nextRequest := s.request
	nextRequest.Targets = append([]writeguard.Target{}, s.request.Targets...)
	for i := range nextRequest.Targets {
		nextRequest.Targets[i].Mode = "array"
	}
	var selected inventory.Resource
	err = s.accept(ctx, before, transition{request: nextRequest, mutable: func(r inventory.Resource) bool { return mutable[r.ID] }, verify: func(after inventory.Snapshot) error {
		var array inventory.Resource
		for _, r := range after.Resources {
			if r.Kind == "md" && r.CurrentPath == path {
				array = r
			}
		}
		if array.ID == "" {
			return pendingTransition
		}
		if !array.Identity.Reliable || array.ReadState != inventory.Fresh || !sameStrings(array.Parents, partIDs) || array.Filesystem != "" {
			return errors.New("RAID_CREATED_ARRAY_NOT_VERIFIED")
		}
		uuid, err := mdadmconfig.NormalizeUUID(array.Identity.UUID)
		if err != nil {
			return err
		}
		actualLevel, err := os.ReadFile(filepath.Join("/sys/class/block", filepath.Base(path), "md/level"))
		if err != nil {
			return err
		}
		if strings.TrimSpace(string(actualLevel)) != kernelLevel {
			return errors.New("RAID_CREATED_LEVEL_CHANGED")
		}
		for _, id := range partIDs {
			part, ok := after.Resource(id)
			if !ok {
				return pendingTransition
			}
			memberUUID, err := mdadmconfig.NormalizeUUID(part.Details["filesystemUUID"])
			if err != nil || memberUUID != uuid || part.Filesystem != "linux_raid_member" {
				return errors.New("RAID_CREATED_MEMBER_UUID_NOT_VERIFIED")
			}
		}
		if err = verifyNoFaultyMembers(after, array); err != nil {
			return err
		}
		for parent := range parents {
			for id := range descendants(after, parent) {
				mutable[id] = true
			}
		}
		selected = array
		s.createdMD = array.ID
		return nil
	}})
	if err != nil {
		return err
	}
	pin, err := s.handles.Pin(ctx, s.binding.Reader, selected, false)
	if err != nil {
		return err
	}
	s.pins[path] = pin
	s.arrayStage = "created"
	return nil
}

// InitializeNewArrayGPT is only available inside the signed create operation,
// after the new MD's identity and members have been verified. A new array can
// still expose old member payload; writing only an empty GPT here makes its
// partition editor usable without weakening the unknown-metadata guard for
// existing arrays.
func (s *Session) InitializeNewArrayGPT(ctx context.Context, path string) error {
	if s.binding.Request.Action != "raid/create" || s.arrayStage != "created" || path != s.arrayPath || s.createdMD == "" {
		return errors.New("RAID_NEW_ARRAY_GPT_STAGE_INVALID")
	}
	before, err := s.before(ctx, true)
	if err != nil {
		return err
	}
	pin := s.pins[path]
	array, ok := before.Resource(s.createdMD)
	if !ok || pin == nil || pin.Resource.ID != array.ID || array.Kind != "md" || array.CurrentPath != path || array.Filesystem != "" || array.PartitionTable != "" || len(array.Mounts) != 0 || array.Protected || array.ReadOnly {
		return errors.New("RAID_NEW_ARRAY_GPT_SOURCE_CHANGED")
	}
	ready, _ := s.initializationSnapshot(before, true).Resource(array.ID)
	if issue := inventory.MDLayoutIssue(ready); issue != "" {
		return errors.New("RAID_NEW_ARRAY_GPT_" + issue)
	}
	children := descendants(before, array.ID)
	for _, resource := range before.Resources {
		if resource.ID != array.ID && children[resource.ID] && resource.Kind != "unallocated-range" {
			return errors.New("RAID_NEW_ARRAY_GPT_NOT_EMPTY")
		}
	}
	s.arrayStage = "gpt-started"
	if _, err = s.handles.Run(ctx, "初始化新阵列的空GPT", "parted", "--script", "--align", "optimal", pin.Alias(), "mklabel", "gpt"); err != nil {
		return err
	}
	mutable := descendants(before, array.ID)
	err = s.accept(ctx, before, transition{request: s.request, arrayID: array.ID, mutable: func(r inventory.Resource) bool { return mutable[r.ID] }, verify: func(after inventory.Snapshot) error {
		current, ok := after.Resource(array.ID)
		if !ok || current.PartitionTable != "gpt" || current.Filesystem != "" || len(current.Mounts) != 0 {
			return pendingTransition
		}
		table, err := s.readTable(pin)
		if err != nil {
			return err
		}
		parts, err := table.Partitions()
		if err != nil || len(parts) != 0 {
			return errors.New("RAID_NEW_ARRAY_GPT_NOT_EMPTY")
		}
		afterChildren := descendants(after, array.ID)
		for _, resource := range after.Resources {
			if resource.ID != array.ID && afterChildren[resource.ID] && resource.Kind != "unallocated-range" {
				return errors.New("RAID_NEW_ARRAY_GPT_UNEXPECTED_CHILD")
			}
		}
		for id := range afterChildren {
			mutable[id] = true
		}
		return nil
	}})
	if err != nil {
		return err
	}
	s.arrayStage = "gpt-initialized"
	return nil
}
