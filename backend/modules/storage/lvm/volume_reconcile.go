package lvm

import (
	"errors"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
)

// Recover only the narrow gap after lvcreate but before its UUID was saved.
// A durable per-volume nonce tag, exact pool/source facts, size and blank unused
// LV must all agree. A matching name or pool tag alone never adopts a volume.
func pendingVolume(s inventory.Snapshot, registry ownership.Registry, v ownership.Volume, target inventory.Resource) (ownership.Volume, error) {
	var pool ownership.Pool
	for _, p := range registry.Pools {
		if p.ID == v.PoolID {
			pool = p
		}
	}
	if v.Purpose != "generic" || v.State != "preparing" || v.UUID != "" || pool.ID == "" {
		return v, errors.New("LVM_PENDING_INTENT_REQUIRED")
	}
	if _, _, _, err := poolFacts(s, pool); err != nil {
		return v, err
	}
	if target.Kind != "lv" || target.ReadState != inventory.Fresh || !target.Identity.Reliable || target.Identity.UUID == "" || target.Owner != "system" || target.Protected || target.ReadOnly || target.Name != v.Name || target.Details["vgUUID"] != pool.VGUUID || target.Details["pool_lv"] != pool.PoolName || target.Details["segtype"] != "thin" || target.Details["origin"] != "" || !hasTag(target.Details["lv_tags"], pool.Tag) || !hasTag(target.Details["lv_tags"], ownership.VolumeTag(v.ID)) || target.Capacity.BlockBytes == nil || *target.Capacity.BlockBytes != v.ReservationBytes || target.Filesystem != "" || len(target.Mounts) > 0 || len(target.Consumers) > 0 {
		return v, errors.New("LVM_PENDING_VOLUME_PROOF_CHANGED")
	}
	for _, r := range s.Resources {
		if r.Kind == "filesystem" && len(r.Parents) == 1 && r.Parents[0] == target.ID {
			return v, errors.New("LVM_PENDING_VOLUME_SIGNATURE_CHANGED")
		}
		if r.Kind == "lv" && r.ID != target.ID && r.Details["vgUUID"] == pool.VGUUID && (r.Name == v.Name || hasTag(r.Details["lv_tags"], ownership.VolumeTag(v.ID))) {
			return v, errors.New("LVM_PENDING_VOLUME_AMBIGUOUS")
		}
	}
	v.UUID = target.Identity.UUID
	return v, nil
}

func registryWithVolume(registry ownership.Registry, v ownership.Volume) ownership.Registry {
	registry.Volumes = append([]ownership.Volume{}, registry.Volumes...)
	for i := range registry.Volumes {
		if registry.Volumes[i].ID == v.ID {
			registry.Volumes[i] = v
		}
	}
	return registry
}
