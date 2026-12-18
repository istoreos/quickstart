package raidexec

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
)

type unexpectedReader struct{ t *testing.T }

func (r unexpectedReader) Snapshot(context.Context, bool) inventory.Snapshot {
	r.t.Error("non-block source reached inventory approval")
	return inventory.Snapshot{}
}
func TestNativeHandlesRejectRegularAndSymlinkSourcesWithoutChangingBytes(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "source")
	if err := os.WriteFile(path, []byte("sentinel remains untouched"), 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	for _, source := range []string{path, link} {
		h := &Handles{dir: dir, nonce: "test"}
		r := inventory.Resource{ID: "not-a-block", Kind: "disk", CurrentPath: source, ReadState: inventory.Fresh, Identity: inventory.Identity{Key: "claimed-source", Reliable: true}, Details: map[string]string{"majorMinor": "0:0", "logicalSectorBytes": "512"}}
		if _, err := h.Pin(context.Background(), unexpectedReader{t}, r, true); err == nil {
			t.Fatal("unsafe source pinned", source)
		}
		if len(h.items) != 0 {
			t.Fatal("failed pin retained an executable source")
		}
		raw, err := os.ReadFile(path)
		if err != nil || string(raw) != "sentinel remains untouched" {
			t.Fatal(string(raw), err)
		}
	}
}
