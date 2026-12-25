package ext4

import (
	"context"
	"errors"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
)

func validateEditorClearCommand(ctx context.Context, tool string, intent BlockIntent, args []string) error {
	if tool != "clear-btrfs" {
		return nil
	}
	if ctx.Value(editorExecutionKey{}) != true || intent.Request.Action != "ordinary-editor-layout" || intent.GPTDigest == "" || intent.MBRDigest != "" || intent.Source.Kind != "partition" || intent.Source.Filesystem != "btrfs" || !dataFilesystemUUID("btrfs", intent.ClearFilesystemUUID) || len(intent.Request.Targets) != 1 || intent.Request.Targets[0].ID != intent.Source.ID || intent.Request.Targets[0].Mode != "erase" || len(args) != 0 {
		return errors.New("EDITOR_CLEAR_COMMAND_INVALID")
	}
	return nil
}

type editorFilesystemMounter interface {
	MountEditorFilesystem(context.Context, inventory.Resource, string, string) error
}

func editorFilesystem(value string) (string, error) {
	if value == "" {
		return "ext4", nil
	}
	if value != "ext4" && value != "btrfs" && value != "exfat" && value != "ntfs" && value != "none" {
		return "", errors.New("EDITOR_FILESYSTEM_UNSUPPORTED: 当前后端尚未开放所选文件系统")
	}
	return value, nil
}

func newEditorFilesystemUUID(filesystem string) (string, error) {
	uuid, err := newUUID()
	if err != nil {
		return "", err
	}
	serial := strings.ToUpper(strings.ReplaceAll(uuid, "-", ""))
	switch filesystem {
	case "exfat":
		return serial[:4] + "-" + serial[4:8], nil
	case "ntfs":
		return serial[:16], nil
	default:
		return uuid, nil
	}
}

func editorFilesystemUUIDInUse(snapshot inventory.Snapshot, planned []EditorOperation, uuid string) bool {
	for _, resource := range snapshot.Resources {
		if strings.EqualFold(resource.Identity.UUID, uuid) || strings.EqualFold(resource.Details["filesystemUUID"], uuid) {
			return true
		}
	}
	for _, fact := range snapshot.UsageFacts {
		if strings.EqualFold(fact.UUID, uuid) {
			return true
		}
	}
	for _, operation := range planned {
		if strings.EqualFold(operation.FSUUID, uuid) {
			return true
		}
	}
	return false
}

func validateEditorFilesystemSize(filesystem string, bytes uint64) error {
	if filesystem == "btrfs" && bytes < 120*1024*1024 {
		return errors.New("BTRFS_SIZE_UNSUPPORTED: Btrfs 分区至少需要120 MiB")
	}
	return nil
}

func editorFormatCommand(op EditorOperation, path string) (string, []string, error) {
	switch op.Filesystem {
	case "btrfs":
		return "mkfs.btrfs", []string{"-f", "-K", "-U", op.FSUUID, path}, nil
	case "exfat":
		if !dataFilesystemUUID("exfat", op.FSUUID) {
			return "", nil, errors.New("EDITOR_FILESYSTEM_UUID_INVALID")
		}
		return "mkfs.exfat", []string{"-F", "-i", "0x" + strings.ReplaceAll(op.FSUUID, "-", ""), path}, nil
	case "ntfs":
		if !dataFilesystemUUID("ntfs", op.FSUUID) {
			return "", nil, errors.New("EDITOR_FILESYSTEM_UUID_INVALID")
		}
		return "format-ntfs", []string{op.FSUUID, path}, nil
	default:
		return "", nil, errors.New("EDITOR_FILESYSTEM_UNSUPPORTED")
	}
}

func validateEditorFilesystemCommand(ctx context.Context, tool string, intent BlockIntent, args []string) error {
	if tool != "mkfs.btrfs" && tool != "mkfs.exfat" && tool != "format-ntfs" {
		return nil
	}
	filesystem := map[string]string{"mkfs.btrfs": "btrfs", "mkfs.exfat": "exfat", "format-ntfs": "ntfs"}[tool]
	if ctx.Value(editorExecutionKey{}) != true || intent.Request.Action != "ordinary-editor-layout" || intent.Source.Kind != "partition" || intent.GPTDigest == "" || len(intent.Request.Targets) != 1 || intent.Request.Targets[0].ID != intent.Source.ID || intent.Request.Targets[0].Mode != "erase" || !contains(intent.Request.Capabilities, "format:"+filesystem) {
		return errors.New("EDITOR_FORMAT_COMMAND_INVALID")
	}
	if (filesystem == "exfat" || filesystem == "ntfs") && !contains(intent.Request.Capabilities, "editor-format:"+filesystem) {
		return errors.New("EDITOR_FORMAT_COMPONENT_UNAVAILABLE")
	}
	valid := tool == "mkfs.btrfs" && len(args) == 5 && args[0] == "-f" && args[1] == "-K" && args[2] == "-U" && dataFilesystemUUID("btrfs", args[3]) && args[4] == intent.Source.CurrentPath || tool == "mkfs.exfat" && len(args) == 4 && args[0] == "-F" && args[1] == "-i" && len(args[2]) == 10 && strings.HasPrefix(args[2], "0x") && dataFilesystemUUID("exfat", args[2][2:6]+"-"+args[2][6:]) && args[3] == intent.Source.CurrentPath || tool == "format-ntfs" && len(args) == 2 && dataFilesystemUUID("ntfs", args[0]) && args[1] == intent.Source.CurrentPath
	if !valid {
		return errors.New("EDITOR_FORMAT_ARGUMENT_INVALID")
	}
	return nil
}

func filesystemCapabilityReady(snapshot inventory.Snapshot, filesystem string, mounting bool) bool {
	if filesystem == "ext4" {
		return snapshot.Has("ext4") && (!mounting || snapshot.Has("ext4-mount"))
	}
	if (filesystem == "exfat" || filesystem == "ntfs") && !snapshot.Has("editor-format:"+filesystem) {
		return false
	}
	return snapshot.Has("format:"+filesystem) && (!mounting || snapshot.Has("mount:"+filesystem))
}
