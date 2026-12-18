package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/attention"
	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/labsource"
	"github.com/istoreos/quickstart/backend/modules/storage/lvm"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
)

// Two invocations deliberately discard all service/manager memory between the
// successful native lvcreate/process exit and UUID reconciliation. Never creates
// another pool or selects a caller-supplied block path.
func genericLostResult(ctx context.Context, finish bool) (result map[string]any, err error) {
	evidence := os.Getenv("QS_M2_RESUME_EVIDENCE")
	if filepath.Dir(evidence) != labsource.BaseDir || !strings.HasPrefix(filepath.Base(evidence), "m2-generic-") || !strings.HasSuffix(evidence, ".img.evidence.json") {
		return nil, errors.New("exclusive M2 evidence required")
	}
	raw, e := os.ReadFile(evidence)
	if e != nil {
		return nil, e
	}
	var fixture struct {
		Image, RunID, SourceIdentity string
		Pool                         ownership.Pool
	}
	if e = json.Unmarshal(raw, &fixture); e != nil {
		return nil, e
	}
	if fixture.Image != filepath.Join(labsource.BaseDir, fixture.RunID+".img") || evidence != fixture.Image+".evidence.json" {
		return nil, errors.New("M2 evidence path mismatch")
	}
	key, e := labsource.VerifyImage(fixture.Image)
	if e != nil || key != fixture.SourceIdentity || key != fixture.Pool.Source.Key {
		return nil, errors.New("enrolled pool source mismatch")
	}
	result = map[string]any{"kind": "native-lost-lvcreate-result", "physicalHardware": false, "image": fixture.Image, "runID": fixture.RunID, "poolID": fixture.Pool.ID, "createPID": os.Getpid()}
	proofPath := fixture.Image + ".lost-result.json"
	if finish {
		raw, e = os.ReadFile(proofPath)
		if e != nil {
			return result, e
		}
		if e = json.Unmarshal(raw, &result); e != nil {
			return result, e
		}
		if result["poolID"] != fixture.Pool.ID || result["image"] != fixture.Image {
			return result, errors.New("lost-result proof belongs to another pool")
		}
	} else {
		f, e := os.OpenFile(proofPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if e != nil {
			return result, e
		}
		f.Close()
	}
	persist := func() error {
		b, e := json.MarshalIndent(result, "", "  ")
		if e != nil {
			return e
		}
		return os.WriteFile(proofPath, append(b, '\n'), 0600)
	}
	defer func() {
		if err != nil {
			result["error"] = err.Error()
		}
		_ = persist()
	}()
	reader := inventory.New(inventory.SystemHost{})
	tasks := execution.New(reader, "/etc/quickstart/storage/tasks")
	store := ownership.Store{Path: ownership.Path}
	reg, _, e := store.Load()
	if e != nil {
		return result, e
	}
	found := false
	for _, p := range reg.Pools {
		if p == fixture.Pool {
			found = true
		}
	}
	if !found {
		return result, errors.New("exclusive pool ownership changed")
	}
	provider := lvm.Provider(lvm.Native{Reader: reader})
	if !finish {
		provider = lostNativeResult{Native: lvm.Native{Reader: reader}}
	}
	service := lvm.New(reader, tasks, provider, store)
	alerts := attention.New(attention.NativeSource{Reader: reader, Tasks: tasks}, tasks, nil, attention.StatePath)
	service.SetInitialAlias(func(c context.Context, id, key, name string) error {
		return alerts.InitialAlias(c, attention.Binding{ID: id, Identity: key}, name)
	})
	draft := lvm.Draft{Kind: "create-system-volume", ResourceID: "lv:" + fixture.Pool.PoolUUID, Name: "M2 创建结果丢失", Bytes: "33554432", Initialization: "raw"}
	expected := "failed"
	label := "create-lost-result"
	if finish {
		expected, label = "succeeded", "finish-lost-result"
		id, _ := result["observedResourceID"].(string)
		draft = lvm.Draft{Kind: "finish-system-volume", ResourceID: id}
		if id == "" {
			var pending ownership.Volume
			for _, v := range reg.Volumes {
				if v.ID == result["volumeID"] && v.PoolID == fixture.Pool.ID {
					pending = v
				}
			}
			if pending.ID == "" || pending.UUID != "" || pending.State != "preparing" {
				return result, errors.New("crashed creation intent missing or changed")
			}
			var found inventory.Resource
			matches := 0
			for _, r := range reader.Snapshot(ctx, true).Resources {
				if r.Kind == "lv" && r.Name == pending.Name && r.Details["vgUUID"] == fixture.Pool.VGUUID && strings.Contains(","+r.Details["lv_tags"]+",", ","+ownership.VolumeTag(pending.ID)+",") {
					found = r
					matches++
				}
			}
			if matches != 1 || found.Filesystem != "" || len(found.Mounts) > 0 || found.Protected || !found.Identity.Reliable {
				return result, errors.New("crashed native result not uniquely observed")
			}
			accepted, ok := result["create-lost-result"].(map[string]any)
			if !ok {
				return result, errors.New("accepted crash task ID missing")
			}
			old, e := tasks.Reconcile(ctx, accepted["id"].(string), true, true)
			if e != nil {
				return result, e
			}
			result["interruptedCreate"] = map[string]any{"id": old.ID, "state": old.State, "steps": old.Steps}
			id = found.ID
			result["observedResourceID"], result["observedLVUUID"] = id, found.Identity.UUID
			draft.ResourceID = id
		}
	}
	p, e := service.Preflight(ctx, []lvm.Draft{draft}, true)
	if e != nil {
		return result, e
	}
	if !finish {
		result["volumeID"] = p.Volume.ID
	}
	task, e := service.Apply(ctx, p.Plan, fixture.RunID+"-"+label, p.Confirmation, true, true)
	if e != nil {
		return result, e
	}
	result[label] = map[string]any{"id": task.ID, "state": task.State}
	if e = persist(); e != nil {
		return result, e
	}
	for task.State == "queued" || task.State == "running" {
		select {
		case <-ctx.Done():
			return result, ctx.Err()
		case <-time.After(300 * time.Millisecond):
		}
		task, e = tasks.Get(task.ID)
		if e != nil {
			return result, e
		}
	}
	result[label] = map[string]any{"id": task.ID, "state": task.State, "steps": task.Steps}
	if task.State != expected {
		return result, fmt.Errorf("lost-result %s: %s", label, task.Error)
	}
	reg, _, e = store.Load()
	if e != nil {
		return result, e
	}
	var volume ownership.Volume
	for _, v := range reg.Volumes {
		if v.ID == result["volumeID"] && v.PoolID == fixture.Pool.ID {
			volume = v
		}
	}
	snap := reader.Snapshot(ctx, true)
	matches := []inventory.Resource{}
	for _, r := range snap.Resources {
		if r.Kind == "lv" && r.Name == volume.Name && r.Details["vgUUID"] == fixture.Pool.VGUUID {
			matches = append(matches, r)
		}
	}
	if len(matches) != 1 || volume.ID == "" {
		return result, errors.New("lost-result LV missing/ambiguous")
	}
	lv := matches[0]
	if !lv.Identity.Reliable || lv.Protected || lv.Owner != "system" || lv.Filesystem != "" || len(lv.Mounts) > 0 || lv.Capacity.BlockBytes == nil || *lv.Capacity.BlockBytes != "33554432" {
		return result, errors.New("lost-result actual blank LV changed")
	}
	for _, r := range snap.Resources {
		if r.Kind == "filesystem" && len(r.Parents) == 1 && r.Parents[0] == lv.ID {
			return result, errors.New("raw lost-result acquired a filesystem")
		}
	}
	if !finish {
		if volume.UUID != "" || volume.State != "preparing" {
			return result, errors.New("expected unrecorded UUID gap was not reached")
		}
		result["observedResourceID"], result["observedLVUUID"] = lv.ID, lv.Identity.UUID
	} else {
		if volume.State != "ready" || volume.UUID != result["observedLVUUID"] || lv.ID != result["observedResourceID"] {
			return result, errors.New("reconciled UUID differs from durable observed proof")
		}
		result["separateProcessContinuationVerified"] = true
		result["finishPID"] = os.Getpid()
	}
	return result, nil
}

type lostNativeResult struct{ lvm.Native }

func (n lostNativeResult) Open(ctx context.Context, r inventory.Resource, check func(context.Context) error) (lvm.Bound, error) {
	b, e := n.Native.Open(ctx, r, check)
	if e != nil {
		return nil, e
	}
	return &lostNativeBound{Bound: b}, nil
}

type lostNativeBound struct{ lvm.Bound }

func (b *lostNativeBound) CreateVolume(ctx context.Context, p ownership.Pool, v ownership.Volume, size uint64) error {
	if e := b.Bound.CreateVolume(ctx, p, v, size); e != nil {
		return e
	}
	// Deliberate experiment process crash after the real command has returned
	// and its command journal is durable, before the workflow saves LV UUID.
	os.Exit(93)
	return errors.New("unreachable native crash marker")
}
