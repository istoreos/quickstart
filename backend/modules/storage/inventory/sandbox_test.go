package inventory

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
)

func sandboxRecord(t *testing.T) []byte {
	t.Helper()
	r := ownership.SandboxRoot{Version: 1, Phase: "boot-requested", TaskID: strings.Repeat("a", 64), BeforeBootID: "11111111-1111-4111-8111-111111111111", FirmwareID: strings.Repeat("b", 64), BaseUUID: "22222222-2222-4222-8222-222222222222", UpdatedAt: "2026-11-30T00:00:00Z", Pool: ownership.Pool{ID: "one", State: "ready", Source: ownership.Source{Key: "serial:physical", Bytes: "1073741824", Sector: "512"}, Tag: "quickstart.one", VGName: "qs_one", PoolName: "apps", PVUUID: "pv1", VGUUID: "vg1", PoolUUID: "pool1"}, Volume: ownership.Volume{ID: "volume", State: "ready", ReservationBytes: "134217728", UUID: "volume1", PoolID: "one", Name: "vol_one", Purpose: "generic", Initialization: "raw", FSUUID: "33333333-3333-4333-8333-333333333333"}}
	if err := r.Validate(); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}
func TestPendingRootClaimReservesOnlyExactVolumeAndFilesystem(t *testing.T) {
	h := host("")
	h.files[ownership.SandboxPath] = string(sandboxRecord(t))
	c := New(h)
	s := Snapshot{Sources: []Source{{ID: "applications", ReadState: Fresh}}, Resources: []Resource{{ID: "lv:volume1", Kind: "lv"}, {ID: "filesystem:root", Kind: "filesystem", Parents: []string{"lv:volume1"}}, {ID: "lv:other", Kind: "lv"}, {ID: "disk:physical", Kind: "disk"}}}
	c.sandboxClaims(&s)
	for i, r := range s.Resources {
		if i < 2 {
			if r.Details["rootSandboxClaim"] != "volume" || len(r.Consumers) != 1 || r.Protected {
				t.Fatalf("reservation changed kernel protection or lost: %+v", r)
			}
		} else if len(r.Consumers) != 0 {
			t.Fatalf("unrelated resource was claimed: %+v", r)
		}
	}
	if sourceState(s, "applications") != Fresh {
		t.Fatal("valid claim made all applications unknown")
	}
	c.last = &s
	next := Snapshot{Sources: []Source{{ID: "applications", ReadState: Fresh}}, Resources: []Resource{{ID: "lv:volume1", Kind: "lv"}}}
	h.files[ownership.SandboxPath] = `{"version":1}`
	c.sandboxClaims(&next)
	if sourceState(next, "applications") == Fresh || next.Resources[0].Details["rootSandboxClaim"] != "unknown" || len(next.Resources[0].Consumers) != 1 {
		t.Fatal("lost reservation became idle", next)
	}
}
func TestUnknownSandboxAuthorityFailsClosedAfterProcessRestart(t *testing.T) {
	h := host("")
	h.files[ownership.SandboxPath] = `{"version":99}`
	s := Snapshot{Sources: []Source{{ID: "applications", ReadState: Fresh}}}
	New(h).sandboxClaims(&s)
	if sourceState(s, "applications") == Fresh {
		t.Fatal("unknown authority accepted without cached state")
	}
	delete(h.files, ownership.SandboxPath)
	s = Snapshot{Sources: []Source{{ID: "applications", ReadState: Fresh}}}
	New(h).sandboxClaims(&s)
	if sourceState(s, "applications") != Fresh || sourceState(s, "root-sandbox") != Fresh {
		t.Fatal("verified absence was treated as corruption")
	}
}

func TestGlobalSandboxOwnerSurvivesMissingVolume(t *testing.T) {
	h := host("")
	h.files[ownership.SandboxPath] = string(sandboxRecord(t))
	s := Snapshot{Sources: []Source{{ID: "applications", ReadState: Fresh}}}
	New(h).sandboxClaims(&s)
	if s.RootSandboxTask != strings.Repeat("a", 64) || len(s.Resources) != 0 {
		t.Fatal("global association was lost with its absent LV", s)
	}
	if clone(s).RootSandboxTask != s.RootSandboxTask {
		t.Fatal("cached inventory lost its internal global owner")
	}
}
