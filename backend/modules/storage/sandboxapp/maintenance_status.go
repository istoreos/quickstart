package sandboxapp

import (
	"context"
	"errors"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"github.com/istoreos/quickstart/backend/modules/storage/sandboxboot"
)

type Maintenance struct {
	TaskID       string `json:"taskId"`
	Action       string `json:"action"`
	RootTaskID   string `json:"rootTaskId"`
	SourceID     string `json:"sourceId"`
	ResourceID   string `json:"resourceId"`
	BeforeBootID string `json:"beforeBootId"`
	Phase        string `json:"phase"`
	TaskState    string `json:"taskState"`
	ExitTaskID   string `json:"exitTaskId,omitempty"`
	CommitPhase  string `json:"commitPhase,omitempty"`
	BaseVerified bool   `json:"baseVerified,omitempty"`
	verified     bool
}

// Display reads do not acknowledge a reboot, edit control or replay a task.
func (n Service) maintenanceView(status *Status) *sandboxboot.MaintenanceIntent {
	r, raw, err := n.Maintenances.Load()
	if err != nil || r == nil {
		return nil
	}
	if n.RootRestores.CheckNoPending() != nil {
		return nil
	}
	m := &Maintenance{TaskID: r.TaskID, Action: r.Action, RootTaskID: r.Root.TaskID, SourceID: r.Root.Volume.ID, ResourceID: "lv:" + r.Root.Volume.UUID, BeforeBootID: r.BeforeBootID, Phase: r.Phase, TaskState: "unknown"}
	status.Maintenance = m
	if r.Action == "commit" {
		m.CommitPhase, m.BaseVerified = r.Commit.Phase, r.Commit.BaseVerified()
	}
	status.Association = &Association{Name: r.Root.Volume.Name, Bytes: r.Root.Volume.ReservationBytes, ResourceID: m.ResourceID, VolumeID: m.SourceID, TaskID: m.RootTaskID, TaskState: "unknown", Phase: r.Root.Phase, Reason: "保留原沙箱与维护任务，正在核对实际结果"}
	if n.Tasks == nil {
		return r
	}
	task, err := n.Tasks.Peek(r.TaskID)
	if err != nil || !sandboxboot.MatchesMaintenanceTask(task, *r) {
		return r
	}
	m.TaskState = task.State
	if r.Action == "reset" && r.Phase == "done" && !sandboxboot.ResetTaskCompleted(task, *r) {
		return r
	}
	if r.Action == "commit" && r.Phase == "done" && !sandboxboot.CommitTaskCompleted(task, *r) {
		return r
	}
	if r.Action == "release" {
		return n.releaseMaintenanceView(status, *r, task, raw)
	}

	root, _, err := n.Roots.Load()
	if err != nil || root == nil || !sandboxboot.MaintenanceRootMatches(*r, *root) {
		return r
	}
	original, err := n.Tasks.Peek(root.TaskID)
	if err != nil || original.State != "succeeded" || acceptedRoot(original.Plan, *root) != nil {
		return r
	}
	m.verified = true
	status.Association.Phase = root.Phase
	status.Association.TaskState = original.State
	return r
}

func (n Service) maintenanceStatus(ctx context.Context, status *Status, s inventory.Snapshot, r sandboxboot.MaintenanceIntent) bool {
	m := status.Maintenance
	if m == nil {
		return false
	}
	if r.Action == "release" {
		return n.releaseStatus(status, r)
	}
	if !m.verified || r.Phase != "done" || m.TaskState != "succeeded" {
		status.State = "unknown"
		status.Reason = "SANDBOX_MAINTENANCE_PENDING: 仅查询原维护任务，原卷与恢复点保留，不重复执行"
		if r.Action == "commit" {
			status.Reason = "ROOT_COMMIT_PENDING: 基础写入未完整核实，可能已部分变化；保留原卷、恢复点与原任务，仅查询，不自动回写、清理或重启"
			if r.Commit.BaseVerified() {
				status.Reason = "ROOT_COMMIT_CLEANUP_INCOMPLETE: 基础写入已核实，沙箱清理或启动未完成；不直接启用部分卷，不重复回写或清理，仅查询原任务"
			}
		}
		status.EnableReason, status.ResumeReason, status.PointReason, status.MaintenanceReason = status.Reason, status.Reason, status.Reason, status.Reason
		return true
	}
	if r.Action == "reset" || r.Action == "commit" {
		if status.Current.Kind == "managed-lv" && status.Current.ResourceID == m.ResourceID && status.Current.UUID == r.Root.Volume.FSUUID {
			return false
		}
		status.State = "unknown"
		status.Reason = "ROOT_RESET_CURRENT_SOURCE_UNKNOWN: 原沙箱当前未核实，保留原卷与恢复点，仅核对原任务"
		if r.Action == "commit" {
			status.Reason = "ROOT_COMMIT_CURRENT_SOURCE_UNKNOWN: 原沙箱当前未核实，保留原卷与恢复点，仅核对原任务"
		}
		status.EnableReason, status.ResumeReason, status.PointReason, status.MaintenanceReason = status.Reason, status.Reason, status.Reason, status.Reason
		return true
	}
	if r.Action != "exit" {
		return false
	}
	root, _, err := n.Roots.Load()
	if err != nil || root == nil || root.Phase != "exited" || status.Current.Kind != "base" || status.Current.UUID != root.BaseUUID {
		status.State = "unknown"
		status.Reason = "SANDBOX_EXIT_RESULT_UNKNOWN: 保留原关联与任务，当前退出结果尚未核实"
		return true
	}
	status.State = "stopped"
	status.Association.Reason = "已退出沙箱；原卷、文件与恢复点保留，启动关联仍由系统管理"
	status.EnableReason = "SANDBOX_EXISTING_INTENT: 请重新开启原卷，不能初始化第二个来源"
	status.ResumeReason = "SANDBOX_STOPPED_REENTER_REQUIRED: 正常退出请使用重新开启，不重建原沙箱归属"
	status.ReenterReason = readinessReason(n.maintenanceAvailability(ctx, s, *root, "reenter"))
	status.ReleaseReason = readinessReason(n.releaseAvailability(ctx, s, *root))
	status.PointReason = ""
	return true
}

// Availability uses the already collected snapshot. Final admission additionally
// checks actual root observation, fresh source drivers, signed plan and lease.
func (n Service) maintenanceAvailability(ctx context.Context, s inventory.Snapshot, root ownership.SandboxRoot, action string) error {
	runtime, ok := n.Preparation.(maintenanceRuntime)
	if !ok {
		return errors.New("SANDBOX_MAINTENANCE_UNAVAILABLE")
	}
	if err := n.RootRestores.CheckNoPending(); err != nil {
		return err
	}
	if err := n.Maintenances.CheckNoPending(); err != nil {
		return err
	}
	if err := runtime.CheckMaintenance(ctx, root); err != nil {
		return err
	}
	if err := n.maintenancePointReadiness(root); err != nil {
		return err
	}
	if !fresh(s, "blocks", "mounts", "swap", "applications", "lvm", "root-sandbox", "system-ownership", "system-volumes") {
		return errors.New("SANDBOX_MAINTENANCE_FACTS_UNKNOWN")
	}
	registry, _, err := n.Ownership.Load()
	if err != nil {
		return err
	}
	facts, _, err := sandboxboot.Proof(s, root, registry)
	if err != nil {
		return err
	}
	if s.RootSandboxTask != root.TaskID || facts.Origin.Details["rootSandboxPhase"] != root.Phase || facts.Origin.Details["recoveryFreezeState"] != "" {
		return errors.New("SANDBOX_MAINTENANCE_OWNER_CHANGED")
	}
	if action == "reset" {
		runtime, ok := n.Preparation.(resetRuntime)
		if !ok {
			return errors.New("SANDBOX_RESET_UNAVAILABLE")
		}
		if root.Phase != "active" || len(facts.Origin.Mounts) != 1 || facts.Origin.Mounts[0] != "/ext_overlay" {
			return errors.New("SANDBOX_RESET_ACTIVE_ROOT_REQUIRED")
		}
		if err = runtime.CheckReset(ctx, root); err != nil {
			return err
		}
		config, err := runtime.InspectResetMount(ctx, root)
		if err != nil {
			return err
		}
		if !config.Valid() {
			return errors.New("ROOT_RESET_MOUNT_CONFIG_UNKNOWN: 无法核实独立挂载配置，暂不能重置")
		}
		return n.resetHeadroom(s, root)
	}
	if action == "commit" {
		runtime, ok := n.Preparation.(commitRuntime)
		if !ok {
			return errors.New("ROOT_COMMIT_UNAVAILABLE")
		}
		if root.Phase != "active" || len(facts.Origin.Mounts) != 1 || facts.Origin.Mounts[0] != "/ext_overlay" {
			return errors.New("ROOT_COMMIT_ACTIVE_ROOT_REQUIRED")
		}
		if err = runtime.CheckCommit(ctx, root); err != nil {
			return err
		}
		return n.resetHeadroom(s, root)
	}
	if action == "reenter" {
		if root.Phase != "exited" || len(facts.Origin.Mounts) > 0 || len(facts.Filesystem.Mounts) > 0 {
			return errors.New("SANDBOX_REENTER_ROOT_STILL_MOUNTED")
		}
		for _, r := range []inventory.Resource{facts.Origin, facts.Filesystem} {
			for _, c := range r.Consumers {
				if c.ID != root.ConsumerID() {
					return errors.New("SANDBOX_REENTER_ROOT_REFERENCED")
				}
			}
		}
		current, _, err := n.maintenanceCurrent(s, root)
		if err != nil {
			return err
		}
		base, ok := s.Resource(current.ResourceID)
		if !ok {
			return errors.New("SANDBOX_BASE_UNKNOWN")
		}
		startup, ok := n.Preparation.(SnapshotPreparation)
		if !ok {
			return errors.New(BootUnavailable)
		}
		firmware, err := startup.CheckSnapshot(ctx, s, facts.PV, base)
		if err != nil {
			return err
		}
		if firmware != root.FirmwareID {
			return errors.New("SANDBOX_RETAINED_ROOT_FIRMWARE_CHANGED")
		}
	}
	return nil
}
