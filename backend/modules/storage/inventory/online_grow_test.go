package inventory

import (
	"context"
	"testing"
)

func TestEXT4OnlineGrowIsIndependentFromMkfsAndChecksActualKernelFeature(t *testing.T) {
	for _, test := range []struct {
		name                        string
		resize                      bool
		filesystems, feature, state string
	}{
		{"mkfs-only", false, "ext4\n", "supported\n", "missing"},
		{"tool-only", true, "nodev sysfs\n", "supported\n", "unknown"},
		{"feature-unknown", true, "ext4\n", "", "error"},
		{"feature-unvalidated", true, "ext4\n", "not verified\n", "unknown"},
		{"ready", true, "ext4\n", "supported\n", "ready"},
	} {
		t.Run(test.name, func(t *testing.T) {
			h := host(`{"blockdevices":[]}`)
			h.tools["mkfs.ext4"] = true
			h.tools["resize2fs"] = test.resize
			h.files["/proc/filesystems"] = test.filesystems
			if test.feature != "" {
				h.files["/sys/fs/ext4/features/meta_bg_resize"] = test.feature
			}
			s := New(h).Snapshot(context.Background(), true)
			if !s.Has("ext4") {
				t.Fatal("ordinary format was coupled to online grow")
			}
			found := false
			for _, cap := range s.Capabilities {
				if cap.Feature == "ext4-online-grow" {
					found = true
					if cap.State != test.state {
						t.Fatalf("%+v", cap)
					}
				}
			}
			if !found {
				t.Fatal("missing independent online grow capability")
			}
		})
	}
}
