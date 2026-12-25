package raidrestore

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"

	"github.com/istoreos/quickstart/backend/modules/raid/mdadmconfig"
	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/raidmetadata"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
)

type Reader interface {
	Snapshot(context.Context, bool) inventory.Snapshot
}
type Provider interface {
	Facts(context.Context, inventory.Snapshot, inventory.Resource) (raidmetadata.ReplacementFacts, error)
	Member(context.Context, inventory.Snapshot, inventory.Resource) (Member, error)
	Configured(context.Context) ([]mdadmconfig.Array, error)
	Assemble(context.Context, Group, string) error
	Save(context.Context, mdadmconfig.Array) error
}
type Service struct {
	reader   Reader
	tasks    *execution.Manager
	provider Provider
}

func New(r Reader, m *execution.Manager, p Provider) *Service { return &Service{r, m, p} }

type Discovery struct {
	Groups []Group  `json:"groups"`
	Errors []string `json:"errors"`
}

func (s *Service) discover(ctx context.Context, snapshot inventory.Snapshot) Discovery {
	d := Discovery{Groups: []Group{}, Errors: []string{}}
	groups := map[string]*Group{}
	count := 0
	for _, r := range snapshot.Resources {
		if (r.Kind != "disk" && r.Kind != "partition") || r.Filesystem != "linux_raid_member" {
			continue
		}
		count++
		if count > 32 {
			d.Errors = append(d.Errors, "成员数量超过本次已验证范围")
			break
		}
		uuid, e := mdadmconfig.NormalizeUUID(r.Details["filesystemUUID"])
		if e != nil {
			d.Errors = append(d.Errors, r.ID+": 成员UUID未知")
			continue
		}
		g := groups[uuid]
		if g == nil {
			g = &Group{UUID: uuid, Members: []Member{}}
			groups[uuid] = g
		}
		m, e := s.provider.Member(ctx, snapshot, r)
		if e != nil {
			if m.UUID == "" {
				m = Member{Resource: r, UUID: uuid, Role: -1}
			}
			m.Reason = e.Error()
		}
		if m.UUID != uuid {
			m.Reason = "MD成员元数据与库存UUID不一致"
		}
		g.Members = append(g.Members, m)
	}
	for uuid, g := range groups {
		for _, r := range snapshot.Resources {
			if r.Kind == "md" {
				actual, e := mdadmconfig.NormalizeUUID(r.Identity.UUID)
				if e == nil && actual == uuid {
					if g.ActiveDevice != "" {
						g.Reasons = append(g.Reasons, "同UUID多个活跃阵列")
					}
					g.ActiveDevice = r.CurrentPath
				}
			}
		}
		sort.Slice(g.Members, func(i, j int) bool { return g.Members[i].Resource.ID < g.Members[j].Resource.ID })
		prior := g.Reasons
		raidmetadata.Qualify(g)
		g.Reasons = append(g.Reasons, prior...)
		g.Eligible = g.Eligible && len(prior) == 0 && len(d.Errors) == 0
		d.Groups = append(d.Groups, *g)
	}
	sort.Slice(d.Groups, func(i, j int) bool { return d.Groups[i].UUID < d.Groups[j].UUID })
	return d
}
func (s *Service) Discover(ctx context.Context) Discovery {
	return s.discover(ctx, s.reader.Snapshot(ctx, true))
}

type Parameters struct {
	UUID   string `json:"uuid"`
	Device string `json:"device"`
	Group  Group  `json:"group"`
}
type Preview struct {
	Plan       execution.Plan `json:"plan"`
	Parameters Parameters     `json:"parameters"`
	Impact     string         `json:"impact"`
}

func (s *Service) Preview(ctx context.Context, uuid string, allowed bool) (Preview, error) {
	var result Preview
	normalized, e := mdadmconfig.NormalizeUUID(uuid)
	if e != nil {
		return result, e
	}
	p, e := s.tasks.PreflightBuild(ctx, allowed, func(snapshot inventory.Snapshot) (writeguard.Request, error) {
		discovery := s.discover(ctx, snapshot)
		var selected Group
		for _, group := range discovery.Groups {
			if group.UUID == normalized {
				selected = group
			}
		}
		if !selected.Eligible {
			return writeguard.Request{}, errors.New("RAID_SELECTED_RESTORE_INELIGIBLE: 成员身份、角色、事件、只读或完整性尚未核实")
		}
		configured, e := s.provider.Configured(ctx)
		if e != nil {
			return writeguard.Request{}, e
		}
		device := selected.ActiveDevice
		used := map[string]bool{}
		for _, r := range snapshot.Resources {
			if r.CurrentPath != "" {
				used[r.CurrentPath] = true
			}
		}
		for _, array := range configured {
			a, e := mdadmconfig.NormalizeArray(array)
			if e != nil {
				return writeguard.Request{}, e
			}
			if a.UUID == normalized {
				if device != "" && device != a.Device {
					return writeguard.Request{}, errors.New("RAID_SELECTED_CONFIG_CONFLICT")
				}
				device = a.Device
			} else {
				used[a.Device] = true
			}
		}
		if selected.ActiveDevice == "" {
			if device != "" {
				if used[device] {
					return writeguard.Request{}, errors.New("RAID_SELECTED_SLOT_OCCUPIED")
				}
				if _, e = os.Lstat(device); !os.IsNotExist(e) {
					return writeguard.Request{}, errors.New("RAID_SELECTED_SLOT_OCCUPIED")
				}
			} else {
				for i := 100; i < 256; i++ {
					candidate := fmt.Sprintf("/dev/md%d", i)
					if !used[candidate] {
						if _, e = os.Lstat(candidate); os.IsNotExist(e) {
							device = candidate
							break
						}
					}
				}
			}
		}
		if device == "" {
			return writeguard.Request{}, errors.New("RAID_SELECTED_NO_FREE_SLOT")
		}
		params := Parameters{UUID: normalized, Device: device, Group: selected}
		raw, _ := json.Marshal(params)
		targets := []writeguard.Target{}
		if selected.ActiveDevice != "" {
			for _, r := range snapshot.Resources {
				if r.Kind == "md" && r.CurrentPath == device {
					targets = append(targets, writeguard.Target{ID: r.ID, Mode: "maintain"})
				}
			}
		} else {
			for _, m := range selected.Members {
				targets = append(targets, writeguard.Target{ID: m.Resource.ID, Mode: "array"})
			}
		}
		result.Parameters = params
		result.Impact = "本次按选定UUID及全部一致成员只读组装，并保存为系统开机阵列配置；系统后续可能以可写方式启动。不会格式化、强制恢复或处理其他阵列。失败保留实际已完成阶段"
		return writeguard.Request{Action: "selected-raid-restore", Targets: targets, Capabilities: []string{"raid"}, Parameters: raw}, nil
	})
	result.Plan = p
	return result, e
}
func groupDigest(g Group) string {
	copy := g
	copy.Members = append([]Member(nil), g.Members...)
	copy.ActiveDevice = ""
	copy.Eligible = false
	copy.Reasons = nil
	for i := range copy.Members {
		m := copy.Members[i]
		r := m.Resource
		m.Resource = inventory.Resource{ID: r.ID, Identity: r.Identity, Revision: r.Revision, Extent: r.Extent}
		copy.Members[i] = m
	}
	raw, _ := json.Marshal(copy)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}
func (s *Service) Apply(ctx context.Context, p execution.Plan, key, confirm string, allowed bool) (execution.Task, error) {
	var parameters Parameters
	if p.Request.Action != "selected-raid-restore" || json.Unmarshal(p.Request.Parameters, &parameters) != nil || confirm != parameters.UUID {
		return execution.Task{}, errors.New("RAID_SELECTED_CONFIRMATION_REQUIRED")
	}
	steps := []execution.Step{{Name: "重核选定成员并只读组装", Run: func(ctx context.Context) error {
		current := s.Discover(ctx)
		for _, g := range current.Groups {
			if g.UUID == parameters.UUID {
				if !g.Eligible || groupDigest(g) != groupDigest(parameters.Group) {
					return errors.New("RAID_SELECTED_MEMBERS_CHANGED")
				}
				return s.provider.Assemble(ctx, g, parameters.Device)
			}
		}
		return errors.New("RAID_SELECTED_UUID_MISSING")
	}}, {Name: "仅保存选定UUID配置并核实开机启用", Run: func(ctx context.Context) error {
		return s.provider.Save(ctx, mdadmconfig.Array{Device: parameters.Device, UUID: parameters.UUID})
	}}}
	return s.tasks.Submit(ctx, p, key, allowed, steps)
}

func (s *Service) Replacement(ctx context.Context, arrayID, candidateID string) (raidmetadata.Replacement, error) {
	snapshot := s.reader.Snapshot(ctx, true)
	array, ok := snapshot.Resource(arrayID)
	if !ok || array.Kind != "md" || len(array.Parents) == 0 {
		return raidmetadata.Replacement{}, errors.New("RAID_REPLACEMENT_ARRAY_UNKNOWN")
	}
	candidate, ok := snapshot.Resource(candidateID)
	if !ok {
		return raidmetadata.Replacement{}, errors.New("RAID_REPLACEMENT_CANDIDATE_MISSING")
	}
	facts, e := s.provider.Facts(ctx, snapshot, array)
	if e != nil {
		return raidmetadata.Replacement{}, e
	}
	var existing *Member
	for _, r := range snapshot.Resources {
		if r.ID == candidate.ID || r.Kind == "partition" && len(r.Parents) == 1 && r.Parents[0] == candidate.ID {
			if r.Filesystem == "linux_raid_member" {
				m, e := s.provider.Member(ctx, snapshot, r)
				if e != nil {
					compat := raidmetadata.LegacyExisting(candidate, facts, r, m.Metadata)
					return compat, nil
				}
				existing = &m
				break
			}
		}
	}
	return raidmetadata.QualifyReplacement(candidate, facts, existing), nil
}
