package main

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

func main() {
	if len(os.Args) == 2 && os.Args[1] == "volume-boot" {
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		if os.Geteuid() != 0 {
			fmt.Fprintln(os.Stderr, "volume boot requires root")
			os.Exit(1)
		}
		if err := lvm.RestoreDefaultVolumes(ctx); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) == 2 && os.Args[1] == "root-sandbox-restore-version" {
		fmt.Println("quickstart-root-restore-copy-v1")
		return
	}

	if len(os.Args) == 2 && os.Args[1] == "root-sandbox-boot-base-proof" {
		if err := runBootBaseIdentity(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) == 2 && os.Args[1] == "root-sandbox-runtime-proof" {
		if e := runRootRuntimeProof(); e != nil {
			fmt.Fprintln(os.Stderr, e)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) == 2 && os.Args[1] == "root-sandbox-base-proof" {
		if err := runBaseIdentity(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) == 2 && os.Args[1] == "root-sandbox-audit" {
		firmware, err := sandboxboot.Audit(false)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		json.NewEncoder(os.Stdout).Encode(map[string]string{"protocol": firmware.Protocol, "firmwareId": firmware.ID(), "kernel": firmware.Kernel})
		return
	}
	if len(os.Args) == 2 {
		var run func(context.Context) error
		switch os.Args[1] {
		case "root-sandbox-prepare":
			run = sandboxboot.Prepare
		case "root-sandbox-bind":
			run = sandboxboot.BindControl
		case "root-sandbox-verify":
			run = sandboxboot.Verify
		}
		if run != nil {
			err := run(context.Background())
			if errors.Is(err, sandboxboot.ErrNoControl) {
				os.Exit(10)
			}
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			fmt.Println("quickstart-root-sandbox-ok-v1")
			return
		}
	}
	if (len(os.Args) == 2 || len(os.Args) == 3) && (os.Args[1] == "hotplug-install-check" || os.Args[1] == "hotplug-ready") {
		root := "/"
		if len(os.Args) == 3 {
			root = os.Args[2]
		}
		if !filepath.IsAbs(root) || filepath.Clean(root) != root {
			fmt.Fprintln(os.Stderr, "invalid installation root")
			os.Exit(2)
		}
		native := hotplug.Native{Guard: filepath.Join(root, "usr/libexec/quickstart-storage-guard"), HookPath: filepath.Join(root, "etc/hotplug.d/block/10-mount")}
		var err error
		if os.Args[1] == "hotplug-install-check" {
			err = native.CheckInstallPaths()
		} else {
			err = native.Ready(context.Background())
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Println("quickstart-block-" + os.Args[1] + "-ok-v1")
		return
	}
	if len(os.Args) == 2 && os.Args[1] == "hotplug-version" {
		fmt.Println(hotplug.Protocol)
		return
	}
	if len(os.Args) == 2 && os.Args[1] == "block-hotplug" {
		if err := runBlockHotplug(); err != nil {
			fmt.Fprintln(os.Stderr, "存储热插拔处理已推迟：", err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) == 2 {
		if handled, err := handleFreeze(os.Args[1]); handled {
			if err != nil {
				fmt.Fprintln(os.Stderr, "恢复点冻结保护未完成，需核对原任务与文件系统状态")
				os.Exit(1)
			}
			return
		}
	}
	if len(os.Args) == 2 && os.Args[1] == "version" {
		fmt.Println("quickstart-storage-guard-v1")
		return
	}
	if len(os.Args) == 2 && os.Args[1] == "host-version" {
		fmt.Println("quickstart-lighthost-guard-v1")
		return
	}
	if len(os.Args) >= 2 {
		if handled, err := legacyServiceCommand(os.Args[1], os.Args[2:], nativeExec); handled {
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			return
		}
	}
	fmt.Fprintln(os.Stderr, "usage: quickstart-storage-guard version | block-hotplug | recovery-lvm-snapshot")
	os.Exit(2)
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
