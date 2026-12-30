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

func TestManagementVolumeOnRAIDSurvivesBootScopedMemberRenumbering(t *testing.T) {
	bytes := "8589934592"
	volume := func(diskID, boot string) inventory.Snapshot {
		identity := func(key string) inventory.Identity { return inventory.Identity{Key: key, Reliable: true} }
		memberID := "partition:" + diskID
		return inventory.Snapshot{Resources: []inventory.Resource{
			{ID: diskID, Kind: "disk", Identity: identity("boot:" + boot), ReadState: inventory.Fresh},
			{ID: memberID, Kind: "partition", Parents: []string{diskID}, Identity: identity("disk:" + diskID + ":member-uuid"), ReadState: inventory.Fresh},
			{ID: "md:stable", Kind: "md", Parents: []string{memberID}, Identity: identity("md:array-uuid"), ReadState: inventory.Fresh},
			{ID: "partition:pv", Kind: "partition", Parents: []string{"md:stable"}, Identity: identity("md:array-uuid:pv-partuuid"), ReadState: inventory.Fresh},
			{ID: "vg:stable", Kind: "vg", Parents: []string{"partition:pv"}, Identity: identity("vg:stable"), ReadState: inventory.Fresh},
			{ID: "lv:management", Kind: "lv", Parents: []string{"vg:stable"}, Owner: "system", Identity: identity("lv:stable"), ReadState: inventory.Fresh, Details: map[string]string{"systemVolumeState": "mounted", "systemVolumePurpose": "generic", "systemOwnershipState": "verified"}},
			{ID: "fs:management", Kind: "filesystem", Parents: []string{"lv:management"}, Filesystem: "ext4", Identity: inventory.Identity{Key: "lv:stable", UUID: "fs-uuid", Reliable: true}, ReadState: inventory.Fresh, Capacity: inventory.Capacity{FilesystemBytes: &bytes}, Mounts: []string{"/mnt/volume"}},
		}}
	}
	before, err := Proof(volume("disk:old", "old-boot"), "fs:management", "/mnt/volume/lighthost", "/mnt/volume", "/", true, "lighthost-management")
	if err != nil {
		t.Fatal(err)
	}
	if err = CheckProof(volume("disk:new", "new-boot"), before, true, "lighthost-management"); err != nil {
		t.Fatalf("stable RAID, PV, VG, LV and filesystem identities were rejected: %v", err)
	}
	changed := volume("disk:new", "new-boot")
	changed.Resources[2].Identity.Key = "md:different-array"
	if err = CheckProof(changed, before, true, "lighthost-management"); err == nil {
		t.Fatal("changed RAID identity was accepted")
	}
}
