package recovery

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"reflect"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/istoreos/quickstart/backend/modules/storage/appmount"
	"github.com/istoreos/quickstart/backend/modules/storage/freeze"
	"github.com/istoreos/quickstart/backend/modules/storage/hotplug"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"github.com/istoreos/quickstart/backend/modules/storage/lvm"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"github.com/istoreos/quickstart/backend/modules/storage/sandboxboot"
	"golang.org/x/sys/unix"
)

type RootPointInfo struct {
	TaskID string                   `json:"taskId"`
	Base   sandboxboot.BaseIdentity `json:"base"`
}
type rootPointOwner struct{ guard freeze.Native }

// A separate store and a private owner mode reuse SystemPoints persistence,
// history, identity checks and orphan thaw. Generic providers cannot select
// this mode through a request field, nor read root records as ordinary EXT4.
func NewRootSystemPoints(reader Reader, guard freeze.Native) SystemPoints {
	return SystemPoints{Reader: reader, Ownership: ownership.Store{Path: ownership.Path}, root: &rootPointOwner{guard: guard}, HotplugReady: func(ctx context.Context) error { return (hotplug.Native{Guard: guard.Guard}).Ready(ctx) }}
}

func (n SystemPoints) validPointScope(r SystemPoint) bool {
	if n.root == nil {
		return r.Root == nil && r.Deletion == nil && r.Restoration == nil && r.Runtime == nil && (r.Point.Scope == "offline_ext4" || r.Point.Scope == "filesystem_ext4")
	}
	if r.Root == nil || !validRootDeletion(r) || !validRootRestoration(r) || !validRootRuntime(r) {
		return false
	}
	task, err := hex.DecodeString(r.Root.TaskID)
	return r.Point.Scope == "root_overlay" && err == nil && len(task) == 32 && r.Root.Base.Validate() == nil && r.Volume.Purpose == "generic" && r.Volume.Initialization == "raw" && !(ownership.SandboxRoot{Pool: r.Pool}).LoopSource()
}

func currentRoot() (ownership.SandboxRoot, error) {
	r, _, err := (ownership.SandboxStore{}).Load()
	if err != nil {
		return ownership.SandboxRoot{}, err
	}
	if r == nil || r.Phase != "active" || r.ObservedBootID != bootID() {
		return ownership.SandboxRoot{}, errors.New("ROOT_RECOVERY_ACTIVE_BOOT_REQUIRED")
	}
	return *r, nil
}

func (n SystemPoints) rootOwned(ctx context.Context, id string) (ownership.Pool, ownership.Volume, lvm.RecoveryFacts, error) {
	var empty lvm.RecoveryFacts
	if err := sandboxboot.CheckNoPendingRootChange(); err != nil {
		return ownership.Pool{}, ownership.Volume{}, empty, err
	}
	return n.rootOwnedForRestore(ctx, id)
}

// Only the restore owner may use this after its canonical intent/task checks.
func (n SystemPoints) rootOwnedForRestore(ctx context.Context, id string) (ownership.Pool, ownership.Volume, lvm.RecoveryFacts, error) {
	var empty lvm.RecoveryFacts
	r, err := currentRoot()
	if err != nil {
		return r.Pool, r.Volume, empty, err
	}
	if id != r.Volume.ID {
		return r.Pool, r.Volume, empty, errors.New("ROOT_RECOVERY_SOURCE_CHANGED")
	}
	registry, _, err := n.Ownership.Load()
	if err != nil {
		return r.Pool, r.Volume, empty, err
	}
	f, _, err := sandboxboot.Proof(n.Reader.Snapshot(ctx, true), r, registry)
	if err == nil {
		f, err = lvm.InspectRootRecovery(n.Reader.Snapshot(ctx, true), r)
	}
	return r.Pool, r.Volume, f, err
}

func (n SystemPoints) rootSources(ctx context.Context) ([]Source, error) {
	if root, _, e := (ownership.SandboxStore{}).Load(); e == nil && root != nil && root.Phase == "exited" {
		return n.stoppedRootSources(ctx)
	}
	r, err := currentRoot()
	if err != nil {
		return nil, err
	}
	s := rootPointSource(r)
	if err := sandboxboot.CheckNoPendingRootChange(); err != nil {
		s.Reason = err.Error()
		intent, _, intentError := (sandboxboot.RestoreStore{}).Load()
		if intentError == nil && intent != nil && intent.Phase == "cleanup-pending" {
			if _, cleanupError := n.compileCleanup(ctx, Draft{Owner: "system", SourceID: r.Volume.ID, Action: "cleanup", PointID: intent.PointID}); cleanupError == nil {
				s.BlockedActions["cleanup"] = ""
			} else {
				s.BlockedActions["cleanup"] = cleanupError.Error()
			}
		}
		return []Source{s}, nil
	}
	st, _, historyError := n.load()
	if historyError != nil {
		s.Reason = "ROOT_RECOVERY_HISTORY_UNKNOWN"
		return []Source{s}, nil
	}
	if rootFreezePending(st.Records, s.ID) {
		s.Reason = "RECOVERY_FREEZE_UNCONFIRMED: 冻结结果待所属模块核对"
		return []Source{s}, nil
	}
	_, _, _, err = n.rootOwned(ctx, r.Volume.ID)
	if err != nil {
		s.Reason = err.Error()
	}
	if s.Reason == "" {
		err = n.rootRuntimeReady(ctx)
		if err != nil {
			s.BlockedActions["create"] = err.Error()
			s.BlockedActions["delete"] = err.Error()
			s.BlockedActions["restore"] = err.Error()
			return []Source{s}, nil
		} else if err = n.root.guard.RootDeleteAvailable(ctx); err != nil {
			s.BlockedActions["delete"] = err.Error()
		}
	}
	if s.Reason == "" {
		if err = n.rootRestoreReady(ctx, r); err == nil {
			delete(s.BlockedActions, "restore")
		} else {
			s.BlockedActions["restore"] = err.Error()
		}
	}
	return []Source{s}, nil
}

func (n SystemPoints) rootRuntimeReady(ctx context.Context) error {
	if e := n.root.guard.RootLVMAvailable(ctx); e != nil {
		return e
	}
	return freeze.ProbeRootSnapshotRuntime(ctx)
}

func rootPointSource(r ownership.SandboxRoot) Source {
	return Source{Owner: "system", ID: r.Volume.ID, ResourceID: "lv:" + r.Volume.UUID, Name: "系统沙箱", Kind: "root_overlay", Generation: 1, Consistency: "filesystem", Coverage: []string{"当前系统沙箱根可写层"}, Exclusions: []string{"基础区与外部启动控制", "独立挂载的数据和应用卷", "跨卷数据库一致性"}, BlockedActions: map[string]string{"cleanup": "ROOT_CLEANUP_NOT_PENDING: 当前没有已核实的待清理恢复点", "restore": "ROOT_RECOVERY_OFFLINE_RESTORE_UNVERIFIED: 离线恢复尚未通过验收", "clone": "ROOT_RECOVERY_CLONE_UNSUPPORTED"}}
}

func rootFreezePending(records []SystemPoint, source string) bool {
	for _, record := range records {
		if record.Point.SourceID == source && freezePending(record.FreezeState) {
			return true
		}
	}
	return false
}

func (n SystemPoints) rootCompatible(ctx context.Context, r SystemPoint) error {
	root, err := currentRoot()
	if err != nil {
		return err
	}
	if r.Root == nil || root.Pool != r.Pool || root.Volume != r.Volume {
		return errors.New("ROOT_RECOVERY_BINDING_CHANGED")
	}
	actual, err := sandboxboot.SampleBase(ctx, root)
	if err != nil {
		return err
	}
	if !r.Root.Base.Compatible(actual) {
		return errors.New("ROOT_RECOVERY_BASE_CHANGED: 基础层内容已变化，保留原恢复点")
	}
	return nil
}

// CheckRootPointIntent verifies the external journal before the independent
// guard starts LVM. It does not inspect a potentially suspended filesystem.
func CheckRootPointIntent(ctx context.Context, r freeze.RootSnapshotRequest) error {
	if err := sandboxboot.CheckNoPendingRootChange(); err != nil {
		return err
	}
	if !lease.Held(ctx) {
		return errors.New("ROOT_RECOVERY_HOST_LEASE_REQUIRED")
	}
	n := NewRootSystemPoints(nil, freeze.Native{})
	st, _, err := n.load()
	if err != nil {
		return err
	}
	for _, record := range st.Records {
		if record.Point.ID != r.PointID {
			continue
		}
		if record.Point.State != "preparing" || record.TaskKey == "" || record.SnapshotUUID != "" || record.Root == nil || record.Root.TaskID != r.Root.TaskID || record.Pool != r.Pool || record.Volume != r.Volume || record.FreezeState != "held" || record.FreezeMethod != "lvm" || record.FreezeBootID != bootID() || record.FreezeDevice != r.Device || record.FreezeMount != "/ext_overlay" || record.Root.Base.FirmwareID != r.Root.FirmwareID || record.Root.Base.BaseUUID != r.Root.BaseUUID {
			return errors.New("ROOT_RECOVERY_INTENT_CHANGED")
		}
		return nil
	}
	return errors.New("ROOT_RECOVERY_INTENT_MISSING")
}

func (n SystemPoints) executeRootPoint(ctx context.Context, key string, source Source, d Draft, accepted func(string) error) (any, error) {
	if !lease.Held(ctx) || key == "" || accepted == nil || source.Owner != "system" || source.Kind != "root_overlay" {
		return nil, errors.New("ROOT_RECOVERY_OWNER_CONTEXT_REQUIRED")
	}
	if d.Action != "create" && d.Action != "inspect" && d.Action != "delete" {
		return nil, errors.New("ROOT_RECOVERY_ACTION_UNVERIFIED")
	}
	if d.Action == "create" && (!utf8.ValidString(d.Name) || utf8.RuneCountInString(d.Name) > 48 || strings.ContainsAny(d.Name, "\x00\r\n")) {
		return nil, errors.New("RECOVERY_REQUEST_INVALID")
	}
	st, _, err := n.load()
	if err != nil {
		return nil, err
	}
	if root, _, e := (ownership.SandboxStore{}).Load(); e == nil && root != nil && root.Phase == "exited" && (d.Action == "delete" || d.Action == "inspect") {
		return n.executeStoppedPoint(ctx, key, source, d, accepted, st)
	}
	if d.Action == "inspect" {
		return n.inspectRootPoint(ctx, source, d, accepted, st)
	}
	if d.Action == "delete" {
		return n.deleteRootPoint(ctx, key, source, d, accepted, st)
	}
	for _, record := range st.Records {
		if record.TaskKey == key {
			return map[string]any{"point": record.Point}, errors.New("ROOT_RECOVERY_ALREADY_ACCEPTED: 仅核对原任务，不重新创建")
		}
		if freezePending(record.FreezeState) {
			return nil, errors.New("ROOT_RECOVERY_FREEZE_UNCONFIRMED")
		}
	}
	root, err := currentRoot()
	if err != nil {
		return nil, err
	}
	if _, _, _, err = n.rootOwned(ctx, source.ID); err != nil {
		return nil, err
	}
	if err = n.hotplugReady(ctx); err != nil {
		return nil, err
	}
	if err = n.root.guard.RootLVMAvailable(ctx); err != nil {
		return nil, err
	}
	runtimeBefore, runtimeError := currentRootRuntime()
	base, err := sandboxboot.SampleBase(ctx, root)
	if err != nil {
		return nil, err
	}
	check := func(ctx context.Context) error { _, err := sandboxboot.Observe(ctx, root); return err }
	session, err := (lvm.Native{Reader: n.Reader}).OpenRootRecovery(ctx, root, check, n.root.guard)
	if err != nil {
		return nil, err
	}
	defer session.Close()
	_, _, facts, err := n.rootOwned(ctx, source.ID)
	if err != nil {
		return nil, err
	}
	file, err := openFreezeMount(facts)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	mount, err := appmount.Location(file)
	if err != nil || mount.Target != "/ext_overlay" {
		return nil, errors.New("ROOT_RECOVERY_MOUNT_CHANGED")
	}
	var stat unix.Stat_t
	if err = unix.Fstat(int(file.Fd()), &stat); err != nil {
		return nil, err
	}
	var nonce [16]byte
	if _, err = rand.Read(nonce[:]); err != nil {
		return nil, err
	}
	name := strings.TrimSpace(d.Name)
	if name == "" {
		name = "系统改动恢复点"
	}
	record := SystemPoint{Point: Point{ID: hex.EncodeToString(nonce[:]), Owner: "system", SourceID: root.Volume.ID, Name: name, State: "preparing", Consistency: "unknown", Scope: "root_overlay", CreatedAt: time.Now().UTC().Format(time.RFC3339Nano)}, Pool: root.Pool, Volume: root.Volume, TaskKey: key, Root: &RootPointInfo{TaskID: root.TaskID, Base: base}, FreezeState: "held", FreezeMethod: "lvm", FreezeBootID: bootID(), FreezeMount: mount.Target, FreezeDevice: mount.Device, FreezeInode: stat.Ino}
	if err = n.save(record); err != nil {
		return nil, err
	}
	if err = accepted(record.Point.ID); err != nil {
		return map[string]any{"point": record.Point}, err
	}
	actual, commandError := session.CreatePoint(ctx, record.Point.ID)
	releaseError := freeze.ResumeRootOwned(ctx, record.FreezeDevice, root)
	record.FreezeState = "released"
	if releaseError != nil {
		record.FreezeState = "unconfirmed"
	}
	if actual.Identity.UUID == "" && releaseError == nil {
		observed, inspectErr := lvm.RecoverySnapshot(n.Reader.Snapshot(ctx, true), record.Pool, record.Volume, record.Point.ID, "")
		if inspectErr == nil {
			actual = observed
		} else if errors.Is(inspectErr, lvm.ErrRecoverySnapshotMissing) {
			record.Point.State = "failed"
		}
	}
	baseError := error(nil)
	if releaseError == nil {
		baseError = n.rootCompatible(ctx, record)
	}
	if actual.Identity.UUID != "" {
		record.SnapshotUUID = actual.Identity.UUID
		record.Point.State = "unverified"
	}
	if commandError == nil && releaseError == nil && baseError == nil && record.SnapshotUUID != "" {
		record.Point.State = "available"
		record.Point.Consistency = "filesystem"
	}
	if record.Point.State == "available" && runtimeError == nil {
		runtimeAfter, e := currentRootRuntime()
		if e == nil && runtimeAfter == runtimeBefore {
			record.Runtime = &runtimeAfter
		}
	}
	saveError := n.save(record)
	return map[string]any{"point": record.Point}, errors.Join(commandError, releaseError, baseError, saveError)
}

func (n SystemPoints) inspectRootPoint(ctx context.Context, source Source, d Draft, accepted func(string) error, st systemPointState) (any, error) {
	for _, record := range st.Records {
		if record.Point.ID != d.PointID || record.Point.SourceID != source.ID {
			continue
		}
		if err := accepted(record.Point.ID); err != nil {
			return nil, err
		}
		if freezePending(record.FreezeState) {
			if err := n.thawOrphan(ctx, &record); err != nil {
				return nil, err
			}
		}
		p, v, _, err := n.rootOwned(ctx, source.ID)
		if err != nil || !reflect.DeepEqual(p, record.Pool) || !reflect.DeepEqual(v, record.Volume) {
			return nil, errors.Join(err, errors.New("ROOT_RECOVERY_OWNER_CHANGED"))
		}
		root, err := currentRoot()
		if err != nil {
			return nil, err
		}
		actual, err := observeRootPoint(n.Reader.Snapshot(ctx, true), root, record.Point.ID, record.SnapshotUUID)
		if err != nil {
			if errors.Is(err, lvm.ErrRecoverySnapshotMissing) {
				record.Point.State = "failed"
				if record.Deletion != nil {
					record.Point.State, record.Deletion.State = "deleted", "done"
				}
				if saveError := n.save(record); saveError != nil {
					return nil, saveError
				}
				return map[string]any{"point": record.Point}, nil
			}
			return map[string]any{"point": record.Point}, err
		}
		if record.Deletion != nil && record.Deletion.State == "done" {
			return nil, errors.New("ROOT_DELETE_COMPLETED_POINT_REAPPEARED")
		}
		record.SnapshotUUID = actual.Identity.UUID
		if record.Deletion != nil {
			record.Deletion.State = "retained"
			if record.Point.Consistency == "filesystem" {
				record.Point.State = "available"
			}
		}
		if record.Point.Consistency != "filesystem" {
			record.Point.State = "unverified"
		}
		if err = n.save(record); err != nil {
			return nil, err
		}
		return map[string]any{"point": record.Point}, nil
	}
	return nil, os.ErrNotExist
}
