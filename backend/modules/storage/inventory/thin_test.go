package inventory

import (
	"context"
	"testing"
)

func TestThinCheckUsesConfiguredExecutableWithoutDisablingChecks(t *testing.T) {
	for _, tc := range []struct {
		name, config, state, reason string
		present                     bool
	}{
		{"missing", `thin_check_executable="/usr/sbin/thin_check"`, "missing", "THIN_CHECK_MISSING", false},
		{"ready", `thin_check_executable="/usr/sbin/thin_check"`, "ready", "", true},
		{"disabled", `thin_check_executable=""`, "unknown", "THIN_CHECK_NOT_CONFIGURED", true},
		{"relative", `thin_check_executable="thin_check"`, "unknown", "THIN_CHECK_NOT_CONFIGURED", true},
		{"bad report", "unreadable", "unknown", "THIN_CHECK_NOT_CONFIGURED", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := host(`{"blockdevices":[]}`)
			h.tools["lvmconfig"], h.tools["/usr/sbin/thin_check"] = true, tc.present
			h.outputs["lvmconfig"] = tc.config
			h.outputs["/usr/sbin/thin_check"] = "1.0.12"
			got := New(h).thinCheck(context.Background(), "now")
			if got.State != tc.state || got.ReasonCode != tc.reason {
				t.Fatalf("%+v", got)
			}
			expectedCalls := 1
			if tc.state == "ready" {
				expectedCalls = 2
			}
			if len(h.calls) != expectedCalls || h.calls[0] != "lvmconfig --type full global/thin_check_executable" {
				t.Fatal(h.calls)
			}
		})
	}
}

func TestMissingThinToolsLeaveOrdinaryCapabilitiesIndependent(t *testing.T) {
	h := host(`{"blockdevices":[]}`)
	h.tools["mkfs.ext4"], h.tools["mdadm"], h.tools["lvm"] = true, true, true
	h.outputs["dmsetup"] = "thin-pool v1.23.0\n"
	s := New(h).Snapshot(context.Background(), true)
	if !s.Has("ext4") || !s.Has("raid") || !s.Has("lvm") || !s.Has("thin") || s.Has("thin-check") || s.Has("thin-monitor") {
		t.Fatalf("%+v", s.Capabilities)
	}
}

func TestLVMRevisionBindsLayoutButNotPoolPressure(t *testing.T) {
	s := Snapshot{Resources: []Resource{{ID: "pool", Kind: "thin-pool", Details: map[string]string{"vgUUID": "vg1", "lv_tags": "quickstart.one", "pool_lv": "", "chunk_size": "65536"}}}}
	seal(&s)
	original := s.Resources[0].Revision
	s.Resources[0].Details["seg_monitor"] = "not monitored"
	percent := 99.0
	s.Resources[0].Capacity.DataUsedPercent = &percent
	seal(&s)
	if s.Resources[0].Revision != original {
		t.Fatal("live pressure invalidated identity")
	}
	s.Resources[0].Details["chunk_size"] = "131072"
	seal(&s)
	if s.Resources[0].Revision == original {
		t.Fatal("changed chunk layout not committed")
	}
}
