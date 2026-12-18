package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/attention"
	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/ext4"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/labsource"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"github.com/istoreos/quickstart/backend/modules/storage/lvm"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
)

// Only this invocation's exclusive new enrolled image can become a source.
// Leave resources and a minimal accepted-task journal for subsequent UI checks.
func genericLifecycle(ctx context.Context) (result map[string]any, err error) {
	var nonce [8]byte
	if _, err = rand.Read(nonce[:]); err != nil {
		return nil, err
	}
	runID := "m2-generic-" + hex.EncodeToString(nonce[:])
	image := filepath.Join(labsource.BaseDir, runID+".img")
	result = map[string]any{"kind": "production-signed-generic-lifecycle", "physicalHardware": false, "runID": runID, "image": image, "tasks": []any{}}
	resume := os.Getenv("QS_M2_RESUME_EVIDENCE")
	if resume != "" {
		if filepath.Dir(resume) != labsource.BaseDir || !strings.HasPrefix(filepath.Base(resume), "m2-generic-") || !strings.HasSuffix(resume, ".img.evidence.json") {
			return result, errors.New("invalid exclusive evidence path")
		}
		raw, e := os.ReadFile(resume)
		if e != nil {
			return result, e
		}
		if e = json.Unmarshal(raw, &result); e != nil {
			return result, e
		}
		image, _ = result["image"].(string)
		runID, _ = result["runID"].(string)
		if image != filepath.Join(labsource.BaseDir, runID+".img") || resume != image+".evidence.json" {
			return result, errors.New("resume evidence identity mismatch")
		}
	}
	evidence := image + ".evidence.json"
	persist := func() error {
		raw, e := json.MarshalIndent(result, "", "  ")
		if e != nil {
			return e
		}
		return os.WriteFile(evidence, append(raw, '\n'), 0600)
	}
	defer func() {
		if err != nil {
			result["error"] = err.Error()
		}
		_ = persist()
	}()
	baseline := func() (map[string]string, error) {
		boot, e := os.ReadFile("/proc/sys/kernel/random/boot_id")
		if e != nil {
			return nil, e
		}
		mounts, e := os.ReadFile("/proc/self/mountinfo")
		if e != nil {
			return nil, e
		}
		root := ""
		for _, line := range strings.Split(string(mounts), "\n") {
			fields := strings.Fields(line)
			if len(fields) > 5 && (fields[4] == "/" || fields[4] == "/ext_overlay") {
				root += line + "\n"
			}
		}
		return map[string]string{"bootID": strings.TrimSpace(string(boot)), "rootMounts": root}, nil
	}
	before, e := baseline()
	if e != nil {
		return result, e
	}
	if resume == "" {
		result["protectedBefore"] = before
	} else {
		b := result["protectedBefore"].(map[string]any)
		if b["bootID"] != before["bootID"] || b["rootMounts"] != before["rootMounts"] {
			return result, errors.New("protected baseline changed before resume")
		}
	}
	device := ""
	if resume == "" {
		f, e := os.OpenFile(image, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
		if e != nil {
			return result, e
		}
		e = f.Truncate(1024 * 1024 * 1024)
		if e == nil {
			e = f.Sync()
		}
		_ = f.Close()
		if e != nil {
			return result, e
		}
		if e = labsource.Enroll(image); e != nil {
			return result, e
		}
		device, e = command(ctx, "losetup", "--find", "--show", "--partscan", image)
		if e != nil {
			return result, e
		}
	} else {
		if _, e = labsource.VerifyImage(image); e != nil {
			return result, e
		}
		raw, e := command(ctx, "losetup", "-j", image)
		if e != nil || strings.Count(raw, "\n") != 0 {
			return result, errors.New("resume loop identity ambiguous")
		}
		device, _, _ = strings.Cut(raw, ":")
	}
	sourceKey, e := labsource.Verify(filepath.Base(device))
	if e != nil {
		return result, e
	}
	reader := inventory.New(inventory.SystemHost{})
	snapshot := reader.Snapshot(ctx, true)
	var source inventory.Resource
	for _, r := range snapshot.Resources {
		if r.Kind == "disk" && r.CurrentPath == device {
			source = r
		}
	}
	if !strings.HasPrefix(sourceKey, "test-image:") || source.Identity.Key != sourceKey || !source.Identity.Reliable || source.Protected || source.ReadOnly || resume == "" && source.Filesystem != "" || len(source.Mounts) > 0 || resume != "" && sourceKey != result["sourceIdentity"] {
		return result, errors.New("new exclusive source is not blank/eligible")
	}
	result["sourceID"], result["sourceIdentity"], result["device"] = source.ID, sourceKey, device
	tasks := execution.New(reader, "/etc/quickstart/storage/tasks")
	alerts := attention.New(attention.NativeSource{Reader: reader, Tasks: tasks}, tasks, nil, attention.StatePath)
	serviceFor := func(provider lvm.Provider) *lvm.Service {
		s := lvm.New(reader, tasks, provider, ownership.Store{Path: ownership.Path})
		s.SetInitialAlias(func(c context.Context, id, key, name string) error {
			return alerts.InitialAlias(c, attention.Binding{ID: id, Identity: key}, name)
		})
		s.SetVolumeLabel(func(id, key string) string {
			v, e := alerts.State()
			if e == nil {
				for _, a := range v.Aliases {
					if a.Binding.ID == id && a.Binding.Identity == key {
						return a.Name
					}
				}
			}
			return ""
		})
		return s
	}
	service := serviceFor(lvm.Native{Reader: reader})
	run := func(s *lvm.Service, d lvm.Draft, label string, expected string) (*lvm.VolumePreview, error) {
		for _, entry := range result["tasks"].([]any) {
			item := entry.(map[string]any)
			if item["label"] != label {
				continue
			}
			old, e := tasks.Get(item["id"].(string))
			if e != nil {
				return nil, e
			}
			var parameters lvm.Parameters
			if e = json.Unmarshal(old.Plan.Request.Parameters, &parameters); e != nil || len(parameters.Operations) != 1 {
				return nil, errors.New("accepted task scope unknown")
			}
			op := parameters.Operations[0]
			if old.State == expected {
				if op.Kind == "create-system-pool" {
					return nil, nil
				}
				return &lvm.VolumePreview{ID: op.Volume.ID, FSUUID: op.Volume.FSUUID, Bytes: fmt.Sprint(op.TargetBytes), Initialization: op.Volume.Initialization, MountPoint: op.Volume.MountPoint}, nil
			}
			// Only this known interrupted task, before intent/commands, may be
			// closed after fresh facts prove its requested LV does not exist.
			if label != "create-format" || len(old.Steps) != 2 || old.Steps[0].CommandsSucceeded != 0 {
				return nil, errors.New("accepted partial task requires explicit stage review")
			}
			reg, _, e := (ownership.Store{Path: ownership.Path}).Load()
			if e != nil {
				return nil, e
			}
			for _, v := range reg.Volumes {
				if v.ID == op.Volume.ID {
					return nil, errors.New("interrupted intent exists; do not recreate")
				}
			}
			for _, r := range reader.Snapshot(ctx, true).Resources {
				if r.Kind == "lv" && r.Name == op.Volume.Name && r.Details["vgUUID"] == op.Pool.VGUUID {
					return nil, errors.New("interrupted LV exists; do not recreate")
				}
			}
			reconciled, e := tasks.Reconcile(ctx, old.ID, true, true)
			if e != nil {
				return nil, e
			}
			item["state"], item["steps"], item["label"] = reconciled.State, reconciled.Steps, label+"-interrupted-before-intent"
			result["interruptionReconciled"] = old.ID
			if e = persist(); e != nil {
				return nil, e
			}
			label += "-rechecked"
			break
		}
		p, e := s.Preflight(ctx, []lvm.Draft{d}, true)
		if e != nil {
			return nil, fmt.Errorf("%s preflight: %w", label, e)
		}
		key := runID + "-" + label
		t, e := s.Apply(ctx, p.Plan, key, p.Confirmation, true, true)
		if e != nil {
			return p.Volume, fmt.Errorf("%s apply: %w", label, e)
		}
		// Record acceptance before waiting: a lost result is never a fresh request.
		index := len(result["tasks"].([]any))
		result["tasks"] = append(result["tasks"].([]any), map[string]any{"id": t.ID, "label": label, "state": t.State})
		if e = persist(); e != nil {
			return p.Volume, e
		}
		for t.State == "queued" || t.State == "running" {
			select {
			case <-ctx.Done():
				return p.Volume, ctx.Err()
			case <-time.After(300 * time.Millisecond):
			}
			t, e = tasks.Get(t.ID)
			if e != nil {
				return p.Volume, e
			}
		}
		result["tasks"].([]any)[index] = map[string]any{"id": t.ID, "label": label, "state": t.State, "steps": t.Steps, "error": t.Error}
		if e = persist(); e != nil {
			return p.Volume, e
		}
		if t.State != expected {
			return p.Volume, fmt.Errorf("%s task %s: %s %s", label, t.ID, t.State, t.Error)
		}
		replay, e := s.Apply(ctx, p.Plan, key, p.Confirmation, true, true)
		if e != nil || replay.ID != t.ID {
			return p.Volume, fmt.Errorf("%s idempotent replay mismatch: %v", label, e)
		}
		return p.Volume, nil
	}
	if _, e = run(service, lvm.Draft{Kind: "create-system-pool", ResourceID: source.ID}, "pool", "succeeded"); e != nil {
		return result, e
	}
	registry, _, e := (ownership.Store{Path: ownership.Path}).Load()
	if e != nil {
		return result, e
	}
	var pool ownership.Pool
	for _, p := range registry.Pools {
		if p.Source.Key == sourceKey {
			pool = p
		}
	}
	if pool.State != "ready" || pool.PoolUUID == "" {
		return result, errors.New("new pool ownership proof missing")
	}
	result["pool"] = pool
	// Pool name is an ordinary alias on this newly created resource only.
	target, ok := reader.Snapshot(ctx, true).Resource("lv:" + pool.PoolUUID)
	if !ok {
		return result, errors.New("new pool missing")
	}
	if e = tasks.WithHostLease(ctx, func(c context.Context) error {
		return alerts.InitialAlias(c, attention.Binding{ID: target.ID, Identity: target.Identity.Key}, "M2 通用卷专用验收池")
	}); e != nil {
		return result, e
	}
	observe := func(id string) (ownership.Volume, inventory.Resource, inventory.Resource, error) {
		reg, _, e := (ownership.Store{Path: ownership.Path}).Load()
		if e != nil {
			return ownership.Volume{}, inventory.Resource{}, inventory.Resource{}, e
		}
		var v ownership.Volume
		for _, x := range reg.Volumes {
			if x.ID == id && x.PoolID == pool.ID {
				v = x
			}
		}
		snap := reader.Snapshot(ctx, true)
		lv, ok := snap.Resource("lv:" + v.UUID)
		if !ok || v.ID == "" || lv.Protected || !lv.Identity.Reliable {
			return v, lv, inventory.Resource{}, errors.New("new registered volume missing")
		}
		var fs inventory.Resource
		for _, r := range snap.Resources {
			if r.Kind == "filesystem" && len(r.Parents) == 1 && r.Parents[0] == lv.ID {
				fs = r
			}
		}
		return v, lv, fs, nil
	}
	created, hasCreated := result["created"].(map[string]any)
	if !hasCreated {
		created = map[string]any{}
	}
	if !hasCreated {
		for _, init := range []string{"raw", "format", "mount"} {
			p, e := run(service, lvm.Draft{Kind: "create-system-volume", ResourceID: target.ID, Name: "M2 " + init, Bytes: "67108864", Initialization: init}, "create-"+init, "succeeded")
			if e != nil {
				return result, e
			}
			v, lv, fs, e := observe(p.ID)
			if e != nil {
				return result, e
			}
			if v.State != "ready" || lv.Capacity.BlockBytes == nil || *lv.Capacity.BlockBytes != "67108864" {
				return result, errors.New("volume readiness/size mismatch")
			}
			if init == "raw" {
				if fs.ID != "" || lv.Filesystem != "" || len(lv.Mounts) > 0 {
					return result, errors.New("raw path mutated filesystem/mount")
				}
			} else if fs.Filesystem != "ext4" || fs.Identity.UUID != v.FSUUID || !fs.Identity.Reliable || (init == "format" && len(fs.Mounts) > 0) || (init == "mount" && (len(fs.Mounts) != 1 || fs.Mounts[0] != v.MountPoint)) {
				return result, errors.New("actual generic filesystem/mount differs from plan")
			}
			created[init] = map[string]any{"id": v.ID, "resourceID": lv.ID, "lvUUID": v.UUID, "fsUUID": v.FSUUID, "mountPoint": v.MountPoint, "state": lv.Details["systemVolumeState"]}
		}
		result["created"] = created
	}
	mountedID := created["mount"].(map[string]any)["id"].(string)
	v, lv, fs, e := observe(mountedID)
	if e != nil {
		return result, e
	}
	recovering := false
	for _, entry := range result["tasks"].([]any) {
		t := entry.(map[string]any)
		if t["label"] == "remount-manual" && t["state"] == "failed" {
			recovering = true
		}
	}
	if recovering {
		if _, e = run(service, lvm.Draft{Kind: "finish-system-volume", ResourceID: lv.ID}, "finish-remount", "succeeded"); e != nil {
			return result, e
		}
		v, lv, fs, e = observe(mountedID)
		if e != nil {
			return result, e
		}
	}
	sentinel := filepath.Join(v.MountPoint, "m2-sentinel")
	if !recovering {
		file, e := os.OpenFile(sentinel, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if e != nil {
			return result, e
		}
		_, e = file.WriteString(runID + "\n")
		if e == nil {
			e = file.Sync()
		}
		file.Close()
		if e != nil {
			return result, e
		}
	}
	digest := func(path string) (string, error) {
		b, e := os.ReadFile(path)
		if e != nil {
			return "", e
		}
		sum := sha256.Sum256(b)
		return hex.EncodeToString(sum[:]), nil
	}
	fileHash, e := digest(sentinel)
	if e != nil {
		return result, e
	}
	expectedHash := sha256.Sum256([]byte(runID + "\n"))
	if fileHash != hex.EncodeToString(expectedHash[:]) {
		return result, errors.New("existing sentinel differs; never overwrite")
	}
	fstab, e := digest("/etc/config/fstab")
	if e != nil {
		return result, e
	}
	originalUUID, originalLV := fs.Identity.UUID, lv.Identity.UUID
	unmountLabel, mountLabel := "unmount", "remount-manual"
	if recovering {
		unmountLabel, mountLabel = "unmount-after-recovery", "remount-after-recovery"
	}
	if _, e = run(service, lvm.Draft{Kind: "unmount-system-volume", ResourceID: lv.ID}, unmountLabel, "succeeded"); e != nil {
		return result, e
	}
	if after, e := digest("/etc/config/fstab"); e != nil || after != fstab {
		return result, errors.New("unmount changed boot configuration")
	}
	_, lv, fs, e = observe(mountedID)
	if e != nil || len(fs.Mounts) > 0 {
		return result, errors.New("actual unmount not verified")
	}
	manual := "/mnt/" + runID + "-manual"
	disabled := false
	if _, e = run(service, lvm.Draft{Kind: "mount-system-volume", ResourceID: lv.ID, MountPoint: manual, AutoMount: &disabled}, mountLabel, "succeeded"); e != nil {
		return result, e
	}
	v, lv, fs, e = observe(mountedID)
	if e != nil {
		return result, e
	}
	afterHash, e := digest(filepath.Join(manual, "m2-sentinel"))
	if e != nil || afterHash != fileHash || fs.Identity.UUID != originalUUID || lv.Identity.UUID != originalLV {
		return result, errors.New("remount did not preserve file/UUID")
	}
	if e = (ext4.System{}).CheckFstabMode(ctx, v.FSUUID, manual, false); e != nil {
		return result, e
	}
	result["preservation"] = map[string]any{"lvUUID": originalLV, "fsUUID": originalUUID, "fileSHA256": fileHash, "unmountFstabSHA256": fstab, "manualMount": manual, "autoMount": false}
	rawID := created["raw"].(map[string]any)["id"].(string)
	_, rawLV, _, e := observe(rawID)
	if e != nil {
		return result, e
	}
	if _, e = run(service, lvm.Draft{Kind: "initialize-system-volume", ResourceID: rawLV.ID, Initialization: "format"}, "initialize-raw", "succeeded"); e != nil {
		return result, e
	}
	// Fault only this adapter: native mount succeeds, then the atomic fstab step
	// refuses before writing. No production flag, no replacement mount/mkfs code.
	fault := serviceFor(genericMountFault{Native: lvm.Native{Reader: reader}})
	partial, e := run(fault, lvm.Draft{Kind: "create-system-volume", ResourceID: target.ID, Name: "M2 部分失败续作", Bytes: "67108864", Initialization: "mount"}, "partial", "failed")
	if e != nil {
		return result, e
	}
	pv, plv, pfs, e := observe(partial.ID)
	if e != nil || pv.State != "preparing" || len(pfs.Mounts) != 1 {
		return result, errors.New("partial mount stage not preserved")
	}
	partialUUID, partialLV := pfs.Identity.UUID, plv.Identity.UUID
	if _, e = run(service, lvm.Draft{Kind: "finish-system-volume", ResourceID: plv.ID}, "finish", "succeeded"); e != nil {
		return result, e
	}
	pv, plv, pfs, e = observe(partial.ID)
	if e != nil || pv.State != "ready" || plv.Identity.UUID != partialLV || pfs.Identity.UUID != partialUUID || len(pfs.Mounts) != 1 {
		return result, errors.New("continuation changed UUID or lost mount")
	}
	result["partialContinuation"] = map[string]any{"id": pv.ID, "lvUUID": partialLV, "fsUUID": partialUUID, "mountPoint": pv.MountPoint}
	after, e := baseline()
	if e != nil {
		return result, e
	}
	result["protectedAfter"] = after
	if !sameStrings(before, after) {
		return result, errors.New("protected root or boot changed")
	}
	delete(result, "error")
	return result, nil
}

func sameStrings(a, b map[string]string) bool {
	return a["bootID"] == b["bootID"] && a["rootMounts"] == b["rootMounts"]
}

type genericMountFault struct{ lvm.Native }

func (n genericMountFault) Open(ctx context.Context, r inventory.Resource, check func(context.Context) error) (lvm.Bound, error) {
	b, e := n.Native.Open(ctx, r, check)
	if e != nil {
		return nil, e
	}
	return &genericFaultBound{Bound: b}, nil
}

type genericFilesystemBound interface {
	MountVolume(context.Context, inventory.Resource, writeguard.FilesystemBinding, string, bool) error
	UnmountVolume(context.Context, inventory.Resource, writeguard.FilesystemBinding, string) error
}
type genericFaultBound struct{ lvm.Bound }

func (b *genericFaultBound) MountVolume(ctx context.Context, r inventory.Resource, proof writeguard.FilesystemBinding, path string, auto bool) error {
	native, ok := b.Bound.(genericFilesystemBound)
	if !ok {
		return errors.New("native mount seam unavailable")
	}
	injected := lease.WithObserver(ctx, func(name string, run func() error) error {
		if name == "原子保存UUID开机挂载" {
			return lease.Run(ctx, name, func() error { return errors.New("M2_LAB_FSTAB_REFUSED_AFTER_MOUNT") })
		}
		return lease.Run(ctx, name, run)
	})
	return native.MountVolume(injected, r, proof, path, auto)
}
func (b *genericFaultBound) UnmountVolume(ctx context.Context, r inventory.Resource, proof writeguard.FilesystemBinding, path string) error {
	return b.Bound.(genericFilesystemBound).UnmountVolume(ctx, r, proof, path)
}
