package dockerapp

import (
	"context"
	"strings"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
)

func genericFixture(r *testReader) {
	for i := range r.s.Resources {
		if r.s.Resources[i].ID == "new" {
			r.s.Resources[i].Kind = "lv"
			r.s.Resources[i].Owner = "system"
			r.s.Resources[i].Parents = []string{"generic-pool"}
			r.s.Resources[i].Details = map[string]string{"systemOwnershipState": "verified", "systemVolumePurpose": "generic", "systemVolumeState": "mounted", "segtype": "thin"}
		}
	}
	r.s.Resources = append(r.s.Resources,
		inventory.Resource{ID: "generic-disk", Kind: "disk", ReadState: inventory.Fresh, Identity: inventory.Identity{Key: "serial:generic", Reliable: true}, Details: map[string]string{}},
		inventory.Resource{ID: "generic-vg", Kind: "vg", Owner: "system", ReadState: inventory.Fresh, Parents: []string{"generic-disk"}, Identity: inventory.Identity{Key: "vg:generic", Reliable: true}, Details: map[string]string{}},
		inventory.Resource{ID: "generic-pool", Kind: "thin-pool", Owner: "system", ReadState: inventory.Fresh, Parents: []string{"generic-vg"}, Identity: inventory.Identity{Key: "pool:generic", Reliable: true}, Capacity: inventory.Capacity{BlockBytes: textPointer("2147483648")}, Details: map[string]string{"thinStatusState": "fresh", "thinMode": "rw", "thinNeedsCheck": "-", "thinFullPolicy": "error_if_no_space", "discards": "passdown", "thinDiscard": "passdown", "thinDataUsedBlocks": "10", "thinDataTotalBlocks": "32768", "chunk_size": "65536", "thinMetadataUsedBlocks": "10", "thinMetadataTotalBlocks": "4096", "lv_metadata_size": "16777216", "thinMetadataLowWatermark": "32"}},
	)
}

func TestGenericMountedVolumeUsesExistingDockerMigrationAndRecovery(t *testing.T) {
	s, m, r, _ := setup(t)
	genericFixture(r)
	preview := plan(t, s)
	if preview.Target.ResourceID != "fs:new" || preview.Target.MountPoint != "/mnt/new" {
		t.Fatal(preview.Target)
	}
	// Known UUID startup restoration must remain possible after a reboot has
	// removed the mount; only the initial migration requires actual mounting.
	for i := range r.s.Resources {
		if r.s.Resources[i].ID == "new" {
			r.s.Resources[i].Details["systemVolumeState"] = "formatted"
		}
		if r.s.Resources[i].ID == "fs:new" {
			r.s.Resources[i].Mounts = nil
		}
	}
	if e := checkProof(r.s, preview.Target, true); e != nil {
		t.Fatal("registered startup proof lost", e)
	}
	if _, e := s.Preflight(context.Background(), Draft{Kind: "migrate", ResourceID: "fs:new"}, true); e == nil || !strings.Contains(e.Error(), "GENERIC_MOUNT_REQUIRED") {
		t.Fatal("unmounted generic initial migration accepted", e)
	}
	for i := range r.s.Resources {
		if r.s.Resources[i].ID == "new" {
			r.s.Resources[i].Details["systemVolumeState"] = "mounted"
		}
		if r.s.Resources[i].ID == "fs:new" {
			r.s.Resources[i].Mounts = []string{"/mnt/new"}
		}
	}
	preview = plan(t, s)
	task, e := s.Apply(context.Background(), preview.Plan, "generic-docker-migrate", preview.Confirmation, true, true)
	if e != nil {
		t.Fatal(e)
	}
	task = wait(t, m, task.ID)
	if task.State != "succeeded" {
		t.Fatal(task)
	}
	state, _, e := s.store.Load()
	if e != nil || state.Phase != "active" || state.Parameters.Target.UUID != "new" {
		t.Fatal(state, e)
	}
	lv, _ := r.s.Resource("new")
	if lv.Details["systemVolumePurpose"] != "generic" {
		t.Fatal("application replaced volume purpose")
	}
}

func TestGenericDockerTargetKeepsOwnershipBoundaries(t *testing.T) {
	for _, change := range []string{"incus-lv", "incus-parent", "unknown-owner", "unknown-volume", "readonly"} {
		t.Run(change, func(t *testing.T) {
			s, _, r, _ := setup(t)
			genericFixture(r)
			for i := range r.s.Resources {
				v := &r.s.Resources[i]
				switch change {
				case "incus-lv":
					if v.ID == "new" {
						v.Owner = "incus"
					}
				case "incus-parent":
					if v.ID == "generic-vg" {
						v.Owner = "incus"
					}
				case "unknown-owner":
					if v.ID == "new" {
						v.Details["systemOwnershipState"] = "unknown"
					}
				case "unknown-volume":
					if v.ID == "new" {
						v.Details["systemVolumeState"] = "unknown"
					}
				case "readonly":
					if v.ID == "fs:new" {
						v.ReadOnly = true
					}
				}
			}
			if _, e := s.Preflight(context.Background(), Draft{Kind: "migrate", ResourceID: "fs:new"}, true); e == nil {
				t.Fatal("unsafe generic target accepted", change)
			}
		})
	}
}

func TestGenericDockerTargetAllowsAnotherApplicationReference(t *testing.T) {
	s, _, r, _ := setup(t)
	genericFixture(r)
	for i := range r.s.Resources {
		if r.s.Resources[i].ID == "fs:new" {
			r.s.Resources[i].Consumers = []inventory.Consumer{{ID: "app:aria2:/mnt/new", Destination: "/mnt/new"}}
		}
	}
	if _, err := s.Preflight(context.Background(), Draft{Kind: "migrate", ResourceID: "fs:new"}, true); err != nil {
		t.Fatal(err)
	}
}
