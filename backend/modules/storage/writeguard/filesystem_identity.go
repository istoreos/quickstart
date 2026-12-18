package writeguard

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
)

// FilesystemBinding identifies an existing filesystem for mount operations,
// without promoting its source to a trustworthy destructive-operation target.
// DiskSequence is the kernel disk instance, scoped to BootID, not a serial.
type FilesystemBinding struct {
	Filesystem                                       string `json:"filesystem,omitempty"`
	BlockID, FilesystemID, DiskID                    string
	UUID, Path, DiskPath, MajorMinor, DiskMajorMinor string
	DiskSequence, BootID, DiskKey, BlockKey          string
	Bytes, DiskBytes, Sector, Extent, MountRecords   string
}

func BindFilesystem(s inventory.Snapshot, id string) (FilesystemBinding, error) {
	return bindFilesystem(s, id, false)
}

// BindMBRFilesystem is only for explicitly confirmed editor unmounts. Ordinary
// EXT4 mount and formatting retain BindFilesystem's original type boundary.
func BindMBRFilesystem(s inventory.Snapshot, id string) (FilesystemBinding, error) {
	return bindFilesystem(s, id, true)
}

func bindFilesystem(s inventory.Snapshot, id string, mbr bool) (FilesystemBinding, error) {
	var b FilesystemBinding
	block, ok := s.Resource(id)
	if !ok || (block.Kind != "disk" && block.Kind != "md" && block.Kind != "partition") {
		return b, fmt.Errorf("EXT4_SOURCE_UNSUPPORTED")
	}
	if mbr && block.Kind != "partition" {
		return b, fmt.Errorf("FILESYSTEM_SOURCE_UNSUPPORTED")
	}
	disk := block
	if block.Kind == "partition" {
		if len(block.Parents) != 1 {
			return b, fmt.Errorf("FILESYSTEM_SOURCE_UNKNOWN")
		}
		disk, ok = s.Resource(block.Parents[0])
		if !ok || (disk.Kind != "disk" && disk.Kind != "md") {
			return b, fmt.Errorf("FILESYSTEM_SOURCE_UNKNOWN")
		}
	}
	for _, r := range s.Resources {
		for _, parent := range r.Parents {
			if parent == block.ID && r.Kind != "filesystem" {
				return b, fmt.Errorf("FILESYSTEM_SOURCE_UNSUPPORTED: 来源存在其他块结构")
			}
		}
	}
	var fs inventory.Resource
	count := 0
	for _, r := range s.Resources {
		if r.Kind == "filesystem" && len(r.Parents) == 1 && r.Parents[0] == block.ID {
			fs = r
			count++
		}
	}
	known := fs.Filesystem == "ext4" || mbr && (fs.Filesystem == "vfat" || fs.Filesystem == "ntfs" || fs.Filesystem == "exfat")
	if count != 1 || !known || fs.Identity.UUID == "" || fs.CurrentPath != block.CurrentPath || fs.ReadState != inventory.Fresh || block.ReadState != inventory.Fresh || disk.ReadState != inventory.Fresh {
		return b, fmt.Errorf("EXT4_IDENTITY_REQUIRED: 需要已核实的已有EXT4文件系统UUID")
	}
	for _, r := range s.Resources {
		if r.Kind == "filesystem" && r.ID != fs.ID && strings.EqualFold(r.Identity.UUID, fs.Identity.UUID) {
			return b, fmt.Errorf("FILESYSTEM_IDENTITY_AMBIGUOUS: 存在重复文件系统UUID，暂停挂卸载")
		}
	}
	if fs.Details["majorMinor"] != "" && fs.Details["majorMinor"] != block.Details["majorMinor"] {
		return b, fmt.Errorf("FILESYSTEM_SOURCE_CHANGED")
	}
	if len(fs.Mounts) > 0 && strings.Contains(fs.Details["mountRecords"], "\n") {
		return b, fmt.Errorf("MOUNT_SCOPE_UNSUPPORTED: 存在多重挂载")
	}
	if fs.Identity.Reason == "DUPLICATE_UUID" {
		return b, fmt.Errorf("FILESYSTEM_IDENTITY_AMBIGUOUS")
	}
	if block.Capacity.BlockBytes == nil || disk.Capacity.BlockBytes == nil {
		return b, fmt.Errorf("CAPACITY_UNKNOWN")
	}
	if (!disk.Identity.Reliable || !block.Identity.Reliable || !fs.Identity.Reliable) && (disk.Details["diskSequence"] == "" || disk.Details["bootID"] == "" || block.Details["majorMinor"] == "" || disk.Details["majorMinor"] == "") {
		return b, fmt.Errorf("FILESYSTEM_INSTANCE_UNKNOWN: 无硬件身份时需要当前启动与内核设备实例证明")
	}
	raw, _ := json.Marshal(block.Extent)
	b = FilesystemBinding{BlockID: block.ID, FilesystemID: fs.ID, DiskID: disk.ID, UUID: fs.Identity.UUID, Path: block.CurrentPath, DiskPath: disk.CurrentPath, MajorMinor: block.Details["majorMinor"], DiskMajorMinor: disk.Details["majorMinor"], DiskSequence: disk.Details["diskSequence"], BootID: disk.Details["bootID"], DiskKey: disk.Identity.Key, BlockKey: block.Identity.Key, Bytes: *block.Capacity.BlockBytes, DiskBytes: *disk.Capacity.BlockBytes, Sector: disk.Details["logicalSectorBytes"], Extent: string(raw), MountRecords: fs.Details["mountRecords"]}
	if mbr {
		b.Filesystem = fs.Filesystem
	}
	return b, nil
}

func filesystemBindingScope(s inventory.Snapshot, req Request) (map[string]map[string]bool, error) {
	scope := map[string]map[string]bool{}
	if len(req.MountBindings) == 0 {
		return scope, nil
	}
	if req.Action != "ordinary-ext4" {
		return nil, fmt.Errorf("FILESYSTEM_BINDING_SCOPE_INVALID")
	}
	for _, t := range req.Targets {
		expected, ok := req.MountBindings[t.ID]
		if !ok {
			continue
		}
		if t.Mode != "mount" && t.Mode != "unmount" {
			return nil, fmt.Errorf("FILESYSTEM_BINDING_SCOPE_INVALID")
		}
		var current FilesystemBinding
		var err error
		if expected.Filesystem != "" {
			if t.Mode != "unmount" || req.MBRRebuild == nil || req.MBRRebuild.DiskID != expected.DiskID || req.MBRRebuild.Partitions[t.ID].Type != expected.Filesystem || req.MBRRebuild.Partitions[t.ID].UUID != expected.UUID {
				return nil, fmt.Errorf("FILESYSTEM_BINDING_SCOPE_INVALID")
			}
			current, err = BindMBRFilesystem(s, t.ID)
		} else {
			current, err = BindFilesystem(s, t.ID)
		}
		if err != nil {
			return nil, err
		}
		if current != expected {
			return nil, fmt.Errorf("FILESYSTEM_SOURCE_CHANGED: 已确认的文件系统、设备实例或挂载记录变化")
		}
		scope[t.ID] = map[string]bool{current.BlockID: true, current.DiskID: true, current.FilesystemID: true}
	}
	if len(scope) != len(req.MountBindings) {
		return nil, fmt.Errorf("FILESYSTEM_BINDING_SCOPE_INVALID")
	}
	return scope, nil
}
