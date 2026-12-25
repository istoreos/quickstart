package appvolume

import (
	"strings"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
)

func TestDockerTargetInsideSharedFilesystem(t *testing.T) {
	bytes := "8573157376"
	disk := inventory.Resource{ID: "disk", Kind: "disk", Identity: inventory.Identity{Key: "disk", Reliable: true}, ReadState: inventory.Fresh, Details: map[string]string{}}
	fs := inventory.Resource{ID: "fs", Kind: "filesystem", Parents: []string{"disk"}, Filesystem: "ext4", Identity: inventory.Identity{Key: "fs", UUID: "test-uuid", Reliable: true}, ReadState: inventory.Fresh, Capacity: inventory.Capacity{FilesystemBytes: &bytes}, Details: map[string]string{}, Mounts: []string{"/mnt/data"}}
	for _, tc := range []struct {
		name, id, destination string
	}{
		{"root-share", "app:samba4:/mnt/data", "/mnt/data"},
		{"shared-directory", "app:samba4:/mnt/data/docker", "/mnt/data/docker"},
		{"other-application", "app:aria2:/mnt/data", "/mnt/data"},
		{"other-app-child", "app:transmission:/mnt/data/downloads", "/mnt/data/downloads"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			current := fs
			current.Consumers = []inventory.Consumer{{ID: tc.id, Destination: tc.destination}}
			_, err := Proof(inventory.Snapshot{Resources: []inventory.Resource{disk, current}}, "fs", "/mnt/data/docker", "/mnt/data", "/", true, "docker")
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestLightHostReceiverKeepsExclusiveApplicationBoundary(t *testing.T) {
	bytes := "8573157376"
	disk := inventory.Resource{ID: "disk", Kind: "disk", Identity: inventory.Identity{Key: "disk", Reliable: true}, ReadState: inventory.Fresh, Details: map[string]string{}}
	fs := inventory.Resource{ID: "fs", Kind: "filesystem", Parents: []string{"disk"}, Filesystem: "ext4", Identity: inventory.Identity{Key: "fs", UUID: "test-uuid", Reliable: true}, ReadState: inventory.Fresh, Capacity: inventory.Capacity{FilesystemBytes: &bytes}, Details: map[string]string{}, Consumers: []inventory.Consumer{{ID: "app:aria2:/mnt/data", Destination: "/mnt/data"}}}
	_, err := Proof(inventory.Snapshot{Resources: []inventory.Resource{disk, fs}}, "fs", "/mnt/data/lighthost", "/mnt/data", "/", true, "lighthost-management")
	if err == nil || !strings.Contains(err.Error(), "APP_VOLUME_TARGET_APPLICATION_BUSY") {
		t.Fatal(err)
	}
}
