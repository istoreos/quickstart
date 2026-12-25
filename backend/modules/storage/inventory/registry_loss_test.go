package inventory

import (
	"context"
	"os"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
)

type registryReadHost struct {
	*fixtureHost
	reads int
}

func (h *registryReadHost) ReadFile(path string) ([]byte, error) {
	if path == ownership.Path {
		h.reads++
		if raw, ok := h.files[path]; ok {
			return []byte(raw), nil
		}
		return nil, os.ErrNotExist
	}
	return h.fixtureHost.ReadFile(path)
}

func TestSystemRegistryIsSampledOnceAndMissingIsDistinctFromEmpty(t *testing.T) {
	for _, tc := range []struct {
		name  string
		raw   string
		state State
	}{
		{"missing", "", Unavailable},
		{"explicit empty", `{"version":1,"pools":[],"volumes":[]}`, Fresh},
		{"corrupt", `{`, Unavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := &registryReadHost{fixtureHost: host(`{"blockdevices":[]}`)}
			if tc.raw != "" {
				h.files[ownership.Path] = tc.raw
			}
			s := New(h).Snapshot(context.Background(), true)
			if h.reads != 1 || sourceState(s, "system-ownership") != tc.state || sourceState(s, "system-volumes") != tc.state {
				t.Fatalf("reads=%d sources=%+v", h.reads, s.Sources)
			}
		})
	}
}

func TestInvalidRegistryCannotVerifyPartiallyDecodedPool(t *testing.T) {
	h := host(`{"blockdevices":[{"name":"sdb","kname":"sdb","path":"/dev/sdb","maj:min":"8:16","type":"disk","serial":"one","size":1073741824,"log-sec":512,"fstype":"LVM2_member"}]}`)
	h.tools["lvm"] = true
	h.outputs["pvs"] = `{"report":[{"pv":[{"pv_name":"/dev/sdb","pv_uuid":"pv1","vg_uuid":"vg1"}]}]}`
	h.outputs["vgs"] = `{"report":[{"vg":[{"vg_name":"qs_one","vg_uuid":"vg1","vg_tags":"quickstart.one"}]}]}`
	h.outputs["lvs"] = `{"report":[{"lv":[{"lv_name":"apps","lv_uuid":"pool1","vg_uuid":"vg1","segtype":"thin-pool","lv_tags":"quickstart.one"}]}]}`
	h.files[ownership.Path] = `{"version":2,"pools":[{"id":"one","source":{"key":"serial:one","bytes":"1073741824","sector":"512"},"tag":"quickstart.one","vgName":"qs_one","poolName":"apps","pvUUID":"pv1","vgUUID":"vg1","poolUUID":"pool1","state":"ready"}],"volumes":[]}`
	s := New(h).Snapshot(context.Background(), true)
	vg, ok := s.Resource("vg:vg1")
	if !ok || vg.Details["systemOwnershipState"] == "verified" || sourceState(s, "system-ownership") == Fresh {
		t.Fatalf("invalid registry verified an on-disk pool: %+v sources=%+v", vg, s.Sources)
	}
}

func TestMissingRegistryAndListDoNotAdoptExistingLVM(t *testing.T) {
	h := host(`{"blockdevices":[{"name":"sdb","kname":"sdb","path":"/dev/sdb","maj:min":"8:16","type":"disk","serial":"one","size":1073741824,"log-sec":512,"fstype":"LVM2_member"}]}`)
	h.tools["lvm"] = true
	h.outputs["pvs"] = `{"report":[{"pv":[{"pv_name":"/dev/sdb","pv_uuid":"pv1","vg_uuid":"vg1"}]}]}`
	h.outputs["vgs"] = `{"report":[{"vg":[{"vg_name":"qs_1021608300bb7d6cdc2e73c2","vg_uuid":"vg1","vg_tags":"quickstart.1021608300bb7d6cdc2e73c2"}]}]}`
	h.outputs["lvs"] = `{"report":[{"lv":[{"lv_name":"apps","lv_uuid":"pool1","vg_uuid":"vg1","segtype":"thin-pool","lv_tags":"quickstart.one"}]}]}`
	s := New(&registryReadHost{fixtureHost: h}).Snapshot(context.Background(), true)
	vg, ok := s.Resource("vg:vg1")
	if !ok || vg.Owner == "system" || vg.Details["systemOwnershipState"] == "verified" || sourceState(s, "system-ownership") == Fresh {
		t.Fatalf("missing registry adopted an on-disk VG: %+v sources=%+v", vg, s.Sources)
	}
}
