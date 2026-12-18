package lvm

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
)

func TestStoppedRootDeletionRetainsGenericProtectionAndRejectsOccupancy(t *testing.T) {
	for _, mode := range []string{"valid", "not-kernel-root", "missing-reservation", "running", "mounted", "other-consumer", "missing-claim", "holder-unknown", "freeze", "wrong-filesystem", "stale-points", "point-mounted", "point-consumer", "origin-uuid"} {
		t.Run(mode, func(t *testing.T) {
			s, root := rootRecoveryFixture(t)
			root.Phase = "exited"
			s.Sources = append(s.Sources, inventory.Source{ID: "root-recovery", ReadState: inventory.Fresh})
			id, uuid := strings.Repeat("c", 32), "lMpjjn-KmSm-4AE0-LviE-icOX-OWB8-yKE8BX"
			point := inventory.Resource{ID: "lv:" + uuid, Kind: "lv", Name: "qs_point_" + id, Owner: "system", Protected: true, ReadOnly: true, ReadState: inventory.Fresh, Identity: inventory.Identity{UUID: uuid, Reliable: true}, Capacity: inventory.Capacity{BlockBytes: &root.Volume.ReservationBytes}, Details: map[string]string{"vgUUID": root.Pool.VGUUID, "systemOwnershipState": "verified", "pool_lv": root.Pool.PoolName, "origin": root.Volume.Name, "segtype": "thin", "lv_tags": root.Pool.Tag + ",quickstart.point." + id, "lv_attr": "Vri---tz-k", "rootRecoveryPoint": id, "rootRecoveryOrigin": root.Volume.UUID}}
			for i := range s.Resources {
				r := &s.Resources[i]
				if r.ID != "lv:"+root.Volume.UUID && !(r.Kind == "filesystem" && len(r.Parents) == 1 && r.Parents[0] == "lv:"+root.Volume.UUID) {
					continue
				}
				r.Details["rootSandboxPhase"] = "exited"
				r.Mounts = nil
				r.Consumers = []inventory.Consumer{{ID: root.ConsumerID()}}
				switch mode {
				case "mounted":
					r.Mounts = []string{"/mnt/unexpected"}
				case "other-consumer":
					r.Consumers = append(r.Consumers, inventory.Consumer{ID: "app:docker"})
				case "not-kernel-root":
					r.Protected = false
				case "missing-reservation":
					r.Consumers = nil
				case "missing-claim":
					r.Details["rootSandboxClaim"] = ""
				case "holder-unknown":
					r.Details["holdersState"] = "unknown"
				case "freeze":
					r.Details["recoveryFreezeState"] = "unconfirmed"
				case "wrong-filesystem":
					if r.Kind == "filesystem" {
						r.Identity.UUID = "44444444-4444-4444-8444-444444444444"
					}
				}
			}
			switch mode {
			case "running":
				root.Phase = "active"
			case "stale-points":
				s.Sources[len(s.Sources)-1].ReadState = inventory.Stale
			case "point-mounted":
				point.Mounts = []string{"/read"}
			case "point-consumer":
				s.Resources = append(s.Resources, inventory.Resource{ID: "point-fs", Parents: []string{point.ID}, Consumers: []inventory.Consumer{{ID: "reader"}}})
			case "origin-uuid":
				uuid = root.Volume.UUID
			}
			s.Resources = append(s.Resources, point)
			if _, err := InspectStoppedPointDeletion(s, root, id, uuid); (err == nil) != (mode == "valid" || mode == "not-kernel-root") {
				t.Fatal(mode, err)
			}
			if mode == "valid" || mode == "not-kernel-root" {
				for _, operation := range []string{"mount", "volume-delete", "volume-initialize", "volume-grow"} {
					_, err := writeguard.Evaluate(s, writeguard.Request{Action: "system-lvm", Targets: []writeguard.Target{{ID: "lv:" + root.Volume.UUID, Mode: operation}}}, true)
					denial, ok := err.(*writeguard.Denial)
					if !ok || denial.Code != "SANDBOX_OWNED" && (mode != "valid" || denial.Code != "SYSTEM_PROTECTED") {
						t.Fatal("generic operation acquired a reserved stopped root", operation, err)
					}
				}
			}
		})
	}
}

func TestStoppedPointSessionHasNoOriginOrPreRootCopyAuthority(t *testing.T) {
	_, root := rootRecoveryFixture(t)
	if _, err := (Native{}).OpenStoppedRootPoints(context.Background(), root, func(context.Context) error { return nil }); err == nil {
		t.Fatal("owner context missing")
	}
	if err := (&StoppedRootPoints{}).DeletePoint(context.Background(), strings.Repeat("a", 32), root.Volume.UUID); err == nil {
		t.Fatal("origin deletion without lease accepted")
	}
	typ := reflect.TypeOf(&StoppedRootPoints{})
	for _, name := range []string{"FormatVolume", "GrowVolume", "DeleteVolume", "CreatePoint", "CopyPoint", "RestoreRecoverySnapshot", "CreatePV", "CreateVG", "WithReadOnlyPoint"} {
		if _, ok := typ.MethodByName(name); ok {
			t.Fatal("unrelated authority exposed", name)
		}
	}
}
