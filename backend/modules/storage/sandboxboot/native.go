package sandboxboot

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/appmount"
	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/ext4"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"github.com/istoreos/quickstart/backend/modules/storage/statefile"
	"golang.org/x/sys/unix"
)

var ErrNoControl = errors.New("SANDBOX_NO_CONTROL")

// The pre-root collector reads ownership from the actual base filesystem,
// before /etc exists as the final merged root. No synthetic device identity or
// relaxed read state is supplied.
type bootHost struct{ inventory.SystemHost }

func (h bootHost) ReadFile(path string) ([]byte, error) {
	if path == ownership.Path {
		_, raw, err := (ownership.Store{Path: filepath.Join(BaseControl, "system-volumes.json")}).Load()
		if err == nil && raw == nil {
			return nil, os.ErrNotExist
		}
		return raw, err
	}
	return h.SystemHost.ReadFile(path)
}

type Marker struct {
	Version  int    `json:"version"`
	Protocol string `json:"protocol"`
	PoolID   string `json:"poolId"`
	VGUUID   string `json:"vgUuid"`
	LVUUID   string `json:"lvUuid"`
	FSUUID   string `json:"fsUuid"`
}

func VolumeMarker(root ownership.SandboxRoot) Marker {
	return Marker{1, ownership.SandboxProtocol, root.Pool.ID, root.Pool.VGUUID, root.Volume.UUID, root.Volume.FSUUID}
}
func CheckMarker(path string, root ownership.SandboxRoot) error {
	var marker Marker
	raw, err := (statefile.Store{Path: filepath.Join(path, ".quickstart-root.json"), Limit: 16384}).Load(&marker)
	if err != nil {
		return err
	}
	if raw == nil || marker != VolumeMarker(root) {
		return errors.New("SANDBOX_VOLUME_MARKER_CHANGED")
	}
	return nil
}
func WriteMarker(path string, root ownership.SandboxRoot) error {
	store := statefile.Store{Path: filepath.Join(path, ".quickstart-root.json"), Limit: 16384}
	var marker Marker
	raw, err := store.Load(&marker)
	if err != nil {
		return err
	}
	if raw != nil {
		if marker != VolumeMarker(root) {
			return errors.New("SANDBOX_VOLUME_MARKER_CHANGED")
		}
		return nil
	}
	_, err = store.Save(VolumeMarker(root), nil)
	return err
}

func baseProof(s inventory.Snapshot, root ownership.SandboxRoot) error {
	dir, err := appmount.Open("/overlay", false)
	if err != nil {
		return err
	}
	defer dir.Close()
	m, _, err := appmount.Probe(dir)
	if err != nil {
		return err
	}
	if m.Target != "/overlay" || m.Root != "/" {
		return errors.New("SANDBOX_BASE_MOUNT_CHANGED")
	}
	count := 0
	for _, r := range s.Resources {
		if r.Kind == "filesystem" && r.Details["majorMinor"] == m.Device {
			count++
			if r.ReadState != inventory.Fresh || r.Filesystem != "ext4" || r.Identity.UUID != root.BaseUUID || r.Details["ext4GeometryState"] != "fresh" {
				return errors.New("SANDBOX_BASE_CHANGED")
			}
		}
	}
	if count != 1 {
		return errors.New("SANDBOX_BASE_UNKNOWN")
	}
	return nil
}
func bootRecord(early bool) (*ownership.SandboxRoot, error) {
	root, _, err := (ownership.SandboxStore{}).Load()
	if err != nil {
		return nil, err
	}
	if root == nil {
		return nil, ErrNoControl
	}
	firmware, err := Audit(early)
	if err != nil {
		return nil, err
	}
	if firmware.ID() != root.FirmwareID {
		return nil, errors.New("SANDBOX_FIRMWARE_CHANGED")
	}
	if firmware.RootCommitCapable() {
		if _, _, err = (baseGenerationStore{}).load(*root); err != nil {
			return nil, err
		}
	}
	boot, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(string(boot)) == root.BeforeBootID {
		return nil, errors.New("SANDBOX_REBOOT_NOT_OBSERVED")
	}
	if root.Phase != "prepared" && root.Phase != "boot-requested" && root.Phase != "active" {
		return nil, errors.New("SANDBOX_NOT_PREPARED")
	}
	return root, nil
}

func unchangedControl(root *ownership.SandboxRoot) error {
	current, _, err := (ownership.SandboxStore{}).Load()
	if err != nil {
		return err
	}
	if current == nil || !reflect.DeepEqual(*current, *root) {
		return errors.New("SANDBOX_CONTROL_CHANGED")
	}
	return nil
}

func trustedControlDirectory() error {
	dir, err := appmount.Open(BaseControl, false)
	if err != nil {
		return err
	}
	return dir.Close()
}

// Prepare runs after native LVM activation and base mounting, before extroot
// and the root overlay. A bad managed intent must never fall through to a
// legacy fstab entry that could replay an old sandbox.
func Prepare(ctx context.Context) error {
	pending, _, intentError := (RestoreStore{}).Load()
	if intentError != nil {
		return intentError
	}
	maintenance, _, maintenanceError := (MaintenanceStore{}).Load()
	if maintenanceError != nil {
		return maintenanceError
	}
	root, err := bootRecord(true)
	if err != nil {
		if errors.Is(err, ErrNoControl) && maintenance != nil && maintenance.Action == "reset" {
			return errors.New("ROOT_RESET_ROOT_CONTROL_MISSING")
		}
		if errors.Is(err, ErrNoControl) && maintenance != nil && maintenance.Action == "commit" {
			return errors.New("ROOT_COMMIT_ROOT_CONTROL_MISSING")
		}
		if errors.Is(err, ErrNoControl) && pending != nil {
			return errors.New("ROOT_RESTORE_ROOT_CONTROL_MISSING")
		}
		return err
	}
	reader := inventory.New(bootHost{})
	if err = trustedControlDirectory(); err != nil {
		return err
	}
	manager := execution.New(reader, filepath.Join(BaseControl, "tasks"))
	return manager.WithHostLease(ctx, func(ctx context.Context) (result error) {
		if err := unchangedControl(root); err != nil {
			return err
		}
		commit, err := prepareRootCommit(ctx, *root, reader)
		if err != nil {
			return err
		}
		defer func() {
			if result != nil && commit != nil {
				result = errors.Join(result, commit.fail())
			}
		}()
		reset, err := prepareRootReset(ctx, *root, reader)
		if err != nil {
			return err
		}
		defer func() {
			if result != nil && reset != nil {
				result = errors.Join(result, reset.fail())
			}
		}()
		// Read the external intent before filesystem probing/mount. Missing is
		// normal legacy operation; malformed or incomplete intent fails closed.
		intent, _, err := (RestoreStore{}).Load()
		if err != nil {
			return err
		}
		if intent != nil {
			if intent.Phase == "requested" || intent.Phase == "copied" {
				task, err := execution.New(reader, filepath.Join(BaseControl, "tasks")).Peek(intent.TaskID)
				if err != nil {
					return err
				}
				if !MatchesRestoreTask(task, *intent) {
					return errors.New("ROOT_RESTORE_ORIGINAL_TASK_UNKNOWN")
				}
			}
			firmware, err := Audit(true)
			if err != nil {
				return err
			}
			boot, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
			if err != nil {
				return err
			}
			if intent.Phase == "requested" {
				if err = executeRestoreBeforeMount(ctx, *root, *intent, reader); err != nil {
					return err
				}
				intent, _, err = (RestoreStore{}).Load()
				if err != nil || intent == nil {
					return errors.Join(err, errors.New("ROOT_RESTORE_RESULT_MISSING"))
				}
			}
			if err = restoreBootDecision(intent, *root, firmware, strings.TrimSpace(string(boot))); err != nil {
				return err
			}
		}
		s := reader.Snapshot(ctx, true)
		if err := baseProof(s, *root); err != nil {
			return err
		}
		registry, _, err := (ownership.Store{Path: filepath.Join(BaseControl, "system-volumes.json")}).Load()
		if err != nil {
			return err
		}
		facts, binding, err := Proof(s, *root, registry)
		if err != nil {
			return err
		}
		if err = unmountedRoot(facts, *root); err != nil {
			return err
		}
		dir, err := appmount.Open(Stage, true)
		if err != nil {
			return err
		}
		err = (ext4.System{}).MountFilesystemAt(ctx, facts.Origin, dir, binding)
		dir.Close()
		if err != nil {
			return err
		}
		// Reopen after mount; the original target FD still refers to the old
		// underlying directory and cannot prove the mounted filesystem.
		if err = verifyMount(Stage, binding.MajorMinor); err != nil {
			return err
		}
		if err = CheckMarker(Stage, *root); err != nil {
			unix.Unmount(Stage, 0)
			return err
		}
		for _, name := range []string{"upper", "work"} {
			dir, err = appmount.Open(filepath.Join(Stage, name), false)
			if err != nil {
				unix.Unmount(Stage, 0)
				return err
			}
			if name == "upper" {
				if err = CheckRootMode(dir); err != nil {
					dir.Close()
					return errors.Join(err, unix.Unmount(Stage, 0))
				}
			}
			dir.Close()
		}
		for _, name := range []string{".reset", ".commit", ".upgrading"} {
			if _, err = os.Lstat(filepath.Join(Stage, name)); !os.IsNotExist(err) {
				unix.Unmount(Stage, 0)
				return errors.New("SANDBOX_LEGACY_INTENT_PRESENT")
			}
		}
		if commit == nil {
			if err = (commitFenceStore{}).check(nil); err != nil {
				return errors.Join(err, unix.Unmount(Stage, 0))
			}
		} else if err = commit.execute(ctx, binding.MajorMinor); err != nil {
			return errors.Join(err, unix.Unmount(Stage, 0))
		}
		if reset != nil {
			if err = reset.clear(ctx, binding.MajorMinor); err != nil {
				return errors.Join(err, unix.Unmount(Stage, 0))
			}
		}
		return nil
	})
}
func verifyMount(path, device string) error {
	dir, err := appmount.Open(path, false)
	if err != nil {
		return err
	}
	defer dir.Close()
	m, _, err := appmount.Probe(dir)
	if err != nil {
		return err
	}
	if m.Target != path || m.Root != "/" || m.Device != device {
		return errors.New("SANDBOX_MOUNT_CHANGED")
	}
	return nil
}
func sameControl(target string) error {
	a, err := appmount.Open(BaseControl, false)
	if err != nil {
		return err
	}
	defer a.Close()
	b, err := appmount.Open(target, false)
	if err != nil {
		return err
	}
	defer b.Close()
	ai, err := a.Stat()
	if err != nil {
		return err
	}
	bi, err := b.Stat()
	if err != nil {
		return err
	}
	if !os.SameFile(ai, bi) {
		return errors.New("SANDBOX_CONTROL_NOT_EXTERNAL")
	}
	return nil
}
func verifyOverlay(prepared bool, device string) error {
	raw, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		return err
	}
	var root inventory.RootOverlay
	if prepared {
		root, err = inventory.InspectPreparedRoot(raw)
	} else {
		root, err = inventory.InspectRootOverlay(raw)
	}
	if err != nil {
		return err
	}
	if root.Device != device || root.MountPoint != "/ext_overlay" || root.Lower != "/overlay/upper:/" {
		return errors.New("SANDBOX_ROOT_NOT_SELECTED")
	}
	return nil
}

// BindControl is called after the new merged root exists, before pivot. Global
// tasks and ownership stay on the base even when root snapshots are restored.
func BindControl(ctx context.Context) error {
	root, err := bootRecord(true)
	if err != nil {
		return err
	}
	reader := inventory.New(bootHost{})
	if err = trustedControlDirectory(); err != nil {
		return err
	}
	return execution.New(reader, filepath.Join(BaseControl, "tasks")).WithHostLease(ctx, func(ctx context.Context) error { return bindControl(ctx, root, reader) })
}
func bindControl(ctx context.Context, root *ownership.SandboxRoot, reader *inventory.Collector) error {
	if err := unchangedControl(root); err != nil {
		return err
	}
	s := reader.Snapshot(ctx, true)
	registry, _, err := (ownership.Store{Path: filepath.Join(BaseControl, "system-volumes.json")}).Load()
	if err != nil {
		return err
	}
	facts, _, err := Proof(s, *root, registry)
	if err != nil {
		return err
	}
	if err = baseProof(s, *root); err != nil {
		return err
	}
	if err = verifyOverlay(true, facts.Origin.Details["majorMinor"]); err != nil {
		return err
	}
	source, err := appmount.Open(BaseControl, false)
	if err != nil {
		return err
	}
	defer source.Close()
	target, err := appmount.Open("/mnt/etc/quickstart/storage", true)
	if err != nil {
		return err
	}
	defer target.Close()
	if err = unix.Mount(fdPath(source), fdPath(target), "", unix.MS_BIND, ""); err != nil {
		return err
	}
	return sameControl("/mnt/etc/quickstart/storage")
}
func fdPath(f *os.File) string { return "/proc/self/fd/" + strconv.FormatUint(uint64(f.Fd()), 10) }

// Verify only acknowledges an actual new kernel root, never mere host reachability.
func Verify(ctx context.Context) error {
	root, err := bootRecord(false)
	if err != nil {
		return err
	}
	reader := inventory.New(inventory.SystemHost{})
	if err = trustedControlDirectory(); err != nil {
		return err
	}
	if err = sameControl("/etc/quickstart/storage"); err != nil {
		return err
	}
	return execution.New(reader, "/etc/quickstart/storage/tasks").WithHostLease(ctx, func(ctx context.Context) error {
		if err := unchangedControl(root); err != nil {
			return err
		}
		observed, err := Observe(ctx, *root)
		if err != nil {
			return err
		}
		store := ownership.SandboxStore{}
		current, raw, err := store.Load()
		if err != nil {
			return err
		}
		if current == nil || !reflect.DeepEqual(*current, *root) {
			return errors.New("SANDBOX_CONTROL_CHANGED")
		}
		current.Phase = "active"
		current.ObservedBootID = observed.BootID
		current.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
		_, err = store.Save(*current, raw)
		return err
	})
}
