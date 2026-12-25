package writeguard

import "github.com/istoreos/quickstart/backend/modules/storage/inventory"

// WholeDeviceReplacement authorizes exactly one reviewed migration from a
// legacy filesystem written directly to a disk into a partition table. It is
// not a general whole-disk erase permission.
type WholeDeviceReplacement struct {
	DiskID string `json:"diskId"`
	Type   string `json:"type"`
	UUID   string `json:"uuid"`
}

func wholeDeviceReplacementScope(s inventory.Snapshot, req Request) (string, error) {
	p := req.WholeDeviceReplacement
	if p == nil {
		return "", nil
	}
	invalid := func() (string, error) {
		return "", deny("WHOLE_DEVICE_REPLACEMENT_SCOPE_INVALID", p.DiskID, "仅可迁移已核实且已卸载的旧版整盘文件系统")
	}
	if req.Action != "ordinary-editor-ready" && req.Action != "ordinary-editor-layout" || len(req.Targets) != 1 || req.Targets[0].ID != p.DiskID || req.Targets[0].Mode != "unmount" && req.Targets[0].Mode != "erase" || p.Type != "ext4" || p.UUID == "" {
		return invalid()
	}
	disk, ok := s.Resource(p.DiskID)
	if !ok || (disk.Kind != "disk" && disk.Kind != "md") || inventory.MDLayoutIssue(disk) != "" || disk.PartitionTable != "" || disk.Filesystem != p.Type || disk.Details["filesystemUUID"] != p.UUID || disk.Protected || disk.ReadOnly || disk.Owner == "incus" || disk.Owner == "foreign" || len(disk.Mounts) != 0 && req.Targets[0].Mode == "erase" {
		return invalid()
	}
	count := 0
	for _, child := range s.Resources {
		if len(child.Parents) != 1 || child.Parents[0] != disk.ID {
			continue
		}
		if child.Kind != "filesystem" || child.Filesystem != p.Type || child.Identity.UUID != p.UUID || !child.Identity.Reliable || child.CurrentPath != disk.CurrentPath || len(child.Mounts) != 0 && req.Targets[0].Mode == "erase" {
			return invalid()
		}
		count++
	}
	if count != 1 {
		return invalid()
	}
	return disk.ID, nil
}
