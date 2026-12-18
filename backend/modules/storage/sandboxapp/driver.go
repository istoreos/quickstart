package sandboxapp

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
)

// Drivers used by the actual base disk are already available before its root
// upper is mounted. Additional source drivers must be built into the audited
// ROM kernel. Runtime-loaded modules and a visible warm LV alone are not proof.
func checkSourceDrivers(s inventory.Snapshot, source, base inventory.Resource, kernel string) error {
	physical := func(r inventory.Resource) (inventory.Resource, error) {
		if r.Kind == "partition" && len(r.Parents) == 1 {
			var ok bool
			r, ok = s.Resource(r.Parents[0])
			if !ok {
				return r, errors.New("SANDBOX_BOOT_PARENT_UNKNOWN")
			}
		}
		if r.Kind != "disk" {
			return r, errors.New("SANDBOX_BOOT_DISK_REQUIRED")
		}
		return r, nil
	}
	disk, err := physical(source)
	if err != nil {
		return err
	}
	baseDisk, err := physical(base)
	if err != nil {
		return err
	}
	wanted, err := deviceDrivers(disk)
	if err != nil {
		return err
	}
	known, err := deviceDrivers(baseDisk)
	if err != nil {
		return err
	}
	if !regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+[-.A-Za-z0-9_]*$`).MatchString(kernel) {
		return errors.New("SANDBOX_BOOT_KERNEL_INVALID")
	}
	raw, err := os.ReadFile("/rom/lib/modules/" + kernel + "/modules.builtin")
	if err != nil {
		return errors.New("SANDBOX_BOOT_BUILTINS_UNKNOWN")
	}
	return driversAvailable(wanted, known, string(raw))
}

var blockName = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}$`)

func deviceDrivers(disk inventory.Resource) ([]string, error) {
	name := disk.Details["kernelName"]
	if !blockName.MatchString(name) {
		return nil, errors.New("SANDBOX_BOOT_DEVICE_UNKNOWN")
	}
	path, err := filepath.EvalSymlinks("/sys/class/block/" + name)
	if err != nil {
		return nil, err
	}
	if !strings.HasPrefix(path, "/sys/devices/") || strings.HasPrefix(path, "/sys/devices/virtual/") {
		return nil, errors.New("SANDBOX_BOOT_VIRTUAL_SOURCE_UNPROVEN")
	}
	result := []string{}
	for current := path; strings.HasPrefix(current, "/sys/devices/"); current = filepath.Dir(current) {
		driver, err := filepath.EvalSymlinks(filepath.Join(current, "driver"))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		module, err := filepath.EvalSymlinks(filepath.Join(driver, "module"))
		if err == nil {
			result = append(result, filepath.Base(module))
		} else if os.IsNotExist(err) {
			result = append(result, filepath.Base(driver))
		} else {
			return nil, err
		}
	}
	if len(result) == 0 {
		return nil, errors.New("SANDBOX_BOOT_DRIVER_UNKNOWN")
	}
	return result, nil
}
func driversAvailable(wanted, base []string, builtin string) error {
	normalize := func(value string) string { return strings.ReplaceAll(value, "-", "_") }
	available := map[string]bool{}
	for _, name := range base {
		available[normalize(name)] = true
	}
	for _, line := range strings.Split(builtin, "\n") {
		if strings.HasSuffix(line, ".ko") {
			available[normalize(strings.TrimSuffix(filepath.Base(line), ".ko"))] = true
		}
	}
	if len(wanted) == 0 {
		return errors.New("SANDBOX_BOOT_DRIVER_UNKNOWN")
	}
	for _, name := range wanted {
		if name == "" || !available[normalize(name)] {
			return errors.New("SANDBOX_BOOT_DRIVER_UNPROVEN: 此来源的启动驱动尚未在基础启动链或固件内核中核实")
		}
	}
	return nil
}
