package utils

import (
	"context"
	"fmt"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"strings"
)

// StorageRun executes one shell step at a time. It does not change BatchRun's
// historical semantics for unrelated modules or introduce global shell -e.
func StorageRun(ctx context.Context, commands []string, timeout int) error {
	for i, command := range commands {
		if err := lease.Run(ctx, storageCommandLabel(command), func() error { return BatchRun(ctx, []string{command}, timeout) }); err != nil {
			return fmt.Errorf("storage step %d failed: %w", i+1, err)
		}
	}
	return nil
}
func StorageOutErr(ctx context.Context, commands []string, timeout int) (string, string, error) {
	var output, diagnostic strings.Builder
	for i, command := range commands {
		var out, stderr string
		err := lease.Run(ctx, storageCommandLabel(command), func() error {
			var err error
			out, stderr, err = BatchOutErr(ctx, []string{command}, timeout)
			return err
		})
		output.WriteString(out)
		diagnostic.WriteString(stderr)
		if err != nil {
			return output.String(), diagnostic.String(), fmt.Errorf("storage step %d failed: %w", i+1, err)
		}
	}
	return output.String(), diagnostic.String(), nil
}

func StorageOutputCmd(ctx context.Context, command string, timeout int) ([]byte, error) {
	var out []byte
	err := lease.Run(ctx, storageCommandLabel(command), func() error { var err error; out, err = BatchOutputCmd(ctx, command, timeout); return err })
	return out, err
}
func storageCommandLabel(command string) string {
	words := strings.Fields(command)
	if len(words) == 0 {
		return "存储步骤"
	}
	switch words[0] {
	case "dd":
		return "清除指定范围签名"
	case "parted":
		return "更新分区表或创建分区"
	case "mkfs.ext4":
		return "EXT4 格式化"
	case "mount", "busybox":
		return "挂载文件系统"
	case "umount":
		return "卸载文件系统"
	case "uci":
		return "保存存储配置"
	case "mdadm":
		return "执行阵列操作"
	}
	return "准备存储或更新服务"
}
