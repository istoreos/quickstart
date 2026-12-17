package writeguard

import (
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
)

func wholeDeviceFixture() (inventory.Snapshot, Request) {
	s := snapshot()
	disk := &s.Resources[0]
	disk.Owner = "system"
	disk.Filesystem = "ext4"
	disk.Details["filesystemUUID"] = "legacy-uuid"
	s.Resources = append(s.Resources, inventory.Resource{
		ID: "legacy-fs", Kind: "filesystem", Parents: []string{disk.ID}, CurrentPath: disk.CurrentPath,
		Filesystem: "ext4", ReadState: inventory.Fresh, Revision: "fs-v1",
		Identity: inventory.Identity{Key: "fs:legacy", UUID: "legacy-uuid", Reliable: true},
	})
	proof := &WholeDeviceReplacement{DiskID: disk.ID, Type: "ext4", UUID: "legacy-uuid"}
	return s, Request{Action: "ordinary-editor-layout", Targets: []Target{{ID: disk.ID, Mode: "erase"}}, WholeDeviceReplacement: proof}
}

func TestWholeDeviceReplacementIsExactAndFingerprintBound(t *testing.T) {
	s, req := wholeDeviceFixture()
	before, err := Evaluate(s, req, true)
	if err != nil {
		t.Fatal(err)
	}
	s.Resources[1].Revision = "fs-v2"
	after, err := Evaluate(s, req, true)
	if err != nil || before.Fingerprint == after.Fingerprint {
		t.Fatal("legacy filesystem facts were not bound", err)
	}
	for name, mutate := range map[string]func(*inventory.Snapshot, *Request){
		"wrong-action": func(s *inventory.Snapshot, r *Request) { r.Action = "ordinary-ext4" },
		"wrong-target": func(s *inventory.Snapshot, r *Request) { r.Targets[0].ID = "other" },
		"wrong-mode":   func(s *inventory.Snapshot, r *Request) { r.Targets[0].Mode = "mount" },
		"partitioned":  func(s *inventory.Snapshot, r *Request) { s.Resources[0].PartitionTable = "gpt" },
		"wrong-type":   func(s *inventory.Snapshot, r *Request) { r.WholeDeviceReplacement.Type = "btrfs" },
		"wrong-uuid":   func(s *inventory.Snapshot, r *Request) { r.WholeDeviceReplacement.UUID = "other" },
		"mounted":      func(s *inventory.Snapshot, r *Request) { s.Resources[1].Mounts = []string{"/mnt/legacy"} },
		"protected":    func(s *inventory.Snapshot, r *Request) { s.Resources[0].Protected = true },
		"duplicate-fs": func(s *inventory.Snapshot, r *Request) {
			copy := s.Resources[1]
			copy.ID = "other-fs"
			s.Resources = append(s.Resources, copy)
		},
		"partition-child": func(s *inventory.Snapshot, r *Request) {
			s.Resources = append(s.Resources, inventory.Resource{ID: "part", Kind: "partition", Parents: []string{s.Resources[0].ID}})
		},
	} {
		t.Run(name, func(t *testing.T) {
			s, req := wholeDeviceFixture()
			mutate(&s, &req)
			if _, err := Evaluate(s, req, true); err == nil {
				t.Fatal("whole-device replacement scope widened")
			}
		})
	}
}

func TestMDWholeDeviceReplacementRequiresHealthyIdleArray(t *testing.T) {
	s, req := wholeDeviceFixture()
	md := &s.Resources[0]
	md.Kind = "md"
	md.Identity.UUID = "array-uuid"
	md.Details["mdActivityState"] = "fresh"
	md.Details["mdDegraded"] = "0"
	md.Details["mdSyncAction"] = "idle"
	md.Details["mdArrayState"] = "clean"
	if _, err := Evaluate(s, req, true); err != nil {
		t.Fatal(err)
	}
	for _, change := range []struct{ key, value string }{{"mdDegraded", "1"}, {"mdSyncAction", "resync"}, {"mdActivityState", "unknown"}} {
		previous := md.Details[change.key]
		md.Details[change.key] = change.value
		if _, err := Evaluate(s, req, true); err == nil {
			t.Fatalf("array with %s=%s admitted", change.key, change.value)
		}
		md.Details[change.key] = previous
	}
}
