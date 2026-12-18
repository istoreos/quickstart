package maintenance

import (
	"fmt"
	"testing"
)

func TestSmartExitBitsAndDeviceStates(t *testing.T) {
	for _, test := range []struct {
		name, extra   string
		exit          int
		start         bool
		state, health string
	}{
		{"empty", "", 0, false, "unknown", "unknown"},
		{"submitted", "", 0, true, "submitted", "unknown"},
		{"open failure", "", 2, true, "failed", "unknown"},
		{"warning bits preserve verdict", `,"smart_status":{"passed":false},"ata_smart_data":{"self_test":{"status":{"value":0}}},"ata_smart_self_test_log":{"standard":{"table":[{"status":{"value":0},"lifetime_hours":100}]}}`, 136, false, "completed", "failed"},
		{"unsupported", `,"smart_support":{"available":false}`, 4, false, "unsupported", "unknown"},
		{"standby", `,"power_mode":{"string":"STANDBY"}`, 3, false, "sleeping", "unknown"},
		{"running", `,"ata_smart_data":{"self_test":{"status":{"value":249}}}`, 0, false, "running", "unknown"},
		{"aborted", `,"ata_smart_data":{"self_test":{"status":{"value":16}}}`, 0, false, "aborted", "unknown"},
		{"read failure", `,"ata_smart_data":{"self_test":{"status":{"value":112}}}`, 128, false, "failed", "unknown"},
		{"nvme running", `,"nvme_self_test_log":{"current_self_test_operation":{"value":1}}`, 0, false, "running", "unknown"},
		{"nvme completed", `,"nvme_self_test_log":{"current_self_test_operation":{"value":0},"table":[{"self_test_result":{"value":0,"string":"completed"}}]}`, 0, false, "completed", "unknown"},
	} {
		t.Run(test.name, func(t *testing.T) {
			raw := fmt.Sprintf(`{"smartctl":{"exit_status":%d}%s}`, test.exit, test.extra)
			r, e := DecodeSMART([]byte(raw), test.exit, test.start)
			if e != nil || r.State != test.state || r.Health != test.health {
				t.Fatal(r, e)
			}
		})
	}
}
func TestSmartMalformedAndExitMismatchAreNotResults(t *testing.T) {
	for _, raw := range []string{"", "null", "{}", "{", "{\"smartctl\":{\"exit_status\":2}}"} {
		if _, e := DecodeSMART([]byte(raw), 1, false); e == nil {
			t.Fatal("invalid result accepted", raw)
		}
	}
}

func TestMDOnlyThisOperationsEndEvidenceCompletes(t *testing.T) {
	lines := []string{"6,11,100,-;md: md3: data-check done.", "6,13,110,-;md: md4: data-check done.", "6,14,120,-;md: md3: data-check interrupted."}
	if mdOutcome(lines, 12, "md3", "check") != "aborted" || mdOutcome(lines, 14, "md3", "check") != "" || mdOutcome(lines, 0, "md3", "repair") != "" {
		t.Fatal("old/other evidence accepted")
	}
}

func TestSmartPollCannotReuseHistoryOrConfuseOfflineWithSelfTest(t *testing.T) {
	previous := Report{RequestedAction: "offline", BaselineFingerprint: "unknown", EvidenceBoot: "boot"}
	current := Report{State: "completed", SelfState: "completed", OfflineState: "running", HistoryFingerprint: "old-success"}
	if actual := correlateSMART(current, previous, true); actual.State != "running" {
		t.Fatal(actual)
	}
	previous = Report{RequestedAction: "long", BaselineFingerprint: "old-success", EvidenceBoot: "boot"}
	current = Report{State: "completed", SelfState: "completed", HistoryFingerprint: "old-success"}
	if actual := correlateSMART(current, previous, true); actual.State != "unknown" {
		t.Fatal(actual)
	}
	previous.ObservedRunning = true
	current.HistoryFingerprint = "new-test"
	if actual := correlateSMART(current, previous, true); actual.State != "completed" {
		t.Fatal(actual)
	}
	if actual := correlateSMART(current, previous, false); actual.State != "unknown" {
		t.Fatal(actual)
	}
	if actual := correlateSMART(current, Report{}, true); actual.State != "unknown" {
		t.Fatal(actual)
	}
}
