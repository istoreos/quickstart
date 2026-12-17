package sandboxapp

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
)

type reader struct{ s inventory.Snapshot }

func (r reader) Snapshot(context.Context, bool) inventory.Snapshot { return r.s }

type files map[string]string

func (f files) ReadFile(path string) ([]byte, error) {
	if v, ok := f[path]; ok {
		return []byte(v), nil
	}
	return nil, os.ErrNotExist
}
func pointer(s string) *string { return &s }

func currentFixture(t *testing.T) (Service, files, inventory.Snapshot) {
	t.Helper()
	f := files{"/proc/sys/kernel/random/boot_id": "6a6f7699-8cb6-4dfd-9c8a-aff3bddf5807", "/proc/self/mountinfo": "1 0 8:17 / /ext_overlay rw - ext4 /dev/sdb1 rw\n2 1 0:40 / / rw - overlay overlay rw,lowerdir=/overlay/upper:/,upperdir=/ext_overlay/upper,workdir=/ext_overlay/work\n"}
	s := inventory.Snapshot{ReadState: inventory.Fresh, SampledAt: "2026-11-30T00:00:00Z", Sources: []inventory.Source{{ID: "blocks", ReadState: inventory.Fresh}, {ID: "mounts", ReadState: inventory.Fresh}}, Resources: []inventory.Resource{
		{ID: "block", Kind: "partition", Protected: true, ReadState: inventory.Fresh, Details: map[string]string{"majorMinor": "8:17"}},
		{ID: "fs:root", Kind: "filesystem", Protected: true, ReadState: inventory.Fresh, Identity: inventory.Identity{UUID: "uuid", Reliable: true}, Filesystem: "ext4", Parents: []string{"block"}, Mounts: []string{"/ext_overlay"}, Details: map[string]string{"majorMinor": "8:17", "ext4GeometryState": "fresh"}},
	}}
	dir, err := os.MkdirTemp("/tmp", "quickstart-sandbox-status-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	return Service{Reader: reader{s}, Files: f, Ownership: ownership.Store{Path: filepath.Join(dir, "volumes.json")}}, f, s
}
func TestOrdinaryEXT4SandboxIsObservedWithoutFormattingOrFakePoints(t *testing.T) {
	n, _, _ := currentFixture(t)
	status := n.Status(context.Background())
	if status.ReadState != inventory.Fresh || status.Current == nil || status.Current.Kind != "ordinary-ext4" || status.Current.UUID != "uuid" || !strings.Contains(status.PointReason, "ORDINARY_EXT4_NO_LVM_POINTS") || !strings.Contains(status.EnableReason, "EXISTING_ROOT") {
		t.Fatalf("%+v", status)
	}
	if _, err := os.Stat(n.Ownership.Path); !os.IsNotExist(err) {
		t.Fatal("status created ownership state", err)
	}
}

func TestCurrentRootAcceptsOnlyNestedBindViewsOfItsBackingFilesystem(t *testing.T) {
	for _, test := range []struct {
		name, target string
		accepted     bool
	}{
		{name: "docker-bind-below-overlay", target: "/ext_overlay/upper/opt/docker", accepted: true},
		{name: "unrelated-alias-outside-overlay", target: "/mnt/root-alias", accepted: false},
	} {
		t.Run(test.name, func(t *testing.T) {
			n, f, s := currentFixture(t)
			f["/proc/self/mountinfo"] = "1 0 8:17 / /ext_overlay rw - ext4 /dev/sdb1 rw\n3 1 8:17 /upper/opt/docker " + test.target + " rw - ext4 /dev/sdb1 rw\n2 1 0:40 / / rw - overlay overlay rw,lowerdir=/overlay/upper:/,upperdir=/ext_overlay/upper,workdir=/ext_overlay/work\n"
			s.Resources[1].Mounts = append(s.Resources[1].Mounts, test.target)
			n.Reader = reader{s}
			status := n.Status(context.Background())
			if accepted := status.ReadState == inventory.Fresh && status.Current != nil && status.Current.Kind == "ordinary-ext4"; accepted != test.accepted {
				t.Fatalf("accepted=%v, want %v: %+v", accepted, test.accepted, status)
			}
		})
	}
}

func TestUnknownRootNeverBecomesAReadySandbox(t *testing.T) {
	for _, change := range []string{"no-boot-id", "no-mountinfo", "root-other-device", "stale-blocks", "duplicate-filesystem", "missing-parent", "not-protected", "readonly", "unknown-lv"} {
		t.Run(change, func(t *testing.T) {
			n, f, s := currentFixture(t)
			switch change {
			case "no-boot-id":
				delete(f, "/proc/sys/kernel/random/boot_id")
			case "no-mountinfo":
				delete(f, "/proc/self/mountinfo")
			case "root-other-device":
				f["/proc/self/mountinfo"] = strings.ReplaceAll(f["/proc/self/mountinfo"], "8:17", "8:18")
			case "stale-blocks":
				s.Sources[0].ReadState = inventory.Stale
			case "duplicate-filesystem":
				s.Resources = append(s.Resources, s.Resources[1])
			case "missing-parent":
				s.Resources = s.Resources[1:]
			case "not-protected":
				s.Resources[1].Protected = false
			case "readonly":
				s.Resources[1].ReadOnly = true
			case "unknown-lv":
				s.Resources[0].Kind = "lv"
			}
			n.Reader = reader{s}
			status := n.Status(context.Background())
			if status.ReadState == inventory.Fresh || status.Reason == "" || status.Current != nil {
				t.Fatalf("unverified root accepted: %+v", status)
			}
		})
	}
}

func candidateFixture() (inventory.Snapshot, ownership.Registry) {
	p := ownership.Pool{ID: "one", State: "ready", Source: ownership.Source{Key: "serial:one", Bytes: "1073741824", Sector: "512"}, Tag: "quickstart.one", VGName: "qs_one", PoolName: "apps", PVUUID: "pv1", VGUUID: "vg1", PoolUUID: "pool1"}
	v := ownership.Volume{ID: "raw", State: "ready", ReservationBytes: "134217728", UUID: "volume1", PoolID: p.ID, Name: "vol_one", Purpose: "generic", Initialization: "raw", FSUUID: "future-fs"}
	s := inventory.Snapshot{ReadState: inventory.Fresh, Resources: []inventory.Resource{
		{ID: "source", Kind: "disk", Owner: "system", ReadState: inventory.Fresh, Identity: inventory.Identity{Key: p.Source.Key, Reliable: true}, Capacity: inventory.Capacity{BlockBytes: pointer(p.Source.Bytes)}, Details: map[string]string{"logicalSectorBytes": "512", "pvUUID": "pv1", "vgUUID": "vg1"}},
		{ID: "vg:vg1", Kind: "vg", Name: p.VGName, Owner: "system", ReadState: inventory.Fresh, Parents: []string{"source"}, Details: map[string]string{"systemOwnershipState": "verified", "vgTags": p.Tag, "pvCount": "1"}},
		{ID: "lv:pool1", Kind: "thin-pool", Name: "apps", Owner: "system", ReadState: inventory.Fresh, Capacity: inventory.Capacity{BlockBytes: pointer("536870912")}, Details: map[string]string{"systemOwnershipState": "verified", "lv_tags": p.Tag, "vgUUID": "vg1", "thinStatusState": "fresh", "thinMode": "rw", "thinNeedsCheck": "-", "thinFullPolicy": "error_if_no_space", "discards": "passdown", "thinDataUsedBlocks": "10", "thinDataTotalBlocks": "8192", "chunk_size": "65536", "thinMetadataUsedBlocks": "10", "thinMetadataTotalBlocks": "4096", "lv_metadata_size": "16777216", "thinMetadataLowWatermark": "32"}},
		{ID: "lv:volume1", Kind: "lv", Name: v.Name, Owner: "system", ReadState: inventory.Fresh, Identity: inventory.Identity{UUID: v.UUID, Reliable: true}, Capacity: inventory.Capacity{BlockBytes: pointer(v.ReservationBytes)}, Parents: []string{"lv:pool1"}, Details: map[string]string{"systemOwnershipState": "verified", "systemPoolID": p.ID, "systemVolumeID": v.ID, "vgUUID": p.VGUUID, "segtype": "thin", "pool_lv": p.PoolName, "lv_tags": p.Tag}},
	}}
	for _, name := range []string{"blocks", "mounts", "applications", "lvm", "system-ownership", "system-volumes"} {
		s.Sources = append(s.Sources, inventory.Source{ID: name, ReadState: inventory.Fresh})
	}
	return s, ownership.Registry{Version: 1, Pools: []ownership.Pool{p}, Volumes: []ownership.Volume{v}}
}
func TestCandidateAdmissionPreservesBlanknessOwnerAndColdBootBoundary(t *testing.T) {
	for _, change := range []string{"valid-physical", "loop", "file-image", "test-image", "stale-apps", "incus", "referenced", "mounted", "signature", "filesystem-child", "readonly", "protected", "wrong-vg", "wrong-pool", "unhealthy-pool", "size-drift", "format-mode"} {
		t.Run(change, func(t *testing.T) {
			s, r := candidateFixture()
			lv := &s.Resources[3]
			switch change {
			case "loop":
				s.Resources[0].Details["blockType"] = "loop"
			case "file-image", "test-image":
				r.Pools[0].Source.Key = change + ":one"
				s.Resources[0].Identity.Key = r.Pools[0].Source.Key
			case "stale-apps":
				s.Sources[2].ReadState = inventory.Stale
			case "incus":
				s.Resources[1].Owner = "incus"
			case "referenced":
				lv.Consumers = []inventory.Consumer{{ID: "app:docker"}}
			case "mounted":
				lv.Mounts = []string{"/mnt/raw"}
			case "signature":
				lv.Filesystem = "ext4"
			case "filesystem-child":
				s.Resources = append(s.Resources, inventory.Resource{Kind: "filesystem", Parents: []string{lv.ID}})
			case "readonly":
				lv.ReadOnly = true
			case "protected":
				lv.Protected = true
			case "wrong-vg":
				lv.Details["vgUUID"] = "other"
			case "wrong-pool":
				lv.Parents = []string{"lv:other"}
			case "unhealthy-pool":
				s.Resources[2].Details["thinMode"] = "ro"
			case "size-drift":
				lv.Capacity.BlockBytes = pointer("67108864")
			case "format-mode":
				r.Volumes[0].Initialization = "format"
			}
			err := inspectCandidate(s, r, r.Volumes[0])
			if (err == nil) != (change == "valid-physical") {
				t.Fatalf("%s admitted incorrectly: %v", change, err)
			}
			if strings.HasSuffix(change, "image") || change == "loop" {
				if err == nil || !strings.Contains(err.Error(), "LOOP_BOOT_UNPROVEN") {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestReadonlyRootObservationDoesNotRequireHardwareSerialOrGrantWriteIdentity(t *testing.T) {
	n, _, s := currentFixture(t)
	s.Resources[0].Identity.Reliable = false
	s.Resources[1].Identity.Reliable = false
	n.Reader = reader{s}
	status := n.Status(context.Background())
	if status.ReadState != inventory.Fresh || status.Current == nil || status.Current.Kind != "ordinary-ext4" {
		t.Fatalf("known mounted EXT4 lost: %+v", status)
	}
	if status.EnableReason == "" || status.PointReason == "" || status.MaintenanceReason == "" {
		t.Fatal("observation granted mutation capability")
	}
}
