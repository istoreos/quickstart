package sandboxapp

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/istoreos/quickstart/backend/modules/storage/sandboxboot"
)

func TestPendingRestoreCannotUseEnableResumeOrRewriteHistoricalEnable(t *testing.T) {
	for _, phase := range []string{"requested", "writing", "interrupted", "copied", "cleanup-pending", "malformed"} {
		t.Run(phase, func(t *testing.T) {
			n, _, f, task := succeededRootFixture(t)
			root, beforeRoot, err := n.Roots.Load()
			if err != nil {
				t.Fatal(err)
			}
			taskPath := filepath.Join(filepath.Dir(n.Ownership.Path), "tasks", task.ID+".json")
			beforeTask, err := os.ReadFile(taskPath)
			if err != nil {
				t.Fatal(err)
			}
			n.RootRestores = sandboxboot.RestoreStore{Path: filepath.Join(filepath.Dir(n.Ownership.Path), "root-restore.json")}
			r := sandboxboot.RestoreIntent{Version: 1, TaskID: strings.Repeat("c", 64), Root: *root, PointID: strings.Repeat("d", 32), SnapshotUUID: "test-point", Base: sandboxboot.BaseIdentity{Version: 1, FirmwareID: root.FirmwareID, BaseUUID: root.BaseUUID, Digest: strings.Repeat("e", 64), Objects: 1, Bytes: 10}, BeforeBootID: root.ObservedBootID, Phase: "requested", UpdatedAt: "2026-12-01T00:00:00Z"}
			raw, err := n.RootRestores.Save(r, nil)
			if err != nil {
				t.Fatal(err)
			}
			if phase != "requested" && phase != "malformed" {
				r.Phase = "writing"
				r.WriteBootID = "55555555-5555-4555-8555-555555555555"
				r.SourceSHA256 = strings.Repeat("f", 64)
				r.ChangedBytes = 65536
				raw, err = n.RootRestores.Save(r, raw)
				if err != nil {
					t.Fatal(err)
				}
				if phase == "interrupted" {
					r.Phase = phase
					raw, err = n.RootRestores.Save(r, raw)
				}
				if phase == "copied" || phase == "cleanup-pending" {
					r.Phase = "copied"
					r.WrittenBytes = 65536
					r.VerifiedBytes = 134217728
					raw, err = n.RootRestores.Save(r, raw)
					if err != nil {
						t.Fatal(err)
					}
					if phase == "cleanup-pending" {
						r.Phase = "boot-verified"
						r.ObservedBootID = r.WriteBootID
						raw, err = n.RootRestores.Save(r, raw)
						if err != nil {
							t.Fatal(err)
						}
						r.Phase = phase
						raw, err = n.RootRestores.Save(r, raw)
					}
				}
				if err != nil {
					t.Fatal(err)
				}
			}
			if phase == "interrupted" {
				failedRoot := *root
				failedRoot.Phase = "boot-failed"
				failedRoot.ObservedBootID = r.WriteBootID
				beforeRoot, err = n.Roots.Save(failedRoot, beforeRoot)
				if err != nil {
					t.Fatal(err)
				}
			}
			if phase == "malformed" {
				if err = os.WriteFile(n.RootRestores.Path, []byte(`{"version":99}`), 0600); err != nil {
					t.Fatal(err)
				}
			}
			n.Files.(files)["/proc/sys/kernel/random/boot_id"] = "55555555-5555-4555-8555-555555555555"
			n.Files.(files)["/proc/self/mountinfo"] = "1 0 8:3 / /overlay rw - ext4 /dev/sda3 rw\n2 1 0:40 / / rw - overlay overlay rw,lowerdir=/,upperdir=/overlay/upper,workdir=/overlay/work\n"
			if err = n.Reconcile(context.Background()); err == nil {
				t.Fatal("pending restore treated as normal enable boot")
			}
			if _, err = n.Preflight(context.Background(), Draft{Kind: "resume", ResourceID: "lv:volume1"}, true); err == nil {
				t.Fatal("partial root offered resume")
			}
			if _, err = n.Apply(context.Background(), task.Plan, "restore-enable-replay", Confirmation, true, true); err == nil {
				t.Fatal("old enable plan replayed")
			}
			status := n.Status(context.Background())
			if status.State != "unknown" || status.ResumeReason == "" {
				t.Fatal("pending restore presented as enable failure", status)
			}
			if phase != "malformed" && (status.Restoration == nil || status.Restoration.TaskID != r.TaskID || status.Restoration.PointID != r.PointID || status.Restoration.BeforeBootID != r.BeforeBootID || status.Association == nil || status.Association.VolumeID != root.Volume.ID) {
				t.Fatal("pending restore lost original task/volume display", status)
			}
			if phase == "malformed" && status.Restoration != nil {
				t.Fatal("malformed intent granted trusted restore display", status.Restoration)
			}

			_, afterRoot, err := n.Roots.Load()
			if err != nil || !bytes.Equal(beforeRoot, afterRoot) {
				t.Fatal("restore rewrote original root association", err)
			}
			afterTask, err := os.ReadFile(taskPath)
			if err != nil || !bytes.Equal(beforeTask, afterTask) {
				t.Fatal("restore rewrote enable history", err)
			}
			if f.initializations.Load() != 1 || f.reboots.Load() != 1 {
				t.Fatal("pending restore replayed old activation")
			}
		})
	}
}
