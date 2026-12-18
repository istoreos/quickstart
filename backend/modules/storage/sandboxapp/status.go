// Package sandboxapp owns root sandbox facts and admission. It never treats a
// runtime mount, a generic EXT4 volume or an installed LVM command as proof of
// a working pre-root startup protocol.
package sandboxapp

import (
	"context"
	"errors"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/lvm"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"github.com/istoreos/quickstart/backend/modules/storage/sandboxboot"
)

type Reader interface {
	Snapshot(context.Context, bool) inventory.Snapshot
}
type Files interface{ ReadFile(string) ([]byte, error) }

type Current struct {
	Name             string                `json:"name"`
	Path             string                `json:"path"`
	IdentityReliable bool                  `json:"identityReliable"`
	Kind             string                `json:"kind"` // base, ordinary-ext4, managed-lv; observed, not a startup acknowledgement.
	Root             inventory.RootOverlay `json:"root"`
	FilesystemID     string                `json:"filesystemId"`
	ResourceID       string                `json:"resourceId"`
	UUID             string                `json:"uuid"`
	LVUUID           string                `json:"lvUuid"`
	VGUUID           string                `json:"vgUuid"`
	Capacity         inventory.Capacity    `json:"capacity"`
}
type Candidate struct {
	ResourceID string `json:"resourceId"`
	VolumeID   string `json:"volumeId"`
	Name       string `json:"name"`
	Bytes      string `json:"bytes"`
	PoolID     string `json:"poolId"`
	Reason     string `json:"reason"`
}
type Status struct {
	State             string          `json:"state"`
	Association       *Association    `json:"association"`
	Restoration       *Restoration    `json:"restoration,omitempty"`
	Maintenance       *Maintenance    `json:"maintenance,omitempty"`
	ReadState         inventory.State `json:"readState"`
	BootID            string          `json:"bootId"`
	SampledAt         string          `json:"sampledAt"`
	Current           *Current        `json:"current"`
	Candidates        []Candidate     `json:"candidates"`
	Reason            string          `json:"reason"`
	EnableReason      string          `json:"enableReason"`
	ResumeReason      string          `json:"resumeReason"`
	PointReason       string          `json:"pointReason"`
	MaintenanceReason string          `json:"maintenanceReason"`
	ExitReason        string          `json:"exitReason"`
	ReenterReason     string          `json:"reenterReason"`
	ReleaseReason     string          `json:"releaseReason"`
	ResetReason       string          `json:"resetReason"`
	CommitReason      string          `json:"commitReason"`
}
type Service struct {
	Reader         Reader
	Files          Files
	Ownership      ownership.Store
	Tasks          *execution.Manager
	Roots          ownership.SandboxStore
	RootRestores   sandboxboot.RestoreStore
	Maintenances   sandboxboot.MaintenanceStore
	RootPointsPath string
	Preparation    Preparation
}

// Missing or unverified firmware remains unavailable even when the runtime
// supports ordinary LVM volumes. HTTP registration never bypasses admission.
const BootUnavailable = "SANDBOX_BOOT_PROTOCOL_UNAVAILABLE: 当前固件尚未核实 LV 沙箱启动与重启对账能力"

var bootID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func (n Service) Status(ctx context.Context) Status {
	s := n.Reader.Snapshot(ctx, false)
	result := Status{State: "unknown", ReadState: inventory.Unavailable, SampledAt: s.SampledAt, Candidates: []Candidate{}, EnableReason: BootUnavailable, ResumeReason: BootUnavailable, PointReason: "SANDBOX_ROOT_POINTS_UNAVAILABLE: 根沙箱恢复点尚未核实", MaintenanceReason: "SANDBOX_MAINTENANCE_REVIEW_REQUIRED: 每项维护需单独核对原卷与影响范围"}
	result.ExitReason = "SANDBOX_EXIT_UNAVAILABLE: 当前后端或固件尚未核实退出能力"
	result.ReenterReason = "SANDBOX_REENTER_UNAVAILABLE: 当前后端或固件尚未核实重新开启能力"
	result.ReleaseReason = "SANDBOX_RELEASE_UNAVAILABLE: 当前后端尚未核实解除关联能力"
	result.ResetReason = "SANDBOX_RESET_UNAVAILABLE: 当前后端或固件尚未核实离线重置能力"
	result.CommitReason = "ROOT_COMMIT_UNAVAILABLE: 当前后端或固件尚未核实基础回写能力"
	f := n.Files
	if f == nil {
		f = inventory.SystemHost{}
	}
	boot, err := f.ReadFile("/proc/sys/kernel/random/boot_id")
	if err == nil && bootID.MatchString(strings.TrimSpace(string(boot))) {
		result.BootID = strings.TrimSpace(string(boot))
	} else {
		result.Reason = "SANDBOX_BOOT_ID_UNKNOWN: 当前启动身份未核实"
		return result
	}
	maintenance := n.maintenanceView(&result)
	raw, err := f.ReadFile("/proc/self/mountinfo")
	if err != nil {
		result.Reason = "SANDBOX_ROOT_READ_FAILED: 无法读取实际系统根挂载"
		return result
	}
	root, err := inventory.InspectRootOverlay(raw)
	if err == nil {
		known, _, _ := n.Roots.Load()
		if known != nil && known.ObservedBootID != result.BootID {
			known = nil
		}
		result.Current, err = inspectCurrent(s, root, known)
	}
	if err != nil {
		result.Reason = err.Error()
		return result
	}
	result.ReadState = inventory.Fresh
	if result.Current.Kind == "base" {
		result.State = "off"
	}
	if result.Current.Kind == "ordinary-ext4" {
		result.State = "running"
		result.EnableReason = "SANDBOX_EXISTING_ROOT: 当前普通 EXT4 沙箱正在使用，保留现有改动；不能直接覆盖或重新初始化"
		result.PointReason = "SANDBOX_ORDINARY_EXT4_NO_LVM_POINTS: 普通 EXT4 沙箱不支持 LVM 恢复点"
	}
	registry, _, err := n.Ownership.Load()
	if err != nil {
		result.ReadState = inventory.Stale
		result.Reason = "SANDBOX_OWNERSHIP_UNKNOWN: 卷登记未核实，暂停选择"
		return result
	}
	if maintenance != nil && n.maintenanceStatus(ctx, &result, s, *maintenance) {
		return result
	}
	if n.associationStatus(&result) {
		if result.State == "running" && result.Current.Kind == "managed-lv" {
			// Per-action readiness is owned by GET sandbox/points/. A running
			// root observation alone never authorizes creation, delete or restore.
			result.PointReason = ""
			if root, _, err := n.Roots.Load(); err == nil && root != nil {
				result.ExitReason = readinessReason(n.maintenanceAvailability(ctx, s, *root, "exit"))
				result.ResetReason = readinessReason(n.maintenanceAvailability(ctx, s, *root, "reset"))
				result.CommitReason = readinessReason(n.maintenanceAvailability(ctx, s, *root, "commit"))
			}
		}
		if result.State == "failed" && result.Current.Kind == "base" {
			if _, connected := n.Preparation.(Activation); connected {
				_, _, err := n.compile(ctx, s, Draft{Kind: "resume"})
				result.ResumeReason = readinessReason(err)
			}
		}
		return result
	}
	startupReasons := map[string]string{}
	for _, v := range registry.Volumes {
		if !rawCandidate(s, v) {
			continue
		}
		candidate := Candidate{ResourceID: "lv:" + v.UUID, VolumeID: v.ID, Name: v.Name, Bytes: v.ReservationBytes, PoolID: v.PoolID}
		if err := inspectCandidate(s, registry, v); err != nil {
			candidate.Reason = err.Error()
		} else {
			candidate.Reason = result.EnableReason
			if result.Current.Kind == "base" {
				if reason, ok := startupReasons[v.PoolID]; ok {
					candidate.Reason = reason
				} else {
					candidate.Reason = readinessReason(n.candidateStartup(ctx, s, registry, v, *result.Current))
					startupReasons[v.PoolID] = candidate.Reason
				}
				if candidate.Reason == "" {
					result.EnableReason = ""
				}
			}
		}
		result.Candidates = append(result.Candidates, candidate)
	}
	return result
}

func fresh(s inventory.Snapshot, names ...string) bool {
	for _, name := range names {
		found := false
		for _, source := range s.Sources {
			if source.ID == name && source.ReadState == inventory.Fresh {
				found = true
			}
		}
		if !found {
			return false
		}
	}
	return true
}
func inspectCurrent(s inventory.Snapshot, root inventory.RootOverlay, owner *ownership.SandboxRoot) (*Current, error) {
	if !fresh(s, "mounts", "blocks") {
		return nil, errors.New("SANDBOX_INVENTORY_UNKNOWN: 根挂载与块设备事实未核实")
	}
	var found []inventory.Resource
	for _, fs := range s.Resources {
		if fs.Kind == "filesystem" && fs.Details["majorMinor"] == root.Device {
			found = append(found, fs)
		}
	}
	if len(found) != 1 {
		return nil, errors.New("SANDBOX_ROOT_FILESYSTEM_AMBIGUOUS")
	}
	fs := found[0]
	if fs.ReadState != inventory.Fresh || fs.Details["ext4GeometryState"] != "fresh" || fs.Identity.UUID == "" || fs.Filesystem != "ext4" || len(fs.Parents) != 1 || !fs.Protected || !rootFilesystemMountsKnown(fs.Mounts, root.MountPoint) || fs.ReadOnly {
		return nil, errors.New("SANDBOX_ROOT_FILESYSTEM_UNKNOWN")
	}
	block, ok := s.Resource(fs.Parents[0])
	if !ok || block.ReadState != inventory.Fresh || !block.Protected || block.Details["majorMinor"] != root.Device {
		return nil, errors.New("SANDBOX_ROOT_SOURCE_UNKNOWN")
	}
	result := &Current{Name: block.Name, Path: block.CurrentPath, IdentityReliable: fs.Identity.Reliable, Kind: "base", Root: root, FilesystemID: fs.ID, ResourceID: block.ID, UUID: fs.Identity.UUID, Capacity: fs.Capacity}
	if root.MountPoint != "/ext_overlay" {
		return result, nil
	}
	if block.Kind == "partition" || block.Kind == "disk" {
		result.Kind = "ordinary-ext4"
		return result, nil
	}
	identityKnown := fs.Identity.Reliable
	if !identityKnown && owner != nil {
		if owner.Validate() == nil && owner.Phase == "active" && s.RootSandboxTask == owner.TaskID && block.Identity.UUID == owner.Volume.UUID && block.Details["vgUUID"] == owner.Pool.VGUUID && fs.Identity.UUID == owner.Volume.FSUUID {
			identityKnown = lvm.RootFilesystemIdentityKnown(s, fs, *owner)
		}
	}
	if block.Kind != "lv" || !identityKnown || block.Details["systemVolumePurpose"] != "generic" || block.Owner != "system" || block.Details["systemOwnershipState"] != "verified" || !block.Identity.Reliable || !fresh(s, "lvm", "system-ownership", "system-volumes") {
		return nil, errors.New("SANDBOX_ROOT_LV_OWNER_UNKNOWN")
	}
	result.Kind, result.LVUUID, result.VGUUID = "managed-lv", block.Identity.UUID, block.Details["vgUUID"]
	result.IdentityReliable = identityKnown
	return result, nil
}

// The root backing filesystem can also expose bind views below its own mount
// (for example Docker's /overlay/upper/opt/docker). Those views do not make
// the root identity ambiguous. An alias outside the root remains unverified.
func rootFilesystemMountsKnown(mounts []string, root string) bool {
	if root != "/overlay" && root != "/ext_overlay" {
		return false
	}
	foundRoot := false
	prefix := root + "/"
	for _, mount := range mounts {
		if mount == root {
			if foundRoot {
				return false
			}
			foundRoot = true
			continue
		}
		if filepath.Clean(mount) != mount || !strings.HasPrefix(mount, prefix) {
			return false
		}
	}
	return foundRoot
}

func inspectCandidate(s inventory.Snapshot, registry ownership.Registry, v ownership.Volume) error {
	if !fresh(s, "mounts", "blocks", "applications", "lvm", "system-ownership", "system-volumes") {
		return errors.New("SANDBOX_CANDIDATE_FACTS_UNKNOWN: 来源、挂载或占用尚未核实")
	}
	if v.State != "ready" || v.UUID == "" || v.Initialization != "raw" {
		return errors.New("SANDBOX_UNFORMATTED_VOLUME_REQUIRED: 请选择未格式化的通用卷")
	}
	if v.InitialAlias != "" {
		return errors.New("SANDBOX_VOLUME_INITIALIZATION_PENDING: 此卷还有未完成的初始化步骤，请先继续原卷任务")
	}
	lv, ok := s.Resource("lv:" + v.UUID)
	if !ok || lv.Kind != "lv" || lv.ReadState != inventory.Fresh || !lv.Identity.Reliable || lv.Identity.UUID != v.UUID || lv.Name != v.Name || lv.Protected || lv.ReadOnly || lv.Owner != "system" || lv.Details["systemOwnershipState"] != "verified" || lv.Details["systemPoolID"] != v.PoolID || lv.Details["systemVolumeID"] != v.ID || lv.Details["segtype"] != "thin" || lv.Details["origin"] != "" || lv.Capacity.BlockBytes == nil || *lv.Capacity.BlockBytes != v.ReservationBytes {
		return errors.New("SANDBOX_VOLUME_PROOF_CHANGED: 卷身份、容量或归属未核实")
	}
	if len(lv.Mounts) > 0 || len(lv.Consumers) > 0 || lv.Filesystem != "" {
		return errors.New("SANDBOX_VOLUME_REFERENCED: 此卷已有签名、挂载或其他使用方")
	}
	for _, r := range s.Resources {
		for _, parent := range r.Parents {
			if parent == lv.ID {
				return errors.New("SANDBOX_VOLUME_CONTENT_PRESENT: 此卷已有文件系统或依赖，不能重新初始化")
			}
		}
	}
	var pool *ownership.Pool
	for i := range registry.Pools {
		if registry.Pools[i].ID == v.PoolID {
			pool = &registry.Pools[i]
		}
	}
	if pool == nil {
		return errors.New("SANDBOX_POOL_OWNER_UNKNOWN")
	}
	facts, err := lvm.InspectRegisteredVolume(s, *pool, v)
	pv, actual := facts.PV, facts.Pool
	if err != nil {
		return err
	}
	if lv.Details["vgUUID"] != pool.VGUUID || lv.Details["pool_lv"] != pool.PoolName || len(lv.Parents) != 1 || lv.Parents[0] != actual.ID {
		return errors.New("SANDBOX_POOL_ANCESTRY_CHANGED")
	}
	if err = lvm.CheckPoolWrite(actual); err != nil {
		return err
	}
	for _, r := range s.Resources {
		if r.Kind == "lv" && r.Details["vgUUID"] == pool.VGUUID && r.Details["origin"] == v.Name {
			return errors.New("SANDBOX_VOLUME_DEPENDENCIES: 此卷已有恢复点依赖，不能初始化")
		}
	}
	if (ownership.SandboxRoot{Pool: *pool}).LoopSource() || pv.Details["blockType"] == "loop" {
		return errors.New("SANDBOX_LOOP_BOOT_UNPROVEN: Loop 来源未证明根挂载前可达，不能作为启动沙箱卷")
	}
	return nil
}

// This read-only seam never invokes mutating commands, creates control
// directories, mounts, formats or changes the registry.
var _ Files = inventory.SystemHost{}
