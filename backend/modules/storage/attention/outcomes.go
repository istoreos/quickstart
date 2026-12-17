package attention

import (
	"encoding/json"
	"sort"
	"strings"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/filebacking"
)

func confirmedTargets(task execution.Task) []Binding {
	out := []Binding{}
	for _, target := range task.Plan.Request.Targets {
		for _, r := range task.Plan.Check.Resources {
			if r.ID == target.ID && r.Identity.Reliable && r.Identity.Key != "" {
				out = append(out, Binding{r.ID, r.Identity.Key})
				break
			}
		}
	}
	return out
}

// Only a terminal execution outcome is health evidence. Reconcile deliberately
// marks acknowledged interruptions failed to release the writer, with unknown or
// not-run steps; that metadata operation is not a new failed backup.
func definiteBackup(task execution.Task) bool {
	if task.State != "failed" && task.State != "succeeded" {
		return false
	}
	failed := false
	for _, step := range task.Steps {
		switch step.State {
		case "unknown", "running", "pending":
			return false
		case "failed":
			failed = true
		}
	}
	var response struct {
		State string `json:"state"`
	}
	if len(task.Response) > 0 && string(task.Response) != "null" {
		if json.Unmarshal(task.Response, &response) != nil {
			return false
		}
		if response.State != "" && response.State != task.State {
			return false
		}
	}
	return task.State != "failed" || len(task.Steps) == 0 || failed || response.State == "failed"
}

func backupOutcomes(tasks []execution.Task) ([]Signal, []BackupCorrection) {
	latest := map[Binding]execution.Task{}
	sources := map[Binding]bool{}
	dependencies := map[Binding]bool{}
	uncertain := map[Binding]time.Time{}
	canCorrect := true
	for _, task := range tasks {
		if !strings.HasPrefix(task.Plan.Request.Action, "backup-") {
			continue
		}
		targets := confirmedTargets(task)
		var p struct {
			Source struct {
				ResourceID string `json:"resourceId"`
			} `json:"source"`
			Destination struct {
				ResourceID string `json:"resourceId"`
			} `json:"destination"`
		}
		sourceID := ""
		if len(task.Plan.Request.Parameters) > 0 {
			if json.Unmarshal(task.Plan.Request.Parameters, &p) != nil {
				canCorrect = false
				continue
			}
			if task.Plan.Request.Action == "backup-create" {
				sourceID = p.Source.ResourceID
			} else if task.Plan.Request.Action == "backup-restore" {
				sourceID = p.Destination.ResourceID
			}
		} else if len(targets) == 1 {
			sourceID = targets[0].ID
		} // Legacy single-target journals.
		var source Binding
		for _, b := range targets {
			if b.ID == sourceID {
				source = b
				break
			}
		}
		if source.ID == "" {
			canCorrect = false
			continue
		} // Unknown scope cannot prove recovery.
		sources[source] = true
		for _, b := range targets {
			if b != source {
				dependencies[b] = true
			}
		}
		if !definiteBackup(task) {
			if task.State == "failed" {
				for _, b := range targets {
					if b != source && uncertain[b].Before(task.UpdatedAt) {
						uncertain[b] = task.UpdatedAt
					}
				}
			}
			continue
		}
		old, ok := latest[source]
		if !ok || old.UpdatedAt.Before(task.UpdatedAt) {
			latest[source] = task
		} else if old.UpdatedAt.Equal(task.UpdatedAt) && old.State != task.State {
			old.State = "unknown"
			latest[source] = old
		}
	}
	values := []Signal{}
	corrections := []BackupCorrection{}
	for _, b := range sortedBindings(sources) {
		if task, ok := latest[b]; ok {
			message := "备份失败；查看原任务，原数据与恢复点需分别核实"
			if task.Plan.Request.Action == "backup-restore" {
				message = "文件恢复失败；查看原恢复任务，目标文件与原备份需分别核实"
			}
			values = append(values, Signal{b, "backup-failed", task.State == "failed" || task.State == "succeeded", task.State == "failed", message})
		}
	}
	// Repair only dependency-only alerts reactivated by acknowledged uncertain work.
	// Older unresolved alerts are outside this repair and remain for verification.
	// A resource that is itself any backup/restore source (including unknown work)
	// keeps its own outcome; incomplete scope disables this correction altogether.
	if canCorrect {
		for _, b := range sortedBindings(dependencies) {
			if !sources[b] && !uncertain[b].IsZero() {
				corrections = append(corrections, BackupCorrection{b, uncertain[b]})
			}
		}
	}
	return values, corrections
}
func sortedBindings(values map[Binding]bool) []Binding {
	out := []Binding{}
	for b := range values {
		out = append(out, b)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].ID != out[j].ID {
			return out[i].ID < out[j].ID
		}
		return out[i].Identity < out[j].Identity
	})
	return out
}

// Successful, verified journal receipts remain usable after the registry entry
// is gone. Never retire a disk because its pathname disappeared or was reused.
func retiredImages(tasks []execution.Task) map[string]string {
	out := map[string]string{}
	for _, task := range tasks {
		if task.State != "succeeded" || task.Plan.Request.Action != "loop-image" || len(task.Steps) == 0 {
			continue
		}
		complete := true
		for _, step := range task.Steps {
			if step.State != "succeeded" {
				complete = false
			}
		}
		if !complete {
			continue
		}
		var p struct {
			Action string            `json:"action"`
			Image  filebacking.Image `json:"image"`
		}
		var result filebacking.Image
		if json.Unmarshal(task.Plan.Request.Parameters, &p) != nil || json.Unmarshal(task.Response, &result) != nil || !filebacking.IDPattern.MatchString(p.Image.ID) || p.Image.Inode == 0 || p.Image.ParentInode == 0 || result.ID != p.Image.ID || result.Inode != p.Image.Inode || result.ParentInode != p.Image.ParentInode || result.Path != p.Image.Path {
			continue
		}
		if p.Action == "delete" && p.Image.Created && result.Created && result.Phase == "deleted" {
			out["file-image:"+p.Image.ID] = "镜像已按确认任务删除并退出管理；历史问题保留，不表示数据已恢复"
		}
		if p.Action == "forget" && result.Phase == "forgotten" {
			out["file-image:"+p.Image.ID] = "镜像已按确认任务移除登记并退出管理；文件保留，不表示数据已恢复"
		}
	}
	return out
}

func resolveCondition(d *document, b Binding, kind, reason string, now time.Time) {
	for i := range d.Events {
		e := &d.Events[i]
		if e.Binding != b || e.Kind != kind {
			continue
		}
		if e.Active {
			e.Active = false
			e.RecoveredAt = &now
			e.ChangedAt = now
			queue(d, *e, "recovered", now)
		}
		e.Resolution = reason
	}
}
