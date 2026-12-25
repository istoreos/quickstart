package raidexec

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/approved"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
)

type scopeReader struct{ snapshot inventory.Snapshot }

func (r scopeReader) Snapshot(context.Context, bool) inventory.Snapshot { return r.snapshot }

func scopeFixture() (inventory.Snapshot, writeguard.Request) {
	snapshot := inventory.Snapshot{ReadState: inventory.Fresh, Capabilities: []inventory.Capability{{Feature: "raid", State: "ready"}}}
	for _, id := range []string{"blocks", "mounts", "swap", "applications"} {
		snapshot.Sources = append(snapshot.Sources, inventory.Source{ID: id, ReadState: inventory.Fresh})
	}
	for _, id := range []string{"a", "b"} {
		snapshot.Resources = append(snapshot.Resources, inventory.Resource{ID: id, Kind: "disk", CurrentPath: "/dev/" + id, Identity: inventory.Identity{Key: "serial:" + id, Reliable: true}, ReadState: inventory.Fresh, Revision: "original", Details: map[string]string{}})
	}
	request := writeguard.Request{Action: "raid/create", Capabilities: []string{"raid"}, Targets: []writeguard.Target{{ID: "a", Mode: "erase"}, {ID: "b", Mode: "erase"}}}
	return snapshot, request
}
func TestKnownNativeTransitionCannotApproveUnrelatedChangesOrNewUsers(t *testing.T) {
	for _, change := range []string{"expected", "other-layout", "application", "mount", "capability"} {
		t.Run(change, func(t *testing.T) {
			before, request := scopeFixture()
			check, err := writeguard.Evaluate(before, request, true)
			if err != nil {
				t.Fatal(err)
			}
			after, _ := scopeFixture()
			after.Resources[0].Revision = "known-new-layout"
			after.Resources[0].PartitionTable = "gpt"
			switch change {
			case "other-layout":
				after.Resources[1].Revision = "unrelated-layout"
			case "application":
				after.Resources[0].Consumers = []inventory.Consumer{{ID: "app:docker", Purpose: "new application reference"}}
			case "mount":
				after.Resources[0].Mounts = []string{"/mnt/new"}
			case "capability":
				after.Capabilities[0].State = "missing"
			}
			s := &Session{binding: approved.Binding{Reader: scopeReader{after}}, current: before, request: request, check: check}
			err = s.accept(context.Background(), before, transition{request: request, mutable: func(r inventory.Resource) bool { return r.ID == "a" }, verify: func(snapshot inventory.Snapshot) error {
				resource, _ := snapshot.Resource("a")
				if resource.PartitionTable != "gpt" || resource.Revision != "known-new-layout" {
					return errors.New("native layout not verified")
				}
				return nil
			}})
			if change == "expected" {
				if err != nil || s.check.Fingerprint == check.Fingerprint {
					t.Fatal(err, s.check)
				}
			} else {
				if err == nil || s.check.Fingerprint != check.Fingerprint {
					t.Fatal("unrelated change admitted", change, err)
				}
			}
		})
	}
}
func TestArrayModeDoesNotAuthorizeAnAdditionalMountDuringMemberChange(t *testing.T) {
	before, request := scopeFixture()
	request.Targets[0].Mode = "array"
	check, err := writeguard.Evaluate(before, request, true)
	if err != nil {
		t.Fatal(err)
	}
	after, _ := scopeFixture()
	after.Resources[0].Revision = "new-member-state"
	after.Resources[0].Mounts = []string{"/mnt/unconfirmed"}
	s := &Session{binding: approved.Binding{Reader: scopeReader{after}}, current: before, request: request, check: check}
	err = s.accept(context.Background(), before, transition{request: request, mutable: func(r inventory.Resource) bool { return r.ID == "a" }, verify: func(inventory.Snapshot) error { return nil }})
	if err == nil || !strings.Contains(err.Error(), "RAID_MOUNT_CHANGED") {
		t.Fatal(err)
	}
}

func TestVerifiedRecoveryDoesNotPermitAnotherWriteWhileRecoveryIsRunning(t *testing.T) {
	before, request := scopeFixture()
	request.Action = "raid/recover"
	request.Targets = []writeguard.Target{{ID: "array", Mode: "array"}, {ID: "b", Mode: "array"}}
	size := "1024000"
	array := inventory.Resource{Capacity: inventory.Capacity{BlockBytes: &size}, ID: "array", Kind: "md", CurrentPath: "/dev/md120", Parents: []string{"a"}, Identity: inventory.Identity{Key: "md:original", Reliable: true}, ReadState: inventory.Fresh, Revision: "before", Details: map[string]string{"mdActivityState": "fresh", "mdSyncAction": "idle", "mdLevel": "raid1", "mdLayout": "0", "mdRaidDevices": "2", "mdComponentKiB": "1000"}}
	before.Resources = append(before.Resources, array)
	check, err := writeguard.Evaluate(before, request, true)
	if err != nil {
		t.Fatal(err)
	}
	after, _ := scopeFixture()
	array.Parents = []string{"a", "b"}
	array.Revision = "verified-new-member"
	array.Details = map[string]string{"mdActivityState": "fresh", "mdSyncAction": "recover", "mdLevel": "raid1", "mdLayout": "0", "mdRaidDevices": "2", "mdComponentKiB": "1000"}
	after.Resources = append(after.Resources, array)
	s := &Session{binding: approved.Binding{Request: request, Reader: scopeReader{after}}, current: before, request: request, check: check}
	err = s.accept(context.Background(), before, transition{request: request, arrayID: "array", mutable: func(r inventory.Resource) bool { return r.ID == "array" }, verify: func(snapshot inventory.Snapshot) error {
		a, _ := snapshot.Resource("array")
		if !sameStrings(a.Parents, []string{"a", "b"}) {
			return errors.New("member set not verified")
		}
		return nil
	}})
	if err != nil {
		t.Fatal("completed recovery request was confused with background synchronization", err)
	}
	if _, err = s.before(context.Background(), false); err == nil || !strings.Contains(err.Error(), "MD_BUSY") {
		t.Fatal("post-verification relaxation leaked into a later write", err)
	}
}
