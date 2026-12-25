package ext4

import (
	"context"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
)

func TestEditorExchangeFormatCommandsAreBoundToApprovedPartition(t *testing.T) {
	for _, sample := range []struct{ filesystem, uuid, tool string }{
		{"exfat", "ABCD-1234", "mkfs.exfat"},
		{"ntfs", "1234567890ABCDEF", "format-ntfs"},
	} {
		t.Run(sample.filesystem, func(t *testing.T) {
			const path = "/dev/test-partition"
			tool, args, err := editorFormatCommand(EditorOperation{Filesystem: sample.filesystem, FSUUID: sample.uuid}, path)
			if err != nil || tool != sample.tool {
				t.Fatalf("format command unavailable: %s %v", tool, err)
			}
			intent := BlockIntent{
				Source:    inventory.Resource{ID: "part", Kind: "partition", CurrentPath: path},
				GPTDigest: "verified-gpt",
				Request:   writeguard.Request{Action: "ordinary-editor-layout", Targets: []writeguard.Target{{ID: "part", Mode: "erase"}}, Capabilities: []string{"format:" + sample.filesystem, "editor-format:" + sample.filesystem}},
			}
			ctx := context.WithValue(context.Background(), editorExecutionKey{}, true)
			if err = validateEditorFilesystemCommand(ctx, tool, intent, args); err != nil {
				t.Fatal(err)
			}
			bad := append([]string(nil), args...)
			bad[len(bad)-1] = "/dev/other"
			if validateEditorFilesystemCommand(ctx, tool, intent, bad) == nil {
				t.Fatal("different partition path was accepted")
			}
			intent.Request.Capabilities = []string{"format:" + sample.filesystem}
			if validateEditorFilesystemCommand(ctx, tool, intent, args) == nil {
				t.Fatal("missing editor capability was accepted")
			}
		})
	}
}

func TestEditorExchangeUUIDChecksExistingAndPlannedReferences(t *testing.T) {
	snapshot := inventory.Snapshot{
		Resources:  []inventory.Resource{{Identity: inventory.Identity{UUID: "ABCD-1234"}}},
		UsageFacts: []inventory.UsageFact{{Kind: "fstab", UUID: "1234567890abcdef"}},
	}
	planned := []EditorOperation{{FSUUID: "FEDC-BA98"}}
	for _, uuid := range []string{"abcd-1234", "1234567890ABCDEF", "fedc-ba98"} {
		if !editorFilesystemUUIDInUse(snapshot, planned, uuid) {
			t.Fatalf("duplicate UUID was not detected: %s", uuid)
		}
	}
	if editorFilesystemUUIDInUse(snapshot, planned, "0000-1111") {
		t.Fatal("unrelated UUID was rejected")
	}
}
