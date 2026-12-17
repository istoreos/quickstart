package service

import "testing"

func TestSmartHotplugVirtualEventsDoNotAcquireStorageWriter(t *testing.T) {
	for _, device := range []string{"dm-29", "loop38", "loop38p1", "sda1", "sdzz128", "hdb4", "vda3", "xvda1", "nvme0n1p128", "nvme12n30p9", "mmcblk0p1"} {
		if smartHotplugNeedsReload(device, "block") {
			t.Fatal(device, "non-candidate event would run a full SMART reload under the global writer lease")
		}
	}
	for _, device := range []string{"sda", "sdaa", "hdb", "vda", "xvda", "nvme0n1", "nvme12n30", "mmcblk0", "mmcblk0boot0", "md0", "unknown1", ""} {
		if !smartHotplugNeedsReload(device, "block") {
			t.Fatal(device, "physical/manual refresh changed")
		}
	}
	if !smartHotplugNeedsReload("nvme0n1p128", "") || !smartHotplugNeedsReload("dm-29", "other") {
		t.Fatal("non-block/manual invocation changed")
	}
}
