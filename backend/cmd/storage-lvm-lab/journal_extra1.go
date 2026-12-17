package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/appmount"
	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/ext4"
	"github.com/istoreos/quickstart/backend/modules/storage/ext4info"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/lvm"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"github.com/istoreos/quickstart/backend/modules/storage/sandboxboot"
	"golang.org/x/sys/unix"
)

func journalExtra1(ctx context.Context) (map[string]any, error) {
	result := map[string]any{"kind": "owned-extra1-journal-copy-diagnosis", "fsckWriteRepair": false, "format": false}
	check := func(context.Context) error {
		dmi, err := os.ReadFile("/sys/class/dmi/id/product_serial")
		if err != nil || strings.TrimSpace(string(dmi)) != "QS-M4-EXTRA1-DIAG-20261130" {
			return errors.New("DIAGNOSIS_COPY_DMI_REQUIRED")
		}
		serial, err := os.ReadFile("/sys/class/block/nvme0n1/device/serial")
		if err != nil || strings.TrimSpace(string(serial)) != "QS-M4-ROOT-20261130" {
			return errors.New("EXCLUSIVE_M4_NVME_REQUIRED")
		}
		return nil
	}
	if err := check(ctx); err != nil {
		return result, err
	}
	root, before, err := (ownership.SandboxStore{}).Load()
	if err != nil || root == nil || root.TaskID != "21f119210da5fbfa435a89443619bd8ab0a9594285a705ab92fd93b9e29f215a" || root.Phase != "initializing" || root.Volume.UUID != "Bu6cgW-hw9e-XfEz-kiV8-3awg-lN1K-Vfkoa7" || root.Volume.FSUUID != "27842762-2031-43fa-86d8-03c2c07672fb" {
		return result, errors.New("ORIGINAL_EXTRA1_INTENT_REQUIRED")
	}
	reader := inventory.New(inventory.SystemHost{})
	owner := execution.New(reader, "/etc/quickstart/storage/tasks")
	entered := false
	run := func(ctx context.Context) (ret error) {
		entered = true
		registry, _, err := (ownership.Store{Path: ownership.Path}).Load()
		if err != nil {
			return err
		}
		facts, binding, err := sandboxboot.Proof(reader.Snapshot(ctx, true), *root, registry)
		if err != nil {
			return err
		}
		if facts.PV.Protected || facts.Origin.Protected || len(facts.Filesystem.Mounts) != 0 {
			return errors.New("COPY_UNMOUNTED_VOLUME_REQUIRED")
		}
		if err = (ext4.System{}).CheckIdle(ctx, []inventory.Resource{facts.Origin, facts.Filesystem}, false); err != nil {
			return err
		}
		bound, err := (lvm.Native{Reader: reader}).Open(ctx, facts.PV, check)
		if err != nil {
			return err
		}
		defer bound.Close()
		native, ok := bound.(interface {
			FilesystemInfo(context.Context, inventory.Resource, string) (ext4info.Info, error)
			VerifyFilesystem(context.Context, inventory.Resource, string) error
		})
		if !ok {
			return errors.New("NATIVE_FILESYSTEM_INSPECTION_REQUIRED")
		}
		info, err := native.FilesystemInfo(ctx, facts.Origin, root.Volume.FSUUID)
		if err != nil {
			return err
		}
		result["beforeSuperblock"] = info
		beforeErr := native.VerifyFilesystem(ctx, facts.Origin, root.Volume.FSUUID)
		if beforeErr == nil {
			return errors.New("EXPECTED_ORIGINAL_READONLY_FAILURE_NOT_REPRODUCED")
		}
		result["beforeReadonlyCheck"] = beforeErr.Error()
		if !info.Checksum || !info.InternalJournal || !info.JournalNeedsRecovery || info.State&2 != 0 {
			return errors.New("JOURNAL_ONLY_CANDIDATE_NOT_ESTABLISHED")
		}
		const target = "/tmp/quickstart-m4-journal-diagnosis"
		dir, err := appmount.Open(target, true)
		if err != nil {
			return err
		}
		err = (ext4.System{}).MountFilesystemAt(ctx, facts.Origin, dir, binding)
		dir.Close()
		if err != nil {
			return err
		}
		mounted := true
		defer func() {
			if mounted {
				ret = errors.Join(ret, unix.Unmount(target, 0))
			}
		}()
		dir, err = appmount.Open(target, false)
		if err != nil {
			return err
		}
		location, _, err := appmount.Probe(dir)
		if err != nil || location.Target != target || location.Root != "/" || location.Device != binding.MajorMinor {
			dir.Close()
			return errors.New("JOURNAL_COPY_MOUNT_CHANGED")
		}
		if err = sandboxboot.CheckMarker(target, *root); err != nil {
			dir.Close()
			return err
		}
		marker, err := os.ReadFile(filepath.Join(target, ".quickstart-root.json"))
		if err != nil {
			dir.Close()
			return err
		}
		sum := sha256.Sum256(marker)
		result["markerSHA256"] = hex.EncodeToString(sum[:])
		upper, err := os.Stat(filepath.Join(target, "upper"))
		if err != nil {
			dir.Close()
			return err
		}
		result["upperModeBeforeFix"] = upper.Mode().Perm().String()
		err = unix.Syncfs(int(dir.Fd()))
		dir.Close()
		if err != nil {
			return err
		}
		if err = unix.Unmount(target, 0); err != nil {
			return err
		}
		mounted = false
		facts, _, err = sandboxboot.Proof(reader.Snapshot(ctx, true), *root, registry)
		if err != nil {
			return err
		}
		if len(facts.Filesystem.Mounts) != 0 {
			return errors.New("JOURNAL_COPY_UNMOUNT_UNKNOWN")
		}
		info, err = native.FilesystemInfo(ctx, facts.Origin, root.Volume.FSUUID)
		if err != nil {
			return err
		}
		result["afterSuperblock"] = info
		if err = native.VerifyFilesystem(ctx, facts.Origin, root.Volume.FSUUID); err != nil {
			return err
		}
		result["afterReadonlyCheck"] = "passed"
		_, after, err := (ownership.SandboxStore{}).Load()
		if err != nil || !bytes.Equal(before, after) {
			return errors.New("DIAGNOSIS_CHANGED_ROOT_CONTROL")
		}
		result["associationUnchanged"] = true
		return nil
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		err = owner.WithHostLease(ctx, run)
		if entered || !errors.Is(err, execution.ErrBusy) || time.Now().After(deadline) {
			break
		}
		select {
		case <-ctx.Done():
			return result, ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
	return result, err
}
