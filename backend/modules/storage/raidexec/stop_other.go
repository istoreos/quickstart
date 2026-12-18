//go:build !linux || (!amd64 && !arm64 && !arm)

package raidexec

import (
	"context"
	"errors"
)

func (h *Handle) StopMD(context.Context) error {
	return errors.New("RAID_STOP_ARCH_UNSUPPORTED: 此目标架构尚未验证阵列停止协议")
}
