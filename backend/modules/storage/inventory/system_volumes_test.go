package inventory

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
)

func TestCreatedVolumeIsUnattachedAndMismatchedFilesystemNeverReady(t *testing.T) {
	h := &geometryHost{fixtureHost: host(`{"blockdevices":[{"name":"sdb","kname":"sdb","path":"/dev/sdb","maj:min":"8:16","type":"disk","size":1073741824,"serial":"one","log-sec":512,"fstype":"LVM2_member","children":[{"name":"vol_one","kname":"dm-7","path":"/dev/dm-7","maj:min":"253:7","type":"lvm","size":67108864,"log-sec":512,"fstype":"ext4","uuid":"fs-one"}]}]}`)}
	h.tools["lvm"] = true
	h.outputs["uci"] = ""
	h.files["/sys/class/block/dm-7/dm/uuid"] = "LVM-vg1volume1"
	h.outputs["pvs"] = `{"report":[{"pv":[{"pv_name":"/dev/sdb","pv_uuid":"pv1","vg_uuid":"vg1"}]}]}`
	h.outputs["vgs"] = `{"report":[{"vg":[{"vg_name":"qs_one","vg_uuid":"vg1","vg_tags":"quickstart.one"}]}]}`
	h.outputs["lvs"] = `{"report":[{"lv":[{"lv_name":"apps","lv_uuid":"pool1","vg_uuid":"vg1","segtype":"thin-pool","lv_tags":"quickstart.one"},{"lv_name":"vol_one","lv_uuid":"volume1","vg_uuid":"vg1","segtype":"thin","pool_lv":"apps","lv_path":"/dev/dm-7","lv_size":"67108864","lv_tags":"quickstart.one"}]}]}`
	r := ownership.Registry{Version: 1, Pools: []ownership.Pool{{ID: "one", Source: ownership.Source{Key: "serial:one", Bytes: "1073741824", Sector: "512"}, Tag: "quickstart.one", VGName: "qs_one", PoolName: "apps", PVUUID: "pv1", VGUUID: "vg1", PoolUUID: "pool1", State: "ready"}}, Volumes: []ownership.Volume{{ID: "volume-one", PoolID: "one", UUID: "volume1", Name: "vol_one", Purpose: "docker", ReservationBytes: "67108864", FSUUID: "fs-one", State: "ready"}}}
	write := func() {
		raw, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		h.files[ownership.Path] = string(raw)
	}
	write()
	c := New(h)
	s := c.Snapshot(context.Background(), true)
	volume, ok := s.Resource("lv:volume1")
	if !ok || volume.Details["systemVolumeState"] != "unattached" || volume.Details["systemVolumePurpose"] != "docker" {
		t.Fatal(volume)
	}
	fs := resource(t, s, "/dev/dm-7", "filesystem")
	if !fs.Identity.Reliable || fs.Identity.Key != "lv:volume1" || len(fs.Parents) != 1 || fs.Parents[0] != "lv:volume1" {
		t.Fatal("filesystem not joined by LV UUID", fs)
	}
	r.Volumes[0].FSUUID = "another-filesystem"
	write()
	s = c.Snapshot(context.Background(), true)
	volume, _ = s.Resource("lv:volume1")
	if volume.Details["systemVolumeState"] != "needs-attention" {
		t.Fatal(volume)
	}
	r.Volumes[0].FSUUID = "fs-one"
	write()
	delete(h.outputs, "uci")
	s = c.Snapshot(context.Background(), true)
	volume, _ = s.Resource("lv:volume1")
	if volume.Details["systemVolumeState"] != "unknown" {
		t.Fatal("missing consumer facts treated as ready", volume)
	}
}
