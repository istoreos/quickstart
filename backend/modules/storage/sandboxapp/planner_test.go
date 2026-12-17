package sandboxapp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
)

type preparationFixture struct {
	calls int
	size  uint64
	err   error
}

func (f *preparationFixture) Check(context.Context, inventory.Resource, inventory.Resource) (string, error) {
	f.calls++
	return strings.Repeat("a", 64), f.err
}
func (f *preparationFixture) ValidateFormat(_ context.Context, size uint64) error {
	f.size = size
	return nil
}

func startFixture(t *testing.T) (Service, inventory.Snapshot, *preparationFixture) {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "quickstart-root-plan-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	s, registry := candidateFixture()
	registry.Volumes[0].FSUUID = "33333333-3333-4333-8333-333333333333"
	s.Resources[1].Parents = []string{"source"}
	s.Resources[2].Parents = []string{"vg:vg1"}
	for i := range s.Resources {
		r := &s.Resources[i]
		if r.Identity.Key == "" {
			r.Identity = inventory.Identity{Key: r.ID, UUID: strings.TrimPrefix(r.ID, "lv:"), Reliable: true}
		}
	}
	s.Resources[3].Details["lv_tags"] += "," + ownership.VolumeTag(registry.Volumes[0].ID)
	s.Resources = append(s.Resources,
		inventory.Resource{ID: "base-disk", Kind: "disk", Protected: true, ReadState: inventory.Fresh, Details: map[string]string{}},
		inventory.Resource{ID: "base", Name: "sda3", Kind: "partition", Protected: true, ReadState: inventory.Fresh, Parents: []string{"base-disk"}, Details: map[string]string{"majorMinor": "8:3"}},
		inventory.Resource{ID: "fs:base", Kind: "filesystem", Protected: true, ReadState: inventory.Fresh, Filesystem: "ext4", Identity: inventory.Identity{UUID: "22222222-2222-4222-8222-222222222222"}, Parents: []string{"base"}, Mounts: []string{"/overlay"}, Details: map[string]string{"majorMinor": "8:3", "ext4GeometryState": "fresh"}},
	)
	s.Sources = append(s.Sources, inventory.Source{ID: "swap", ReadState: inventory.Fresh})
	for _, name := range []string{"lvm", "thin", "thin-check", "ext4", "mount"} {
		s.Capabilities = append(s.Capabilities, inventory.Capability{Feature: name, State: "ready"})
	}
	store := ownership.Store{Path: filepath.Join(dir, "owners.json")}
	if err = store.Save(registry, nil); err != nil {
		t.Fatal(err)
	}
	f := files{"/proc/sys/kernel/random/boot_id": "11111111-1111-4111-8111-111111111111", "/proc/self/mountinfo": "1 0 8:3 / /overlay rw - ext4 /dev/sda3 rw\n2 1 0:40 / / rw - overlay overlay rw,lowerdir=/,upperdir=/overlay/upper,workdir=/overlay/work\n"}
	provider := &preparationFixture{}
	n := Service{Reader: reader{s}, Files: f, Ownership: store, Roots: ownership.SandboxStore{Path: filepath.Join(dir, "sandbox", "root.json")}, Tasks: execution.New(reader{s}, filepath.Join(dir, "tasks")), Preparation: provider}
	return n, s, provider
}
func TestRootEnablePreflightIsReadOnlyAndBindsExistingRawVolume(t *testing.T) {
	n, _, provider := startFixture(t)
	_, before, err := n.Ownership.Load()
	if err != nil {
		t.Fatal(err)
	}
	preview, err := n.Preflight(context.Background(), Draft{Kind: "enable", ResourceID: "lv:volume1"}, true)
	if err != nil {
		t.Fatal(err)
	}
	var p Parameters
	if err = json.Unmarshal(preview.Plan.Request.Parameters, &p); err != nil {
		t.Fatal(err)
	}
	if p.Volume.Purpose != "generic" || p.Volume.Initialization != "raw" || p.Volume.FSUUID != "33333333-3333-4333-8333-333333333333" || p.SourceID != "source" || p.BaseUUID != "22222222-2222-4222-8222-222222222222" || preview.Plan.Signature == "" || preview.Confirmation != Confirmation || provider.calls != 1 || provider.size != 134217728 {
		t.Fatalf("%+v %+v", p, provider)
	}
	_, after, err := n.Ownership.Load()
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("preflight changed registry", err)
	}
	if _, err = os.Stat(filepath.Join(filepath.Dir(n.Ownership.Path), "tasks")); !os.IsNotExist(err) {
		t.Fatal("preflight created task journal", err)
	}
	if _, err = os.Stat(filepath.Dir(n.Roots.Path)); !os.IsNotExist(err) {
		t.Fatal("preflight created root control directory", err)
	}
}
func TestRootEnableAdmissionStopsBeforeIntentOrInitialization(t *testing.T) {
	for _, change := range []string{"no-permission", "existing-ext4-root", "formatted-target", "pending-name", "unknown-driver", "missing-create-tag", "unknown-volume", "unknown-kind", "protected-source", "readonly-target", "bad-future-uuid", "misaligned", "stale-apps", "no-startup-provider"} {
		t.Run(change, func(t *testing.T) {
			n, s, provider := startFixture(t)
			d := Draft{Kind: "enable", ResourceID: "lv:volume1"}
			allowed := true
			switch change {
			case "no-permission":
				allowed = false
			case "existing-ext4-root":
				f := n.Files.(files)
				f["/proc/self/mountinfo"] = strings.ReplaceAll(f["/proc/self/mountinfo"], "/overlay", "/ext_overlay")
				s.Resources[6].Mounts = []string{"/ext_overlay"}
			case "formatted-target":
				s.Resources[3].Filesystem = "ext4"
			case "pending-name", "bad-future-uuid", "misaligned":
				reg, raw, err := n.Ownership.Load()
				if err != nil {
					t.Fatal(err)
				}
				if change == "pending-name" {
					reg.Volumes[0].InitialAlias = "待保存"
				}
				if change == "bad-future-uuid" {
					reg.Volumes[0].FSUUID = "unknown"
				}
				if change == "misaligned" {
					reg.Volumes[0].ReservationBytes = "134217729"
					s.Resources[3].Capacity.BlockBytes = pointer("134217729")
				}
				if err = n.Ownership.Save(reg, raw); err != nil {
					t.Fatal(err)
				}
			case "unknown-driver":
				provider.err = errors.New("SANDBOX_BOOT_DRIVER_UNPROVEN")
			case "missing-create-tag":
				s.Resources[3].Details["lv_tags"] = "quickstart.one"
			case "unknown-volume":
				d.ResourceID = "lv:other"
			case "unknown-kind":
				d.Kind = "erase"
			case "protected-source":
				s.Resources[0].Protected = true
			case "readonly-target":
				s.Resources[3].ReadOnly = true
			case "stale-apps":
				for i := range s.Sources {
					if s.Sources[i].ID == "applications" {
						s.Sources[i].ReadState = inventory.Stale
					}
				}
			case "no-startup-provider":
				n.Preparation = nil
			}
			n.Reader = reader{s}
			n.Tasks = execution.New(n.Reader, filepath.Join(filepath.Dir(n.Ownership.Path), "tasks"))
			if _, err := n.Preflight(context.Background(), d, allowed); err == nil {
				t.Fatal("unsafe preview accepted")
			}
			if _, err := os.Stat(filepath.Dir(n.Roots.Path)); !os.IsNotExist(err) {
				t.Fatal("rejected plan wrote root state", err)
			}
		})
	}
}
