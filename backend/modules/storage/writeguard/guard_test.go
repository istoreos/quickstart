package writeguard

import (
	"encoding/json"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"testing"
)

func snapshot() inventory.Snapshot {
	s := inventory.Snapshot{ReadState: inventory.Fresh, TopologyRevision: "topology"}
	for _, id := range []string{"blocks", "mounts", "swap", "applications"} {
		s.Sources = append(s.Sources, inventory.Source{ID: id, ReadState: inventory.Fresh})
	}
	s.Capabilities = []inventory.Capability{{Feature: "ext4", State: "ready"}}
	size := "1000000"
	s.Resources = []inventory.Resource{{ID: "disk:one", Kind: "disk", CurrentPath: "/dev/sdb", Owner: "unknown", ReadState: inventory.Fresh, Revision: "r1", Identity: inventory.Identity{Key: "wwn:one", Reliable: true}, Capacity: inventory.Capacity{BlockBytes: &size}, Details: map[string]string{"holdersState": "fresh"}}}
	return s
}
func request() Request {
	return Request{Action: "format-ext4", Targets: []Target{{ID: "disk:one", Mode: "erase"}}, Capabilities: []string{"ext4"}, Parameters: json.RawMessage(`{}`)}
}
func TestEligibilityRejectsDangerousFacts(t *testing.T) {
	cases := []struct {
		name, code string
		change     func(*inventory.Snapshot)
	}{
		{"system", "SYSTEM_PROTECTED", func(s *inventory.Snapshot) { s.Resources[0].Protected = true }},
		{"readonly", "READ_ONLY", func(s *inventory.Snapshot) { s.Resources[0].ReadOnly = true }},
		{"stale", "STALE_SOURCE", func(s *inventory.Snapshot) { s.Resources[0].ReadState = inventory.Stale }},
		{"identity", "IDENTITY_UNRELIABLE", func(s *inventory.Snapshot) { s.Resources[0].Identity.Reliable = false }},
		{"holders unknown", "HOLDERS_UNKNOWN", func(s *inventory.Snapshot) { s.Resources[0].Details["holdersState"] = "unknown" }},
		{"freeze unknown", "RECOVERY_FREEZE_UNCONFIRMED", func(s *inventory.Snapshot) { s.Resources[0].Details["recoveryFreezeState"] = "unknown" }},
		{"holder", "BLOCK_BUSY", func(s *inventory.Snapshot) { s.Resources[0].Consumers = []inventory.Consumer{{ID: "holder:dm-0"}} }},
		{"application", "APPLICATION_BUSY", func(s *inventory.Snapshot) {
			s.Resources[0].Consumers = []inventory.Consumer{{ID: "app:dockerd:/mnt/disk/docker"}}
		}},
		{"mounted", "MOUNTED", func(s *inventory.Snapshot) { s.Resources[0].Mounts = []string{"/mnt/data"} }},
		{"incus", "OWNER_INCUS", func(s *inventory.Snapshot) { s.Resources[0].Owner = "incus" }},
		{"external", "FOREIGN_SIGNATURE", func(s *inventory.Snapshot) { s.Resources[0].Filesystem = "crypto_LUKS" }},
		{"foreign VG", "OWNER_UNKNOWN", func(s *inventory.Snapshot) { s.Resources[0].Kind = "vg"; s.Resources[0].Owner = "foreign" }},
		{"owned LV", "OWNER_SYSTEM", func(s *inventory.Snapshot) { s.Resources[0].Kind = "lv"; s.Resources[0].Owner = "system" }},
		{"owned PV", "OWNER_SYSTEM", func(s *inventory.Snapshot) { s.Resources[0].Details["pvUUID"] = "pv1"; s.Resources[0].Owner = "system" }},
		{"unknown apps", "SOURCE_UNKNOWN", func(s *inventory.Snapshot) { s.Sources[3].ReadState = inventory.Unavailable }},
		{"missing cap", "CAPABILITY_UNAVAILABLE", func(s *inventory.Snapshot) { s.Capabilities[0].State = "unknown" }},
		{"missing source", "SOURCE_MISSING", func(s *inventory.Snapshot) { s.Resources[0].Parents = []string{"gone"} }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := snapshot()
			tc.change(&s)
			_, err := Evaluate(s, request(), true)
			d, ok := err.(*Denial)
			if !ok || d.Code != tc.code {
				t.Fatalf("got %v want %s", err, tc.code)
			}
		})
	}
	if _, err := Evaluate(snapshot(), request(), false); err == nil {
		t.Fatal("no permission bypassed")
	}
}
func TestChildProtectionAncestorCommitmentAndSampling(t *testing.T) {
	s := snapshot()
	base, err := Evaluate(s, request(), true)
	if err != nil {
		t.Fatal(err)
	}
	s.SampledAt = "later"
	s.Resources[0].Capacity.SampledAt = "later"
	used := "500"
	s.Resources[0].Capacity.UsedBytes = &used
	same, _ := Evaluate(s, request(), true)
	if same.Fingerprint != base.Fingerprint {
		t.Fatal("usage invalidated plan")
	}
	s.Resources[0].Revision = "new partition table"
	changed, _ := Evaluate(s, request(), true)
	if changed.Fingerprint == base.Fingerprint {
		t.Fatal("repartition not bound")
	}
	s.Resources = append(s.Resources, inventory.Resource{ID: "part:one", Kind: "partition", Parents: []string{"disk:one"}, Protected: true, ReadState: inventory.Fresh, Identity: inventory.Identity{Reliable: true, Key: "partuuid:one"}})
	if _, err := Evaluate(s, request(), true); err == nil {
		t.Fatal("child system partition erased")
	}
	s.Resources[1].Protected = false
	r := request()
	r.Targets = []Target{{"part:one", "erase"}}
	check, err := Evaluate(s, r, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(check.LockKeys) != 2 {
		t.Fatal("ancestor omitted", check)
	}
}

func TestActiveKernelArrayKeepsRelatedSourcesBusy(t *testing.T) {
	s := snapshot()
	s.Resources = append(s.Resources, inventory.Resource{ID: "array", Kind: "md", Parents: []string{"disk:one"}, ReadState: inventory.Fresh, Identity: inventory.Identity{Key: "md:one", Reliable: true}, Details: map[string]string{"mdActivityState": "fresh", "mdSyncAction": "reshape"}})
	if _, err := Evaluate(s, request(), true); err == nil {
		t.Fatal("member erase during reshape accepted")
	}
	s.Resources[1].Details["mdSyncAction"] = "idle"
	if _, err := Evaluate(s, request(), true); err != nil {
		t.Fatal("idle array rejected", err)
	}
	s.Resources[1].Details["mdActivityState"] = "unknown"
	if _, err := Evaluate(s, request(), true); err == nil {
		t.Fatal("unknown kernel state accepted")
	}
}

func TestUnknownExistingExt4UUIDProtectsLegacyAndNewWriteScopes(t *testing.T) {
	s := snapshot()
	s.Resources = append(s.Resources, inventory.Resource{ID: "fs", Kind: "filesystem", Filesystem: "ext4", Parents: []string{"disk:one"}, ReadState: inventory.Fresh, Identity: inventory.Identity{Key: "fs-unknown", Reliable: true}})
	for _, action := range []string{"ordinary-ext4", "nas/disk/partition/format", "nas/disk/init"} {
		r := request()
		r.Action = action
		_, err := Evaluate(s, r, true)
		d, ok := err.(*Denial)
		if !ok || d.Code != "FILESYSTEM_IDENTITY_UNKNOWN" {
			t.Fatal(action, err)
		}
	}
}
