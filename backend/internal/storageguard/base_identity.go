package storageguard

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/freeze"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"github.com/istoreos/quickstart/backend/modules/storage/sandboxboot"
)

// Diagnostic owner entry, with no device/path argument and no HTTP write route.
// It reports only the aggregate base identity; no content or filenames escape.
func runBaseIdentity() error {
	return withRunningRoot(func(ctx context.Context, root ownership.SandboxRoot) error {
		identity, err := sandboxboot.SampleBase(ctx, root)
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(identity)
	})
}

func runBootBaseIdentity() error {
	return withRunningRoot(func(ctx context.Context, root ownership.SandboxRoot) error {
		identity, err := sandboxboot.SampleBaseBeforeMount(ctx, root)
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(identity)
	})
}

func runRootRuntimeProof() error {
	return withRunningRoot(func(ctx context.Context, root ownership.SandboxRoot) error {
		if _, err := sandboxboot.Observe(ctx, root); err != nil {
			return err
		}
		if err := freeze.ProbeRootSnapshotRuntime(ctx); err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(struct {
			Protocol string `json:"protocol"`
			Verified bool   `json:"verified"`
		}{"quickstart-root-snapshot-runtime-v1", true})
	})
}

func withRunningRoot(run func(context.Context, ownership.SandboxRoot) error) error {
	if os.Geteuid() != 0 {
		return errors.New("SANDBOX_BASE_ROOT_REQUIRED")
	}
	root, _, err := (ownership.SandboxStore{}).Load()
	if err != nil {
		return err
	}
	if root == nil {
		return sandboxboot.ErrNoControl
	}
	if root.Phase != "active" {
		return errors.New("SANDBOX_BASE_OWNER_NOT_CONFIRMED")
	}
	manager := execution.New(inventory.New(inventory.SystemHost{}), filepath.Join(sandboxboot.BaseControl, "tasks"))
	task, err := manager.Peek(root.TaskID)
	if err != nil {
		return err
	}
	if task.State != "succeeded" || task.Plan.Request.Action != "root-sandbox-enable" {
		return errors.New("SANDBOX_BASE_OWNER_NOT_CONFIRMED")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	return manager.WithHostLease(ctx, func(ctx context.Context) error {
		return run(ctx, *root)
	})
}
