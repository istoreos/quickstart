package sandboxboot

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/appmount"
	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"github.com/istoreos/quickstart/backend/modules/storage/lvm"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"github.com/istoreos/quickstart/backend/modules/storage/statefile"
	"golang.org/x/sys/unix"
)

type rootResetOperation struct {
	root        ownership.SandboxRoot
	intent      MaintenanceIntent
	raw         []byte
	boot        string
	reader      *inventory.Collector
	maintenance MaintenanceStore
}

func resetPointHistory(root ownership.SandboxRoot) (string, error) {
	var value json.RawMessage
	raw, err := (statefile.Store{Path: ownership.RootRecoveryPath, Limit: 512 * 1024}).Load(&value)
	if err != nil {
		return "", err
	}
	if raw != nil {
		claims, err := ownership.RootPointClaims(raw)
		if err != nil {
			return "", err
		}
		if err = ownership.CheckRootPointsIdle(root, claims); err != nil {
			return "", err
		}
		for _, claim := range claims {
			if claim.Volume.UUID == root.Volume.UUID && claim.RootTaskID != root.TaskID {
				return "", errors.New("ROOT_RESET_POINT_ORIGINAL_OWNER_CHANGED")
			}
		}
	}
	hash := sha256.Sum256(raw)
	return hex.EncodeToString(hash[:]), nil
}

// Read before any root mount. Only a fully bound original awaiting-reboot
// request returns an effect owner. Incomplete/partial intent blocks activation.
func prepareRootReset(ctx context.Context, root ownership.SandboxRoot, reader *inventory.Collector) (*rootResetOperation, error) {
	r, raw, err := (MaintenanceStore{}).Load()
	if err != nil || r == nil || r.Action != "reset" {
		return nil, err
	}
	if !lease.Held(ctx) {
		return nil, errors.New("ROOT_RESET_HOST_LEASE_REQUIRED")
	}
	task, err := execution.New(reader, filepath.Join(BaseControl, "tasks")).Peek(r.TaskID)
	if err != nil {
		return nil, err
	}
	firmware, err := Audit(true)
	if err != nil {
		return nil, err
	}
	bootRaw, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if err != nil {
		return nil, err
	}
	boot := strings.TrimSpace(string(bootRaw))
	effect, err := resetBootDecision(r, root, firmware, boot, task)
	if err != nil || !effect {
		return nil, err
	}
	op := &rootResetOperation{root: root, intent: *r, raw: raw, boot: boot, reader: reader}
	if err = op.beforeMount(ctx); err != nil {
		return nil, errors.Join(err, op.fail())
	}
	return op, nil
}

func (o *rootResetOperation) check(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !lease.Held(ctx) {
		return errors.New("ROOT_RESET_HOST_LEASE_REQUIRED")
	}
	if err := unchangedControl(&o.root); err != nil {
		return err
	}
	current, raw, err := o.maintenance.Load()
	if err != nil {
		return err
	}
	if current == nil || !bytes.Equal(raw, o.raw) || !reflect.DeepEqual(*current, o.intent) {
		return errors.New("ROOT_RESET_INTENT_CHANGED")
	}
	boot, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if err != nil || strings.TrimSpace(string(boot)) != o.boot {
		return errors.New("ROOT_RESET_WRITE_BOOT_CHANGED")
	}
	var mount unix.Statfs_t
	if unix.Statfs("/", &mount) != nil || mount.Type != unix.SQUASHFS_MAGIC || mount.Flags&unix.ST_RDONLY == 0 {
		return errors.New("ROOT_RESET_NOT_IMMUTABLE")
	}
	history, err := resetPointHistory(o.root)
	if err != nil {
		return err
	}
	if history != o.intent.PointHistoryDigest {
		return errors.New("ROOT_RESET_POINT_HISTORY_CHANGED")
	}
	return (RestoreStore{}).CheckNoPending()
}

func (o *rootResetOperation) beforeMount(ctx context.Context) error {
	if err := o.check(ctx); err != nil {
		return err
	}
	base, err := SampleBaseBeforeMount(ctx, o.root)
	if err != nil {
		return err
	}
	if !o.intent.Reset.Binding.Base.Compatible(base) {
		return errors.New("ROOT_RESET_BASE_CHANGED")
	}
	if err = CheckBaseRuntime(ctx, o.root, o.intent.Reset.Binding.Runtime, true); err != nil {
		return err
	}
	snapshot := o.reader.Snapshot(ctx, true)
	registry, _, err := (ownership.Store{Path: filepath.Join(BaseControl, "system-volumes.json")}).Load()
	if err != nil {
		return err
	}
	facts, _, err := Proof(snapshot, o.root, registry)
	if err != nil {
		return err
	}
	if err = unmountedRoot(facts, o.root); err != nil {
		return err
	}
	size, err := strconv.ParseUint(o.root.Volume.ReservationBytes, 10, 64)
	if err != nil {
		return err
	}
	return lvm.RootWriteHeadroom(facts.Pool, size)
}

func (o *rootResetOperation) save() error {
	o.intent.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	raw, err := o.maintenance.Save(o.intent, o.raw)
	if err == nil {
		o.raw = raw
	}
	return err
}

func (o *rootResetOperation) fail() error {
	current, raw, err := o.maintenance.Load()
	if err != nil {
		return err
	}
	// A failed rename/directory sync may have persisted the next phase. Read
	// the same owner's actual journal instead of trusting the caller's old raw
	// bytes or reverting it to a request that another boot could execute again.
	if current == nil || current.Action != "reset" || current.Phase != "armed" || !sameMaintenanceBinding(*current, o.intent) {
		return errors.New("ROOT_RESET_FAILURE_INTENT_CHANGED")
	}
	switch current.Reset.Phase {
	case "requested":
		current.Reset.Phase = "rejected"
		current.Reset.BootID = o.boot
	case "writing":
		if current.Reset.BootID != o.boot {
			return errors.New("ROOT_RESET_FAILURE_BOOT_CHANGED")
		}
		current.Reset.Phase = "interrupted"
	default:
		return nil
	}
	o.intent, o.raw = *current, raw
	return o.save()
}

func resetStageScope(facts lvm.RecoveryFacts, root ownership.SandboxRoot) error {
	for _, resource := range []inventory.Resource{facts.Origin, facts.Filesystem} {
		if len(resource.Mounts) != 1 || resource.Mounts[0] != Stage || resource.ReadOnly {
			return errors.New("ROOT_RESET_MOUNT_SCOPE_CHANGED")
		}
		for _, consumer := range resource.Consumers {
			// The collector records our own verified Stage mount as a consumer.
			// verifyMount/marker/FD checks qualify its exact device and mount
			// instance; every other mount or application remains a conflict.
			if consumer.ID != root.ConsumerID() && consumer.ID != "mount:"+Stage {
				return errors.New("ROOT_RESET_OTHER_CONSUMER")
			}
		}
	}
	return nil
}

// Called only after the existing Prepare proved/mounted the same root at Stage
// and checked its marker/directories. Returned errors must normally unmount
// Stage and fall back to base, never select the possibly partial root.
func (o *rootResetOperation) clear(ctx context.Context, majorMinor string) (result error) {
	defer func() {
		if result != nil {
			result = errors.Join(result, o.fail())
		}
	}()
	upper, err := appmount.Open(filepath.Join(Stage, "upper"), false)
	if err != nil {
		return err
	}
	defer upper.Close()
	work, err := appmount.Open(filepath.Join(Stage, "work"), false)
	if err != nil {
		return err
	}
	defer work.Close()
	var upperBefore, workBefore unix.Stat_t
	if unix.Fstat(int(upper.Fd()), &upperBefore) != nil || unix.Fstat(int(work.Fd()), &workBefore) != nil {
		return errors.New("ROOT_RESET_DIRECTORIES_UNKNOWN")
	}
	admit := func(ctx context.Context) error {
		if err := o.check(ctx); err != nil {
			return err
		}
		if err := verifyMount(Stage, majorMinor); err != nil {
			return err
		}
		if err := CheckMarker(Stage, o.root); err != nil {
			return err
		}
		for _, item := range []struct {
			name   string
			before unix.Stat_t
		}{{"upper", upperBefore}, {"work", workBefore}} {
			fd, e := appmount.Open(filepath.Join(Stage, item.name), false)
			if e != nil {
				return e
			}
			var actual unix.Stat_t
			e = unix.Fstat(int(fd.Fd()), &actual)
			fd.Close()
			if e != nil || actual.Dev != item.before.Dev || actual.Ino != item.before.Ino || actual.Mode != item.before.Mode {
				return errors.New("ROOT_RESET_TOP_DIRECTORY_CHANGED")
			}
		}
		snapshot := o.reader.Snapshot(ctx, true)
		registry, _, err := (ownership.Store{Path: filepath.Join(BaseControl, "system-volumes.json")}).Load()
		if err != nil {
			return err
		}
		facts, _, err := Proof(snapshot, o.root, registry)
		if err != nil {
			return err
		}
		if err = baseProof(snapshot, o.root); err != nil {
			return err
		}
		if err = resetStageScope(facts, o.root); err != nil {
			return err
		}
		size, err := strconv.ParseUint(o.root.Volume.ReservationBytes, 10, 64)
		if err != nil {
			return err
		}
		return lvm.RootWriteHeadroom(facts.Pool, size)
	}
	phase := func(name string, progress rootResetProgress) error {
		if err := admit(ctx); err != nil {
			return err
		}
		switch name {
		case "writing":
			// Last complete current/base comparison before admitting any unlink.
			// During deletion the old upper is intentionally incomplete; it is
			// never used as a configuration view again until empty readback.
			registry, _, err := (ownership.Store{Path: filepath.Join(BaseControl, "system-volumes.json")}).Load()
			if err != nil {
				return err
			}
			config, err := InspectResetMountConfig(ctx, o.root, registry, true)
			if err != nil {
				return err
			}
			if config != o.intent.Reset.Binding.MountConfig {
				return errors.New(resetMountDifferent)
			}
			o.intent.Reset.Phase = "writing"
			o.intent.Reset.BootID = o.boot
		case "prepared":
			base, err := sampleActualBase(ctx, o.root)
			if err != nil {
				return err
			}
			if !o.intent.Reset.Binding.Base.Compatible(base) {
				return errors.New("ROOT_RESET_BASE_CHANGED_AFTER_CLEAR")
			}
			if err = CheckBaseRuntime(ctx, o.root, o.intent.Reset.Binding.Runtime, true); err != nil {
				return err
			}
			o.intent.Reset.Phase = "prepared"
		default:
			return errors.New("ROOT_RESET_EFFECT_PHASE_UNKNOWN")
		}
		o.intent.Reset.Progress = &progress
		return o.save()
	}
	_, err = clearRootUpperWork(ctx, upper, work, rootResetHooks{Admit: admit, Phase: phase, Sync: func() error { return unix.Syncfs(int(upper.Fd())) }})
	return err
}
