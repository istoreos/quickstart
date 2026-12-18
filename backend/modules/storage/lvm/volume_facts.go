package lvm

import (
	"errors"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
)

// InspectRegisteredVolume is read-only identity proof, not write admission.
// A root owner can inspect a protected volume without granting format/grow or
// snapshot permission. Each operation retains its existing native protection.
// Filesystem is zero when the registered LV has no observed filesystem.
func InspectRegisteredVolume(s inventory.Snapshot, p ownership.Pool, v ownership.Volume) (RecoveryFacts, error) {
	var facts RecoveryFacts
	if err := validVolume(p, v); err != nil {
		return facts, err
	}
	if v.UUID == "" {
		return facts, errors.New("LVM_VOLUME_UUID_REQUIRED")
	}
	pv, _, pool, err := poolFacts(s, p)
	if err != nil {
		return facts, err
	}
	lv, ok := s.Resource("lv:" + v.UUID)
	if !ok || lv.Kind != "lv" || lv.Owner != "system" || lv.ReadState != inventory.Fresh || !lv.Identity.Reliable || lv.Identity.UUID != v.UUID || lv.Name != v.Name || lv.Details["vgUUID"] != p.VGUUID || lv.Details["pool_lv"] != p.PoolName || lv.Details["origin"] != "" || lv.Details["segtype"] != "thin" || lv.Details["systemOwnershipState"] != "verified" || !hasTag(lv.Details["lv_tags"], p.Tag) {
		return facts, errors.New("LVM_REGISTERED_VOLUME_PROOF_CHANGED")
	}
	filesystems := []inventory.Resource{}
	for _, r := range s.Resources {
		if r.Kind == "filesystem" && len(r.Parents) == 1 && r.Parents[0] == lv.ID {
			filesystems = append(filesystems, r)
		}
	}
	if len(filesystems) > 1 {
		return facts, errors.New("LVM_VOLUME_FILESYSTEM_AMBIGUOUS")
	}
	facts = RecoveryFacts{PV: pv, Origin: lv, Pool: pool}
	if len(filesystems) == 1 {
		facts.Filesystem = filesystems[0]
	}
	return facts, nil
}
