package sandboxboot

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestCommitFailureReadsActualDurablePhaseAndNeverRewindsToRequest(t *testing.T) {
	for _, target := range []string{"requested", "staging", "writing", "base-verified", "clearing", "prepared", "foreign-task"} {
		t.Run(target, func(t *testing.T) {
			r, _ := commitFixture(t)
			store := MaintenanceStore{Path: filepath.Join(restoreStateTestDir(t), "maintenance.json")}
			raw, e := store.Save(r, nil)
			if e != nil {
				t.Fatal(e)
			}
			r = commitStage(r, "requested")
			raw, e = store.Save(r, raw)
			if e != nil {
				t.Fatal(e)
			}
			old := copyResetIntent(r)
			oldRaw := raw
			if target != "requested" {
				for _, phase := range []string{"staging", "writing", "base-verified", "clearing", "prepared"} {
					r = commitStage(r, phase)
					raw, e = store.Save(r, raw)
					if e != nil {
						t.Fatal(phase, e)
					}
					if phase == target || target == "foreign-task" && phase == "writing" {
						break
					}
				}
			}
			o := rootCommitOperation{root: r.Root, intent: old, raw: oldRaw, boot: "55555555-5555-4555-8555-555555555555", maintenance: store}
			if target == "foreign-task" {
				o.intent.TaskID = strings.Repeat("f", 64)
			}
			e = o.fail()
			if (e == nil) != (target != "foreign-task") {
				t.Fatal(e)
			}
			after, _, e := store.Load()
			if e != nil {
				t.Fatal(e)
			}
			expected := "interrupted"
			switch target {
			case "requested":
				expected = "rejected"
			case "base-verified", "prepared":
				expected = target
			case "foreign-task":
				expected = "writing"
			}
			if after.Commit.Phase != expected || after.Root != old.Root || after.TaskID != old.TaskID {
				t.Fatal("lost durable effect or owner", after)
			}
			if target != "foreign-task" {
				if e = o.fail(); e != nil {
					t.Fatal("repeat query changed effect", e)
				}
			}
		})
	}
}

func TestCommitNamespaceRejectsUserNamespaceOrUnsupportedSource(t *testing.T) {
	base := "1 0 8:3 / /overlay rw - ext4 /dev/sda3 rw\n2 0 253:1 / /ext_overlay rw - ext4 /dev/dm-1 rw\n3 0 0:40 / / rw - overlay overlay rw,lowerdir=/overlay/upper:/,upperdir=/ext_overlay/upper,workdir=/ext_overlay/work"
	if e := commitRunningNamespace([]byte(base)); e != nil {
		t.Fatal(e)
	}
	for _, option := range []string{"userxattr", "redirect_dir=on", "metacopy=on"} {
		if e := commitRunningNamespace([]byte(base + "," + option)); e == nil {
			t.Fatal("unsupported namespace admitted", option)
		}
	}
	if e := commitRunningNamespace([]byte(strings.ReplaceAll(base, "lowerdir=/overlay/upper:/", "lowerdir=/other:/"))); e == nil {
		t.Fatal("foreign lower admitted")
	}
}
