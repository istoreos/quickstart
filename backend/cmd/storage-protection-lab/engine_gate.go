package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/storage/recovery"
)

// Delays only a real CLI boundary. It never fabricates results or changes the
// production command protocol. Root-only arm files are outside the HTTP API.
const engineGate = `#!/bin/sh
# QuickStart M10 3d0a exclusive fixture gate
set -eu
tools=/etc/quickstart/storage/m10-3d0a-tools
stage=''
captured=no
case "${1:-}:${2:-}" in capabilities:*) stage=capabilities ;; backup:run) stage=backup ;; esac
if [ -n "$stage" ] && [ -f "$tools/engine-gate.arm" ] && [ "$(cat "$tools/engine-gate.arm")" = "$stage" ]; then
    if mv "$tools/engine-gate.arm" "$tools/engine-gate.claimed" 2>/dev/null; then
        captured=yes
        umask 077
        writer=''
        next=no
        for argument do
            if [ "$next" = yes ]; then writer=$argument; next=no; fi
            [ "$argument" != --writer-id ] || next=yes
        done
        printf 'stage=%s
pid=%s
writer=%s
startTicks=%s
' "$stage" "$$" "$writer" "$(awk '{print $22}' /proc/$$/stat)" > "$tools/engine-gate.entered"
        attempt=0
        while [ ! -f "$tools/engine-gate.release" ]; do
            attempt=$((attempt+1))
            [ "$attempt" -le 60 ] || exit 124
            sleep 1
        done
    fi
fi
if [ "$captured:$stage" = yes:backup ]; then
    case "$writer" in ''|*[!a-z0-9-]*) exit 2 ;; esac
    set +e
    "$tools/backuprepo.real" "$@" > "$tools/engine-gate-$writer.stdout" 2> "$tools/engine-gate-$writer.stderr"
    status=$?
    set -e
    cat "$tools/engine-gate-$writer.stdout"
    exit "$status"
fi
exec "$tools/backuprepo.real" "$@"
`

func engineGateProbe(ctx context.Context, mode string) (any, error) {
	path := filepath.Join(toolsDir, "backuprepo")
	real := path + ".real"
	if mode == "fault-gate-install" {
		if _, err := os.Lstat(real); err == nil {
			raw, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(raw, []byte(engineGate)) {
				return nil, errors.New("existing fixture gate differs")
			}
			return map[string]any{"status": "real-engine-fixture-gate-already-installed"}, nil
		} else if !os.IsNotExist(err) {
			return nil, err
		}
		if err := (recovery.Engine{Path: path}).Capabilities(ctx); err != nil {
			return nil, err
		}
		if err := os.Rename(path, real); err != nil {
			return nil, err
		}
		if err := os.WriteFile(path, []byte(engineGate), 0700); err != nil {
			return nil, err
		}
		return map[string]any{"status": "real-engine-fixture-gate-installed", "fakeEngineResults": false}, nil
	}
	if mode == "fault-gate-remove" {
		raw, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(raw, []byte(engineGate)) {
			return nil, errors.New("fixture gate changed; do not overwrite")
		}
		if err = os.Rename(real, path); err != nil {
			return nil, err
		}
		return map[string]any{"status": "original-real-engine-restored"}, nil
	}
	if mode == "fault-gate-release" {
		return map[string]any{"status": "fixture-gate-released"}, os.WriteFile(filepath.Join(toolsDir, "engine-gate.release"), []byte("release\n"), 0600)
	}
	if mode == "fault-gate-arm-capabilities" || mode == "fault-gate-arm-backup" {
		for _, name := range []string{"engine-gate.arm", "engine-gate.claimed", "engine-gate.entered", "engine-gate.release"} {
			if err := os.Remove(filepath.Join(toolsDir, name)); err != nil && !os.IsNotExist(err) {
				return nil, err
			}
		}
		stage := strings.TrimPrefix(mode, "fault-gate-arm-")
		return map[string]any{"status": "fixture-gate-armed", "stage": stage}, os.WriteFile(filepath.Join(toolsDir, "engine-gate.arm"), []byte(stage+"\n"), 0600)
	}
	return nil, errors.New("unknown fixture engine gate mode")
}
