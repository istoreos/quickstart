package ext4

import (
	"context"
	"strings"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
)

func TestPinnedParentIsInsufficientWhenConfirmedChildIsReplacedOrMounted(t *testing.T) {
	for _, change := range []string{"replace", "mount"} {
		r, p := mountedFixture()
		r.s.Resources[1].Details["partitionNumber"] = "1"
		p.parts[1] = Bounds{2048, 200000}
		service := New(r, execution.New(r, t.TempDir()), p)
		preview, err := service.Preflight(context.Background(), []Draft{{Kind: "delete-unused-partition", ResourceID: "part"}}, true)
		if err != nil {
			t.Fatal(err)
		}
		parameters, err := decodeParameters(preview.Plan)
		if err != nil {
			t.Fatal(err)
		}
		op := parameters.Operations[0]
		intent := BlockIntent{Source: op.Parent, Request: ordinaryGuard(op), Fingerprint: op.ScopeFingerprint, GPTDigest: op.GPTDigest}
		originalParentRevision := r.s.Resources[0].Revision
		if change == "replace" {
			r.s.Resources[1].ID = "replacement"
			r.s.Resources[1].Identity.Key = "part:other"
			r.s.Resources[2].Parents = []string{"replacement"}
		} else {
			r.s.Resources[1].Mounts = []string{"/mnt/child"}
			r.s.Resources[2].Mounts = []string{"/mnt/child"}
		}
		if r.s.Resources[0].Revision != originalParentRevision {
			t.Fatal("counterexample changed parent facts")
		}
		if err = verifyBlockScope(r.Snapshot(context.Background(), true), intent); err == nil {
			t.Fatal("changed child escaped final scope verification", change)
		}
	}
}
func TestWholeDiskScopeRejectsNewDescendantsBeforeLabelWrite(t *testing.T) {
	r, p := fixture()
	service := New(r, execution.New(r, t.TempDir()), p)
	preview, err := service.Preflight(context.Background(), []Draft{{Kind: "prepare-ext4-disk", ResourceID: "disk", MountPoint: "/mnt/new"}}, true)
	if err != nil {
		t.Fatal(err)
	}
	parameters, err := decodeParameters(preview.Plan)
	if err != nil {
		t.Fatal(err)
	}
	op := parameters.Operations[0]
	r.s.Resources = append(r.s.Resources, inventory.Resource{ID: "external-part", Kind: "partition", Parents: []string{"disk"}, ReadState: inventory.Fresh, Identity: inventory.Identity{Key: "external", Reliable: true}, Details: map[string]string{"holdersState": "fresh"}})
	err = service.partitionCommand(context.Background(), op, "label", "", "--script", op.Parent.CurrentPath, "mklabel", "gpt")
	if err == nil || !strings.Contains(err.Error(), "OPERATION_SCOPE_CHANGED") || len(p.calls) != 0 {
		t.Fatal("new descendant accepted before whole disk write", err, p.calls)
	}
}
func TestExistingFilesystemUnknownUUIDCannotLoseItsBootAndAppReferences(t *testing.T) {
	r, p := mountedFixture()
	r.s.Resources[2].Identity.UUID = ""
	service := New(r, execution.New(r, t.TempDir()), p)
	_, err := service.Preflight(context.Background(), []Draft{{Kind: "format-ext4", ResourceID: "part", MountPoint: "/mnt/new"}}, true)
	if err == nil || !strings.Contains(err.Error(), "FILESYSTEM_IDENTITY_UNKNOWN") {
		t.Fatal(err)
	}
}
