package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
)

func installFreezeFault(pool ownership.Pool, volume ownership.Volume) (any, error) {
	if volume.ID != systemFixtureID {
		return nil, errors.New("freeze fault only permits the exact M10 fixture")
	}
	uuid := "LVM-" + strings.ReplaceAll(pool.VGUUID, "-", "") + strings.ReplaceAll(volume.UUID, "-", "")
	if !regexp.MustCompile(`^LVM-[A-Za-z0-9]{64}$`).MatchString(uuid) {
		return nil, errors.New("fixture DM UUID invalid")
	}
	source := pool.VGName + "/" + volume.Name
	if !regexp.MustCompile(`^[A-Za-z0-9_]+/[A-Za-z0-9_]+$`).MatchString(source) {
		return nil, errors.New("fixture volume name invalid")
	}
	path := filepath.Join(toolsDir, "freeze-fault-bin")
	if err := os.Mkdir(path, 0700); err != nil && !os.IsExist(err) {
		return nil, err
	}
	// Only this helper's PATH selects the injector; the system lvcreate is not
	// modified. The injected hang performs a real kernel suspension, then lets
	// the production independent guard time out and resume the exact mapping.
	script := fmt.Sprintf(`#!/bin/sh
set -eu
tools=/etc/quickstart/storage/m10-3d0a-tools
last=''
for argument do last=$argument; done
if [ "$last" = '%s' ] && [ -f "$tools/freeze-fault.arm" ]; then
    mode=$(cat "$tools/freeze-fault.arm")
    case "$mode" in timeout|crash) ;; *) exit 2 ;; esac
    mv "$tools/freeze-fault.arm" "$tools/freeze-fault.claimed"
    /sbin/dmsetup suspend --uuid '%s'
    umask 077
    printf 'mode=%%s
pid=%%s
uuid=%%s
' "$mode" "$$" '%s' > "$tools/freeze-fault.entered"
    exec /bin/sleep 90
fi
exec /sbin/lvm lvcreate "$@"
`, source, uuid, uuid)
	if err := os.WriteFile(filepath.Join(path, "lvcreate"), []byte(script), 0700); err != nil {
		return nil, err
	}
	return map[string]any{"status": "fixture-only-lvcreate-hang-injector-installed", "uuid": uuid, "systemLvcreateUnchanged": true}, nil
}

func assertFixtureResumed(ctx context.Context, pool ownership.Pool, volume ownership.Volume) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	uuid := "LVM-" + strings.ReplaceAll(pool.VGUUID, "-", "") + strings.ReplaceAll(volume.UUID, "-", "")
	entries, err := os.ReadDir("/sys/class/block")
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), "dm-") {
			continue
		}
		base := filepath.Join("/sys/class/block", entry.Name(), "dm")
		identity, err := os.ReadFile(filepath.Join(base, "uuid"))
		if err != nil || strings.TrimSpace(string(identity)) != uuid {
			continue
		}
		state, err := os.ReadFile(filepath.Join(base, "suspended"))
		if err != nil || strings.TrimSpace(string(state)) != "0" {
			return errors.New("independent guard did not resume the fixture mapping")
		}
		return nil
	}
	return errors.New("fixture mapping identity missing after guarded timeout")
}
