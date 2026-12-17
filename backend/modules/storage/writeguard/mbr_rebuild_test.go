package writeguard

import (
	"strings"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
)

func rebuildFixture(fs string) (inventory.Snapshot, Request) {
	s := snapshot()
	s.Resources[0].PartitionTable = "dos"
	s.Resources = append(s.Resources,
		inventory.Resource{ID: "part", Kind: "partition", Parents: []string{"disk:one"}, CurrentPath: "/dev/sdb1", Filesystem: fs, ReadState: inventory.Fresh, Revision: "part-v1", Identity: inventory.Identity{Key: "part:stable", UUID: "1234abcd-01", Reliable: true}, Details: map[string]string{"partitionNumber": "1", "filesystemUUID": "data-uuid", "holdersState": "fresh"}},
		inventory.Resource{ID: "fs", Kind: "filesystem", Parents: []string{"part"}, CurrentPath: "/dev/sdb1", Filesystem: fs, ReadState: inventory.Fresh, Revision: "fs-v1", Identity: inventory.Identity{Key: "fs:stable", UUID: "data-uuid", Reliable: true}},
	)
	return s, Request{Action: "ordinary-editor-layout", Targets: []Target{{ID: "part", Mode: "erase"}}, MBRRebuild: &MBRRebuild{DiskID: "disk:one", Digest: strings.Repeat("a", 64), Partitions: map[string]MBRFilesystem{"part": {Number: 1, Type: fs, UUID: "data-uuid"}}}}
}

func TestMBRRebuildGuardIsNarrowAndFingerprintBound(t *testing.T) {
	for _, fs := range []string{"ext4", "vfat", "ntfs", "exfat"} {
		t.Run(fs, func(t *testing.T) {
			s, req := rebuildFixture(fs)
			before, err := Evaluate(s, req, true)
			if err != nil {
				t.Fatal(err)
			}
			req.MBRRebuild.Digest = strings.Repeat("b", 64)
			after, err := Evaluate(s, req, true)
			if err != nil || before.Fingerprint == after.Fingerprint {
				t.Fatal("raw proof was not bound into confirmation", err)
			}
			req.MBRRebuild = nil
			_, err = Evaluate(s, req, true)
			if fs != "ext4" && (err == nil || !strings.Contains(err.Error(), "FOREIGN_SIGNATURE")) {
				t.Fatal("ordinary erase was widened", err)
			}
		})
	}
	for name, mutate := range map[string]func(*inventory.Snapshot, *Request){
		"raid-action":     func(s *inventory.Snapshot, r *Request) { r.Action = "raid/create" },
		"ordinary-erase":  func(s *inventory.Snapshot, r *Request) { r.Action = "ordinary-ext4" },
		"array-mode":      func(s *inventory.Snapshot, r *Request) { r.Targets[0].Mode = "array" },
		"other-target":    func(s *inventory.Snapshot, r *Request) { r.Targets[0].ID = "other-disk" },
		"gpt":             func(s *inventory.Snapshot, r *Request) { s.Resources[0].PartitionTable = "gpt" },
		"unverified-disk": func(s *inventory.Snapshot, r *Request) { s.Resources[0].PartitionTable = "" },
		"bad-digest":      func(s *inventory.Snapshot, r *Request) { r.MBRRebuild.Digest = strings.Repeat("z", 64) },
		"missing-part":    func(s *inventory.Snapshot, r *Request) { delete(r.MBRRebuild.Partitions, "part") },
		"extra-part": func(s *inventory.Snapshot, r *Request) {
			r.MBRRebuild.Partitions["absent"] = r.MBRRebuild.Partitions["part"]
		},
		"wrong-number": func(s *inventory.Snapshot, r *Request) {
			v := r.MBRRebuild.Partitions["part"]
			v.Number = 2
			r.MBRRebuild.Partitions["part"] = v
		},
		"logical":    func(s *inventory.Snapshot, r *Request) { s.Resources[1].Details["partitionNumber"] = "5" },
		"unknown-fs": func(s *inventory.Snapshot, r *Request) { s.Resources[1].Filesystem = "crypto_LUKS" },
		"changed-fs": func(s *inventory.Snapshot, r *Request) { s.Resources[2].Identity.UUID = "changed" },
		"duplicate-fs": func(s *inventory.Snapshot, r *Request) {
			f := s.Resources[2]
			f.ID = "fs-other"
			s.Resources = append(s.Resources, f)
		},
		"managed-child": func(s *inventory.Snapshot, r *Request) { s.Resources[2].Kind = "vg" },
		"mounted":       func(s *inventory.Snapshot, r *Request) { s.Resources[2].Mounts = []string{"/mnt/data"} },
		"root":          func(s *inventory.Snapshot, r *Request) { s.Resources[0].Protected = true },
		"boot":          func(s *inventory.Snapshot, r *Request) { s.Resources[1].Protected = true },
		"readonly":      func(s *inventory.Snapshot, r *Request) { s.Resources[1].ReadOnly = true },
		"incus":         func(s *inventory.Snapshot, r *Request) { s.Resources[1].Owner = "incus" },
		"application": func(s *inventory.Snapshot, r *Request) {
			s.Resources[1].Consumers = []inventory.Consumer{{ID: "app:docker"}}
		},
		"unknown-source": func(s *inventory.Snapshot, r *Request) { s.Sources[0].ReadState = "unknown" },
	} {
		t.Run(name, func(t *testing.T) {
			s, req := rebuildFixture("vfat")
			mutate(&s, &req)
			if _, err := Evaluate(s, req, true); err == nil {
				t.Fatal("invalid MBR authorization accepted")
			}
		})
	}
}
