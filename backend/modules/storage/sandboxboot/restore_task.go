package sandboxboot

import (
	"encoding/json"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
)

// The immutable boot owner accepts only the exact original signed task. New
// fields bind the point's snapshot UUID and base; existing create/delete task
// parameters cannot be reused as a restore request.
func MatchesRestoreTask(task execution.Task, r RestoreIntent) bool {
	return task.State == execution.AwaitingReboot && MatchesRestoreBinding(task, r)
}

// MatchesRestoreBinding validates immutable acceptance, including after a task has failed.
func MatchesRestoreBinding(task execution.Task, r RestoreIntent) bool {
	var p struct {
		RootTaskID       string                                                           `json:"rootTaskId"`
		RootBootID       string                                                           `json:"rootBootId"`
		RootSnapshotUUID string                                                           `json:"rootSnapshotUuid"`
		RootBase         *BaseIdentity                                                    `json:"rootBase"`
		Draft            struct{ Owner, SourceID, Action, PointID string }                `json:"draft"`
		Source           struct{ Owner, ID, ResourceID, Kind string }                     `json:"source"`
		Point            *struct{ ID, Owner, SourceID, Scope, Consistency, State string } `json:"point"`
	}
	return task.ID == r.TaskID && task.Plan.Request.Action == "recovery-restore" &&
		len(task.Plan.Request.Targets) == 1 && task.Plan.Request.Targets[0].ID == "lv:"+r.Root.Volume.UUID && task.Plan.Request.Targets[0].Mode == "maintain" &&
		json.Unmarshal(task.Plan.Request.Parameters, &p) == nil && p.RootTaskID == r.Root.TaskID && p.RootBootID == r.BeforeBootID && p.RootSnapshotUUID == r.SnapshotUUID && p.RootBase != nil && *p.RootBase == r.Base &&
		p.Draft.Owner == "system" && p.Draft.SourceID == r.Root.Volume.ID && p.Draft.Action == "restore" && p.Draft.PointID == r.PointID &&
		p.Source.Owner == "system" && p.Source.ID == r.Root.Volume.ID && p.Source.ResourceID == "lv:"+r.Root.Volume.UUID && p.Source.Kind == "root_overlay" &&
		p.Point != nil && p.Point.ID == r.PointID && p.Point.Owner == "system" && p.Point.SourceID == r.Root.Volume.ID && p.Point.Scope == "root_overlay" && p.Point.Consistency == "filesystem" && p.Point.State == "available"
}
