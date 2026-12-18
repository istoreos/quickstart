package recovery

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

type statusOwner struct {
	sources                 []Source
	points                  []Point
	sourceError, pointError error
}

func (o *statusOwner) Sources(context.Context, string) ([]Source, error) {
	return o.sources, o.sourceError
}
func (o *statusOwner) Points(context.Context, string, Source) ([]Point, error) {
	return o.points, o.pointError
}
func (o *statusOwner) ExecutePoint(context.Context, string, string, Source, Draft, func(string) error) (any, error) {
	panic("read-only status must never execute")
}
func TestOwnerReadFailureRetainsUnknownHistoryAcrossServiceRestart(t *testing.T) {
	dir, e := os.MkdirTemp("/tmp", "quickstart-point-history-test-")
	if e != nil {
		t.Fatal(e)
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "status.json")
	owner := &statusOwner{sources: []Source{{Owner: "lighthost", ID: "env", ResourceID: "lv:pool", Name: "sample"}}, points: []Point{{Owner: "lighthost", SourceID: "env", ID: "point", State: "available", Scope: "legacy_root_config"}}}
	first := New(nil, nil, owner).WithCache(path).Status(context.Background(), "transient-secret-session")
	if first.Partial || len(first.Points) != 1 {
		t.Fatal(first)
	}
	owner.sourceError = errors.New("owner offline")
	owner.sources = nil
	owner.points = nil
	second := New(nil, nil, owner).WithCache(path).Status(context.Background(), "")
	if !second.Partial || len(second.Points) != 1 || second.Points[0].State != "unknown" || len(second.Sources) != 1 || second.Sources[0].Reason == "" {
		t.Fatal(second)
	}
	owner.sourceError = nil
	owner.sources = first.Sources
	owner.pointError = errors.New("point read failed")
	third := New(nil, nil, owner).WithCache(path).Status(context.Background(), "")
	if !third.Partial || len(third.Points) != 1 || third.Sources[0].Reason == "" {
		t.Fatal(third)
	}
	owner.pointError = nil
	owner.points = []Point{}
	last := New(nil, nil, owner).WithCache(path).Status(context.Background(), "")
	if last.Partial || len(last.Points) != 0 {
		t.Fatal("successful empty history did not supersede cache", last)
	}
	for _, source := range second.Sources {
		if _, e := New(nil, nil, owner).compile(context.Background(), "", Draft{Owner: source.Owner, SourceID: source.ID, Action: "restore", PointID: "point"}); e == nil {
			t.Fatal("cache authorized a missing live point")
		}
	}
}

func TestUnregisteredExt4CannotPrepareARecoveryPoint(t *testing.T) {
	service := New(nil, nil, &statusOwner{})
	for _, id := range []string{"disk:sdc", "partition:sdb1", "filesystem:ordinary-ext4"} {
		_, err := service.Preview(context.Background(), Draft{Owner: "system", SourceID: id, Action: "create", Name: "manual point"}, true, "")
		if err == nil || err.Error() != "RECOVERY_SOURCE_UNAVAILABLE" {
			t.Fatal("ordinary EXT4 reached task preflight", id, err)
		}
	}
}

func TestPendingSystemPointCanBeInspectedButCannotBeDeletedBeforeInspection(t *testing.T) {
	provider := &statusOwner{
		sources: []Source{{Owner: "system", ID: "volume", ResourceID: "lv:volume", Kind: "system_ext4"}},
		points:  []Point{{Owner: "system", SourceID: "volume", ID: "point", State: "unknown", Scope: "offline_ext4", Reason: pendingPointReason}},
	}
	service := New(nil, nil, provider)
	if _, err := service.compile(context.Background(), "", Draft{Owner: "system", SourceID: "volume", Action: "inspect", PointID: "point"}); err != nil {
		t.Fatal(err)
	}
	if _, err := service.compile(context.Background(), "", Draft{Owner: "system", SourceID: "volume", Action: "delete", PointID: "point"}); err == nil {
		t.Fatal("pending point deleted before inspection")
	}
}
