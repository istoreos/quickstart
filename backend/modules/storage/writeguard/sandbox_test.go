package writeguard

import (
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"strings"
	"testing"
)

func rootResumeFixture() (inventory.Snapshot, Request) {
	s := snapshot()
	r := &s.Resources[0]
	r.Kind = "lv"
	r.Owner = "system"
	r.Details["segtype"] = "thin"
	r.Details["systemOwnershipState"] = "verified"
	r.Details["systemVolumeID"] = "owned-volume"
	r.Details["rootSandboxClaim"] = "owned-volume"
	r.Details["rootSandboxTask"] = strings.Repeat("a", 64)
	r.Details["rootSandboxPhase"] = "initializing"
	r.Consumers = []inventory.Consumer{{ID: "app:sandbox:owned-volume"}}
	req := request()
	req.Action = "root-sandbox-enable"
	req.Targets[0].Mode = "use"
	req.RootSandboxClaim = &RootSandboxClaim{VolumeID: "owned-volume", TaskID: strings.Repeat("a", 64)}
	return s, req
}
func TestRootOwnerResumeOnlyRetainsExactPendingReservation(t *testing.T) {
	for _, change := range []string{"pending-own", "prepared-own", "wrong-action", "wrong-task", "wrong-volume", "wrong-mode", "second-target", "active-root", "protected", "readonly", "incus", "other-child-claim", "unknown-owner", "foreign-child-consumer"} {
		t.Run(change, func(t *testing.T) {
			s, req := rootResumeFixture()
			switch change {
			case "prepared-own":
				s.Resources[0].Details["rootSandboxPhase"] = "prepared"
			case "wrong-action":
				req.Action = "docker-migrate"
			case "wrong-task":
				req.RootSandboxClaim.TaskID = strings.Repeat("b", 64)
			case "wrong-volume":
				req.RootSandboxClaim.VolumeID = "other"
			case "wrong-mode":
				req.Targets[0].Mode = "maintain"
			case "second-target":
				req.Targets = append(req.Targets, Target{ID: "other", Mode: "use"})
			case "active-root":
				s.Resources[0].Details["rootSandboxPhase"] = "active"
			case "protected":
				s.Resources[0].Protected = true
			case "readonly":
				s.Resources[0].ReadOnly = true
			case "incus":
				s.Resources[0].Owner = "incus"
			case "unknown-owner":
				s.Resources[0].Details["systemOwnershipState"] = "unknown"
			case "other-child-claim":
				s.Resources = append(s.Resources, inventory.Resource{ID: "fs:other", Kind: "filesystem", Parents: []string{s.Resources[0].ID}, ReadState: inventory.Fresh, Details: map[string]string{"rootSandboxClaim": "other", "rootSandboxTask": req.RootSandboxClaim.TaskID, "rootSandboxPhase": "initializing"}})
			case "foreign-child-consumer":
				s.Resources = append(s.Resources, inventory.Resource{ID: "fs:foreign", Kind: "filesystem", Parents: []string{s.Resources[0].ID}, ReadState: inventory.Fresh, Details: map[string]string{}, Consumers: []inventory.Consumer{{ID: "app:docker:elsewhere"}}})
			}
			_, err := Evaluate(s, req, true)
			valid := change == "pending-own" || change == "prepared-own"
			if (err == nil) != valid {
				t.Fatalf("%s: %v", change, err)
			}
		})
	}
}

func TestPendingSandboxCannotBeChangedThroughOrdinaryOrAppUseModes(t *testing.T) {
	for _, mode := range []string{"erase", "mount", "unmount", "use", "array", "volume-grow", "volume-delete", "volume-initialize", "system-runtime"} {
		t.Run(mode, func(t *testing.T) {
			s := snapshot()
			s.Resources[0].Details["rootSandboxClaim"] = "reserved-volume"
			req := request()
			req.Targets[0].Mode = mode
			if mode == "volume-grow" || mode == "volume-delete" || mode == "volume-initialize" {
				req.Action = "system-lvm"
				s.Resources[0].Kind = "lv"
				s.Resources[0].Owner = "system"
				s.Resources[0].Details["segtype"] = "thin"
				s.Resources[0].Details["systemOwnershipState"] = "verified"
				for _, name := range []string{"lvm", "system-ownership"} {
					s.Sources = append(s.Sources, s.Sources[0])
					s.Sources[len(s.Sources)-1].ID = name
				}
			}
			if mode == "system-runtime" {
				req.Action = "nas/sandbox/reset"
			}
			_, err := Evaluate(s, req, true)
			denial, ok := err.(*Denial)
			if !ok || denial.Code != "SANDBOX_OWNED" {
				t.Fatalf("mode=%s: %v", mode, err)
			}
		})
	}
}

func TestLegacySandboxWritesCannotReplaceGlobalManagedAssociation(t *testing.T) {
	for _, action := range []string{"nas/sandbox", "nas/sandbox/commit", "nas/sandbox/reset", "nas/sandbox/exit"} {
		for _, owner := range []string{"", strings.Repeat("a", 64), "unknown"} {
			s := snapshot()
			s.RootSandboxTask = owner // Target is a different disk; original LV may be missing.
			req := request()
			req.Action = action
			_, err := Evaluate(s, req, true)
			if owner == "" {
				if err != nil {
					t.Fatalf("legacy no-association business changed: %v", err)
				}
			} else if d, ok := err.(*Denial); !ok || d.Code != "SANDBOX_OWNED" {
				t.Fatalf("%s owner=%s admitted unrelated target: %v", action, owner, err)
			}
		}
	}
}
