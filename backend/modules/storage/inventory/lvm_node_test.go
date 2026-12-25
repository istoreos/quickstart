package inventory

import (
	"context"
	"errors"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/ext4info"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
)

type earlyNodeHost struct {
	*fixtureHost
	keys map[string]string
}

func (h earlyNodeHost) BlockDeviceKey(path string) string { return h.keys[path] }
func (h earlyNodeHost) Ext4Geometry(r Resource) (ext4info.Info, error) {
	if h.BlockDeviceKey(r.CurrentPath) != "253:7" {
		return ext4info.Info{}, errors.New("block node absent or changed")
	}
	return ext4info.Info{UUID: r.Identity.UUID, Bytes: 67108864, BlockBytes: 4096, State: 1}, nil
}

func TestLVMFilesystemUsesExistingVerifiedNodeBeforeUdev(t *testing.T) {
	for _, mode := range []string{"kernel-node", "mapper-only", "wrong-kernel-node", "no-matching-node"} {
		t.Run(mode, func(t *testing.T) {
			h := earlyNodeHost{fixtureHost: host(`{"blockdevices":[{"name":"sdb","kname":"sdb","path":"/dev/sdb","maj:min":"8:16","type":"disk","size":1073741824,"serial":"one","log-sec":512,"children":[{"name":"qs-vol","kname":"dm-7","path":"/dev/mapper/qs-vol","maj:min":"253:7","type":"lvm","size":67108864,"log-sec":512,"fstype":"ext4","uuid":"fs-one"}]}]}`), keys: map[string]string{"/dev/sdb": "8:16", "/dev/mapper/qs-vol": "253:7"}}
			h.tools["lvm"] = true
			h.files[ownership.Path] = `{"version":1,"pools":[],"volumes":[]}`
			h.files["/sys/class/block/dm-7/dm/uuid"] = "LVM-vg1volume1"
			h.outputs["pvs"] = `{"report":[{"pv":[{"pv_name":"/dev/sdb","pv_uuid":"pv1","vg_uuid":"vg1"}]}]}`
			h.outputs["vgs"] = `{"report":[{"vg":[{"vg_name":"qs","vg_uuid":"vg1"}]}]}`
			h.outputs["lvs"] = `{"report":[{"lv":[{"lv_name":"vol","lv_uuid":"volume1","vg_uuid":"vg1","segtype":"thin","lv_path":"/dev/mapper/qs-vol","lv_size":"67108864"}]}]}`
			want := "/dev/mapper/qs-vol"
			switch mode {
			case "kernel-node":
				h.keys["/dev/dm-7"] = "253:7"
				want = "/dev/dm-7"
			case "wrong-kernel-node":
				h.keys["/dev/dm-7"] = "253:8"
			case "no-matching-node":
				h.keys["/dev/mapper/qs-vol"] = "253:8"
				want = ""
			}
			s := New(h).Snapshot(context.Background(), true)
			lv, ok := s.Resource("lv:volume1")
			if !ok || lv.CurrentPath != want {
				t.Fatalf("node selection: path=%q want=%q", lv.CurrentPath, want)
			}
			fs := resource(t, s, want, "filesystem")
			if fs.Identity.UUID != "fs-one" || fs.Identity.Key != lv.Identity.Key || fs.CurrentPath != lv.CurrentPath || (fs.Details["ext4GeometryState"] == "fresh") != (want != "") {
				t.Fatal("filesystem identity or geometry mismatch", fs)
			}
		})
	}
}
