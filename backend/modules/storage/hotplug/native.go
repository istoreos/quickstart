package hotplug

import (
	"bytes"
	"context"
	"errors"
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
const firmwareHookMarkerV4 = "# quickstart-hotplug-policy-v4:"
const firmwarePortMarkerV4 = "# quickstart-hotplug-port-v4:"
const firmwarePolicyVersion = "system-block-hotplug-policy-v3"

func validFirmwareHook(raw []byte) bool {
	return bytes.HasPrefix(raw, []byte(firmwareHookMarkerV4)) &&
		!bytes.Contains(raw, []byte("storage-hotplug-skip.list")) && !bytes.Contains(raw, []byte("storage-hotplug-fence.")) &&
		bytes.Contains(raw, []byte("/usr/libexec/block-hotplug-policy block")) &&
		bytes.Contains(raw, []byte("/sbin/block hotplug")) &&
		!bytes.Contains(raw, []byte("/usr/sbin/quickstart")) &&
		!bytes.Contains(raw, []byte("/usr/libexec/quickstart-storage-guard"))
}

func validFirmwarePortHook(raw []byte) bool {
	return bytes.HasPrefix(raw, []byte(firmwarePortMarkerV4)) &&
		!bytes.Contains(raw, []byte("storage-hotplug-skip.list")) &&
		bytes.Contains(raw, []byte("/usr/libexec/block-hotplug-policy port")) &&
		bytes.Contains(raw, []byte("/usr/libexec/blockmount.sh")) &&
		!bytes.Contains(raw, []byte("/usr/sbin/quickstart")) &&
		!bytes.Contains(raw, []byte("/usr/libexec/quickstart-storage-guard"))
}

type Native struct{ HookPath, PolicyPath string }

func (n Native) policyPath() string {
	if n.PolicyPath != "" {
		return n.PolicyPath
	}
	return "/usr/libexec/block-hotplug-policy"
}

func (n Native) hookPath() string {
	hook := n.HookPath
	if hook == "" {
		hook = "/etc/hotplug.d/block/10-mount"
	}
	return hook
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
	hook := n.hookPath()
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
	if !validFirmwareHook(raw) {
		return errors.New("RECOVERY_HOTPLUG_HOOK_MISMATCH: 系统热插拔脚本缺少完整策略；已有记录仍可查看")
	}
	// iStoreOS port mounting runs before block-mount's 10-mount hook.
	// Its independent DM/loop ownership policy must match the main hook.
	portHook := filepath.Join(filepath.Dir(hook), "09-blockmount")
	if err := trustedFile(portHook, 4096, false); err == nil {
		raw, err = os.ReadFile(portHook)
		if err != nil || !validFirmwarePortHook(raw) {
			return errors.New("RECOVERY_HOTPLUG_PORT_HOOK_MISMATCH: 端口挂载脚本缺少完整策略；已有记录仍可查看")
		}
	} else if !os.IsNotExist(err) {
		return errors.New("RECOVERY_HOTPLUG_PORT_HOOK_UNTRUSTED: 端口挂载脚本或目录权限不可信；已有记录仍可查看")
	} else {
		// iStoreOS may enable port mounting later. Its installed helper must
		// have a matching hotplug gate even when port_mount is currently off.
		if _, err := os.Lstat("/usr/libexec/blockmount.sh"); err == nil {
			return errors.New("RECOVERY_HOTPLUG_PORT_HOOK_MISMATCH: 端口挂载脚本未安装；已有记录仍可查看")
		} else if !os.IsNotExist(err) {
			return errors.New("RECOVERY_HOTPLUG_PORT_HOOK_UNTRUSTED: 无法检查端口挂载组件；已有记录仍可查看")
		}
	}
	// Only the v4 hooks have no dependency on the retired device-name list.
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
