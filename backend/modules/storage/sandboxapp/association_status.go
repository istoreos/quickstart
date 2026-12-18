package sandboxapp

import (
	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/sandboxboot"
)

// Display-only projection of the external intent. It grants no mutation or
// boot permission; the owning signed preflight must recheck actual facts.
type Restoration struct {
	TaskID       string `json:"taskId"`
	PointID      string `json:"pointId"`
	RootTaskID   string `json:"rootTaskId"`
	SourceID     string `json:"sourceId"`
	ResourceID   string `json:"resourceId"`
	BeforeBootID string `json:"beforeBootId"`
	Phase        string `json:"phase"`
	TaskState    string `json:"taskState"`
}

func (n Service) pendingRestoration(status *Status) {
	r, _, err := n.RootRestores.Load()
	if err != nil || r == nil {
		return
	}
	root, _, err := n.Roots.Load()
	if err != nil || root != nil && (root.TaskID != r.Root.TaskID || root.Pool != r.Root.Pool || root.Volume != r.Root.Volume || root.FirmwareID != r.Root.FirmwareID || root.BaseUUID != r.Root.BaseUUID || root.BeforeBootID != r.Root.BeforeBootID) {
		return
	}
	status.Restoration = &Restoration{TaskID: r.TaskID, PointID: r.PointID, RootTaskID: r.Root.TaskID, SourceID: r.Root.Volume.ID, ResourceID: "lv:" + r.Root.Volume.UUID, BeforeBootID: r.BeforeBootID, Phase: r.Phase, TaskState: "unknown"}
	status.Association = &Association{Name: r.Root.Volume.Name, Bytes: r.Root.Volume.ReservationBytes, ResourceID: "lv:" + r.Root.Volume.UUID, VolumeID: r.Root.Volume.ID, TaskID: r.Root.TaskID, TaskState: "unknown", Phase: r.Root.Phase, Reason: "原沙箱卷和恢复来源保留；请核对原恢复任务"}
	if n.Tasks != nil {
		task, e := n.Tasks.Peek(r.TaskID)
		if e == nil && sandboxboot.MatchesRestoreBinding(task, *r) {
			status.Restoration.TaskState = task.State
		}
	}
}

type Association struct {
	Name       string `json:"name"`
	Bytes      string `json:"bytes"`
	ResourceID string `json:"resourceId"`
	VolumeID   string `json:"volumeId"`
	TaskID     string `json:"taskId"`
	TaskState  string `json:"taskState"`
	Phase      string `json:"phase"`
	Reason     string `json:"reason"`
}

// Only reads the accepted record. GET must never acquire the write lease,
// acknowledge interruption, reconcile a reboot or manufacture a new plan.
// Returning true keeps reserved/unknown associations out of new selection.
func (n Service) associationStatus(status *Status) bool {
	if err := n.RootRestores.CheckNoPending(); err != nil {
		status.State = "unknown"
		status.EnableReason = err.Error()
		status.ResumeReason = err.Error()
		status.PointReason = err.Error()
		status.MaintenanceReason = err.Error()
		status.Reason = err.Error()
		n.pendingRestoration(status)
		return true
	}
	if err := n.Maintenances.CheckNoPending(); err != nil {
		status.State = "unknown"
		status.Reason = err.Error()
		status.EnableReason, status.ResumeReason, status.PointReason, status.MaintenanceReason = status.Reason, status.Reason, status.Reason, status.Reason
		return true
	}
	root, _, err := n.Roots.Load()
	if err != nil {
		status.State = "unknown"
		status.EnableReason = "SANDBOX_ASSOCIATION_UNKNOWN: 沙箱关联未核实，保留原任务与卷，暂停选择"
		status.Reason = status.EnableReason
		return true
	}
	if root == nil {
		if status.Current.Kind == "managed-lv" {
			status.State = "unknown"
			status.EnableReason = "SANDBOX_ASSOCIATION_MISSING: 已观察到 LV 根挂载，但缺少受管启动关联，暂停变更"
			return true
		}
		return false
	}
	status.State = "unknown"
	association := &Association{Name: root.Volume.Name, Bytes: root.Volume.ReservationBytes, ResourceID: "lv:" + root.Volume.UUID, VolumeID: root.Volume.ID, TaskID: root.TaskID, Phase: root.Phase, Reason: "启动关联已保留，原任务状态尚未核实"}
	status.Association = association
	status.EnableReason = "SANDBOX_EXISTING_INTENT: 保留原卷与任务；不能从新建入口初始化第二个来源"
	if n.Tasks == nil {
		return true
	}
	task, err := n.Tasks.Peek(root.TaskID)
	if err == nil {
		err = acceptedRoot(task.Plan, *root)
	}
	if err != nil {
		association.Reason = "原受理任务未核实；保留关联，暂停变更"
		return true
	}
	association.TaskState = task.State
	switch task.State {
	case "queued", "running", execution.AwaitingReboot:
		status.State = "starting"
		association.Reason = "正在开启；以原任务和实际新启动读回核实结果，不重复初始化"
	case "failed", "interrupted":
		status.State = "failed"
		association.Reason = task.Error
		if association.Reason == "" {
			association.Reason = "开启未完成，保留原卷与已完成阶段"
		}
	case "succeeded":
		current := status.Current
		if root.Phase == "boot-failed" && root.ObservedBootID == status.BootID && root.ObservedBootID != root.BeforeBootID && current.Kind == "base" && current.UUID == root.BaseUUID {
			status.State = "failed"
			association.Reason = "历史开启任务已成功；当前启动未启用原沙箱，原卷与文件保留"
		} else if root.Phase == "active" && root.ObservedBootID == status.BootID && root.ObservedBootID != root.BeforeBootID && current.Kind == "managed-lv" && current.ResourceID == association.ResourceID && current.LVUUID == root.Volume.UUID && current.VGUUID == root.Pool.VGUUID && current.UUID == root.Volume.FSUUID {
			status.State = "running"
			association.Reason = "当前启动与原沙箱卷已核实"
		} else {
			association.Reason = "当前启动未核实为原沙箱；保留关联与卷，不重新初始化"
		}
	}
	return true
}
