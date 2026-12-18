package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/ext4"
	"github.com/istoreos/quickstart/backend/modules/storage/freeze"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/lvm"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"golang.org/x/sys/unix"
)

// Called only after systemProbe has proved the enrolled 4Kn pool and exact
// disposable volume registry. Never accepts a caller-supplied block device.
func resumeProbe(ctx context.Context, tasks *execution.Manager, reader *inventory.Collector, pool ownership.Pool, volume ownership.Volume) (any, error) {
	result := map[string]any{"volume": volume.ID, "scope": "native DM freeze/resume of disposable M10 system volume only"}
	err := tasks.WithHostLease(ctx, func(ctx context.Context) (resultError error) {
		facts, e := lvm.InspectRecovery(reader.Snapshot(ctx, true), pool, volume)
		if e != nil {
			return e
		}
		if e = lvm.OfflineRecovery(facts); e != nil {
			return e
		}
		path := "/mnt/quickstart-m10-3d0a-system"
		if e = (ext4.System{}).CheckMount(ctx, ext4.MountIntent{UUID: volume.FSUUID, Source: facts.Filesystem.CurrentPath, Target: path}); e != nil {
			return e
		}
		if e = (ext4.System{}).Mount(ctx, facts.Filesystem, path); e != nil {
			return e
		}
		device := facts.Filesystem.Details["majorMinor"]
		defer func() {
			resultError = errors.Join(resultError, freeze.ResumeOwned(device, pool, volume))
			if resultError == nil {
				resultError = unix.Unmount(path, 0)
			}
		}()
		// dmsetup performs the same kernel freeze as LVM's snapshot suspension.
		bounded, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		command := exec.CommandContext(bounded, "dmsetup", "suspend", "--uuid", facts.Origin.Details["dmUUID"])
		if output, e := command.CombinedOutput(); e != nil {
			return errors.Join(e, errors.New(string(output)))
		}
		if e = freeze.ResumeOwned(device, pool, volume); e != nil {
			return e
		}
		if e = os.WriteFile(filepath.Join(path, "data/resume-write-check"), []byte("writable-after-kernel-resume\n"), 0600); e != nil {
			return e
		}
		result["kernelResumeConfirmed"] = true
		result["writableAfter"] = true
		return nil
	})
	return result, err
}
