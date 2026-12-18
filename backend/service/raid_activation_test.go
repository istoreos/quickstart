package service

import (
	"os"
	"path/filepath"
	"testing"
)

func TestArrayActivationRequiresKernelBlockArrayNotJustADeviceName(t *testing.T) {
	path := filepath.Join(t.TempDir(), "md0")
	if err := os.WriteFile(path, []byte("not an activated array"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := activeKernelArrayUUID(path); err == nil {
		t.Fatal("a named regular file counted as an activated MD")
	}
	if _, err := activeKernelArrayUUID(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Fatal("missing array counted as active")
	}
}
