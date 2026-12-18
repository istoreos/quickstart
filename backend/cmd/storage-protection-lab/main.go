// Fixed-scope M10 owner API probe. No arbitrary device, environment or path input.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/hostapp"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/recovery"
)

const toolsDir = "/etc/quickstart/storage/m10-3d0a-tools"
const sampleEnvironment = "01a20529-bd29-7ff0-a52e-2ee036c1812b"

func ubus(ctx context.Context, method string, value any, target any) error {
	raw, e := json.Marshal(value)
	if e != nil {
		return e
	}
	// The target ubus CLI accepts its message as an argument, not stdin. This
	// fixed root-only fixture captures output privately and never logs requests.
	cmd := exec.CommandContext(ctx, "ubus", "-S", "call", "session", method, string(raw))
	out, e := cmd.Output()
	if e != nil {
		return errors.New("fixture ubus request failed")
	}
	if target != nil {
		return json.Unmarshal(out, target)
	}
	return nil
}
func newSession(ctx context.Context) error {
	var response struct {
		ID string `json:"ubus_rpc_session"`
	}
	if e := ubus(ctx, "create", map[string]int{"timeout": 3600}, &response); e != nil {
		return e
	}
	if len(response.ID) != 32 {
		return errors.New("fixture session response invalid")
	}
	if e := ubus(ctx, "set", map[string]any{"ubus_rpc_session": response.ID, "values": map[string]string{"username": "root"}}, nil); e != nil {
		return e
	}
	return os.WriteFile(filepath.Join(toolsDir, "session"), []byte(response.ID), 0600)
}
func run(ctx context.Context, mode string) (any, error) {
	if mode == "vm-mount-smoke" {
		return fixtureGuestMountSmoke(ctx)
	}
	if mode == "vm-view-proof" {
		return fixtureGuestViewProof(ctx)
	}
	if mode == "vm-image" {
		return fixtureGuestImage(ctx)
	}
	if strings.HasPrefix(mode, "fault-") {
		if mode == "fault-attention" {
			return sampleFaultAttention(ctx)
		}
		if strings.HasPrefix(mode, "fault-view-") {
			return viewFaultProbe(ctx, mode)
		}
		if strings.HasPrefix(mode, "fault-gate-") {
			return engineGateProbe(ctx, mode)
		}
		return faultProbe(ctx, mode)
	}
	if mode == "serve" {
		return nil, serveProtection(ctx)
	}
	if strings.HasPrefix(mode, "system-") {
		return systemProbe(ctx, mode)
	}
	if mode == "owner-restore" {
		return restoreProbe(ctx)
	}
	if mode == "owner-api-restore-check" {
		return restoredApplication(ctx, "/mnt/quickstart-m07-3d0a/m10-3d0a/api-restore-lighthost-1")
	}
	if mode == "bounded-file-read" {
		probe, cancel := context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
		raw, e := exec.CommandContext(probe, "/usr/bin/incus", "file", "pull", "lh-01a20529bd297ff0a52e2ee036c1812b/root-sentinel", "-").Output()
		if e != nil {
			return map[string]any{"status": "failed", "deadlineExceeded": probe.Err() != nil}, errors.New("bounded native file read failed")
		}
		return map[string]any{"status": "passed", "expectedContent": string(raw) == "quickstart-m06-3d0a-container-retained\n"}, nil
	}
	if mode == "session" {
		e := newSession(ctx)
		if e != nil {
			return nil, e
		}
		return map[string]any{"status": "created-private-fixture-session", "credentialsPrinted": false}, e
	}
	raw, e := os.ReadFile(filepath.Join(toolsDir, "session"))
	if e != nil {
		return nil, e
	}
	session := strings.TrimSpace(string(raw))
	reader := inventory.New(inventory.SystemHost{})
	n := hostapp.Native{Reader: reader}
	st, _, e := (hostapp.Store{Path: hostapp.StatePath}).Load()
	if e != nil {
		return nil, e
	}
	if st.Phase != "active" || st.Pool == nil {
		return nil, errors.New("M07 owner registration not active")
	}
	if _, e = n.Check(ctx, st.Management); e != nil {
		return nil, e
	}
	if e = n.CheckPool(ctx, *st.Pool); e != nil {
		return nil, e
	}
	environments, e := n.ProtectionEnvironments(ctx, session)
	if e != nil {
		return nil, e
	}
	found := false
	for _, env := range environments {
		if env.ID == sampleEnvironment && env.Kind == "system_container" {
			found = true
		}
	}
	if !found {
		return nil, errors.New("exact M07 fixture environment absent")
	}
	if mode == "owner-list" {
		points, e := n.ProtectionPoints(ctx, session, sampleEnvironment)
		return map[string]any{"environments": environments, "points": points}, e
	}
	if mode == "owner-op-error" {
		return n.ReadProtectionOperation(ctx, session, "01a20601-12e6-702e-b69f-3ed0c12e1d9f")
	}
	if mode == "owner-lifecycle-op" {
		tasks := execution.New(reader, "/etc/quickstart/storage/tasks")
		task, e := tasks.LookupKey("m10-3d0a-api-owner-restore-v1")
		if e != nil {
			return nil, e
		}
		var ref struct {
			ID string `json:"operationId"`
		}
		if json.Unmarshal(task.Response, &ref) != nil {
			return nil, errors.New("original owner reference missing")
		}
		return n.ReadProtectionOperation(ctx, session, ref.ID)
	}
	if mode == "owner-view" || mode == "owner-view-crash" || mode == "owner-view-collect" || mode == "owner-backup" {
		return ownerView(ctx, mode, session, reader, n)
	}
	if mode != "owner-snapshot" {
		return nil, errors.New("unknown probe mode")
	}
	ref, e := n.CreateProtectionPoint(ctx, session, "m10-3d0a-owner-point-graceful", sampleEnvironment, "QuickStart M10 3d0a owner snapshot")
	if e != nil {
		return ref, e
	}
	for deadline := time.Now().Add(3 * time.Minute); time.Now().Before(deadline); {
		op, e := n.ReadProtectionOperation(ctx, session, ref.ID)
		if e != nil {
			return ref, e
		}
		if op.State == "failed" || op.State == "cancelled" {
			return op, errors.New("owner snapshot operation failed; preserve source and inspect original operation")
		}
		if op.State == "succeeded" {
			points, e := n.ProtectionPoints(ctx, session, sampleEnvironment)
			return map[string]any{"operation": op, "points": points, "scope": "real owner API probe on exact M07 fixture; M10 implementation/acceptance not complete"}, e
		}
		select {
		case <-ctx.Done():
			return ref, ctx.Err()
		case <-time.After(time.Second):
		}
	}
	return ref, errors.New("owner snapshot still pending; query original operation, do not resubmit")
}

func ownerView(ctx context.Context, mode, session string, reader *inventory.Collector, n hostapp.Native) (any, error) {
	var filesystem string
	for _, r := range reader.Snapshot(ctx, true).Resources {
		if r.Kind == "filesystem" && r.Identity.UUID == "937f5bb8-9827-4809-ba8f-17a605c73175" {
			filesystem = r.ID
		}
	}
	if filesystem == "" {
		return nil, errors.New("exact M07 workspace filesystem absent")
	}
	b, _, e := recovery.BindDirectory(ctx, reader, filesystem, "/mnt/quickstart-m07-3d0a/m10-3d0a")
	if e != nil {
		return nil, e
	}
	driver := recovery.ImageViews{Reader: reader, Workspace: b, MaxBytes: 32 * 1024 * 1024}
	m := recovery.Views{Root: filepath.Join(b.Path, "views"), Driver: driver, TTL: time.Second}
	if mode == "owner-view-collect" {
		removed, e := m.Collect(ctx, time.Now().Add(time.Hour))
		return map[string]any{"removed": removed}, e
	}
	owner := recovery.OwnerPoints{Native: n, Store: hostapp.Store{Path: hostapp.StatePath}}
	sources, e := owner.Sources(ctx, session)
	if e != nil {
		return nil, e
	}
	var source recovery.Source
	for _, s := range sources {
		if s.ID == sampleEnvironment {
			source = s
		}
	}
	points, e := owner.Points(ctx, session, source)
	if e != nil {
		return nil, e
	}
	var point recovery.Point
	for _, p := range points {
		if p.ID == "01a2060e-a293-7e90-9c0a-e72458d9ace2" && p.State == "available" {
			point = p
		}
	}
	v, e := m.Acquire(ctx, source, point)
	if e != nil {
		return nil, e
	}
	if mode == "owner-backup" {
		result, e := backupOwnerView(ctx, reader, v)
		return result, errors.Join(e, v.Close(context.Background()))
	}
	if mode == "owner-view-crash" {
		return map[string]any{"id": v.Record.ID, "state": v.Record.State, "scope": "fixture exits without release to exercise production orphan collection"}, nil
	}
	path, e := v.ReadOnlyDirectory()
	if e != nil {
		return nil, errors.Join(e, v.Close(ctx))
	}
	for _, file := range []string{"root-sentinel", "data/volume-sentinel"} {
		raw, e := os.ReadFile(filepath.Join(path, file))
		if e != nil || string(raw) != "quickstart-m06-3d0a-container-retained\n" {
			return nil, errors.Join(errors.New("view source data differs"), v.Close(ctx))
		}
	}
	e = os.WriteFile(filepath.Join(path, "must-not-write"), []byte("no"), 0600)
	if e == nil {
		return nil, errors.Join(errors.New("view unexpectedly writable"), v.Close(ctx))
	}
	active, e := m.Collect(ctx, time.Now().Add(time.Hour))
	if e != nil || len(active) != 0 {
		return nil, errors.Join(errors.New("active view collection failed"), e, v.Close(ctx))
	}
	materialized := v.Record.Materialized
	e = v.Close(ctx)
	return map[string]any{"status": "passed", "immutableData": true, "readOnlyEnforced": true, "activeLeaseRetained": true, "materialized": materialized, "released": e == nil}, e
}
func backupOwnerView(ctx context.Context, reader *inventory.Collector, view *recovery.ViewLease) (any, error) {
	engine := recovery.Engine{Path: filepath.Join(toolsDir, "backuprepo")}
	if e := engine.Capabilities(ctx); e != nil {
		return nil, e
	}
	var fs string
	for _, r := range reader.Snapshot(ctx, true).Resources {
		if r.Kind == "filesystem" && r.Identity.UUID == "f05c7de2-c49c-4d64-8400-1c7a67a2553b" {
			fs = r.ID
		}
	}
	if fs == "" {
		return nil, errors.New("exact M06 backup repository filesystem absent")
	}
	b, _, e := recovery.BindDirectory(ctx, reader, fs, "/mnt/m05-3d0a-purpose-free-4k/m10-3d0a-repo-v3")
	if e != nil {
		return nil, e
	}
	repo, _, e := recovery.OpenDirectory(ctx, reader, b)
	if e != nil {
		return nil, e
	}
	defer repo.Close()
	state, e := os.OpenFile(filepath.Join(view.Path, "engine-state"), os.O_RDONLY, 0)
	if os.IsNotExist(e) {
		if e = os.Mkdir(filepath.Join(view.Path, "engine-state"), 0700); e == nil {
			state, e = os.Open(filepath.Join(view.Path, "engine-state"))
		}
	}
	if e != nil {
		return nil, e
	}
	defer state.Close()
	entries, e := os.ReadDir(b.Path)
	if e != nil {
		return nil, e
	}
	var repoID string
	if len(entries) == 0 {
		repoID, e = engine.Init(ctx, repo, state, "quickstart-m10-3d0a")
	} else {
		repoID, e = engine.Probe(ctx, repo, state)
	}
	if e != nil {
		return nil, e
	}
	if repoID != "quickstart-m10-3d0a" {
		return nil, errors.New("fixture repository identity changed")
	}
	result, e := engine.Backup(ctx, repo, state, view, []string{"data", "sbin"}, "quickstart-m10-3d0a")
	if e != nil {
		return result, e
	}
	if e = os.WriteFile(filepath.Join(toolsDir, "backup-result.json"), mustJSON(result), 0600); e != nil {
		return result, e
	}
	return restoreResult(ctx, engine, repo, state, result)
}
func restoreProbe(ctx context.Context) (any, error) {
	raw, e := os.ReadFile(filepath.Join(toolsDir, "backup-result.json"))
	if e != nil {
		return nil, e
	}
	var result recovery.BackupResult
	if json.Unmarshal(raw, &result) != nil || result.RepositoryID != "quickstart-m10-3d0a" {
		return nil, errors.New("native backup identity invalid")
	}
	repo, e := os.Open("/mnt/m05-3d0a-purpose-free-4k/m10-3d0a-repo-v3")
	if e != nil {
		return nil, e
	}
	defer repo.Close()
	statePath, e := os.MkdirTemp("/mnt/quickstart-m07-3d0a/m10-3d0a", "restore-native-state-")
	if e != nil {
		return nil, e
	}
	defer os.RemoveAll(statePath)
	state, e := os.Open(statePath)
	if e != nil {
		return nil, e
	}
	defer state.Close()
	return restoreResult(ctx, recovery.Engine{Path: filepath.Join(toolsDir, "backuprepo")}, repo, state, result)
}
func restoreResult(ctx context.Context, engine recovery.Engine, repo, state *os.File, result recovery.BackupResult) (any, error) {
	dest, e := os.Open("/mnt/quickstart-m07-3d0a/m10-3d0a/restore-independent-3")
	if e != nil {
		return result, e
	}
	defer dest.Close()
	entries, e := os.ReadDir(dest.Name())
	if e != nil || len(entries) != 0 {
		return result, errors.New("independent restore destination not empty")
	}
	proof, e := engine.RestoreAndVerify(ctx, repo, state, dest, result.RepositoryID, result.RevisionID)
	if e != nil {
		return result, e
	}
	raw, e := os.ReadFile(filepath.Join(dest.Name(), "data/volume-sentinel"))
	if e != nil || string(raw) != "quickstart-m06-3d0a-container-retained\n" {
		return result, errors.New("independent restored data differs")
	}
	if _, e = os.Stat(filepath.Join(dest.Name(), "root-sentinel")); !os.IsNotExist(e) {
		return result, errors.New("unselected file unexpectedly restored")
	}
	app := exec.Command("chroot", dest.Name(), "/sbin/init")
	if e = app.Start(); e != nil {
		return result, e
	}
	time.Sleep(1500 * time.Millisecond)
	e = app.Process.Signal(os.Interrupt)
	if e != nil {
		return result, e
	}
	_ = app.Wait()
	heartbeat, e := os.ReadFile(filepath.Join(dest.Name(), "data/heartbeat"))
	if e != nil || len(heartbeat) == 0 {
		return result, errors.New("restored fixture application did not run")
	}
	return map[string]any{"status": "passed", "result": result, "fileVerification": proof, "independentFilesMatch": true, "restoredApplicationRan": true}, nil
}
func mustJSON(value any) []byte { raw, _ := json.Marshal(value); return raw }
func main() {
	if os.Geteuid() != 0 || len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "root and explicit fixture mode required")
		os.Exit(1)
	}
	duration := 5 * time.Minute
	if os.Args[1] == "serve" {
		duration = 24 * time.Hour
	}
	ctx, cancel := context.WithTimeout(context.Background(), duration)
	defer cancel()
	result, e := run(ctx, os.Args[1])
	if result != nil {
		json.NewEncoder(os.Stdout).Encode(result)
	}
	if e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}
