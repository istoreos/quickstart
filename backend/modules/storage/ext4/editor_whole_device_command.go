package ext4

import (
	"context"
	"errors"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
)

func validateWholeDeviceReplacementCommand(ctx context.Context, tool string, intent BlockIntent, args []string) error {
	p := intent.Request.WholeDeviceReplacement
	if p == nil {
		return nil
	}
	if ctx.Value(editorExecutionKey{}) != true || intent.Request.Action != "ordinary-editor-layout" || (intent.Source.Kind != "disk" && intent.Source.Kind != "md") || inventory.MDLayoutIssue(intent.Source) != "" || intent.Source.ID != p.DiskID || tool != "parted" || intent.GPTDigest != "" || intent.MBRDigest != "" || len(args) != 4 || args[0] != "--script" || args[1] != intent.Source.CurrentPath || args[2] != "mklabel" || args[3] != "gpt" {
		return errors.New("WHOLE_DEVICE_REPLACEMENT_COMMAND_INVALID")
	}
	return nil
}
