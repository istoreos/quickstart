// Package appvolume binds application storage to stable filesystem and ancestry facts.
package appvolume

import (
	"errors"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/storage/appmount"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/lvm"
)

func Proof(s inventory.Snapshot, id, path, mountPoint, mountRoot string, target bool, purpose string) (Binding, error) {
	b := Binding{ResourceID: id, Path: path, MountPoint: mountPoint, MountRoot: mountRoot, Ancestry: []string{}}
	if purpose != "docker" && purpose != "lighthost-management" {
		return b, errors.New("APP_VOLUME_PURPOSE_INVALID")
	}
	r, ok := s.Resource(id)
	if !ok || r.Kind != "filesystem" || r.Filesystem != "ext4" || r.ReadState != inventory.Fresh || target && !r.Identity.Reliable || r.Identity.UUID == "" || len(r.Parents) != 1 || r.Capacity.FilesystemBytes == nil {
		return b, errors.New("APP_VOLUME_EXT4_IDENTITY_REQUIRED: 需要已核实UUID和容量的EXT4文件系统")
	}
	for _, other := range s.Resources {
		if other.Kind == "filesystem" && other.ID != id && strings.EqualFold(other.Identity.UUID, r.Identity.UUID) {
			return b, errors.New("APP_VOLUME_DUPLICATE_UUID")
		}
	}
	b.Identity, b.UUID, b.FilesystemBytes = r.Identity.Key, r.Identity.UUID, *r.Capacity.FilesystemBytes
	seen := map[string]bool{}
	var visit func(string) error
	visit = func(id string) error {
		if seen[id] {
			return nil
		}
		seen[id] = true
		if len(seen) > 64 {
			return errors.New("APP_VOLUME_TOPOLOGY_TOO_LARGE")
		}
		a, ok := s.Resource(id)
		if a.Details["recoveryFreezeState"] != "" {
			return errors.New("APP_VOLUME_FREEZE_UNCONFIRMED: 应用存储冻结或解冻结果未确认，等待所属模块核对")
		}
		if !ok || a.ReadState != inventory.Fresh || a.Identity.Key == "" {
			return errors.New("APP_VOLUME_SOURCE_UNKNOWN")
		}
		protectedScope := a.Protected && (id == r.ID || id == r.Parents[0])
		if target {
			if protectedScope {
				return errors.New("APP_VOLUME_SYSTEM_PROTECTED: 目标仍由宿主系统使用")
			}
			if a.ReadOnly {
				return errors.New("APP_VOLUME_TARGET_READ_ONLY: 目标或其来源为只读")
			}
			if a.Owner == "incus" {
				return errors.New("APP_VOLUME_TARGET_INCUS: 此存储由LightHost/Incus管理")
			}
			if !a.Identity.Reliable {
				return errors.New("APP_VOLUME_TARGET_IDENTITY_UNKNOWN: 目标来源的稳定身份尚未核实")
			}
		}
		if target && a.Kind == "thin-pool" {
			if err := lvm.CheckPoolWrite(a); err != nil {
				return err
			}
		}
		b.Ancestry = append(b.Ancestry, a.ID+"|"+a.Identity.Key)
		for _, parent := range a.Parents {
			if err := visit(parent); err != nil {
				return err
			}
		}
		return nil
	}
	if err := visit(id); err != nil {
		return b, err
	}
	sort.Strings(b.Ancestry)
	parent, _ := s.Resource(r.Parents[0])
	if target {
		if parent.Kind == "lv" {
			state := parent.Details["systemVolumeState"]
			legacy := parent.Details["systemVolumePurpose"] == purpose && (state == "unattached" || state == "application-referenced")
			// Purpose describes the generic volume, while the consumer owns its
			// own persisted binding. Formatted is needed for a known UUID's
			// startup mount; initial application admission separately requires a mount.
			generic := parent.Details["systemVolumePurpose"] == "generic" && (state == "formatted" || state == "mounted" || state == "application-referenced")
			if parent.Owner != "system" || parent.Details["systemOwnershipState"] != "verified" || !legacy && !generic {
				return b, errors.New("APP_VOLUME_SYSTEM_VOLUME_PURPOSE_REQUIRED")
			}
		} else if parent.Kind != "disk" && parent.Kind != "partition" {
			return b, errors.New("APP_VOLUME_TARGET_KIND_UNSUPPORTED")
		}
		// A consumer references a filesystem, not exclusive ownership of every
		// directory on it. Docker qualifies the exact data-root separately:
		// empty, existing Docker data, or a retained-backup replacement. Only
		// LightHost still needs an application-exclusive receiver here.
		if purpose == "lighthost-management" {
			for _, a := range []inventory.Resource{r, parent} {
				for _, c := range a.Consumers {
					if !strings.HasPrefix(c.ID, "app:") || strings.HasPrefix(c.ID, "app:"+Application(purpose)+":") {
						continue
					}
					if purpose == "lighthost-management" && parent.Kind != "lv" && appmount.Clean(c.Destination) && !appmount.Within(path, c.Destination) && !appmount.Within(c.Destination, path) {
						continue
					}
					return b, errors.New("APP_VOLUME_TARGET_APPLICATION_BUSY")
				}
			}
		}
	}
	if !ValidBinding(b) {
		return b, errors.New("APP_VOLUME_PATH_INVALID")
	}
	return b, nil
}
func CheckProof(s inventory.Snapshot, b Binding, target bool, purpose string) error {
	actual, err := Proof(s, b.ResourceID, b.Path, b.MountPoint, b.MountRoot, target, purpose)
	if err != nil {
		return err
	}
	actual.Inode = b.Inode
	oldSize, e1 := strconv.ParseUint(b.FilesystemBytes, 10, 64)
	newSize, e2 := strconv.ParseUint(actual.FilesystemBytes, 10, 64)
	if e1 != nil || e2 != nil || oldSize == 0 || newSize < oldSize {
		return errors.New("APP_VOLUME_FILESYSTEM_SHRANK")
	}
	// A completed expansion does not change the UUID or directory binding and
	// must not prevent the already attached application from starting.
	actual.FilesystemBytes = b.FilesystemBytes
	// RAID member device numbers and boot-scoped disk identities can change
	// after reboot or replacement. The stable array, PV partition, VG, LV and
	// filesystem identities still pin the application's actual data source.
	// Keep direct-disk bindings strict: they have no array identity to anchor
	// this exception.
	if raidBackedVolume(b.Ancestry) && raidBackedVolume(actual.Ancestry) {
		b.Ancestry = withoutRAIDMembers(b.Ancestry)
		actual.Ancestry = withoutRAIDMembers(actual.Ancestry)
	}
	if !reflect.DeepEqual(actual, b) {
		return errors.New("APP_VOLUME_IDENTITY_CHANGED")
	}
	return nil
}

func raidBackedVolume(ancestry []string) bool {
	md, pv, vg := false, false, false
	for _, item := range ancestry {
		md = md || strings.HasPrefix(item, "md:") && strings.Contains(item, "|md:")
		pv = pv || strings.HasPrefix(item, "partition:") && strings.Contains(item, "|md:")
		vg = vg || strings.HasPrefix(item, "vg:") && strings.Contains(item, "|vg:")
	}
	return md && pv && vg
}

func withoutRAIDMembers(ancestry []string) []string {
	stable := make([]string, 0, len(ancestry))
	for _, item := range ancestry {
		if strings.HasPrefix(item, "disk:") && strings.Contains(item, "|boot:") || strings.HasPrefix(item, "partition:") && strings.Contains(item, "|disk:") {
			continue
		}
		stable = append(stable, item)
	}
	return stable
}

// Docker data and LightHost management files have distinct registered purposes.
func Application(purpose string) string {
	if purpose == "docker" {
		return "dockerd"
	}
	return "lighthost"
}
func ValidBinding(b Binding) bool {
	return b.ResourceID != "" && b.Identity != "" && b.UUID != "" && len(b.Ancestry) > 0 && len(b.Ancestry) <= 64 && appmount.Clean(b.Path) && appmount.Clean(b.MountPoint) && appmount.Within(b.Path, b.MountPoint) && filepath.IsAbs(b.MountRoot)
}
