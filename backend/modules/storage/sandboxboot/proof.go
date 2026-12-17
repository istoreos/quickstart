package sandboxboot

import (
	"errors"
	"fmt"
	"reflect"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/lvm"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
)

// Proof checks source/VG/pool/LV/FS identities without granting generic writes
// to a protected root. Initial preparation and early boot use the same facts.
func Proof(s inventory.Snapshot, control ownership.SandboxRoot, registry ownership.Registry) (lvm.RecoveryFacts, writeguard.FilesystemBinding, error) {
	var empty lvm.RecoveryFacts
	var binding writeguard.FilesystemBinding
	if err := control.Validate(); err != nil {
		return empty, binding, err
	}
	foundPool, foundVolume := false, false
	for _, p := range registry.Pools {
		if p.ID == control.Pool.ID {
			foundPool = reflect.DeepEqual(p, control.Pool)
		}
	}
	for _, v := range registry.Volumes {
		if v.ID == control.Volume.ID {
			foundVolume = reflect.DeepEqual(v, control.Volume)
		}
	}
	if !foundPool || !foundVolume {
		return empty, binding, errors.New("SANDBOX_REGISTRY_CHANGED")
	}
	for _, id := range []string{"blocks", "mounts", "lvm", "system-ownership", "system-volumes"} {
		ok := false
		for _, source := range s.Sources {
			if source.ID == id {
				ok = source.ReadState == inventory.Fresh
				if !ok && source.LastError != "" {
					return empty, binding, fmt.Errorf("SANDBOX_SOURCE_UNKNOWN: %s (%s)", id, source.LastError)
				}
				break
			}
		}
		if !ok {
			return empty, binding, errors.New("SANDBOX_SOURCE_UNKNOWN: " + id)
		}
	}
	facts, err := lvm.InspectRegisteredVolume(s, control.Pool, control.Volume)
	if err != nil {
		return empty, binding, err
	}
	if err = lvm.CheckPoolWrite(facts.Pool); err != nil {
		return empty, binding, err
	}
	lv, fs := facts.Origin, facts.Filesystem
	if facts.PV.ReadOnly || facts.PV.ReadState != inventory.Fresh || lv.ReadOnly || lv.Capacity.BlockBytes == nil || *lv.Capacity.BlockBytes != control.Volume.ReservationBytes || len(lv.Parents) != 1 || lv.Parents[0] != facts.Pool.ID || !strings.Contains(","+lv.Details["lv_tags"]+",", ","+ownership.VolumeTag(control.Volume.ID)+",") {
		return empty, binding, errors.New("SANDBOX_VOLUME_CHANGED")
	}
	if fs.ID == "" || fs.ReadState != inventory.Fresh || fs.ReadOnly || !lvm.RootFilesystemIdentityKnown(s, fs, control) || fs.Filesystem != "ext4" || fs.Identity.UUID != control.Volume.FSUUID || fs.Details["ext4GeometryState"] != "fresh" || fs.CurrentPath != lv.CurrentPath || fs.Details["majorMinor"] != lv.Details["majorMinor"] || lv.Details["majorMinor"] == "" {
		return empty, binding, errors.New("SANDBOX_FILESYSTEM_CHANGED")
	}
	for _, r := range s.Resources {
		if r.Kind == "filesystem" && r.ID != fs.ID && strings.EqualFold(r.Identity.UUID, control.Volume.FSUUID) {
			// A separately registered read-only root point intentionally has the
			// original FS UUID. It is never a second writable root candidate.
			if lvm.RootPointFilesystemKnown(s, r, control) {
				continue
			}
			return empty, binding, errors.New("SANDBOX_FILESYSTEM_DUPLICATE")
		}
	}
	// This is identity observation, not write admission. A running root has
	// native mount and application-file consumers. Prepare separately requires
	// no mounts and the sole sandbox claim before it can mount the LV.
	binding = writeguard.FilesystemBinding{BlockID: lv.ID, FilesystemID: fs.ID, UUID: fs.Identity.UUID, Path: lv.CurrentPath, MajorMinor: lv.Details["majorMinor"], Bytes: *lv.Capacity.BlockBytes, BootID: lv.Details["bootID"], MountRecords: fs.Details["mountRecords"]}
	return facts, binding, nil
}
