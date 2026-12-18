package recovery

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/freeze"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"github.com/istoreos/quickstart/backend/modules/storage/sandboxboot"
)

func rootPointFixture() SystemPoint {
	p := ownership.Pool{ID: "one", State: "ready", Source: ownership.Source{Key: "serial:physical", Bytes: "1073741824", Sector: "512"}, Tag: "quickstart.one", VGName: "qs_one", PoolName: "apps", PVUUID: "pv-one", VGUUID: "vg-one", PoolUUID: "pool-one"}
	v := ownership.Volume{ID: "root", PoolID: p.ID, State: "ready", Purpose: "generic", Initialization: "raw", Name: "vol_root", UUID: "root-volume", FSUUID: "33333333-3333-4333-8333-333333333333", ReservationBytes: "134217728"}
	return SystemPoint{Point: Point{ID: strings.Repeat("a", 32), Owner: "system", SourceID: v.ID, State: "preparing", Consistency: "unknown", Scope: "root_overlay"}, Pool: p, Volume: v, TaskKey: "original-task-key", FreezeState: "held", FreezeMethod: "lvm", FreezeBootID: "11111111-1111-4111-8111-111111111111", FreezeMount: "/ext_overlay", FreezeDevice: "253:7", FreezeInode: 42, Root: &RootPointInfo{TaskID: strings.Repeat("b", 64), Base: sandboxboot.BaseIdentity{Version: 1, FirmwareID: strings.Repeat("c", 64), BaseUUID: "22222222-2222-4222-8222-222222222222", Digest: strings.Repeat("d", 64), Objects: 1}}}
}

func TestRootPointStoreRejectsCrossOwnerScopesBeforeWriting(t *testing.T) {
	dir, err := os.MkdirTemp("/dev/shm", "qs-root-points-test-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "root-points.json")
	root := NewRootSystemPoints(nil, freeze.Native{})
	root.Path = path
	r := rootPointFixture()
	if err := root.save(r); err != nil {
		t.Fatal(err)
	}
	stored, raw, err := root.load()
	if err != nil || len(stored.Records) != 1 {
		t.Fatal(stored, err)
	}
	claims, err := ownership.RootPointClaims(raw)
	if err != nil || len(claims) != 1 || claims[0].FreezeState != "held" || claims[0].Volume.UUID != r.Volume.UUID {
		t.Fatal(claims, err)
	}
	ordinary := SystemPoints{Path: path}
	if _, _, err = ordinary.load(); err == nil {
		t.Fatal("generic provider adopted a root point")
	}
	for _, change := range []string{"ordinary-scope", "missing-base", "bad-task", "loop", "missing-freeze", "bad-digest"} {
		r := rootPointFixture()
		switch change {
		case "ordinary-scope":
			r.Point.Scope = "filesystem_ext4"
		case "missing-base":
			r.Root = nil
		case "bad-task":
			r.Root.TaskID = strings.Repeat("z", 64)
		case "loop":
			r.Pool.Source.Key = "test-image:other"
		case "missing-freeze":
			r.FreezeState = ""
		case "bad-digest":
			r.Root.Base.Digest = "unknown"
		}
		if err = root.save(r); err == nil {
			t.Fatal("invalid root point persisted", change)
		}
		actual, e := os.ReadFile(path)
		if e != nil || string(actual) != string(raw) {
			t.Fatal("failed save changed original state", change, e)
		}
	}
	r.Root = nil
	r.Point.Scope = "offline_ext4"
	r.FreezeState = ""
	r.FreezeMethod = ""
	r.FreezeBootID = ""
	r.FreezeMount = ""
	r.FreezeDevice = ""
	r.FreezeInode = 0
	data, _ := json.Marshal(systemPointState{Version: 1, Records: []SystemPoint{r}})
	if err = os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err = root.load(); err == nil {
		t.Fatal("root provider adopted ordinary EXT4 points")
	}
}

func TestRootPointActionsNeedOwnerLeaseAndUnverifiedOperationsStayClosed(t *testing.T) {
	reader := &countedReader{}
	n := NewRootSystemPoints(reader, freeze.Native{})
	for _, action := range []string{"create", "restore", "delete", "inspect"} {
		accepted := false
		_, err := n.ExecutePoint(context.Background(), "", "key", Source{Owner: "system", Kind: "root_overlay"}, Draft{Action: action}, func(string) error { accepted = true; return nil })
		if err == nil || accepted || reader.calls != 0 {
			t.Fatal(action, accepted, reader.calls, err)
		}
	}
}
