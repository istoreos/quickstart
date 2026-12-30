package writeguard

import (
	"strings"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
)

func unknownInitializeFixture() (inventory.Snapshot, Request) {
	s := snapshot()
	s.Capabilities = append(s.Capabilities, inventory.Capability{Feature: "partition", State: "ready"})
	s.UsageRevision = inventory.UsageRevision(s.UsageFacts)
	r := &s.Resources[0]
	r.Kind, r.Name, r.CurrentPath, r.Owner = "md", "md1", "/dev/md1", "unknown"
	r.Identity.UUID = "device-uuid"
	r.Details["mdActivityState"] = "fresh"
	r.Details["mdDegraded"] = "0"
	r.Details["mdSyncAction"] = "idle"
	r.Details["mdArrayState"] = "clean"
	proof := &UnknownInitialize{DeviceID: r.ID, EdgeDigest: strings.Repeat("a", 64)}
	return s, Request{Action: "unknown-initialize-gpt", Targets: []Target{{ID: r.ID, Mode: "erase"}}, Capabilities: []string{"partition"}, UnknownInitialize: proof}
}

func TestUnknownInitializeRequiresIdleUnownedUnpartitionedDevice(t *testing.T) {
	s, req := unknownInitializeFixture()
	before, err := Evaluate(s, req, true)
	if err != nil || len(before.LockKeys) != 1 || before.LockKeys[0] != s.Resources[0].ID {
		t.Fatalf("valid device rejected: %v %#v", err, before.LockKeys)
	}
	for name, change := range map[string]func(*inventory.Snapshot, *Request){
		"partition":  func(s *inventory.Snapshot, _ *Request) { s.Resources[0].Kind = "partition" },
		"degraded":   func(s *inventory.Snapshot, _ *Request) { s.Resources[0].Details["mdDegraded"] = "1" },
		"resync":     func(s *inventory.Snapshot, _ *Request) { s.Resources[0].Details["mdSyncAction"] = "resync" },
		"filesystem": func(s *inventory.Snapshot, _ *Request) { s.Resources[0].Filesystem = "ext4" },
		"gpt":        func(s *inventory.Snapshot, _ *Request) { s.Resources[0].PartitionTable = "gpt" },
		"mounted":    func(s *inventory.Snapshot, _ *Request) { s.Resources[0].Mounts = []string{"/mnt/md1"} },
		"holder": func(s *inventory.Snapshot, _ *Request) {
			s.Resources[0].Consumers = []inventory.Consumer{{ID: "holder:dm-0"}}
		},
		"owner":     func(s *inventory.Snapshot, _ *Request) { s.Resources[0].Owner = "incus" },
		"protected": func(s *inventory.Snapshot, _ *Request) { s.Resources[0].Protected = true },
		"child": func(s *inventory.Snapshot, _ *Request) {
			s.Resources = append(s.Resources, inventory.Resource{ID: "part", Kind: "partition", Parents: []string{s.Resources[0].ID}})
		},
		"reference": func(s *inventory.Snapshot, _ *Request) {
			s.UsageFacts = []inventory.UsageFact{{Kind: "fstab", Device: "/dev/md1"}}
			s.UsageRevision = inventory.UsageRevision(s.UsageFacts)
		},
		"wrong mode": func(_ *inventory.Snapshot, r *Request) { r.Targets[0].Mode = "mount" },
	} {
		t.Run(name, func(t *testing.T) {
			s, req := unknownInitializeFixture()
			change(&s, &req)
			if _, err := Evaluate(s, req, true); err == nil {
				t.Fatal("unsafe device admitted")
			}
		})
	}
	s.Resources[0].Revision = "changed"
	after, err := Evaluate(s, req, true)
	if err != nil || before.Fingerprint == after.Fingerprint {
		t.Fatalf("device revision not bound: %v", err)
	}
}

func TestUnknownInitializeDataDiskUsesSameConfirmationBoundary(t *testing.T) {
	s, req := unknownInitializeFixture()
	disk := &s.Resources[0]
	disk.Kind, disk.Name, disk.CurrentPath = "disk", "sdd", "/dev/sdd"
	disk.Identity.UUID = ""
	for _, key := range []string{"mdActivityState", "mdDegraded", "mdSyncAction", "mdArrayState"} {
		delete(disk.Details, key)
	}
	if _, err := Evaluate(s, req, true); err != nil {
		t.Fatalf("eligible data disk rejected: %v", err)
	}
	for name, change := range map[string]func(*inventory.Resource){
		"system":     func(r *inventory.Resource) { r.Owner = "system" },
		"foreign":    func(r *inventory.Resource) { r.Owner = "foreign" },
		"protected":  func(r *inventory.Resource) { r.Protected = true },
		"readonly":   func(r *inventory.Resource) { r.ReadOnly = true },
		"unreliable": func(r *inventory.Resource) { r.Identity.Reliable = false },
		"occupied":   func(r *inventory.Resource) { r.Consumers = []inventory.Consumer{{ID: "holder:dm-0"}} },
	} {
		t.Run(name, func(t *testing.T) {
			s, req := unknownInitializeFixture()
			r := &s.Resources[0]
			r.Kind, r.Name, r.CurrentPath = "disk", "sdd", "/dev/sdd"
			r.Identity.UUID = ""
			change(r)
			if _, err := Evaluate(s, req, true); err == nil {
				t.Fatal("unsafe physical disk admitted")
			}
		})
	}
}
