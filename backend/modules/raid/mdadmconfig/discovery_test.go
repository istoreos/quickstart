package mdadmconfig

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

func TestReadOnlyDiscoveryRetainsConfiguredInactiveArrayAndDistinctFailures(t *testing.T) {
	store := &fakeStore{arrays: []Array{{Device: "/dev/md0", UUID: uuid1}}, scanErr: errors.New("native scan failed"), uuidOutput: uuid2 + "\n" + uuid2}
	view := Discover(context.Background(), store)
	if view.Configured.State != "fresh" || len(view.Configured.Data) != 1 || view.Active.State != "failed" || view.Active.Error == "" || view.Members.State != "fresh" || len(view.Members.Data) != 1 {
		t.Fatal(view)
	}
	if !reflect.DeepEqual(store.events, []string{"current", "scan", "uuids"}) {
		t.Fatal("discovery attempted a write", store.events)
	}
}
func TestReadOnlyDiscoveryMalformedMembersAndEmptyScanAreNotBothHealthyEmpty(t *testing.T) {
	store := &fakeStore{uuidOutput: "invalid-uuid"}
	view := Discover(context.Background(), store)
	if view.Active.State != "fresh" || len(view.Active.Data) != 0 || view.Members.State != "failed" || len(view.Members.Data) != 0 {
		t.Fatal(view)
	}
}
