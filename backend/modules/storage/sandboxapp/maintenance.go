package sandboxapp

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"github.com/istoreos/quickstart/backend/modules/storage/sandboxboot"
	"github.com/istoreos/quickstart/backend/modules/storage/statefile"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
)

type MaintenanceDraft struct {
	Action     string `json:"action"`
	ResourceID string `json:"resourceId"`
}
type maintenanceParameters struct {
	Action             string                     `json:"action"`
	Root               ownership.SandboxRoot      `json:"root"`
	BeforeBootID       string                     `json:"beforeBootId"`
	ControlDigest      string                     `json:"controlDigest"`
	RegistryDigest     string                     `json:"registryDigest"`
	MaintenanceDigest  string                     `json:"maintenanceDigest"`
	PointHistoryDigest string                     `json:"pointHistoryDigest"`
	ExitTaskID         string                     `json:"exitTaskId,omitempty"`
	StartupDigest      string                     `json:"startupDigest,omitempty"`
	Reset              *sandboxboot.ResetBinding  `json:"reset,omitempty"`
	Commit             *sandboxboot.CommitBinding `json:"commit,omitempty"`
}
type MaintenancePreview struct {
	Plan         execution.Plan `json:"plan"`
	Action       string         `json:"action"`
	ResourceID   string         `json:"resourceId"`
	Name         string         `json:"name"`
	Bytes        string         `json:"bytes"`
	Confirmation string         `json:"confirmation"`
	Impact       string         `json:"impact"`
}

// This runtime seam cannot initialize, format, mount or copy a filesystem.
type maintenanceRuntime interface {
	CheckMaintenance(context.Context, ownership.SandboxRoot) error
	Observe(context.Context, ownership.SandboxRoot) (sandboxboot.Observation, error)
	Reboot(context.Context) error
}

// ReconcileReboot already holds the manager's mutex and host lease. A detached
// journal reader reuses Peek's atomic read without re-entering that mutex.
func (n Service) peekMaintenanceOriginal(id string) (execution.Task, error) {
	path := n.Maintenances.Path
	if path == "" {
		path = ownership.RootMaintenancePath
	}
	return execution.New(nil, filepath.Join(filepath.Dir(path), "tasks")).Peek(id)
}

func (n Service) maintenancePointReadiness(root ownership.SandboxRoot) error {
	_, err := n.maintenancePointHistory(root)
	return err
}
func (n Service) pointHistoryStore() statefile.Store {
	path := n.RootPointsPath
	if path == "" {
		path = ownership.RootRecoveryPath
	}
	return statefile.Store{Path: path, Limit: 512 * 1024}
}
func (n Service) maintenancePointHistory(root ownership.SandboxRoot) (string, error) {
	var state any
	raw, err := n.pointHistoryStore().Load(&state)
	if err != nil || raw == nil {
		return digest(raw), err
	}
	claims, err := ownership.RootPointClaims(raw)
	if err != nil {
		return "", err
	}
	if err = ownership.CheckRootPointsIdle(root, claims); err != nil {
		return "", err
	}
	return digest(raw), nil
}

func maintenanceConfirmation(action string) string {
	if action == "exit" {
		return "退出沙箱并重启"
	}
	if action == "reenter" {
		return "重新开启并重启"
	}
	if action == "release" {
		return "解除关联"
	}
	if action == "reset" {
		return "重置沙箱并重启"
	}
	if action == "commit" {
		return "回写基础系统并重启"
	}
	return ""
}
func (n Service) maintenanceCurrent(s inventory.Snapshot, root ownership.SandboxRoot) (*Current, string, error) {
	f := n.Files
	if f == nil {
		f = inventory.SystemHost{}
	}
	rawBoot, err := f.ReadFile("/proc/sys/kernel/random/boot_id")
	boot := strings.TrimSpace(string(rawBoot))
	if err != nil || !bootID.MatchString(boot) {
		return nil, "", errors.New("SANDBOX_BOOT_ID_UNKNOWN")
	}
	raw, err := f.ReadFile("/proc/self/mountinfo")
	if err != nil {
		return nil, "", err
	}
	overlay, err := inventory.InspectRootOverlay(raw)
	if err != nil {
		return nil, "", err
	}
	current, err := inspectCurrent(s, overlay, &root)
	return current, boot, err
}
func (n Service) maintenanceFacts(ctx context.Context, s inventory.Snapshot, action string, root ownership.SandboxRoot) (string, error) {
	if action != "exit" && action != "reenter" {
		return "", errors.New("SANDBOX_MAINTENANCE_ACTION_UNSUPPORTED")
	}
	original, err := n.peekMaintenanceOriginal(root.TaskID)
	if err != nil {
		return "", err
	}
	if original.State != "succeeded" || acceptedRoot(original.Plan, root) != nil {
		return "", errors.New("SANDBOX_MAINTENANCE_ORIGINAL_TASK_UNKNOWN")
	}
	runtime, ok := n.Preparation.(maintenanceRuntime)
	if !ok {
		return "", errors.New("SANDBOX_MAINTENANCE_UNAVAILABLE")
	}
	if err := runtime.CheckMaintenance(ctx, root); err != nil {
		return "", err
	}
	if !fresh(s, "blocks", "mounts", "swap", "applications", "lvm", "root-sandbox", "system-ownership", "system-volumes") {
		return "", errors.New("SANDBOX_MAINTENANCE_FACTS_UNKNOWN")
	}
	current, boot, err := n.maintenanceCurrent(s, root)
	if err != nil {
		return "", err
	}
	if action == "exit" {
		if root.Phase != "active" || root.ObservedBootID != boot || current.Kind != "managed-lv" || current.ResourceID != "lv:"+root.Volume.UUID {
			return "", errors.New("SANDBOX_EXIT_CURRENT_ROOT_REQUIRED")
		}
		observed, err := runtime.Observe(ctx, root)
		if err != nil {
			return "", err
		}
		if err = observedRoot(root, observed); err != nil || observed.BootID != boot {
			return "", errors.New("SANDBOX_EXIT_CURRENT_ROOT_CHANGED")
		}
	} else if root.Phase != "exited" || current.Kind != "base" || current.UUID != root.BaseUUID {
		return "", errors.New("SANDBOX_REENTER_STOPPED_BASE_REQUIRED")
	}
	registry, _, err := n.Ownership.Load()
	if err != nil {
		return "", err
	}
	facts, _, err := sandboxboot.Proof(s, root, registry)
	if err != nil {
		return "", err
	}
	if s.RootSandboxTask != root.TaskID || facts.Origin.Details["rootSandboxClaim"] != root.Volume.ID || facts.Origin.Details["rootSandboxTask"] != root.TaskID || facts.Origin.Details["rootSandboxPhase"] != root.Phase {
		return "", errors.New("SANDBOX_MAINTENANCE_OWNER_CHANGED")
	}
	for _, r := range s.Resources {
		if r.ID != facts.Origin.ID && !(r.Kind == "filesystem" && len(r.Parents) == 1 && r.Parents[0] == facts.Origin.ID) {
			continue
		}
		if r.Details["recoveryFreezeState"] != "" || r.Details["holdersState"] == "unknown" {
			return "", errors.New("SANDBOX_MAINTENANCE_OCCUPANCY_UNKNOWN")
		}
		if action == "reenter" {
			if len(r.Mounts) != 0 || r.ReadOnly {
				return "", errors.New("SANDBOX_REENTER_ROOT_STILL_MOUNTED")
			}
			for _, c := range r.Consumers {
				if c.ID != root.ConsumerID() {
					return "", errors.New("SANDBOX_REENTER_ROOT_REFERENCED")
				}
			}
		}
	}
	if action == "reenter" {
		base, ok := s.Resource(current.ResourceID)
		if !ok {
			return "", errors.New("SANDBOX_BASE_UNKNOWN")
		}
		firmware, err := n.Preparation.Check(ctx, facts.PV, base)
		if err != nil {
			return "", err
		}
		if firmware != root.FirmwareID {
			return "", errors.New("SANDBOX_RETAINED_ROOT_FIRMWARE_CHANGED")
		}
	}
	return boot, nil
}
func (n Service) compileMaintenance(ctx context.Context, s inventory.Snapshot, d MaintenanceDraft) (maintenanceParameters, error) {
	if d.Action == "commit" {
		return n.compileCommit(ctx, s, d)
	}
	if d.Action == "reset" {
		return n.compileReset(ctx, s, d)
	}
	if d.Action == "release" {
		return n.compileRelease(ctx, s, d)
	}
	var p maintenanceParameters
	if n.Tasks == nil || maintenanceConfirmation(d.Action) == "" {
		return p, errors.New("SANDBOX_MAINTENANCE_ACTION_UNSUPPORTED")
	}
	if err := n.RootRestores.CheckNoPending(); err != nil {
		return p, err
	}
	if err := n.Maintenances.CheckNoPending(); err != nil {
		return p, err
	}
	root, raw, err := n.Roots.Load()
	if err != nil {
		return p, err
	}
	if root == nil {
		return p, errors.New("SANDBOX_MAINTENANCE_ROOT_MISSING")
	}
	if d.ResourceID != "lv:"+root.Volume.UUID {
		return p, errors.New("SANDBOX_MAINTENANCE_TARGET_CHANGED")
	}
	original, err := n.Tasks.Peek(root.TaskID)
	if err != nil {
		return p, err
	}
	if original.State != "succeeded" || acceptedRoot(original.Plan, *root) != nil {
		return p, errors.New("SANDBOX_MAINTENANCE_ORIGINAL_TASK_UNKNOWN")
	}
	previous, maintenanceRaw, err := n.Maintenances.Load()
	if err != nil {
		return p, err
	}
	if d.Action == "reenter" && (previous == nil || previous.Action != "exit" || previous.Phase != "done" || !sandboxboot.MaintenanceRootMatches(*previous, *root)) {
		return p, errors.New("SANDBOX_REENTER_EXIT_NOT_VERIFIED")
	}
	boot, err := n.maintenanceFacts(ctx, s, d.Action, *root)
	if err != nil {
		return p, err
	}
	_, registryRaw, err := n.Ownership.Load()
	if err != nil {
		return p, err
	}
	pointHistory, err := n.maintenancePointHistory(*root)
	if err != nil {
		return p, err
	}
	return maintenanceParameters{Action: d.Action, Root: *root, BeforeBootID: boot, ControlDigest: digest(raw), RegistryDigest: digest(registryRaw), MaintenanceDigest: digest(maintenanceRaw), PointHistoryDigest: pointHistory}, nil
}
func (n Service) PreflightMaintenance(ctx context.Context, d MaintenanceDraft, allowed bool) (MaintenancePreview, error) {
	var preview MaintenancePreview
	if !allowed {
		return preview, errors.New("PERMISSION_DENIED")
	}
	if n.Tasks == nil {
		return preview, errors.New("SANDBOX_MAINTENANCE_UNAVAILABLE")
	}
	err := n.Tasks.WithHostLease(ctx, func(ctx context.Context) error {
		if err := n.RootRestores.CheckNoPending(); err != nil {
			return err
		}
		if err := n.Maintenances.CheckNoPending(); err != nil {
			return err
		}
		root, _, err := n.Roots.Load()
		if err != nil {
			return err
		}
		if root == nil {
			return errors.New("SANDBOX_MAINTENANCE_ROOT_MISSING")
		}
		if err := n.maintenancePointReadiness(*root); err != nil {
			return err
		}
		p, err := n.compileMaintenance(ctx, n.Reader.Snapshot(ctx, true), d)
		if err != nil {
			return err
		}
		raw, _ := json.Marshal(p)
		plan, err := n.Tasks.Preflight(ctx, writeguard.Request{Action: "root-sandbox-" + p.Action, Targets: []writeguard.Target{{ID: "lv:" + p.Root.Volume.UUID, Mode: "maintain"}}, Capabilities: []string{"lvm", "thin", "ext4", "mount"}, Parameters: raw}, allowed)
		if err != nil {
			return err
		}
		impact := "重启后退出沙箱。保留此卷、文件与恢复点，不再作为当前系统的可写层。"
		if p.Action == "reenter" {
			impact = "重新启用原沙箱卷并重启。保留原 EXT4、文件、UUID 和恢复点，不重新格式化。"
		}
		if p.Action == "release" {
			impact = "移除沙箱关联，保留 EXT4 和文件。之后可以在存储卷详情中正常挂载。"
		}
		if p.Action == "reset" {
			impact = "清除当前沙箱的系统改动并重启；从当前基础系统重新开始。已有恢复点保留。"
		}
		if p.Action == "commit" {
			impact = "将当前沙箱改动写入基础系统并重启。旧恢复点将保留查看，但不能用于恢复新的基础系统。"
		}
		preview = MaintenancePreview{Plan: plan, Action: p.Action, ResourceID: d.ResourceID, Name: p.Root.Volume.Name, Bytes: p.Root.Volume.ReservationBytes, Confirmation: maintenanceConfirmation(p.Action), Impact: impact}
		return nil
	})
	return preview, err
}
