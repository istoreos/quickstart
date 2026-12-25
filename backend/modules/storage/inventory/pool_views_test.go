package inventory

import (
	"context"
	"testing"
)

func TestReadonlyPoolViewIsMergedByDMUUIDWithoutHidingOtherReadonlyVolumes(t *testing.T) {
	h := host(`{"blockdevices":[{"name":"sdb","kname":"sdb","path":"/dev/sdb","maj:min":"8:16","type":"disk","serial":"one","size":1073741824,"children":[{"name":"qs-apps-tpool","kname":"dm-2","path":"/dev/mapper/qs-apps-tpool","maj:min":"253:2","type":"lvm","size":536870912,"children":[{"name":"qs-apps","kname":"dm-3","path":"/dev/mapper/qs-apps","maj:min":"253:3","type":"lvm","ro":true,"size":536870912},{"name":"other","kname":"dm-4","path":"/dev/mapper/other","maj:min":"253:4","type":"lvm","ro":true,"size":1048576}]}]}]}`)
	h.tools["lvm"] = true
	for _, spec := range []struct{ kernel, uuid, name string }{{"dm-2", "LVM-vg1pool1-tpool", "qs-apps-tpool"}, {"dm-3", "LVM-vg1pool1-pool", "qs-apps"}, {"dm-4", "LVM-other", "other"}} {
		h.files["/sys/class/block/"+spec.kernel+"/dm/uuid"] = spec.uuid
		h.files["/sys/class/block/"+spec.kernel+"/dm/name"] = spec.name
	}
	h.outputs["pvs"] = `{"report":[{"pv":[{"pv_name":"/dev/sdb","pv_uuid":"pv1","vg_uuid":"vg1"}]}]}`
	h.outputs["vgs"] = `{"report":[{"vg":[{"vg_name":"qs","vg_uuid":"vg1"}]}]}`
	h.outputs["lvs"] = `{"report":[{"lv":[{"lv_name":"apps","lv_uuid":"pool1","vg_uuid":"vg1","segtype":"thin-pool","lv_size":"536870912"}]}]}`
	s := New(h).Snapshot(context.Background(), true)
	pool, ok := s.Resource("lv:pool1")
	if !ok || pool.CurrentPath != "/dev/dm-2" || pool.ReadOnly || pool.Details["poolViewPath"] != "/dev/mapper/qs-apps" {
		t.Fatalf("%+v", pool)
	}
	other := false
	for _, r := range s.Resources {
		if r.CurrentPath == "/dev/mapper/qs-apps" {
			t.Fatal("duplicate pool view", r)
		}
		if r.CurrentPath == "/dev/mapper/other" {
			other = true
			if !r.ReadOnly {
				t.Fatal("unrelated readonly flag lost")
			}
		}
	}
	if !other {
		t.Fatal("unknown readonly structure hidden")
	}
}
