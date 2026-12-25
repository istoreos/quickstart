package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/approved"
	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/raidexec"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
)

type probeTarget struct{ path, mode string }
type probeKey struct{}

func runSessionProbe(ctx context.Context, reader *inventory.Collector, manager *execution.Manager, action string, body map[string]any, targets []probeTarget, capabilities []string, extra map[string]string, run func(context.Context, *raidexec.Session) error) (execution.Task, error) {
	return runApprovedProbe(ctx, reader, manager, action, body, targets, capabilities, extra, func(taskCtx context.Context) error {
		session, err := raidexec.Open(taskCtx)
		if err != nil {
			return err
		}
		defer session.Close()
		return run(taskCtx, session)
	})
}

func runApprovedProbe(ctx context.Context, reader *inventory.Collector, manager *execution.Manager, action string, body map[string]any, targets []probeTarget, capabilities []string, extra map[string]string, run func(context.Context) error) (execution.Task, error) {
	raw, _ := json.Marshal(body)
	digest := sha256.Sum256(raw)
	params := map[string]string{"requestDigest": hex.EncodeToString(digest[:])}
	for k, v := range extra {
		params[k] = v
	}
	parameters, _ := json.Marshal(params)
	snapshot := reader.Snapshot(ctx, true)
	request := writeguard.Request{Action: action, Capabilities: capabilities, Parameters: parameters}
	for _, target := range targets {
		found := false
		for _, r := range snapshot.Resources {
			if r.CurrentPath == target.path && r.Kind != "filesystem" && r.Kind != "unallocated-range" {
				request.Targets = append(request.Targets, writeguard.Target{ID: r.ID, Mode: target.mode})
				found = true
				break
			}
		}
		if !found {
			return execution.Task{}, errors.New("probe target not found: " + target.path)
		}
	}
	plan, err := manager.Preflight(ctx, request, true)
	if err != nil {
		return execution.Task{}, err
	}
	key, _ := ctx.Value(probeKey{}).(string)
	if key == "" {
		key = fmt.Sprintf("raid-native-session-%d", time.Now().UnixNano())
	}
	task, err := manager.Submit(ctx, plan, key, true, []execution.Step{{Name: "native-session probe: " + action, Run: func(taskCtx context.Context) error {
		return run(approved.With(taskCtx, plan.Request, plan.Check, reader))
	}}})
	if err != nil {
		return task, err
	}
	for task.State == "queued" || task.State == "running" {
		select {
		case <-ctx.Done():
			return task, ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
		task, err = manager.Get(task.ID)
		if err != nil {
			return task, err
		}
	}
	if task.State != "succeeded" {
		return task, errors.New(task.Error)
	}
	return task, nil
}
