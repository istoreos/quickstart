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
	"github.com/istoreos/quickstart/backend/modules/storage/lvm"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"github.com/istoreos/quickstart/backend/modules/storage/recovery"
	"github.com/istoreos/quickstart/backend/modules/storage/sandboxboot"
)

func runRootDelete() error { return runRootDeleteMode(false) }
func runRootDeleteMode(cleanup bool) error {
	if os.Geteuid() != 0 {
		return errors.New("ROOT_DELETE_ROOT_REQUIRED")
	}
	var request freeze.RootDeleteRequest
	d := json.NewDecoder(io.LimitReader(os.Stdin, 96*1024))
	d.DisallowUnknownFields()
	if err := d.Decode(&request); err != nil {
		return err
	}
	if (request.RestoreTaskID != "") != cleanup {
		return errors.New("ROOT_DELETE_OPERATION_SCOPE_CHANGED")
	}
	if d.Decode(new(any)) != io.EOF {
		return errors.New("ROOT_DELETE_INPUT_INVALID")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	reader := inventory.New(inventory.SystemHost{})
	m := execution.New(reader, filepath.Join(sandboxboot.BaseControl, "tasks"))
	return m.WithInheritedHostLease(ctx, func(ctx context.Context) error {
		actual, _, err := (ownership.SandboxStore{}).Load()
		if err != nil {
			return err
		}
		if actual == nil || !reflect.DeepEqual(*actual, request.Root) {
			return errors.New("ROOT_DELETE_OWNER_CHANGED")
		}
		if err = recovery.CheckRootDeleteIntent(ctx, request); err != nil {
			return err
		}
		if _, err = sandboxboot.Observe(ctx, *actual); err != nil {
			return err
		}
		if _, err = lvm.InspectRootPointDeletion(reader.Snapshot(ctx, true), *actual, request.PointID, request.SnapshotUUID); err != nil {
			return err
		}
		return freeze.RunRootLVMDelete(ctx, request)
	})
}
