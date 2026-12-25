package storageguard

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/freeze"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"github.com/istoreos/quickstart/backend/modules/storage/recovery"
	"github.com/istoreos/quickstart/backend/modules/storage/sandboxboot"
)

func runRootSnapshot() error {
	if os.Geteuid() != 0 {
		return errors.New("ROOT_SNAPSHOT_ROOT_REQUIRED")
	}
	var request freeze.RootSnapshotRequest
	d := json.NewDecoder(io.LimitReader(os.Stdin, 96*1024))
	d.DisallowUnknownFields()
	if err := d.Decode(&request); err != nil {
		return err
	}
	if d.Decode(new(any)) != io.EOF {
		return errors.New("ROOT_SNAPSHOT_INPUT_INVALID")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	m := execution.New(inventory.New(inventory.SystemHost{}), filepath.Join(sandboxboot.BaseControl, "tasks"))
	return m.WithInheritedHostLease(ctx, func(ctx context.Context) error {
		actual, _, err := (ownership.SandboxStore{}).Load()
		if err != nil {
			return err
		}
		if actual == nil || !reflect.DeepEqual(*actual, request.Root) {
			return errors.New("ROOT_SNAPSHOT_OWNER_CHANGED")
		}
		if err = recovery.CheckRootPointIntent(ctx, request); err != nil {
			return err
		}
		if _, err = sandboxboot.Observe(ctx, *actual); err != nil {
			return err
		}
		return freeze.RunRootLVMSnapshot(ctx, request)
	})
}
