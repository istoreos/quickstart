package ext4

import (
	"context"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
	"testing"
)

func TestMBRResidualCommandCannotFormatOrWriteOtherDisk(t *testing.T) {
	ctx := context.WithValue(context.Background(), editorExecutionKey{}, true)
	makeIntent := func() BlockIntent {
		return BlockIntent{Source: inventory.Resource{ID: "part", Kind: "partition", Parents: []string{"disk"}}, GPTDigest: "verified", Request: writeguard.Request{Action: "ordinary-editor-layout", FilesystemReplacement: &writeguard.FilesystemReplacement{DiskID: "disk", BlockID: "part", Type: "vfat", UUID: "1234-ABCD"}}}
	}
	if err := validateFilesystemReplacementCommand(ctx, "clear-header", makeIntent()); err != nil {
		t.Fatal(err)
	}
	for _, tool := range []string{"parted", "mkfs.ext4", "gpt-name"} {
		if err := validateFilesystemReplacementCommand(ctx, tool, makeIntent()); err == nil {
			t.Fatal("unreviewed replacement tool accepted", tool)
		}
	}
	for _, mode := range []string{"no-gpt", "mbr", "different-disk", "different-block", "whole-disk", "ordinary-action"} {
		i := makeIntent()
		switch mode {
		case "no-gpt":
			i.GPTDigest = ""
		case "mbr":
			i.MBRDigest = "wrong"
		case "different-disk":
			i.Source.Parents = []string{"other"}
		case "different-block":
			i.Source.ID = "other"
		case "whole-disk":
			i.Source.Kind = "disk"
		case "ordinary-action":
			i.Request.Action = "ordinary-ext4"
		}
		if err := validateFilesystemReplacementCommand(ctx, "clear-header", i); err == nil {
			t.Fatal("unbound residual command accepted", mode)
		}
	}
	if err := validateFilesystemReplacementCommand(context.Background(), "clear-header", makeIntent()); err == nil {
		t.Fatal("missing editor context accepted")
	}
}
