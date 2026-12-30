package hostapp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
)

func TestLocationsReuseManagementProofWithoutProviderOrTaskEffects(t *testing.T) {
	service, p, _, r := setup(t)
	r.s.Resources[2].Capacity.AvailableBytes = ptr("1073741824")
	p.fail = "check" // Catalogue is not a native directory/runtime check.
	locations := service.Locations(context.Background(), false)
	if locations.CanManage || len(locations.Items) != 1 || !locations.Items[0].Eligible || locations.Items[0].Path != "/mnt/manage/lighthost" || len(p.calls) != 0 {
		t.Fatal(locations, p.calls)
	}
	p.fail = ""
	preview, err := service.Preflight(context.Background(), Draft{Kind: "management", ResourceID: "fs"}, true)
	if err != nil || preview.Management.UUID != locations.Items[0].Resource.Identity.UUID || preview.Management.Path != locations.Items[0].Path {
		t.Fatal(preview, err)
	}
	if len(p.calls) != 0 {
		t.Fatal("preflight performed a write", p.calls)
	}
}

func TestLocationsRejectUnknownOrUnsafeMetadataWithoutLosingRecords(t *testing.T) {
	cases := []struct {
		name   string
		change func(*inventory.Snapshot)
		reason string
	}{
		{"unmounted", func(s *inventory.Snapshot) { s.Resources[2].Mounts = nil }, "UNIQUE_MOUNT"},
		{"multiple mounts", func(s *inventory.Snapshot) { s.Resources[2].Mounts = []string{"/mnt/a", "/mnt/b"} }, "UNIQUE_MOUNT"},
		{"system", func(s *inventory.Snapshot) { s.Resources[3].Protected = true }, "SYSTEM_PROTECTED"},
		{"incus", func(s *inventory.Snapshot) { s.Resources[0].Owner = "incus" }, "TARGET_INCUS"},
		{"read only", func(s *inventory.Snapshot) { s.Resources[0].ReadOnly = true }, "READ_ONLY"},
		{"duplicate UUID", func(s *inventory.Snapshot) {
			clone := s.Resources[2]
			clone.ID = "duplicate"
			s.Resources = append(s.Resources, clone)
		}, "DUPLICATE_UUID"},
		{"identity unknown", func(s *inventory.Snapshot) { s.Resources[0].Identity.Reliable = false }, "IDENTITY_UNKNOWN"},
		{"no source", func(s *inventory.Snapshot) { s.Resources[2].Parents = nil }, "MANAGEMENT_LV_REQUIRED"},
		{"capacity unknown", func(s *inventory.Snapshot) { s.Resources[2].Capacity.AvailableBytes = nil }, "CAPACITY_UNKNOWN"},
		{"insufficient", func(s *inventory.Snapshot) { s.Resources[2].Capacity.AvailableBytes = ptr("805306367") }, "SPACE_INSUFFICIENT"},
		{"stale inventory", func(s *inventory.Snapshot) { s.ReadState = inventory.Stale }, "INVENTORY_UNCONFIRMED"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := &reader{s: fixture()}
			r.s.Resources[2].Capacity.AvailableBytes = ptr("1073741824")
			tc.change(&r.s)
			before, _ := json.Marshal(r.s)
			service := New(r, nil, nil, Store{})
			result := service.Locations(context.Background(), true)
			if len(result.Items) == 0 {
				t.Fatal("original records lost")
			}
			for _, item := range result.Items {
				if item.Eligible || !strings.Contains(item.Reason, tc.reason) {
					t.Fatal(item)
				}
			}
			after, _ := json.Marshal(r.s)
			if string(after) != string(before) {
				t.Fatal("catalogue changed cached facts")
			}
		})
	}
}

func TestGenericManagementAndLegacyVolumesShareTheOriginalHandoff(t *testing.T) {
	service, p, _, r := setup(t)
	systemManagementFixture(r)
	for i := range r.s.Resources {
		resource := &r.s.Resources[i]
		if resource.ID == "management-lv" {
			resource.Details["systemVolumePurpose"] = "generic"
			resource.Details["systemVolumeState"] = "mounted"
		}
		if resource.Kind == "filesystem" {
			resource.Capacity.AvailableBytes = ptr("1073741824")
		}
	}
	draft := Draft{Kind: "management", ResourceID: "management-fs"}
	preview, err := service.Preflight(context.Background(), draft, true)
	if err != nil || preview.Management.UUID != "management-uuid" {
		t.Fatal(preview, err)
	}
	catalogue := service.Locations(context.Background(), true)
	if len(catalogue.Items) != 2 || catalogue.Items[0].Resource.ID != "fs" || !catalogue.Items[0].Eligible || catalogue.Items[1].Resource.ID != "management-fs" || !catalogue.Items[1].Eligible {
		t.Fatal(catalogue)
	}
	if len(p.calls) != 0 {
		t.Fatal("new volume or format is not part of intake", p.calls)
	}
	draft.MountPoint = "/mnt/other"
	if _, err = service.Preflight(context.Background(), draft, true); err == nil || !strings.Contains(err.Error(), "MOUNT_CHANGED") {
		t.Fatal(err)
	}
	for i := range r.s.Resources {
		if r.s.Resources[i].ID == "management-lv" {
			r.s.Resources[i].Owner = "incus"
		}
	}
	draft.MountPoint = ""
	if _, err = service.Preflight(context.Background(), draft, true); err == nil {
		t.Fatal("Incus LV accepted")
	}
}

func TestOrdinaryEXT4IsNotAnInitialManagementVolume(t *testing.T) {
	s, _, _, r := setup(t)
	r.s.Resources[2].Parents = []string{"management"}
	r.s.Resources[2].Capacity.AvailableBytes = ptr("1073741824")
	if _, err := s.Preflight(context.Background(), Draft{Kind: "management", ResourceID: "fs"}, true); err == nil || !strings.Contains(err.Error(), "MANAGEMENT_LV_REQUIRED") {
		t.Fatal(err)
	}
	locations := s.Locations(context.Background(), true)
	if len(locations.Items) != 1 || locations.Items[0].Eligible || !strings.Contains(locations.Items[0].Reason, "MANAGEMENT_LV_REQUIRED") {
		t.Fatal(locations)
	}
}
