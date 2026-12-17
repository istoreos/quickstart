package main

import (
	"context"
	"errors"
	"fmt"
	"github.com/istoreos/quickstart/backend/modules/storage/hostapp"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/labsource"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const bootModePath = "/etc/quickstart/storage/m07-3d0a-tools/boot-mode"

func restoreImages(ctx context.Context) (any, error) {
	raw, e := os.ReadFile(bootModePath)
	if e != nil {
		return nil, e
	}
	mode := strings.TrimSpace(string(raw))
	switch mode {
	case "normal", "missing-management", "missing-host", "delayed-management", "delayed-host", "wrong-uuid", "readonly", "overlay-empty":
	default:
		return nil, errors.New("unknown fixed fixture mode")
	}
	devices := map[string]string{}
	for _, name := range []string{"management", "layout"} {
		if name == "management" && (mode == "missing-management" || mode == "delayed-management") {
			continue
		}
		if name == "layout" && (mode == "missing-host" || mode == "delayed-host") {
			continue
		}
		path := filepath.Join(labsource.BaseDir, "m07-3d0a-"+name+".img")
		key, e := labsource.VerifyImage(path)
		if e != nil {
			return nil, e
		}
		mapped, e := command(ctx, "losetup", "-j", path)
		if e != nil {
			return nil, e
		}
		var device string
		if mapped == "" {
			device, e = command(ctx, "losetup", "--find", "--show", "--partscan", path)
		} else {
			if strings.Contains(mapped, "\n") {
				return nil, errors.New("duplicate image binding")
			}
			device, _, _ = strings.Cut(mapped, ":")
		}
		if e != nil {
			return nil, e
		}
		actual, e := labsource.Verify(filepath.Base(device))
		if e != nil || actual != key {
			return nil, errors.New("restored enrollment mismatch")
		}
		devices[name] = device
	}
	if _, e = command(ctx, "ip", "link", "show", "lighthost-lan"); e != nil {
		if _, e = command(ctx, "ip", "link", "add", "lighthost-lan", "type", "bridge"); e != nil {
			return nil, e
		}
	}
	if _, e = command(ctx, "ip", "link", "set", "lighthost-lan", "up"); e != nil {
		return nil, e
	}
	return map[string]any{"mode": mode, "devices": devices, "scope": "enrolled image arrival and owner LAN bridge fixture only; no format/LVM/mount/task replay"}, nil
}

func injectBoot(ctx context.Context) (any, error) {
	raw, e := os.ReadFile(bootModePath)
	if e != nil {
		return nil, e
	}
	mode := strings.TrimSpace(string(raw))
	result := map[string]any{"mode": mode}
	if mode == "normal" || mode == "missing-management" || mode == "missing-host" {
		result["injection"] = "none"
		return result, nil
	}
	if mode == "delayed-management" || mode == "delayed-host" {
		f, e := os.OpenFile("/etc/quickstart/storage/m07-3d0a-tools/delayed-result.json", os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
		if e != nil {
			return nil, e
		}
		defer f.Close()
		cmd := exec.Command("/etc/quickstart/storage/m07-3d0a-tools/quickstart-storage-host-lab", "delayed-arrival")
		cmd.Stdout = f
		diag, e := os.OpenFile("/etc/quickstart/storage/m07-3d0a-tools/delayed.stderr", os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
		if e != nil {
			return nil, e
		}
		defer diag.Close()
		cmd.Stderr = diag
		e = cmd.Start()
		result["workerStarted"] = e == nil
		return result, e
	}
	reader := inventory.New(inventory.SystemHost{})
	native := hostapp.Native{Reader: reader}
	st, _, e := (hostapp.Store{Path: hostapp.StatePath}).Load()
	if e != nil {
		return nil, e
	}
	if e = hostapp.GuardReady(ctx, hostapp.Store{Path: hostapp.StatePath}, native); e != nil {
		return nil, e
	}
	switch mode {
	case "wrong-uuid":
		_, e = command(ctx, "mount", "--bind", "/mnt/quickstart-m07-3d0a-files", st.Management.MountPoint)
		result["overmountedDifferentFilesystem"] = e == nil
	case "readonly":
		r, ok := reader.Snapshot(ctx, true).Resource(st.Management.ResourceID)
		if !ok {
			return nil, fmt.Errorf("registered FS missing")
		}
		_, e = command(ctx, "mount", "-o", "remount,ro", r.CurrentPath, st.Management.MountPoint)
		result["mountedReadonly"] = e == nil
	case "overlay-empty":
		dir := "/etc/quickstart/storage/m07-3d0a-tools/empty-overlay"
		if e = os.Mkdir(dir, 0755); e != nil && !os.IsExist(e) {
			return nil, e
		}
		entries, e2 := os.ReadDir(dir)
		if e2 != nil || len(entries) != 0 {
			return nil, fmt.Errorf("overlay fixture must be empty")
		}
		_, e = command(ctx, "mount", "--bind", dir, st.Management.MountPoint)
		result["overlayOnlyEmptyDirectory"] = e == nil
	default:
		return nil, fmt.Errorf("unknown boot injection")
	}
	return result, e
}
func delayedArrival(ctx context.Context) (any, error) {
	raw, e := os.ReadFile(bootModePath)
	if e != nil {
		return nil, e
	}
	mode := strings.TrimSpace(string(raw))
	name := "management"
	if mode == "delayed-host" {
		name = "layout"
	} else if mode != "delayed-management" {
		return nil, fmt.Errorf("wrong delay mode")
	}
	deadline := time.Now().Add(30 * time.Second)
	pid := ""
	for time.Now().Before(deadline) {
		files, _ := filepath.Glob("/proc/[0-9]*/cmdline")
		for _, path := range files {
			raw, e := os.ReadFile(path)
			if e == nil && strings.Contains(string(raw), "/usr/libexec/quickstart-storage-guard\x00host-incus-check") {
				pid = filepath.Base(filepath.Dir(path))
				break
			}
		}
		if pid != "" {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if pid == "" {
		return nil, fmt.Errorf("guard was not observed waiting")
	}
	time.Sleep(3 * time.Second)
	path := filepath.Join(labsource.BaseDir, "m07-3d0a-"+name+".img")
	key, e := labsource.VerifyImage(path)
	if e != nil {
		return nil, e
	}
	mapped, e := command(ctx, "losetup", "-j", path)
	if e != nil || mapped != "" {
		return nil, fmt.Errorf("delayed image already present")
	}
	device, e := command(ctx, "losetup", "--find", "--show", "--partscan", path)
	if e != nil {
		return nil, e
	}
	actual, e := labsource.Verify(filepath.Base(device))
	if e != nil || actual != key {
		return nil, fmt.Errorf("arrival enrollment mismatch")
	}
	return map[string]any{"mode": mode, "device": device, "guardPID": pid, "guardWasWaitingBeforeArrival": true, "scope": "enrolled image arrival only; production guard/owner handle mount and activation"}, nil
}
func resetBoot(ctx context.Context) (any, error) {
	reader := inventory.New(inventory.SystemHost{})
	st, _, e := (hostapp.Store{Path: hostapp.StatePath}).Load()
	if e != nil {
		return nil, e
	}
	raw, e := os.ReadFile(bootModePath)
	if e != nil {
		return nil, e
	}
	mode := strings.TrimSpace(string(raw))
	if mode == "wrong-uuid" || mode == "overlay-empty" {
		if _, e = command(ctx, "umount", st.Management.MountPoint); e != nil {
			return nil, e
		}
	} else if mode == "readonly" {
		r, ok := reader.Snapshot(ctx, true).Resource(st.Management.ResourceID)
		if !ok {
			return nil, fmt.Errorf("registered FS missing")
		}
		if _, e = command(ctx, "mount", "-o", "remount,rw", r.CurrentPath, st.Management.MountPoint); e != nil {
			return nil, e
		}
	}
	if e = os.WriteFile(bootModePath, []byte("normal\n"), 0600); e != nil {
		return nil, e
	}
	restored, e := restoreImages(ctx)
	if e != nil {
		return nil, e
	}
	native := hostapp.Native{Reader: reader}
	if e = hostapp.GuardReady(ctx, hostapp.Store{Path: hostapp.StatePath}, native); e != nil {
		return nil, e
	}
	if e = native.Start(ctx, st); e != nil {
		return nil, e
	}
	return map[string]any{"reset": mode, "restored": restored, "scope": "reset own failure fixture and start same registered owner; no copy, format or rollback"}, nil
}
