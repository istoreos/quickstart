package sandboxboot

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"github.com/istoreos/quickstart/backend/modules/storage/lvm"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"golang.org/x/sys/unix"
)

// Only the immutable pre-root entry constructs this owner. The backend has
// read-only qualification plus an external intent, never this effect seam.
type rootCommitOperation struct {
	root        ownership.SandboxRoot
	intent      MaintenanceIntent
	raw         []byte
	boot        string
	fw          Firmware
	reader      *inventory.Collector
	maintenance MaintenanceStore
}

func prepareRootCommit(ctx context.Context, root ownership.SandboxRoot, reader *inventory.Collector) (*rootCommitOperation, error) {
	r, raw, err := (MaintenanceStore{}).Load()
	if err != nil || r == nil || r.Action != "commit" {
		return nil, err
	}
	if !lease.Held(ctx) {
		return nil, errors.New("ROOT_COMMIT_HOST_LEASE_REQUIRED")
	}
	task, err := execution.New(reader, filepath.Join(BaseControl, "tasks")).Peek(r.TaskID)
	if err != nil {
		return nil, err
	}
	fw, err := Audit(true)
	if err != nil {
		return nil, err
	}
	bootRaw, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if err != nil {
		return nil, err
	}
	boot := strings.TrimSpace(string(bootRaw))
	effect, err := commitBootDecision(r, root, fw, boot, task)
	if err != nil || !effect {
		return nil, err
	}
	o := &rootCommitOperation{root: root, intent: *r, raw: raw, boot: boot, fw: fw, reader: reader}
	if err = o.beforeMount(ctx); err != nil {
		return nil, errors.Join(err, o.fail())
	}
	return o, nil
}

func (o *rootCommitOperation) check(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !lease.Held(ctx) {
		return errors.New("ROOT_COMMIT_HOST_LEASE_REQUIRED")
	}
	if err := CheckCommitOverlayProfile(); err != nil {
		return err
	}
	if err := unchangedControl(&o.root); err != nil {
		return err
	}
	r, raw, err := o.maintenance.Load()
	if err != nil {
		return err
	}
	if r == nil || !bytes.Equal(raw, o.raw) || !reflect.DeepEqual(*r, o.intent) {
		return errors.New("ROOT_COMMIT_INTENT_CHANGED")
	}
	boot, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if err != nil || strings.TrimSpace(string(boot)) != o.boot {
		return errors.New("ROOT_COMMIT_WRITE_BOOT_CHANGED")
	}
	var fs unix.Statfs_t
	if unix.Statfs("/", &fs) != nil || fs.Type != unix.SQUASHFS_MAGIC || fs.Flags&unix.ST_RDONLY == 0 {
		return errors.New("ROOT_COMMIT_NOT_IMMUTABLE")
	}
	history, err := resetPointHistory(o.root)
	if err != nil {
		return err
	}
	if history != o.intent.PointHistoryDigest {
		return errors.New("ROOT_COMMIT_POINT_HISTORY_CHANGED")
	}
	return (RestoreStore{}).CheckNoPending()
}

func (o *rootCommitOperation) facts(ctx context.Context, mounted bool) error {
	if err := o.check(ctx); err != nil {
		return err
	}
	s := o.reader.Snapshot(ctx, true)
	registry, _, err := (ownership.Store{Path: filepath.Join(BaseControl, "system-volumes.json")}).Load()
	if err != nil {
		return err
	}
	facts, _, err := Proof(s, o.root, registry)
	if err != nil {
		return err
	}
	if err = baseProof(s, o.root); err != nil {
		return err
	}
	if mounted {
		err = resetStageScope(facts, o.root)
	} else {
		err = unmountedRoot(facts, o.root)
	}
	if err != nil {
		return err
	}
	size, err := strconv.ParseUint(o.root.Volume.ReservationBytes, 10, 64)
	if err != nil {
		return err
	}
	return lvm.RootWriteHeadroom(facts.Pool, size)
}

func (o *rootCommitOperation) beforeMount(ctx context.Context) error {
	if err := o.facts(ctx, false); err != nil {
		return err
	}
	b, err := sampleActualBase(ctx, o.root)
	if err != nil {
		return err
	}
	if !o.intent.Commit.Binding.Base.Compatible(b) {
		return errors.New("ROOT_COMMIT_BASE_CHANGED")
	}
	return CheckBaseRuntime(ctx, o.root, o.intent.Commit.Binding.Runtime, true)
}

func (o *rootCommitOperation) save() error {
	o.intent.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	raw, err := o.maintenance.Save(o.intent, o.raw)
	if err == nil {
		o.raw = raw
	}
	return err
}

func (o *rootCommitOperation) fail() error {
	r, raw, err := o.maintenance.Load()
	if err != nil {
		return err
	}
	if r == nil || r.Action != "commit" || r.Phase != "armed" || !sameMaintenanceBinding(*r, o.intent) {
		return errors.New("ROOT_COMMIT_FAILURE_INTENT_CHANGED")
	}
	switch r.Commit.Phase {
	case "requested":
		r.Commit.Phase = "rejected"
		r.Commit.BootID = o.boot
	case "staging", "writing", "clearing":
		if r.Commit.BootID != o.boot {
			return errors.New("ROOT_COMMIT_FAILURE_BOOT_CHANGED")
		}
		r.Commit.Phase = "interrupted"
	default:
		return nil
	}
	o.intent, o.raw = *r, raw
	return o.save()
}
