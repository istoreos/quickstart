package inventory

import (
	"context"
	"strings"
	"testing"
)

func TestFstabScopesPackagesAndPreservesQuotedPaths(t *testing.T) {
	raw := []byte("package fstab\nconfig mount 'data'\n option uuid 'one'\n option target '/mnt/my data'\n option enabled '1'\npackage samba4\nconfig mount 'unrelated'\n option target '/not-a-mount'\n")
	mounts, err := ParseFstab(raw)
	if err != nil || len(mounts) != 1 || mounts[0].Target != "/mnt/my data" || mounts[0].Section != "data" {
		t.Fatal(mounts, err)
	}
	if _, err = ParseFstab([]byte("config mount\n option uuid 'unterminated")); err == nil {
		t.Fatal("incomplete configuration accepted")
	}
}

func TestUnmountedApplicationReferencesKeepTheirBackingResourceBusy(t *testing.T) {
	for _, binding := range []string{"option uuid 'data-uuid'", "option device '/dev/sdb1'", "option label 'data-label'"} {
		t.Run(binding, func(t *testing.T) {
			h := host(`{"blockdevices":[{"name":"sdb","kname":"sdb","path":"/dev/sdb","maj:min":"8:16","type":"disk","size":100000000,"serial":"data","children":[{"name":"sdb1","kname":"sdb1","path":"/dev/sdb1","maj:min":"8:17","type":"part","size":90000000,"partuuid":"part","fstype":"ext4","uuid":"data-uuid","label":"data-label"}]}]}`)
			h.outputs["uci"] = "package fstab\nconfig mount 'data'\n " + binding + "\n option target '/mnt/data'\n option enabled '1'\npackage samba4\nconfig sambashare\n option path '/mnt/data/public'\n"
			s := New(h).Snapshot(context.Background(), true)
			for _, kind := range []string{"partition", "filesystem"} {
				r := resource(t, s, "/dev/sdb1", kind)
				found := false
				for _, consumer := range r.Consumers {
					if strings.HasPrefix(consumer.ID, "app:samba4:") {
						found = true
					}
				}
				if !found || len(r.Mounts) != 0 {
					t.Fatal("configured but offline application source lost", r)
				}
			}
			h.outputs["uci"] = strings.ReplaceAll(h.outputs["uci"], "option enabled '1'", "option enabled '0'")
			s = New(h).Snapshot(context.Background(), true)
			if len(resource(t, s, "/dev/sdb1", "partition").Consumers) == 0 || resource(t, s, "/dev/sdb1", "filesystem").Details["automaticMount"] != "false" {
				t.Fatal("disabling automatic mount released an existing application's data reference")
			}
		})
	}
}

func TestDuplicateLabelBindingsProtectEveryPossibleSource(t *testing.T) {
	s := Snapshot{Resources: []Resource{{ID: "one", Kind: "filesystem", Parents: []string{"p1"}, Details: map[string]string{"label": "data"}}, {ID: "two", Kind: "filesystem", Parents: []string{"p2"}, Details: map[string]string{"label": "data"}}, {ID: "p1", Kind: "partition"}, {ID: "p2", Kind: "partition"}}}
	protectLabelSources(&s, []FstabMount{{Section: "legacy", Label: "data", Target: "/mnt/data", Enabled: "0"}})
	for _, r := range s.Resources {
		if len(r.Consumers) != 1 || r.Consumers[0].ID != "fstab-label:legacy" {
			t.Fatal("ambiguous label source escaped protection", r)
		}
	}
}

// Mount policy is a filesystem fact even before any app consumes the directory.
// This covers the actual K1 autoMount=false VM result that rendered as unknown.
func TestFstabPolicyWithoutApplicationConsumer(t *testing.T) {
	for _, selector := range []string{"option uuid 'data-uuid'", "option device '/dev/sdb1'", "option label 'data-label'"} {
		for _, enabled := range []string{"0", "1"} {
			t.Run(selector+enabled, func(t *testing.T) {
				h := host(`{"blockdevices":[{"name":"sdb","kname":"sdb","path":"/dev/sdb","maj:min":"8:16","type":"disk","size":100000000,"serial":"data","children":[{"name":"sdb1","kname":"sdb1","path":"/dev/sdb1","maj:min":"8:17","type":"part","size":90000000,"partuuid":"part","fstype":"ext4","uuid":"data-uuid","label":"data-label"}]}]}`)
				h.outputs["uci"] = "package fstab\nconfig mount 'data'\n " + selector + "\n option target '/mnt/data'\n option enabled '" + enabled + "'\n"
				snapshot := New(h).Snapshot(context.Background(), true)
				fs := resource(t, snapshot, "/dev/sdb1", "filesystem")
				want := "false"
				if enabled == "1" {
					want = "true"
				}
				if fs.Details["configuredMount"] != "/mnt/data" || fs.Details["automaticMount"] != want || fs.Details["fstabSection"] != "data" || fs.Details["fstabState"] == "ambiguous" {
					t.Fatal("actual filesystem boot policy missing without an application reference", fs.Details)
				}
				for _, kind := range []string{"partition", "filesystem"} {
					for _, consumer := range resource(t, snapshot, "/dev/sdb1", kind).Consumers {
						if strings.HasPrefix(consumer.ID, "app:") {
							t.Fatal("mount metadata invented an app consumer", consumer)
						}
					}
				}
			})
		}
	}
}

func TestConflictingFstabPolicyRemainsUnknown(t *testing.T) {
	c := New(host(`{"blockdevices":[]}`))
	for _, conflict := range []FstabMount{
		{UUID: "data-uuid", Target: "/mnt/another", Enabled: "0"},
		{UUID: "data-uuid", Target: "/mnt/data", Enabled: "1"},
	} {
		snapshot := Snapshot{Resources: []Resource{{ID: "fs", Kind: "filesystem", Identity: Identity{UUID: "data-uuid"}}}}
		c.observeConfiguredMounts(&snapshot, []FstabMount{{UUID: "data-uuid", Target: "/mnt/data", Enabled: "0"}, conflict})
		if snapshot.Resources[0].Details["fstabState"] != "ambiguous" {
			t.Fatal("conflicting target or policy became a verified checkbox", snapshot.Resources[0])
		}
	}
	snapshot := Snapshot{Resources: []Resource{{ID: "one", Kind: "filesystem", Identity: Identity{UUID: "data-uuid"}}, {ID: "two", Kind: "filesystem", Identity: Identity{UUID: "data-uuid"}}}}
	c.observeConfiguredMounts(&snapshot, []FstabMount{{UUID: "data-uuid", Target: "/mnt/data", Enabled: "0"}})
	for _, resource := range snapshot.Resources {
		if resource.Details["fstabState"] != "ambiguous" {
			t.Fatal("duplicate filesystem source became a verified policy", resource)
		}
	}
}
