package sandboxboot

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"strings"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/lvm"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"github.com/istoreos/quickstart/backend/modules/storage/statefile"
	"golang.org/x/sys/unix"
)

func checkRestorePoint(r RestoreIntent) error {
	var document any
	raw, err := (statefile.Store{Path: ownership.RootRecoveryPath, Limit: 512 * 1024}).Load(&document)
	if err != nil {
		return err
	}
	if _, err = ownership.RootPointClaims(raw); err != nil {
		return err
	}
	var state struct {
		Records []struct {
			Point        struct{ ID, Owner, SourceID, Scope, State, Consistency string } `json:"point"`
			Pool         ownership.Pool                                                  `json:"pool"`
			Volume       ownership.Volume                                                `json:"volume"`
			SnapshotUUID string                                                          `json:"snapshotUuid"`
			FreezeState  string                                                          `json:"freezeState"`
			Root         *struct {
				TaskID string       `json:"taskId"`
				Base   BaseIdentity `json:"base"`
			} `json:"root"`
			Deletion *struct {
				State string `json:"state"`
			} `json:"deletion"`
		} `json:"records"`
	}
	if json.Unmarshal(raw, &state) != nil {
		return errors.New("ROOT_RESTORE_POINT_UNKNOWN")
	}
	for _, record := range state.Records {
		if record.Point.ID != r.PointID {
			continue
		}
		if record.Root == nil || record.Root.TaskID != r.Root.TaskID || record.Root.Base != r.Base || record.SnapshotUUID != r.SnapshotUUID || record.Pool != r.Root.Pool || record.Volume != r.Root.Volume || record.Point.Owner != "system" || record.Point.SourceID != r.Root.Volume.ID || record.Point.Scope != "root_overlay" || record.Point.State != "available" || record.Point.Consistency != "filesystem" || record.Deletion != nil && record.Deletion.State != "retained" {
			return errors.New("ROOT_RESTORE_POINT_BINDING_CHANGED")
		}
		if record.FreezeState != "released" && record.FreezeState != "boot-recovered" && record.FreezeState != "recovered" {
			return errors.New("ROOT_RESTORE_POINT_FREEZE_UNKNOWN")
		}
		return nil
	}
	return errors.New("ROOT_RESTORE_POINT_MISSING")
}

// Invoked only from immutable Prepare under the existing host lease. No
// retry/continuation path accepts writing, interrupted, rejected or copied.
func executeRestoreBeforeMount(ctx context.Context, root ownership.SandboxRoot, requested RestoreIntent, reader *inventory.Collector) (result error) {
	store := RestoreStore{}
	current, raw, err := store.Load()
	if err != nil {
		return err
	}
	if current == nil || !reflect.DeepEqual(*current, requested) || current.Phase != "requested" || !RestoreRootMatches(*current, root) {
		return errors.New("ROOT_RESTORE_REQUEST_CHANGED")
	}
	intent := *current
	bootRaw, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if err != nil {
		return err
	}
	boot := strings.TrimSpace(string(bootRaw))
	firmware, err := Audit(true)
	if err != nil {
		return err
	}
	if !firmware.RootRestoreCapable() || firmware.ID() != root.FirmwareID || !baseUUIDPattern.MatchString(boot) || boot == intent.BeforeBootID {
		return errors.New("ROOT_RESTORE_IMMUTABLE_REBOOT_REQUIRED")
	}
	save := func() error {
		intent.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
		var e error
		next, e := store.Save(intent, raw)
		if e == nil {
			raw = next
		}
		return e
	}
	defer func() {
		if result != nil {
			result = errors.Join(result, store.RecordFailure(requested))
		}
	}()

	if err = checkRestorePoint(intent); err != nil {
		return err
	}
	base, err := SampleBaseBeforeMount(ctx, root)
	if err != nil {
		return err
	}
	if !intent.Base.Compatible(base) {
		return errors.New("ROOT_RESTORE_BASE_CHANGED")
	}
	check := func(ctx context.Context) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := unchangedControl(&root); err != nil {
			return err
		}
		actual, _, e := store.Load()
		if e != nil {
			return e
		}
		if actual == nil || !reflect.DeepEqual(*actual, intent) {
			return errors.New("ROOT_RESTORE_INTENT_CHANGED")
		}
		if intent.Phase != "requested" && intent.Phase != "writing" && intent.Phase != "copied" {
			return errors.New("ROOT_RESTORE_NO_REPLAY")
		}
		raw, e := os.ReadFile("/proc/sys/kernel/random/boot_id")
		if e != nil || strings.TrimSpace(string(raw)) != boot {
			return errors.New("ROOT_RESTORE_BOOT_CHANGED")
		}
		var mount unix.Statfs_t
		if unix.Statfs("/", &mount) != nil || mount.Type != unix.SQUASHFS_MAGIC || mount.Flags&unix.ST_RDONLY == 0 {
			return errors.New("ROOT_RESTORE_NOT_IMMUTABLE")
		}
		return checkRestorePoint(intent)
	}
	session, err := (lvm.Native{Reader: reader}).OpenOfflineRootRecovery(ctx, root, check)
	if err != nil {
		return err
	}
	defer session.Close()
	phase := func(stage string, progress lvm.RootCopyProgress) error {
		if err := check(ctx); err != nil {
			return err
		}
		switch stage {
		case "planned":
			intent.SourceSHA256 = progress.SourceSHA256
			intent.ChangedBytes = progress.ChangedBytes
		case "writing":
			intent.Phase = "writing"
			intent.WriteBootID = boot
		case "verified":
			after, e := SampleBaseBeforeMount(ctx, root)
			if e != nil {
				return e
			}
			if !intent.Base.Compatible(after) {
				return errors.New("ROOT_RESTORE_BASE_CHANGED_AFTER_COPY")
			}
			intent.Phase = "copied"
			intent.WrittenBytes = progress.WrittenBytes
			intent.VerifiedBytes = progress.VerifiedBytes
		default:
			return errors.New("ROOT_RESTORE_COPY_PHASE_UNKNOWN")
		}
		return save()
	}
	_, err = session.CopyPoint(ctx, intent.PointID, intent.SnapshotUUID, phase)
	return err
}
