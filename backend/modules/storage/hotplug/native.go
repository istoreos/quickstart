package hotplug

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/appmount"
	"golang.org/x/sys/unix"
)

// Firmware owns these scripts. Quickstart checks only the declared contract;
// the reference implementation lives under integration/istoreos-24.10.
const mountHookMarker = "# quickstart-hotplug-skip-v2:"
const firmwareHookMarker = "# quickstart-hotplug-policy-v3:"
const portHookMarker = "# quickstart-hotplug-skip-v1:"
const firmwarePortMarker = "# quickstart-hotplug-port-v3:"
const firmwarePolicyVersion = "system-block-hotplug-policy-v3"

func validFirmwareHook(raw []byte) bool {
	return bytes.HasPrefix(raw, []byte(firmwareHookMarker)) &&
		bytes.Contains(raw, []byte("storage-hotplug-skip.list")) &&
		bytes.Contains(raw, []byte("storage-hotplug-fence.request")) &&
		bytes.Contains(raw, []byte("/usr/libexec/block-hotplug-policy block")) &&
		bytes.Contains(raw, []byte("/sbin/block hotplug")) &&
		!bytes.Contains(raw, []byte("/usr/sbin/quickstart")) &&
		!bytes.Contains(raw, []byte("/usr/libexec/quickstart-storage-guard"))
}

func validFirmwarePortHook(raw []byte) bool {
	return bytes.HasPrefix(raw, []byte(firmwarePortMarker)) &&
		bytes.Contains(raw, []byte("storage-hotplug-skip.list")) &&
		bytes.Contains(raw, []byte("/usr/libexec/block-hotplug-policy port")) &&
		bytes.Contains(raw, []byte("/usr/libexec/blockmount.sh")) &&
		!bytes.Contains(raw, []byte("/usr/sbin/quickstart")) &&
		!bytes.Contains(raw, []byte("/usr/libexec/quickstart-storage-guard"))
}

type Native struct{ Guard, HookPath, PolicyPath string }

func (n Native) policyPath() string {
	if n.PolicyPath != "" {
		return n.PolicyPath
	}
	return "/usr/libexec/block-hotplug-policy"
}

func (n Native) paths() (guard, hook string) {
	guard, hook = n.Guard, n.HookPath
	if guard == "" {
		guard = "/usr/sbin/quickstart"
	}
	if hook == "" {
		hook = "/etc/hotplug.d/block/10-mount"
	}
	return
}

// CheckInstallPaths is read-only. The installer must verify existing parent
// directories before replacing components; it must not silently chmod them.
func (n Native) CheckInstallPaths() error {
	guard, hook := n.paths()
	for _, path := range []string{guard, hook} {
		dir, err := appmount.Open(filepath.Dir(path), false)
		if err != nil {
			return fmt.Errorf("HOTPLUG_INSTALL_PATH_UNTRUSTED: %s: %w", filepath.Dir(path), err)
		}
		dir.Close()
	}
	return nil
}

func trustedFile(path string, limit int64, executable bool) error {
	dir, err := appmount.Open(filepath.Dir(path), false)
	if err != nil {
		return err
	}
	defer dir.Close()
	var info unix.Stat_t
	if err = unix.Lstat(path, &info); err != nil {
		return err
	}
	if info.Uid != 0 || info.Mode&unix.S_IFMT != unix.S_IFREG || info.Mode&0022 != 0 || info.Size <= 0 || info.Size > limit || (executable && info.Mode&0100 == 0) {
		return errors.New("untrusted storage hotplug component")
	}
	return nil
}

type protocolOutput struct{ data []byte }

func (b *protocolOutput) Len() int       { return len(b.data) }
func (b *protocolOutput) String() string { return string(b.data) }

func (b *protocolOutput) Write(p []byte) (int, error) {
	if b.Len()+len(p) > 256 {
		return 0, errors.New("protocol output limit")
	}
	b.data = append(b.data, p...)
	return len(p), nil
}

func (n Native) Ready(ctx context.Context) error {
	guard, hook := n.paths()
	for _, component := range []struct {
		path       string
		limit      int64
		executable bool
	}{{hook, 4096, false}} {
		if err := trustedFile(component.path, component.limit, component.executable); err != nil {
			if os.IsNotExist(err) {
				return errors.New("RECOVERY_HOTPLUG_NOT_INSTALLED: 未安装存储热插拔保护组件，请安装配套程序与脚本；已有记录仍可查看")
			}
			return errors.New("RECOVERY_HOTPLUG_UNTRUSTED: 存储热插拔保护组件或父目录权限不可信，请修复 root 所有权及写权限；已有记录仍可查看")
		}
	}
	raw, err := os.ReadFile(hook)
	if err != nil {
		return errors.New("RECOVERY_HOTPLUG_PROBE_FAILED: 读取热插拔保护脚本失败，请核对存储与日志后重试；已有记录仍可查看")
	}
	firmwarePolicy := bytes.HasPrefix(raw, []byte(firmwareHookMarker))
	if !firmwarePolicy && !bytes.HasPrefix(raw, []byte(mountHookMarker)) {
		return errors.New("RECOVERY_HOTPLUG_HOOK_MISMATCH: 系统热插拔脚本版本不匹配，请安装配套保护组件；已有记录仍可查看")
	}
	if firmwarePolicy && !validFirmwareHook(raw) {
		return errors.New("RECOVERY_HOTPLUG_HOOK_MISMATCH: 系统热插拔脚本缺少完整策略；已有记录仍可查看")
	}
	// iStoreOS port mounting runs before block-mount's 10-mount hook. If it is
	// installed, it must honor the same temporary skip list.
	portHook := filepath.Join(filepath.Dir(hook), "09-blockmount")
	if err := trustedFile(portHook, 4096, false); err == nil {
		raw, err = os.ReadFile(portHook)
		if err != nil || (firmwarePolicy && !validFirmwarePortHook(raw)) || (!firmwarePolicy && !bytes.HasPrefix(raw, []byte(portHookMarker))) {
			return errors.New("RECOVERY_HOTPLUG_PORT_HOOK_MISMATCH: 端口挂载脚本未支持分区编辑名单；已有记录仍可查看")
		}
	} else if !os.IsNotExist(err) {
		return errors.New("RECOVERY_HOTPLUG_PORT_HOOK_UNTRUSTED: 端口挂载脚本或目录权限不可信；已有记录仍可查看")
	} else if firmwarePolicy {
		// iStoreOS may enable port mounting later. Its installed helper must
		// have a matching hotplug gate even when port_mount is currently off.
		if _, err := os.Lstat("/usr/libexec/blockmount.sh"); err == nil {
			return errors.New("RECOVERY_HOTPLUG_PORT_HOOK_MISMATCH: 端口挂载脚本未安装；已有记录仍可查看")
		} else if !os.IsNotExist(err) {
			return errors.New("RECOVERY_HOTPLUG_PORT_HOOK_UNTRUSTED: 无法检查端口挂载组件；已有记录仍可查看")
		}
	}
	// The v3 firmware owns DM/loop policy and never executes Quickstart from
	// hotplug. Its root-owned script contract is sufficient for this gate.
	if firmwarePolicy {
		if err := trustedFile(n.policyPath(), 1024*1024, true); err != nil {
			return errors.New("RECOVERY_HOTPLUG_POLICY_UNAVAILABLE: 系统挂载策略组件未安装或权限不可信；已有记录仍可查看")
		}
		probe, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		cmd := exec.CommandContext(probe, n.policyPath(), "--version")
		cmd.WaitDelay = 200 * time.Millisecond
		output := &protocolOutput{}
		cmd.Stdout, cmd.Stderr = output, io.Discard
		if err := cmd.Run(); err != nil || strings.TrimSpace(output.String()) != firmwarePolicyVersion {
			return errors.New("RECOVERY_HOTPLUG_POLICY_MISMATCH: 系统挂载策略版本不匹配；已有记录仍可查看")
		}
		return nil
	}
	if err := trustedFile(guard, 64*1024*1024, true); err != nil {
		return errors.New("RECOVERY_HOTPLUG_UNTRUSTED: 存储热插拔保护程序不可用；已有记录仍可查看")
	}
	probe, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(probe, guard, "storage-internal", "hotplug-version")
	cmd.WaitDelay = 200 * time.Millisecond
	output := &protocolOutput{}
	cmd.Stdout, cmd.Stderr = output, io.Discard
	if err := cmd.Run(); err != nil {
		if probe.Err() != nil {
			return errors.New("RECOVERY_HOTPLUG_PROBE_TIMEOUT: 热插拔保护检测超时，请核对程序后重试；已有记录仍可查看")
		}
		return errors.New("RECOVERY_HOTPLUG_PROBE_FAILED: 热插拔保护检测失败，请核对程序与日志后重试；已有记录仍可查看")
	}
	if strings.TrimSpace(output.String()) != Protocol {
		return errors.New("RECOVERY_HOTPLUG_PROTOCOL_UNSUPPORTED: 热插拔保护协议不支持，请升级配套组件；已有记录仍可查看")
	}
	return nil
}
