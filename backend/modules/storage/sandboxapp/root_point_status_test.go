package sandboxapp

import (
	"strings"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
)

func TestCurrentRootCanQualifyOwnedReadOnlyDuplicateWithoutChangingGenericIdentity(t *testing.T) {
	for _, change := range []string{"valid", "missing-owner", "other-task", "writable-point", "unknown-history"} {
		_, files, base := currentFixture(t)
		s, registry := candidateFixture()
		pool, v := registry.Pools[0], registry.Volumes[0]
		v.FSUUID = "33333333-3333-4333-8333-333333333333"
		owner := ownership.SandboxRoot{Version: 1, Phase: "active", TaskID: strings.Repeat("a", 64), FirmwareID: strings.Repeat("b", 64), BaseUUID: "22222222-2222-4222-8222-222222222222", BeforeBootID: "11111111-1111-4111-8111-111111111111", ObservedBootID: files["/proc/sys/kernel/random/boot_id"], UpdatedAt: "2026-12-01T00:00:00Z", Pool: pool, Volume: v}
		s.RootSandboxTask = owner.TaskID
		lv := &s.Resources[3]
		lv.Protected = true
		lv.CurrentPath = "/dev/dm-4"
		lv.Details["majorMinor"] = "8:17"
		lv.Details["systemVolumePurpose"] = "generic"
		fs := base.Resources[1]
		fs.Parents = []string{lv.ID}
		fs.CurrentPath = lv.CurrentPath
		fs.Identity.UUID = v.FSUUID
		fs.Identity.Reliable = false
		fs.Identity.Reason = "DUPLICATE_UUID"
		id := strings.Repeat("c", 32)
		point := inventory.Resource{ID: "lv:point", Kind: "lv", Name: "qs_point_" + id, Owner: "system", ReadState: inventory.Fresh, Protected: true, ReadOnly: true, CurrentPath: "/dev/dm-8", Identity: inventory.Identity{UUID: "point", Reliable: true}, Capacity: inventory.Capacity{BlockBytes: &v.ReservationBytes}, Details: map[string]string{"vgUUID": pool.VGUUID, "systemOwnershipState": "verified", "pool_lv": pool.PoolName, "segtype": "thin", "origin": v.Name, "lv_attr": "Vri---tz-k", "lv_tags": pool.Tag + ",quickstart.point." + id, "rootRecoveryPoint": id, "rootRecoveryOrigin": v.UUID, "majorMinor": "253:8"}}
		pointFS := inventory.Resource{ID: "fs:point", Kind: "filesystem", Filesystem: "ext4", ReadState: inventory.Fresh, ReadOnly: true, CurrentPath: point.CurrentPath, Parents: []string{point.ID}, Identity: inventory.Identity{UUID: v.FSUUID, Reason: "DUPLICATE_UUID"}, Details: map[string]string{"majorMinor": "253:8"}}
		s.Sources = append(s.Sources, inventory.Source{ID: "root-recovery", ReadState: inventory.Fresh})
		known := &owner
		switch change {
		case "missing-owner":
			known = nil
		case "other-task":
			owner.TaskID = strings.Repeat("d", 64)
		case "writable-point":
			pointFS.ReadOnly = false
		case "unknown-history":
			s.Sources[len(s.Sources)-1].ReadState = inventory.Unavailable
		}
		s.Resources = append(s.Resources, fs, point, pointFS)
		root, err := inventory.InspectRootOverlay([]byte(files["/proc/self/mountinfo"]))
		if err != nil {
			t.Fatal(err)
		}
		current, err := inspectCurrent(s, root, known)
		if (err == nil) != (change == "valid") {
			t.Fatal(change, current, err)
		}
		if err == nil && (current.Kind != "managed-lv" || !current.IdentityReliable) {
			t.Fatal(current)
		}
		if s.Resources[4].Identity.Reliable || s.Resources[4].Identity.Reason != "DUPLICATE_UUID" {
			t.Fatal("generic identity changed")
		}
	}
}
