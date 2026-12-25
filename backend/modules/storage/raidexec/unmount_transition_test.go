package raidexec

import (
	"context"
	"errors"
	"github.com/istoreos/quickstart/backend/modules/storage/approved"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
	"testing"
)

func TestUnmountTransitionCannotApproveConcurrentArrayCountChange(t *testing.T) {
	before, request := scopeFixture()
	request.Action = "raid/delete"
	request.Targets = []writeguard.Target{{ID: "array", Mode: "array"}}
	size := "1024000"
	array := inventory.Resource{ID: "array", Kind: "md", CurrentPath: "/dev/md120", Parents: []string{"a", "b"}, Identity: inventory.Identity{Key: "md:original", Reliable: true}, Capacity: inventory.Capacity{BlockBytes: &size}, ReadState: inventory.Fresh, Revision: "before", Mounts: []string{"/mnt/data"}, Details: map[string]string{"mdActivityState": "fresh", "mdSyncAction": "idle", "mdLevel": "raid1", "mdLayout": "0", "mdComponentKiB": "1000", "mdRaidDevices": "2"}}
	before.Resources = append(before.Resources, array)
	check, err := writeguard.Evaluate(before, request, true)
	if err != nil {
		t.Fatal(err)
	}
	after := before
	after.Resources = append([]inventory.Resource{}, before.Resources...)
	array.Mounts = nil
	array.Revision = "externally-grown"
	array.Details = map[string]string{"mdActivityState": "fresh", "mdSyncAction": "idle", "mdLevel": "raid1", "mdLayout": "0", "mdComponentKiB": "1000", "mdRaidDevices": "3"}
	after.Resources[len(after.Resources)-1] = array
	s := &Session{binding: approved.Binding{Request: request, Reader: scopeReader{after}}, current: before, request: request, check: check}
	target := "/mnt/data"
	mutable := descendants(before, "array")
	mounts := map[string][]string{"array": {}}
	// Same verifier as Session.Unmount in delete.go.
	err = s.accept(context.Background(), before, transition{request: request, mounts: mounts, mutable: func(r inventory.Resource) bool { return mutable[r.ID] }, verify: func(snapshot inventory.Snapshot) error {
		for _, r := range snapshot.Resources {
			if mutable[r.ID] {
				for _, mount := range r.Mounts {
					if mount == target {
						return errors.New("RAID_UNMOUNT_NOT_VERIFIED")
					}
				}
			}
		}
		return nil
	}})
	if err == nil {
		if _, nextErr := s.before(context.Background(), false); nextErr == nil {
			t.Fatal("unmount accepted unapproved raid1 configured-count 2->3, and next delete write admission also passed")
		}
		t.Fatal("unmount accepted concurrent layout change")
	}
}
