package raidmetadata

import (
	"strings"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
)

const example = `/dev/member:
Version : 1.2
Feature Map : 0x0
Array UUID : 11111111:22222222:33333333:44444444
Raid Level : raid1
Raid Devices : 2
Avail Dev Size : 522240 sectors (255 MiB)
Data Offset : 2048 sectors
State : clean
Device UUID : 12345678:22222222:33333333:44444444
Checksum : abcd - correct
Events : 23
Device Role : Active device 0
Array State : AA ('A' == active)
`

func resource(id string) inventory.Resource {
	size := "268435456"
	return inventory.Resource{ID: id, Kind: "disk", ReadState: inventory.Fresh, Identity: inventory.Identity{Key: "serial:" + id, Reliable: true}, Capacity: inventory.Capacity{BlockBytes: &size}, Details: map[string]string{"logicalSectorBytes": "512", "physicalSectorBytes": "4096"}}
}
func members(t *testing.T) []Member {
	t.Helper()
	a, e := ParseMember(resource("one"), example)
	if e != nil {
		t.Fatal(e)
	}
	b := a
	b.Resource = resource("two")
	b.Role = 1
	b.DeviceUUID = "87654321:22222222:33333333:44444444"
	return []Member{a, b}
}
func TestFullCleanEqualEventMembersQualify(t *testing.T) {
	list := members(t)
	g := Group{UUID: list[0].UUID, Members: list}
	Qualify(&g)
	if !g.Eligible {
		t.Fatal(g.Reasons)
	}
}
func TestMemberConflictsNeverBecomeForceRecovery(t *testing.T) {
	for _, kind := range []string{"missing", "old-events", "same-role", "same-device", "dirty", "readonly", "unreliable-usb", "4kn-mixed", "slightly-smaller", "bad-metadata"} {
		t.Run(kind, func(t *testing.T) {
			list := members(t)
			switch kind {
			case "missing":
				list = list[:1]
			case "old-events":
				list[1].Events = "22"
			case "same-role":
				list[1].Role = 0
			case "same-device":
				list[1].DeviceUUID = list[0].DeviceUUID
			case "dirty":
				list[1].Clean = false
			case "readonly":
				list[1].Resource.ReadOnly = true
			case "unreliable-usb":
				list[1].Resource.Identity.Reliable = false
			case "4kn-mixed":
				list[1].Resource.Details = map[string]string{"logicalSectorBytes": "4096"}
			case "slightly-smaller":
				size := "268434944"
				list[1].Resource.Capacity.BlockBytes = &size
			case "bad-metadata":
				list[1].Reason = "bad checksum"
			}
			g := Group{UUID: list[0].UUID, Members: list}
			Qualify(&g)
			if g.Eligible {
				t.Fatal("ineligible group accepted")
			}
		})
	}
}
func TestMalformedMetadataAndIncorrectChecksumRemainDifferent(t *testing.T) {
	if _, e := ParseMember(resource("one"), example+"Events : 24\n"); e == nil {
		t.Fatal("duplicate fact accepted")
	}
	m, e := ParseMember(resource("one"), strings.Replace(example, "abcd - correct", "abcd - expected ef00", 1))
	if e != nil || m.Reason == "" {
		t.Fatal(m, e)
	}
}
func TestReplacementUsesActualAvailableSectorsAndExistingBranch(t *testing.T) {
	m := members(t)[0]
	candidate := resource("replacement")
	size := "301989888"
	candidate.Capacity.BlockBytes = &size
	r := QualifyReplacement(candidate, replacementFacts(m), nil)
	if !r.Eligible || r.Branch != "new-member" || r.PhysicalSectorBytes != "4096" {
		t.Fatal(r)
	}
	size = "268435456"
	candidate.Capacity.BlockBytes = &size
	if r = QualifyReplacement(candidate, replacementFacts(m), nil); r.Eligible {
		t.Fatal("label-equivalent but actually smaller member accepted")
	}
	old := m
	r = QualifyReplacement(candidate, replacementFacts(m), &old)
	if !r.Eligible || r.Branch != "existing-member" {
		t.Fatal(r)
	}
	old.Events = "24"
	if r = QualifyReplacement(candidate, replacementFacts(m), &old); r.Eligible {
		t.Fatal("old-event conflict accepted")
	}
}

func TestOlderExistingDriverCompatibilityNeverPretendsNewRoleEvidence(t *testing.T) {
	m := members(t)[0]
	candidate := resource("old-disk")
	existing := resource("old-part")
	existing.Details["filesystemUUID"] = m.UUID
	for _, version := range []string{"0.90.00", "1.0", "1.1"} {
		r := LegacyExisting(candidate, replacementFacts(m), existing, version)
		if !r.Eligible || r.Branch != "existing-member" || len(r.Warnings) == 0 {
			t.Fatal(r)
		}
	}
	existing.Details["filesystemUUID"] = "aaaaaaaa:bbbbbbbb:cccccccc:dddddddd"
	if r := LegacyExisting(candidate, replacementFacts(m), existing, "0.90.00"); r.Eligible {
		t.Fatal("foreign member accepted")
	}
	if r := LegacyExisting(candidate, replacementFacts(m), existing, "unknown"); r.Eligible {
		t.Fatal("unknown driver accepted")
	}
}

func replacementFacts(m Member) ReplacementFacts {
	return ReplacementFacts{UUID: m.UUID, Level: m.Level, Devices: m.Devices, Component512: m.Component512, DataOffset512: m.DataOffset512, LogicalSectorBytes: m.Resource.Details["logicalSectorBytes"], Events: m.Events, RolesVerified: true}
}
func TestExistingMemberCloneCannotOccupyAnExistingRoleOrUUID(t *testing.T) {
	current := members(t)[0]
	facts := replacementFacts(current)
	facts.Members = []Member{current}
	incoming := current
	incoming.Resource = resource("cloned")
	candidate := resource("candidate")
	if r := QualifyReplacement(candidate, facts, &incoming); r.Eligible {
		t.Fatal("clone role/UUID admitted")
	}
	incoming.Role = 1
	incoming.DeviceUUID = "87654321:22222222:33333333:44444444"
	if r := QualifyReplacement(candidate, facts, &incoming); !r.Eligible {
		t.Fatal(r)
	}
	facts.RolesVerified = false
	if r := QualifyReplacement(candidate, facts, &incoming); r.Eligible {
		t.Fatal("unknown roles admitted")
	}
}
