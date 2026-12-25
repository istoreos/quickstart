package raidexec

import (
	"strings"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/approved"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
)

func TestGlobalRecoveryCannotSilentlyIncludeNewUnapprovedMember(t *testing.T) {
	before, request := scopeFixture()
	before.Resources[0].Filesystem = "linux_raid_member"
	request.Action = "raid/autofix"
	request.Targets = []writeguard.Target{{ID: "a", Mode: "array"}}
	check, err := writeguard.Evaluate(before, request, true)
	if err != nil {
		t.Fatal(err)
	}
	binding := approved.Binding{Request: request, Check: check}
	if err = configScope(binding, raidConfigSet(before), before); err != nil {
		t.Fatal(err)
	}
	after := before
	after.Resources = append([]inventory.Resource{}, before.Resources...)
	after.Resources[1].Filesystem = "linux_raid_member"
	// The ordinary target fingerprint does not include this unrelated new disk.
	ordinary, err := writeguard.Evaluate(after, request, true)
	if err != nil || ordinary.Fingerprint != check.Fingerprint {
		t.Fatal("fixture must exercise a newly discovered resource", err)
	}
	if err = configScope(binding, raidConfigSet(before), after); err == nil || !strings.Contains(err.Error(), "RAID_DISCOVERY_CHANGED") {
		t.Fatal(err)
	}
}

func TestGlobalRecoveryDetectsDisappearedMemberAndLayoutChanges(t *testing.T) {
	for _, change := range []string{"missing", "layout", "application", "capability"} {
		t.Run(change, func(t *testing.T) {
			before, request := scopeFixture()
			before.Resources[0].Filesystem = "linux_raid_member"
			request.Action = "raid/autofix"
			request.Targets = []writeguard.Target{{ID: "a", Mode: "array"}}
			check, err := writeguard.Evaluate(before, request, true)
			if err != nil {
				t.Fatal(err)
			}
			after := before
			after.Resources = append([]inventory.Resource{}, before.Resources...)
			after.Capabilities = append([]inventory.Capability{}, before.Capabilities...)
			switch change {
			case "missing":
				after.Resources = after.Resources[1:]
			case "layout":
				after.Resources[0].Revision = "external-layout"
			case "application":
				after.Resources[0].Consumers = []inventory.Consumer{{ID: "app:docker"}}
			case "capability":
				after.Capabilities[0].State = "missing"
			}
			if err = configScope(approved.Binding{Request: request, Check: check}, raidConfigSet(before), after); err == nil {
				t.Fatal("changed recovery scope accepted")
			}
		})
	}
}
