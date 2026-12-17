package ownership

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func rootFixture() SandboxRoot {
	return SandboxRoot{Version: 1, Phase: "initializing", TaskID: strings.Repeat("a", 64), BeforeBootID: "11111111-1111-4111-8111-111111111111", FirmwareID: strings.Repeat("b", 64), BaseUUID: "22222222-2222-4222-8222-222222222222", UpdatedAt: "2026-11-30T00:00:00Z", Pool: Pool{ID: "one", State: "ready", Source: Source{Key: "serial:physical", Bytes: "1073741824", Sector: "512"}, Tag: "quickstart.one", VGName: "qs_one", PoolName: "apps", PVUUID: "pv1", VGUUID: "vg1", PoolUUID: "pool1"}, Volume: Volume{ID: "volume", State: "ready", ReservationBytes: "134217728", UUID: "volume1", PoolID: "one", Name: "vol_one", Purpose: "generic", Initialization: "raw", FSUUID: "33333333-3333-4333-8333-333333333333"}}
}
func TestSandboxAssociationRetainsGenericIdentityAndRejectsMalformedAuthority(t *testing.T) {
	for _, change := range []string{"valid", "wrong-schema", "unknown-phase", "active-same-boot", "active-no-boot", "wrong-volume-purpose", "formatted", "other-pool", "missing-lv", "loop", "file-image", "parent-loop", "unknown-field", "trailing-json"} {
		t.Run(change, func(t *testing.T) {
			s := rootFixture()
			switch change {
			case "wrong-schema":
				s.Version = 2
			case "unknown-phase":
				s.Phase = "complete"
			case "active-same-boot":
				s.Phase = "active"
				s.ObservedBootID = s.BeforeBootID
			case "active-no-boot":
				s.Phase = "active"
			case "wrong-volume-purpose":
				s.Volume.Purpose = "docker"
			case "formatted":
				s.Volume.Initialization = "format"
			case "other-pool":
				s.Volume.PoolID = "other"
			case "missing-lv":
				s.Volume.UUID = ""
			case "loop":
				s.Pool.Source.Key = "test-image:one"
			case "file-image":
				s.Pool.Source.Key = "file-image:one"
			case "parent-loop":
				s.Pool.Source.ParentKey = "loop:one"
				s.Pool.Source.Start = "0"
				s.Pool.Source.Length = "2097152"
			}
			raw, _ := json.Marshal(s)
			if change == "unknown-field" {
				raw = append(raw[:len(raw)-1], []byte(`,"allowProtected":true}`)...)
			}
			if change == "trailing-json" {
				raw = append(raw, []byte(`{}`)...)
			}
			got, err := DecodeSandboxRoot(raw)
			if (err == nil) != (change == "valid") {
				t.Fatalf("record=%+v err=%v", got, err)
			}
			if err == nil && (got.Volume.Purpose != "generic" || got.ConsumerID() != "app:sandbox:volume") {
				t.Fatal(got)
			}
		})
	}
}
func TestSandboxAuthorityUsesPrivateCASOutsideRestorableRoot(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "quickstart-sandbox-authority-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	store := SandboxStore{Path: filepath.Join(dir, "control", "root.json")}
	empty, raw, err := store.Load()
	if err != nil || empty != nil || raw != nil {
		t.Fatal(empty, raw, err)
	}
	s := rootFixture()
	before, err := store.Save(s, nil)
	if err != nil {
		t.Fatal(err)
	}
	s.Phase = "prepared"
	if _, err = store.Save(s, nil); err == nil {
		t.Fatal("stale save overwrote root intent")
	}
	if _, err = store.Save(s, before); err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(store.Path, 0644); err != nil {
		t.Fatal(err)
	}
	if _, _, err = store.Load(); err == nil {
		t.Fatal("public writable authority accepted")
	}
}
