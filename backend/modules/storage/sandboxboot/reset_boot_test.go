package sandboxboot

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/lvm"
)

func TestResetStageScopeAcceptsOnlyTheOwnersActualStageMount(t *testing.T) {
	_, root, _ := proofFixture()
	for _, mode := range []string{"owner-stage", "other-mount", "second-mount", "other-app", "read-only", "unmounted"} {
		t.Run(mode, func(t *testing.T) {
			resource := inventory.Resource{Mounts: []string{Stage}, Consumers: []inventory.Consumer{{ID: root.ConsumerID()}, {ID: "mount:" + Stage, Purpose: "挂载于 " + Stage}}}
			switch mode {
			case "other-mount":
				resource.Consumers[1].ID = "mount:/mnt/other"
			case "second-mount":
				resource.Mounts = append(resource.Mounts, "/mnt/other")
			case "other-app":
				resource.Consumers = append(resource.Consumers, inventory.Consumer{ID: "app:docker:/mnt/other"})
			case "read-only":
				resource.ReadOnly = true
			case "unmounted":
				resource.Mounts = nil
			}
			for _, onOrigin := range []bool{false, true} {
				good := inventory.Resource{Mounts: []string{Stage}, Consumers: []inventory.Consumer{{ID: root.ConsumerID()}, {ID: "mount:" + Stage, Purpose: "挂载于 " + Stage}}}
				facts := lvm.RecoveryFacts{Origin: good, Filesystem: resource}
				if onOrigin {
					facts.Origin, facts.Filesystem = facts.Filesystem, facts.Origin
				}
				if err := resetStageScope(facts, root); (err == nil) != (mode == "owner-stage") {
					t.Fatal(mode, onOrigin, err)
				}
			}
		})
	}
}

func TestResetPersistenceFailureUsesActualOriginalJournalAndNeverLeavesRetryableRequest(t *testing.T) {
	for _, mode := range []string{"before-writing-persisted", "writing-persisted-raw-stale", "prepared-persisted-raw-stale", "other-task"} {
		t.Run(mode, func(t *testing.T) {
			store := MaintenanceStore{Path: filepath.Join(restoreStateTestDir(t), "root-maintenance.json")}
			r := resetIntentFixture(t)
			raw, err := store.Save(r, nil)
			if err != nil {
				t.Fatal(err)
			}
			r.Phase = "armed"
			raw, err = store.Save(r, raw)
			if err != nil {
				t.Fatal(err)
			}
			original := copyResetIntent(r)
			oldRaw := raw
			r.Reset.Phase = "writing"
			r.Reset.BootID = "55555555-5555-4555-8555-555555555555"
			r.Reset.Progress = &rootResetProgress{Objects: 3, ManifestSHA256: strings.Repeat("f", 64)}
			if mode != "before-writing-persisted" {
				raw, err = store.Save(r, raw)
				if err != nil {
					t.Fatal(err)
				}
			}
			if mode == "prepared-persisted-raw-stale" {
				r.Reset.Phase = "prepared"
				r.Reset.Progress.RemovedObjects = 3
				raw, err = store.Save(r, raw)
				if err != nil {
					t.Fatal(err)
				}
			}
			op := rootResetOperation{root: r.Root, intent: copyResetIntent(r), raw: oldRaw, boot: r.Reset.BootID, maintenance: store}
			if mode == "other-task" {
				op.intent.TaskID = strings.Repeat("f", 64)
			}
			err = op.fail()
			if (err == nil) != (mode != "other-task") {
				t.Fatal(mode, err)
			}
			after, _, err := store.Load()
			if err != nil {
				t.Fatal(err)
			}
			expected := "interrupted"
			if mode == "before-writing-persisted" {
				expected = "rejected"
			}
			if mode == "prepared-persisted-raw-stale" {
				expected = "prepared"
			}
			if mode == "other-task" {
				expected = "writing"
			}
			if after.Reset.Phase != expected || after.Root != original.Root || after.TaskID != original.TaskID {
				t.Fatal("original control/result rebound or replay enabled", mode, after)
			}
			if mode != "other-task" {
				before, _, _ := store.Load()
				if err = op.fail(); err != nil {
					t.Fatal("repeated observation changed failure", err)
				}
				after, _, _ = store.Load()
				if before.Reset.Phase != after.Reset.Phase {
					t.Fatal("failure observation replayed")
				}
			}
		})
	}
}
