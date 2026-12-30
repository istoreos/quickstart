package hostapp

import (
	"context"
	"errors"
	"path/filepath"
	"sort"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/storage/appmount"
	"github.com/istoreos/quickstart/backend/modules/storage/appvolume"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
)

// Locations is a read-only projection, not a plan or runtime acceptance.
// Identity/owner rules come from the same proof used by Preflight and Apply.
type Locations struct {
	ReadState             string     `json:"readState"`
	TopologyRevision      string     `json:"topologyRevision"`
	CapabilityRevision    string     `json:"capabilityRevision"`
	CanManage             bool       `json:"canManage"`
	MinimumAvailableBytes uint64     `json:"minimumAvailableBytes,string"`
	Items                 []Location `json:"items"`
}
type Location struct {
	Resource   inventory.Resource `json:"resource"`
	MountPoint string             `json:"mountPoint"`
	Path       string             `json:"path"`
	Eligible   bool               `json:"eligible"`
	Reason     string             `json:"reason"`
}

func managementBinding(s inventory.Snapshot, r inventory.Resource, path, mount string) (appvolume.Binding, error) {
	if !managementVolume(s, r) {
		return appvolume.Binding{}, errors.New("LIGHTHOST_MANAGEMENT_LV_REQUIRED: 请先在 Quickstart 应用存储池创建并挂载 EXT4 管理卷")
	}
	if len(r.Mounts) != 1 || !appmount.Clean(r.Mounts[0]) {
		return appvolume.Binding{}, errors.New("LIGHTHOST_UNIQUE_MOUNT_REQUIRED: 请先在磁盘管理核实EXT4的唯一挂载位置")
	}
	if mount == "" {
		mount = r.Mounts[0]
	}
	if mount != r.Mounts[0] {
		return appvolume.Binding{}, errors.New("LIGHTHOST_MOUNT_CHANGED: 目标挂载位置已变化，请重新核对")
	}
	if path == "" {
		path = filepath.Join(mount, "lighthost")
	}
	if !appmount.Clean(path) || !appmount.Clean(mount) || !appmount.Within(path, mount) || path == mount || !strings.HasPrefix(path, "/mnt/") || !(strings.HasSuffix(path, "/lighthost") || strings.Contains(path, "/lighthost/")) || strings.Contains(mount, "'") {
		return appvolume.Binding{}, errors.New("LIGHTHOST_PATH_INVALID")
	}
	return appvolume.Proof(s, r.ID, path, mount, "/", true, "lighthost-management")
}

func managementVolume(s inventory.Snapshot, r inventory.Resource) bool {
	if len(r.Parents) != 1 {
		return false
	}
	parent, ok := s.Resource(r.Parents[0])
	return ok && parent.Kind == "lv" && parent.Owner == "system" && parent.Details["systemOwnershipState"] == "verified" && (parent.Details["systemVolumePurpose"] == "generic" || parent.Details["systemVolumePurpose"] == "lighthost-management")
}

func (s *Service) Locations(ctx context.Context, allowed bool) Locations {
	snapshot := inventory.ForRequest(inventory.WithWriteAccess(ctx, allowed), s.reader.Snapshot(ctx, false))
	result := Locations{ReadState: string(snapshot.ReadState), TopologyRevision: snapshot.TopologyRevision, CapabilityRevision: snapshot.CapabilityRevision, CanManage: allowed, MinimumAvailableBytes: MinimumAvailableBytes, Items: []Location{}}
	for _, r := range snapshot.Resources {
		if r.Kind != "filesystem" || r.Filesystem != "ext4" {
			continue
		}
		item := Location{Resource: r}
		proof, err := managementBinding(snapshot, r, "", "")
		if err == nil {
			item.MountPoint, item.Path = proof.MountPoint, proof.Path
			err = enough(r.Capacity.AvailableBytes)
		}
		if snapshot.ReadState != inventory.Fresh {
			err = errors.New("LIGHTHOST_INVENTORY_UNCONFIRMED: 库存尚未核实，保留原资源")
		}
		if err != nil {
			item.Reason = err.Error()
		} else {
			item.Eligible = true
		}
		result.Items = append(result.Items, item)
	}
	// Show qualified management LVs first, followed by reasons for other EXT4 locations.
	parentKind := func(r inventory.Resource) string {
		if len(r.Parents) != 1 {
			return ""
		}
		parent, _ := snapshot.Resource(r.Parents[0])
		return parent.Kind
	}
	sort.SliceStable(result.Items, func(i, j int) bool {
		a, b := result.Items[i], result.Items[j]
		if a.Eligible != b.Eligible {
			return a.Eligible
		}
		if (parentKind(a.Resource) == "lv") != (parentKind(b.Resource) == "lv") {
			return parentKind(a.Resource) == "lv"
		}
		return a.Resource.ID < b.Resource.ID
	})
	return result
}
