package maintenance

import (
	"context"
	"errors"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"golang.org/x/sys/unix"
)

// A transition to idle alone cannot distinguish finish from cancellation.
// Linux emits a per-array done/interrupted result; retain its sequence and
// boot identity so an old message can never complete a new maintenance job.
func kernelMessages() (uint64, []string, error) {
	fd, e := unix.Open("/dev/kmsg", unix.O_RDONLY|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if e != nil {
		return 0, nil, e
	}
	defer unix.Close(fd)
	var last uint64
	lines := []string{}
	buf := make([]byte, 8192)
	for i := 0; i < 8192; i++ {
		n, e := unix.Read(fd, buf)
		if e == unix.EAGAIN {
			return last, lines, nil
		}
		if e == unix.EPIPE {
			continue
		}
		if e != nil {
			return last, nil, e
		}
		if n == 0 {
			return last, lines, nil
		}
		line := string(buf[:n])
		head := strings.SplitN(line, ";", 2)
		if len(head) != 2 {
			continue
		}
		fields := strings.Split(head[0], ",")
		if len(fields) < 3 {
			continue
		}
		seq, e := strconv.ParseUint(fields[1], 10, 64)
		if e != nil {
			return last, nil, e
		}
		last = seq
		if strings.HasPrefix(head[1], "md: ") {
			lines = append(lines, line)
		}
	}
	return last, nil, errors.New("MD_KERNEL_EVIDENCE_LIMIT")
}
func mdOutcome(lines []string, after uint64, name, action string) string {
	desc := "data-check"
	if action == "repair" {
		desc = "requested-resync"
	}
	prefix := "md: " + name + ": " + desc + " "
	outcome := ""
	for _, line := range lines {
		parts := strings.SplitN(line, ";", 2)
		if len(parts) != 2 {
			continue
		}
		fields := strings.Split(parts[0], ",")
		if len(fields) < 2 {
			continue
		}
		seq, e := strconv.ParseUint(fields[1], 10, 64)
		if e != nil || seq <= after {
			continue
		}
		text := strings.TrimSpace(parts[1])
		if text == prefix+"done." {
			outcome = "completed"
		}
		if text == prefix+"interrupted." {
			outcome = "aborted"
		}
	}
	return outcome
}
func (n Native) Poll(ctx context.Context, r inventory.Resource, previous Report) (Report, error) {
	if r.Kind != "md" {
		return n.smartPoll(ctx, r, previous)
	}
	result, e := n.md(ctx, r)
	if e != nil {
		return result, e
	}
	result.EvidenceCursor = previous.EvidenceCursor
	result.EvidenceBoot = previous.EvidenceBoot
	result.RequestedAction = previous.RequestedAction
	if result.Action != "idle" {
		if result.Action != previous.RequestedAction {
			result.State = "unknown"
			result.Message = "内核动作已改变，原维护结果待核实"
		}
		return result, nil
	}
	boot, e := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if e != nil || strings.TrimSpace(string(boot)) != previous.EvidenceBoot {
		result.State = "unknown"
		result.Message = "维护跨重启，当前空闲但原完成结果未核实"
		return result, nil
	}
	seq, e := strconv.ParseUint(previous.EvidenceCursor, 10, 64)
	if e != nil {
		return result, errors.New("MD_START_EVIDENCE_MISSING")
	}
	_, lines, e := kernelMessages()
	if e != nil {
		return result, e
	}
	outcome := mdOutcome(lines, seq, r.Details["kernelName"], previous.RequestedAction)
	result.State = outcome
	if outcome == "" {
		result.State = "unknown"
		result.Message = "内核空闲，但缺少本次完成或中断证据"
	} else {
		result.Message = "本次MD维护内核结果：" + outcome
	}
	if result.Degraded != nil && *result.Degraded != "0" {
		result.State = "failed"
		result.Message = "维护结束但阵列已降级"
	}
	result.SampledAt = time.Now().UTC()
	return result, nil
}
