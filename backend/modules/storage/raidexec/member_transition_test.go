package raidexec

import (
	"context"
	"github.com/istoreos/quickstart/backend/modules/storage/approved"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
	"testing"
)

func TestKnownMemberTransitionRejectsUnapprovedLayoutAlongsideExpectedJoin(t *testing.T) {
	before, request := scopeFixture()
	request.Action = "raid/recover"
	request.Targets = []writeguard.Target{{ID: "array", Mode: "array"}, {ID: "b", Mode: "array"}}
	uuid := "12345678:12341234:12341234:567890ab"
	for i := range before.Resources {
		before.Resources[i].Filesystem = "linux_raid_member"
		before.Resources[i].Details["filesystemUUID"] = uuid
	}
	size := "1024000"
	array := inventory.Resource{Capacity: inventory.Capacity{BlockBytes: &size}, ID: "array", Kind: "md", CurrentPath: "/dev/md120", Parents: []string{"a"}, Identity: inventory.Identity{Key: "md:original", UUID: uuid, Reliable: true}, ReadState: inventory.Fresh, Revision: "before", Details: map[string]string{"mdActivityState": "fresh", "mdSyncAction": "idle", "mdLevel": "raid1", "mdRaidDevices": "2", "mdComponentKiB": "1000", "mdLayout": "0"}}
	before.Resources = append(before.Resources, array)
	check, err := writeguard.Evaluate(before, request, true)
	if err != nil {
		t.Fatal(err)
	}
	after := before
	after.Resources = append([]inventory.Resource(nil), before.Resources...)
	array.Parents = []string{"a", "b"}
	array.Revision = "joined-plus-unrequested-level"
	array.Details = map[string]string{"mdActivityState": "fresh", "mdSyncAction": "idle", "mdLevel": "raid5", "mdRaidDevices": "3", "mdComponentKiB": "1000", "mdLayout": "0"}
	after.Resources[len(after.Resources)-1] = array
	session := &Session{binding: approved.Binding{Request: request, Reader: scopeReader{after}}, current: before, request: request, check: check}
	old := before.Resources[len(before.Resources)-1]
	err = session.accept(context.Background(), before, transition{request: request, arrayID: "array", mutable: func(r inventory.Resource) bool { return r.ID == "array" }, verify: func(snapshot inventory.Snapshot) error {
		current, _ := snapshot.Resource("array")
		if err := verifyMemberArray(old, current); err != nil {
			return err
		}
		return verifyMembers(snapshot, current, []string{"a", "b"})
	}})
	if err == nil {
		t.Fatal("unrequested raid1->raid5 and configured-member-count change was masked by whole-resource projection")
	}
}
