package inventory

import (
	"context"
	"testing"
)

func TestReadOnlyBindDoesNotMakeWritableFilesystemGloballyReadOnly(t *testing.T) {
	for _, tc := range []struct {
		name, mounts       string
		deviceRO, expected bool
	}{
		{"mixed", "1 0 8:16 / /mnt/data rw - ext4 /dev/sdb rw\n2 1 8:16 /private/view /mnt/data/private/ro ro - ext4 /dev/sdb rw\n", false, false},
		{"only-ro", "2 1 8:16 / /mnt/data ro - ext4 /dev/sdb ro\n", false, true},
		{"device-ro", "1 0 8:16 / /mnt/data rw - ext4 /dev/sdb rw\n", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ro := "false"
			if tc.deviceRO {
				ro = "true"
			}
			h := host(`{"blockdevices":[{"name":"sdb","kname":"sdb","path":"/dev/sdb","maj:min":"8:16","type":"disk","ro":` + ro + `,"size":1000000,"serial":"data","fstype":"ext4","uuid":"data-fs","fssize":800000}]}`)
			h.files["/proc/self/mountinfo"] = tc.mounts
			s := New(h).Snapshot(context.Background(), true)
			for _, kind := range []string{"disk", "filesystem"} {
				r := resource(t, s, "/dev/sdb", kind)
				if r.ReadOnly != tc.expected {
					t.Fatal(kind, r.ReadOnly, r.Details)
				}
			}
		})
	}
}
