package writeguard

import "github.com/istoreos/quickstart/backend/modules/storage/inventory"

// FilesystemReplacement is an internal editor effect binding for a known old
// MBR data signature rediscovered at the same start in a new GPT partition.
// It permits header clearing only; the native executor pins and verifies both
// the parent GPT and this exact filesystem before the existing clear effect.
type FilesystemReplacement struct {
	DiskID  string `json:"diskId"`
	BlockID string `json:"blockId"`
	Type    string `json:"type"`
	UUID    string `json:"uuid"`
}

func filesystemReplacementScope(s inventory.Snapshot, req Request) (string, error) {
	p := req.FilesystemReplacement
	if p == nil {
		return "", nil
	}
	invalid := func() (string, error) {
		return "", deny("FILESYSTEM_REPLACEMENT_SCOPE_INVALID", p.BlockID, "仅可清除已核实、已确认替换的原数据签名")
	}
	if req.Action != "ordinary-editor-layout" || req.MBRRebuild != nil || len(req.Targets) != 1 || req.Targets[0].ID != p.BlockID || req.Targets[0].Mode != "erase" || p.UUID == "" || p.Type != "vfat" && p.Type != "ntfs" && p.Type != "exfat" {
		return invalid()
	}
	disk, ok := s.Resource(p.DiskID)
	if !ok || disk.Kind != "disk" || disk.PartitionTable != "gpt" || disk.Protected || disk.Owner == "incus" || disk.Owner == "foreign" {
		return invalid()
	}
	block, ok := s.Resource(p.BlockID)
	if !ok || block.Kind != "partition" || len(block.Parents) != 1 || block.Parents[0] != disk.ID || block.Filesystem != p.Type || block.Details["filesystemUUID"] != p.UUID || block.Owner == "foreign" {
		return invalid()
	}
	count := 0
	for _, fs := range s.Resources {
		if len(fs.Parents) == 1 && fs.Parents[0] == block.ID {
			if fs.Kind != "filesystem" || fs.Filesystem != p.Type || fs.Identity.UUID != p.UUID || !fs.Identity.Reliable || fs.CurrentPath != block.CurrentPath {
				return invalid()
			}
			count++
		}
	}
	if count != 1 {
		return invalid()
	}
	return block.ID, nil
}
