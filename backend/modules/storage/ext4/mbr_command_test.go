package ext4

import (
	"context"
	"strings"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
)

func TestMBRCommandAuthorizationCannotFormatOrSkipRemainingSlots(t *testing.T) {
	ctx := context.WithValue(context.Background(), editorExecutionKey{}, true)
	digest := strings.Repeat("a", 64)
	makeIntent := func() BlockIntent {
		return BlockIntent{Source: inventory.Resource{ID: "disk", Kind: "disk", CurrentPath: "/dev/testdisk"}, MBRDigest: digest, Request: writeguard.Request{Action: "ordinary-editor-layout", Targets: []writeguard.Target{{ID: "part", Mode: "erase"}}, MBRRebuild: &writeguard.MBRRebuild{DiskID: "disk", Digest: digest, Partitions: map[string]writeguard.MBRFilesystem{"part": {Number: 2, Type: "vfat", UUID: "data"}}}}}
	}
	args := []string{"--script", "/dev/testdisk", "rm", "2"}
	if err := validateMBRCommand(ctx, "parted", makeIntent(), args); err != nil {
		t.Fatal(err)
	}
	for name, mutate := range map[string]func(*BlockIntent){
		"no-proof":         func(i *BlockIntent) { i.Request.MBRRebuild = nil },
		"no-digest":        func(i *BlockIntent) { i.MBRDigest = "" },
		"changed-digest":   func(i *BlockIntent) { i.MBRDigest = strings.Repeat("b", 64) },
		"gpt-too":          func(i *BlockIntent) { i.GPTDigest = digest },
		"not-editor":       func(i *BlockIntent) { i.Request.Action = "ordinary-ext4" },
		"partition-source": func(i *BlockIntent) { i.Source.Kind = "partition" },
		"other-disk":       func(i *BlockIntent) { i.Source.ID = "different" },
		"other-target":     func(i *BlockIntent) { i.Request.Targets[0].ID = "different" },
		"no-erase":         func(i *BlockIntent) { i.Request.Targets[0].Mode = "unmount" },
	} {
		t.Run(name, func(t *testing.T) {
			i := makeIntent()
			mutate(&i)
			if err := validateMBRCommand(ctx, "parted", i, args); err == nil {
				t.Fatal("unbound command accepted")
			}
		})
	}
	for _, cmd := range [][]string{{"--script", "/dev/testdisk", "rm", "1"}, {"--script", "/dev/other", "rm", "2"}, {"--script", "/dev/testdisk", "mklabel", "gpt"}, {"--script", "/dev/testdisk", "mkpart", "primary"}} {
		if err := validateMBRCommand(ctx, "parted", makeIntent(), cmd); err == nil {
			t.Fatal("unexpected command accepted", cmd)
		}
	}
	if err := validateMBRCommand(context.Background(), "parted", makeIntent(), args); err == nil {
		t.Fatal("missing actual editor lease context accepted")
	}
	if err := validateMBRCommand(ctx, "mkfs.ext4", makeIntent(), args); err == nil {
		t.Fatal("MBR proof authorized a formatter")
	}
	i := makeIntent()
	i.Request.MBRRebuild.Partitions = nil
	i.Request.Targets[0].ID = "disk"
	if err := validateMBRCommand(ctx, "parted", i, []string{"--script", "/dev/testdisk", "mklabel", "gpt"}); err != nil {
		t.Fatal("empty verified MBR could not initialize GPT", err)
	}
}
