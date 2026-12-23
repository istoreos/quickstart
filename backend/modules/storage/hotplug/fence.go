package hotplug

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// A change uevent is a queue barrier: procd dispatches the block hotplug
// queue in order. The matching hook acknowledges this event only after all
// earlier add/remove handlers have returned.
func settleSkipList(ctx context.Context, list, request, ack, sysroot, token string) error {
	raw, err := os.ReadFile(list)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	lines := strings.Split(string(raw), "\n")
	if len(lines) < 2 || lines[0] != "# "+token {
		return errors.New("HOTPLUG_SKIP_OWNER_CHANGED")
	}
	parent := ""
	if strings.HasPrefix(lines[1], "# parent=") {
		parent = strings.TrimPrefix(lines[1], "# parent=")
	}
	if parent != "" && !kernelBlockName.MatchString(parent) {
		return errors.New("HOTPLUG_SKIP_PARENT_INVALID")
	}
	device := parent
	event := ""
	if device != "" {
		event = filepath.Join(sysroot, "class/block", device, "uevent")
	}
	if _, err = os.Stat(event); err != nil {
		entries, readErr := os.ReadDir(filepath.Join(sysroot, "class/block"))
		if readErr != nil {
			return readErr
		}
		device = ""
		for _, entry := range entries {
			if kernelBlockName.MatchString(entry.Name()) {
				candidate := filepath.Join(sysroot, "class/block", entry.Name(), "uevent")
				if _, statErr := os.Stat(candidate); statErr == nil {
					device, event = entry.Name(), candidate
					break
				}
			}
		}
		if device == "" {
			return errors.New("HOTPLUG_FENCE_DEVICE_MISSING")
		}
	}
	sequence, err := os.ReadFile(filepath.Join(sysroot, "kernel/uevent_seqnum"))
	if err != nil {
		return err
	}
	floor := strings.TrimSpace(string(sequence))
	if _, err = strconv.ParseUint(floor, 10, 64); err != nil {
		return errors.New("HOTPLUG_FENCE_SEQUENCE_INVALID")
	}
	if err = os.Remove(ack); err != nil && !os.IsNotExist(err) {
		return err
	}
	dir := filepath.Dir(request)
	tmp, err := os.CreateTemp(dir, ".storage-hotplug-fence-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	if _, err = fmt.Fprintf(tmp, "%s %s %s\n", device, floor, token); err != nil {
		return err
	}
	if err = tmp.Sync(); err != nil {
		return err
	}
	if err = os.Rename(tmp.Name(), request); err != nil {
		return err
	}
	defer os.Remove(request)
	defer os.Remove(ack)
	if err = os.WriteFile(event, []byte("change\n"), 0); err != nil {
		return fmt.Errorf("HOTPLUG_FENCE_TRIGGER: %w", err)
	}
	deadline := time.NewTimer(20 * time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	for {
		data, readErr := os.ReadFile(ack)
		if readErr == nil && strings.TrimSpace(string(data)) == token {
			return nil
		}
		if readErr != nil && !os.IsNotExist(readErr) {
			return readErr
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline.C:
			return errors.New("HOTPLUG_FENCE_TIMEOUT: 热插拔事件尚未处理完，请稍后重试")
		case <-ticker.C:
		}
	}
}
