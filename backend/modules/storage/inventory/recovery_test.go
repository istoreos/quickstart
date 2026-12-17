package inventory

import (
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"testing"
)

func TestRecoveryProtectionIsScopedToSystemVolumesAndBadStateFailsClosed(t *testing.T) {
	h := host(`{"blockdevices":[]}`)
	c := New(h)
	makeSnapshot := func() Snapshot {
		return Snapshot{Resources: []Resource{{ID: "lv:one", Kind: "lv", Owner: "system", Identity: Identity{UUID: "one"}}, {ID: "lv:other", Kind: "lv", Owner: "system", Identity: Identity{UUID: "other"}}, {ID: "lv:incus", Kind: "lv", Owner: "incus", Identity: Identity{UUID: "incus"}}}}
	}
	h.files[ownership.RecoveryPath] = `{"version":1,"records":[{"volume":{"uuid":"one"},"freezeState":"starting"}]}`
	s := makeSnapshot()
	c.recoveryProtection(&s)
	if s.Resources[0].Details["recoveryFreezeState"] != "unconfirmed" || s.Resources[1].Details["recoveryFreezeState"] != "" || s.Resources[2].Details["recoveryFreezeState"] != "" {
		t.Fatal(s.Resources)
	}
	h.files[ownership.RecoveryPath] = `{"version":99}`
	s = makeSnapshot()
	c.recoveryProtection(&s)
	if s.Resources[0].Details["recoveryFreezeState"] != "unknown" || s.Resources[1].Details["recoveryFreezeState"] != "unknown" || s.Resources[2].Details["recoveryFreezeState"] != "" {
		t.Fatal(s.Resources)
	}
}
