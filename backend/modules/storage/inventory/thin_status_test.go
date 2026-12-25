package inventory

import (
	"context"
	"strings"
	"testing"
)

const goodThinStatus = "qs-apps: 0 1048576 thin-pool 3 418/4096 1024/8192 - rw discard_passdown error_if_no_space - 1024"

func TestEmptyLVPathRemainsEmpty(t *testing.T) {
	if got := (SystemHost{}).Resolve(""); got != "" {
		t.Fatal("inactive/internal LV path became current directory", got)
	}
}

func TestThinStatusRejectsUnknownFullAndBrokenStates(t *testing.T) {
	got, err := parseThinStatus(goodThinStatus)
	if err != nil || got["thinDataUsedBlocks"] != "1024" || got["thinMetadataLowWatermark"] != "1024" {
		t.Fatal(got, err)
	}
	for _, line := range []string{
		"qs-apps: 0 1048576 thin-pool Fail",
		strings.Replace(goodThinStatus, "418/4096", "4097/4096", 1),
		strings.Replace(goodThinStatus, "1024/8192", "0/0", 1),
		strings.Replace(goodThinStatus, "rw", "unknown", 1),
		strings.Replace(goodThinStatus, "error_if_no_space", "unrecognized", 1),
		strings.Replace(goodThinStatus, "thin-pool", "linear", 1),
	} {
		if _, err := parseThinStatus(line); err == nil {
			t.Fatal("accepted", line)
		}
	}
	full := strings.Replace(goodThinStatus, "rw", "out_of_data_space", 1)
	if got, err := parseThinStatus(full); err != nil || got["thinMode"] != "out_of_data_space" {
		t.Fatal(got, err)
	}
	ignored := strings.Replace(goodThinStatus, "discard_passdown", "ignore_discard", 1)
	if got, err := parseThinStatus(ignored); err != nil || got["thinDiscard"] != "ignore_discard" || got["thinMode"] != "rw" {
		t.Fatal("known disabled-discard status lost real metrics", got, err)
	}
}

func TestPoolKernelUUIDBindingAndFailedSampleRetainsHistory(t *testing.T) {
	h := host(`{"blockdevices":[{"name":"pv","kname":"sdb","path":"/dev/sdb","maj:min":"8:16","type":"disk","serial":"one","size":1073741824,"fstype":"LVM2_member","children":[{"name":"qs-apps","kname":"dm-2","path":"/dev/dm-2","maj:min":"253:2","type":"lvm","size":536870912}]}]}`)
	h.tools["lvm"] = true
	h.files["/sys/class/block/dm-2/dm/uuid"] = "LVM-vg1pool1-tpool"
	h.files["/sys/class/block/dm-2/dm/name"] = "qs-apps"
	h.outputs["pvs"] = `{"report":[{"pv":[{"pv_name":"/dev/sdb","pv_uuid":"pv1","vg_uuid":"vg1"}]}]}`
	h.outputs["vgs"] = `{"report":[{"vg":[{"vg_name":"qs","vg_uuid":"vg1","vg_size":"1069547520","vg_free":"499122176"}]}]}`
	h.outputs["lvs"] = `{"report":[{"lv":[{"lv_name":"apps","lv_uuid":"pool1","lv_path":"","vg_uuid":"vg1","lv_size":"536870912","segtype":"thin-pool","chunk_size":"65536","data_percent":"","metadata_percent":""}]}]}`
	h.outputs["dmsetup"] = goodThinStatus
	c := New(h)
	s := c.Snapshot(context.Background(), true)
	pool, ok := s.Resource("lv:pool1")
	if !ok || pool.CurrentPath != "/dev/dm-2" || pool.Details["thinStatusState"] != "fresh" || pool.Capacity.DataUsedPercent == nil || *pool.Capacity.DataUsedPercent != 12.5 {
		t.Fatalf("%+v", pool)
	}
	for _, r := range s.Resources {
		if r.Kind == "lv" && r.CurrentPath == "/dev/dm-2" {
			t.Fatal("duplicate kernel pool", r)
		}
	}
	h.files["/sys/class/block/dm-2/dm/uuid"] = "LVM-different-pool-tpool"
	s = c.Snapshot(context.Background(), true)
	pool, _ = s.Resource("lv:pool1")
	if pool.Details["thinStatusState"] != "stale" || pool.Capacity.DataUsedPercent == nil || *pool.Capacity.DataUsedPercent != 12.5 || sourceState(s, "thin-status:lv:pool1") == Fresh {
		t.Fatalf("%+v", pool)
	}
	for _, call := range h.calls {
		if strings.Contains(call, "activate") || strings.Contains(call, "lvchange") || strings.Contains(call, "dmsetup message") {
			t.Fatal("read changed pool", call)
		}
	}
}
