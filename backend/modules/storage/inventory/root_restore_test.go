package inventory

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
)

func TestRestoreReservationSurvivesMissingAssociationAndNeverGrantsGenericAccess(t *testing.T) {
	var root ownership.SandboxRoot
	if err := json.Unmarshal(sandboxRecord(t), &root); err != nil {
		t.Fatal(err)
	}
	root.Phase = "active"
	root.ObservedBootID = "44444444-4444-4444-8444-444444444444"
	for _, phase := range []string{"requested", "writing", "interrupted", "copied", "boot-verified", "cleanup-pending", "rejected", "done"} {
		t.Run(phase, func(t *testing.T) {
			h := host("")
			claim := ownership.RestoreReservation{Version: 1, TaskID: strings.Repeat("c", 64), Root: root, Phase: phase}
			raw, _ := json.Marshal(claim)
			h.files[ownership.RootRestorePath] = string(raw)
			s := Snapshot{Sources: []Source{{ID: "applications", ReadState: Fresh}}, Resources: []Resource{{ID: "lv:volume1", Kind: "lv"}, {ID: "fs:root", Kind: "filesystem", Parents: []string{"lv:volume1"}}, {ID: "lv:other", Kind: "lv"}}}
			New(h).sandboxClaims(&s)
			for i, r := range s.Resources {
				reserved := i < 2 && phase != "done"
				if (len(r.Consumers) > 0) != reserved {
					t.Fatal("wrong reservation", s)
				}
				if reserved && (r.Consumers[0].ID != root.ConsumerID() || r.Details["rootRestorePhase"] != phase) {
					t.Fatal(r)
				}
			}
			if sourceState(s, "root-restore") != Fresh || sourceState(s, "applications") != Fresh {
				t.Fatal("valid protection facts unknown", s)
			}
		})
	}
}
func TestUnknownRestoreAuthorityBlocksApplicationsAfterRestart(t *testing.T) {
	h := host("")
	for _, raw := range []string{`{"version":99}`, `not json`, `{"version":1,"phase":"done"}`} {
		h.files[ownership.RootRestorePath] = raw
		s := Snapshot{Sources: []Source{{ID: "applications", ReadState: Fresh}}}
		New(h).sandboxClaims(&s)
		if sourceState(s, "applications") == Fresh || s.RootSandboxTask != "unknown" {
			t.Fatal("unknown restore became idle", s)
		}
	}
	delete(h.files, ownership.RootRestorePath)
	s := Snapshot{Sources: []Source{{ID: "applications", ReadState: Fresh}}}
	New(h).sandboxClaims(&s)
	if sourceState(s, "applications") != Fresh {
		t.Fatal("verified absence blocked ordinary paths")
	}
}
