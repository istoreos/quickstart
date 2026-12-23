package hostapp

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/appvolume"
)

func TestLightHostPoolPublishesItsOwnVGWithoutReplacingSystemList(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "quickstart-host-vg-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	list := filepath.Join(dir, "hostapp-vgs.list")
	systemList := filepath.Join(dir, "system-vgs.list")
	if err := os.WriteFile(systemList, []byte("AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA\n"), 0600); err != nil {
		t.Fatal(err)
	}
	store := Store{Path: filepath.Join(dir, "lighthost.json"), VGListPath: list}
	state := State{Version: 1, Phase: "preparing", Management: appvolume.Binding{ResourceID: "disk", Identity: "device", UUID: "fs", Ancestry: []string{"disk"}, MountPoint: "/mnt/host", MountRoot: "/", Path: "/mnt/host/data"}, Pool: &Pool{Name: "apps", SourceID: "disk", Identity: "device", PVUUID: "pv", VGUUID: "BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB", VGName: "host", ThinUUID: "thin"}}
	raw, err := store.Save(state, nil)
	if err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(list)
	if err != nil || string(content) != "BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB\n" {
		t.Fatal("host VG missing", string(content), err)
	}
	state.Pool = nil
	if _, err = store.Save(state, raw); err != nil {
		t.Fatal(err)
	}
	content, err = os.ReadFile(list)
	if err != nil || len(content) != 0 {
		t.Fatal("retired host VG remained", string(content), err)
	}
	content, err = os.ReadFile(systemList)
	if err != nil || string(content) != "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA\n" {
		t.Fatal("host update changed system ownership", string(content), err)
	}
}
