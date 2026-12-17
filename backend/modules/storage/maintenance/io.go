package maintenance

import (
	"errors"
	"strconv"
	"strings"
	"time"
)

type ioSample struct{ Sectors, BusyMS, WeightedMS uint64 }

func parseIO(raw []byte) (ioSample, error) {
	f := strings.Fields(string(raw))
	if len(f) < 11 {
		return ioSample{}, errors.New("MAINTENANCE_IO_UNKNOWN")
	}
	rd, e1 := strconv.ParseUint(f[2], 10, 64)
	wr, e2 := strconv.ParseUint(f[6], 10, 64)
	busy, e3 := strconv.ParseUint(f[9], 10, 64)
	weighted, e4 := strconv.ParseUint(f[10], 10, 64)
	if e1 != nil || e2 != nil || e3 != nil || e4 != nil || rd > ^uint64(0)-wr {
		return ioSample{}, errors.New("MAINTENANCE_IO_UNKNOWN")
	}
	return ioSample{rd + wr, busy, weighted}, nil
}
func ioConflict(before, after ioSample, elapsed time.Duration) error {
	if elapsed <= 0 || after.Sectors < before.Sectors || after.BusyMS < before.BusyMS || after.WeightedMS < before.WeightedMS {
		return errors.New("MAINTENANCE_IO_COUNTER_RESET")
	}
	if float64(after.Sectors-before.Sectors)*512/elapsed.Seconds() > 64*1024*1024 {
		return errors.New("MAINTENANCE_DEFERRED: 同物理来源采样I/O超过64MiB/s，稍后重试")
	}
	ms := float64(elapsed) / float64(time.Millisecond)
	if float64(after.BusyMS-before.BusyMS) >= ms/2 || float64(after.WeightedMS-before.WeightedMS) >= ms/2 {
		return errors.New("MAINTENANCE_DEFERRED: 同物理来源在采样窗口持续繁忙，稍后重试")
	}
	return nil
}
