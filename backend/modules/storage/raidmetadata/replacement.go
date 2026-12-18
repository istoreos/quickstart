package raidmetadata

import (
	"github.com/istoreos/quickstart/backend/modules/raid/mdadmconfig"
	"strconv"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
)

// ReplacementFacts describes the active array, not a candidate member.
type ReplacementFacts struct {
	UUID               string
	Level              string
	Devices            int
	Component512       string
	DataOffset512      string
	LogicalSectorBytes string
	Events             string
	Members            []Member
	RolesVerified      bool
}
type Replacement struct {
	Eligible            bool     `json:"eligible"`
	Branch              string   `json:"branch"`
	CandidateID         string   `json:"candidateId"`
	Identity            string   `json:"identity"`
	LogicalSectorBytes  string   `json:"logicalSectorBytes"`
	PhysicalSectorBytes string   `json:"physicalSectorBytes"`
	AvailableSectors512 string   `json:"availableSectors512"`
	RequiredSectors512  string   `json:"requiredSectors512"`
	Warnings            []string `json:"warnings"`
	Reasons             []string `json:"reasons"`
}

// Replacement qualifies the existing fixed layout: 16MiB prefix, standard GPT
// tail, then an MD member. It never erases, promotes an old member or adds disks.
func QualifyReplacement(candidate inventory.Resource, array ReplacementFacts, existing *Member) Replacement {
	result := Replacement{CandidateID: candidate.ID, Identity: candidate.Identity.Key, LogicalSectorBytes: candidate.Details["logicalSectorBytes"], PhysicalSectorBytes: candidate.Details["physicalSectorBytes"], Branch: "new-member", Reasons: []string{}}
	deny := func(reason string) { result.Reasons = append(result.Reasons, reason) }
	if !candidate.Identity.Reliable || candidate.Identity.Key == "" || candidate.ReadState != inventory.Fresh {
		deny("候选稳定身份未核实；USB序列号缺失/重复不能按盘符确认")
	}
	if candidate.ReadOnly || candidate.Protected {
		deny("候选只读或属于系统保护范围")
	}
	logical, e := strconv.ParseUint(result.LogicalSectorBytes, 10, 64)
	if e != nil || (logical != 512 && logical != 4096) || result.LogicalSectorBytes != array.LogicalSectorBytes {
		deny("逻辑扇区不一致或未知；512e与4Kn不能混同")
	}
	component, e1 := strconv.ParseUint(array.Component512, 10, 64)
	offset, e2 := strconv.ParseUint(array.DataOffset512, 10, 64)
	if e1 != nil || e2 != nil || component == 0 || offset > ^uint64(0)-component {
		deny("阵列实际成员尺寸未知")
	} else {
		result.RequiredSectors512 = strconv.FormatUint(component+offset, 10)
	}
	if existing != nil {
		result.Branch = "existing-member"
		if existing.UUID != array.UUID || existing.Level != array.Level || existing.Role < 0 || existing.Role >= array.Devices || existing.DeviceUUID == "" || existing.Reason != "" {
			deny("旧成员UUID/角色/事件冲突；不得将其当作新盘清空或无确认重新加入")
		}
		if !array.RolesVerified {
			deny("当前成员角色/设备UUID尚未全部核实")
		} else {
			for _, current := range array.Members {
				if current.Role == existing.Role || current.DeviceUUID == existing.DeviceUUID {
					deny("该角色或设备UUID已被当前成员占用，不能重复或克隆加入")
				}
			}
		}
		oldEvents, oldErr := strconv.ParseUint(existing.Events, 10, 64)
		currentEvents, currentErr := strconv.ParseUint(array.Events, 10, 64)
		if oldErr != nil || currentErr != nil || oldEvents > currentEvents {
			deny("旧成员事件超前或未知，暂停加入")
		} else if oldEvents < currentEvents {
			result.Warnings = append(result.Warnings, "旧成员事件落后：沿用现有Recover已有成员分支交由mdadm核对和重建，不作为新盘清空，也不表示重新加入已经完成")
		}
		if existing.Resource.Capacity.BlockBytes != nil {
			result.AvailableSectors512 = strconv.FormatUint(number(*existing.Resource.Capacity.BlockBytes)/512, 10)
		}
	} else {
		if candidate.Kind != "disk" {
			deny("现有新盘Recover仅支持整盘候选")
		}
		if candidate.Capacity.BlockBytes == nil || logical == 0 {
			deny("候选实际可用扇区未知")
		} else {
			bytes, e := strconv.ParseUint(*candidate.Capacity.BlockBytes, 10, 64)
			tail := uint64(0)
			if logical == 512 || logical == 4096 {
				tail = (16384/logical + 1) * logical
			}
			reserved := uint64(16*1024*1024) + tail
			if e != nil || bytes <= reserved {
				deny("候选不足以容纳原固定布局")
			} else {
				result.AvailableSectors512 = strconv.FormatUint((bytes-reserved)/512, 10)
			}
		}
	}
	if result.RequiredSectors512 != "" && result.AvailableSectors512 != "" && number(result.AvailableSectors512) < number(result.RequiredSectors512) {
		deny("候选略小：实际可用扇区不足，不能只比较标称容量")
	}
	result.Eligible = len(result.Reasons) == 0
	return result
}
func number(raw string) uint64 { v, _ := strconv.ParseUint(raw, 10, 64); return v }

// LegacyExisting preserves the original non-erasing Recover driver branch for
// older known superblocks. It does not claim the new 1.2 event/role inspection.
func LegacyExisting(candidate inventory.Resource, array ReplacementFacts, member inventory.Resource, version string) Replacement {
	result := Replacement{Branch: "existing-member", CandidateID: candidate.ID, Identity: candidate.Identity.Key, LogicalSectorBytes: candidate.Details["logicalSectorBytes"], PhysicalSectorBytes: candidate.Details["physicalSectorBytes"], Reasons: []string{}, Warnings: []string{"旧元数据继续原有Recover已有成员分支，由mdadm核对；此版本不提供新增的事件/角色资格详情，不先清空或强制加入"}}
	deny := func(text string) { result.Reasons = append(result.Reasons, text) }
	if version != "0.90" && version != "0.90.00" && version != "1.0" && version != "1.1" {
		deny("未知或损坏的成员元数据")
	}
	uuid, e := mdadmconfig.NormalizeUUID(member.Details["filesystemUUID"])
	if e != nil || uuid != array.UUID {
		deny("已有成员属于其他阵列或UUID未知")
	}
	if !candidate.Identity.Reliable || !member.Identity.Reliable || candidate.ReadState != inventory.Fresh || member.ReadState != inventory.Fresh || candidate.Protected || member.Protected || candidate.ReadOnly || member.ReadOnly {
		deny("成员身份、保护或只读状态不合格")
	}
	if result.LogicalSectorBytes != array.LogicalSectorBytes || (result.LogicalSectorBytes != "512" && result.LogicalSectorBytes != "4096") {
		deny("逻辑扇区不一致或未知")
	}
	component, e1 := strconv.ParseUint(array.Component512, 10, 64)
	offset, e2 := strconv.ParseUint(array.DataOffset512, 10, 64)
	if e1 != nil || e2 != nil || component == 0 || offset > ^uint64(0)-component || member.Capacity.BlockBytes == nil {
		deny("实际可用扇区未知")
	} else {
		result.RequiredSectors512 = strconv.FormatUint(component+offset, 10)
		size, e := strconv.ParseUint(*member.Capacity.BlockBytes, 10, 64)
		if e != nil || size/512 < component+offset {
			deny("实际成员略小")
		}
		result.AvailableSectors512 = strconv.FormatUint(size/512, 10)
	}
	result.Eligible = len(result.Reasons) == 0
	return result
}
