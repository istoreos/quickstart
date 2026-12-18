package ext4

import (
	"context"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
	"testing"
)

func TestMBRResidualCannotClearUnknownUUIDTypeStartOrOrdinaryGPT(t *testing.T) {
	for _, mode := range []string{"unknown-uuid", "unknown-type", "different-start", "ordinary-gpt"} {
		t.Run(mode, func(t *testing.T) {
			r, p, _, _, _ := mbrLayoutFixture(t, "vfat")
			old, _ := p.MBR(context.Background(), r.s.Resources[0])
			block := r.s.Resources[1]
			op := EditorOperation{Kind: "create", Bounds: old.Partitions[0].Bounds, OldUUIDs: []string{r.s.Resources[2].Identity.UUID}}
			w := &editorRun{p: EditorParameters{BeforeMBR: &old}}
			if !w.knownMBRResidual(r.s, op, block) {
				t.Fatal("known fixture was not recognized")
			}
			switch mode {
			case "unknown-uuid":
				r.s.Resources[2].Identity.UUID = "different"
			case "unknown-type":
				block.Filesystem = "crypto_LUKS"
				r.s.Resources[2].Filesystem = "crypto_LUKS"
			case "different-start":
				op.Bounds.Start++
			case "ordinary-gpt":
				w.p.BeforeMBR = nil
			}
			if w.knownMBRResidual(r.s, op, block) {
				t.Fatal("unreviewed residual permitted")
			}
		})
	}
}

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
