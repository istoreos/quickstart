package sandboxboot

import (
	"context"
	"strings"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
)

func TestPreRootScopeDoesNotMistakeReservationForUnmountOrReleaseConsumers(t *testing.T) {
	for _, change := range []string{"unmounted", "only owner", "origin mounted", "filesystem mounted", "origin consumer", "filesystem consumer", "signature consumer"} {
		t.Run(change, func(t *testing.T) {
			snapshot, root, registry := proofFixture()
			lv, fs := &snapshot.Resources[3], &snapshot.Resources[4]
			switch change {
			case "only owner":
				lv.Consumers = []inventory.Consumer{{ID: root.ConsumerID()}}
				fs.Consumers = []inventory.Consumer{{ID: root.ConsumerID()}}
			case "origin mounted":
				lv.Mounts = []string{"/ext_overlay"}
			case "filesystem mounted":
				fs.Mounts = []string{"/mnt/other"}
			case "origin consumer":
				lv.Consumers = []inventory.Consumer{{ID: "app:docker"}}
			case "filesystem consumer":
				fs.Consumers = []inventory.Consumer{{ID: "mount:/ext_overlay"}}
			case "signature consumer":
				fs.Consumers = []inventory.Consumer{{ID: "signature"}}
			}
			facts, _, err := Proof(snapshot, root, registry)
			if err != nil {
				t.Fatal("identity observation should remain separate from mount admission", err)
			}
			err = unmountedRoot(facts, root)
			if (err == nil) != (change == "unmounted" || change == "only owner") {
				t.Fatal(change, err)
			}
		})
	}
}

func TestPreRootBaseSamplingCannotBypassHostLease(t *testing.T) {
	if identity, err := SampleBaseBeforeMount(context.Background(), ownership.SandboxRoot{}); err == nil || !strings.Contains(err.Error(), "HOST_LEASE_REQUIRED") || identity.Digest != "" {
		t.Fatal("pre-root proof granted without owner lease", identity, err)
	}
}
