package ext4

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
)

// Future partitions are logical ranges, never invented inventory resources.
type EditorDraft struct {
	ID            string `json:"id"`
	Kind          string `json:"kind"` // delete, release-whole, explicit MBR gpt rebuild, create, format
	ResourceID    string `json:"resourceId,omitempty"`
	StartSector   string `json:"startSector,omitempty"`
	Bytes         string `json:"bytes,omitempty"`
	MountPoint    string `json:"mountPoint,omitempty"` // empty requests backend naming
	Purpose       string `json:"purpose,omitempty"`    // files (default), apps, host, host-reserve
	AlignmentMiB  uint64 `json:"alignmentMiB,omitempty"`
	PartitionName string `json:"partitionName,omitempty"`
	NoMount       bool   `json:"noMount,omitempty"`
	AutoMount     *bool  `json:"autoMount,omitempty"`
	Filesystem    string `json:"filesystem,omitempty"`
	Ext4Journal   *bool  `json:"ext4Journal,omitempty"`
}
type EditorOperation struct {
	ID            string              `json:"id"`
	Kind          string              `json:"kind"`
	Original      *inventory.Resource `json:"original,omitempty"`
	Bounds        Bounds              `json:"bounds"`
	Bytes         string              `json:"bytes"`
	Number        uint32              `json:"number"`
	ExpectedPath  string              `json:"expectedPath"`
	MountPoint    string              `json:"mountPoint,omitempty"`
	FSUUID        string              `json:"fsUUID,omitempty"`
	OldUUIDs      []string            `json:"oldUUIDs"`
	DependsOn     []string            `json:"dependsOn"`
	Purpose       string              `json:"purpose"`
	Owner         *EditorOwnerSpec    `json:"owner,omitempty"`
	AlignmentMiB  uint64              `json:"alignmentMiB,omitempty"`
	PartitionName string              `json:"partitionName,omitempty"`
	NoMount       bool                `json:"noMount,omitempty"`
	AutoMount     *bool               `json:"autoMount,omitempty"`
	Filesystem    string              `json:"filesystem,omitempty"`
	Ext4Journal   bool                `json:"ext4Journal"`
	Residual      *EditorResidual     `json:"residual,omitempty"`
}

// EditorResidual is read-only evidence that a planned, currently unallocated
// range still starts with an old filesystem. It is signed into the reviewed
// plan so execution can reject changed or newly appeared signatures before the
// first partition-table write.
type EditorResidual struct {
	Bounds     Bounds `json:"bounds"`
	Filesystem string `json:"filesystem"`
	UUID       string `json:"uuid"`
}

type editorResidualProber interface {
	EditorResiduals(context.Context, inventory.Resource, []Bounds) ([]EditorResidual, error)
}

type EditorOwnerSpec struct {
	Purpose      string          `json:"purpose"`
	Capabilities []string        `json:"capabilities"`
	Payload      json.RawMessage `json:"payload"`
}

// Owner modules plan a logical byte budget, then receive a verified real node
// under the existing task lease. No fake inventory nodes or nested submissions.
type EditorOwners interface {
	PlanEditorUse(context.Context, inventory.Snapshot, string, uint64) (EditorOwnerSpec, error)
	PrepareEditorUse(context.Context, inventory.Snapshot, inventory.Resource, EditorOwnerSpec, string) error
}

func (m *Service) SetEditorOwners(owners EditorOwners) { m.editorOwners = owners }

// Signed execution bindings retain every editorFact input through its digest.
// Geometry and ancestry remain explicit for scope and deletion bookkeeping.
// Display resources belong to the preview, not a second copy in each binding.
type editorOriginal struct {
	ID               string            `json:"id"`
	Kind             string            `json:"kind"`
	Parents          []string          `json:"parents"`
	CurrentPath      string            `json:"currentPath"`
	Extent           *inventory.Extent `json:"extent,omitempty"`
	Fact             string            `json:"fact"`
	BlockBytes       *string           `json:"blockBytes,omitempty"`
	KernelRangeState string            `json:"kernelRangeState,omitempty"`
	KernelStart512   string            `json:"kernelStart512,omitempty"`
	KernelLength512  string            `json:"kernelLength512,omitempty"`
}

func originalResources(original []editorOriginal) []inventory.Resource {
	resources := make([]inventory.Resource, len(original))
	for i, r := range original {
		resources[i] = inventory.Resource{ID: r.ID, Kind: r.Kind, Parents: r.Parents, CurrentPath: r.CurrentPath, Extent: r.Extent, Capacity: inventory.Capacity{BlockBytes: r.BlockBytes}, Details: map[string]string{"kernelRangeState": r.KernelRangeState, "kernelStart512": r.KernelStart512, "kernelLength512": r.KernelLength512}}
	}
	return resources
}

type EditorParameters struct {
	BeforeMBR         *MBR                               `json:"beforeMBR,omitempty"`
	TargetGPT         *GPT                               `json:"targetGPT,omitempty"`
	Scope             EditorScope                        `json:"scope"`
	Parent            inventory.Resource                 `json:"parent"`
	Before            GPT                                `json:"before"`
	BeforeEntries     []byte                             `json:"beforeEntries"`
	Original          []editorOriginal                   `json:"original"`
	Usage             []inventory.UsageFact              `json:"usage"`
	UsageRevision     string                             `json:"usageRevision"`
	Operations        []EditorOperation                  `json:"operations"`
	LegacyWholeDevice *writeguard.WholeDeviceReplacement `json:"legacyWholeDevice,omitempty"`
}
type EditorPreview struct {
	RebuildGPT    bool                 `json:"rebuildGPT,omitempty"`
	Plan          execution.Plan       `json:"plan"`
	Operations    []EditorOperation    `json:"operations"`
	Preserved     []inventory.Resource `json:"preserved"`
	Confirmation  string               `json:"confirmation"`
	InitializeGPT bool                 `json:"initializeGPT"`
	Steps         []string             `json:"steps"`
}

var editorID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,40}$`)

const editorPartitionLimit = 128
const editorOperationLimit = 2 * editorPartitionLimit // reviewed deletions plus replacements

// Execution consumes the fixed identity/occupancy facts, geometry and UUIDs.
// UI actions, sampled filesystem usage and unrelated diagnostics are not part
// of editorFact. Do not duplicate them in every signed original and operation.
func editorResource(r inventory.Resource) inventory.Resource {
	r.Operations = []inventory.Operation{}
	r.Capacity = inventory.Capacity{BlockBytes: r.Capacity.BlockBytes}
	details := map[string]string{}
	for _, key := range []string{"holdersState", "kernelRangeState", "majorMinor", "logicalSectorBytes", "partitionNumber", "filesystemUUID", "kernelStart512", "kernelLength512", "partitionName", "displayAlias"} {
		if value, ok := r.Details[key]; ok {
			details[key] = value
		}
	}
	r.Details = details
	return r
}

type editorMountPolicy interface {
	EnsureNoAutoMount(context.Context, string, string) (bool, error)
	ConfigureMount(context.Context, string, string, bool) error
	CheckFstabMode(context.Context, string, string, bool) error
	CheckNoPendingFstab(context.Context) error
}

type editorDataMountPolicy interface {
	EnsureNoAutoMountFilesystem(context.Context, string, string, string) (bool, error)
}

func overlaps(a, b Bounds) bool { return a.Start <= b.End && b.Start <= a.End }
func inside(a, b Bounds) bool   { return a.Start >= b.Start && a.End <= b.End }

// GPT names occupy at most 36 UTF-16 code units. They are display metadata,
// never filesystem labels, directory names, or command fragments.
func partitionName(value string) (string, error) {
	if !utf8.ValidString(value) || strings.IndexFunc(value, unicode.IsControl) >= 0 {
		return "", errors.New("EDITOR_PARTITION_NAME_INVALID: 分区名称不能包含控制字符或无效字符")
	}
	value = strings.TrimSpace(value)
	if len(utf16.Encode([]rune(value))) > 36 {
		return "", errors.New("EDITOR_PARTITION_NAME_TOO_LONG: GPT 分区名称最多36个长度单位")
	}
	return value, nil
}

func (m *Service) compileEditor(ctx context.Context, s inventory.Snapshot, scope EditorScope, drafts []EditorDraft) (EditorParameters, []inventory.Resource, error) {
	p := EditorParameters{Scope: scope, Usage: s.UsageFacts, UsageRevision: s.UsageRevision, Operations: []EditorOperation{}}
	if len(drafts) == 0 || len(drafts) > editorOperationLimit {
		return p, nil, errors.New("EDITOR_PLAN_SIZE: 每份方案需要1–256项调整，最多128个分区")
	}
	checked, _, scopeGuard, err := m.editorScope(ctx, s, scope)
	if err != nil {
		return p, nil, err
	}
	p.Scope = checked
	p.Parent, _ = s.Resource(scope.DiskID)
	p.LegacyWholeDevice = scopeGuard.WholeDeviceReplacement
	layout := GPT{}
	if scope.RebuildGPT {
		probe, ok := m.provider.(mbrReader)
		if !ok {
			return p, nil, errors.New("MBR_SOURCE_UNVERIFIED")
		}
		source, e := probe.MBR(ctx, p.Parent)
		if e != nil || scopeGuard.MBRRebuild == nil || source.Digest != scopeGuard.MBRRebuild.Digest {
			return p, nil, errors.New("MBR_SOURCE_CHANGED")
		}
		if _, e = checkMBRRebuild(s, p.Parent, source, false); e != nil {
			return p, nil, e
		}
		p.BeforeMBR = &source
		layout = plannedRebuildGPT(source)
		p.TargetGPT = &layout
		if err = validateMBRDrafts(s, p.Parent.ID, drafts); err != nil {
			return p, nil, err
		}
	} else {
		p.Before, err = m.editorTable(ctx, p.Parent)
		if err != nil {
			return p, nil, err
		}
		p.BeforeEntries = append([]byte(nil), p.Before.Entries...)
		layout = p.Before
	}
	if !sourceFresh(s, "applications") || s.UsageRevision == "" || inventory.UsageRevision(s.UsageFacts) != s.UsageRevision {
		return p, nil, errors.New("EDITOR_USAGE_UNKNOWN")
	}
	// Keep original facts for expected transitions and untouched sibling checks.
	original := editorSubtree(s, p.Parent.ID)
	for _, r := range original {
		p.Original = append(p.Original, editorOriginal{ID: r.ID, Kind: r.Kind, Parents: r.Parents, CurrentPath: r.CurrentPath, Extent: r.Extent, Fact: editorFact(r), BlockBytes: r.Capacity.BlockBytes, KernelRangeState: r.Details["kernelRangeState"], KernelStart512: r.Details["kernelStart512"], KernelLength512: r.Details["kernelLength512"]})
	}
	window := Bounds{layout.First, layout.Last}
	if p.BeforeMBR != nil {
		window = Bounds{4 * 1024 * 1024 / layout.Sector, layout.Total - 4*1024*1024/layout.Sector - 1}
	}
	if scope.RangeID != "" {
		r, _ := s.Resource(scope.RangeID)
		window, err = boundsFor(r, layout.Sector)
		if err != nil {
			return p, nil, err
		}
	}
	seen := map[string]bool{}
	targets := map[string]bool{}
	deleted := map[uint32]EditorOperation{}
	legacyReleaseID := ""
	policyChecked := false
	// Deletions free only explicitly reviewed extents; creation order does not
	// make destructive writes happen during editing or preflight.
	for _, d := range drafts {
		if !editorID.MatchString(d.ID) || seen[d.ID] {
			return p, nil, errors.New("EDITOR_DRAFT_ID_INVALID")
		}
		seen[d.ID] = true
		if d.AutoMount != nil && (d.Kind != "create" && d.Kind != "format" || d.NoMount || d.Purpose != "" && d.Purpose != "files") {
			return p, nil, errors.New("MOUNT_POLICY_SCOPE_INVALID")
		}
		if d.Kind == "gpt" && p.BeforeMBR != nil {
			continue
		}
		if d.Kind == "release-whole" {
			if !scope.LegacyWholeDevice || legacyReleaseID != "" || d.ResourceID != "" || d.StartSector != "" || d.Bytes != "" || d.MountPoint != "" || d.Purpose != "" || d.AlignmentMiB != 0 || d.PartitionName != "" || d.NoMount || d.AutoMount != nil || d.Filesystem != "" || d.Ext4Journal != nil || p.LegacyWholeDevice == nil {
				return p, nil, errors.New("LEGACY_RELEASE_INVALID")
			}
			legacyReleaseID = d.ID
			original := editorResource(p.Parent)
			p.Operations = append(p.Operations, EditorOperation{ID: d.ID, Kind: d.Kind, Original: &original, Bounds: window, Bytes: fmt.Sprint((window.End - window.Start + 1) * layout.Sector), ExpectedPath: p.Parent.CurrentPath, OldUUIDs: []string{p.LegacyWholeDevice.UUID}, DependsOn: []string{}})
			continue
		}
		if d.Kind != "delete" && d.Kind != "format" && d.Kind != "create" {
			return p, nil, errors.New("EDITOR_OPERATION_UNSUPPORTED")
		}
		if d.Purpose != "" && d.Purpose != "files" && d.Purpose != "apps" && d.Purpose != "host" && d.Purpose != "host-reserve" {
			return p, nil, errors.New("EDITOR_PURPOSE_INVALID")
		}
		if d.Kind != "create" && d.Purpose != "" && d.Purpose != "files" {
			return p, nil, errors.New("EDITOR_PURPOSE_REQUIRES_NEW_PARTITION")
		}
		if d.Kind != "create" && (d.AlignmentMiB != 0 || d.PartitionName != "") || d.Kind == "delete" && d.NoMount {
			return p, nil, errors.New("EDITOR_UNUSED_ARGUMENT")
		}
		if d.Kind == "create" {
			if d.ResourceID != "" {
				return p, nil, errors.New("EDITOR_FUTURE_RESOURCE_INVALID")
			}
			continue
		}
		r, ok := s.Resource(d.ResourceID)
		if !ok || r.Kind != "partition" || len(r.Parents) != 1 || r.Parents[0] != p.Parent.ID || targets[r.ID] {
			return p, nil, errors.New("EDITOR_TARGET_INVALID")
		}
		targets[r.ID] = true
		b, e := boundsFor(r, layout.Sector)
		if e != nil {
			return p, nil, e
		}
		if p.BeforeMBR == nil && !inside(b, window) {
			return p, nil, errors.New("EDITOR_OUTSIDE_SCOPE")
		}
		guard := writeguard.Request{Action: "ordinary-editor-layout", Targets: []writeguard.Target{{ID: r.ID, Mode: "erase"}}}
		guard.MBRRebuild = scopeGuard.MBRRebuild
		if p.BeforeMBR == nil && (r.Filesystem == "exfat" || r.Filesystem == "ntfs") {
			guard.Capabilities = []string{"editor-data-erase"}
		}
		if _, e = writeguard.Evaluate(s, guard, true); e != nil {
			return p, nil, e
		}
		n, _ := integer(r.Details["partitionNumber"])
		original := editorResource(r)
		op := EditorOperation{ID: d.ID, Kind: d.Kind, Original: &original, Bounds: b, Bytes: fmt.Sprint((b.End - b.Start + 1) * layout.Sector), Number: uint32(n), ExpectedPath: r.CurrentPath, OldUUIDs: []string{}, DependsOn: []string{}}
		if fs, ok := filesystem(s, r); ok {
			if fs.Identity.UUID == "" || !fs.Identity.Reliable {
				return p, nil, errors.New("EDITOR_FILESYSTEM_UNKNOWN")
			}
			op.OldUUIDs = append(op.OldUUIDs, fs.Identity.UUID)
		}
		if d.Kind == "delete" {
			if d.StartSector != "" || d.Bytes != "" || d.MountPoint != "" {
				return p, nil, errors.New("EDITOR_UNUSED_ARGUMENT")
			}
			deleted[op.Number] = op
			p.Operations = append(p.Operations, op)
		}
	}
	occupied := map[uint32]Bounds{}
	if p.BeforeMBR != nil {
		for _, d := range drafts {
			if d.Kind == "gpt" {
				p.Operations = append(p.Operations, EditorOperation{ID: d.ID, Kind: "gpt", Bounds: window, Bytes: fmt.Sprint((window.End - window.Start + 1) * layout.Sector), ExpectedPath: p.Parent.CurrentPath, OldUUIDs: []string{}, DependsOn: []string{}})
			}
		}
	}
	parts, _ := layout.Partitions()
	for _, part := range parts {
		if _, ok := deleted[part.Number]; !ok {
			occupied[part.Number] = part.Bounds
		}
	}
	paths := []string{}
	for _, d := range drafts {
		if d.Kind == "delete" || d.Kind == "gpt" || d.Kind == "release-whole" {
			continue
		}
		op := EditorOperation{ID: d.ID, Kind: d.Kind, NoMount: d.NoMount, AutoMount: d.AutoMount, Filesystem: d.Filesystem, Ext4Journal: true, OldUUIDs: []string{}, DependsOn: []string{}}
		op.Purpose = d.Purpose
		if op.Purpose == "" {
			op.Purpose = "files"
		}
		if op.Purpose == "host-reserve" {
			if d.Kind != "create" || d.Filesystem != "" || d.Ext4Journal != nil || d.MountPoint != "" || d.NoMount || d.AutoMount != nil || d.PartitionName != "" || p.BeforeMBR != nil || scope.LegacyWholeDevice {
				return p, nil, errors.New("EDITOR_HOST_RESERVE_INVALID: 仅允许在已核实的 GPT 空闲范围创建未格式化分区")
			}
		} else {
			op.Filesystem, err = editorFilesystem(op.Filesystem)
			if err != nil {
				return p, nil, err
			}
			if op.Filesystem == "none" && d.Kind != "format" {
				return p, nil, errors.New("EDITOR_CLEAR_REQUIRES_EXISTING_PARTITION")
			}
		}
		if d.Ext4Journal != nil {
			op.Ext4Journal = *d.Ext4Journal
		}
		if op.Filesystem != "ext4" && d.Ext4Journal != nil {
			return p, nil, errors.New("EDITOR_EXT4_OPTION_SCOPE_INVALID")
		}
		if d.Kind == "format" {
			if d.StartSector != "" || d.Bytes != "" {
				return p, nil, errors.New("EDITOR_UNUSED_ARGUMENT")
			}
			r, _ := s.Resource(d.ResourceID)
			original := editorResource(r)
			op.Original = &original
			op.Bounds, err = boundsFor(r, layout.Sector)
			n, _ := integer(r.Details["partitionNumber"])
			op.Number = uint32(n)
			op.ExpectedPath = r.CurrentPath
			if fs, ok := filesystem(s, r); ok {
				op.OldUUIDs = append(op.OldUUIDs, fs.Identity.UUID)
			}
		} else {
			// The confirmed A contract uses 4 MiB for both start and size.
			// Omission is normalized before signing; explicit obsolete grains
			// are rejected rather than silently changing the reviewed request.
			op.AlignmentMiB = d.AlignmentMiB
			if op.AlignmentMiB == 0 {
				op.AlignmentMiB = 4
			}
			if op.AlignmentMiB != 4 {
				return p, nil, errors.New("EDITOR_ALIGNMENT_UNSUPPORTED: 起点及容量须按4 MiB对齐")
			}
			op.PartitionName, err = partitionName(d.PartitionName)
			if err != nil {
				return p, nil, err
			}
			if op.Purpose == "host-reserve" {
				op.PartitionName = "LightHost reserved"
			}
			grain := op.AlignmentMiB * 1024 * 1024
			start, e1 := integer(d.StartSector)
			bytes, e2 := integer(d.Bytes)
			if e1 != nil || e2 != nil || bytes < 16*1024*1024 || bytes%grain != 0 || start%(grain/layout.Sector) != 0 || bytes/layout.Sector-1 > ^uint64(0)-start {
				return p, nil, errors.New("EDITOR_ALLOCATION_INVALID: 容量至少16 MiB，起点及容量须按4 MiB对齐")
			}
			op.Bounds = Bounds{start, start + bytes/layout.Sector - 1}
			if !inside(op.Bounds, window) {
				return p, nil, errors.New("EDITOR_OUTSIDE_SCOPE")
			}
			for _, b := range occupied {
				if overlaps(op.Bounds, b) {
					return p, nil, errors.New("EDITOR_RANGE_OVERLAP")
				}
			}
			if len(occupied) >= editorPartitionLimit {
				return p, nil, errors.New("GPT_TABLE_FULL: 最多安排128个分区")
			}
			for number := uint32(1); number <= min(layout.Count, editorPartitionLimit); number++ {
				if _, used := occupied[number]; !used {
					op.Number = number
					break
				}
			}
			if op.Number == 0 {
				return p, nil, errors.New("GPT_TABLE_FULL")
			}
			occupied[op.Number] = op.Bounds
			for _, del := range deleted {
				if overlaps(del.Bounds, op.Bounds) || del.Number == op.Number {
					op.DependsOn = append(op.DependsOn, del.ID)
					op.OldUUIDs = append(op.OldUUIDs, del.OldUUIDs...)
				}
			}
			if legacyReleaseID != "" {
				op.DependsOn = append(op.DependsOn, legacyReleaseID)
			}
			sort.Strings(op.DependsOn)
			op.ExpectedPath = plannedSource(Operation{Kind: "create-ext4-in-range", Parent: p.Parent, Number: op.Number})
		}
		bytes := (op.Bounds.End - op.Bounds.Start + 1) * layout.Sector
		op.Bytes = fmt.Sprint(bytes)
		if op.Kind == "format" && op.Filesystem == "none" {
			if op.Original == nil || op.Original.Filesystem != "btrfs" || len(op.OldUUIDs) != 1 || !d.NoMount || d.AutoMount != nil || d.MountPoint != "" || d.Ext4Journal != nil {
				return p, nil, errors.New("EDITOR_CLEAR_SCOPE_INVALID: 仅可清除已核实且已卸载的 Btrfs 分区，保留分区本身")
			}
			p.Operations = append(p.Operations, op)
			continue
		}
		if op.Purpose == "host-reserve" {
			if len(op.DependsOn) != 0 || len(op.OldUUIDs) != 0 {
				return p, nil, errors.New("EDITOR_HOST_RESERVE_NOT_EMPTY: 预留分区只能来自原有未分配空间")
			}
			if bytes < 256*1024*1024 {
				return p, nil, errors.New("EDITOR_HOST_RESERVE_TOO_SMALL: 预留给 LightHost 的分区至少需要 256 MiB")
			}
			p.Operations = append(p.Operations, op)
			continue
		}
		if op.Purpose != "files" {
			if d.MountPoint != "" {
				return p, nil, errors.New("EDITOR_OWNER_MOUNT_UNUSED")
			}
			if m.editorOwners == nil {
				return p, nil, errors.New("EDITOR_OWNER_UNAVAILABLE")
			}
			spec, e := m.editorOwners.PlanEditorUse(ctx, s, op.Purpose, bytes)
			if e != nil {
				return p, nil, e
			}
			op.Owner = &spec
			p.Operations = append(p.Operations, op)
			continue
		}
		if op.Filesystem == "ext4" && bytes/4096 >= 1<<32 {
			return p, nil, errors.New("EXT4_SIZE_UNVALIDATED")
		}
		if !filesystemCapabilityReady(s, op.Filesystem, !op.NoMount) {
			return p, nil, errors.New("EDITOR_FILESYSTEM_UNAVAILABLE: 所选文件系统的格式化或挂载能力当前不可用")
		}
		if err = validateEditorFilesystemSize(op.Filesystem, bytes); err != nil {
			return p, nil, err
		}
		if op.Filesystem == "ext4" {
			if err = m.provider.ValidateFormat(ctx, bytes); err != nil {
				return p, nil, err
			}
		}
		op.Bytes = fmt.Sprint(bytes)
		for attempt := 0; attempt < 16; attempt++ {
			op.FSUUID, err = newEditorFilesystemUUID(op.Filesystem)
			if err != nil {
				return p, nil, err
			}
			if !editorFilesystemUUIDInUse(s, p.Operations, op.FSUUID) {
				break
			}
			if attempt == 15 {
				return p, nil, errors.New("EDITOR_FILESYSTEM_UUID_COLLISION")
			}
		}
		op.MountPoint = strings.TrimSpace(d.MountPoint)
		if err = m.checkMountPolicy(ctx, op.AutoMount, !op.NoMount && op.Owner == nil, op.Original != nil && hasApps(s, *op.Original)); err != nil {
			return p, nil, err
		}
		if op.NoMount {
			if op.MountPoint != "" {
				return p, nil, errors.New("EDITOR_UNUSED_MOUNT_POINT")
			}
			if !policyChecked {
				policy, ok := m.provider.(editorMountPolicy)
				if !ok || m.mountName == nil {
					return p, nil, errors.New("EDITOR_NOAUTO_UNAVAILABLE: 无法核实禁止自动挂载的配置保护")
				}
				if err = policy.CheckNoPendingFstab(ctx); err != nil {
					return p, nil, err
				}
				policyChecked = true
			}
			p.Operations = append(p.Operations, op)
			continue
		}
		if op.MountPoint == "" {
			if m.mountName == nil {
				return p, nil, errors.New("MOUNT_NAME_UNAVAILABLE: 请手动设置 /mnt 下的目录")
			}
			op.MountPoint, err = m.mountName(ctx, op.ExpectedPath)
			op.MountPoint = strings.TrimSpace(op.MountPoint)
			if err != nil {
				return p, nil, err
			}
		}
		if err = mountPath(op.MountPoint); err != nil {
			return p, nil, err
		}
		for _, path := range paths {
			if path == op.MountPoint || strings.HasPrefix(path, op.MountPoint+"/") || strings.HasPrefix(op.MountPoint, path+"/") {
				return p, nil, errors.New("EDITOR_MOUNT_CONFLICT")
			}
		}
		paths = append(paths, op.MountPoint)
		if err = writeguard.ValidateMountDestination(s, op.ExpectedPath, op.MountPoint); err != nil {
			return p, nil, err
		}
		if err = m.provider.CheckMount(ctx, MountIntent{UUID: op.FSUUID, Source: op.ExpectedPath, Target: op.MountPoint, ReplacedUUIDs: op.OldUUIDs}); err != nil {
			return p, nil, err
		}
		p.Operations = append(p.Operations, op)
	}
	if scope.LegacyWholeDevice {
		creates := 0
		for _, op := range p.Operations {
			if op.Kind == "create" {
				creates++
			}
		}
		if legacyReleaseID == "" {
			return p, nil, errors.New("LEGACY_RELEASE_REQUIRED: 请先明确释放旧版整盘文件系统")
		}
		if creates == 0 {
			return p, nil, errors.New("LEGACY_PARTITION_REQUIRED: 释放旧布局后至少创建一个真实分区")
		}
	}
	if p.BeforeMBR == nil {
		bounds := editorResidualBounds(p.Operations)
		if len(bounds) > 0 {
			probe, ok := m.provider.(editorResidualProber)
			if !ok {
				return p, nil, errors.New("EDITOR_RESIDUAL_PROBE_UNAVAILABLE")
			}
			residuals, e := probe.EditorResiduals(ctx, p.Parent, bounds)
			if e != nil {
				return p, nil, e
			}
			byBounds, e := normalizeEditorResiduals(residuals, bounds)
			if e != nil {
				return p, nil, e
			}
			preservedUUIDs := map[string]bool{}
			for _, resource := range s.Resources {
				if resource.Kind != "filesystem" || resource.Identity.UUID == "" {
					continue
				}
				replaced := false
				for _, parent := range resource.Parents {
					if targets[parent] {
						replaced = true
						break
					}
				}
				if !replaced {
					preservedUUIDs[strings.ToLower(resource.Identity.UUID)] = true
				}
			}
			for _, residual := range byBounds {
				if preservedUUIDs[strings.ToLower(residual.UUID)] {
					return p, nil, errors.New("EDITOR_RESIDUAL_UUID_CONFLICT: 旧文件系统UUID与保留文件系统冲突")
				}
			}
			for i := range p.Operations {
				op := &p.Operations[i]
				if op.Kind != "create" {
					continue
				}
				if residual, exists := byBounds[op.Bounds]; exists {
					if op.Purpose == "host-reserve" {
						return p, nil, errors.New("EDITOR_HOST_RESERVE_RESIDUAL: 原范围存在旧文件系统，不能作为空白预留")
					}
					op.Residual = &residual
					if !contains(op.OldUUIDs, residual.UUID) {
						op.OldUUIDs = append(op.OldUUIDs, residual.UUID)
					}
				}
			}
		}
	}
	for _, op := range p.Operations {
		if len(op.OldUUIDs) == 0 {
			continue
		}
		if p.BeforeMBR != nil || op.Filesystem == "none" {
			if _, ok := m.provider.(editorDataMountPolicy); !ok {
				return p, nil, errors.New("EDITOR_NOAUTO_UNAVAILABLE")
			}
		}
		policy, ok := m.provider.(editorMountPolicy)
		if !ok || m.mountName == nil {
			return p, nil, errors.New("EDITOR_NOAUTO_UNAVAILABLE")
		}
		if !policyChecked {
			if err = policy.CheckNoPendingFstab(ctx); err != nil {
				return p, nil, err
			}
			policyChecked = true
		}
	}
	if p.BeforeMBR != nil {
		dependencies := []string{}
		for _, op := range p.Operations {
			if op.Kind == "delete" || op.Kind == "gpt" || op.Kind == "release-whole" {
				dependencies = append(dependencies, op.ID)
			}
		}
		sort.Strings(dependencies)
		for i := range p.Operations {
			if p.Operations[i].Kind == "create" {
				p.Operations[i].DependsOn = append([]string(nil), dependencies...)
			}
		}
	}
	preserved := []inventory.Resource{}
	for _, r := range original {
		if r.Kind == "partition" && !targets[r.ID] {
			preserved = append(preserved, editorResource(r))
		}
	}
	return p, preserved, nil
}

func editorSubtree(s inventory.Snapshot, id string) []inventory.Resource {
	ids := map[string]bool{id: true}
	for changed := true; changed; {
		changed = false
		for _, r := range s.Resources {
			if ids[r.ID] {
				continue
			}
			for _, p := range r.Parents {
				if ids[p] {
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

func (m *Service) PreflightEditor(ctx context.Context, ready execution.Plan, drafts []EditorDraft, allowed bool) (EditorPreview, error) {
	scope, err := m.validateReady(ctx, ready, allowed)
	if err != nil {
		return EditorPreview{}, err
	}
	var params EditorParameters
	var preserved []inventory.Resource
	plan, err := m.tasks.PreflightBuild(ctx, allowed, func(s inventory.Snapshot) (writeguard.Request, error) {
		check, e := writeguard.Evaluate(s, ready.Request, allowed)
		if e != nil {
			return writeguard.Request{}, e
		}
		if check.Fingerprint != ready.Check.Fingerprint {
			return writeguard.Request{}, errors.New("EDITOR_PREPARATION_CHANGED")
		}
		params, preserved, e = m.compileEditor(ctx, s, scope, drafts)
		if e != nil {
			return writeguard.Request{}, e
		}
		_, resources, req, e := m.editorScope(ctx, s, scope)
		if e != nil {
			return req, e
		}
		if e = m.editorIdle(ctx, resources, false); e != nil {
			return req, e
		}
		req.Action = "ordinary-editor-layout"
		req.Targets[0].Mode = "erase"
		req.Capabilities = []string{"partition"}
		caps := map[string]bool{"partition": true}
		for _, op := range params.Operations {
			if params.BeforeMBR == nil && op.Original != nil && (op.Original.Filesystem == "exfat" || op.Original.Filesystem == "ntfs") {
				caps["editor-data-erase"] = true
			}
			if op.Kind == "gpt" || op.Kind == "release-whole" {
				continue
			}
			if len(op.OldUUIDs) > 0 {
				caps["persistent-mount"] = true
			}
			if op.Owner != nil {
				for _, cap := range op.Owner.Capabilities {
					caps[cap] = true
				}
			} else if op.Kind != "delete" && op.Purpose != "host-reserve" && op.Filesystem != "none" {
				if op.Filesystem == "ext4" {
					caps["ext4"] = true
				} else {
					caps["format:"+op.Filesystem] = true
					if op.Filesystem == "exfat" || op.Filesystem == "ntfs" {
						caps["editor-format:"+op.Filesystem] = true
					}
				}
				caps["persistent-mount"] = true // disabled UUID policy also needs trustworthy persistence
				mountCapability := "ext4-mount"
				if op.Filesystem != "ext4" {
					mountCapability = "mount:" + op.Filesystem
				}
				for _, cap := range []string{"mount", mountCapability, "persistent-mount"} {
					if op.NoMount {
						continue
					}
					caps[cap] = true
				}
			}
		}
		req.Capabilities = nil
		for cap := range caps {
			req.Capabilities = append(req.Capabilities, cap)
		}
		sort.Strings(req.Capabilities)
		req.Parameters, e = json.Marshal(params)
		return req, e
	})
	if err != nil {
		return EditorPreview{}, err
	}
	if plan.ExpiresAt.After(ready.ExpiresAt) {
		plan, err = m.tasks.LimitExpiry(plan, ready.ExpiresAt)
		if err != nil {
			return EditorPreview{}, err
		}
	}
	return EditorPreview{Plan: plan, Operations: params.Operations, Preserved: preserved, Confirmation: editorConfirmation(params), RebuildGPT: params.BeforeMBR != nil, InitializeGPT: params.Parent.PartitionTable == "" || params.BeforeMBR != nil, Steps: []string{"重新核对来源、范围与占用", "完成全部分区变更并读回内核范围", "按核对方案格式化并核对类型与UUID", "核对文件系统与所选挂载结果；仅格式化的范围保持未挂载"}}, nil
}

func editorConfirmation(p EditorParameters) string {
	for _, op := range p.Operations {
		if op.Kind == "delete" || op.Kind == "format" || op.Kind == "release-whole" || op.Residual != nil {
			return p.Parent.Name
		}
	}
	return ""
}
