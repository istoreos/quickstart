// Package raidmetadata parses bounded MD member facts and qualifies the
// distinct complete-assembly and existing member-replacement policies.
package raidmetadata

import (
	"errors"
	"strconv"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/raid/mdadmconfig"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
)

type Member struct {
	GPTDigest     string             `json:"gptDigest,omitempty"`
	Resource      inventory.Resource `json:"resource"`
	UUID          string             `json:"uuid"`
	DeviceUUID    string             `json:"deviceUUID"`
	Metadata      string             `json:"metadata"`
	Level         string             `json:"level"`
	Devices       int                `json:"devices"`
	Role          int                `json:"role"`
	Events        string             `json:"events"`
	DataOffset512 string             `json:"dataOffset512"`
	Component512  string             `json:"component512"`
	Layout        string             `json:"layout"`
	Chunk         string             `json:"chunk"`
	Clean         bool               `json:"clean"`
	CompleteRoles bool               `json:"completeRoles"`
	Reason        string             `json:"reason,omitempty"`
}

func fields(raw string) (map[string]string, error) {
	if len(raw) > 8192 {
		return nil, errors.New("RAID_EXAMINE_LIMIT")
	}
	result := map[string]string{}
	for _, line := range strings.Split(raw, "\n") {
		parts := strings.SplitN(strings.TrimSpace(line), ":", 2)
		if len(parts) != 2 || strings.TrimSpace(parts[1]) == "" {
			continue
		}
		key, value := strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1])
		if _, duplicate := result[key]; duplicate {
			return nil, errors.New("RAID_EXAMINE_AMBIGUOUS")
		}
		result[key] = value
	}
	return result, nil
}
func ParseMember(r inventory.Resource, raw string) (Member, error) {
	m := Member{Resource: r, Role: -1}
	f, e := fields(raw)
	if e != nil {
		return m, e
	}
	m.Metadata = f["Version"]
	m.UUID, e = mdadmconfig.NormalizeUUID(f["Array UUID"])
	if e != nil {
		return m, e
	}
	m.DeviceUUID, e = mdadmconfig.NormalizeUUID(f["Device UUID"])
	if e != nil {
		return m, e
	}
	m.Level = f["Raid Level"]
	m.Devices, e = strconv.Atoi(f["Raid Devices"])
	if e != nil || m.Devices < 1 || m.Devices > 32 {
		return m, errors.New("RAID_MEMBER_COUNT_UNKNOWN")
	}
	m.Events = f["Events"]
	if _, e = strconv.ParseUint(m.Events, 10, 64); e != nil {
		return m, e
	}
	m.Layout = f["Layout"]
	m.Chunk = f["Chunk Size"]
	firstNumber := func(key string) (string, error) {
		v := strings.Fields(f[key])
		if len(v) < 2 || v[1] != "sectors" {
			return "", errors.New("RAID_MEMBER_SIZE_UNKNOWN")
		}
		if _, e := strconv.ParseUint(v[0], 10, 64); e != nil {
			return "", e
		}
		return v[0], nil
	}
	m.DataOffset512, e = firstNumber("Data Offset")
	if e != nil {
		return m, e
	}
	sizeKey := "Used Dev Size"
	if f[sizeKey] == "" {
		sizeKey = "Avail Dev Size"
	}
	m.Component512, e = firstNumber(sizeKey)
	if e != nil {
		return m, e
	}
	role := strings.TrimPrefix(f["Device Role"], "Active device ")
	m.Role, e = strconv.Atoi(role)
	if e != nil {
		m.Role = -1
	}
	m.Clean = f["State"] == "clean"
	roles := strings.Fields(f["Array State"])
	m.CompleteRoles = len(roles) > 0 && roles[0] == strings.Repeat("A", m.Devices)
	if m.Metadata != "1.2" || !strings.HasSuffix(f["Checksum"], " - correct") || (f["Feature Map"] != "0x0" && f["Feature Map"] != "0x1") || f["New Offset"] != "" || f["Recovery Offset"] != "" || f["Reshape pos'n"] != "" {
		m.Reason = "此元数据、校验、功能或转换状态未获本次只读恢复支持"
	}
	return m, nil
}

type Group struct {
	UUID         string   `json:"uuid"`
	Members      []Member `json:"members"`
	ActiveDevice string   `json:"activeDevice,omitempty"`
	Eligible     bool     `json:"eligible"`
	Reasons      []string `json:"reasons"`
}

func Qualify(group *Group) {
	group.Reasons = []string{}
	deny := func(text string) { group.Reasons = append(group.Reasons, text) }
	if len(group.Members) == 0 {
		deny("没有成员")
		return
	}
	first := group.Members[0]
	roles, devices := map[int]bool{}, map[string]bool{}
	sector := first.Resource.Details["logicalSectorBytes"]
	if first.Level != "raid0" && first.Level != "linear" && first.Level != "raid1" && first.Level != "raid5" && first.Level != "raid6" && first.Level != "raid10" {
		deny("未验证的阵列级别")
	}
	if len(group.Members) != first.Devices {
		deny("成员缺失或存在额外旧盘；不会强制降级组装")
	}
	for _, m := range group.Members {
		r := m.Resource
		if m.UUID != group.UUID || m.Level != first.Level || m.Devices != first.Devices || m.Events != first.Events || m.Component512 != first.Component512 || m.DataOffset512 != first.DataOffset512 || m.Layout != first.Layout || m.Chunk != first.Chunk {
			deny("成员事件或布局不一致，旧盘重新加入不能替代新盘Recover")
		}
		if m.Role < 0 || m.Role >= first.Devices || roles[m.Role] || devices[m.DeviceUUID] {
			deny("成员角色或设备UUID冲突")
		}
		roles[m.Role] = true
		devices[m.DeviceUUID] = true
		if !m.Clean || !m.CompleteRoles {
			deny("存在dirty、缺失角色或替换状态，禁止强制恢复")
		}
		if m.Reason != "" {
			deny(m.Reason)
		}
		if r.ReadState != inventory.Fresh || !r.Identity.Reliable || r.Protected || r.ReadOnly {
			deny("成员身份、只读或受保护状态不合格")
		}
		if sector != "512" && sector != "4096" || r.Details["logicalSectorBytes"] != sector {
			deny("逻辑扇区未知或512/4Kn混合，未验证")
		}
		if r.Capacity.BlockBytes == nil {
			deny("成员可用容量未知")
		} else {
			bytes, e := strconv.ParseUint(*r.Capacity.BlockBytes, 10, 64)
			component, e1 := strconv.ParseUint(m.Component512, 10, 64)
			offset, e2 := strconv.ParseUint(m.DataOffset512, 10, 64)
			if e != nil || e1 != nil || e2 != nil || offset > bytes/512 || component > bytes/512-offset {
				deny("成员略小或元数据范围超出实际可用扇区")
			}
		}
	}
	group.Eligible = len(group.Reasons) == 0
}
