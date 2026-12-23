package ext4

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sort"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
)

type EditorScope struct {
	RebuildGPT        bool   `json:"rebuildGPT,omitempty"`
	LegacyWholeDevice bool   `json:"legacyWholeDevice,omitempty"`
	DiskID            string `json:"diskId"`
	RangeID           string `json:"rangeId,omitempty"`
	Baseline          string `json:"baseline,omitempty"`
}
type EditorStatus struct {
	Scope       EditorScope          `json:"scope"`
	Ready       *execution.Plan      `json:"ready,omitempty"`
	Unmount     *Preview             `json:"unmount,omitempty"`
	Resources   []inventory.Resource `json:"resources"`
	Preparation []EditorPreparation  `json:"preparation"`
}

// EditorPreparation describes the next action for a verified editor scope.
// It never grants permission to apply; the signed plan is still required.
type EditorPreparation struct {
	ResourceID string `json:"resourceId"`
	State      string `json:"state"`
	ReasonCode string `json:"reasonCode,omitempty"`
}

func editorPreparation(scope EditorScope, resources []inventory.Resource) []EditorPreparation {
	mounted := map[string]bool{}
	for _, resource := range resources {
		if resource.Kind == "filesystem" && len(resource.Mounts) > 0 {
			for _, parent := range resource.Parents {
				mounted[parent] = true
			}
		}
	}
	result := []EditorPreparation{}
	for _, resource := range resources {
		if resource.Kind != "partition" && resource.Kind != "unallocated-range" && !(scope.LegacyWholeDevice && (resource.Kind == "disk" || resource.Kind == "md")) {
			continue
		}
		item := EditorPreparation{ResourceID: resource.ID, State: "ready"}
		if len(resource.Mounts) > 0 || mounted[resource.ID] {
			item.State = "needs-unmount"
			item.ReasonCode = "MOUNTED"
		}
		result = append(result, item)
	}
	return result
}

func (m *Service) SetMountNamer(namer func(context.Context, string) (string, error)) {
	m.mountName = namer
}
func (m *Service) RecommendedMount(ctx context.Context, id string) (string, error) {
	snapshot := m.reader.Snapshot(ctx, true)
	r, ok := snapshot.Resource(id)
	if !ok || r.ReadState != inventory.Fresh {
		return "", errors.New("SOURCE_UNKNOWN")
	}
	if !r.Identity.Reliable {
		block, err := blockFor(snapshot, r)
		if err != nil {
			return "", err
		}
		if block.Filesystem == "btrfs" || block.Filesystem == "exfat" || block.Filesystem == "ntfs" {
			_, err = writeguard.BindDataFilesystem(snapshot, block.ID)
		} else {
			_, err = writeguard.BindFilesystem(snapshot, block.ID)
		}
		if err != nil {
			return "", err
		}
	}
	if m.mountName == nil {
		return "", errors.New("MOUNT_NAME_UNAVAILABLE: 无法推荐目录，请手动设置 /mnt 下的目录")
	}
	source, err := m.mountNamingSource(ctx, snapshot, r)
	if err != nil {
		return "", err
	}
	path, err := m.mountName(ctx, source)
	if err != nil {
		return "", err
	}
	path = strings.TrimSpace(path)
	if err = mountPath(path); err != nil {
		return "", err
	}
	return path, nil
}

// mountNamingSource resolves the existing device or the next planned GPT node.
// It only reads the verified table; naming never reserves a slot or changes it.
func (m *Service) mountNamingSource(ctx context.Context, snapshot inventory.Snapshot, r inventory.Resource) (string, error) {
	block := r
	if r.Kind == "unallocated-range" {
		if len(r.Parents) != 1 {
			return "", errors.New("SOURCE_UNKNOWN")
		}
		parent, found := snapshot.Resource(r.Parents[0])
		if !found || (parent.Kind != "disk" && parent.Kind != "md") || parent.ReadState != inventory.Fresh || !parent.Identity.Reliable || inventory.MDLayoutIssue(parent) != "" {
			return "", errors.New("SOURCE_UNKNOWN")
		}
		block = parent
	}
	if (block.Kind != "disk" && block.Kind != "md") || block.Filesystem != "" || block.PartitionTable != "gpt" && block.PartitionTable != "" {
		return r.CurrentPath, nil
	}
	// A free range carries its existing disk path. Name the anticipated
	// partition using the same first free GPT slot and device-path rule as
	// the editor; never name it as a whole disk.
	table, err := m.editorTable(ctx, block)
	if err != nil {
		return "", err
	}
	number, err := table.nextNumber()
	if err != nil {
		return "", err
	}
	if number > editorPartitionLimit {
		return "", errors.New("GPT_TABLE_FULL")
	}
	return plannedSource(Operation{Kind: "create-ext4-in-range", Parent: block, Number: number}), nil
}

func (m *Service) editorScope(ctx context.Context, s inventory.Snapshot, scope EditorScope) (EditorScope, []inventory.Resource, writeguard.Request, error) {
	if scope.RebuildGPT && scope.LegacyWholeDevice {
		return scope, nil, writeguard.Request{}, errors.New("EDITOR_SCOPE_INVALID")
	}
	if scope.RebuildGPT {
		return m.editorMBRScope(ctx, s, scope)
	}
	req := writeguard.Request{Action: "ordinary-editor-ready"}
	disk, ok := s.Resource(scope.DiskID)
	if !ok || (disk.Kind != "disk" && disk.Kind != "md") {
		return scope, nil, req, errors.New("DISK_REQUIRED")
	}
	// An MD array is partitionable like a disk, but only while the assembled
	// array is healthy and idle. Its member devices remain separate RAID scope.
	if issue := inventory.MDLayoutIssue(disk); issue != "" {
		return scope, nil, req, errors.New(issue)
	}
	if _, _, err := geometry(disk); err != nil {
		return scope, nil, req, err
	}
	if disk.Filesystem != "" {
		if scope.LegacyWholeDevice {
			return m.editorLegacyWholeDeviceScope(ctx, s, scope, disk)
		}
		return scope, nil, req, errors.New("WHOLE_DEVICE_FILESYSTEM: 已有整盘文件系统，请使用保留文件挂载；暂不调整分区")
	}
	if scope.LegacyWholeDevice {
		return scope, nil, req, errors.New("LEGACY_WHOLE_DEVICE_REQUIRED: 当前硬盘不是旧版整盘文件系统")
	}
	if disk.Protected && scope.RangeID == "" {
		return scope, nil, req, errors.New("SYSTEM_SCOPE_REQUIRED: 系统盘只允许明确的独立普通范围")
	}
	if disk.PartitionTable != "gpt" && disk.PartitionTable != "" {
		return scope, nil, req, errors.New("EDITOR_TABLE_UNSUPPORTED: 当前调整要求已核实的 GPT；未知布局不能视为空盘")
	}
	if disk.PartitionTable != "" && !sourceFresh(s, "ranges:"+disk.ID) {
		return scope, nil, req, errors.New("RANGE_UNKNOWN")
	}
	if disk.Details["holdersState"] != "fresh" {
		return scope, nil, req, errors.New("OCCUPANCY_UNKNOWN: 硬盘映射检查未完成")
	}
	for _, c := range disk.Consumers {
		if strings.HasPrefix(c.ID, "holder:") {
			return scope, nil, req, errors.New("EDITOR_MANAGED_STRUCTURE: 硬盘仍被映射使用")
		}
	}
	table, err := m.editorTable(ctx, disk)
	if err != nil {
		return scope, nil, req, err
	}
	all := []inventory.Resource{disk}
	selected := map[string]bool{scope.DiskID: scope.RangeID == "", scope.RangeID: scope.RangeID != ""}
	for _, r := range s.Resources {
		if len(r.Parents) == 1 && r.Parents[0] == disk.ID && r.Kind == "partition" {
			all = append(all, r)
		}
	}
	parts, err := table.Partitions()
	if err != nil {
		return scope, nil, req, err
	}
	if len(parts) != len(all)-1 {
		return scope, nil, req, errors.New("KERNEL_LAYOUT_INCOMPLETE: 分区表与内核节点数量不一致")
	}
	for _, part := range parts {
		matched := false
		for _, r := range all[1:] {
			n, _ := integer(r.Details["partitionNumber"])
			b, e := boundsFor(r, table.Sector)
			if n == uint64(part.Number) && e == nil && b == part.Bounds && strings.EqualFold(r.Identity.UUID, part.UUID) {
				matched = true
				break
			}
		}
		if !matched {
			return scope, nil, req, errors.New("KERNEL_LAYOUT_INCOMPLETE: 分区表与内核范围不一致")
		}
	}
	if scope.RangeID != "" {
		r, ok := s.Resource(scope.RangeID)
		if !ok || len(r.Parents) != 1 || r.Parents[0] != disk.ID || (r.Kind != "partition" && r.Kind != "unallocated-range") {
			return scope, nil, req, errors.New("EDITOR_SCOPE_INVALID")
		}
	}
	resources := []inventory.Resource{}
	for _, r := range s.Resources {
		inside := selected[r.ID]
		for _, p := range r.Parents {
			if selected[p] {
				inside = true
			}
		}
		if !inside {
			continue
		}
		selected[r.ID] = true
		resources = append(resources, r)
		if r.Kind == "filesystem" || r.Kind == "unallocated-range" {
			continue
		}
		if r.Kind != "disk" && r.Kind != "md" && r.Kind != "partition" {
			return scope, nil, req, errors.New("EDITOR_MANAGED_STRUCTURE: 请从归属模块操作")
		}
		if r.Protected || r.ReadOnly || r.Owner == "incus" || r.Owner == "foreign" || (r.Filesystem != "" && r.Filesystem != "ext4" && r.Filesystem != "btrfs" && r.Filesystem != "exfat" && r.Filesystem != "ntfs") {
			return scope, nil, req, errors.New("EDITOR_PROTECTED: 所选范围受保护或包含未支持结构")
		}
		if r.Kind == "partition" {
			b, e := boundsFor(r, table.Sector)
			if e != nil {
				return scope, nil, req, e
			}
			n, e := integer(r.Details["partitionNumber"])
			if e != nil || n > uint64(table.Count) {
				return scope, nil, req, errors.New("PARTITION_NUMBER_UNKNOWN")
			}
			actual, e := table.bounds(uint32(n))
			if e != nil || actual != b {
				return scope, nil, req, errors.New("PARTITION_RANGE_CHANGED")
			}
			// EFI / BIOS boot / Linux swap are protected even when unmounted.
			kind := gptUUID(table.entry(uint32(n))[:16])
			if kind == "c12a7328-f81f-11d2-ba4b-00a0c93ec93b" || kind == "21686148-6449-6e6f-744e-656564454649" || kind == "0657fd6d-a4ab-43c4-84e5-0933c84b4f4f" {
				return scope, nil, req, errors.New("SYSTEM_PROTECTED: 引导或交换分区不可调整")
			}
		}
	}
	// A free range still needs a target for writeguard and identity binding.
	for _, fact := range s.UsageFacts {
		if fact.Kind != "fstab" || fact.Device == "" {
			continue
		}
		for _, r := range resources {
			if r.Kind == "unallocated-range" {
				continue
			}
			if fact.Device == r.CurrentPath || fact.DeviceKey != "" && fact.DeviceKey == r.Details["majorMinor"] {
				return scope, nil, req, errors.New("EDITOR_DEVICE_MOUNT_REFERENCE: 此范围仍按盘符配置挂载，请先改为唯一 UUID 后核对")
			}
		}
	}
	target := disk.ID
	if scope.RangeID != "" {
		target = scope.RangeID
	}
	req.Targets = []writeguard.Target{{ID: target, Mode: "unmount"}}
	if _, err = writeguard.Evaluate(s, req, true); err != nil {
		return scope, nil, req, err
	}
	// Layout identity excludes transient mount state but includes the complete
	// raw GPT, each partition identity, FS signature and UUID (not used bytes).
	type fact struct {
		ID       string
		Identity inventory.Identity
		FS, UUID string
	}
	facts := []fact{}
	for _, r := range all {
		facts = append(facts, fact{r.ID, r.Identity, r.Filesystem, r.Details["filesystemUUID"]})
	}
	sort.Slice(facts, func(i, j int) bool { return facts[i].ID < facts[j].ID })
	baseline := digest([]any{disk.Identity, disk.Capacity.BlockBytes, table.Digest, facts})
	if scope.Baseline != "" && scope.Baseline != baseline {
		return scope, nil, req, errors.New("EDITOR_SOURCE_CHANGED: 原布局或硬盘已改变，请退出并重新读取")
	}
	scope.Baseline = baseline
	if scope.RangeID != "" {
		resources = append(resources, disk)
	} // also detect raw parent handles, not sibling filesystem use.
	return scope, resources, req, nil
}

func (m *Service) editorLegacyWholeDeviceScope(ctx context.Context, s inventory.Snapshot, scope EditorScope, disk inventory.Resource) (EditorScope, []inventory.Resource, writeguard.Request, error) {
	req := writeguard.Request{Action: "ordinary-editor-ready"}
	if scope.RangeID != "" || disk.PartitionTable != "" || disk.Filesystem != "ext4" || disk.Protected || disk.ReadOnly || disk.Owner == "incus" || disk.Owner == "foreign" || disk.Details["holdersState"] != "fresh" {
		return scope, nil, req, errors.New("LEGACY_WHOLE_DEVICE_INVALID: 旧布局身份、占用或保护状态不允许转换")
	}
	if _, _, err := geometry(disk); err != nil {
		return scope, nil, req, err
	}
	resources := []inventory.Resource{disk}
	var fs *inventory.Resource
	for _, resource := range s.Resources {
		if len(resource.Parents) != 1 || resource.Parents[0] != disk.ID {
			continue
		}
		if resource.Kind != "filesystem" || fs != nil || resource.Filesystem != "ext4" || resource.CurrentPath != disk.CurrentPath || !resource.Identity.Reliable || resource.Identity.UUID == "" || resource.Identity.UUID != disk.Details["filesystemUUID"] {
			return scope, nil, req, errors.New("LEGACY_WHOLE_DEVICE_INVALID: 整盘文件系统事实不唯一或未核实")
		}
		copy := resource
		fs = &copy
		resources = append(resources, resource)
	}
	if fs == nil {
		return scope, nil, req, errors.New("LEGACY_WHOLE_DEVICE_INVALID: 未找到唯一的整盘文件系统")
	}
	for _, consumer := range append(append([]inventory.Consumer{}, disk.Consumers...), fs.Consumers...) {
		if strings.HasPrefix(consumer.ID, "holder:") || strings.HasPrefix(consumer.ID, "app:") || strings.HasPrefix(consumer.ID, "fstab-label:") {
			return scope, nil, req, errors.New("LEGACY_WHOLE_DEVICE_IN_USE: 请先从所属模块释放整盘文件系统")
		}
	}
	for _, fact := range s.UsageFacts {
		if fact.Kind == "fstab" && fact.Device != "" && (fact.Device == disk.CurrentPath || fact.DeviceKey != "" && fact.DeviceKey == disk.Details["majorMinor"]) {
			return scope, nil, req, errors.New("EDITOR_DEVICE_MOUNT_REFERENCE: 此硬盘仍按盘符配置挂载，请先改为唯一 UUID 后核对")
		}
	}
	table, err := m.editorTable(ctx, disk)
	if err != nil {
		return scope, nil, req, err
	}
	proof := &writeguard.WholeDeviceReplacement{DiskID: disk.ID, Type: "ext4", UUID: fs.Identity.UUID}
	req.Targets = []writeguard.Target{{ID: disk.ID, Mode: "unmount"}}
	req.WholeDeviceReplacement = proof
	if _, err = writeguard.Evaluate(s, req, true); err != nil {
		return scope, nil, req, err
	}
	baseline := digest([]any{disk.Identity, disk.Capacity.BlockBytes, table.Digest, disk.Filesystem, fs.Identity, fs.Revision})
	if scope.Baseline != "" && scope.Baseline != baseline {
		return scope, nil, req, errors.New("EDITOR_SOURCE_CHANGED: 原整盘文件系统或硬盘已改变，请退出并重新读取")
	}
	scope.Baseline = baseline
	return scope, resources, req, nil
}

func (m *Service) editorTable(ctx context.Context, disk inventory.Resource) (GPT, error) {
	if disk.PartitionTable == "" {
		// A whole-device EXT4 has no partition table, but it is not blank. Its
		// signature must be verified against the recorded UUID by LegacyTable;
		// EmptyTable deliberately rejects every filesystem signature. The
		// explicit LegacyWholeDevice scope and writeguard still decide whether
		// replacing this filesystem is allowed.
		if disk.Filesystem == "ext4" {
			probe, ok := m.provider.(legacyTableReader)
			if !ok {
				return GPT{}, errors.New("LEGACY_WHOLE_DEVICE_UNVERIFIED")
			}
			return probe.LegacyTable(ctx, disk)
		}
		probe, ok := m.provider.(blankReader)
		if !ok {
			return GPT{}, errors.New("EDITOR_EMPTY_UNVERIFIED")
		}
		return probe.EmptyTable(ctx, disk)
	}
	return m.provider.GPT(ctx, disk)
}

func (m *Service) editorIdle(ctx context.Context, resources []inventory.Resource, allowMounts bool) error {
	checker, ok := m.provider.(IdleChecker)
	if !ok {
		return errors.New("OCCUPANCY_UNKNOWN: 未接入可信占用检查，暂不能调整")
	}
	return checker.CheckIdle(ctx, resources, allowMounts)
}

// InspectEditor never unmounts or changes configuration. Mounted scopes return
// a separately signed, explicitly confirmed normal-unmount task preview.
func (m *Service) InspectEditor(ctx context.Context, scope EditorScope, allowed bool) (EditorStatus, error) {
	if !allowed {
		return EditorStatus{}, errors.New("PERMISSION_DENIED")
	}
	s := m.reader.Snapshot(ctx, true)
	scope, resources, req, err := m.editorScope(ctx, s, scope)
	if err != nil {
		return EditorStatus{}, err
	}
	if err = m.editorIdle(ctx, resources, true); err != nil {
		return EditorStatus{}, err
	}
	status := EditorStatus{Scope: scope, Resources: resources, Preparation: editorPreparation(scope, resources)}
	drafts := []Draft{}
	for _, r := range resources {
		if r.Kind == "filesystem" && len(r.Mounts) > 0 {
			kind := "unmount"
			if r.Filesystem == "btrfs" || r.Filesystem == "exfat" || r.Filesystem == "ntfs" {
				kind = "unmount-filesystem"
			}
			drafts = append(drafts, Draft{Kind: kind, ResourceID: r.ID})
		}
	}
	if len(drafts) > 0 {
		if !scope.RebuildGPT && len(drafts) > 1 && slices.ContainsFunc(drafts, func(d Draft) bool { return d.Kind == "unmount-filesystem" }) {
			// The preparation screen offers individual unmounts. A mixed batch
			// cannot be represented by one ordinary filesystem plan.
			return status, nil
		}
		var preview Preview
		var e error
		if scope.RebuildGPT {
			preview, e = m.preflightMBRUnmount(ctx, scope, allowed)
		} else if len(drafts) > 16 {
			preview, e = m.preflightEditorUnmount(ctx, scope, drafts, allowed)
		} else {
			preview, e = m.Preflight(ctx, drafts, allowed)
		}
		if e != nil {
			return status, e
		}
		status.Unmount = &preview
		return status, nil
	}
	if err = m.editorIdle(ctx, resources, false); err != nil {
		return status, err
	}
	req.Targets[0].Mode = "erase"
	if !scope.RebuildGPT {
		for _, resource := range resources {
			if resource.Kind == "partition" && (resource.Filesystem == "exfat" || resource.Filesystem == "ntfs") {
				req.Capabilities = append(req.Capabilities, "editor-data-erase")
				break
			}
		}
	}
	raw, _ := json.Marshal(scope)
	req.Parameters = raw
	p, err := m.tasks.Preflight(ctx, req, allowed)
	if err != nil {
		return status, err
	}
	status.Ready = &p
	return status, nil
}

func (m *Service) validateReady(ctx context.Context, plan execution.Plan, allowed bool) (EditorScope, error) {
	var scope EditorScope
	if plan.Request.Action != "ordinary-editor-ready" || json.Unmarshal(plan.Request.Parameters, &scope) != nil {
		return scope, errors.New("EDITOR_PREPARATION_REQUIRED")
	}
	if err := m.tasks.Validate(ctx, plan, allowed); err != nil {
		return scope, err
	}
	_, resources, _, err := m.editorScope(ctx, m.reader.Snapshot(ctx, true), scope)
	if err != nil {
		return scope, err
	}
	return scope, m.editorIdle(ctx, resources, false)
}
