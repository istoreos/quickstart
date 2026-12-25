package lvm

import (
	"context"
	"errors"
	"os"
	"reflect"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/storage/ext4info"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"github.com/istoreos/quickstart/backend/modules/storage/statefile"
	"golang.org/x/sys/unix"
)

// Only the immutable pre-root owner supplies check. Generic volume sessions
// cannot acquire this type or replace their protected-volume admission.
type OfflineRootRecoverySession struct {
	session *Session
	root    ownership.SandboxRoot
}

func inspectOfflineRoot(s inventory.Snapshot, root ownership.SandboxRoot) (RecoveryFacts, error) {
	var empty RecoveryFacts
	if root.Validate() != nil || root.Phase != "active" || s.RootSandboxTask != root.TaskID || !fresh(s, "root-sandbox") {
		return empty, errors.New("ROOT_OFFLINE_OWNER_UNKNOWN")
	}
	f, e := InspectRegisteredVolume(s, root.Pool, root.Volume)
	if e != nil {
		return empty, e
	}
	lv, fs := f.Origin, f.Filesystem
	if lv.ReadOnly || lv.Details["rootSandboxClaim"] != root.Volume.ID || lv.Details["rootSandboxTask"] != root.TaskID || lv.Details["rootSandboxPhase"] != "active" || lv.Capacity.BlockBytes == nil || *lv.Capacity.BlockBytes != root.Volume.ReservationBytes || fs.ID == "" || fs.ReadState != inventory.Fresh || !RootFilesystemIdentityKnown(s, fs, root) || fs.Filesystem != "ext4" || fs.Identity.UUID != root.Volume.FSUUID || fs.Details["ext4GeometryState"] != "fresh" || fs.Details["majorMinor"] == "" || fs.Details["majorMinor"] != lv.Details["majorMinor"] || fs.CurrentPath != lv.CurrentPath {
		return empty, errors.New("ROOT_OFFLINE_ORIGIN_CHANGED")
	}
	for _, r := range []inventory.Resource{lv, fs} {
		if len(r.Mounts) > 0 {
			return empty, errors.New("ROOT_OFFLINE_STILL_MOUNTED")
		}
		for _, c := range r.Consumers {
			if c.ID != root.ConsumerID() {
				return empty, errors.New("ROOT_OFFLINE_OTHER_CONSUMER")
			}
		}
	}
	return f, nil
}
func (n Native) OpenOfflineRootRecovery(ctx context.Context, root ownership.SandboxRoot, check func(context.Context) error) (*OfflineRootRecoverySession, error) {
	if !lease.Held(ctx) || n.Reader == nil || check == nil {
		return nil, errors.New("ROOT_OFFLINE_CONTEXT_REQUIRED")
	}
	verify := func(ctx context.Context) error {
		var mount unix.Statfs_t
		boot, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
		if unix.Statfs("/", &mount) != nil || mount.Type != unix.SQUASHFS_MAGIC || mount.Flags&unix.ST_RDONLY == 0 || err != nil || !fsUUID.MatchString(strings.TrimSpace(string(boot))) || strings.TrimSpace(string(boot)) == root.ObservedBootID || strings.TrimSpace(string(boot)) == root.BeforeBootID {
			return errors.New("ROOT_OFFLINE_IMMUTABLE_NEW_BOOT_REQUIRED")
		}
		current, _, e := (ownership.SandboxStore{}).Load()
		if e != nil {
			return e
		}
		if current == nil || !reflect.DeepEqual(*current, root) {
			return errors.New("ROOT_OFFLINE_CONTROL_CHANGED")
		}
		if e = check(ctx); e != nil {
			return e
		}
		_, e = inspectOfflineRoot(n.Reader.Snapshot(ctx, true), root)
		return e
	}
	if e := verify(ctx); e != nil {
		return nil, e
	}
	f, e := inspectOfflineRoot(n.Reader.Snapshot(ctx, true), root)
	if e != nil {
		return nil, e
	}
	ctx = context.WithValue(ctx, volumeNamespaceKey{}, &volumeNamespace{pool: root.Pool, volume: &root.Volume})
	bound, e := n.Open(ctx, f.PV, verify)
	if e != nil {
		return nil, e
	}
	s, ok := bound.(*Session)
	if !ok {
		bound.Close()
		return nil, errors.New("ROOT_OFFLINE_NATIVE_REQUIRED")
	}
	return &OfflineRootRecoverySession{s, root}, nil
}
func (r *OfflineRootRecoverySession) Close() { r.session.Close() }
func (r *OfflineRootRecoverySession) CopyPoint(ctx context.Context, id, uuid string, phase func(string, RootCopyProgress) error) (progress RootCopyProgress, result error) {
	s, root := r.session, r.root
	if !lease.Held(ctx) || phase == nil || !recoveryID.MatchString(id) || !lvmUUID.MatchString(uuid) {
		return progress, errors.New("ROOT_OFFLINE_POINT_CONTEXT_REQUIRED")
	}
	var document any
	raw, e := (statefile.Store{Path: ownership.RootRecoveryPath, Limit: 512 * 1024}).Load(&document)
	if e != nil {
		return progress, e
	}
	claims, e := ownership.RootPointClaims(raw)
	if e != nil {
		return progress, e
	}
	registered := false
	for _, c := range claims {
		if c.ID == id && c.SnapshotUUID == uuid && c.Pool == root.Pool && c.Volume == root.Volume && c.State == "available" && (c.FreezeState == "released" || c.FreezeState == "boot-recovered" || c.FreezeState == "recovered") {
			registered = true
		}
	}
	if !registered {
		return progress, errors.New("ROOT_OFFLINE_POINT_NOT_AVAILABLE")
	}
	if e = s.verify(ctx); e != nil {
		return progress, e
	}
	point, e := s.ActivateRecoverySnapshot(ctx, root.Pool, root.Volume, id, uuid)
	if e != nil {
		return progress, e
	}
	defer func() {
		result = errors.Join(result, s.DeactivateRecoverySnapshot(lease.ForCleanup(ctx), root.Pool, root.Volume, id, uuid))
	}()
	facts, e := inspectOfflineRoot(s.reader.Snapshot(ctx, true), root)
	if e != nil {
		return progress, e
	}
	open := func(resource inventory.Resource, flags int) (*os.File, error) {
		fd, err := unix.Open(resource.CurrentPath, flags|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		if err != nil {
			return nil, err
		}
		file := os.NewFile(uintptr(fd), resource.CurrentPath)
		if err = sourceGeometry(file, resource); err != nil {
			file.Close()
			return nil, err
		}
		return file, nil
	}
	source, e := open(point, unix.O_RDONLY)
	if e != nil {
		return progress, e
	}
	defer source.Close()
	target, e := open(facts.Origin, unix.O_RDWR)
	if e != nil {
		return progress, e
	}
	defer target.Close()
	size, e := blockBytes(facts.Origin)
	if e != nil {
		return progress, e
	}
	info, e := ext4info.Read(source, size, root.Volume.FSUUID)
	if e != nil {
		return progress, e
	}
	if info.State&2 != 0 {
		return progress, errors.New("ROOT_OFFLINE_POINT_FILESYSTEM_ERROR")
	}
	admit := func(ctx context.Context, remaining uint64) error {
		if e := s.verify(ctx); e != nil {
			return e
		}
		current, e := inspectOfflineRoot(s.reader.Snapshot(ctx, true), root)
		if e != nil {
			return e
		}
		actual, e := RecoverySnapshot(s.reader.Snapshot(ctx, true), root.Pool, root.Volume, id, uuid)
		if e != nil {
			return e
		}
		if e = sourceGeometry(source, actual); e != nil {
			return e
		}
		if e = sourceGeometry(target, current.Origin); e != nil {
			return e
		}
		ro, e := unix.IoctlGetInt(int(source.Fd()), unix.BLKROGET)
		if e != nil || ro != 1 {
			return errors.New("ROOT_OFFLINE_POINT_NOT_READ_ONLY")
		}
		ro, e = unix.IoctlGetInt(int(target.Fd()), unix.BLKROGET)
		if e != nil || ro != 0 {
			return errors.New("ROOT_OFFLINE_TARGET_READ_ONLY")
		}
		return RootWriteHeadroom(current.Pool, remaining)
	}
	if e = admit(ctx, 0); e != nil {
		return progress, e
	}
	result = lease.Run(ctx, "离线恢复同一根卷内容并完整读回；保留所有点关联", func() error {
		var err error
		progress, err = copyRootContent(ctx, source, target, size, rootCopyHooks{Admit: admit, Phase: phase})
		return err
	})
	return progress, result
}
