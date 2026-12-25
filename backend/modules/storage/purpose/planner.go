package purpose

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"

	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/ext4"
	"github.com/istoreos/quickstart/backend/modules/storage/hotplug"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
)

const alignment uint64 = 1024 * 1024

var roleOrder = map[string]int{"files": 0, "host": 1, "apps": 2}

func newID() (string, error) {
	var bytes [12]byte
	if _, err := rand.Read(bytes[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(bytes[:]), nil
}
func newFSUUID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	b[6] = (b[6] & 15) | 0x40
	b[8] = (b[8] & 63) | 0x80
	s := hex.EncodeToString(b[:])
	return s[:8] + "-" + s[8:12] + "-" + s[12:16] + "-" + s[16:20] + "-" + s[20:], nil
}
func selectedBlock(s inventory.Snapshot, id string) (inventory.Resource, error) {
	r, ok := s.Resource(id)
	if !ok {
		return r, errors.New("RESOURCE_MISSING")
	}
	if r.Kind == "filesystem" && len(r.Parents) == 1 {
		r, ok = s.Resource(r.Parents[0])
		if !ok {
			return r, errors.New("PURPOSE_SOURCE_MISSING")
		}
	}
	return r, nil
}
func sourceGeometry(s inventory.Snapshot, r inventory.Resource) (inventory.Resource, uint64, uint64, error) {
	parent := r
	if r.Kind != "disk" {
		if (r.Kind != "partition" && r.Kind != "unallocated-range") || len(r.Parents) != 1 {
			return parent, 0, 0, errors.New("PURPOSE_SOURCE_UNSUPPORTED: 仅支持独立硬盘、GPT分区或真实未分配范围")
		}
		var ok bool
		parent, ok = s.Resource(r.Parents[0])
		if !ok || (parent.Kind != "disk" && parent.Kind != "md") {
			return parent, 0, 0, errors.New("PURPOSE_PHYSICAL_SOURCE_REQUIRED")
		}
	}
	if issue := inventory.MDLayoutIssue(parent); issue != "" {
		return parent, 0, 0, errors.New(issue)
	}
	size, e1 := quantity(parent.Capacity.BlockBytes)
	sector, e2 := number(parent.Details["logicalSectorBytes"])
	if e1 != nil || e2 != nil || sector != 512 && sector != 4096 || size%sector != 0 || size < 16*alignment || size > 1<<44 {
		return parent, 0, 0, errors.New("PURPOSE_GEOMETRY_UNVALIDATED: 仅开放已验证的512/4096逻辑扇区及16 TiB以内来源")
	}
	return parent, size, sector, nil
}
func selectedBounds(r inventory.Resource, sector uint64) (ext4.Bounds, error) {
	if r.Extent == nil {
		return ext4.Bounds{}, errors.New("PURPOSE_RANGE_UNKNOWN")
	}
	start, e1 := number(r.Extent.StartSector)
	length, e2 := number(r.Extent.LengthSectors)
	actual, e3 := number(r.Extent.LogicalSectorBytes)
	if e1 != nil || e2 != nil || e3 != nil || actual != sector || length == 0 || start > ^uint64(0)-(length-1) {
		return ext4.Bounds{}, errors.New("PURPOSE_RANGE_INVALID")
	}
	if r.Kind == "partition" {
		ks, e1 := number(r.Details["kernelStart512"])
		kl, e2 := number(r.Details["kernelLength512"])
		size, e3 := quantity(r.Capacity.BlockBytes)
		if r.Details["kernelRangeState"] != "fresh" || e1 != nil || e2 != nil || e3 != nil || ks > ^uint64(0)/512 || kl > ^uint64(0)/512 || start > ^uint64(0)/sector || length > ^uint64(0)/sector || ks*512 != start*sector || kl*512 != length*sector || size != length*sector {
			return ext4.Bounds{}, errors.New("PURPOSE_KERNEL_RANGE_MISMATCH")
		}
	}
	return ext4.Bounds{Start: start, End: start + length - 1}, nil
}
func descendants(s inventory.Snapshot, id string) []inventory.Resource {
	ids := map[string]bool{id: true}
	for changed := true; changed; {
		changed = false
		for _, r := range s.Resources {
			if ids[r.ID] {
				continue
			}
			for _, parent := range r.Parents {
				if ids[parent] {
					ids[r.ID] = true
					changed = true
					break
				}
			}
		}
	}
	result := []inventory.Resource{}
	for _, r := range s.Resources {
		if ids[r.ID] {
			result = append(result, r)
		}
	}
	return result
}
func initialGuard(p Parameters) writeguard.Request {
	return writeguard.Request{Action: "purpose-layout", Targets: []writeguard.Target{{ID: p.Source.ID, Mode: "erase"}}, Capabilities: p.Capabilities}
}
func checkedUses(uses []Use) ([]Use, error) {
	if len(uses) == 0 || len(uses) > 3 {
		return nil, errors.New("PURPOSE_USES_REQUIRED")
	}
	result := append([]Use(nil), uses...)
	seen := map[string]bool{}
	for _, use := range result {
		if _, ok := roleOrder[use.Purpose]; !ok || seen[use.Purpose] || use.Remaining && use.Bytes != "" || !use.Remaining && use.Bytes == "" {
			return nil, errors.New("PURPOSE_TEMPLATE_INVALID: 用途不能重复，全部剩余空间与固定容量分别选择")
		}
		seen[use.Purpose] = true
	}
	sort.Slice(result, func(i, j int) bool { return roleOrder[result[i].Purpose] < roleOrder[result[j].Purpose] })
	for i, use := range result {
		if use.Remaining && i != len(result)-1 {
			return nil, errors.New("PURPOSE_REMAINING_LAST: 全部剩余空间只能分给最后一种用途")
		}
	}
	return result, nil
}

func (m *Service) compile(ctx context.Context, s inventory.Snapshot, draft Draft, strict bool) (Parameters, Preview, error) {
	p := Parameters{OldUUIDs: []string{}, Parts: []Part{}, Capabilities: []string{"partition"}}
	preview := Preview{Metadata: []inventory.Extent{}, Preserved: []inventory.Resource{}, Parts: []Part{}, BlockedReasons: []inventory.Reason{}, Steps: []string{"重新核对整份用途布局", "仅修改已确认GPT范围并核对旁分区", "清除新分区旧签名（不是安全擦除）", "准备系统应用池", "最后准备普通EXT4文件区并按UUID挂载"}}
	if draft.Kind != "prepare-purpose-layout" || draft.KeepExisting {
		return p, preview, errors.New("PURPOSE_TEMPLATE_INVALID")
	}
	uses, err := checkedUses(draft.Uses)
	if err != nil {
		return p, preview, err
	}
	r, err := selectedBlock(s, draft.ResourceID)
	if err != nil {
		return p, preview, err
	}
	parent, size, sector, err := sourceGeometry(s, r)
	if err != nil {
		return p, preview, err
	}
	p.Source, p.Parent, p.Sector, p.MountPoint = r, parent, sector, strings.TrimSpace(draft.MountPoint)
	if !fresh(s, "applications") || s.UsageRevision == "" || inventory.UsageRevision(s.UsageFacts) != s.UsageRevision {
		return p, preview, errors.New("PURPOSE_USAGE_UNKNOWN: 应用与挂载引用尚未核实")
	}
	p.Usage = append([]inventory.UsageFact(nil), s.UsageFacts...)
	p.UsageRevision = s.UsageRevision
	p.Original = descendants(s, r.ID)
	for _, fact := range p.Usage {
		if fact.Kind != "fstab" || fact.Device == "" || fact.UUID != "" {
			continue
		}
		for _, resource := range p.Original {
			if resource.Kind == "unallocated-range" {
				continue
			}
			if fact.Device == resource.CurrentPath || fact.DeviceKey != "" && fact.DeviceKey == resource.Details["majorMinor"] {
				return p, preview, errors.New("PURPOSE_DEVICE_MOUNT_REFERENCE: 所选范围有按设备名保存的挂载配置，请先改为唯一UUID并核对来源")
			}
		}
	}
	for _, resource := range p.Original {
		if resource.Kind == "filesystem" {
			if resource.Identity.UUID == "" || !resource.Identity.Reliable {
				return p, preview, errors.New("PURPOSE_FILESYSTEM_IDENTITY_UNKNOWN")
			}
			p.OldUUIDs = append(p.OldUUIDs, resource.Identity.UUID)
		}
	}
	entrySectors := uint64(128*128) / sector
	available := ext4.Bounds{Start: 2 + entrySectors, End: size/sector - 2 - entrySectors}
	freeSlots := []uint32{}
	if r.Kind == "disk" {
		p.ResetDisk = true
		p.Clear = ext4.Bounds{Start: 0, End: size/sector - 1}
		for n := uint32(1); n <= 3; n++ {
			freeSlots = append(freeSlots, n)
		}
		preview.Metadata = []inventory.Extent{extent(ext4.Bounds{Start: 0, End: 1 + entrySectors}, sector), extent(ext4.Bounds{Start: size/sector - 1 - entrySectors, End: size/sector - 1}, sector)}
	} else {
		if parent.PartitionTable != "gpt" || !fresh(s, "ranges:"+parent.ID) {
			return p, preview, errors.New("PURPOSE_GPT_REQUIRED: 组合布局只在已核实的GPT范围内实施，不移动或缩小保留分区")
		}
		p.Clear, err = selectedBounds(r, sector)
		if err != nil {
			return p, preview, err
		}
		available = p.Clear
		if strict {
			table, e := m.blocks.GPT(ctx, parent)
			if e != nil {
				return p, preview, e
			}
			if table.Count != 128 || table.EntrySize != 128 {
				return p, preview, errors.New("PURPOSE_GPT_LAYOUT_UNVALIDATED: 组合用途仅开放已验证的标准128-entry GPT；已有存储保留可查看")
			}
			p.Before = table
			p.BeforeEntries = append([]byte(nil), table.Entries...)
			if p.Clear.Start < table.First || p.Clear.End > table.Last {
				return p, preview, errors.New("PURPOSE_GPT_RANGE_CHANGED")
			}
			parts, e := table.Partitions()
			if e != nil {
				return p, preview, e
			}
			occupied := map[uint32]bool{}
			for _, part := range parts {
				if r.Kind == "partition" && part.UUID == r.Identity.UUID {
					if part.Bounds != p.Clear {
						return p, preview, errors.New("PURPOSE_SELECTED_ENTRY_CHANGED")
					}
					p.ReplacedNumber = part.Number
					continue
				}
				if part.Bounds.Start <= p.Clear.End && part.Bounds.End >= p.Clear.Start {
					return p, preview, errors.New("PURPOSE_RANGE_OVERLAP")
				}
				occupied[part.Number] = true
			}
			if r.Kind == "partition" && p.ReplacedNumber == 0 {
				return p, preview, errors.New("PURPOSE_SELECTED_ENTRY_MISSING")
			}
			for n := uint32(1); n <= table.Count; n++ {
				if !occupied[n] {
					freeSlots = append(freeSlots, n)
				}
			}
			preview.Metadata = []inventory.Extent{extent(ext4.Bounds{Start: 0, End: table.EntryStart + entrySectors - 1}, sector), extent(ext4.Bounds{Start: table.BackupEntries, End: table.Total - 1}, sector)}
		} else {
			for n := uint32(1); n <= 3; n++ {
				freeSlots = append(freeSlots, n)
			}
		}
		for _, resource := range s.Resources {
			if resource.Kind == "partition" && len(resource.Parents) == 1 && resource.Parents[0] == parent.ID && resource.ID != r.ID {
				preview.Preserved = append(preview.Preserved, resource)
			}
		}
	}
	align := alignment / sector
	first := (available.Start + align - 1) / align * align
	last := (available.End + 1) / align * align
	if first >= last || len(freeSlots) < len(uses) {
		return p, preview, errors.New("PURPOSE_SPACE_OR_SLOT_INSUFFICIENT")
	}
	nonce, err := newID()
	if err != nil {
		return p, preview, err
	}
	cursor := first
	caps := map[string]bool{"partition": true}
	for i, use := range uses {
		bytes := (last - cursor) * sector
		if !use.Remaining {
			bytes, err = number(use.Bytes)
			if err != nil {
				return p, preview, err
			}
			if bytes == 0 || bytes%alignment != 0 || bytes/sector > last-cursor {
				return p, preview, errors.New("PURPOSE_ALLOCATION_INVALID: 容量须按1 MiB对齐且不能超过真实可分配范围")
			}
		}
		minimum := uint64(16) * alignment
		if use.Purpose != "files" {
			minimum = 256 * alignment
		}
		if bytes < minimum {
			return p, preview, fmt.Errorf("PURPOSE_ALLOCATION_TOO_SMALL: %s 对齐后至少需要%d MiB", use.Purpose, minimum/alignment)
		}
		part := Part{Purpose: use.Purpose, Number: freeSlots[i], Name: "qs_" + use.Purpose + "_" + nonce, Bounds: ext4.Bounds{Start: cursor, End: cursor + bytes/sector - 1}, Bytes: bytes}
		if use.Purpose == "files" {
			if !strings.HasPrefix(p.MountPoint, "/mnt/") || p.MountPoint == "/mnt/" {
				return p, preview, errors.New("PURPOSE_MOUNT_REQUIRED: 普通文件区挂载位置须位于/mnt下")
			}
			for _, fact := range p.Usage {
				if fact.Kind == "app" && (fact.Path == p.MountPoint || strings.HasPrefix(fact.Path, p.MountPoint+"/")) {
					return p, preview, errors.New("PURPOSE_APPLICATION_PATH: 此挂载位置包含已配置应用路径，请先从归属模块处理，不隐式接入应用")
				}
			}
			for _, cap := range []string{"ext4", "mount", "ext4-mount", "persistent-mount"} {
				caps[cap] = true
			}
			part.FSUUID, err = newFSUUID()
			if err != nil {
				return p, preview, err
			}
			if strict {
				if err = m.blocks.ValidateFormat(ctx, bytes); err != nil {
					return p, preview, err
				}
				if err = writeguard.ValidateMountDestination(s, r.CurrentPath, p.MountPoint); err != nil {
					return p, preview, err
				}
				if err = m.blocks.CheckMount(ctx, ext4.MountIntent{UUID: part.FSUUID, Target: p.MountPoint, ReplacedUUIDs: p.OldUUIDs}); err != nil {
					return p, preview, err
				}
			}
		} else {
			for _, cap := range []string{"lvm", "thin", "thin-check", "thin-size"} {
				caps[cap] = true
			}
			if use.Purpose == "host" {
				if m.hosts == nil {
					preview.BlockedReasons = append(preview.BlockedReasons, inventory.Reason{Code: "HOST_RECEIVER_NOT_READY", Message: "请先完成LightHost管理目录接收"})
				} else if e := m.hosts.Ready(ctx); e != nil {
					preview.BlockedReasons = append(preview.BlockedReasons, inventory.Reason{Code: "HOST_RECEIVER_NOT_READY", Message: e.Error()})
				}
			}
			id := nonce + "_" + use.Purpose
			part.Pool = ownership.Pool{ID: id, Tag: "quickstart." + id, VGName: "qs_" + id, PoolName: "apps", State: "preparing"}
			if use.Purpose == "host" {
				sum := sha256.Sum256([]byte(part.Name))
				part.Pool.VGName = "qs_host_" + hex.EncodeToString(sum[:8])
				part.Pool.PoolName = part.Pool.VGName
			}
		}
		cursor = part.Bounds.End + 1
		p.Parts = append(p.Parts, part)
	}
	if !caps["ext4"] && p.MountPoint != "" {
		return p, preview, errors.New("PURPOSE_UNUSED_MOUNT_ARGUMENT")
	}
	for key := range caps {
		p.Capabilities = append(p.Capabilities, key)
	}
	sort.Strings(p.Capabilities)
	p.Capabilities = unique(p.Capabilities)
	for _, feature := range p.Capabilities {
		if !s.Has(feature) {
			message := "所需能力未就绪：" + feature
			code := "CAPABILITY_UNAVAILABLE"
			for _, cap := range s.Capabilities {
				if cap.Feature == feature {
					message, code = cap.Message, cap.ReasonCode
				}
			}
			preview.BlockedReasons = append(preview.BlockedReasons, inventory.Reason{Code: code, Message: message})
		}
	}
	if caps["lvm"] && m.apps == nil {
		preview.BlockedReasons = append(preview.BlockedReasons, inventory.Reason{Code: "APPLICATION_STORAGE_NOT_READY", Message: "系统应用存储尚未完成接入"})
	}
	if strict && m.apps != nil && s.Has("lvm") && s.Has("thin") && s.Has("thin-check") && s.Has("thin-size") {
		for i := range p.Parts {
			if p.Parts[i].Purpose != "apps" {
				continue
			}
			capacity, e := m.apps.PlanCapacity(ctx, p.Parts[i].Bytes)
			if e != nil {
				preview.BlockedReasons = append(preview.BlockedReasons, inventory.Reason{Code: "POOL_CAPACITY_UNKNOWN", Message: e.Error()})
			} else {
				p.Parts[i].PoolCapacity = &capacity
			}
		}
	}
	// Resource qualification is independent from missing optional tools, so even
	// a blocked read-only plan cannot disguise protected or foreign structures.
	guard := initialGuard(p)
	guard.Capabilities = nil
	check, err := writeguard.Evaluate(s, guard, true)
	if err != nil {
		return p, preview, err
	}
	if len(preview.BlockedReasons) == 0 {
		check, err = writeguard.Evaluate(s, initialGuard(p), true)
		if err != nil {
			return p, preview, err
		}
		p.ScopeFingerprint = check.Fingerprint
	}
	preview.Clear, preview.Parts, preview.Confirmation = extent(p.Clear, sector), p.Parts, parent.Name
	preview.UnusedBytes = fmt.Sprint((last - cursor) * sector)
	preview.AlignmentBytes = fmt.Sprint((available.End - available.Start + 1 - (last - first)) * sector)
	return p, preview, nil
}
func unique(values []string) []string {
	out := []string{}
	for _, s := range values {
		if len(out) == 0 || out[len(out)-1] != s {
			out = append(out, s)
		}
	}
	return out
}

func (m *Service) Preflight(ctx context.Context, draft Draft, allowed bool) (Preview, error) {
	if !allowed {
		return Preview{}, errors.New("PERMISSION_DENIED")
	}
	if draft.Kind != "prepare-purpose-layout" {
		return Preview{}, errors.New("PURPOSE_TEMPLATE_INVALID")
	}
	if draft.KeepExisting {
		uses, err := checkedUses(draft.Uses)
		if err != nil || len(uses) != 1 || uses[0].Purpose != "files" || !uses[0].Remaining || m.files == nil {
			return Preview{}, errors.New("PURPOSE_KEEP_EXISTING_ONLY: 保留已有文件只处理普通EXT4挂载，不重划空间或转换LVM")
		}
		prev, err := m.files.Preflight(ctx, []ext4.Draft{{Kind: "mount-existing-ext4", ResourceID: draft.ResourceID, MountPoint: draft.MountPoint}}, allowed)
		if err != nil {
			return Preview{}, err
		}
		return Preview{Plan: &prev.Plan, Parts: []Part{}, Preserved: prev.Plan.Check.Resources, Metadata: []inventory.Extent{}, Steps: prev.Steps, BlockedReasons: []inventory.Reason{}, Confirmation: prev.Confirmation, UnusedBytes: "0", AlignmentBytes: "0"}, nil
	}
	var preview Preview
	plan, err := m.tasks.PreflightBuild(ctx, allowed, func(s inventory.Snapshot) (writeguard.Request, error) {
		params, view, e := m.compile(ctx, s, draft, true)
		preview = view
		if e != nil {
			return writeguard.Request{}, e
		}
		if len(view.BlockedReasons) > 0 {
			return writeguard.Request{}, errBlocked
		}
		req := initialGuard(params)
		req.Parameters, e = json.Marshal(params)
		return req, e
	})
	if errors.Is(err, errBlocked) {
		return preview, nil
	}
	if err != nil {
		return Preview{}, err
	}
	preview.Plan = &plan
	return preview, nil
}

var errBlocked = errors.New("purpose preview is blocked")

func decode(plan execution.Plan) (Parameters, error) {
	var p Parameters
	if plan.Request.Action != "purpose-layout" {
		return p, errors.New("PURPOSE_PLAN_TYPE_MISMATCH")
	}
	if err := json.Unmarshal(plan.Request.Parameters, &p); err != nil {
		return p, err
	}
	if len(p.Parts) == 0 || len(p.Parts) > 3 || p.Sector != 512 && p.Sector != 4096 || p.Clear.End < p.Clear.Start {
		return p, errors.New("PURPOSE_SIGNED_TEMPLATE_INVALID")
	}
	p.Before.Entries = append([]byte(nil), p.BeforeEntries...)
	return p, nil
}
func (m *Service) Apply(ctx context.Context, plan execution.Plan, key, typed string, acknowledged, allowed bool) (execution.Task, error) {
	return m.ApplyWithOwnerSession(ctx, plan, key, typed, acknowledged, allowed, "")
}
func (m *Service) ApplyWithOwnerSession(ctx context.Context, plan execution.Plan, key, typed string, acknowledged, allowed bool, ownerSession string) (execution.Task, error) {
	if plan.Request.Action == "ordinary-ext4" && m.files != nil {
		return m.files.Apply(ctx, plan, key, typed, acknowledged, allowed)
	}
	p, err := decode(plan)
	if err != nil {
		return execution.Task{}, err
	}
	if !acknowledged || typed != p.Parent.Name {
		return execution.Task{}, errors.New("CONFIRMATION_REQUIRED: 核对清空范围及保留内容后输入所选硬盘名称")
	}
	steps := []execution.Step{{Name: "按已确认用途实施固定布局", Run: func(ctx context.Context) error {
		coordinator, ok := m.blocks.(hotplug.Coordinator)
		if !ok {
			return errors.New("HOTPLUG_MASK_UNAVAILABLE")
		}
		return hotplug.RunMasked(ctx, coordinator, filepath.Base(p.Parent.CurrentPath), func(ctx context.Context) error {
			return m.applyLayout(ctx, p, ownerSession)
		})
	}}, m.tasks.VerificationStep(plan.Check)}
	return m.tasks.Submit(ctx, plan, key, allowed, steps)
}
