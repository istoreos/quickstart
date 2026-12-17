package lvm

import (
	"bytes"
	"context"
	"errors"
	"fmt"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
)

type volumeWork struct {
	service  *Service
	op       Operation
	registry ownership.Registry
	original []byte
	volume   ownership.Volume
	phase    int
}
type volumeReformatBound interface {
	ReformatVolume(context.Context, inventory.Resource, string, string) error
	VerifyFilesystem(context.Context, inventory.Resource, string) error
}

func (w *volumeWork) save(ctx context.Context, remove bool) error {
	return lease.Run(ctx, "持久保存卷归属与容量预留", func() error {
		volumes := []ownership.Volume{}
		found := false
		for _, v := range w.registry.Volumes {
			if v.ID == w.volume.ID {
				found = true
				if !remove {
					volumes = append(volumes, w.volume)
				}
			} else {
				volumes = append(volumes, v)
			}
		}
		if !found && !remove {
			volumes = append(volumes, w.volume)
		}
		w.registry.Volumes = volumes
		if err := w.service.store.Save(w.registry, w.original); err != nil {
			return err
		}
		var err error
		w.registry, w.original, err = w.service.store.Load()
		return err
	})
}
func (w *volumeWork) current(ctx context.Context) (inventory.Snapshot, inventory.Resource, error) {
	_, raw, err := w.service.store.Load()
	if err != nil {
		return inventory.Snapshot{}, inventory.Resource{}, err
	}
	if !bytes.Equal(raw, w.original) {
		return inventory.Snapshot{}, inventory.Resource{}, errors.New("OWNERSHIP_CHANGED")
	}
	s := w.service.reader.Snapshot(ctx, true)
	source, _, pool, err := poolFacts(s, w.op.Pool)
	if err != nil {
		return s, pool, err
	}
	if source.Identity != w.op.Source.Identity || source.CurrentPath != w.op.Source.CurrentPath || source.Revision != w.op.Source.Revision || source.ReadOnly {
		return s, pool, errors.New("LVM_PV_SOURCE_CHANGED")
	}
	return s, pool, nil
}
func (w *volumeWork) check(ctx context.Context) error {
	s, pool, err := w.current(ctx)
	if err != nil {
		return err
	}
	registry := w.registry
	if w.op.ReconcilesUUID {
		for _, v := range registry.Volumes {
			if v.ID == w.volume.ID && v.UUID == "" {
				target, ok := s.Resource(w.op.Target.ID)
				if !ok {
					return errors.New("LVM_PENDING_VOLUME_MISSING")
				}
				observed, e := pendingVolume(s, registry, v, target)
				if e != nil {
					return e
				}
				if observed.UUID != w.volume.UUID {
					return errors.New("LVM_PENDING_VOLUME_CHANGED")
				}
				registry = registryWithVolume(registry, observed)
			}
		}
	}
	if err = validateContents(s, registry, w.op.Pool, w.volume.ID); err != nil {
		return err
	}
	if w.op.Kind != "delete-system-volume" && w.op.Kind != "unmount-system-volume" && w.op.Kind != "release-system-volume-mount" && w.op.Kind != "reformat-system-volume" && w.op.Kind != "finish-reformat-system-volume" {
		if err = checkPoolPressure(pool); err != nil {
			return err
		}
	}
	if w.op.Kind == "delete-system-volume" || w.op.Kind == "reformat-system-volume" {
		if err = checkPoolDeletion(pool); err != nil {
			return err
		}
	}
	if initializesVolume(w.op.Kind) || w.op.Kind == "grow-system-volume" {
		if err = checkReservation(s, w.registry, w.op.Pool, w.volume.ID, w.op.TargetBytes); err != nil {
			return err
		}
	}
	projected := s
	projected.Resources = make([]inventory.Resource, 0, len(s.Resources))
	newID, newFSID, newHolder := "", "", ""
	if w.op.Kind == "create-system-volume" && w.phase >= 1 {
		lv, ok := s.Resource("lv:" + w.volume.UUID)
		if !ok || lv.Kind != "lv" || lv.Name != w.volume.Name || lv.Identity.UUID != w.volume.UUID || lv.Protected || lv.ReadOnly || lv.ReadState != inventory.Fresh || len(lv.Mounts) > 0 || len(lv.Consumers) > 0 {
			return errors.New("LVM_NEW_VOLUME_CHANGED_OR_USED")
		}
		size, e := blockBytes(lv)
		if e != nil || size != w.op.TargetBytes {
			return errors.New("LVM_NEW_VOLUME_SIZE_CHANGED")
		}
		fs, exists := volumeFS(s, lv)
		if w.phase == 1 && (exists || lv.Filesystem != "") {
			return errors.New("LVM_NEW_VOLUME_SIGNATURE_CHANGED")
		}
		if w.phase >= 2 && (!exists || fs.Identity.UUID != w.volume.FSUUID || fs.Filesystem != "ext4" || !fs.Identity.Reliable || len(fs.Mounts) > 0 || len(fs.Consumers) > 0) {
			return errors.New("LVM_NEW_FILESYSTEM_CHANGED")
		}
		newID, newFSID, newHolder = lv.ID, fs.ID, "holder:"+lv.Details["kernelName"]
	}
	for _, r := range s.Resources {
		if r.ID == newID || newFSID != "" && r.ID == newFSID {
			continue
		}
		if r.ID == pool.ID && newID != "" {
			consumers := []inventory.Consumer{}
			for _, c := range r.Consumers {
				if c.ID != newHolder {
					consumers = append(consumers, c)
				}
			}
			r.Consumers = consumers
		}
		if w.op.Kind == "grow-system-volume" && w.phase >= 1 {
			if r.ID == w.op.Target.ID {
				if r.Identity != w.op.Target.Identity || r.Name != w.op.Target.Name || r.Filesystem != w.op.Target.Filesystem {
					return errors.New("LVM_GROWN_VOLUME_CHANGED")
				}
				size, e := blockBytes(r)
				if e != nil || size != w.op.TargetBytes {
					return errors.New("LVM_GROWN_VOLUME_SIZE_CHANGED")
				}
				r.Capacity.BlockBytes = w.op.Target.Capacity.BlockBytes
				r.Revision = w.op.Target.Revision
			}
			if r.ID == w.op.Filesystem.ID {
				if r.Identity.UUID != w.volume.FSUUID || r.Filesystem != "ext4" {
					return errors.New("LVM_GROWN_FILESYSTEM_CHANGED")
				}
				r.Capacity.BlockBytes = w.op.Filesystem.Capacity.BlockBytes
				r.Revision = w.op.Filesystem.Revision
			}
		}
		if (w.op.Kind == "finish-system-volume" || w.op.Kind == "initialize-system-volume") && w.phase >= 2 && w.op.Filesystem.ID == "" {
			if r.Kind == "filesystem" && len(r.Parents) == 1 && r.Parents[0] == w.op.Target.ID {
				if r.Identity.UUID != w.volume.FSUUID || r.Filesystem != "ext4" || !r.Identity.Reliable || len(r.Mounts) > 0 || len(r.Consumers) > 0 {
					return errors.New("LVM_FINISHED_FILESYSTEM_CHANGED")
				}
				continue
			}
			if r.ID == w.op.Target.ID {
				if r.Identity != w.op.Target.Identity {
					return errors.New("LVM_FINISHED_VOLUME_CHANGED")
				}
				r.Filesystem, r.Revision, r.Details = w.op.Target.Filesystem, w.op.Target.Revision, w.op.Target.Details
			}
		}
		projected.Resources = append(projected.Resources, r)
	}
	if !sameJSON(layout(projected, w.op.Pool.VGUUID), w.op.PoolLayout) {
		return errors.New("LVM_POOL_LAYOUT_CHANGED")
	}
	check, err := writeguard.Evaluate(projected, poolGuard(w.op), true)
	if err != nil {
		return err
	}
	if check.Fingerprint != w.op.ScopeFingerprint {
		return errors.New("LVM_VOLUME_SCOPE_CHANGED")
	}
	return nil
}

func (m *Service) volumeOperation(ctx context.Context, op Operation) error {
	registry, raw, err := m.store.Load()
	if err != nil {
		return err
	}
	if registryDigest(raw) != op.RegistryDigest {
		return errors.New("LVM_REGISTRY_CHANGED: 请重新核对卷归属与容量计划")
	}
	w := &volumeWork{service: m, op: op, registry: registry, original: raw, volume: op.Volume}
	if err = w.check(ctx); err != nil {
		return err
	}
	if op.ReconcilesUUID {
		if err = w.save(ctx, false); err != nil {
			return err
		}
	}
	if op.Kind == "create-system-volume" {
		if op.Volume.Initialization != "raw" {
			if err = m.provider.ValidateFormat(ctx, op.TargetBytes); err != nil {
				return err
			}
		}
		if err = w.save(ctx, false); err != nil {
			return err
		}
	}
	if op.Kind == "grow-system-volume" {
		w.volume.ReservationBytes, w.volume.State = fmt.Sprint(op.TargetBytes), "growing"
		if err = w.save(ctx, false); err != nil {
			return err
		}
	}
	if op.Kind == "initialize-system-volume" || op.Kind == "mount-system-volume" {
		if err = w.save(ctx, false); err != nil {
			return err
		}
	}
	if op.Kind == "reformat-system-volume" {
		if err = m.provider.ValidateFormat(ctx, op.TargetBytes); err != nil {
			return err
		}
		if err = w.save(ctx, false); err != nil {
			return err
		}
	}
	// Only this admitted volume workflow may open a shared protected PV. The
	// native session retains an exact volume namespace and forbids PV/VG/pool
	// initialization; the target LV and filesystem keep all root protections.
	ctx = context.WithValue(ctx, volumeNamespaceKey{}, &volumeNamespace{pool: op.Pool, volume: &w.volume})
	bound, err := m.provider.Open(ctx, op.Source, w.check)
	if err != nil {
		return err
	}
	defer bound.Close()
	if op.Kind == "reformat-system-volume" || op.Kind == "finish-reformat-system-volume" {
		reformatter, ok := bound.(volumeReformatBound)
		if !ok {
			return errors.New("LVM_REFORMAT_NOT_CONNECTED")
		}
		current := m.reader.Snapshot(ctx, true)
		lv, exists := current.Resource(op.Target.ID)
		if !exists {
			return errors.New("LVM_VOLUME_MISSING")
		}
		if op.Kind == "reformat-system-volume" {
			if err = reformatter.ReformatVolume(ctx, lv, w.volume.FSUUID, w.volume.PendingFSUUID); err != nil {
				return err
			}
		} else if err = reformatter.VerifyFilesystem(ctx, lv, w.volume.PendingFSUUID); err != nil {
			return err
		}
		if err = m.wait(ctx, func(s inventory.Snapshot) (bool, error) {
			if !fresh(s, "applications") || !fresh(s, "mounts") {
				return false, errors.New("LVM_USAGE_UNKNOWN")
			}
			r, found := s.Resource(op.Target.ID)
			if !found || r.Identity != op.Target.Identity || r.ReadState != inventory.Fresh || len(r.Mounts) != 0 || r.Details["configuredMount"] != "" {
				return false, errors.New("LVM_REFORMAT_RESULT_UNKNOWN")
			}
			fs, found := volumeFS(s, r)
			if !found {
				return false, nil
			}
			if fs.Identity.UUID != w.volume.PendingFSUUID || fs.Filesystem != "ext4" || !fs.Identity.Reliable || len(fs.Mounts) != 0 || fs.Details["configuredMount"] != "" {
				return false, errors.New("LVM_REFORMAT_RESULT_CHANGED")
			}
			return fs.Details["ext4GeometryState"] == "fresh" && fs.Capacity.FilesystemBytes != nil, nil
		}); err != nil {
			return err
		}
		w.volume.FSUUID, w.volume.PendingFSUUID, w.volume.State = w.volume.PendingFSUUID, "", "ready"
		return w.save(ctx, false)
	}
	if op.Kind == "unmount-system-volume" {
		fsBound, ok := bound.(volumeFilesystemBound)
		if !ok {
			return errors.New("LVM_MOUNT_NOT_CONNECTED")
		}
		b, err := ownedFilesystemBinding(m.reader.Snapshot(ctx, true), op.Target, w.volume)
		if err != nil {
			return err
		}
		if err = fsBound.UnmountVolume(ctx, op.Target, b, w.volume.MountPoint); err != nil {
			return err
		}
		return w.verifyResult(ctx, false)
	}
	if op.Kind == "release-system-volume-mount" {
		releaser, ok := bound.(volumeMountPolicyReleaser)
		if !ok {
			return errors.New("LVM_MOUNT_POLICY_NOT_CONNECTED")
		}
		binding, err := ownedFilesystemBinding(m.reader.Snapshot(ctx, true), op.Target, w.volume)
		if err != nil {
			return err
		}
		if err = releaser.ReleaseVolumeMount(ctx, op.Target, binding, w.volume.MountPoint); err != nil {
			return err
		}
		return m.wait(ctx, func(s inventory.Snapshot) (bool, error) {
			if !fresh(s, "applications") || !fresh(s, "mounts") {
				return false, errors.New("LVM_MOUNT_POLICY_RESULT_UNKNOWN")
			}
			lv, ok := s.Resource(op.Target.ID)
			if !ok || lv.ReadState != inventory.Fresh || lv.Identity != op.Target.Identity || len(lv.Mounts) != 0 {
				return false, errors.New("LVM_VOLUME_RESULT_UNKNOWN")
			}
			fs, ok := volumeFS(s, lv)
			if !ok || fs.ReadState != inventory.Fresh || !fs.Identity.Reliable || fs.Identity.UUID != w.volume.FSUUID || len(fs.Mounts) != 0 {
				return false, errors.New("LVM_FILESYSTEM_CHANGED")
			}
			return fs.Details["configuredMount"] == "" && lv.Details["configuredMount"] == "", nil
		})
	}
	if op.Kind == "delete-system-volume" {
		if err = bound.DeleteVolume(ctx, op.Pool, w.volume); err != nil {
			return err
		}
		if err = m.wait(ctx, func(s inventory.Snapshot) (bool, error) {
			if !fresh(s, "lvm") || !fresh(s, "blocks") {
				return false, errors.New("LVM_DELETE_READ_FAILED")
			}
			if _, exists := s.Resource(op.Target.ID); exists {
				return false, nil
			}
			for _, r := range s.Resources {
				for _, parent := range r.Parents {
					if parent == op.Target.ID {
						return false, nil
					}
				}
			}
			return true, nil
		}); err != nil {
			return err
		}
		s, _, err := w.current(ctx)
		if err != nil {
			return err
		}
		expected := []LVFact{}
		for _, fact := range op.PoolLayout {
			if fact.ID != op.Target.ID {
				expected = append(expected, fact)
			}
		}
		if !sameJSON(layout(s, op.Pool.VGUUID), expected) {
			return errors.New("LVM_DELETE_OTHER_STRUCTURE_CHANGED")
		}
		return w.save(ctx, true)
	}
	if op.Kind == "create-system-volume" {
		if err = bound.CreateVolume(ctx, op.Pool, w.volume, op.TargetBytes); err != nil {
			return err
		}
		if err = m.wait(ctx, func(s inventory.Snapshot) (bool, error) {
			if !fresh(s, "lvm") {
				return false, errors.New("LVM_NEW_VOLUME_READ_FAILED")
			}
			matches := []inventory.Resource{}
			for _, r := range s.Resources {
				if r.Kind == "lv" && r.Details["vgUUID"] == op.Pool.VGUUID && r.Name == w.volume.Name {
					matches = append(matches, r)
				}
			}
			if len(matches) == 0 {
				return false, nil
			}
			if len(matches) != 1 {
				return false, errors.New("LVM_NEW_VOLUME_AMBIGUOUS")
			}
			r := matches[0]
			size, e := blockBytes(r)
			if e != nil || size != op.TargetBytes || r.Details["segtype"] != "thin" || r.Details["pool_lv"] != op.Pool.PoolName || !hasTag(r.Details["lv_tags"], op.Pool.Tag) || r.Filesystem != "" || len(r.Mounts) > 0 {
				return false, errors.New("LVM_NEW_VOLUME_FACT_MISMATCH")
			}
			w.volume.UUID = r.Identity.UUID
			return true, nil
		}); err != nil {
			return err
		}
		w.phase = 1
		if err = w.save(ctx, false); err != nil {
			return err
		}
		if err = w.assignAlias(ctx); err != nil {
			return err
		}
		if w.volume.Initialization == "raw" {
			if err = w.check(ctx); err != nil {
				return err
			}
			w.volume.State = "ready"
			return w.save(ctx, false)
		}
		s := m.reader.Snapshot(ctx, true)
		lv, ok := s.Resource("lv:" + w.volume.UUID)
		if !ok {
			return errors.New("LVM_NEW_VOLUME_MISSING")
		}
		if err = bound.FormatVolume(ctx, lv, w.volume.FSUUID); err != nil {
			return err
		}
		w.phase = 2
	} else if op.Kind == "finish-system-volume" || op.Kind == "initialize-system-volume" {
		if err = w.assignAlias(ctx); err != nil {
			return err
		}
		if w.volume.Initialization == "raw" {
			if err = w.check(ctx); err != nil {
				return err
			}
			w.volume.State = "ready"
			return w.save(ctx, false)
		}
		if op.Filesystem.ID == "" {
			if err = m.provider.ValidateFormat(ctx, op.TargetBytes); err != nil {
				return err
			}
			s := m.reader.Snapshot(ctx, true)
			lv, ok := s.Resource(op.Target.ID)
			if !ok {
				return errors.New("LVM_PARTIAL_VOLUME_MISSING")
			}
			if err = bound.FormatVolume(ctx, lv, w.volume.FSUUID); err != nil {
				return err
			}
			w.phase = 2
		}
	} else if op.Kind != "mount-system-volume" {
		if op.Kind == "grow-system-volume" {
			if err = bound.GrowVolume(ctx, op.Pool, w.volume, op.TargetBytes); err != nil {
				return err
			}
			if err = m.wait(ctx, func(s inventory.Snapshot) (bool, error) {
				r, ok := s.Resource(op.Target.ID)
				if !ok || !fresh(s, "lvm") {
					return false, errors.New("LVM_GROW_READ_FAILED")
				}
				size, e := blockBytes(r)
				return e == nil && size == op.TargetBytes, e
			}); err != nil {
				return err
			}
			w.phase = 1
		}
		s := m.reader.Snapshot(ctx, true)
		lv, ok := s.Resource(op.Target.ID)
		if !ok {
			return errors.New("LVM_GROWN_VOLUME_MISSING")
		}
		if err = bound.GrowFilesystem(ctx, lv, w.volume.FSUUID); err != nil {
			return fmt.Errorf("LVM_FILESYSTEM_GROW_FAILED: 块容量与文件系统容量分别查看；不重放lvextend: %w", err)
		}
	}
	if err = m.wait(ctx, func(s inventory.Snapshot) (bool, error) {
		lv, ok := s.Resource("lv:" + w.volume.UUID)
		if !ok {
			return false, errors.New("LVM_VOLUME_MISSING")
		}
		fs, ok := volumeFS(s, lv)
		if !ok {
			return false, nil
		}
		if fs.Identity.UUID != w.volume.FSUUID || fs.Filesystem != "ext4" || !fs.Identity.Reliable {
			return false, errors.New("LVM_FILESYSTEM_CHANGED")
		}
		if fs.Details["ext4GeometryState"] != "fresh" || fs.Capacity.FilesystemBytes == nil {
			return false, nil
		}
		size, e := number(*fs.Capacity.FilesystemBytes)
		return e == nil && size == op.TargetBytes, e
	}); err != nil {
		return err
	}
	if err = w.check(ctx); err != nil {
		return err
	}
	if mountsVolume(op) {
		fsBound, ok := bound.(volumeFilesystemBound)
		if !ok {
			return errors.New("LVM_MOUNT_NOT_CONNECTED")
		}
		current := m.reader.Snapshot(ctx, true)
		lv, ok := current.Resource("lv:" + w.volume.UUID)
		if !ok {
			return errors.New("LVM_VOLUME_MISSING")
		}
		binding, err := ownedFilesystemBinding(current, lv, w.volume)
		if err != nil {
			return err
		}
		if err = fsBound.MountVolume(ctx, lv, binding, w.volume.MountPoint, w.volume.AutoMount); err != nil {
			return err
		}
		if err = w.verifyResult(ctx, true); err != nil {
			return err
		}
	}
	w.volume.State = "ready"
	return w.save(ctx, false)
}

func (w *volumeWork) assignAlias(ctx context.Context) error {
	if w.volume.InitialAlias == "" {
		return nil
	}
	lv, ok := w.service.reader.Snapshot(ctx, true).Resource("lv:" + w.volume.UUID)
	if !ok || !lv.Identity.Reliable || w.service.initialAlias == nil {
		return errors.New("LVM_NAME_IDENTITY_UNVERIFIED")
	}
	if err := w.service.initialAlias(ctx, lv.ID, lv.Identity.Key, w.volume.InitialAlias); err != nil {
		return err
	}
	w.volume.InitialAlias = ""
	return w.save(ctx, false)
}

func (w *volumeWork) verifyResult(ctx context.Context, mounted bool) error {
	return w.service.wait(ctx, func(s inventory.Snapshot) (bool, error) {
		lv, ok := s.Resource("lv:" + w.volume.UUID)
		if !ok || lv.ReadState != inventory.Fresh || lv.Identity.UUID != w.volume.UUID || lv.Protected {
			return false, errors.New("LVM_VOLUME_RESULT_UNKNOWN")
		}
		fs, ok := volumeFS(s, lv)
		if !ok || fs.Filesystem != "ext4" || fs.Identity.UUID != w.volume.FSUUID || !fs.Identity.Reliable || fs.ReadState != inventory.Fresh {
			return false, errors.New("LVM_FILESYSTEM_CHANGED")
		}
		if mounted {
			return len(fs.Mounts) == 1 && fs.Mounts[0] == w.volume.MountPoint, nil
		}
		return len(fs.Mounts) == 0, nil
	})
}
