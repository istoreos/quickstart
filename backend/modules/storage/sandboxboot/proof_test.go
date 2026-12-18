package sandboxboot

import (
	"strings"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
)

func p(v string) *string { return &v }
func proofFixture() (inventory.Snapshot, ownership.SandboxRoot, ownership.Registry) {
	pool := ownership.Pool{ID: "one", State: "ready", Source: ownership.Source{Key: "serial:physical", Bytes: "1073741824", Sector: "512"}, Tag: "quickstart.one", VGName: "qs_one", PoolName: "apps", PVUUID: "pv1", VGUUID: "vg1", PoolUUID: "pool1"}
	v := ownership.Volume{ID: "raw", State: "ready", ReservationBytes: "134217728", UUID: "volume1", PoolID: pool.ID, Name: "vol_one", Purpose: "generic", Initialization: "raw", FSUUID: "33333333-3333-4333-8333-333333333333"}
	r := ownership.SandboxRoot{Version: 1, Phase: "prepared", TaskID: strings.Repeat("a", 64), BeforeBootID: "11111111-1111-4111-8111-111111111111", FirmwareID: strings.Repeat("b", 64), BaseUUID: "22222222-2222-4222-8222-222222222222", Pool: pool, Volume: v, UpdatedAt: "2026-11-30T00:00:00Z"}
	s := inventory.Snapshot{ReadState: inventory.Fresh, Resources: []inventory.Resource{
		{ID: "source", Kind: "disk", Owner: "system", ReadState: inventory.Fresh, Identity: inventory.Identity{Key: pool.Source.Key, Reliable: true}, Capacity: inventory.Capacity{BlockBytes: p(pool.Source.Bytes)}, Details: map[string]string{"logicalSectorBytes": "512", "pvUUID": "pv1", "vgUUID": "vg1"}},
		{ID: "vg:vg1", Kind: "vg", Name: pool.VGName, Owner: "system", ReadState: inventory.Fresh, Parents: []string{"source"}, Details: map[string]string{"systemOwnershipState": "verified", "vgTags": pool.Tag, "pvCount": "1"}},
		{ID: "lv:pool1", Kind: "thin-pool", Name: "apps", Owner: "system", ReadState: inventory.Fresh, Capacity: inventory.Capacity{BlockBytes: p("536870912")}, Details: map[string]string{"systemOwnershipState": "verified", "lv_tags": pool.Tag, "vgUUID": "vg1", "thinStatusState": "fresh", "thinMode": "rw", "thinNeedsCheck": "-", "thinFullPolicy": "error_if_no_space", "discards": "passdown", "thinDataUsedBlocks": "10", "thinDataTotalBlocks": "8192", "chunk_size": "65536", "thinMetadataUsedBlocks": "10", "thinMetadataTotalBlocks": "4096", "lv_metadata_size": "16777216", "thinMetadataLowWatermark": "32"}},
		{ID: "lv:volume1", Kind: "lv", Name: v.Name, Owner: "system", ReadState: inventory.Fresh, Identity: inventory.Identity{UUID: v.UUID, Reliable: true}, CurrentPath: "/dev/dm-3", Capacity: inventory.Capacity{BlockBytes: p(v.ReservationBytes)}, Parents: []string{"lv:pool1"}, Details: map[string]string{"systemOwnershipState": "verified", "systemPoolID": pool.ID, "systemVolumeID": v.ID, "vgUUID": pool.VGUUID, "segtype": "thin", "pool_lv": pool.PoolName, "lv_tags": pool.Tag + "," + ownership.VolumeTag(v.ID), "majorMinor": "253:3", "bootID": "44444444-4444-4444-8444-444444444444"}},
		{ID: "fs:root", Kind: "filesystem", Filesystem: "ext4", ReadState: inventory.Fresh, Parents: []string{"lv:volume1"}, CurrentPath: "/dev/dm-3", Identity: inventory.Identity{UUID: v.FSUUID, Reliable: true}, Details: map[string]string{"majorMinor": "253:3", "ext4GeometryState": "fresh"}},
	}}
	for _, name := range []string{"blocks", "mounts", "lvm", "system-ownership", "system-volumes"} {
		s.Sources = append(s.Sources, inventory.Source{ID: name, ReadState: inventory.Fresh})
	}
	return s, r, ownership.Registry{Version: 1, Pools: []ownership.Pool{pool}, Volumes: []ownership.Volume{v}}
}
func TestRootProofRequiresExactRegisteredSourceAndFilesystem(t *testing.T) {
	for _, change := range []string{"valid", "protected-root-observation", "registry-drift", "pool-source-drift", "vg-drift", "size-drift", "missing-tag", "other-filesystem", "duplicate-filesystem", "stale-source", "readonly", "bad-geometry", "loop"} {
		t.Run(change, func(t *testing.T) {
			s, r, registry := proofFixture()
			lv, fs := &s.Resources[3], &s.Resources[4]
			switch change {
			case "protected-root-observation":
				lv.Protected = true
				fs.Protected = true
				lv.Mounts = []string{"/ext_overlay"}
				fs.Mounts = []string{"/ext_overlay"}
				fs.Consumers = []inventory.Consumer{{ID: "mount:/ext_overlay"}, {ID: "app:docker:/opt/docker"}}
			case "registry-drift":
				registry.Volumes[0].UUID = "other"
			case "pool-source-drift":
				s.Resources[0].Identity.Key = "serial:other"
			case "vg-drift":
				lv.Details["vgUUID"] = "other"
			case "size-drift":
				lv.Capacity.BlockBytes = p("268435456")
			case "missing-tag":
				lv.Details["lv_tags"] = r.Pool.Tag
			case "other-filesystem":
				fs.Identity.UUID = "other"
			case "duplicate-filesystem":
				other := *fs
				other.ID = "fs:duplicate"
				other.Parents = []string{"other"}
				s.Resources = append(s.Resources, other)
			case "stale-source":
				s.Sources[0].ReadState = inventory.Stale
			case "readonly":
				lv.ReadOnly = true
			case "bad-geometry":
				fs.Details["ext4GeometryState"] = "unknown"
			case "loop":
				r.Pool.Source.Key = "test-image:one"
			}
			facts, b, err := Proof(s, r, registry)
			valid := change == "valid" || change == "protected-root-observation"
			if (err == nil) != valid {
				t.Fatalf("%s: %v", change, err)
			}
			if err == nil && (facts.Origin.ID != lv.ID || b.UUID != r.Volume.FSUUID || b.MajorMinor != "253:3") {
				t.Fatal(facts, b)
			}
		})
	}
}

func TestRootProofPreservesFailedSourceDiagnosticWithoutGrantingAdmission(t *testing.T) {
	s, root, registry := proofFixture()
	s.Sources[0].ReadState = inventory.Unavailable
	s.Sources[0].LastError = "signal: killed"
	if _, _, err := Proof(s, root, registry); err == nil || !strings.Contains(err.Error(), "SANDBOX_SOURCE_UNKNOWN: blocks (signal: killed)") {
		t.Fatal(err)
	}
}

func TestRootProofDistinguishesVerifiedReadOnlyPointFromWritableUUIDCollision(t *testing.T) {
	for _, change := range []string{"valid", "duplicate-flags", "writable-fs", "writable-point", "unknown-history", "wrong-point-origin", "wrong-device"} {
		s, root, registry := proofFixture()
		id := strings.Repeat("a", 32)
		point := inventory.Resource{ID: "lv:point", Kind: "lv", Name: "qs_point_" + id, ReadState: inventory.Fresh, Owner: "system", Protected: true, ReadOnly: true, CurrentPath: "/dev/dm-8", Identity: inventory.Identity{UUID: "point", Reliable: true}, Capacity: inventory.Capacity{BlockBytes: p(root.Volume.ReservationBytes)}, Details: map[string]string{"vgUUID": root.Pool.VGUUID, "systemOwnershipState": "verified", "pool_lv": root.Pool.PoolName, "segtype": "thin", "origin": root.Volume.Name, "lv_attr": "Vri---tz-k", "lv_tags": root.Pool.Tag + ",quickstart.point." + id, "rootRecoveryPoint": id, "rootRecoveryOrigin": root.Volume.UUID, "majorMinor": "253:8"}}
		fs := inventory.Resource{ID: "fs:point", Kind: "filesystem", Filesystem: "ext4", ReadState: inventory.Fresh, ReadOnly: true, CurrentPath: point.CurrentPath, Parents: []string{point.ID}, Identity: inventory.Identity{UUID: root.Volume.FSUUID, Reliable: true}, Details: map[string]string{"majorMinor": "253:8"}}
		s.Sources = append(s.Sources, inventory.Source{ID: "root-recovery", ReadState: inventory.Fresh})
		switch change {
		case "duplicate-flags":
			s.Resources[4].Identity.Reliable = false
			s.Resources[4].Identity.Reason = "DUPLICATE_UUID"
			fs.Identity.Reliable = false
			fs.Identity.Reason = "DUPLICATE_UUID"
		case "writable-fs":
			fs.ReadOnly = false
		case "writable-point":
			point.ReadOnly = false
		case "unknown-history":
			s.Sources[len(s.Sources)-1].ReadState = inventory.Unavailable
		case "wrong-point-origin":
			point.Details["origin"] = "other"
		case "wrong-device":
			fs.Details["majorMinor"] = "253:9"
		}
		s.Resources = append(s.Resources, point, fs)
		if _, _, err := Proof(s, root, registry); (err == nil) != (change == "valid" || change == "duplicate-flags") {
			t.Fatal(change, err)
		}
		if change == "duplicate-flags" && (s.Resources[4].Identity.Reliable || s.Resources[4].Identity.Reason != "DUPLICATE_UUID") {
			t.Fatal("root qualification altered generic UUID protection")
		}
	}
}
