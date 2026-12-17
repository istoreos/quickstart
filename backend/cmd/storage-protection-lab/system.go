package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/ext4"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/labsource"
	"github.com/istoreos/quickstart/backend/modules/storage/lvm"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"github.com/istoreos/quickstart/backend/modules/storage/recovery"
	"golang.org/x/sys/unix"
)

const systemPool = "9a43cbc1f3789cd89651620b_apps"

func waitTask(ctx context.Context, m *execution.Manager, id string) (execution.Task, error) {
	for {
		task, e := m.Get(id)
		if e != nil {
			return task, e
		}
		if task.State != "queued" && task.State != "running" {
			if task.State != "succeeded" {
				return task, errors.New("native task did not succeed; preserve original record")
			}
			return task, nil
		}
		select {
		case <-ctx.Done():
			return task, ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
}
func systemProbe(ctx context.Context, mode string) (any, error) {
	reader := inventory.New(inventory.SystemHost{})
	tasks := execution.New(reader, "/etc/quickstart/storage/tasks")
	provider := recovery.SystemPoints{Reader: reader, Ownership: ownership.Store{Path: ownership.Path}}
	if mode == "system-online-ack" {
		task, e := tasks.LookupKey("m10-3d0a-system-point-online-sample")
		if e != nil {
			return nil, e
		}
		return tasks.Reconcile(ctx, task.ID, true, true)
	}
	if mode == "system-list" {
		sources, e := provider.Sources(ctx, "")
		return map[string]any{"sources": sources}, e
	}
	registry, _, e := (ownership.Store{Path: ownership.Path}).Load()
	if e != nil {
		return nil, e
	}
	var pool ownership.Pool
	for _, p := range registry.Pools {
		if p.ID == systemPool {
			pool = p
		}
	}
	if pool.ID == "" || pool.Source.ParentKey == "" || pool.Source.Sector != "4096" {
		return nil, errors.New("exact M05 4Kn test pool not available")
	}
	entries, e := os.ReadDir(labsource.BaseDir)
	if e != nil {
		return nil, e
	}
	proved := false
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), "m05-3d0a-") || !strings.HasSuffix(entry.Name(), ".img") {
			continue
		}
		key, e := labsource.VerifyImage(filepath.Join(labsource.BaseDir, entry.Name()))
		if e == nil && key == pool.Source.ParentKey {
			proved = true
		}
	}
	if !proved {
		return nil, errors.New("pool PV is not an enrolled M05 task image")
	}
	if mode == "system-volume" {
		key := "m10-3d0a-create-recovery-volume"
		task, e := tasks.LookupKey(key)
		if os.IsNotExist(e) {
			svc := lvm.New(reader, tasks, lvm.Native{Reader: reader}, ownership.Store{Path: ownership.Path})
			preview, e := svc.Preflight(ctx, []lvm.Draft{{Kind: "create-system-volume", ResourceID: "lv:" + pool.PoolUUID, Purpose: "docker", Bytes: "134217728"}}, true)
			if e != nil {
				return nil, e
			}
			task, e = svc.Apply(ctx, preview.Plan, key, preview.Confirmation, true, true)
			if e != nil {
				return nil, e
			}
		} else if e != nil {
			return nil, e
		}
		task, e = waitTask(ctx, tasks, task.ID)
		if e != nil {
			return task, e
		}
		var params lvm.Parameters
		if json.Unmarshal(task.Plan.Request.Parameters, &params) != nil || len(params.Operations) != 1 || params.Operations[0].Pool.ID != systemPool {
			return nil, errors.New("original task scope differs")
		}
		registry, _, e = (ownership.Store{Path: ownership.Path}).Load()
		if e != nil {
			return nil, e
		}
		for _, v := range registry.Volumes {
			if v.ID == params.Operations[0].Volume.ID && v.PoolID == systemPool && v.State == "ready" {
				if e = os.WriteFile(filepath.Join(toolsDir, "system-fixture.json"), mustJSON(v), 0600); e != nil {
					return nil, e
				}
				return map[string]any{"task": task, "volume": v}, nil
			}
		}
		return nil, errors.New("created test volume not ready in owner registration")
	}
	raw, e := os.ReadFile(filepath.Join(toolsDir, "system-fixture.json"))
	if e != nil {
		return nil, e
	}
	var fixture ownership.Volume
	if json.Unmarshal(raw, &fixture) != nil || fixture.PoolID != systemPool || fixture.UUID == "" {
		return nil, errors.New("fixture volume identity invalid")
	}
	matched := false
	for _, v := range registry.Volumes {
		if v == fixture {
			matched = true
		}
	}
	if !matched {
		return nil, errors.New("fixture owner registration changed")
	}
	if mode == "system-native-resume" {
		return resumeProbe(ctx, tasks, reader, pool, fixture)
	}
	if mode == "system-freeze-fault-install" {
		return installFreezeFault(pool, fixture)
	}
	if mode == "system-online-point" || mode == "system-online-fault-timeout" || mode == "system-online-fault-crash" || mode == "system-online-fault-crash-v2" {
		path := "/mnt/quickstart-m10-3d0a-system"
		if e = tasks.WithHostLease(ctx, func(ctx context.Context) error {
			facts, e := lvm.InspectRecovery(reader.Snapshot(ctx, true), pool, fixture)
			if e != nil {
				return e
			}
			if len(facts.Filesystem.Mounts) > 0 {
				if len(facts.Filesystem.Mounts) == 1 && facts.Filesystem.Mounts[0] == path {
					return nil
				}
				return errors.New("unexpected existing fixture mount")
			}
			if e = lvm.OfflineRecovery(facts); e != nil {
				return e
			}
			if e = (ext4.System{}).CheckMount(ctx, ext4.MountIntent{UUID: fixture.FSUUID, Source: facts.Filesystem.CurrentPath, Target: path}); e != nil {
				return e
			}
			return (ext4.System{}).Mount(ctx, facts.Filesystem, path)
		}); e != nil {
			return nil, e
		}
		key := "m10-3d0a-system-point-online-sample-v3"
		faultKind := ""
		if mode == "system-online-fault-timeout" || mode == "system-online-fault-crash" || mode == "system-online-fault-crash-v2" {
			faultKind = strings.TrimPrefix(mode, "system-online-fault-")
			key = "m10-3d0a-system-freeze-" + faultKind + "-v1"
			if mode == "system-online-fault-crash-v2" {
				faultKind = "crash"
				key = "m10-3d0a-system-freeze-crash-v2"
			}
		}
		task, e := tasks.LookupKey(key)
		if os.IsNotExist(e) {
			svc := recovery.New(reader, tasks, provider)
			preview, e := svc.Preview(ctx, recovery.Draft{Owner: "system", SourceID: fixture.ID, Action: "create", Name: "QuickStart M10 filesystem-consistent sample"}, true, "")
			if e != nil {
				return nil, e
			}
			if faultKind != "" {
				if e = os.WriteFile(filepath.Join(toolsDir, "freeze-fault.arm"), []byte(faultKind+"\n"), 0600); e != nil {
					return nil, e
				}
			}
			task, e = svc.Apply(ctx, preview.Plan, key, preview.Confirmation, true, true, "")
			if e != nil {
				return nil, e
			}
		} else if e != nil {
			return nil, e
		}
		task, taskError := waitTask(ctx, tasks, task.ID)
		cleanupContext, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
		defer cancel()
		cleanupError := tasks.WithHostLease(cleanupContext, func(ctx context.Context) error {
			if e := provider.ThawOrphans(ctx); e != nil {
				return e
			}
			if faultKind != "" {
				if e := assertFixtureResumed(ctx, pool, fixture); e != nil {
					return e
				}
			}
			return unix.Unmount(path, 0)
		})
		return map[string]any{"task": task, "unmounted": cleanupError == nil}, errors.Join(taskError, cleanupError)
	}

	if mode == "system-mutate" || mode == "system-check" || mode == "system-reset" {
		return systemData(ctx, tasks, reader, pool, fixture, mode)
	}
	if mode == "system-seed" {
		var hash string
		e = tasks.WithHostLease(ctx, func(ctx context.Context) (seedError error) {
			facts, e := lvm.InspectRecovery(reader.Snapshot(ctx, true), pool, fixture)
			if e != nil {
				return e
			}
			if e = lvm.OfflineRecovery(facts); e != nil {
				return e
			}
			path := "/mnt/quickstart-m10-3d0a-system"
			if e = (ext4.System{}).CheckMount(ctx, ext4.MountIntent{UUID: fixture.FSUUID, Source: facts.Filesystem.CurrentPath, Target: path}); e != nil {
				return e
			}
			if e = (ext4.System{}).Mount(ctx, facts.Filesystem, path); e != nil {
				return e
			}
			defer func() { seedError = errors.Join(seedError, unix.Unmount(path, 0)) }()
			root, e := os.OpenRoot(path)
			if e != nil {
				return e
			}
			defer root.Close()
			if e = root.Mkdir("data", 0700); e != nil {
				return e
			}
			file, e := root.OpenFile("data/retained.bin", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
			if e != nil {
				return e
			}
			digest := sha256.New()
			block := bytes.Repeat([]byte{0x5a}, 1024*1024)
			for i := 0; i < 32; i++ {
				if _, e = io.MultiWriter(file, digest).Write(block); e != nil {
					file.Close()
					return e
				}
			}
			if e = file.Sync(); e != nil {
				file.Close()
				return e
			}
			if e = file.Close(); e != nil {
				return e
			}
			if e = root.WriteFile("data/sentinel", []byte("quickstart-m10-3d0a-system-retained\n"), 0600); e != nil {
				return e
			}
			hash = fmt.Sprintf("%x", digest.Sum(nil))
			return nil
		})
		return map[string]any{"status": "seeded-own-new-volume", "sha256": hash, "volume": fixture}, e
	}
	if mode == "system-point" || mode == "system-restore" || mode == "system-delete-point" || mode == "system-delete" || mode == "system-backup-point" || mode == "system-reclaim-point" || mode == "system-reclaim-delete" {
		key := "m10-3d0a-system-point-initial"
		action, name, pointID := "create", "QuickStart M10 3d0a system point", ""
		if mode == "system-restore" {
			key = "m10-3d0a-system-restore-initial"
			action = "restore"
			pointID = "8febb5ecbc407ae4faec8c230d494e42"
			name = ""
		}
		if mode == "system-delete-point" {
			key = "m10-3d0a-system-point-delete-sample"
			name = "QuickStart M10 3d0a deletion sample"
		}
		if mode == "system-backup-point" {
			key = "m10-3d0a-system-point-backup-sample"
			name = "QuickStart M10 3d0a backup sample"
		}
		if mode == "system-reclaim-point" {
			key = "m10-3d0a-system-point-reclaim-sample"
			name = "QuickStart M10 3d0a in-place reclaim sample"
		}
		if mode == "system-delete" || mode == "system-reclaim-delete" {
			key = "m10-3d0a-system-delete-sample"
			action = "delete"
			name = ""
			creatorKey := "m10-3d0a-system-point-delete-sample"
			if mode == "system-reclaim-delete" {
				key = "m10-3d0a-system-delete-reclaim-sample"
				creatorKey = "m10-3d0a-system-point-reclaim-sample"
			}
			created, e := tasks.LookupKey(creatorKey)
			if e != nil {
				return nil, e
			}
			var response struct {
				Point recovery.Point `json:"point"`
			}
			if json.Unmarshal(created.Response, &response) != nil || response.Point.SourceID != fixture.ID || response.Point.State != "available" {
				return nil, errors.New("deletion sample creation not verified")
			}
			pointID = response.Point.ID
		}
		task, e := tasks.LookupKey(key)
		if os.IsNotExist(e) {
			svc := recovery.New(reader, tasks, provider)
			preview, e := svc.Preview(ctx, recovery.Draft{Owner: "system", SourceID: fixture.ID, Action: action, PointID: pointID, Name: name}, true, "")
			if e != nil {
				return nil, e
			}
			task, e = svc.Apply(ctx, preview.Plan, key, preview.Confirmation, true, true, "")
			if e != nil {
				return nil, e
			}
		} else if e != nil {
			return nil, e
		}
		return waitTask(ctx, tasks, task.ID)
	}
	if mode == "system-view" {
		created, e := tasks.LookupKey("m10-3d0a-system-point-backup-sample")
		if e != nil {
			return nil, e
		}
		var response struct {
			Point recovery.Point `json:"point"`
		}
		if json.Unmarshal(created.Response, &response) != nil || response.Point.State != "available" {
			return nil, errors.New("source point not available")
		}
		var source recovery.Source
		sources, e := provider.Sources(ctx, "")
		if e != nil {
			return nil, e
		}
		for _, s := range sources {
			if s.ID == fixture.ID {
				source = s
			}
		}
		var fs string
		for _, r := range reader.Snapshot(ctx, true).Resources {
			if r.Kind == "filesystem" && r.Identity.UUID == "937f5bb8-9827-4809-ba8f-17a605c73175" {
				fs = r.ID
			}
		}
		workspace, _, e := recovery.BindDirectory(ctx, reader, fs, "/mnt/quickstart-m07-3d0a/m10-3d0a")
		if e != nil {
			return nil, e
		}
		result := map[string]any{}
		e = tasks.WithHostLease(ctx, func(ctx context.Context) (resultError error) {
			views := recovery.Views{Root: filepath.Join(workspace.Path, ".quickstart-system-test-views"), Driver: recovery.SystemViews{Points: provider, Workspace: workspace}}
			view, e := views.Acquire(ctx, source, response.Point)
			if e != nil {
				return e
			}
			defer func() { resultError = errors.Join(resultError, view.Close(context.WithoutCancel(ctx))) }()
			path, e := view.ReadOnlyDirectory()
			if e != nil {
				return e
			}
			file, e := os.Open(filepath.Join(path, "data/retained.bin"))
			if e != nil {
				return e
			}
			digest := sha256.New()
			size, e := io.Copy(digest, file)
			file.Close()
			if e != nil || size != 32*1024*1024 {
				return errors.New("read-only view payload differs")
			}
			if e = os.WriteFile(filepath.Join(path, "must-not-write"), []byte("no"), 0600); e == nil {
				return errors.New("system view was writable")
			}
			removed, e := views.Collect(ctx, time.Now().Add(time.Hour))
			if e != nil || len(removed) != 0 {
				return errors.New("active system view was collected")
			}
			result["sha256"] = fmt.Sprintf("%x", digest.Sum(nil))
			result["readOnly"] = true
			result["activeLeaseProtected"] = true
			return nil
		})
		return result, e
	}
	return nil, errors.New("unknown system probe mode")
}

func systemData(ctx context.Context, tasks *execution.Manager, reader *inventory.Collector, pool ownership.Pool, fixture ownership.Volume, operation string) (any, error) {
	result := map[string]any{"volume": fixture.ID, "mutated": false}
	e := tasks.WithHostLease(ctx, func(ctx context.Context) (resultError error) {
		facts, e := lvm.InspectRecovery(reader.Snapshot(ctx, true), pool, fixture)
		if e != nil {
			return e
		}
		if e = lvm.OfflineRecovery(facts); e != nil {
			return e
		}
		path := "/mnt/quickstart-m10-3d0a-system"
		if e = (ext4.System{}).CheckMount(ctx, ext4.MountIntent{UUID: fixture.FSUUID, Source: facts.Filesystem.CurrentPath, Target: path}); e != nil {
			return e
		}
		if e = (ext4.System{}).Mount(ctx, facts.Filesystem, path); e != nil {
			return e
		}
		defer func() { resultError = errors.Join(resultError, unix.Unmount(path, 0)) }()
		root, e := os.OpenRoot(path)
		if e != nil {
			return e
		}
		defer root.Close()
		sentinel, e := root.ReadFile("data/sentinel")
		if e != nil || string(sentinel) != "quickstart-m10-3d0a-system-retained\n" {
			return errors.New("exact fixture sentinel differs")
		}
		file, e := root.Open("data/retained.bin")
		if e != nil {
			return e
		}
		digest := sha256.New()
		size, e := io.Copy(digest, file)
		file.Close()
		if e != nil || size != 32*1024*1024 {
			return errors.New("fixture payload length differs")
		}
		hash := fmt.Sprintf("%x", digest.Sum(nil))
		result["sha256Before"] = hash
		if operation == "system-check" {
			return nil
		}
		expected, fill := "371036ccdfc733fa30542a26a4f276536147c906d1570f0becc1d6f8b868c311", byte(0xa5)
		if operation == "system-reset" {
			expected = "edeadec8f638055689d5be63b4bcf2654fb64bf91fb6651e9a924f052a9c7db0"
			fill = 0x5a
		}
		if hash != expected {
			return errors.New("source no longer matches expected fixture; inspect before writing")
		}
		file, e = root.OpenFile("data/retained.bin", os.O_WRONLY, 0600)
		if e != nil {
			return e
		}
		digest.Reset()
		block := bytes.Repeat([]byte{fill}, 1024*1024)
		for i := 0; i < 32; i++ {
			if _, e = io.MultiWriter(file, digest).Write(block); e != nil {
				file.Close()
				return e
			}
		}
		if e = file.Sync(); e != nil {
			file.Close()
			return e
		}
		if e = file.Close(); e != nil {
			return e
		}
		result["sha256After"] = fmt.Sprintf("%x", digest.Sum(nil))
		result["mutated"] = true
		return nil
	})
	return result, e
}
