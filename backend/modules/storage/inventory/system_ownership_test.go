package inventory

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
)

func TestSystemOwnershipRequiresRootRecordUUIDSourceRangeAndTags(t *testing.T) {
	for _, tc := range []struct {
		name     string
		mutate   func(*ownership.Registry, *fixtureHost)
		verified bool
		owner    string
	}{
		{"verified despite Incus unavailable", func(*ownership.Registry, *fixtureHost) {}, true, "system"},
		{"same name other PV", func(r *ownership.Registry, h *fixtureHost) { r.Pools[0].PVUUID = "different" }, false, "unknown"},
		{"source changed", func(r *ownership.Registry, h *fixtureHost) { r.Pools[0].Source.Key = "serial:other" }, false, "unknown"},
		{"anonymous registered source after reboot", func(r *ownership.Registry, h *fixtureHost) {
			h.blocks = strings.ReplaceAll(h.blocks, `"serial":"one",`, "")
			h.resolved = map[string]string{"/sys/class/block/sdb": "/sys/devices/pci0000:00/host1/block/sdb"}
			h.files["/proc/sys/kernel/random/boot_id"] = identityBoot
			h.files["/sys/class/block/sdb/diskseq"] = "11"
			r.Pools[0].Source.Key = "boot:f3429b87-f81b-4f98-92fa-38b52981b6df:5:8:16"
		}, true, "system"},
		{"duplicate PV even in another VG", func(r *ownership.Registry, h *fixtureHost) {
			h.outputs["pvs"] = `{"report":[{"pv":[{"pv_name":"/dev/sdb","pv_uuid":"pv1","vg_uuid":"vg1"},{"pv_name":"/dev/sdc","pv_uuid":"pv1","vg_uuid":"another"}]}]}`
		}, false, "unknown"},
		{"size changed", func(r *ownership.Registry, h *fixtureHost) { r.Pools[0].Source.Bytes = "536870912" }, false, "unknown"},
		{"tag changed", func(r *ownership.Registry, h *fixtureHost) { r.Pools[0].Tag = "quickstart.other" }, false, "unknown"},
		{"pool UUID changed", func(r *ownership.Registry, h *fixtureHost) { r.Pools[0].PoolUUID = "other" }, false, "unknown"},
		{"Incus ownership wins", func(r *ownership.Registry, h *fixtureHost) {
			h.outputs["incus"] = `[{"driver":"lvm","config":{"lvm.vg_name":"qs_one"}}]`
		}, true, "incus"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := host(`{"blockdevices":[{"name":"sdb","kname":"sdb","path":"/dev/sdb","maj:min":"8:16","type":"disk","serial":"one","size":1073741824,"log-sec":512,"fstype":"LVM2_member"}]}`)
			h.tools["lvm"] = true
			h.outputs["pvs"] = `{"report":[{"pv":[{"pv_name":"/dev/sdb","pv_uuid":"pv1","vg_uuid":"vg1"}]}]}`
			h.outputs["vgs"] = `{"report":[{"vg":[{"vg_name":"qs_one","vg_uuid":"vg1","vg_tags":"quickstart.one"}]}]}`
			h.outputs["lvs"] = `{"report":[{"lv":[{"lv_name":"apps","lv_uuid":"pool1","vg_uuid":"vg1","segtype":"thin-pool","lv_tags":"quickstart.one"}]}]}`
			r := ownership.Registry{Version: 1, Pools: []ownership.Pool{{ID: "one", Source: ownership.Source{Key: "serial:one", Bytes: "1073741824", Sector: "512"}, Tag: "quickstart.one", VGName: "qs_one", PoolName: "apps", PVUUID: "pv1", VGUUID: "vg1", PoolUUID: "pool1", State: "ready"}}, Volumes: []ownership.Volume{}}
			tc.mutate(&r, h)
			raw, err := json.Marshal(r)
			if err != nil {
				t.Fatal(err)
			}
			h.files[ownership.Path] = string(raw)
			s := New(h).Snapshot(context.Background(), true)
			vg, ok := s.Resource("vg:vg1")
			if !ok || vg.Owner != tc.owner || (vg.Details["systemOwnershipState"] == "verified") != tc.verified {
				t.Fatalf("%+v", vg)
			}
		})
	}
}
