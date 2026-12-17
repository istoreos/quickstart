package sandboxapp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strconv"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/lvm"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
)

// Preparation is the read-only capability seam. Writes remain behind the
// owning signed workflow, final acknowledgement and fresh native checks.
type Preparation interface {
	Check(context.Context, inventory.Resource, inventory.Resource) (string, error)
	ValidateFormat(context.Context, uint64) error
}
type Draft struct {
	Kind       string `json:"kind"`
	ResourceID string `json:"resourceId"`
}
type Parameters struct {
	Kind           string           `json:"kind"`
	PreviousTaskID string           `json:"previousTaskId,omitempty"`
	AllowFormat    bool             `json:"allowFormat"`
	BeforeBootID   string           `json:"beforeBootId"`
	BaseUUID       string           `json:"baseUuid"`
	FirmwareID     string           `json:"firmwareId"`
	RegistryDigest string           `json:"registryDigest"`
	ControlDigest  string           `json:"controlDigest"`
	Pool           ownership.Pool   `json:"pool"`
	Volume         ownership.Volume `json:"volume"`
	SourceID       string           `json:"sourceId"`
	SourcePath     string           `json:"sourcePath"`
	SourceRevision string           `json:"sourceRevision"`
}
type Preview struct {
	Plan         execution.Plan `json:"plan"`
	ResourceID   string         `json:"resourceId"`
	Kind         string         `json:"kind"`
	WillFormat   bool           `json:"willFormat"`
	Name         string         `json:"name"`
	SourceName   string         `json:"sourceName"`
	Bytes        string         `json:"bytes"`
	Steps        []string       `json:"steps"`
	Confirmation string         `json:"confirmation"`
}

const Confirmation = "开启并重启"

func digest(raw []byte) string { sum := sha256.Sum256(raw); return hex.EncodeToString(sum[:]) }

func (n Service) current(s inventory.Snapshot) (*Current, string, error) {
	f := n.Files
	if f == nil {
		f = inventory.SystemHost{}
	}
	boot, err := f.ReadFile("/proc/sys/kernel/random/boot_id")
	if err != nil || !bootID.MatchString(strings.TrimSpace(string(boot))) {
		return nil, "", errors.New("SANDBOX_BOOT_ID_UNKNOWN")
	}
	raw, err := f.ReadFile("/proc/self/mountinfo")
	if err != nil {
		return nil, "", err
	}
	root, err := inventory.InspectRootOverlay(raw)
	if err != nil {
		return nil, "", err
	}
	observed, err := inspectCurrent(s, root, nil)
	return observed, strings.TrimSpace(string(boot)), err
}
func (n Service) compile(ctx context.Context, s inventory.Snapshot, d Draft) (Parameters, inventory.Resource, error) {
	var p Parameters
	var source inventory.Resource
	if err := n.RootRestores.CheckNoPending(); err != nil {
		return p, source, err
	}
	if err := n.Maintenances.CheckNoPending(); err != nil {
		return p, source, err
	}
	if n.Tasks == nil || n.Preparation == nil {
		return p, source, errors.New(BootUnavailable)
	}
	if d.Kind != "enable" && d.Kind != "resume" {
		return p, source, errors.New("SANDBOX_START_KIND_UNSUPPORTED: 先核对原沙箱任务与实际阶段")
	}
	current, boot, err := n.current(s)
	if err != nil {
		return p, source, err
	}
	if current.Kind != "base" {
		return p, source, errors.New("SANDBOX_EXISTING_ROOT: 保留当前沙箱；不能从初始化入口覆盖正在使用的系统根")
	}
	if !bootID.MatchString(current.UUID) {
		return p, source, errors.New("SANDBOX_BASE_UUID_UNKNOWN")
	}
	root, controlRaw, err := n.Roots.Load()
	if err != nil {
		return p, source, err
	}
	if d.Kind == "enable" && root != nil {
		return p, source, errors.New("SANDBOX_EXISTING_INTENT: 已有沙箱启动关联，请继续原任务；不能初始化第二个来源")
	}
	if d.Kind == "resume" {
		if root == nil || (root.Phase != "initializing" && root.Phase != "prepared" && root.Phase != "boot-failed") || root.BaseUUID != current.UUID {
			return p, source, errors.New("SANDBOX_NO_RESUMABLE_INTENT")
		}
		id := "lv:" + root.Volume.UUID
		if d.ResourceID != "" && d.ResourceID != id {
			return p, source, errors.New("SANDBOX_RESUME_TARGET_CHANGED")
		}
		d.ResourceID = id
	}
	registry, raw, err := n.Ownership.Load()
	if err != nil {
		return p, source, err
	}
	var volume *ownership.Volume
	for i := range registry.Volumes {
		if "lv:"+registry.Volumes[i].UUID == d.ResourceID && registry.Volumes[i].UUID != "" {
			volume = &registry.Volumes[i]
		}
	}
	if volume == nil {
		return p, source, errors.New("SANDBOX_VOLUME_MISSING")
	}
	if d.Kind == "enable" {
		if err = inspectCandidate(s, registry, *volume); err != nil {
			return p, source, err
		}
	}
	if !bootID.MatchString(volume.FSUUID) {
		return p, source, errors.New("SANDBOX_FILESYSTEM_INTENT_INVALID")
	}
	var pool *ownership.Pool
	for i := range registry.Pools {
		if registry.Pools[i].ID == volume.PoolID {
			pool = &registry.Pools[i]
		}
	}
	if pool == nil {
		return p, source, errors.New("SANDBOX_POOL_OWNER_UNKNOWN")
	}
	facts, err := lvm.InspectRegisteredVolume(s, *pool, *volume)
	if err != nil {
		return p, source, err
	}
	allowFormat := d.Kind == "enable"
	previous := ""
	if d.Kind == "resume" {
		if root.Pool != *pool || root.Volume != *volume {
			return p, source, errors.New("SANDBOX_RESUME_OWNERSHIP_CHANGED")
		}
		allowFormat, err = n.resumeFormatAllowed(s, facts, *root)
		if err != nil {
			return p, source, err
		}
		previous = root.TaskID
	}
	source = facts.PV
	if source.Protected || source.ReadOnly {
		return p, source, errors.New("SANDBOX_SOURCE_PROTECTED")
	}
	if !strings.Contains(","+facts.Origin.Details["lv_tags"]+",", ","+ownership.VolumeTag(volume.ID)+",") {
		return p, source, errors.New("SANDBOX_CREATE_MARKER_UNKNOWN: 原卷创建标记未核实")
	}
	size, err := strconv.ParseUint(volume.ReservationBytes, 10, 64)
	if err != nil || size == 0 || size%(4*1024*1024) != 0 {
		return p, source, errors.New("SANDBOX_VOLUME_ALIGNMENT: 存储卷容量必须按4 MiB对齐")
	}
	base, ok := s.Resource(current.ResourceID)
	if !ok {
		return p, source, errors.New("SANDBOX_BASE_UNKNOWN")
	}
	firmware, err := n.Preparation.Check(ctx, source, base)
	if err != nil {
		return p, source, err
	}
	if len(firmware) != 64 || strings.Trim(firmware, "0123456789abcdef") != "" {
		return p, source, errors.New("SANDBOX_FIRMWARE_ID_UNKNOWN")
	}
	if d.Kind == "resume" && firmware != root.FirmwareID {
		previous, readErr := n.Tasks.Peek(root.TaskID)
		if readErr != nil {
			return p, source, readErr
		}
		if previous.State == "succeeded" {
			return p, source, errors.New("SANDBOX_RETAINED_ROOT_FIRMWARE_CHANGED: 基础固件已变化，保留原沙箱与文件；兼容性未核实，不能直接继续开启")
		}
	}
	if allowFormat {
		if err = n.Preparation.ValidateFormat(ctx, size); err != nil {
			return p, source, err
		}
	}
	p = Parameters{Kind: d.Kind, PreviousTaskID: previous, AllowFormat: allowFormat, BeforeBootID: boot, BaseUUID: current.UUID, FirmwareID: firmware, RegistryDigest: digest(raw), ControlDigest: digest(controlRaw), Pool: *pool, Volume: *volume, SourceID: source.ID, SourcePath: source.CurrentPath, SourceRevision: source.Revision}
	return p, source, nil
}
func startRequest(p Parameters) writeguard.Request {
	raw, _ := json.Marshal(p)
	req := writeguard.Request{Action: "root-sandbox-enable", Targets: []writeguard.Target{{ID: "lv:" + p.Volume.UUID, Mode: "use"}}, Capabilities: []string{"lvm", "thin", "thin-check", "ext4", "mount"}, Parameters: raw}
	if p.Kind == "resume" {
		req.RootSandboxClaim = &writeguard.RootSandboxClaim{VolumeID: p.Volume.ID, TaskID: p.PreviousTaskID}
	}
	return req
}
func (n Service) Preflight(ctx context.Context, d Draft, allowed bool) (Preview, error) {
	var result Preview
	var p Parameters
	var source inventory.Resource
	if n.Tasks == nil {
		return result, errors.New(BootUnavailable)
	}
	plan, err := n.Tasks.PreflightBuild(ctx, allowed, func(s inventory.Snapshot) (writeguard.Request, error) {
		var err error
		p, source, err = n.compile(ctx, s, d)
		if err != nil {
			return writeguard.Request{}, err
		}
		return startRequest(p), nil
	})
	if err != nil {
		return result, err
	}
	steps := []string{"核对原卷、启动来源与实际系统根", "保留原 EXT4、文件和 UUID，不重复格式化", "由系统管理挂载，重启后核实实际沙箱来源"}
	if p.AllowFormat {
		steps = []string{"初始化所选未格式化卷为 EXT4", "由系统管理沙箱挂载", "重启后启用并核对实际沙箱来源"}
	}
	return Preview{Plan: plan, ResourceID: "lv:" + p.Volume.UUID, Kind: p.Kind, WillFormat: p.AllowFormat, Name: p.Volume.Name, SourceName: source.Name, Bytes: p.Volume.ReservationBytes, Steps: steps, Confirmation: Confirmation}, nil
}
