package maintenance

import (
	"context"
	"os"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
)

func correlateSMART(current, previous Report, sameBoot bool) Report {
	current.RequestedAction = previous.RequestedAction
	current.EvidenceBoot = previous.EvidenceBoot
	current.BaselineFingerprint = previous.BaselineFingerprint
	current.ObservedRunning = previous.ObservedRunning
	state, fingerprint := current.SelfState, current.HistoryFingerprint
	if previous.RequestedAction == "offline" {
		state, fingerprint = current.OfflineState, current.OfflineState
	}
	if state == "running" {
		current.State = "running"
		current.ObservedRunning = true
		return current
	}
	if !sameBoot || previous.RequestedAction == "" {
		current.State = "unknown"
		current.Message = "缺少本次请求关联或已跨重启，历史结果不能证明本次完成"
		return current
	}
	if terminal(state) && ((previous.RequestedAction == "offline" && previous.ObservedRunning) || (fingerprint != "" && previous.BaselineFingerprint != "" && fingerprint != previous.BaselineFingerprint)) {
		current.State = state
		current.Message = "本次设备维护结果：" + state
		return current
	}
	if state == "unknown" || state == "" {
		current.State = "unknown"
		current.Message = "本次设备结果尚未核实"
	} else {
		current.State = "unknown"
		current.Message = "仅取得历史结果，未核实本次维护已完成"
	}
	return current
}
func (n Native) smartPoll(ctx context.Context, r inventory.Resource, previous Report) (Report, error) {
	current, e := n.smart(ctx, r, "")
	if e != nil {
		return current, e
	}
	boot, e := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if e != nil {
		return current, e
	}
	return correlateSMART(current, previous, strings.TrimSpace(string(boot)) == previous.EvidenceBoot), nil
}
