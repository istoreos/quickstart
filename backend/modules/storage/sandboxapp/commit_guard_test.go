package sandboxapp

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/sandboxboot"
)

// Unknown original journal entries never grant mutation through reconciliation.
func TestCommitWithoutOriginalJournalCannotReconcileOrAdmitAnotherTask(t *testing.T) {
	n, _, f := resetServiceFixture(t)
	root, rootRaw, err := n.Roots.Load()
	if err != nil || root == nil {
		t.Fatal(err)
	}
	_, registryRaw, err := n.Ownership.Load()
	if err != nil {
		t.Fatal(err)
	}
	r := sandboxboot.MaintenanceIntent{Version: 1, Action: "commit", TaskID: strings.Repeat("e", 64), Root: *root, BeforeBootID: root.ObservedBootID, PointHistoryDigest: strings.Repeat("a", 64), Phase: "requested", UpdatedAt: time.Now().UTC().Format(time.RFC3339Nano), Commit: &sandboxboot.RootCommitState{Phase: "requested", Binding: sandboxboot.CommitBinding{Base: f.binding.Base, Runtime: f.binding.Runtime, CurrentFstabSHA256: f.binding.MountConfig.SHA256}}}
	raw, err := n.Maintenances.Save(r, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, reconcile := range []func(context.Context) error{n.ReconcileMaintenance, n.Reconcile} {
		if err = reconcile(context.Background()); err == nil {
			t.Fatal("unknown original task reconciled", err)
		}
	}
	if _, err = n.PreflightMaintenance(context.Background(), MaintenanceDraft{Action: "commit", ResourceID: "lv:" + root.Volume.UUID}, true); err == nil {
		t.Fatal("unfinished task allowed new admission")
	}
	_, after, err := n.Roots.Load()
	if err != nil || string(after) != string(rootRaw) {
		t.Fatal("root association changed", err)
	}
	_, after, err = n.Ownership.Load()
	if err != nil || string(after) != string(registryRaw) {
		t.Fatal("registry changed", err)
	}
	_, after, err = n.Maintenances.Load()
	if err != nil || string(after) != string(raw) || f.maintenanceReboots.Load() != 0 {
		t.Fatal("original intent changed or rebooted", err)
	}
}

func TestRetainedCommitNodeRequiresExactBaseSourceSubtree(t *testing.T) {
	for _, relative := range []string{"opt/docker/volumes/backingFsBlockDev", "opt/docker"} {
		if !retainedCommitNode("/overlay/upper/opt/docker", relative) {
			t.Fatal(relative)
		}
	}
	for _, relative := range []string{"opt/docker-other/node", "opt/dockerd/node", "../opt/docker/node", "/opt/docker/node", "opt/docker/../other/node", ""} {
		if retainedCommitNode("/overlay/upper/opt/docker", relative) {
			t.Fatal("foreign subtree", relative)
		}
	}
	for _, source := range []string{"/mnt/docker", "/overlay/upper/../docker", "/overlay/upper/"} {
		if retainedCommitNode(source, "opt/docker/node") {
			t.Fatal("unknown base source", source)
		}
	}
}
