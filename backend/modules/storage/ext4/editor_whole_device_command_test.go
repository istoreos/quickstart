package ext4

import (
	"context"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
)

func TestWholeDeviceReplacementProofOnlyAuthorizesExactGPTInitialization(t *testing.T) {
	ctx := context.WithValue(context.Background(), editorExecutionKey{}, true)
	makeIntent := func() BlockIntent {
		proof := &writeguard.WholeDeviceReplacement{DiskID: "disk", Type: "ext4", UUID: "legacy-uuid"}
		return BlockIntent{Source: inventory.Resource{ID: "disk", Kind: "disk", CurrentPath: "/dev/testdisk"}, Request: writeguard.Request{Action: "ordinary-editor-layout", Targets: []writeguard.Target{{ID: "disk", Mode: "erase"}}, WholeDeviceReplacement: proof}}
	}
	command := []string{"--script", "/dev/testdisk", "mklabel", "gpt"}
	if err := validateWholeDeviceReplacementCommand(ctx, "parted", makeIntent(), command); err != nil {
		t.Fatal(err)
	}
	for name, mutate := range map[string]func(*BlockIntent){
		"wrong-action": func(i *BlockIntent) { i.Request.Action = "ordinary-ext4" },
		"wrong-target": func(i *BlockIntent) { i.Source.ID = "other" },
		"partition":    func(i *BlockIntent) { i.Source.Kind = "partition" },
		"gpt-digest":   func(i *BlockIntent) { i.GPTDigest = "digest" },
		"mbr-digest":   func(i *BlockIntent) { i.MBRDigest = "digest" },
	} {
		t.Run(name, func(t *testing.T) {
			intent := makeIntent()
			mutate(&intent)
			if err := validateWholeDeviceReplacementCommand(ctx, "parted", intent, command); err == nil {
				t.Fatal("unbound whole-device command accepted")
			}
		})
	}
	for _, invalid := range []struct {
		tool string
		args []string
	}{{"mkfs.ext4", command}, {"parted", []string{"--script", "/dev/testdisk", "mkpart", "primary"}}, {"parted", []string{"--script", "/dev/other", "mklabel", "gpt"}}} {
		if err := validateWholeDeviceReplacementCommand(ctx, invalid.tool, makeIntent(), invalid.args); err == nil {
			t.Fatal("replacement proof authorized another command", invalid)
		}
	}
	if err := validateWholeDeviceReplacementCommand(context.Background(), "parted", makeIntent(), command); err == nil {
		t.Fatal("missing editor lease context accepted")
	}
}
