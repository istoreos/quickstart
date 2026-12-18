package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/hostapp"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/recovery"
)

func restoredApplication(ctx context.Context, path string) (any, error) {
	reader := inventory.New(inventory.SystemHost{})
	state, _, e := (hostapp.Store{Path: hostapp.StatePath}).Load()
	if e != nil {
		return nil, e
	}
	if _, e = (hostapp.Native{Reader: reader}).Check(ctx, state.Management); e != nil {
		return nil, e
	}
	snapshot := reader.Snapshot(ctx, true)
	id := ""
	for _, resource := range snapshot.Resources {
		if resource.Kind == "filesystem" && resource.Identity.UUID == "937f5bb8-9827-4809-ba8f-17a605c73175" {
			id = resource.ID
		}
	}
	if _, _, e = recovery.BindDirectory(ctx, reader, id, path); e != nil {
		return nil, e
	}
	raw, e := os.ReadFile(filepath.Join(path, "data/volume-sentinel"))
	if e != nil || string(raw) != "quickstart-m06-3d0a-container-retained\n" {
		return nil, errors.New("independent API restore data differs")
	}
	if _, e = os.Stat(filepath.Join(path, "root-sentinel")); !os.IsNotExist(e) {
		return nil, errors.New("unselected original root file appeared in backup")
	}
	command := exec.CommandContext(ctx, "chroot", path, "/sbin/init")
	if e = command.Start(); e != nil {
		return nil, e
	}
	defer command.Process.Kill()
	time.Sleep(1500 * time.Millisecond)
	if e = command.Process.Signal(os.Interrupt); e != nil {
		return nil, e
	}
	_ = command.Wait()
	raw, e = os.ReadFile(filepath.Join(path, "data/heartbeat"))
	if e != nil || len(raw) == 0 {
		return nil, errors.New("independent restored sample did not run")
	}
	return map[string]any{"status": "passed", "independentRestoredApplicationRan": true, "sentinelMatches": true, "unselectedRootFileExcluded": true, "path": path}, nil
}
