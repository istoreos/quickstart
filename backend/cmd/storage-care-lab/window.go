package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"github.com/istoreos/quickstart/backend/modules/storage/maintenance"
)

type pausedOwner struct{ maintenance.Native }

func (n pausedOwner) Start(ctx context.Context, r inventory.Resource, action string) (maintenance.Report, error) {
	report, e := n.Native.Start(ctx, r, action)
	if e != nil {
		return report, e
	}
	raw, _ := json.Marshal(map[string]any{"taskId": lease.TaskID(ctx), "pid": os.Getpid(), "nativeReport": report, "scope": "fixture captures real command evidence, intentionally withheld from production maintenance state"})
	if e = os.WriteFile(filepath.Join(toolsDir, "window.json"), raw, 0600); e != nil {
		return report, e
	}
	<-ctx.Done()
	return report, ctx.Err()
}
func crashWindow(ctx context.Context, r inventory.Resource, reader *inventory.Collector) (any, error) {
	if _, e := os.Lstat(filepath.Join(toolsDir, "window.json")); !os.IsNotExist(e) {
		return nil, errors.New("existing window fixture; no replay")
	}
	manager := execution.New(reader, "/etc/quickstart/storage/tasks")
	svc := maintenance.New(reader, manager, pausedOwner{maintenance.Native{Reader: reader}}, maintenance.StatePath)
	preview, e := svc.Preview(ctx, r.ID, "check", true)
	if e != nil {
		return nil, e
	}
	task, e := svc.Apply(ctx, maintenance.Apply{Preview: preview, Key: "m08-crash-window-" + time.Now().UTC().Format("20060102T150405.000000000"), Confirm: r.Identity.Key}, true)
	if e != nil {
		return nil, e
	}
	_ = json.NewEncoder(os.Stdout).Encode(map[string]any{"acceptedTaskId": task.ID, "pid": os.Getpid()})
	<-ctx.Done()
	return nil, ctx.Err()
}
func verifyWindow(ctx context.Context, r inventory.Resource, reader *inventory.Collector) (any, error) {
	var window struct {
		TaskID       string             `json:"taskId"`
		NativeReport maintenance.Report `json:"nativeReport"`
	}
	raw, e := os.ReadFile(filepath.Join(toolsDir, "window.json"))
	if e != nil {
		return nil, e
	}
	if e = json.Unmarshal(raw, &window); e != nil {
		return nil, e
	}
	manager := execution.New(reader, "/etc/quickstart/storage/tasks")
	original, e := manager.Get(window.TaskID)
	if e != nil {
		return nil, e
	}
	if original.State != "running" || original.Plan.Request.Action != "storage-maintenance" {
		return nil, errors.New("window task not original interrupted worker")
	}
	svc := maintenance.New(reader, manager, maintenance.Native{Reader: reader}, maintenance.StatePath)
	observed, e := svc.Refresh(ctx, r.ID, true)
	if e != nil {
		return nil, e
	}
	st, e := svc.State()
	if e != nil {
		return nil, e
	}
	tracking := false
	for _, a := range st.Active {
		if a.Binding.ID == r.ID && a.Report.State == "unknown" {
			tracking = true
		}
	}
	if observed.State != "unknown" || !tracking {
		return nil, errors.New("unknown acceptance incorrectly cleared or completed")
	}
	reviewed, e := manager.Reconcile(ctx, window.TaskID, true, true)
	if e != nil {
		return nil, e
	}
	if reviewed.State != "failed" {
		return nil, errors.New("interrupted task was not explicitly acknowledged")
	}
	if e = svc.AcknowledgeUnknown(ctx, r.ID, r.Identity.Key, true); e != nil {
		return nil, e
	}
	st, e = svc.State()
	if e != nil {
		return nil, e
	}
	for _, a := range st.Active {
		if a.Binding.ID == r.ID {
			return nil, fmt.Errorf("reservation not released after explicit idle acknowledgement")
		}
	}
	return map[string]any{"originalTask": original, "reviewedTask": reviewed, "actualCommandEvidence": window.NativeReport, "unknownRead": observed, "unknownPreservedBeforeAcknowledgement": tracking, "scope": "real MD command then killed worker before result checkpoint; no command resubmission or inferred completion"}, nil
}
