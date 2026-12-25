package inventory

import (
	"errors"
	"path/filepath"
	"strings"
)

// RootOverlay describes the host root only. Container overlays, descriptive
// mount sources and an idle /ext_overlay directory do not prove a sandbox.
type RootOverlay struct {
	Upper      string `json:"upper"`
	Work       string `json:"work"`
	Lower      string `json:"lower"`
	MountPoint string `json:"mountPoint"`
	Device     string `json:"device"`
	Filesystem string `json:"filesystem"`
}

func InspectRootOverlay(raw []byte) (RootOverlay, error) {
	return inspectOverlayAt(raw, "/")
}

// InspectPreparedRoot is the firmware owner's fixed pre-pivot mount. It does
// not treat arbitrary application/container mounts as the system root.
func InspectPreparedRoot(raw []byte) (RootOverlay, error) {
	return inspectOverlayAt(raw, "/mnt")
}
func inspectOverlayAt(raw []byte, target string) (RootOverlay, error) {
	var result RootOverlay
	mounts := parseMounts(raw)
	var roots []mount
	for _, m := range mounts {
		if m.target == target {
			roots = append(roots, m)
		}
	}
	if len(roots) != 1 || roots[0].fs != "overlay" {
		return result, errors.New("SANDBOX_ROOT_UNKNOWN: 实际系统根不是唯一可核实的 OverlayFS")
	}
	if !strings.Contains(","+roots[0].options+",", ",rw,") || strings.Contains(","+roots[0].options+",", ",ro,") {
		return result, errors.New("SANDBOX_ROOT_READ_ONLY")
	}
	options := map[string]string{}
	for _, field := range strings.Split(roots[0].options, ",") {
		key, value, ok := strings.Cut(field, "=")
		if !ok || key != "upperdir" && key != "workdir" && key != "lowerdir" {
			continue
		}
		if _, exists := options[key]; exists {
			return result, errors.New("SANDBOX_ROOT_OPTIONS_AMBIGUOUS")
		}
		options[key] = value
	}
	result.Upper, result.Work, result.Lower = options["upperdir"], options["workdir"], options["lowerdir"]
	clean := func(path string) bool {
		return filepath.IsAbs(path) && filepath.Clean(path) == path && !strings.ContainsAny(path, "\x00\r\n")
	}
	if !clean(result.Upper) || !clean(result.Work) || result.Lower == "" || result.Upper == result.Work {
		return result, errors.New("SANDBOX_ROOT_OPTIONS_UNKNOWN")
	}
	backing := func(path string) (mount, error) {
		best := mount{}
		count := 0
		for _, m := range mounts {
			if path != m.target && !strings.HasPrefix(path, strings.TrimRight(m.target, "/")+"/") {
				continue
			}
			if len(m.target) > len(best.target) {
				best, count = m, 1
			} else if len(m.target) == len(best.target) {
				count++
			}
		}
		if count != 1 || best.target == "/" || best.root != "/" || (!strings.Contains(","+best.options+",", ",rw,") || strings.Contains(","+best.options+",", ",ro,")) {
			return best, errors.New("SANDBOX_ROOT_BACKING_UNKNOWN: 根可写层的实际挂载来源未核实")
		}
		return best, nil
	}
	upper, err := backing(result.Upper)
	if err != nil {
		return result, err
	}
	work, err := backing(result.Work)
	if err != nil {
		return result, err
	}
	if upper != work || result.Upper != upper.target+"/upper" || result.Work != upper.target+"/work" || upper.fs != "ext4" {
		return result, errors.New("SANDBOX_ROOT_LAYOUT_UNSUPPORTED: upper/work 不是同一完整 EXT4 挂载的标准目录")
	}
	if upper.target != "/overlay" && upper.target != "/ext_overlay" {
		return result, errors.New("SANDBOX_ROOT_LOCATION_UNSUPPORTED")
	}
	result.MountPoint, result.Device, result.Filesystem = upper.target, upper.device, upper.fs
	return result, nil
}
