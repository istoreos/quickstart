package ownership

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestCommitReservationProtectsOriginalRootWithoutGrantingRelease(t *testing.T) {
	root := rootFixture()
	root.Phase = "active"
	root.ObservedBootID = "44444444-4444-4444-8444-444444444444"
	for _, phase := range []string{"requested", "armed", "done", "failed"} {
		r := MaintenanceReservation{Version: 1, Action: "commit", TaskID: strings.Repeat("c", 64), PointHistoryDigest: strings.Repeat("d", 64), Root: root, Phase: phase}
		raw, e := json.Marshal(r)
		if e != nil {
			t.Fatal(e)
		}
		if got, e := DecodeMaintenanceReservation(raw); e != nil || got.Root.TaskID != root.TaskID {
			t.Fatal("commit lost reservation", e)
		}
		if released, e := MaintenanceReleaseCompleted(raw, nil); e != nil || released {
			t.Fatal("commit released root", e)
		}
		r.Root.Phase = "exited"
		raw, _ = json.Marshal(r)
		if _, e := DecodeMaintenanceReservation(raw); e == nil {
			t.Fatal("commit changed source kind")
		}
	}
}
