package sandboxapp

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestStatusReadsWaitingAssociationWithoutReconcilingOrReplaying(t *testing.T) {
	n, _, provider, task := awaitingFixture(t)
	_, beforeRoot, err := n.Roots.Load()
	if err != nil {
		t.Fatal(err)
	}
	taskPath := filepath.Join(filepath.Dir(n.Ownership.Path), "tasks", task.ID+".json")
	beforeTask, err := os.ReadFile(taskPath)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		s := n.Status(context.Background())
		if s.State != "starting" || s.Association == nil || s.Association.TaskID != task.ID || s.Association.TaskState != "awaiting-reboot" || len(s.Candidates) != 0 || s.EnableReason == "" {
			t.Fatalf("%+v", s)
		}
	}
	_, afterRoot, err := n.Roots.Load()
	if err != nil {
		t.Fatal(err)
	}
	afterTask, err := os.ReadFile(taskPath)
	if err != nil || !bytes.Equal(beforeTask, afterTask) || !bytes.Equal(beforeRoot, afterRoot) || provider.initializations.Load() != 1 || provider.reboots.Load() != 1 {
		t.Fatal("GET changed durable state or replayed work", err)
	}
}

func TestStatusKeepsFailedAssociationOutOfNewRootSelection(t *testing.T) {
	n, _, provider, task := awaitingFixture(t)
	n.Files.(files)["/proc/sys/kernel/random/boot_id"] = "44444444-4444-4444-8444-444444444444"
	if err := n.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	s := n.Status(context.Background())
	if s.State != "failed" || s.Association == nil || s.Association.TaskID != task.ID || s.Association.TaskState != "failed" || s.Association.Phase != "boot-failed" || s.Association.Reason == "" || len(s.Candidates) != 0 || provider.initializations.Load() != 1 {
		t.Fatalf("%+v", s)
	}
}
