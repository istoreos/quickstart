package main

import (
	"context"
	"errors"
	"github.com/istoreos/quickstart/backend/modules/storage/dockerapp"
	"golang.org/x/sys/unix"
	"os"
)

// Undo only a named test mount/arrival fixture, then use the production startup
// guard. This never restores an old data-root, copies data or replays a task.
func resetFixture(ctx context.Context, native dockerapp.Native) (any, error) {
	m, err := mode()
	if err != nil {
		return nil, err
	}
	state, _, err := (dockerapp.Store{Path: dockerapp.StatePath}).Load()
	if err != nil || state.Phase != "active" {
		return nil, errors.New("active handoff required")
	}
	if actual, e := native.Inspect(ctx); e == nil && actual.Running {
		return map[string]any{"mode": m, "alreadyRunning": true}, nil
	}
	b := state.Parameters.Target
	switch m {
	case "wrong-uuid", "overlay-empty":
		if err = unix.Unmount(b.MountPoint, 0); err != nil {
			return nil, err
		}
	case "readonly":
		if err = unix.Mount("", b.MountPoint, "", unix.MS_REMOUNT, ""); err != nil {
			return nil, err
		}
	}
	if err = os.WriteFile(bootModeFile, []byte("normal\n"), 0600); err != nil {
		return nil, err
	}
	if _, err = restoreLoops(ctx); err != nil {
		return nil, err
	}
	if _, err = labCommand(ctx, "lvm", "lvchange", "-ay", "--select", "lv_uuid=iXY5bJ-c75Z-7vxV-Ii9x-8pUg-d2xV-lhx6uY"); err != nil {
		return nil, err
	}
	if _, err = labCommand(ctx, "/sbin/block", "mount"); err != nil {
		return nil, err
	}
	if err = native.Start(ctx, b); err != nil {
		return nil, err
	}
	return map[string]any{"previousMode": m, "currentExpectedUUID": b.UUID, "sameDataRoot": b.Path, "sourceRetained": true, "noMigrationReplay": true}, nil
}
