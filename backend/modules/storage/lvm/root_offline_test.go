package lvm

import (
	"context"
	"reflect"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
)

func TestOfflineRootOwnerRequiresActualUnmountAndSoleReservation(t *testing.T) {
	for _, change := range []string{"valid", "reserved", "lv-mounted", "fs-mounted", "foreign-consumer", "claim", "root-unknown", "readonly"} {
		t.Run(change, func(t *testing.T) {
			s, root := rootRecoveryFixture(t)
			var lv, fs *inventory.Resource
			for i := range s.Resources {
				r := &s.Resources[i]
				if r.ID == "lv:"+root.Volume.UUID {
					lv = r
				}
				if r.Kind == "filesystem" && len(r.Parents) == 1 && r.Parents[0] == "lv:"+root.Volume.UUID {
					fs = r
				}
			}
			if lv == nil || fs == nil {
				t.Fatal("fixture root identities missing")
			}
			switch change {
			case "reserved":
				lv.Consumers = []inventory.Consumer{{ID: root.ConsumerID()}}
				fs.Consumers = []inventory.Consumer{{ID: root.ConsumerID()}}
			case "lv-mounted":
				lv.Mounts = []string{"/ext_overlay"}
			case "fs-mounted":
				fs.Mounts = []string{"/mnt/other"}
			case "foreign-consumer":
				fs.Consumers = []inventory.Consumer{{ID: "app:docker"}}
			case "claim":
				lv.Details["rootSandboxClaim"] = "other"
			case "root-unknown":
				s.RootSandboxTask = "unknown"
			case "readonly":
				lv.ReadOnly = true
			}
			_, e := inspectOfflineRoot(s, root)
			if (e == nil) != (change == "valid" || change == "reserved") {
				t.Fatal(change, e)
			}
		})
	}
}
func TestOfflineRootSessionCannotBeOpenedWithoutImmutableOwnerContext(t *testing.T) {
	_, root := rootRecoveryFixture(t)
	if _, e := (Native{}).OpenOfflineRootRecovery(context.Background(), root, func(context.Context) error { return nil }); e == nil {
		t.Fatal("no host lease admitted")
	}
	typ := reflect.TypeOf(&OfflineRootRecoverySession{})
	for _, name := range []string{"FormatVolume", "GrowVolume", "DeleteVolume", "CreatePoint", "DeletePoint", "RestoreRecoverySnapshot", "CreatePV", "CreateVG"} {
		if _, ok := typ.MethodByName(name); ok {
			t.Fatal("unrelated root mutation exposed", name)
		}
	}
}
