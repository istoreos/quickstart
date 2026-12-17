package lvm

import (
	"context"
	"errors"
	"os"
	"regexp"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/storage/freeze"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
)

// These commands belong to the system-volume owner. The caller supplies its
// durable point identity; this module still pins and verifies the original PV.
type RecoveryFacts struct {
	PV         inventory.Resource
	Origin     inventory.Resource
	Filesystem inventory.Resource
	Pool       inventory.Resource
}

func InspectRecoveryPool(s inventory.Snapshot, p ownership.Pool) (inventory.Resource, inventory.Resource, error) {
	pv, _, pool, e := poolFacts(s, p)
	return pv, pool, e
}
func InspectRecovery(s inventory.Snapshot, p ownership.Pool, v ownership.Volume) (RecoveryFacts, error) {
	if err := validVolume(p, v); err != nil {
		return RecoveryFacts{}, err
	}
	if v.State != "ready" {
		return RecoveryFacts{}, errors.New("RECOVERY_VOLUME_NOT_READY")
	}
	facts, err := InspectRegisteredVolume(s, p, v)
	if err != nil {
		return facts, err
	}
	if facts.Origin.Protected || facts.Origin.ReadOnly {
		return RecoveryFacts{}, errors.New("RECOVERY_ORIGIN_PROOF_CHANGED")
	}
	fs := facts.Filesystem
	if fs.ID == "" || fs.Filesystem != "ext4" || fs.Identity.UUID != v.FSUUID || fs.ReadState != inventory.Fresh || fs.Details["ext4GeometryState"] != "fresh" {
		return RecoveryFacts{}, errors.New("RECOVERY_EXT4_PROOF_CHANGED")
	}
	return facts, nil
}

func OfflineRecovery(f RecoveryFacts) error {
	for _, r := range []inventory.Resource{f.Origin, f.Filesystem} {
		if len(r.Mounts) > 0 {
			return errors.New("RECOVERY_VOLUME_MOUNTED: 先从所属模块停止并卸载此卷，再核对离线恢复")
		}
		for _, c := range r.Consumers {
			if c.ID != "signature" {
				return errors.New("RECOVERY_VOLUME_REFERENCED: 已知引用仍在，请从所属模块处理")
			}
		}
	}
	return nil
}

var recoveryID = regexp.MustCompile(`^[a-f0-9]{32}$`)
var ErrRecoverySnapshotMissing = errors.New("RECOVERY_SNAPSHOT_MISSING: 已核实当前池中未发现此恢复点")

func RecoverySnapshot(s inventory.Snapshot, p ownership.Pool, v ownership.Volume, id, uuid string) (inventory.Resource, error) {
	if !recoveryID.MatchString(id) {
		return inventory.Resource{}, errors.New("RECOVERY_POINT_ID_INVALID")
	}
	var found inventory.Resource
	count := 0
	for _, r := range s.Resources {
		if r.Kind != "lv" || r.Details["vgUUID"] != p.VGUUID || r.Name != "qs_point_"+id {
			continue
		}
		count++
		found = r
	}
	if count == 0 {
		return found, ErrRecoverySnapshotMissing
	}
	if count != 1 || found.ReadState != inventory.Fresh || !found.Identity.Reliable || uuid != "" && found.Identity.UUID != uuid || found.Owner != "system" || found.Details["systemOwnershipState"] != "verified" || found.Details["pool_lv"] != p.PoolName || found.Details["origin"] != v.Name || found.Details["segtype"] != "thin" || !hasTag(found.Details["lv_tags"], p.Tag) || !hasTag(found.Details["lv_tags"], "quickstart.point."+id) {
		return found, errors.New("RECOVERY_SNAPSHOT_IDENTITY_UNKNOWN")
	}
	if len(found.Details["lv_attr"]) < 2 || found.Details["lv_attr"][1] != 'r' {
		return found, errors.New("RECOVERY_SNAPSHOT_NOT_READ_ONLY")
	}
	if found.Capacity.BlockBytes == nil || *found.Capacity.BlockBytes != v.ReservationBytes {
		return found, errors.New("RECOVERY_SNAPSHOT_SIZE_CHANGED")
	}
	return found, nil
}
func (s *Session) CreateRecoverySnapshot(ctx context.Context, p ownership.Pool, v ownership.Volume, id string) (inventory.Resource, error) {
	return s.createRecoverySnapshot(ctx, p, v, id, false)
}
func (s *Session) CreateOnlineRecoverySnapshot(ctx context.Context, p ownership.Pool, v ownership.Volume, id string) (inventory.Resource, error) {
	return s.createRecoverySnapshot(ctx, p, v, id, true)
}
func (s *Session) createRecoverySnapshot(ctx context.Context, p ownership.Pool, v ownership.Volume, id string, online bool) (inventory.Resource, error) {
	if !recoveryID.MatchString(id) {
		return inventory.Resource{}, errors.New("RECOVERY_POINT_ID_INVALID")
	}
	facts, e := InspectRecovery(s.reader.Snapshot(ctx, true), p, v)
	if e != nil {
		return inventory.Resource{}, e
	}
	if !online {
		if e = OfflineRecovery(facts); e != nil {
			return inventory.Resource{}, e
		}
	} else if len(facts.Filesystem.Mounts) == 0 {
		return inventory.Resource{}, errors.New("RECOVERY_ONLINE_MOUNT_REQUIRED")
	}
	if e = checkPoolPressure(facts.Pool); e != nil {
		return inventory.Resource{}, e
	}
	for _, r := range s.reader.Snapshot(ctx, true).Resources {
		if r.Name == "qs_point_"+id && r.Details["vgUUID"] == p.VGUUID {
			return inventory.Resource{}, errors.New("RECOVERY_SNAPSHOT_ALREADY_EXISTS: 请核对原任务，不会复用同名结构")
		}
	}
	e = s.withVolume(ctx, facts.Origin, func(_ *os.File, _ string) error {
		if online {
			return lease.Run(ctx, "由 LVM 原生冻结创建恢复点并核对恢复映射", func() error {
				return (freeze.Native{}).Snapshot(ctx, freeze.SnapshotRequest{Pool: p, Volume: v, PointID: id, PVPath: s.alias, Device: facts.Filesystem.Details["majorMinor"]}, s.file, s.parent)
			})
		}
		_, e := s.run(ctx, "创建只读离线系统卷恢复点", "lvcreate", "--snapshot", "--permission", "r", "--activate", "n", "--setactivationskip", "y", "--name", "qs_point_"+id, "--addtag", p.Tag, "--addtag", "quickstart.point."+id, "--devices", s.alias, "--nohints", p.VGName+"/"+v.Name)
		return e
	})
	if e != nil {
		return inventory.Resource{}, e
	}
	return RecoverySnapshot(s.reader.Snapshot(ctx, true), p, v, id, "")
}
func (s *Session) DeleteRecoverySnapshot(ctx context.Context, p ownership.Pool, v ownership.Volume, id, uuid string) error {
	if !lvmUUID.MatchString(uuid) {
		return errors.New("RECOVERY_SNAPSHOT_UUID_REQUIRED")
	}
	_, _, pool, e := poolFacts(s.reader.Snapshot(ctx, true), p)
	if e != nil {
		return e
	}
	if e = checkPoolDeletion(pool); e != nil {
		return e
	}
	r, e := RecoverySnapshot(s.reader.Snapshot(ctx, true), p, v, id, uuid)
	if e != nil {
		return e
	}
	if len(r.Mounts) > 0 || len(r.Consumers) > 0 {
		return errors.New("RECOVERY_SNAPSHOT_BUSY")
	}
	_, e = s.run(ctx, "删除已核实的系统卷恢复点", "lvremove", "--yes", "--select", "lv_uuid="+uuid+"&&vg_uuid="+p.VGUUID, "--devices", s.alias, "--nohints", p.VGName)
	return e
}
func (s *Session) RestoreRecoverySnapshot(ctx context.Context, p ownership.Pool, v ownership.Volume, id, uuid string) error {
	facts, e := InspectRecovery(s.reader.Snapshot(ctx, true), p, v)
	if e != nil {
		return e
	}
	if e = OfflineRecovery(facts); e != nil {
		return e
	}
	if e = checkPoolPressure(facts.Pool); e != nil {
		return e
	}
	r, e := RecoverySnapshot(s.reader.Snapshot(ctx, true), p, v, id, uuid)
	if e != nil {
		return e
	}
	if len(r.Mounts) > 0 || len(r.Consumers) > 0 {
		return errors.New("RECOVERY_SNAPSHOT_BUSY")
	}
	if _, e = s.run(ctx, "停用已离线的原系统卷映射", "lvchange", "--activate", "n", "--select", "lv_uuid="+v.UUID+"&&vg_uuid="+p.VGUUID, "--devices", s.alias, "--nohints", p.VGName); e != nil {
		return e
	}
	if _, e = RecoverySnapshot(s.reader.Snapshot(ctx, true), p, v, id, uuid); e != nil {
		return e
	}
	if _, e = s.run(ctx, "合并已确认的只读系统卷恢复点", "lvconvert", "--merge", "--yes", "--devices", s.alias, "--nohints", p.VGName+"/"+r.Name); e != nil {
		return e
	}
	_, e = s.run(ctx, "激活恢复后的原系统卷身份", "lvchange", "--activate", "y", "--select", "lv_uuid="+v.UUID+"&&vg_uuid="+p.VGUUID, "--devices", s.alias, "--nohints", p.VGName)
	return e
}

func (s *Session) ActivateRecoverySnapshot(ctx context.Context, p ownership.Pool, v ownership.Volume, id, uuid string) (inventory.Resource, error) {
	if uuid == "" {
		return inventory.Resource{}, errors.New("RECOVERY_SNAPSHOT_UUID_REQUIRED")
	}
	_, _, pool, e := poolFacts(s.reader.Snapshot(ctx, true), p)
	if e != nil {
		return inventory.Resource{}, e
	}
	if e = checkPoolDeletion(pool); e != nil {
		return inventory.Resource{}, e
	}
	if _, e = RecoverySnapshot(s.reader.Snapshot(ctx, true), p, v, id, uuid); e != nil {
		return inventory.Resource{}, e
	}
	if _, e = s.run(ctx, "激活只读恢复点供有租约的备份读取", "lvchange", "--activate", "y", "--ignoreactivationskip", "--select", "lv_uuid="+uuid+"&&vg_uuid="+p.VGUUID, "--devices", s.alias, "--nohints", p.VGName); e != nil {
		return inventory.Resource{}, e
	}
	return RecoverySnapshot(s.reader.Snapshot(ctx, true), p, v, id, uuid)
}
func (s *Session) DeactivateRecoverySnapshot(ctx context.Context, p ownership.Pool, v ownership.Volume, id, uuid string) error {
	if uuid == "" {
		return errors.New("RECOVERY_SNAPSHOT_UUID_REQUIRED")
	}
	r, e := RecoverySnapshot(s.reader.Snapshot(ctx, true), p, v, id, uuid)
	if e != nil {
		return e
	}
	if len(r.Mounts) > 0 {
		return errors.New("RECOVERY_SNAPSHOT_BUSY")
	}
	for _, c := range r.Consumers {
		if strings.HasPrefix(c.ID, "holder:") || strings.HasPrefix(c.ID, "app:") {
			return errors.New("RECOVERY_SNAPSHOT_BUSY")
		}
	}
	_, e = s.run(ctx, "租约结束后停用本恢复点映射", "lvchange", "--activate", "n", "--select", "lv_uuid="+uuid+"&&vg_uuid="+p.VGUUID, "--devices", s.alias, "--nohints", p.VGName)
	return e
}
