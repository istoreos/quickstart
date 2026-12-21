package dockerapp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestVerifyStorageDirectoriesRejectsExternalLinkAndMissingContainerd(t *testing.T) {
	root := t.TempDir()
	f, err := os.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err = verifyStorageDirectories(f, "overlayfs"); err == nil || !strings.Contains(err.Error(), "DOCKER_STORE_LOCATION_UNVERIFIED") {
		t.Fatalf("missing containerd root accepted: %v", err)
	}
	for _, name := range []string{"containerd/daemon/io.containerd.snapshotter.v1.overlayfs", "volumes", "containers", "buildkit"} {
		if err = os.MkdirAll(filepath.Join(root, name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err = verifyStorageDirectories(f, "overlayfs"); err != nil {
		t.Fatalf("single filesystem rejected: %v", err)
	}
	if err = os.Remove(filepath.Join(root, "buildkit")); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink("/tmp", filepath.Join(root, "buildkit")); err != nil {
		t.Fatal(err)
	}
	if err = verifyStorageDirectories(f, "overlayfs"); err == nil || !strings.Contains(err.Error(), "DOCKER_STORE_LOCATION_UNVERIFIED") {
		t.Fatalf("external buildkit link accepted: %v", err)
	}
}
