package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/appmount"
	"github.com/istoreos/quickstart/backend/modules/storage/dockerapp"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/labsource"
	"golang.org/x/sys/unix"
)

const bootModeFile = "/etc/quickstart/storage/m06-3d0a-tools/boot-mode"
const targetImage = "/etc/quickstart/storage/test-disks/m05-3d0a-purpose-layout-512.img"
const bootReport = "/etc/quickstart/storage/m06-3d0a-tools/boot-restore.json"

func labCommand(ctx context.Context, tool string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, tool, args...)
	raw, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("%s: %w: %s", tool, err, raw)
	}
	if len(raw) > 1024*1024 {
		return "", errors.New("lab output limit")
	}
	return strings.TrimSpace(string(raw)), nil
}
func mode() (string, error) {
	raw, e := os.ReadFile(bootModeFile)
	if e != nil {
		return "", e
	}
	m := strings.TrimSpace(string(raw))
	switch m {
	case "normal", "missing", "delayed", "wrong-uuid", "readonly", "overlay-empty":
		return m, nil
	}
	return "", errors.New("unknown boot fixture mode")
}
func attach(ctx context.Context, path, key, sector string) (string, error) {
	actual, err := labsource.VerifyImage(path)
	if err != nil || actual != key || sector != "512" && sector != "4096" {
		return "", errors.New("enrolled boot image changed")
	}
	mapped, err := labCommand(ctx, "losetup", "-j", path)
	if err != nil {
		return "", err
	}
	device := ""
	if mapped != "" {
		if strings.Contains(mapped, "\n") {
			return "", errors.New("image attached more than once")
		}
		device, _, _ = strings.Cut(mapped, ":")
	} else {
		device, err = labCommand(ctx, "losetup", "--find", "--show", "--partscan", "--sector-size", sector, path)
		if err != nil {
			return "", err
		}
	}
	actual, err = labsource.Verify(filepath.Base(device))
	if err != nil || actual != key {
		return "", errors.New("restored loop proof changed")
	}
	return device, nil
}
func restoreLoops(ctx context.Context) (any, error) {
	m, err := mode()
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile("/etc/quickstart/storage/m05-3d0a-reboot.json")
	if err != nil {
		return nil, err
	}
	var record struct {
		Images []struct{ Path, Key, Sector string }
	}
	if json.Unmarshal(raw, &record) != nil || len(record.Images) != 32 {
		return nil, errors.New("expected 32 previously enrolled M05 images")
	}
	devices := []string{}
	skipped := []string{}
	for _, image := range record.Images {
		if (m == "missing" || m == "delayed") && image.Path == targetImage {
			skipped = append(skipped, image.Path)
			continue
		}
		device, e := attach(ctx, image.Path, image.Key, image.Sector)
		if e != nil {
			return nil, e
		}
		devices = append(devices, device)
	}
	result := map[string]any{"mode": m, "devices": devices, "skipped": skipped, "scope": "fixture reconnects only enrolled loops; no activation, mount or task replay", "at": time.Now().UTC().Format(time.RFC3339Nano)}
	out, _ := json.Marshal(result)
	err = os.WriteFile(bootReport, out, 0600)
	return result, err
}
func bootInject(ctx context.Context, reader *inventory.Collector) (any, error) {
	m, err := mode()
	if err != nil {
		return nil, err
	}
	if m == "normal" || m == "missing" {
		return map[string]any{"mode": m, "injection": "none"}, nil
	}
	if m == "delayed" {
		log, err := os.OpenFile("/etc/quickstart/storage/m06-3d0a-tools/delayed.log", os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
		if err != nil {
			return nil, err
		}
		defer log.Close()
		cmd := exec.Command("/etc/quickstart/storage/m06-3d0a-tools/quickstart-storage-docker-lab", "delayed-attach")
		cmd.Stdout = log
		cmd.Stderr = log
		err = cmd.Start()
		return map[string]any{"mode": m, "fixtureWorkerStarted": err == nil}, err
	}
	// S11 precedes native LVM activation on this VM. Establish the production
	// UUID mount first, then inject exactly one wrong/readonly/fallback view
	// before S99 starts Docker. This fixture never starts the daemon itself.
	native := dockerapp.Native{Reader: reader}
	readyUntil := time.Now().Add(20 * time.Second)
	for {
		if err = dockerapp.GuardReady(ctx, dockerapp.Store{Path: dockerapp.StatePath}, native); err == nil {
			break
		}
		if time.Now().After(readyUntil) {
			return nil, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(time.Second):
		}
	}
	state, _, err := (dockerapp.Store{Path: dockerapp.StatePath}).Load()
	if err != nil || state.Phase != "active" {
		return nil, errors.New("active application record required")
	}
	b := state.Parameters.Target
	s := reader.Snapshot(ctx, true)
	fs, ok := s.Resource(b.ResourceID)
	if !ok || !enrolled(s, fs.ID, map[string]bool{}) || fs.Identity.UUID != b.UUID {
		return nil, errors.New("enrolled Docker target unavailable")
	}
	target, err := appmount.Open(b.MountPoint, false)
	if err != nil {
		return nil, err
	}
	defer target.Close()
	actual, _, err := appmount.Probe(target)
	if err != nil || actual.Device != fs.Details["majorMinor"] {
		return nil, errors.New("wrong initial mount for fixture")
	}
	if m == "readonly" {
		err = unix.Mount("", b.MountPoint, "", unix.MS_REMOUNT|unix.MS_RDONLY, "")
		return map[string]any{"mode": m, "mountedReadonly": err == nil}, err
	}
	if m == "wrong-uuid" {
		path := "/mnt/m05-3d0a-purpose-layout-512"
		source, err := appmount.Open(path, false)
		if err != nil {
			return nil, err
		}
		defer source.Close()
		sourceMount, _, err := appmount.Probe(source)
		if err != nil || sourceMount.Device == actual.Device {
			return nil, errors.New("distinct enrolled fixture mount required")
		}
		found := false
		for _, r := range s.Resources {
			if r.Kind == "filesystem" && r.Details["majorMinor"] == sourceMount.Device && enrolled(s, r.ID, map[string]bool{}) {
				found = true
			}
		}
		if !found {
			return nil, errors.New("wrong UUID fixture source is not enrolled")
		}
		relative, err := filepath.Rel(b.MountPoint, b.Path)
		if err != nil {
			return nil, err
		}
		empty, err := appmount.Open(filepath.Join(path, relative), true)
		if err != nil {
			return nil, err
		}
		empty.Close()
		err = unix.Mount(fmt.Sprintf("/proc/self/fd/%d", source.Fd()), fmt.Sprintf("/proc/self/fd/%d", target.Fd()), "", unix.MS_BIND, "")
		return map[string]any{"mode": m, "actualDevice": sourceMount.Device, "expectedDevice": actual.Device, "overmounted": err == nil}, err
	}
	// This source is an empty directory on the host overlay, never a block
	// filesystem. It tests the exact configured basename with no Docker data.
	target.Close()
	if err = unix.Unmount(b.MountPoint, 0); err != nil {
		return nil, err
	}
	path := "/etc/quickstart/storage/m06-3d0a-tools/empty-overlay"
	source, err := appmount.Open(path, true)
	if err != nil {
		return nil, err
	}
	defer source.Close()
	relative, err := filepath.Rel(b.MountPoint, b.Path)
	if err != nil {
		return nil, err
	}
	empty, err := appmount.Open(filepath.Join(path, relative), true)
	if err != nil {
		return nil, err
	}
	empty.Close()
	err = unix.Mount(fmt.Sprintf("/proc/self/fd/%d", source.Fd()), b.MountPoint, "", unix.MS_BIND, "")
	return map[string]any{"mode": m, "overlayOnlyEmptyDirectory": err == nil}, err
}
func delayedAttach(ctx context.Context, reader *inventory.Collector) (any, error) {
	if m, err := mode(); err != nil || m != "delayed" {
		return nil, errors.New("delayed mode required")
	}
	waiting := false
	deadline := time.NewTimer(60 * time.Second)
	defer deadline.Stop()
	for !waiting {
		entries, _ := os.ReadDir("/proc")
		for _, e := range entries {
			raw, _ := os.ReadFile(filepath.Join("/proc", e.Name(), "cmdline"))
			if strings.Contains(string(raw), "quickstart-storage-guard\x00run\x00") {
				waiting = true
				break
			}
		}
		if waiting {
			break
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-deadline.C:
			return nil, errors.New("guard did not begin waiting for delayed disk")
		case <-time.After(100 * time.Millisecond):
		}
	}
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(3 * time.Second):
	}
	key, err := labsource.VerifyImage(targetImage)
	if err != nil {
		return nil, err
	}
	device, err := attach(ctx, targetImage, key, "512")
	if err != nil {
		return nil, err
	}
	// Activation and block mount belong to this arrival fixture; they are
	// explicitly separate from the production guard's read-only wait.
	if _, err = labCommand(ctx, "lvm", "lvchange", "-ay", "--select", "lv_uuid=iXY5bJ-c75Z-7vxV-Ii9x-8pUg-d2xV-lhx6uY"); err != nil {
		return nil, err
	}
	if _, err = labCommand(ctx, "/sbin/block", "mount"); err != nil {
		return nil, err
	}
	result := map[string]any{"mode": "delayed", "guardWasWaitingBeforeArrival": waiting, "device": device, "mountedAt": time.Now().UTC().Format(time.RFC3339Nano), "scope": "fixture activates the existing enrolled LV and native fstab mount after simulated arrival; no migration replay"}
	raw, _ := json.Marshal(result)
	err = os.WriteFile("/etc/quickstart/storage/m06-3d0a-tools/delayed-result.json", raw, 0600)
	return result, err
}
