package storageguard

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/freeze"
	"github.com/istoreos/quickstart/backend/modules/storage/hotplug"
	"github.com/istoreos/quickstart/backend/modules/storage/lvm"
	"github.com/istoreos/quickstart/backend/modules/storage/sandboxboot"
)

const usage = "usage: quickstart storage-guard block-hotplug | hotplug-ready [root] | root-sandbox-prepare | recovery-lvm-snapshot | ..."

// Run executes a storage command before the HTTP service starts. The caller
// owns process exit; this module returns the historical shell exit status.
func Run(args []string) int {
	code, err := run(args)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
	}
	return code
}

func run(args []string) (int, error) {
	if len(args) == 0 {
		return 2, errors.New(usage)
	}
	mode := args[0]
	if mode == "hotplug-install-check" || mode == "hotplug-ready" {
		return runHotplugCheck(mode, args[1:])
	}
	if len(args) != 1 {
		return 2, errors.New(usage)
	}

	switch mode {
	case "volume-boot":
		if os.Geteuid() != 0 {
			return 1, errors.New("volume boot requires root")
		}
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		if err := lvm.RestoreDefaultVolumes(ctx); err != nil {
			return 1, err
		}
	case "root-sandbox-restore-version":
		fmt.Println("quickstart-root-restore-copy-v1")
	case "root-sandbox-boot-base-proof":
		if err := runBootBaseIdentity(); err != nil {
			return 1, err
		}
	case "root-sandbox-runtime-proof":
		if err := runRootRuntimeProof(); err != nil {
			return 1, err
		}
	case "root-sandbox-base-proof":
		if err := runBaseIdentity(); err != nil {
			return 1, err
		}
	case "root-sandbox-audit":
		firmware, err := sandboxboot.Audit(false)
		if err != nil {
			return 1, err
		}
		if err := json.NewEncoder(os.Stdout).Encode(map[string]string{"protocol": firmware.Protocol, "firmwareId": firmware.ID(), "kernel": firmware.Kernel}); err != nil {
			return 1, err
		}
	case "root-sandbox-prepare", "root-sandbox-bind", "root-sandbox-verify":
		var operation func(context.Context) error
		switch mode {
		case "root-sandbox-prepare":
			operation = sandboxboot.Prepare
		case "root-sandbox-bind":
			operation = sandboxboot.BindControl
		case "root-sandbox-verify":
			operation = sandboxboot.Verify
		}
		err := operation(context.Background())
		if errors.Is(err, sandboxboot.ErrNoControl) {
			return 10, nil
		}
		if err != nil {
			return 1, err
		}
		fmt.Println("quickstart-root-sandbox-ok-v1")
	case "hotplug-version":
		fmt.Println(hotplug.Protocol)
	case "block-hotplug":
		if err := runBlockHotplug(); err != nil {
			return 1, fmt.Errorf("存储热插拔处理已推迟： %w", err)
		}
	default:
		handled, err := handleFreeze(mode)
		if !handled {
			return 2, errors.New(usage)
		}
		if err != nil {
			return 1, errors.New("恢复点冻结保护未完成，需核对原任务与文件系统状态")
		}
	}
	return 0, nil
}

func runHotplugCheck(mode string, args []string) (int, error) {
	if len(args) > 1 {
		return 2, errors.New(usage)
	}
	root := "/"
	if len(args) == 1 {
		root = args[0]
	}
	if !filepath.IsAbs(root) || filepath.Clean(root) != root {
		return 2, errors.New("invalid installation root")
	}
	native := hotplug.Native{
		Guard:    filepath.Join(root, "usr/sbin/quickstart"),
		HookPath: filepath.Join(root, "etc/hotplug.d/block/10-mount"),
	}
	var err error
	if mode == "hotplug-install-check" {
		err = native.CheckInstallPaths()
	} else {
		err = native.Ready(context.Background())
	}
	if err != nil {
		return 1, err
	}
	fmt.Println("quickstart-block-" + mode + "-ok-v1")
	return 0, nil
}

func handleFreeze(mode string) (bool, error) {
	switch mode {
	case "recovery-root-lvm-cleanup-version":
		fmt.Println(freeze.RootCleanupLVMProtocol)
		return true, nil
	case "recovery-root-lvm-cleanup":
		if err := runRootDeleteMode(true); err != nil {
			return true, err
		}
		fmt.Println(freeze.RootCleanupLVMProtocol)
		return true, nil
	case "recovery-root-lvm-delete-version":
		fmt.Println(freeze.RootDeleteLVMProtocol)
		return true, nil
	case "recovery-root-lvm-delete":
		if err := runRootDelete(); err != nil {
			return true, err
		}
		fmt.Println(freeze.RootDeleteLVMProtocol)
		return true, nil
	case "recovery-root-lvm-version":
		fmt.Println(freeze.RootLVMProtocol)
		return true, nil
	case "recovery-root-lvm-snapshot":
		if err := runRootSnapshot(); err != nil {
			return true, err
		}
		fmt.Println(freeze.RootLVMProtocol)
		return true, nil
	case "recovery-lvm-version":
		fmt.Println(freeze.LVMProtocol)
		return true, nil
	case "recovery-lvm-snapshot":
		return true, freeze.RunLVMSnapshot()
	}
	return false, nil
}
