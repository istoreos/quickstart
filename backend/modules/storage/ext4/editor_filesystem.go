package ext4

import (
	"context"
	"errors"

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
	if value != "ext4" && value != "btrfs" && value != "none" {
		return "", errors.New("EDITOR_FILESYSTEM_UNSUPPORTED: 当前后端尚未开放所选文件系统")
	}
	return value, nil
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
	default:
		return "", nil, errors.New("EDITOR_FILESYSTEM_UNSUPPORTED")
	}
}

func validateEditorFilesystemCommand(ctx context.Context, tool string, intent BlockIntent, args []string) error {
	if tool != "mkfs.btrfs" {
		return nil
	}
	if ctx.Value(editorExecutionKey{}) != true || intent.Request.Action != "ordinary-editor-layout" || intent.Source.Kind != "partition" || intent.GPTDigest == "" || len(intent.Request.Targets) != 1 || intent.Request.Targets[0].ID != intent.Source.ID || intent.Request.Targets[0].Mode != "erase" || !contains(intent.Request.Capabilities, "format:btrfs") {
		return errors.New("EDITOR_FORMAT_COMMAND_INVALID")
	}
	if len(args) != 5 || args[0] != "-f" || args[1] != "-K" || args[2] != "-U" || !dataFilesystemUUID("btrfs", args[3]) || args[4] != intent.Source.CurrentPath {
		return errors.New("EDITOR_FORMAT_ARGUMENT_INVALID")
	}
	return nil
}

func filesystemCapabilityReady(snapshot inventory.Snapshot, filesystem string, mounting bool) bool {
	if filesystem == "ext4" {
		return snapshot.Has("ext4") && (!mounting || snapshot.Has("ext4-mount"))
	}
	return snapshot.Has("format:"+filesystem) && (!mounting || snapshot.Has("mount:"+filesystem))
}
