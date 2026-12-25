package writeguard

import (
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"testing"
)

func replacementFixture() (inventory.Snapshot, Request) {
	s, r := rebuildFixture("vfat")
	s.Resources[0].PartitionTable = "gpt"
	r.MBRRebuild = nil
	r.FilesystemReplacement = &FilesystemReplacement{DiskID: "disk:one", BlockID: "part", Type: "vfat", UUID: "data-uuid"}
	return s, r
}

func TestFilesystemReplacementOnlyAllowsOneKnownDataPartition(t *testing.T) {
	s, r := replacementFixture()
	before, err := Evaluate(s, r, true)
	if err != nil {
		t.Fatal(err)
	}
	r.FilesystemReplacement = nil
	if _, err := Evaluate(s, r, true); err == nil {
		t.Fatal("generic erase widened")
	}
	for name, mutate := range map[string]func(*inventory.Snapshot, *Request){
		"ordinary":   func(s *inventory.Snapshot, r *Request) { r.Action = "ordinary-ext4" },
		"raid":       func(s *inventory.Snapshot, r *Request) { r.Action = "raid/create" },
		"mount":      func(s *inventory.Snapshot, r *Request) { r.Targets[0].Mode = "mount" },
		"whole-disk": func(s *inventory.Snapshot, r *Request) { r.Targets[0].ID = "disk:one" },
		"mbr-source": func(s *inventory.Snapshot, r *Request) { s.Resources[0].PartitionTable = "dos" },
		"wrong-disk": func(s *inventory.Snapshot, r *Request) { r.FilesystemReplacement.DiskID = "other" },
		"wrong-uuid": func(s *inventory.Snapshot, r *Request) { r.FilesystemReplacement.UUID = "other" },
		"unknown-fs": func(s *inventory.Snapshot, r *Request) { r.FilesystemReplacement.Type = "crypto_LUKS" },
		"root":       func(s *inventory.Snapshot, r *Request) { s.Resources[0].Protected = true },
		"boot":       func(s *inventory.Snapshot, r *Request) { s.Resources[1].Protected = true },
		"incus":      func(s *inventory.Snapshot, r *Request) { s.Resources[1].Owner = "incus" },
		"foreign":    func(s *inventory.Snapshot, r *Request) { s.Resources[1].Owner = "foreign" },
		"mounted":    func(s *inventory.Snapshot, r *Request) { s.Resources[1].Mounts = []string{"/mnt/data"} },
		"app": func(s *inventory.Snapshot, r *Request) {
			s.Resources[1].Consumers = []inventory.Consumer{{ID: "app:docker"}}
		},
		"missing-source": func(s *inventory.Snapshot, r *Request) { s.Sources[0].ReadState = "unknown" },
	} {
		t.Run(name, func(t *testing.T) {
			s, r := replacementFixture()
			mutate(&s, &r)
			if _, err := Evaluate(s, r, true); err == nil {
				t.Fatal("replacement guard widened")
			}
		})
	}
	s, r = replacementFixture()
	s.Resources[1].Revision = "changed"
	after, err := Evaluate(s, r, true)
	if err != nil || after.Fingerprint == before.Fingerprint {
		t.Fatal("replacement source not fingerprint-bound", err)
	}
}
