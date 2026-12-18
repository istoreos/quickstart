package hotplug

import (
	"errors"
	"strings"
	"testing"
)

func TestHotplugDelayedRemoveCannotUnmountReplacementLV(t *testing.T) {
	// Actual VM trace: remove seq 4911/4913 was delivered while dm-39 already
	// exposed the newly created Incus LV. No registry, mount or sysfs lookup can
	// reconstruct the removed mapping from that name; block must not run.
	for _, action := range []string{"remove"} {
		for _, device := range []string{"dm-39", "dm-0"} {
			skip, err := Suppress(action, device, func(string) ([]byte, error) {
				t.Fatal("late remove must not reinterpret the replacement device")
				return nil, nil
			}, func() ([]string, error) { t.Fatal("remove must not wait for owner metadata"); return nil, nil })
			if err != nil || !skip {
				t.Fatalf("%s/%s: skip=%v err=%v", action, device, skip, err)
			}
		}
	}
}

func TestHotplugOwnershipAndLegacyBoundaries(t *testing.T) {
	const vg = "OJ8QoQ-E10k-bSE7-023X-ZOWn-iszN-hWBVj0"
	const owned = "LVM-OJ8QoQE10kbSE7023XZOWniszNhWBVj0gTbfo9kPodafBDVf9BVxUIT0X782hrZY"
	for _, tc := range []struct {
		name, action, device, uuid string
		vgs                        []string
		readErr, storeErr          error
		skip, fail                 bool
	}{
		{name: "plain ext4 add", action: "add", device: "sda1"},
		{name: "plain ext4 remove", action: "remove", device: "nvme0n1p2"},
		{name: "raid add", action: "add", device: "md101"},
		{name: "raid remove", action: "remove", device: "md102"},
		{name: "incus add", action: "add", device: "dm-39", uuid: owned, vgs: []string{vg}, skip: true},
		{name: "pool internal add", action: "add", device: "dm-39", uuid: owned + "-tpool", vgs: []string{vg}, skip: true},
		{name: "external lvm add", action: "add", device: "dm-39", uuid: owned, vgs: []string{strings.Repeat("a", 32)}},
		{name: "unregistered lvm add", action: "add", device: "dm-39", uuid: owned},
		{name: "other dm add", action: "add", device: "dm-39", uuid: "CRYPT-LUKS2-other"},
		{name: "gone add", action: "add", device: "dm-39", readErr: errors.New("gone"), skip: true, fail: true},
		{name: "empty identity", action: "add", device: "dm-39", skip: true, fail: true},
		{name: "bad registry", action: "add", device: "dm-39", uuid: owned, storeErr: errors.New("corrupt"), skip: true, fail: true},
		{name: "bad registered id", action: "add", device: "dm-39", uuid: owned, vgs: []string{"vg-name"}, skip: true, fail: true},
		{name: "bad lvm id", action: "add", device: "dm-39", uuid: "LVM-short", skip: true, fail: true},
		{name: "bad sysfs identity", action: "add", device: "dm-39", uuid: owned + "\nother", skip: true, fail: true},
		{name: "bad path", action: "add", device: "dm-1/../../sda", skip: true, fail: true},
		{name: "bad dm name", action: "add", device: "dm-x", skip: true, fail: true},
		{name: "change has no legacy action", action: "change", device: "dm-39", skip: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			skip, err := Suppress(tc.action, tc.device, func(path string) ([]byte, error) {
				if path != "/sys/class/block/dm-39/dm/uuid" {
					t.Fatalf("unexpected path %q", path)
				}
				return []byte(tc.uuid + "\n"), tc.readErr
			}, func() ([]string, error) { return tc.vgs, tc.storeErr })
			if skip != tc.skip || (err != nil) != tc.fail {
				t.Fatalf("skip=%v err=%v", skip, err)
			}
		})
	}
}
