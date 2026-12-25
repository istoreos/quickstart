package ext4

import (
	"context"
	"errors"
)

func validateFilesystemReplacementCommand(ctx context.Context, tool string, intent BlockIntent) error {
	p := intent.Request.FilesystemReplacement
	if p == nil {
		return nil
	}
	if ctx.Value(editorExecutionKey{}) != true || tool != "clear-header" || intent.GPTDigest == "" || intent.MBRDigest != "" || intent.Request.Action != "ordinary-editor-layout" || intent.Source.Kind != "partition" || intent.Source.ID != p.BlockID || len(intent.Source.Parents) != 1 || intent.Source.Parents[0] != p.DiskID {
		return errors.New("FILESYSTEM_REPLACEMENT_COMMAND_INVALID")
	}
	return nil
}
