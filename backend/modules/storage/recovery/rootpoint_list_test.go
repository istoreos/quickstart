package recovery

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/freeze"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"github.com/istoreos/quickstart/backend/modules/storage/sandboxboot"
)

func rootPointListFixture() ([]SystemPoint, ownership.SandboxRoot, inventory.Snapshot) {
	seed := rootPointFixture()
	root := ownership.SandboxRoot{TaskID: seed.Root.TaskID, Pool: seed.Pool, Volume: seed.Volume}
	snapshot := inventory.Snapshot{ReadState: inventory.Fresh, Resources: []inventory.Resource{}}
	records := []SystemPoint{}
	for i := 0; i < 4; i++ {
		r := rootPointFixture()
		r.Point.ID, r.Point.State, r.Point.Consistency = fmt.Sprintf("%032x", i+1), "available", "filesystem"
		r.Point.Name = fmt.Sprintf("point %d", i+1)
		r.SnapshotUUID = fmt.Sprintf("point-uuid-%d", i+1)
		r.Runtime = &RootPointRuntime{Protocol: rootRuntimeProtocol, BackendSHA256: strings.Repeat("e", 64), GuardSHA256: strings.Repeat("e", 64), ServiceSHA256: strings.Repeat("e", 64), WebSHA256: strings.Repeat("e", 64)}
		r.FreezeState = "released"
		records = append(records, r)
		snapshot.Resources = append(snapshot.Resources, inventory.Resource{ID: "lv:" + r.SnapshotUUID, Kind: "lv", Name: "qs_point_" + r.Point.ID, Owner: "system", Protected: true, ReadOnly: true, ReadState: inventory.Fresh, Identity: inventory.Identity{UUID: r.SnapshotUUID, Reliable: true}, Capacity: inventory.Capacity{BlockBytes: &root.Volume.ReservationBytes}, Details: map[string]string{"vgUUID": r.Pool.VGUUID, "systemOwnershipState": "verified", "pool_lv": r.Pool.PoolName, "origin": r.Volume.Name, "segtype": "thin", "lv_tags": r.Pool.Tag + ",quickstart.point." + r.Point.ID, "lv_attr": "Vri---tz-k", "rootRecoveryPoint": r.Point.ID, "rootRecoveryOrigin": r.Volume.UUID}})
	}
	return records, root, snapshot
}

func TestPendingRootFreezeListDoesNotProbeFrozenFilesystem(t *testing.T) {
	dir, err := os.MkdirTemp("/dev/shm", "qs-root-point-pending-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	reader := &countedReader{}
	n := NewRootSystemPoints(reader, freeze.Native{})
	n.Path = filepath.Join(dir, "points.json")
	r := rootPointFixture()
	if err = n.save(r); err != nil {
		t.Fatal(err)
	}
	points, err := n.Points(context.Background(), "", Source{Owner: "system", Kind: "root_overlay", ID: r.Volume.ID})
	if err != nil || reader.calls != 0 || len(points) != 1 || points[0].State != "unknown" || points[0].Consistency != "unknown" {
		t.Fatal(points, reader.calls, err)
	}
	after, _, err := n.load()
	if err != nil || after.Records[0].FreezeState != "held" || after.Records[0].Point.State != "preparing" {
		t.Fatal("display read adopted or thawed point", after, err)
	}
}

func TestRootPointListSamplesBaseOnceAndKeepsUnknownConsistency(t *testing.T) {
	records, root, snapshot := rootPointListFixture()
	unknown := rootPointFixture()
	unknown.Point.ID, unknown.Point.State = strings.Repeat("f", 32), "unverified"
	unknown.FreezeState = "recovered"
	records = append(records, unknown)
	before, _ := json.Marshal(records)
	calls := 0
	points := projectRootPoints(context.Background(), root.Volume.ID, records, root, snapshot, nil, func(context.Context, ownership.SandboxRoot) (sandboxboot.BaseIdentity, error) {
		calls++
		return records[0].Root.Base, nil
	})
	if calls != 1 || len(points) != 5 {
		t.Fatal(calls, points)
	}
	for _, point := range points[:4] {
		if point.State != "available" || point.Consistency != "filesystem" {
			t.Fatal(point)
		}
	}
	if points[4].State != "unverified" || points[4].Consistency != "unknown" {
		t.Fatal("unknown point promoted", points[4])
	}
	after, _ := json.Marshal(records)
	if string(before) != string(after) {
		t.Fatal("display projection changed journal records")
	}
}

func TestRootPointListRetainsEveryRowWhenBaseOrSourceUnverified(t *testing.T) {
	for _, mode := range []string{"sample cancelled", "owner unavailable", "base changed", "task changed", "one snapshot changed", "one point ownership missing"} {
		t.Run(mode, func(t *testing.T) {
			records, root, snapshot := rootPointListFixture()
			var ownerErr error
			if mode == "owner unavailable" {
				ownerErr = errors.New("blocks unavailable")
			}
			if mode == "task changed" {
				root.TaskID = strings.Repeat("e", 64)
			}
			if mode == "one snapshot changed" {
				snapshot.Resources[0].Identity.UUID = "foreign"
			}
			if mode == "one point ownership missing" {
				delete(snapshot.Resources[0].Details, "rootRecoveryPoint")
			}
			calls := 0
			points := projectRootPoints(context.Background(), root.Volume.ID, records, root, snapshot, ownerErr, func(context.Context, ownership.SandboxRoot) (sandboxboot.BaseIdentity, error) {
				calls++
				if mode == "sample cancelled" {
					return sandboxboot.BaseIdentity{}, context.Canceled
				}
				base := records[0].Root.Base
				if mode == "base changed" {
					base.Digest = strings.Repeat("e", 64)
				}
				return base, nil
			})
			if len(points) != 4 || calls > 1 {
				t.Fatal(calls, points)
			}
			if (mode == "owner unavailable" || mode == "task changed") && calls != 0 {
				t.Fatal("sampled invalid root", calls)
			}
			for i, point := range points {
				want := "unknown"
				if strings.HasPrefix(mode, "one ") && i > 0 {
					want = "available"
				}
				if point.ID != records[i].Point.ID || point.Name != records[i].Point.Name || point.State != want || point.State == "unknown" && point.Reason == "" {
					t.Fatal(i, point)
				}
			}
		})
	}
}

func TestRootPointHistoryWithoutAvailablePointsNeedsNoBaseRead(t *testing.T) {
	records, root, snapshot := rootPointListFixture()
	for i, state := range []string{"preparing", "unverified", "used", "deleted"} {
		records[i].Point.State = state
	}
	points := projectRootPoints(context.Background(), root.Volume.ID, records, root, snapshot, nil, func(context.Context, ownership.SandboxRoot) (sandboxboot.BaseIdentity, error) {
		t.Fatal("history sampled base")
		return sandboxboot.BaseIdentity{}, nil
	})
	for i, want := range []string{"unknown", "unverified", "used", "deleted"} {
		if points[i].State != want {
			t.Fatal(points[i])
		}
	}
}
