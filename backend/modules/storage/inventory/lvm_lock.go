package inventory

import (
	"context"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/storage/lvmguard"
)

func (SystemHost) LVMFileLockDirectory(path string) error { return lvmguard.CheckDirectory(path) }
func (c *Collector) lvmFileLock(ctx context.Context, at string) Capability {
	cap := Capability{Feature: "lvm-file-lock", State: "unknown", ReasonCode: "LVM_FILE_LOCK_UNKNOWN", Message: "尚未核实LV扩容的本机VG锁；不能只按卷名扩容", SampledAt: at}
	if !c.host.LookPath("lvmconfig") {
		cap.State, cap.ReasonCode, cap.Message = "missing", "TOOL_MISSING", "缺少lvmconfig，不能核实扩容锁"
		return cap
	}
	dir, err := lvmguard.Directory(ctx, c.host)
	if err != nil {
		cap.State = "error"
		if strings.Contains(err.Error(), "UNSUPPORTED") {
			cap.State = "unsupported"
		}
		cap.Message = err.Error()
		return cap
	}
	check, ok := c.host.(interface{ LVMFileLockDirectory(string) error })
	if !ok {
		return cap
	}
	if err = check.LVMFileLockDirectory(dir); err != nil {
		cap.State, cap.Message = "error", err.Error()
		return cap
	}
	cap.State, cap.ReasonCode, cap.Message = "ready", "", "本机VG文件锁已核实；LV扩容在同一VG锁内核对UUID并执行"
	return cap
}
