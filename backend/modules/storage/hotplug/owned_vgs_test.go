package hotplug

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadOwnedVGListDistinguishesMissingEmptyAndMalformed(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "quickstart-vg-list-read-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	path := filepath.Join(dir, "owned.list")
	if got, err := ReadOwnedVGList(path); err != nil || got != nil {
		t.Fatalf("missing list: %q, %v", got, err)
	}
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if got, err := ReadOwnedVGList(path); err != nil || got == nil || len(got) != 0 {
		t.Fatalf("explicit empty list: %q, %v", got, err)
	}
	vg := strings.Repeat("a", 32)
	if err := os.WriteFile(path, []byte(vg+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if got, err := ReadOwnedVGList(path); err != nil || len(got) != 1 || got[0] != vg {
		t.Fatalf("valid list: %q, %v", got, err)
	}
	if err := os.WriteFile(path, []byte("invalid\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadOwnedVGList(path); err == nil {
		t.Fatal("malformed list accepted")
	}
}
