package ext4

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/hotplug"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
)

func filesystem(s inventory.Snapshot, block inventory.Resource) (inventory.Resource, bool) {
	for _, r := range s.Resources {
		if r.Kind == "filesystem" && len(r.Parents) == 1 && r.Parents[0] == block.ID {
			return r, true
		}
	}
	return inventory.Resource{}, false
}
func blockFor(s inventory.Snapshot, r inventory.Resource) (inventory.Resource, error) {
	if r.Kind == "filesystem" && len(r.Parents) == 1 {
		if block, ok := s.Resource(r.Parents[0]); ok {
			return block, nil
		}
	}
	if r.Kind == "filesystem" {
		return inventory.Resource{}, errors.New("FILESYSTEM_SOURCE_UNKNOWN")
	}
	return r, nil
}
func sourceFresh(s inventory.Snapshot, id string) bool {
	for _, source := range s.Sources {
		if source.ID == id {
			return source.ReadState == inventory.Fresh
		}
	}
	return false
}
func parentDisk(s inventory.Snapshot, r inventory.Resource) (inventory.Resource, error) {
	if r.Kind == "disk" || r.Kind == "md" {
		return r, nil
	}
	if len(r.Parents) == 1 {
		if parent, ok := s.Resource(r.Parents[0]); ok && (parent.Kind == "disk" || parent.Kind == "md") {
			return parent, nil
		}
	}
	return inventory.Resource{}, errors.New("LAYOUT_UNSUPPORTED: 此来源不属于已验证的普通独立硬盘布局")
}
func boundsFor(r inventory.Resource, sector uint64) (Bounds, error) {
	if r.Extent == nil {
		return Bounds{}, errors.New("RANGE_UNKNOWN: 实际扇区范围尚未核实")
	}
	start, err := integer(r.Extent.StartSector)
	if err != nil {
		return Bounds{}, err
	}
	length, err := integer(r.Extent.LengthSectors)
	if err != nil || length == 0 || start > ^uint64(0)-(length-1) {
		return Bounds{}, errors.New("RANGE_INVALID")
	}
	actual, err := integer(r.Extent.LogicalSectorBytes)
	if err != nil || actual != sector {
		return Bounds{}, errors.New("SECTOR_MISMATCH")
	}
	if r.Kind == "partition" {
		if r.Details["kernelRangeState"] != "fresh" {
			return Bounds{}, errors.New("KERNEL_RANGE_UNKNOWN: 内核分区起止位置尚未核实")
		}
		kernelStart, e1 := integer(r.Details["kernelStart512"])
		kernelLength, e2 := integer(r.Details["kernelLength512"])
		bytes, e3 := quantity(r.Capacity.BlockBytes)
		if e1 != nil || e2 != nil || e3 != nil || kernelStart > ^uint64(0)/512 || kernelLength > ^uint64(0)/512 || start > ^uint64(0)/sector || length > ^uint64(0)/sector || kernelStart*512 != start*sector || kernelLength*512 != length*sector || bytes != length*sector {
			return Bounds{}, errors.New("KERNEL_RANGE_MISMATCH: 内核分区节点与实际表中范围不一致")
		}
	}

	return Bounds{start, start + length - 1}, nil
}
func mountPath(path string) error {
	if !strings.HasPrefix(path, "/mnt/") || path == "/mnt/" {
		return errors.New("MOUNT_PATH_INVALID: 挂载目录须位于 /mnt 下")
	}
	return nil
}
func dataMountKind(kind string) bool {
	return kind == "mount-existing-filesystem" || kind == "unmount-filesystem"
}
func (m *Service) compile(ctx context.Context, s inventory.Snapshot, drafts []Draft, strict bool) (writeguard.Request, []Impact, error) {
	request := writeguard.Request{Action: "ordinary-ext4", Targets: []writeguard.Target{}, Capabilities: []string{}}
	if len(drafts) == 0 || len(drafts) > 16 {
		return request, nil, errors.New("PLAN_SIZE_INVALID: 一份计划需有1–16项普通存储操作")
	}
	if dataMountKind(drafts[0].Kind) {
		if len(drafts) != 1 {
			return request, nil, errors.New("FILESYSTEM_PLAN_SCOPE_INVALID")
		}
		request.Action = "ordinary-filesystem"
	}
	for _, draft := range drafts {
		if dataMountKind(draft.Kind) != (request.Action == "ordinary-filesystem") {
			return request, nil, errors.New("FILESYSTEM_PLAN_SCOPE_INVALID")
		}
	}
	parameters := Parameters{Operations: []Operation{}}
	impacts := []Impact{}
	seen := map[string]bool{}
	parentEdits := map[string][]string{}
	mountDestinations := []string{}
	caps := map[string]bool{}
	for _, draft := range drafts {
		selected, ok := s.Resource(draft.ResourceID)
		if !ok {
			return request, nil, errors.New("RESOURCE_MISSING")
		}
		r, err := blockFor(s, selected)
		if err != nil {
			return request, nil, err
		}
		if seen[r.ID] {
			return request, nil, errors.New("PLAN_TARGET_DUPLICATE: 同一对象不能重复安排操作")
		}
		seen[r.ID] = true
		parent, err := parentDisk(s, r)
		if err != nil {
			return request, nil, err
		}
		if issue := inventory.MDLayoutIssue(parent); issue != "" && draft.Kind != "mount-existing-ext4" && draft.Kind != "unmount" && !dataMountKind(draft.Kind) {
			return request, nil, errors.New(issue)
		}
		size, sector, err := geometry(parent)
		if err != nil {
			return request, nil, err
		}
		op := Operation{Kind: draft.Kind, Resource: r, Parent: parent, Sector: sector, MountPoint: strings.TrimSpace(draft.MountPoint), AutoMount: draft.AutoMount, Ext4Journal: true, OldUUIDs: []string{}}
		if draft.Ext4Journal != nil {
			op.Ext4Journal = *draft.Ext4Journal
		}
		if draft.Ext4Journal != nil && draft.Kind != "format-ext4" && draft.Kind != "prepare-ext4-disk" && draft.Kind != "create-ext4-in-range" {
			return request, nil, errors.New("EXT4_OPTION_SCOPE_INVALID")
		}
		if draft.FormatOnly && (draft.Kind != "format-ext4" || op.MountPoint != "") {
			return request, nil, errors.New("FORMAT_ONLY_SCOPE_INVALID")
		}
		fs, hasFS := filesystem(s, r)
		mode := "erase"
		impact := Impact{ResourceID: r.ID, Name: r.Name, Path: r.CurrentPath, Identity: parent.Identity, Model: parent.Model, Metadata: []inventory.Extent{}, Preserved: []string{}}
		if hasFS && fs.Identity.UUID == "" {
			return request, nil, errors.New("FILESYSTEM_IDENTITY_UNKNOWN: 现有文件系统UUID未核实，无法核对应用与开机引用")
		}
		if hasFS && fs.Identity.Reason == "DUPLICATE_UUID" {
			return request, nil, errors.New("FILESYSTEM_IDENTITY_AMBIGUOUS: 存在重复文件系统UUID，暂停修改")
		}
		if hasFS && fs.Identity.UUID != "" {
			op.OldUUIDs = append(op.OldUUIDs, fs.Identity.UUID)
		}
		switch draft.Kind {
		case "mount-existing-ext4", "unmount", "mount-existing-filesystem", "unmount-filesystem":
			dataMount := dataMountKind(draft.Kind)
			if !hasFS || fs.Identity.UUID == "" || (!dataMount && fs.Filesystem != "ext4") || (dataMount && fs.Filesystem != "btrfs" && fs.Filesystem != "exfat" && fs.Filesystem != "ntfs") {
				return request, nil, errors.New("FILESYSTEM_IDENTITY_REQUIRED: 需要唯一、可信的已有文件系统UUID")
			}
			var binding writeguard.FilesystemBinding
			if dataMount {
				binding, err = writeguard.BindDataFilesystem(s, r.ID)
			} else {
				binding, err = writeguard.BindFilesystem(s, r.ID)
			}
			if err != nil {
				return request, nil, err
			}
			op.FilesystemBinding = &binding
			op.FSUUID = fs.Identity.UUID
			op.Bounds = Bounds{0, size/sector - 1}
			if r.Kind == "partition" {
				op.Bounds, err = boundsFor(r, sector)
				if err != nil {
					return request, nil, err
				}
			}
			caps["mount"] = true
			if dataMount {
				if draft.Kind == "mount-existing-filesystem" {
					caps["mount:"+fs.Filesystem] = true
				}
			} else {
				caps["ext4-mount"] = true
			}
			if draft.Kind == "mount-existing-ext4" || draft.Kind == "mount-existing-filesystem" {
				mode = "mount"
				caps["persistent-mount"] = true
				if dataMount {
					if _, ok := m.provider.(existingFilesystemMounter); !ok {
						return request, nil, errors.New("FILESYSTEM_MOUNT_UNAVAILABLE")
					}
					if _, ok := m.provider.(editorFilesystemMountPolicy); !ok {
						return request, nil, errors.New("FILESYSTEM_POLICY_UNAVAILABLE")
					}
				}
				if err := mountPath(op.MountPoint); err != nil {
					return request, nil, err
				}
				if len(fs.Mounts) > 0 && (len(fs.Mounts) != 1 || fs.Mounts[0] != op.MountPoint) {
					return request, nil, errors.New("ALREADY_MOUNTED: 请先处理现有挂载，不自动迁移使用位置")
				}
				impact.Effect = "保留原文件与UUID，只处理挂载与开机挂载配置"
			} else {
				mode = "unmount"
				if len(fs.Mounts) != 1 {
					return request, nil, errors.New("MOUNT_SCOPE_UNSUPPORTED: 需要唯一的当前挂载位置；多重挂载须先由归属模块处理")
				}
				op.MountPoint = fs.Mounts[0]
				for _, other := range s.Resources {
					for _, path := range other.Mounts {
						if strings.HasPrefix(path, op.MountPoint+"/") {
							return request, nil, errors.New("CHILD_MOUNTED: 存在子挂载，暂停卸载")
						}
					}
				}
				impact.Effect = "本次卸载，保留文件及已有开机挂载配置"
			}
		case "format-ext4":
			if r.Kind == "disk" {
				return request, nil, errors.New("FORMAT_REQUIRES_PARTITION: 请先安排一个或多个分区，再格式化所选分区")
			}
			if r.Kind != "partition" {
				return request, nil, errors.New("FORMAT_SOURCE_UNSUPPORTED")
			}
			if !sourceFresh(s, "ranges:"+parent.ID) {
				return request, nil, errors.New("RANGE_UNKNOWN")
			}
			op.Bounds, err = boundsFor(r, sector)
			if err != nil {
				return request, nil, err
			}
			if strict && strings.ToLower(parent.PartitionTable) == "gpt" {
				number, e := strconv.ParseUint(r.Details["partitionNumber"], 10, 32)
				if e != nil || number == 0 {
					return request, nil, errors.New("PARTITION_NUMBER_UNKNOWN")
				}
				table, e := m.provider.GPT(ctx, parent)
				if e != nil {
					return request, nil, e
				}
				actual, e := table.bounds(uint32(number))
				if e != nil || actual != op.Bounds {
					return request, nil, errors.New("PARTITION_RANGE_CHANGED")
				}
				op.GPTDigest = table.Digest
				op.Number = uint32(number)
			}

			caps["ext4"] = true
			if !draft.FormatOnly {
				caps["mount"] = true
				caps["ext4-mount"] = true
				caps["persistent-mount"] = true
				if err = mountPath(op.MountPoint); err != nil {
					return request, nil, err
				}
			}
			impact.Effect = "清空所选文件系统并格式化为EXT4；不改变其他分区"
		case "prepare-ext4-disk":
			if r.Kind != "disk" {
				return request, nil, errors.New("WHOLE_DISK_REQUIRED")
			}
			op.Bounds, err = aligned(1, size/sector-35, sector)
			if err != nil {
				return request, nil, err
			}
			op.Number = 1
			for _, child := range s.Resources {
				if child.Kind == "partition" && len(child.Parents) == 1 && child.Parents[0] == r.ID {
					if existing, ok := filesystem(s, child); ok && existing.Identity.UUID == "" {
						return request, nil, errors.New("FILESYSTEM_IDENTITY_UNKNOWN: 子文件系统UUID未核实")
					}
				}
			}
			for _, other := range s.Resources {
				if other.Kind == "filesystem" && other.Identity.UUID != "" {
					for _, child := range s.Resources {
						if child.Kind == "partition" && len(child.Parents) == 1 && child.Parents[0] == r.ID && len(other.Parents) == 1 && other.Parents[0] == child.ID {
							op.OldUUIDs = append(op.OldUUIDs, other.Identity.UUID)
						}
					}
				}
			}
			for _, feature := range []string{"partition", "ext4", "mount", "ext4-mount", "persistent-mount"} {
				caps[feature] = true
			}
			if err = mountPath(op.MountPoint); err != nil {
				return request, nil, err
			}
			impact.Effect = "清空整块硬盘的原布局，新建GPT和普通EXT4文件分区；不是安全擦除"
			entrySectors := uint64(128*128) / sector
			impact.Metadata = []inventory.Extent{extent(Bounds{0, entrySectors + 1}, sector), extent(Bounds{size/sector - entrySectors - 1, size/sector - 1}, sector)}
		case "create-ext4-in-range", "delete-unused-partition":
			if strings.ToLower(parent.PartitionTable) != "gpt" {
				return request, nil, errors.New("PARTITION_TABLE_UNSUPPORTED: 当前仅开放经过范围验证的GPT增删；MBR布局保留可查看，不自动转换")
			}
			if !sourceFresh(s, "ranges:"+parent.ID) {
				return request, nil, errors.New("RANGE_UNKNOWN")
			}
			op.Bounds, err = boundsFor(r, sector)
			if err != nil {
				return request, nil, err
			}
			caps["partition"] = true
			if draft.Kind == "create-ext4-in-range" {
				if r.Kind != "unallocated-range" {
					return request, nil, errors.New("UNALLOCATED_RANGE_REQUIRED")
				}
				op.Bounds, err = aligned(op.Bounds.Start, op.Bounds.End, sector)
				if err != nil {
					return request, nil, err
				}
				for _, feature := range []string{"ext4", "mount", "ext4-mount", "persistent-mount"} {
					caps[feature] = true
				}
				if err = mountPath(op.MountPoint); err != nil {
					return request, nil, err
				}
				impact.Effect = "仅使用已核实未分配区创建EXT4，保留其他分区及文件"
			} else {
				if r.Kind != "partition" {
					return request, nil, errors.New("PARTITION_REQUIRED")
				}
				number, e := strconv.ParseUint(r.Details["partitionNumber"], 10, 32)
				if e != nil || number == 0 {
					return request, nil, errors.New("PARTITION_NUMBER_UNKNOWN")
				}
				op.Number = uint32(number)
				impact.Effect = "移除所选分区记录并停用对应UUID挂载项，原文件将不可直接访问；不是安全擦除"
			}
			if strict {
				table, err := m.provider.GPT(ctx, parent)
				if err != nil {
					return request, nil, err
				}
				op.GPTDigest = table.Digest
				if op.Bounds.Start < table.First || op.Bounds.End > table.Last {
					return request, nil, errors.New("GPT_USABLE_RANGE_MISMATCH")
				}
				if draft.Kind == "create-ext4-in-range" {
					op.Number, err = table.nextNumber()
					if err != nil {
						return request, nil, err
					}
					for number := uint32(1); number <= table.Count; number++ {
						if !emptyEntry(table.entry(number)) {
							b, _ := table.bounds(number)
							if b.Start <= op.Bounds.End && b.End >= op.Bounds.Start {
								return request, nil, errors.New("RANGE_NOT_FREE")
							}
						}
					}
				} else {
					current, err := table.bounds(op.Number)
					if err != nil || current != op.Bounds {
						return request, nil, errors.New("PARTITION_RANGE_CHANGED")
					}
				}
				entrySectors := (uint64(table.Count)*uint64(table.EntrySize) + sector - 1) / sector
				impact.Metadata = []inventory.Extent{extent(Bounds{0, table.EntryStart + entrySectors - 1}, sector), extent(Bounds{table.BackupEntries, table.Total - 1}, sector)}
			}
		default:
			return request, nil, errors.New("OPERATION_UNSUPPORTED")
		}
		if err := m.checkMountPolicy(ctx, op.AutoMount, draft.Kind != "unmount" && draft.Kind != "unmount-filesystem" && draft.Kind != "delete-unused-partition" && op.MountPoint != "" && !draft.FormatOnly, hasApps(s, r)); err != nil {
			return request, nil, err
		}
		if strict && draft.Kind != "mount-existing-ext4" && draft.Kind != "mount-existing-filesystem" && draft.Kind != "unmount" && draft.Kind != "unmount-filesystem" && draft.Kind != "delete-unused-partition" {
			var err error
			op.FSUUID, err = newUUID()
			if err != nil {
				return request, nil, err
			}
		}

		if op.MountPoint != "" {
			for _, path := range mountDestinations {
				if path == op.MountPoint || strings.HasPrefix(path, op.MountPoint+"/") || strings.HasPrefix(op.MountPoint, path+"/") {
					return request, nil, errors.New("PLAN_MOUNT_CONFLICT: 计划内挂载位置重复或互相遮盖，请修改后重新核对整份计划")
				}
			}
			mountDestinations = append(mountDestinations, op.MountPoint)
		}
		if draft.Kind != "unmount" && draft.Kind != "unmount-filesystem" && op.MountPoint != "" && strict {
			if err := writeguard.ValidateMountDestination(s, r.CurrentPath, op.MountPoint); err != nil {
				return request, nil, err
			}
			uuid := op.FSUUID
			if err := m.provider.CheckMount(ctx, MountIntent{UUID: uuid, Source: plannedSource(op), Target: op.MountPoint, ReplacedUUIDs: op.OldUUIDs, Mounted: hasFS && len(fs.Mounts) == 1 && fs.Mounts[0] == op.MountPoint, RestoreOnly: hasApps(s, r)}); err != nil {
				return request, nil, err
			}
		}
		if draft.Kind != "prepare-ext4-disk" {
			for _, other := range s.Resources {
				if other.Kind == "partition" && len(other.Parents) == 1 && other.Parents[0] == parent.ID && other.ID != r.ID {
					impact.Preserved = append(impact.Preserved, other.Name)
				}
			}
		}

		formatting := draft.Kind == "format-ext4" || draft.Kind == "prepare-ext4-disk" || draft.Kind == "create-ext4-in-range"
		if formatting {
			length := op.Bounds.End - op.Bounds.Start + 1
			if length > ^uint64(0)/op.Sector {
				return request, nil, errors.New("CAPACITY_OVERFLOW")
			}
			bytes := length * op.Sector
			if bytes/4096 >= 1<<32 {
				return request, nil, errors.New("EXT4_SIZE_UNVALIDATED: 此版本尚未开放16 TiB及以上文件区，已有对象保留可查看")
			}
			if strict {
				if err := m.provider.ValidateFormat(ctx, bytes); err != nil {
					return request, nil, err
				}
			}
		}

		if r.Kind == "partition" || r.Kind == "unallocated-range" {
			if err := validateSiblingRanges(s, parent, op.Resource.ID, op.Bounds, sector); err != nil {
				return request, nil, err
			}
		}

		check, err := writeguard.Evaluate(s, ordinaryGuard(op), true)
		if err != nil {
			return request, nil, err
		}
		op.ScopeFingerprint = check.Fingerprint
		parentEdits[parent.ID] = append(parentEdits[parent.ID], draft.Kind)
		request.Targets = append(request.Targets, writeguard.Target{ID: r.ID, Mode: mode})
		if op.FilesystemBinding != nil {
			if request.MountBindings == nil {
				request.MountBindings = map[string]writeguard.FilesystemBinding{}
			}
			request.MountBindings[r.ID] = *op.FilesystemBinding
		}
		parameters.Operations = append(parameters.Operations, op)
		impact.Range = extent(op.Bounds, sector)
		if draft.Kind == "prepare-ext4-disk" {
			impact.Range = extent(Bounds{0, size/sector - 1}, sector)
		}
		impacts = append(impacts, impact)
	}
	for _, kinds := range parentEdits {
		if len(kinds) > 1 {
			for _, kind := range kinds {
				if kind == "prepare-ext4-disk" || kind == "create-ext4-in-range" || kind == "delete-unused-partition" {
					return request, nil, errors.New("DISK_PLAN_CONFLICT: 同盘分区表修改需合成一份布局，不与其他独立编辑混排")
				}
			}
		}
	}
	for _, cap := range []string{"partition", "ext4", "mount", "ext4-mount", "persistent-mount", "mount:btrfs", "mount:exfat", "mount:ntfs"} {
		if caps[cap] {
			request.Capabilities = append(request.Capabilities, cap)
		}
	}
	raw, err := json.Marshal(parameters)
	if err != nil {
		return request, nil, err
	}
	request.Parameters = raw
	if _, err = writeguard.Evaluate(s, request, true); err != nil {
		return request, nil, err
	}
	return request, impacts, nil
}

func (m *Service) Preflight(ctx context.Context, drafts []Draft, allowed bool) (Preview, error) {
	var impacts []Impact
	p, err := m.tasks.PreflightBuild(ctx, allowed, func(snapshot inventory.Snapshot) (writeguard.Request, error) {
		request, result, err := m.compile(ctx, snapshot, drafts, true)
		impacts = result
		return request, err
	})
	if err != nil {
		return Preview{}, err
	}
	parameters, err := decodeParameters(p)
	if err != nil {
		return Preview{}, err
	}
	steps, err := m.build(parameters)
	if err != nil {
		return Preview{}, err
	}
	names := []string{}
	for _, step := range steps {
		names = append(names, step.Name)
	}
	return Preview{p, impacts, names, confirmation(parameters)}, nil
}
func confirmation(p Parameters) string {
	names := []string{}
	for _, op := range p.Operations {
		if op.Kind != "mount-existing-ext4" && op.Kind != "mount-existing-filesystem" && op.Kind != "unmount" && op.Kind != "unmount-filesystem" {
			name := op.Resource.Name
			if op.Kind == "create-ext4-in-range" {
				name = op.Parent.Name
			}
			names = append(names, name)
		}
	}
	return strings.Join(names, ", ")
}
func decodeParameters(plan execution.Plan) (Parameters, error) {
	var p Parameters
	if plan.Request.Action != "ordinary-ext4" && plan.Request.Action != "ordinary-filesystem" {
		return p, errors.New("PLAN_TYPE_MISMATCH")
	}
	if err := json.Unmarshal(plan.Request.Parameters, &p); err != nil {
		return p, err
	}
	if err := validateOperations(p); err != nil {
		return p, err
	}
	if plan.Request.Action == "ordinary-filesystem" && (len(p.Operations) != 1 || !dataMountKind(p.Operations[0].Kind) || p.Operations[0].FilesystemBinding == nil || p.Operations[0].FilesystemBinding.Filesystem == "") {
		return p, errors.New("FILESYSTEM_PLAN_SCOPE_INVALID")
	}
	if plan.Request.Action == "ordinary-filesystem" && (p.MBRPreparation != nil || p.EditorPreparation != nil || plan.Request.MBRRebuild != nil || len(plan.Request.Targets) != 1 || len(plan.Request.MountBindings) != 1) {
		return p, errors.New("FILESYSTEM_PLAN_SCOPE_INVALID")
	}
	if plan.Request.Action == "ordinary-ext4" {
		for _, op := range p.Operations {
			if dataMountKind(op.Kind) {
				return p, errors.New("FILESYSTEM_PLAN_SCOPE_INVALID")
			}
		}
	}
	if p.MBRPreparation != nil {
		if digest(plan.Request.MBRRebuild) != digest(p.Operations[0].EditorMBR) || len(plan.Request.Targets) != len(p.Operations) || len(plan.Request.MountBindings) != len(p.Operations) || len(plan.Request.Capabilities) != 1 || !contains(plan.Request.Capabilities, "mount") {
			return p, errors.New("MBR_UNMOUNT_SCOPE_INVALID")
		}
		for i, op := range p.Operations {
			if plan.Request.Targets[i].ID != op.Resource.ID || plan.Request.Targets[i].Mode != "unmount" || plan.Request.MountBindings[op.Resource.ID] != *op.FilesystemBinding {
				return p, errors.New("MBR_UNMOUNT_SCOPE_INVALID")
			}
		}
	} else if plan.Request.MBRRebuild != nil {
		return p, errors.New("MBR_UNMOUNT_SCOPE_INVALID")
	}
	if p.EditorPreparation != nil && (len(plan.Request.Targets) != 1 || plan.Request.Targets[0].ID != p.EditorPreparation.DiskID || plan.Request.Targets[0].Mode != "unmount" || len(plan.Request.MountBindings) != 0 || len(plan.Request.Capabilities) != 2 || !contains(plan.Request.Capabilities, "mount") || !contains(plan.Request.Capabilities, "ext4-mount")) {
		return p, errors.New("EDITOR_UNMOUNT_SCOPE_INVALID")
	}
	return p, nil
}
func (m *Service) Apply(ctx context.Context, plan execution.Plan, key, typed string, acknowledged, allowed bool) (execution.Task, error) {
	p, err := decodeParameters(plan)
	if err != nil {
		return execution.Task{}, err
	}
	if !acknowledged || typed != confirmation(p) {
		return execution.Task{}, errors.New("CONFIRMATION_REQUIRED: 请核对具体影响并确认清空范围")
	}
	steps, err := m.build(p)
	if err != nil {
		return execution.Task{}, err
	}
	// Old ordinary plans still contain partition and mkfs operations. Keep
	// their complete check/write/mount sequence inside one mask lifetime.
	mutates := false
	for _, op := range p.Operations {
		if op.Kind == "format-ext4" || op.Kind == "prepare-ext4-disk" || op.Kind == "create-ext4-in-range" || op.Kind == "delete-unused-partition" {
			mutates = true
		}
	}
	if mutates {
		original := steps
		steps = []execution.Step{{Name: "在热插拔遮盖内执行普通存储计划", Run: func(ctx context.Context) error {
			coordinator, ok := m.provider.(hotplug.Coordinator)
			if !ok {
				return errors.New("HOTPLUG_MASK_UNAVAILABLE")
			}
			return hotplug.RunMaskedParents(ctx, coordinator, operationMaskParents(p.Operations), func(ctx context.Context) error {
				for _, step := range original {
					if err := step.Run(ctx); err != nil {
						return fmt.Errorf("%s: %w", step.Name, err)
					}
				}
				return nil
			})
		}}}
	}
	steps = append(steps, m.tasks.VerificationStep(plan.Check))
	return m.tasks.Submit(ctx, plan, key, allowed, steps)
}

func operationMaskParents(operations []Operation) []string {
	seen := make(map[string]bool, len(operations))
	parents := make([]string, 0, len(operations))
	for _, op := range operations {
		parent := filepath.Base(op.Parent.CurrentPath)
		if !seen[parent] {
			seen[parent] = true
			parents = append(parents, parent)
		}
	}
	return parents
}
func (m *Service) Describe(snapshot inventory.Snapshot) inventory.Snapshot {
	for i := range snapshot.Resources {
		r := &snapshot.Resources[i]
		if r.Kind != "disk" || r.PartitionTable != "gpt" {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		scan, err := m.inspectGPTRepair(ctx, snapshot, *r)
		cancel()
		if r.Details == nil {
			r.Details = map[string]string{}
		}
		if err != nil {
			r.Details["gptHealth"] = "unknown"
			r.Details["gptHealthReason"] = err.Error()
		} else {
			r.Details["gptHealth"] = scan.Health.State
			r.Details["gptHealthReason"] = scan.Health.Reason
		}
	}
	for i := range snapshot.Resources {
		r := &snapshot.Resources[i]
		options := []inventory.Operation{}
		candidates := []struct{ kind, name string }{{"mount-existing-ext4", "mount"}, {"unmount", "unmount"}, {"mount-existing-filesystem", "mount-filesystem"}, {"unmount-filesystem", "unmount-filesystem"}, {"format-ext4", "format"}, {"prepare-ext4-disk", "prepare"}, {"create-ext4-in-range", "create-range"}, {"delete-unused-partition", "delete"}}
		for _, candidate := range candidates {
			_, _, err := m.compile(context.Background(), snapshot, []Draft{{Kind: candidate.kind, ResourceID: r.ID, MountPoint: "/mnt/quickstart-preview"}}, false)
			operation := inventory.Operation{Name: candidate.name, Allowed: err == nil, Reasons: []inventory.Reason{}}
			if err != nil {
				code := "OPERATION_UNAVAILABLE"
				if denial, ok := err.(*writeguard.Denial); ok {
					code = denial.Code
				}
				operation.Reasons = []inventory.Reason{{Code: code, Message: err.Error()}}
			}
			options = append(options, operation)
		}
		r.Operations = options
	}
	return snapshot
}
func parametersError(err error) error { return fmt.Errorf("EXT4计划：%w", err) }

func newUUID() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	raw[6] = (raw[6] & 0x0f) | 0x40
	raw[8] = (raw[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", raw[:4], raw[4:6], raw[6:8], raw[8:10], raw[10:]), nil
}

// Mount naming and configuration conflict detection use an anticipated name.
// Writes always use the actual inventory node found after partition creation.
func plannedSource(op Operation) string {
	if op.Kind != "prepare-ext4-disk" && op.Kind != "create-ext4-in-range" {
		return op.Resource.CurrentPath
	}
	path := op.Parent.CurrentPath
	if len(path) > 0 && path[len(path)-1] >= '0' && path[len(path)-1] <= '9' {
		path += "p"
	}
	return path + strconv.FormatUint(uint64(op.Number), 10)
}

func validateSiblingRanges(s inventory.Snapshot, parent inventory.Resource, selected string, bounds Bounds, sector uint64) error {
	for _, sibling := range s.Resources {
		if sibling.Kind != "partition" || len(sibling.Parents) != 1 || sibling.Parents[0] != parent.ID {
			continue
		}
		actual, err := boundsFor(sibling, sector)
		if err != nil {
			return err
		}
		if sibling.ID != selected && actual.Start <= bounds.End && actual.End >= bounds.Start {
			return errors.New("RANGE_OVERLAP: 所选范围与保留分区重叠，暂停操作")
		}
	}
	return nil
}

func hasApps(s inventory.Snapshot, r inventory.Resource) bool {
	for _, resource := range s.Resources {
		if resource.ID != r.ID && !(resource.Kind == "filesystem" && len(resource.Parents) == 1 && resource.Parents[0] == r.ID) {
			continue
		}
		for _, consumer := range resource.Consumers {
			if strings.HasPrefix(consumer.ID, "app:") {
				return true
			}
		}
	}
	return false
}
