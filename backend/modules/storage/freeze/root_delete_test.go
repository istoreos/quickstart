package freeze

import (
	"strings"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
)

func TestRootDeleteCannotSelectOriginForeignScopeOrCommands(t *testing.T) {
	pool := ownership.Pool{ID: "one", State: "ready", Source: ownership.Source{Key: "serial:owned", Bytes: "1073741824", Sector: "512"}, Tag: "quickstart.one", VGName: "qs_one", PoolName: "apps", PVUUID: "y0xPi0-W0kp-rocH-z6R1-BLQn-DLD0-tjTjq2", VGUUID: "3jcQW4-eN10-YgaM-hy5H-ekGg-lg0g-cKorzX", PoolUUID: "uqAfK5-Ry5C-UpY3-9JZa-QTqc-Kv9P-TpyJro"}
	volume := ownership.Volume{ID: "root", PoolID: pool.ID, State: "ready", Purpose: "generic", Initialization: "raw", Name: "vol_root", UUID: "1Cdxaq-otNg-GPDy-kMbp-pfEo-av2S-ZvTvk3", FSUUID: "33333333-3333-4333-8333-333333333333", ReservationBytes: "134217728"}
	root := ownership.SandboxRoot{Version: 1, Phase: "active", TaskID: strings.Repeat("b", 64), BeforeBootID: "11111111-1111-4111-8111-111111111111", ObservedBootID: "22222222-2222-4222-8222-222222222222", FirmwareID: strings.Repeat("c", 64), BaseUUID: "33333333-3333-4333-8333-333333333333", Pool: pool, Volume: volume, UpdatedAt: "2026-12-01T00:00:00Z"}
	r := RootDeleteRequest{RootSnapshotRequest: RootSnapshotRequest{SnapshotRequest: SnapshotRequest{Pool: pool, Volume: volume, PointID: strings.Repeat("a", 32), PVPath: "/dev/quickstart-lvm-owned/pv", Device: "253:7"}, Root: root}, SnapshotUUID: "lMpjjn-KmSm-4AE0-LviE-icOX-OWB8-yKE8BX", TaskID: strings.Repeat("e", 64)}
	if err := r.validate(); err != nil {
		t.Fatal(err)
	}
	wanted := "lvremove --yes --select lv_uuid=" + r.SnapshotUUID + "&&vg_uuid=" + pool.VGUUID + " --devices " + r.PVPath + " --nohints " + pool.VGName
	if actual := strings.Join(rootDeleteArgs(r), " "); actual != wanted || strings.Contains(actual, volume.Name) {
		t.Fatal(actual)
	}
	for _, change := range []string{"origin", "missing UUID", "selector injection", "missing task", "ordinary volume", "other root", "arbitrary device"} {
		changed := r
		switch change {
		case "origin":
			changed.SnapshotUUID = volume.UUID
		case "missing UUID":
			changed.SnapshotUUID = ""
		case "selector injection":
			changed.SnapshotUUID += "||lv_name=vol_root"
		case "missing task":
			changed.TaskID = ""
		case "ordinary volume":
			changed.Root.Volume.Initialization = "format"
		case "other root":
			changed.Root.Volume.UUID = "other"
		case "arbitrary device":
			changed.PVPath = "/dev/sda"
		}
		if err := changed.validate(); err == nil {
			t.Fatal(change)
		}
	}
}
