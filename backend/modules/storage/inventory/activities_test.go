package inventory

import (
	"context"
	"os"
	"testing"
)

type activityHost struct {
	*fixtureHost
	syncError error
}

func TestMDRevisionBindsConfiguredMemberCountWithoutBindingLiveProgress(t *testing.T) {
	h := host(`{"blockdevices":[{"name":"md0","kname":"md0","path":"/dev/md0","maj:min":"9:0","type":"raid1","size":100663296,"log-sec":512}]}`)
	for field, value := range map[string]string{"uuid": "11111111:22222222:33333333:44444444", "level": "raid1", "raid_disks": "2", "component_size": "196608", "sync_action": "idle", "sync_completed": "none"} {
		h.files["/sys/class/block/md0/md/"+field] = value
	}
	collector := New(h)
	initial := resource(t, collector.Snapshot(context.Background(), true), "/dev/md0", "md")
	h.files["/sys/class/block/md0/md/raid_disks"] = "3"
	changed := resource(t, collector.Snapshot(context.Background(), true), "/dev/md0", "md")
	if changed.Revision == initial.Revision {
		t.Fatal("RAID1 member-count change was invisible at unchanged byte capacity")
	}
	h.files["/sys/class/block/md0/md/sync_completed"] = "15 / 100"
	progress := resource(t, collector.Snapshot(context.Background(), true), "/dev/md0", "md")
	if progress.Revision != changed.Revision {
		t.Fatal("live progress unnecessarily invalidated the layout commitment")
	}
}

func TestLinearMappingNeedsActualMDIdentityBeforeBecomingAnArray(t *testing.T) {
	for _, isMD := range []bool{true, false} {
		h := host(`{"blockdevices":[{"name":"md120","kname":"md120","path":"/dev/md120","maj:min":"9:120","type":"linear","size":100663296,"log-sec":512}]}`)
		if isMD {
			h.files["/sys/class/block/md120/md/uuid"] = "11111111:22222222:33333333:44444444"
			h.files["/sys/class/block/md120/md/level"] = "linear"
		}
		snapshot := New(h).Snapshot(context.Background(), true)
		found := false
		for _, r := range snapshot.Resources {
			if r.CurrentPath == "/dev/md120" && r.Kind == "md" {
				found = true
			}
		}
		if found != isMD {
			t.Fatal(isMD, snapshot.Resources)
		}
	}
}

func (h activityHost) ReadFile(path string) ([]byte, error) {
	if path == "/sys/class/block/md120/md/sync_action" {
		return nil, h.syncError
	}
	return h.fixtureHost.ReadFile(path)
}
func TestNoSyncAttributeIsOnlyKnownForActiveNonredundantLevels(t *testing.T) {
	for _, sample := range []struct {
		level, state string
		err          error
		known        bool
	}{
		{"linear", "active", os.ErrNotExist, true}, {"raid0", "clean", os.ErrNotExist, true}, {"raid1", "active", os.ErrNotExist, false}, {"raid0", "inactive", os.ErrNotExist, false}, {"linear", "active", os.ErrPermission, false},
	} {
		h := host("")
		h.files["/sys/class/block/md120/md/level"] = sample.level
		h.files["/sys/class/block/md120/md/array_state"] = sample.state
		collector := New(activityHost{h, sample.err})
		snapshot := Snapshot{Resources: []Resource{{ID: "array", Kind: "md", Details: map[string]string{"kernelName": "md120"}}}}
		collector.activities(&snapshot)
		details := snapshot.Resources[0].Details
		if (details["mdActivityState"] == "fresh") != sample.known {
			t.Fatal(sample, details)
		}
		if sample.known && (details["mdSyncAction"] != "idle" || details["mdSyncSupported"] != "false") {
			t.Fatal(sample, details)
		}
	}
}
