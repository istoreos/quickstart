package writeguard

import (
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"strings"
	"testing"
)

func filesystemFixture() inventory.Snapshot {
	s := snapshot()
	d := &s.Resources[0]
	d.Identity.Reliable = false
	d.Details["majorMinor"] = "8:0"
	d.Details["diskSequence"] = "17"
	d.Details["bootID"] = "boot-one"
	d.Filesystem = "ext4"
	s.Resources = append(s.Resources, inventory.Resource{ID: "fs", Kind: "filesystem", Parents: []string{d.ID}, CurrentPath: d.CurrentPath, Filesystem: "ext4", ReadState: inventory.Fresh, Identity: inventory.Identity{Key: d.CurrentPath, UUID: "unique-fs"}})
	return s
}
func TestFilesystemBindingIsOnlyForOrdinaryMountsAndCannotWeakenErase(t *testing.T) {
	s := filesystemFixture()
	b, err := BindFilesystem(s, s.Resources[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	req := Request{Action: "ordinary-ext4", Targets: []Target{{ID: b.BlockID, Mode: "mount"}}, MountBindings: map[string]FilesystemBinding{b.BlockID: b}}
	if _, err = Evaluate(s, req, true); err != nil {
		t.Fatal(err)
	}
	req.Targets[0].Mode = "erase"
	if _, err = Evaluate(s, req, true); err == nil {
		t.Fatal("erase accepted with FS identity")
	}
	req.Targets[0].Mode = "mount"
	req.Action = "nas/disk/partition/mount"
	if _, err = Evaluate(s, req, true); err == nil {
		t.Fatal("other owner accepted FS proof")
	}
	req.Action = "ordinary-ext4"
	req.MountBindings = nil
	if _, err = Evaluate(s, req, true); err == nil {
		t.Fatal("missing proof accepted")
	}
}
func TestFilesystemBindingRevalidatesUUIDInstanceMountAndSourceFacts(t *testing.T) {
	for _, kind := range []string{"clone", "sequence", "boot", "mount", "node", "missing-instance", "protected", "app", "stale"} {
		t.Run(kind, func(t *testing.T) {
			s := filesystemFixture()
			b, err := BindFilesystem(s, s.Resources[0].ID)
			if err != nil {
				t.Fatal(err)
			}
			req := Request{Action: "ordinary-ext4", Targets: []Target{{ID: b.BlockID, Mode: "unmount"}}, MountBindings: map[string]FilesystemBinding{b.BlockID: b}}
			switch kind {
			case "clone":
				r := s.Resources[1]
				r.ID = "clone"
				r.Identity.UUID = strings.ToUpper(r.Identity.UUID)
				r.CurrentPath = "/dev/clone"
				s.Resources = append(s.Resources, r)
			case "sequence":
				s.Resources[0].Details["diskSequence"] = "18"
			case "boot":
				s.Resources[0].Details["bootID"] = "new"
			case "mount":
				s.Resources[1].Details = map[string]string{"mountRecords": "new-mount-id"}
			case "node":
				s.Resources[0].Details["majorMinor"] = "8:16"
			case "missing-instance":
				delete(s.Resources[0].Details, "diskSequence")
			case "protected":
				s.Resources[1].Protected = true
			case "app":
				s.Resources[1].Consumers = []inventory.Consumer{{ID: "app:docker", Purpose: "application owns path"}}
			case "stale":
				s.Resources[1].ReadState = inventory.Stale
			}
			if _, err = Evaluate(s, req, true); err == nil {
				t.Fatal(kind, "accepted")
			}
		})
	}
}

func TestFilesystemScopeCannotBeReusedByAnEraseSibling(t *testing.T) {
	s := filesystemFixture()
	b, err := BindFilesystem(s, s.Resources[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	// A second target shares the same physical ancestor already visited by the
	// bound mount. The cached ancestry must still enforce destructive identity.
	s.Resources = append(s.Resources, inventory.Resource{ID: "sibling", Kind: "partition", Parents: []string{b.DiskID}, CurrentPath: "/dev/sdb2", ReadState: inventory.Fresh, Identity: inventory.Identity{Key: "partuuid:other", Reliable: true}})
	// BindFilesystem disallows whole-disk mixed layouts, so bind a partition.
	s.Resources[0].Filesystem = ""
	part := s.Resources[2]
	part.ID = "file-part"
	part.CurrentPath = "/dev/sdb1"
	part.Capacity = s.Resources[0].Capacity
	part.Details = map[string]string{"majorMinor": "8:1", "holdersState": "fresh"}
	s.Resources = append(s.Resources, part)
	s.Resources[1].Parents = []string{part.ID}
	s.Resources[1].CurrentPath = part.CurrentPath
	b, err = BindFilesystem(s, part.ID)
	if err != nil {
		t.Fatal(err)
	}
	req := Request{Action: "ordinary-ext4", Targets: []Target{{ID: part.ID, Mode: "mount"}, {ID: "sibling", Mode: "erase"}}, MountBindings: map[string]FilesystemBinding{part.ID: b}}
	if _, err = Evaluate(s, req, true); err == nil {
		t.Fatal("cached mount proof weakened destructive ancestor check")
	}
}

func TestFilesystemBindingAcceptsMDArrayAndItsDataPartition(t *testing.T) {
	s := filesystemFixture()
	array := &s.Resources[0]
	array.Kind, array.CurrentPath = "md", "/dev/md1"
	array.Identity = inventory.Identity{Key: "md:array", UUID: "array", Reliable: true}
	array.Details["majorMinor"] = "9:1"
	array.Details["mdActivityState"] = "fresh"
	array.Details["mdDegraded"] = "0"
	array.Details["mdSyncAction"] = "idle"
	array.Details["mdArrayState"] = "clean"
	fs := &s.Resources[1]
	fs.CurrentPath, fs.Identity.Reliable = array.CurrentPath, true
	binding, err := BindFilesystem(s, array.ID)
	if err != nil {
		t.Fatal("legacy whole-array EXT4 cannot be safely unmounted", err)
	}
	request := Request{Action: "ordinary-ext4", Targets: []Target{{ID: array.ID, Mode: "unmount"}}, MountBindings: map[string]FilesystemBinding{array.ID: binding}}
	if _, err := Evaluate(s, request, true); err != nil {
		t.Fatal("legacy whole-array unmount binding was not approved", err)
	}
	array.Filesystem = ""
	part := inventory.Resource{ID: "md-part", Kind: "partition", CurrentPath: "/dev/md1p1", Parents: []string{array.ID}, ReadState: inventory.Fresh, Identity: inventory.Identity{Key: "md:array:part", UUID: "part", Reliable: true}, Capacity: array.Capacity, Details: map[string]string{"majorMinor": "259:1"}}
	s.Resources = append(s.Resources, part)
	s.Resources[1].Parents = []string{part.ID}
	s.Resources[1].CurrentPath = part.CurrentPath
	binding, err = BindFilesystem(s, part.ID)
	if err != nil {
		t.Fatal("array data partition cannot bind its filesystem", err)
	}
	request.Targets[0].ID = part.ID
	request.MountBindings = map[string]FilesystemBinding{part.ID: binding}
	if _, err := Evaluate(s, request, true); err != nil {
		t.Fatal("array partition unmount binding was not approved", err)
	}
}
