// Package hotplug keeps asynchronous block events outside volume owner writes.
package hotplug

import (
	"errors"
	"regexp"
	"strings"
)

const Protocol = "quickstart-block-hotplug-guard-v3"

var kernelBlockName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.!-]{0,127}$`)
var dmBlockName = regexp.MustCompile(`^dm-[0-9]+$`)
var loopBlockName = regexp.MustCompile(`^loop[0-9]+$`)
var compactLVMID = regexp.MustCompile(`^[A-Za-z0-9]{32}$`)
var dmLVMID = regexp.MustCompile(`^LVM-([A-Za-z0-9]{32})[A-Za-z0-9]{32}(-[A-Za-z0-9_-]+)?$`)

// Suppress is a negative ownership boundary, not permission to modify a
// volume. Never wait for the host lease: the event may come from its holder.
func Suppress(action, device string, readFile func(string) ([]byte, error), ownedVGs func() ([]string, error)) (bool, error) {
	if action != "add" && action != "remove" {
		return true, nil
	}
	if !kernelBlockName.MatchString(device) {
		return true, errors.New("invalid kernel block name")
	}
	if !strings.HasPrefix(device, "dm-") {
		return false, nil // Ordinary EXT4 and MD keep the existing block protocol.
	}
	if !dmBlockName.MatchString(device) {
		return true, errors.New("invalid device-mapper name")
	}
	if action == "remove" {
		// A DM remove event carries no UUID on OpenWrt. By the time it is handled,
		// its minor can already refer to a replacement LV, even with the same FS
		// UUID. Device-mapper owners must unmount before removing their mappings;
		// a delayed kernel name cannot authorize block's lazy unmount/rmdir.
		return true, nil
	}
	raw, err := readFile("/sys/class/block/" + device + "/dm/uuid")
	if err != nil || len(raw) == 0 || len(raw) > 256 {
		return true, errors.New("device-mapper identity unavailable; hotplug deferred")
	}
	uuid := strings.TrimSuffix(string(raw), "\n")
	if uuid == "" || strings.ContainsAny(uuid, "\x00\r\n") {
		return true, errors.New("invalid device-mapper identity")
	}
	match := dmLVMID.FindStringSubmatch(uuid)
	if match == nil {
		if strings.HasPrefix(uuid, "LVM-") {
			return true, errors.New("invalid LVM identity")
		}
		return false, nil // Other DM owners retain their existing add handling.
	}
	vgs, err := ownedVGs()
	if err != nil {
		return true, err
	}
	for _, vg := range vgs {
		compact := strings.ReplaceAll(vg, "-", "")
		if !compactLVMID.MatchString(compact) {
			return true, errors.New("registered VG identity invalid")
		}
		if compact == match[1] {
			return true, nil
		}
	}
	return false, nil
}
