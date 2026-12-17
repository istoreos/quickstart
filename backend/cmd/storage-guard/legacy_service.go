package main

import (
	"os"
	"syscall"
)

var nativeExec = syscall.Exec

// Upgrade compatibility only. Old init hooks must not consult QuickStart's
// registration or mount old storage. A native package upgrade removes the
// hook; QuickStart never installs it again. Freeze/hotplug helpers are separate.
func legacyServiceCommand(mode string, args []string, exec func(string, []string, []string) error) (bool, error) {
	switch mode {
	case "host-check", "host-incus-check":
		return true, nil
	case "run":
		return true, exec("/usr/bin/dockerd", append([]string{"/usr/bin/dockerd"}, args...), os.Environ())
	}
	return false, nil
}
