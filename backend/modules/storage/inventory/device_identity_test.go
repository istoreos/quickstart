package inventory

import (
	"context"
	"strings"
	"testing"
)

const identityBoot = "f3429b87-f81b-4f98-92fa-38b52981b6de"

func instanceHost() *fixtureHost {
	h := host(`{"blockdevices":[{"name":"sdc","kname":"sdc","path":"/dev/sdc","maj:min":"8:32","type":"disk","size":134217728,"log-sec":512,"children":[{"name":"sdc1","kname":"sdc1","path":"/dev/sdc1","maj:min":"8:33","type":"part","size":33554432,"log-sec":512,"partuuid":"f3429b87-f81b-4f98-92fa-38b52981b6df","fstype":"ext4","uuid":"retained-fs"}]}]}`)
	h.files["/proc/sys/kernel/random/boot_id"] = identityBoot
	h.files["/sys/class/block/sdc/diskseq"] = "11\n"
	h.resolved = map[string]string{"/sys/class/block/sdc": "/sys/devices/pci0000:00/host1/block/sdc"}
	return h
}

func TestNativeDiskInstanceIdentityAndInheritance(t *testing.T) {
	h := instanceHost()
	s := New(h).Snapshot(context.Background(), true)
	disk := resource(t, s, "/dev/sdc", "disk")
	if !disk.Identity.Reliable || disk.Identity.Key != "boot:"+identityBoot+":11:8:32" {
		t.Fatalf("complete native instance did not qualify: %+v", disk.Identity)
	}
	for _, kind := range []string{"partition", "filesystem"} {
		r := resource(t, s, "/dev/sdc1", kind)
		if !r.Identity.Reliable || !strings.HasPrefix(r.Identity.Key, disk.ID+":") {
			t.Fatalf("%s did not inherit verified parent: %+v", kind, r.Identity)
		}
	}
	for _, change := range []struct{ path, value string }{
		{"/sys/class/block/sdc/diskseq", "12"},
		{"/proc/sys/kernel/random/boot_id", "f3429b87-f81b-4f98-92fa-38b52981b6df"},
	} {
		h.files[change.path] = change.value
		fresh := resource(t, New(h).Snapshot(context.Background(), true), "/dev/sdc", "disk")
		if fresh.ID == disk.ID || fresh.Identity.Key == disk.Identity.Key {
			t.Fatal("replacement/reboot retained old instance authority")
		}
	}
}

func TestInstanceIdentityNeverRepairsMissingFactsOrDuplicateHardware(t *testing.T) {
	for _, missing := range []string{"/proc/sys/kernel/random/boot_id", "/sys/class/block/sdc/diskseq"} {
		t.Run(missing, func(t *testing.T) {
			h := instanceHost()
			delete(h.files, missing)
			if resource(t, New(h).Snapshot(context.Background(), true), "/dev/sdc", "disk").Identity.Reliable {
				t.Fatal("missing kernel instance qualified")
			}
		})
	}
	h := instanceHost()
	h.blocks = strings.ReplaceAll(h.blocks, `"type":"disk"`, `"type":"loop"`)
	if resource(t, New(h).Snapshot(context.Background(), true), "/dev/sdc", "disk").Identity.Reliable {
		t.Fatal("unregistered loop promoted by native-disk fallback")
	}
	h = instanceHost()
	h.resolved["/sys/class/block/sdc"] = "/sys/devices/virtual/block/nbd0"
	if resource(t, New(h).Snapshot(context.Background(), true), "/dev/sdc", "disk").Identity.Reliable {
		t.Fatal("virtual/remappable backend promoted by native fallback")
	}
	h = instanceHost()
	h.blocks = `{"blockdevices":[{"name":"sdc","kname":"sdc","path":"/dev/sdc","maj:min":"8:32","type":"disk","size":134217728,"log-sec":512,"serial":"duplicate"},{"name":"sdd","kname":"sdd","path":"/dev/sdd","maj:min":"8:48","type":"disk","size":134217728,"log-sec":512,"serial":"duplicate"}]}`
	h.files["/sys/class/block/sdd/diskseq"] = "12"
	s := New(h).Snapshot(context.Background(), true)
	for _, path := range []string{"/dev/sdc", "/dev/sdd"} {
		if r := resource(t, s, path, "disk"); r.Identity.Reliable || r.Identity.Reason != "DUPLICATE_IDENTITY" {
			t.Fatal("duplicate hardware must not silently fall back", r.Identity)
		}
	}
}

func TestHardwareIdentityKeepsPriorityWithKernelInstanceProof(t *testing.T) {
	for _, tc := range []struct{ extra, key string }{
		{`"serial":"original",`, "serial:original"},
		{`"serial":"original","wwn":"original-wwn",`, "wwn:original-wwn"},
	} {
		h := instanceHost()
		h.blocks = strings.Replace(h.blocks, `"type":"disk",`, `"type":"disk",`+tc.extra, 1)
		disk := resource(t, New(h).Snapshot(context.Background(), true), "/dev/sdc", "disk")
		if !disk.Identity.Reliable || disk.Identity.Key != tc.key || disk.Identity.Scope != "" || disk.Identity.BootID != identityBoot || disk.Identity.DiskSequence != "11" {
			t.Fatal("hardware identity lost priority/current instance proof", disk.Identity)
		}
		delete(h.files, "/sys/class/block/sdc/diskseq")
		disk = resource(t, New(h).Snapshot(context.Background(), true), "/dev/sdc", "disk")
		if !disk.Identity.Reliable || disk.Identity.Key != tc.key || disk.Identity.Scope != "" {
			t.Fatal("existing hardware behavior requires a newly introduced kernel feature", disk.Identity)
		}
	}
}
