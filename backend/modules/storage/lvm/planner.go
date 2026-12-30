package lvm

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/hotplug"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
)

type Draft struct {
	Kind           string `json:"kind"`
	ResourceID     string `json:"resourceId"`
	Purpose        string `json:"purpose,omitempty"`
	Bytes          string `json:"bytes,omitempty"`
	Name           string `json:"name,omitempty"`
	Initialization string `json:"initialization,omitempty"`
	MountPoint     string `json:"mountPoint,omitempty"`
	AutoMount      *bool  `json:"autoMount,omitempty"`
}
type Operation struct {
	Label            string             `json:"label,omitempty"`
	ReconcilesUUID   bool               `json:"reconcilesUUID,omitempty"`
	Kind             string             `json:"kind"`
	Source           inventory.Resource `json:"source"`
	ScopeFingerprint string             `json:"scopeFingerprint"`
	UsageRevision    string             `json:"usageRevision,omitempty"`
	GPTDigest        string             `json:"gptDigest,omitempty"`
	Pool             ownership.Pool     `json:"pool"`
	Policy           CapacityPolicy     `json:"policy"`
	Target           inventory.Resource `json:"target"`
	Filesystem       inventory.Resource `json:"filesystem"`
	Volume           ownership.Volume   `json:"volume"`
	TargetBytes      uint64             `json:"targetBytes,string"`
	RegistryDigest   string             `json:"registryDigest"`
	PoolLayout       []LVFact           `json:"poolLayout"`
}
type Parameters struct {
	Operations []Operation `json:"operations"`
}
type Preview struct {
	Plan         execution.Plan `json:"plan"`
	Steps        []string       `json:"steps"`
	Impacts      []string       `json:"impacts"`
	Confirmation string         `json:"confirmation"`
	Volume       *VolumePreview `json:"volume,omitempty"`
}
type VolumePreview struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	Initialization  string `json:"initialization"`
	MountPoint      string `json:"mountPoint,omitempty"`
	AutoMount       bool   `json:"autoMount"`
	Bytes           string `json:"bytes"`
	FilesystemReady bool   `json:"filesystemReady"`
	FSUUID          string `json:"fsUUID"`
}
type Service struct {
	reader       Reader
	tasks        *execution.Manager
	provider     Provider
	store        ownership.Store
	initialAlias func(context.Context, string, string, string) error
	volumeLabel  func(string, string) string
}

func New(reader Reader, tasks *execution.Manager, provider Provider, store ownership.Store) *Service {
	return &Service{reader: reader, tasks: tasks, provider: provider, store: store}
}

func (m *Service) SetInitialAlias(writer func(context.Context, string, string, string) error) {
	m.initialAlias = writer
}
func (m *Service) SetVolumeLabel(reader func(string, string) string) { m.volumeLabel = reader }

func fresh(s inventory.Snapshot, id string) bool {
	for _, source := range s.Sources {
		if source.ID == id {
			return source.ReadState == inventory.Fresh
		}
	}
	return false
}

// QualifiedSource validates physical range geometry only; ownership and write
// admission still belong to the caller's shared guard.
func QualifiedSource(s inventory.Snapshot, r inventory.Resource) (ownership.Source, error) {
	if r.Kind != "disk" && r.Kind != "partition" || r.Capacity.BlockBytes == nil || !r.Identity.Reliable {
		return ownership.Source{}, errors.New("LVM_SOURCE_UNSUPPORTED: 请先规划一个合格的独立物理范围")
	}
	proof := ownership.Source{Key: r.Identity.Key, Bytes: *r.Capacity.BlockBytes, Sector: r.Details["logicalSectorBytes"]}
	size, e1 := number(proof.Bytes)
	sector, e2 := number(proof.Sector)
	if e1 != nil || e2 != nil || size == 0 || sector != 512 && sector != 4096 || size%sector != 0 || r.Kind == "disk" && len(r.Parents) != 0 {
		return proof, errors.New("LVM_SOURCE_GEOMETRY_UNKNOWN")
	}
	if r.Kind == "partition" {
		if len(r.Parents) != 1 || r.Extent == nil || r.Details["kernelRangeState"] != "fresh" {
			return proof, errors.New("LVM_RANGE_UNKNOWN")
		}
		parent, ok := s.Resource(r.Parents[0])
		if !ok || (parent.Kind != "disk" && parent.Kind != "md") || inventory.MDLayoutIssue(parent) != "" || !parent.Identity.Reliable || parent.PartitionTable != "gpt" {
			return proof, errors.New("LVM_GPT_REQUIRED")
		}
		proof.ParentKey, proof.Start, proof.Length = parent.Identity.Key, r.Extent.StartSector, r.Extent.LengthSectors
		start, e1 := number(proof.Start)
		length, e2 := number(proof.Length)
		sector, e3 := number(proof.Sector)
		kernelStart, e4 := number(r.Details["kernelStart512"])
		kernelLength, e5 := number(r.Details["kernelLength512"])
		actual, e6 := blockBytes(r)
		if e1 != nil || e2 != nil || e3 != nil || e4 != nil || e5 != nil || e6 != nil || length == 0 || sector != 512 && sector != 4096 || start > ^uint64(0)/sector || length > ^uint64(0)/sector || kernelStart > ^uint64(0)/512 || kernelLength > ^uint64(0)/512 || actual != length*sector || kernelStart*512 != start*sector || kernelLength*512 != length*sector {
			return proof, errors.New("LVM_KERNEL_RANGE_MISMATCH")
		}
	}
	return proof, nil
}
func poolGuard(op Operation) writeguard.Request {
	if op.Kind == "recover-system-pool" {
		// A missing registry cannot satisfy pool-delete ownership checks. This
		// metadata-only recovery has its own strict domain proof and live recheck.
		return writeguard.Request{Action: "system-lvm", Targets: []writeguard.Target{{ID: op.Target.ID, Mode: "maintain"}}, Capabilities: []string{"lvm", "thin"}}
	}
	if op.Kind == "delete-system-pool" || op.Kind == "finish-delete-system-pool" {
		return writeguard.Request{Action: "system-lvm", Targets: []writeguard.Target{{ID: op.Target.ID, Mode: "pool-delete"}}, Capabilities: []string{"lvm", "thin"}}
	}
	if op.Kind != "create-system-pool" {
		mode := "pool-allocate"
		caps := []string{"lvm", "thin", "thin-check"}
		switch op.Kind {
		case "create-system-volume":
			if op.Volume.Initialization != "raw" {
				caps = append(caps, "ext4")
			}
		case "finish-system-volume", "initialize-system-volume":
			mode = "volume-initialize"
			if op.Volume.Initialization != "raw" && op.Filesystem.ID == "" {
				caps = append(caps, "ext4")
			}
			if mountsVolume(op) && op.Filesystem.ID != "" {
				mode = "mount"
			}
		case "mount-system-volume":
			mode = "mount"
		case "unmount-system-volume":
			mode = "unmount"
			caps = append(caps, "mount", "ext4-mount")
		case "grow-system-volume", "grow-system-filesystem":
			mode = "volume-grow"
			caps = append(caps, "ext4grow")
			if op.Kind == "grow-system-volume" {
				caps = append(caps, "lvm-file-lock")
			}
			if len(op.Filesystem.Mounts) > 0 {
				caps = append(caps, "ext4-online-grow")
			}
		case "release-system-volume-mount":
			mode = "volume-delete"
			caps = append(caps, "persistent-mount")
		case "delete-system-volume", "reformat-system-volume", "finish-reformat-system-volume":
			mode = "volume-delete"
			if op.Kind == "reformat-system-volume" {
				caps = append(caps, "ext4")
			}
		}
		if mountsVolume(op) {
			caps = append(caps, "mount", "ext4-mount", "persistent-mount")
		}
		return writeguard.Request{Action: "system-lvm", Targets: []writeguard.Target{{ID: op.Target.ID, Mode: mode}}, Capabilities: caps}
	}
	return writeguard.Request{Action: "system-lvm", Targets: []writeguard.Target{{ID: op.Source.ID, Mode: "erase"}}, Capabilities: []string{"lvm", "thin", "thin-check", "thin-size"}}
}
func (m *Service) compile(ctx context.Context, s inventory.Snapshot, drafts []Draft, strict bool) (writeguard.Request, []string, error) {
	req := writeguard.Request{Action: "system-lvm", Targets: []writeguard.Target{}, Capabilities: []string{"lvm", "thin", "thin-check", "thin-size"}}
	if len(drafts) != 1 {
		return req, nil, errors.New("LVM_PLAN_SIZE: 系统池初始化需为一个完整用途操作")
	}
	draft := drafts[0]
	if draft.Kind == "delete-system-pool" {
		return m.compileDeletePool(ctx, s, draft)
	}
	if draft.Kind == "finish-delete-system-pool" {
		return m.compileFinishDeletePool(s, draft)
	}
	if draft.Kind == "recover-system-pool" {
		return m.compileRecoverPool(s, draft)
	}
	if draft.Kind != "create-system-pool" {
		return m.compileVolume(ctx, s, draft, strict)
	}
	r, ok := s.Resource(draft.ResourceID)
	if !ok {
		return req, nil, errors.New("RESOURCE_MISSING")
	}
	proof, err := QualifiedSource(s, r)
	if err != nil {
		return req, nil, err
	}
	if r.Filesystem != "" || r.Details["pvUUID"] != "" || r.Kind == "disk" && r.PartitionTable != "" {
		return req, nil, errors.New("LVM_LAYOUT_REQUIRED: 现有结构不能直接接管；请通过用途布局明确保留与清空范围")
	}
	for _, child := range s.Resources {
		for _, parent := range child.Parents {
			if parent == r.ID {
				return req, nil, errors.New("LVM_SOURCE_NOT_EMPTY: 目标已有子结构，不能直接初始化")
			}
		}
	}
	if !fresh(s, "lvm") {
		return req, nil, errors.New("LVM_REPORT_UNKNOWN")
	}
	registry, _, err := m.store.Load()
	if err != nil {
		return req, nil, err
	}
	for _, p := range registry.Pools {
		if p.Source.Key == proof.Key {
			return req, nil, errors.New("LVM_INTENT_EXISTS: 此来源已有创建记录；请先查看原任务与实际结构，不重复初始化")
		}
	}
	var token [12]byte
	if _, err = rand.Read(token[:]); err != nil {
		return req, nil, err
	}
	id := hex.EncodeToString(token[:])
	p := ownership.Pool{ID: id, Source: proof, Tag: "quickstart." + id, VGName: "qs_" + id, PoolName: "apps", State: "preparing"}
	op := Operation{Kind: draft.Kind, Source: r, Pool: p}
	size, err := blockBytes(r)
	if err != nil {
		return req, nil, err
	}
	estimate := uint64(1)
	if strict {
		estimate, err = m.provider.MetadataBytes(ctx, size, chunkBytes, metadataMaxThins)
		if err != nil {
			return req, nil, err
		}
	}
	op.Policy, err = policy(size, estimate)
	if err != nil {
		return req, nil, err
	}
	if r.Kind == "partition" && strict {
		parent, _ := s.Resource(r.Parents[0])
		table, e := m.provider.GPT(ctx, parent)
		if e != nil {
			return req, nil, e
		}
		part, e1 := number(r.Details["partitionNumber"])
		start, e2 := number(proof.Start)
		length, e3 := number(proof.Length)
		if e1 != nil || e2 != nil || e3 != nil || part > 1<<32-1 {
			return req, nil, errors.New("LVM_PARTITION_NUMBER_UNKNOWN")
		}
		if e = table.CheckPartition(uint32(part), start, length, r.Identity.UUID); e != nil {
			return req, nil, e
		}
		op.GPTDigest = table.Digest
	}
	check, err := writeguard.Evaluate(s, poolGuard(op), true)
	if err != nil {
		return req, nil, err
	}
	op.ScopeFingerprint = check.Fingerprint
	req.Targets = poolGuard(op).Targets
	req.Parameters, err = json.Marshal(Parameters{Operations: []Operation{op}})
	return req, []string{fmt.Sprintf("仅初始化 %s 已确认范围；不接管外来VG，不接入应用", r.Name), fmt.Sprintf("池数据 %d 字节，元数据 %d 字节，备用元数据 %d 字节，VG维护余量 %d 字节", op.Policy.DataBytes, op.Policy.MetadataBytes, op.Policy.SpareBytes, op.Policy.VGReserveBytes), "失败保留已完成结构与任务，不自动回滚或重复初始化"}, err
}
func decode(plan execution.Plan) (Parameters, error) {
	var p Parameters
	if plan.Request.Action != "system-lvm" {
		return p, errors.New("LVM_PLAN_TYPE_MISMATCH")
	}
	if err := json.Unmarshal(plan.Request.Parameters, &p); err != nil {
		return p, err
	}
	if len(p.Operations) != 1 {
		return p, errors.New("LVM_SIGNED_OPERATIONS_INVALID")
	}
	switch p.Operations[0].Kind {
	case "create-system-pool", "recover-system-pool", "delete-system-pool", "finish-delete-system-pool", "create-system-volume", "grow-system-volume", "delete-system-volume", "grow-system-filesystem", "finish-system-volume", "initialize-system-volume", "mount-system-volume", "unmount-system-volume", "release-system-volume-mount", "reformat-system-volume", "finish-reformat-system-volume":
	default:
		return p, errors.New("LVM_SIGNED_OPERATIONS_INVALID")
	}
	return p, nil
}
func confirmation(p Parameters) string {
	names := []string{}
	for _, op := range p.Operations {
		if op.Volume.Purpose == "generic" {
			if op.Kind == "delete-system-volume" || op.Kind == "reformat-system-volume" {
				names = append(names, op.Label)
			}
			continue
		}
		if op.Kind == "create-system-pool" || op.Kind == "recover-system-pool" || op.Kind == "delete-system-pool" || op.Kind == "finish-delete-system-pool" {
			names = append(names, op.Source.Name)
		} else {
			names = append(names, op.Target.Name)
		}
	}
	return strings.Join(names, ", ")
}
func (m *Service) Preflight(ctx context.Context, drafts []Draft, allowed bool) (Preview, error) {
	var impacts []string
	plan, err := m.tasks.PreflightBuild(ctx, allowed, func(s inventory.Snapshot) (writeguard.Request, error) {
		var req writeguard.Request
		var e error
		req, impacts, e = m.compile(ctx, s, drafts, true)
		return req, e
	})
	if err != nil {
		return Preview{}, err
	}
	p, err := decode(plan)
	if err != nil {
		return Preview{}, err
	}
	steps := []string{"重新核对来源/范围与能力", "持久登记创建意图", "创建并核实PV UUID", "创建并核实系统VG UUID", "创建并核实thin数据/元数据/备用卷", "核实满池策略并完成所有权登记"}
	if p.Operations[0].Kind != "create-system-pool" {
		steps = volumeSteps(p.Operations[0].Kind)
	}
	if p.Operations[0].Kind == "delete-system-pool" {
		steps = []string{"再次核实来源与空池状态", "删除 thin 存储池", "删除专属 VG", "移除来源 PV 标记", "移除系统池归属登记"}
	}
	if p.Operations[0].Kind == "recover-system-pool" {
		steps = []string{"再次核实原 Quickstart 空池与实时 thin 状态", "恢复系统归属登记", "读取并核实恢复结果"}
	}
	if p.Operations[0].Kind == "finish-delete-system-pool" {
		steps = []string{"核实原任务与已删除的 thin 池", "删除专属 VG", "移除来源 PV 标记", "移除系统池归属登记"}
		if p.Operations[0].Target.Kind != "vg" {
			steps = []string{"核实原任务与已删除的 VG", "移除来源 PV 标记", "移除系统池归属登记"}
			if p.Operations[0].Source.Details["pvUUID"] == "" {
				steps = []string{"核实来源已无 PV 标记", "移除系统池归属登记"}
			}
		}
	}
	view := Preview{Plan: plan, Steps: steps, Impacts: impacts, Confirmation: confirmation(p)}
	op := p.Operations[0]
	if op.Volume.Purpose == "generic" {
		view.Steps = genericVolumeSteps(op)
		resultUUID := op.Volume.FSUUID
		if op.Kind == "reformat-system-volume" || op.Kind == "finish-reformat-system-volume" {
			resultUUID = op.Volume.PendingFSUUID
		}
		view.Volume = &VolumePreview{ID: op.Volume.ID, Name: op.Label, Initialization: op.Volume.Initialization, MountPoint: op.Volume.MountPoint, AutoMount: op.Volume.AutoMount, Bytes: fmt.Sprint(op.TargetBytes), FilesystemReady: op.Filesystem.ID != "", FSUUID: resultUUID}
	}
	return view, nil
}
func (m *Service) Apply(ctx context.Context, plan execution.Plan, key, typed string, acknowledged, allowed bool) (execution.Task, error) {
	p, err := decode(plan)
	if err != nil {
		return execution.Task{}, err
	}
	if !acknowledged || typed != confirmation(p) {
		return execution.Task{}, errors.New("CONFIRMATION_REQUIRED")
	}
	op := p.Operations[0]
	step := execution.Step{Name: "创建系统应用池并逐阶段核实", Run: func(ctx context.Context) error { return m.createPool(ctx, op) }}
	if op.Kind != "create-system-pool" {
		step = execution.Step{Name: "系统卷操作：" + op.Kind, Run: func(ctx context.Context) error { return m.volumeOperation(ctx, op) }}
	}
	if op.Kind == "delete-system-pool" || op.Kind == "finish-delete-system-pool" {
		step = execution.Step{Name: "删除空的系统存储池", Run: func(ctx context.Context) error { return m.deletePool(ctx, op) }}
	}
	if op.Kind == "recover-system-pool" {
		step = execution.Step{Name: "恢复空池归属登记", Run: func(ctx context.Context) error { return m.recoverPool(ctx, op) }}
	}
	if op.Kind == "create-system-pool" || op.Kind == "create-system-volume" || op.Kind == "initialize-system-volume" || op.Kind == "reformat-system-volume" || op.Kind == "finish-reformat-system-volume" {
		original := step.Run
		step.Run = func(ctx context.Context) error {
			coordinator, ok := m.provider.(hotplug.Coordinator)
			if !ok {
				return errors.New("HOTPLUG_MASK_UNAVAILABLE")
			}
			return hotplug.RunMasked(ctx, coordinator, filepath.Base(op.Source.CurrentPath), original)
		}
	}
	steps := []execution.Step{step, m.tasks.VerificationStep(plan.Check)}
	return m.tasks.Submit(ctx, plan, key, allowed, steps)
}
func (m *Service) Describe(s inventory.Snapshot) inventory.Snapshot {
	registered, _, registryErr := m.store.Load()
	for i := range s.Resources {
		r := s.Resources[i]
		if r.Kind != "disk" && r.Kind != "partition" && r.Kind != "vg" && r.Kind != "thin-pool" && r.Kind != "lv" {
			continue
		}
		if r.Kind == "lv" && r.Details["systemVolumeID"] == "" {
			continue
		}
		candidates := []Draft{{Kind: "create-system-pool", ResourceID: r.ID}}
		if r.Kind == "vg" {
			candidates = []Draft{{Kind: "finish-delete-system-pool", ResourceID: r.ID}}
		}
		if (r.Kind == "partition" || r.Kind == "disk") && registryErr == nil {
			if proof, err := QualifiedSource(s, r); err == nil {
				for _, pool := range registered.Pools {
					if _, exists := s.Resource("vg:" + pool.VGUUID); !exists && ownership.MatchesRegisteredSource(pool.Source, proof) {
						candidates = append(candidates, Draft{Kind: "finish-delete-system-pool", ResourceID: r.ID})
						break
					}
				}
			}
		}
		if r.Kind == "thin-pool" {
			if r.Details == nil {
				r.Details = map[string]string{}
				s.Resources[i].Details = r.Details
			}
			if available, err := m.availableVolumeBytes(s, r); err == nil {
				r.Details["systemVolumeAvailableBytes"] = available
			} else {
				delete(r.Details, "systemVolumeAvailableBytes")
			}
			candidates = []Draft{{Kind: "create-system-volume", ResourceID: r.ID, Name: "存储卷", Bytes: "16777216"}}
			candidates = append(candidates, Draft{Kind: "create-system-volume", ResourceID: r.ID, Name: "存储卷", Bytes: "16777216", Initialization: "raw"}, Draft{Kind: "create-system-volume", ResourceID: r.ID, Name: "存储卷", Bytes: "16777216", Initialization: "format"})
			candidates = append(candidates, Draft{Kind: "delete-system-pool", ResourceID: r.ID})
			if r.Owner == "unknown" && !fresh(s, "system-ownership") {
				candidates = append(candidates, Draft{Kind: "recover-system-pool", ResourceID: r.ID})
			}
		}
		if r.Kind == "lv" {
			if r.Details["systemVolumePurpose"] == "generic" {
				r.Details["systemVolumeRecommendedMount"] = defaultVolumeMount(r.Details["systemVolumeID"])
			}
			candidates = []Draft{{Kind: "delete-system-volume", ResourceID: r.ID}, {Kind: "finish-system-volume", ResourceID: r.ID}, {Kind: "grow-system-filesystem", ResourceID: r.ID}}
			if r.Details["systemVolumePurpose"] == "generic" {
				candidates = append(candidates, Draft{Kind: "initialize-system-volume", ResourceID: r.ID}, Draft{Kind: "mount-system-volume", ResourceID: r.ID}, Draft{Kind: "unmount-system-volume", ResourceID: r.ID}, Draft{Kind: "release-system-volume-mount", ResourceID: r.ID}, Draft{Kind: "reformat-system-volume", ResourceID: r.ID}, Draft{Kind: "finish-reformat-system-volume", ResourceID: r.ID})
				candidates = append(candidates, Draft{Kind: "initialize-system-volume", ResourceID: r.ID, Initialization: "format"})
			}
			if size, e := blockBytes(r); e == nil && size < 1<<44-extentBytes {
				candidates = append(candidates, Draft{Kind: "grow-system-volume", ResourceID: r.ID, Bytes: fmt.Sprint((size/extentBytes + 1) * extentBytes)})
			}
		}
		for _, candidate := range candidates {
			_, _, err := m.compile(context.Background(), s, []Draft{candidate}, false)
			op := inventory.Operation{Name: candidate.Kind, Allowed: err == nil, Reasons: []inventory.Reason{}}
			if candidate.Initialization != "" && (candidate.Kind == "create-system-volume" || candidate.Kind == "initialize-system-volume") {
				op.Name += "-" + candidate.Initialization
			}
			if err != nil {
				code := "LVM_UNAVAILABLE"
				if denial, ok := err.(*writeguard.Denial); ok {
					code = denial.Code
				}
				op.Reasons = append(op.Reasons, inventory.Reason{Code: code, Message: err.Error()})
			}
			s.Resources[i].Operations = append(s.Resources[i].Operations, op)
		}
	}
	return s
}
