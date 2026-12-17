package inventory

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
)

func TestMaintenanceReservationProtectsRootEvenAfterExitOrMissingAssociation(t *testing.T) {
	var root ownership.SandboxRoot
	if err := json.Unmarshal(sandboxRecord(t), &root); err != nil {
		t.Fatal(err)
	}
	root.Phase = "active"
	root.ObservedBootID = "44444444-4444-4444-8444-444444444444"
	for _, phase := range []string{"requested", "armed", "done", "failed"} {
		h := host("")
		claim := ownership.MaintenanceReservation{Version: 1, TaskID: strings.Repeat("c", 64), Action: "exit", Root: root, Phase: phase, PointHistoryDigest: strings.Repeat("a", 64)}
		raw, _ := json.Marshal(claim)
		h.files[ownership.RootMaintenancePath] = string(raw)
		s := Snapshot{Sources: []Source{{ID: "applications", ReadState: Fresh}}, Resources: []Resource{{ID: "lv:volume1", Kind: "lv"}, {ID: "fs:root", Kind: "filesystem", Parents: []string{"lv:volume1"}}, {ID: "lv:other", Kind: "lv"}}}
		New(h).sandboxClaims(&s)
		if s.RootSandboxTask != root.TaskID || sourceState(s, "root-maintenance") != Fresh {
			t.Fatal(s)
		}
		for i, r := range s.Resources {
			if (len(r.Consumers) > 0) != (i < 2) {
				t.Fatal("reservation lost or unrelated volume claimed", phase, r)
			}
			if i < 2 && r.Details["rootSandboxClaim"] != root.Volume.ID {
				t.Fatal(r)
			}
		}
	}
}

type releaseProofHost struct {
	*fixtureHost
	complete bool
	failure  error
}

func (h releaseProofHost) RootMaintenanceReleased([]byte) (bool, error) { return h.complete, h.failure }

func TestReleaseKeepsReservationUntilTrustedCompletionAndNeverClearsAnotherRoot(t *testing.T) {
	var root ownership.SandboxRoot
	if err := json.Unmarshal(sandboxRecord(t), &root); err != nil {
		t.Fatal(err)
	}
	root.Phase = "exited"
	claim := ownership.MaintenanceReservation{Version: 1, TaskID: strings.Repeat("c", 64), Action: "release", Root: root, Phase: "done", PointHistoryDigest: strings.Repeat("a", 64)}
	raw, _ := json.Marshal(claim)
	for _, mode := range []string{"untrusted-host", "unfinished", "complete", "unknown", "other-current-root"} {
		t.Run(mode, func(t *testing.T) {
			h := host("")
			h.files[ownership.RootMaintenancePath] = string(raw)
			var provider Host = h
			if mode != "untrusted-host" {
				proof := releaseProofHost{fixtureHost: h, complete: mode == "complete" || mode == "other-current-root"}
				if mode == "unknown" {
					proof.failure = errors.New("task unavailable")
				}
				provider = proof
			}
			if mode == "other-current-root" {
				other := root
				other.TaskID = strings.Repeat("f", 64)
				other.Volume.UUID = "new-root"
				other.Volume.ID = "new-volume"
				otherRaw, _ := json.Marshal(other)
				h.files[ownership.SandboxPath] = string(otherRaw)
			}
			s := Snapshot{Sources: []Source{{ID: "applications", ReadState: Fresh}}, Resources: []Resource{{ID: "lv:" + root.Volume.UUID, Kind: "lv"}, {ID: "lv:new-root", Kind: "lv"}}}
			New(provider).sandboxClaims(&s)
			if mode == "unknown" {
				if sourceState(s, "applications") == Fresh || s.RootSandboxTask != "unknown" {
					t.Fatal("unknown completion freed storage", s)
				}
				return
			}
			if mode == "complete" {
				if s.RootSandboxTask != "" || len(s.Resources[0].Consumers) != 0 {
					t.Fatal("known release still reserved", s)
				}
				return
			}
			if mode == "other-current-root" {
				if s.RootSandboxTask != strings.Repeat("f", 64) || len(s.Resources[0].Consumers) != 0 || len(s.Resources[1].Consumers) == 0 {
					t.Fatal("old release overrode new owner", s)
				}
				return
			}
			if s.RootSandboxTask != root.TaskID || len(s.Resources[0].Consumers) == 0 {
				t.Fatal("unfinished release freed root", s)
			}
		})
	}
}
func TestUnknownMaintenanceNeverBecomesIdleAfterRestart(t *testing.T) {
	h := host("")
	for _, raw := range []string{`not json`, `{"version":99}`, `{"version":1,"phase":"done"}`} {
		h.files[ownership.RootMaintenancePath] = raw
		s := Snapshot{Sources: []Source{{ID: "applications", ReadState: Fresh}}}
		New(h).sandboxClaims(&s)
		if sourceState(s, "applications") == Fresh || s.RootSandboxTask != "unknown" {
			t.Fatal("unknown authority became empty", s)
		}
	}
}
