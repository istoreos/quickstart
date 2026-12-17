package raidexec

import (
	"context"
	"errors"
	"slices"

	"github.com/istoreos/quickstart/backend/modules/storage/approved"
	"github.com/istoreos/quickstart/backend/modules/storage/ext4"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
)

// ConfigSession covers the original global recovery operation. Unlike member
// operations it holds no active MD descriptor: that would prevent the existing
// service from stopping the array. Physical sources remain pinned throughout.
type ConfigSession struct {
	binding        approved.Binding
	sources        *Session
	members        []string
	restartStarted bool
}

func raidConfigSet(snapshot inventory.Snapshot) []string {
	ids := []string{}
	for _, r := range snapshot.Resources {
		if r.Kind == "md" || r.Filesystem == "linux_raid_member" {
			ids = append(ids, r.ID)
		}
	}
	slices.Sort(ids)
	return ids
}

func configScope(binding approved.Binding, members []string, snapshot inventory.Snapshot) error {
	if !slices.Equal(members, raidConfigSet(snapshot)) {
		return errors.New("RAID_DISCOVERY_CHANGED: 全局恢复的阵列或成员集合变化，请重新核对")
	}
	return originalScope(binding, snapshot)
}

func OpenConfig(ctx context.Context) (*ConfigSession, error) {
	binding, ok := approved.From(ctx)
	if !ok || binding.Request.Action != "raid/autofix" {
		return nil, errors.New("RAID_AUTOFIX_APPROVAL_REQUIRED")
	}
	snapshot := binding.Reader.Snapshot(ctx, true)
	if err := originalScope(binding, snapshot); err != nil {
		return nil, err
	}
	for _, r := range snapshot.Resources {
		if r.Kind == "md" && len(r.Mounts) > 0 {
			return nil, errors.New("RAID_AUTOFIX_UNMOUNT_FIRST")
		}
	}
	members := raidConfigSet(snapshot)
	targets := []string{}
	for _, target := range binding.Request.Targets {
		targets = append(targets, target.ID)
	}
	slices.Sort(targets)
	if !slices.Equal(targets, members) {
		return nil, errors.New("RAID_AUTOFIX_SCOPE_INCOMPLETE")
	}
	handles, err := NewHandles()
	if err != nil {
		return nil, err
	}
	sources := &Session{handles: handles, pins: map[string]*Handle{}, tables: map[string]ext4.GPT{}}
	session := &ConfigSession{binding: binding, sources: sources, members: members}
	accepted := false
	defer func() {
		if !accepted {
			session.Close()
		}
	}()
	ids := map[string]bool{}
	for _, id := range binding.Check.LockKeys {
		ids[id] = true
	}
	for _, kind := range []string{"disk", "partition"} {
		for _, r := range snapshot.Resources {
			if r.Kind != kind || !ids[r.ID] {
				continue
			}
			pin, err := handles.pinReference(ctx, binding.Reader, r)
			if err != nil {
				return nil, err
			}
			sources.pins[r.CurrentPath] = pin
			if kind == "disk" && r.PartitionTable == "gpt" {
				table, err := sources.readTable(pin)
				if err != nil {
					return nil, err
				}
				sources.tables[r.ID] = table
			}
		}
	}
	if len(sources.pins) == 0 {
		return nil, errors.New("RAID_AUTOFIX_SOURCES_NOT_BOUND")
	}
	if err = session.Verify(ctx); err != nil {
		return nil, err
	}
	accepted = true
	return session, nil
}

func (s *ConfigSession) Verify(ctx context.Context) error {
	if s.restartStarted {
		return errors.New("RAID_AUTOFIX_RESTART_ALREADY_STARTED")
	}
	snapshot := s.binding.Reader.Snapshot(ctx, true)
	if err := configScope(s.binding, s.members, snapshot); err != nil {
		return err
	}
	for _, pin := range s.sources.pins {
		r, ok := snapshot.Resource(pin.Resource.ID)
		if !ok || !r.Identity.Reliable || r.Identity.Key != pin.Resource.Identity.Key || r.CurrentPath != pin.Resource.CurrentPath {
			return errors.New("RAID_AUTOFIX_SOURCE_CHANGED")
		}
		if err := geometry(pin.file, r); err != nil {
			return err
		}
	}
	return s.sources.verifyTables(nil)
}

func (s *ConfigSession) BeginRestart(ctx context.Context) error {
	if err := s.Verify(ctx); err != nil {
		return err
	}
	s.restartStarted = true
	return nil
}
func (s *ConfigSession) Close() { s.sources.Close() }

func (s *ConfigSession) Restart(ctx context.Context) error {
	if err := s.BeginRestart(ctx); err != nil {
		return err
	}
	_, err := s.sources.handles.Run(ctx, "按原系统服务协议重新组装阵列", "/etc/init.d/mdadm", "restart")
	return err
}
