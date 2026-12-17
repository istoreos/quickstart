package sandboxapp

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"github.com/istoreos/quickstart/backend/modules/storage/sandboxboot"
)

type activationFixture struct {
	preparationFixture
	service             Service
	initializations     atomic.Int32
	reboots             atomic.Int32
	failure             error
	formatAttempt       bool
	rebootError         error
	observation         sandboxboot.Observation
	observationError    error
	admitted            bool
	rootWrittenFirst    bool
	waitingBeforeReboot bool
	leaseReleased       bool
}

func (f *activationFixture) Observe(context.Context, ownership.SandboxRoot) (sandboxboot.Observation, error) {
	return f.observation, f.observationError
}

func (f *activationFixture) Initialize(ctx context.Context, root ownership.SandboxRoot, allowFormat bool, check func(context.Context) error) error {
	f.initializations.Add(1)
	f.admitted = lease.Held(ctx) && lease.TaskID(ctx) == root.TaskID && allowFormat
	stored, _, err := f.service.Roots.Load()
	if err != nil {
		return err
	}
	f.rootWrittenFirst = stored != nil && *stored == root && stored.Phase == "initializing"
	if err = check(ctx); err != nil {
		return err
	}
	if f.formatAttempt {
		return lease.Run(ctx, "格式化新建卷为EXT4", func() error { return f.failure })
	}
	return f.failure
}
func (f *activationFixture) Reboot(ctx context.Context) error {
	f.leaseReleased = !lease.Held(ctx)
	root, _, err := f.service.Roots.Load()
	if err != nil {
		return err
	}
	task, err := f.service.Tasks.Get(root.TaskID)
	if err != nil {
		return err
	}
	f.waitingBeforeReboot = root.Phase == "boot-requested" && task.State == execution.AwaitingReboot
	f.reboots.Add(1)
	return f.rebootError
}
func waitStartTask(t *testing.T, n Service, id string) execution.Task {
	t.Helper()
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); {
		task, err := n.Tasks.Get(id)
		if err != nil {
			t.Fatal(err)
		}
		if task.State != "queued" && task.State != "running" {
			return task
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("task pending")
	return execution.Task{}
}
func TestRootStartJournalsAssociationBeforeProviderAndWaitsForVerifiedBoot(t *testing.T) {
	n, _, _ := startFixture(t)
	f := &activationFixture{service: n}
	n.Preparation = f
	f.service = n
	preview, err := n.Preflight(context.Background(), Draft{Kind: "enable", ResourceID: "lv:volume1"}, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, args := range []struct {
		typed string
		ack   bool
	}{{Confirmation, false}, {"initialize", true}} {
		if _, err = n.Apply(context.Background(), preview.Plan, "root-confirm-guard", args.typed, args.ack, true); err == nil {
			t.Fatal("missing final consent accepted")
		}
	}
	if f.initializations.Load() != 0 {
		t.Fatal("confirmation wrote")
	}
	task, err := n.Apply(context.Background(), preview.Plan, "root-start-one", Confirmation, true, true)
	if err != nil {
		t.Fatal(err)
	}
	task = waitStartTask(t, n, task.ID)
	for deadline := time.Now().Add(time.Second); f.reboots.Load() == 0 && time.Now().Before(deadline); {
		time.Sleep(time.Millisecond)
	}
	if task.State != execution.AwaitingReboot || !f.admitted || !f.rootWrittenFirst || !f.waitingBeforeReboot || !f.leaseReleased || f.reboots.Load() != 1 {
		t.Fatalf("state=%s admitted=%v intent=%v waiting=%v released=%v reboots=%d", task.State, f.admitted, f.rootWrittenFirst, f.waitingBeforeReboot, f.leaseReleased, f.reboots.Load())
	}
	again, err := n.Apply(context.Background(), preview.Plan, "root-start-one", Confirmation, true, true)
	if err != nil || again.ID != task.ID || f.initializations.Load() != 1 || f.reboots.Load() != 1 {
		t.Fatal("retry replayed initializer", err)
	}
}
func TestFailedPreparationRetainsReservationAndNeverRequestsReboot(t *testing.T) {
	n, _, _ := startFixture(t)
	f := &activationFixture{service: n, failure: errors.New("FS_VERIFICATION_FAILED")}
	n.Preparation = f
	f.service = n
	preview, err := n.Preflight(context.Background(), Draft{Kind: "enable", ResourceID: "lv:volume1"}, true)
	if err != nil {
		t.Fatal(err)
	}
	task, err := n.Apply(context.Background(), preview.Plan, "root-start-failed", Confirmation, true, true)
	if err != nil {
		t.Fatal(err)
	}
	task = waitStartTask(t, n, task.ID)
	root, _, err := n.Roots.Load()
	if err != nil || root == nil || root.Phase != "initializing" || root.TaskID != task.ID || task.State != "failed" || f.reboots.Load() != 0 {
		t.Fatal(task, root, err)
	}
	if _, err = n.Preflight(context.Background(), Draft{Kind: "enable", ResourceID: "lv:volume1"}, true); err == nil {
		t.Fatal("replaced pending association")
	}
}
