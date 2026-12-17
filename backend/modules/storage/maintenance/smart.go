package maintenance

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// DecodeSMART retains warning bits independently of the current self-test.
// Exit zero without a verdict is unknown. A successful -t is only submitted.
func DecodeSMART(raw []byte, exit int, starting bool) (Report, error) {
	r := Report{State: "unknown", Message: "没有可核实的自检结果", SampledAt: time.Now().UTC(), ExitStatus: &exit, Health: "unknown"}
	if len(raw) > 256*1024 {
		return r, errors.New("SMART_OUTPUT_TOO_LARGE")
	}
	var doc struct {
		Smartctl struct {
			Exit     int `json:"exit_status"`
			Messages []struct {
				String string `json:"string"`
			} `json:"messages"`
		} `json:"smartctl"`
		Support *struct {
			Available bool `json:"available"`
		} `json:"smart_support"`
		Status *struct {
			Passed bool `json:"passed"`
		} `json:"smart_status"`
		Power *struct {
			String string `json:"string"`
		} `json:"power_mode"`
		ATA struct {
			Offline struct {
				Status struct {
					Value *int `json:"value"`
				} `json:"status"`
			} `json:"offline_data_collection"`
			Self struct {
				Status struct {
					Value     *int   `json:"value"`
					String    string `json:"string"`
					Remaining *int   `json:"remaining_percent"`
				} `json:"status"`
			} `json:"self_test"`
		} `json:"ata_smart_data"`
		Log        json.RawMessage `json:"ata_smart_self_test_log"`
		Attributes json.RawMessage `json:"ata_smart_attributes"`
		NVMe       struct {
			Current *struct {
				Value int `json:"value"`
			} `json:"current_self_test_operation"`
			Table []struct {
				Result struct {
					Value  *int   `json:"value"`
					String string `json:"string"`
				} `json:"self_test_result"`
			} `json:"table"`
		} `json:"nvme_self_test_log"`
	}
	if e := json.Unmarshal(raw, &doc); e != nil {
		return r, fmt.Errorf("SMART_JSON_INVALID: %w", e)
	}
	if doc.Smartctl.Exit != exit {
		return r, errors.New("SMART_EXIT_STATUS_MISMATCH")
	}
	for _, m := range doc.Smartctl.Messages {
		if len(r.Details) < 4096 {
			r.Details += m.String + "\n"
		}
	}
	if exit&8 != 0 {
		r.Health = "failed"
	}
	if doc.Status != nil {
		r.Health = "passed"
		if !doc.Status.Passed {
			r.Health = "failed"
		}
	}
	// Compact normal attribute/log JSON before applying the byte budget;
	// pretty-print whitespace must not make normal history disappear.
	var sections map[string]json.RawMessage
	_ = json.Unmarshal(raw, &sections)
	for _, name := range []string{"ata_smart_attributes", "ata_smart_self_test_log", "nvme_smart_health_information_log", "nvme_self_test_log", "temperature", "power_on_time", "power_cycle_count", "scsi_grown_defect_list", "scsi_error_counter_log"} {
		section := sections[name]
		if len(section) == 0 {
			continue
		}
		var compact bytes.Buffer
		if json.Compact(&compact, section) != nil {
			continue
		}
		if len(r.Details)+compact.Len()+len(name)+2 > 24*1024 {
			r.Details += "\n更多属性/日志超出本条保留限额，未保存全文\n"
			break
		}
		r.Details += name + ": " + compact.String() + "\n"
	}

	if doc.Power != nil && (strings.Contains(strings.ToLower(doc.Power.String), "standby") || strings.Contains(strings.ToLower(doc.Power.String), "sleep")) {
		r.State = "sleeping"
		r.Message = "设备休眠，未唤醒读取或提交自检"
		return r, nil
	}
	if doc.Support != nil && !doc.Support.Available {
		r.State = "unsupported"
		r.Message = "设备或透传链路不支持SMART"
		return r, nil
	}
	if exit&7 != 0 {
		r.State = "failed"
		r.Message = "设备打开或SMART命令失败，不能推断自检通过"
		return r, nil
	}
	if starting {
		r.State = "submitted"
		r.Message = "自检请求已提交，等待设备实际结果"
		return r, nil
	}
	if value := doc.ATA.Offline.Status.Value; value != nil {
		switch *value & 0x7f {
		case 0:
			r.OfflineState = "unknown"
		case 2:
			r.OfflineState = "completed"
		case 3, 4:
			r.OfflineState = "running"
		case 5:
			r.OfflineState = "aborted"
		case 6:
			r.OfflineState = "failed"
		default:
			r.OfflineState = "unknown"
		}
	}
	if value := doc.ATA.Self.Status.Value; value != nil {
		switch *value >> 4 {
		case 0:
			r.SelfState = "unknown"
		case 1, 2:
			r.SelfState = "aborted"
		case 3, 4, 5, 6, 7, 8:
			r.SelfState = "failed"
		case 15:
			r.SelfState = "running"
		default:
			r.SelfState = "unknown"
		}
		r.Message = doc.ATA.Self.Status.String
	}
	var log struct {
		Standard struct {
			Table []json.RawMessage `json:"table"`
		} `json:"standard"`
		Extended struct {
			Table []json.RawMessage `json:"table"`
		} `json:"extended"`
	}
	if len(doc.Log) > 0 && json.Unmarshal(doc.Log, &log) == nil {
		r.HistoryFingerprint = hashValue("empty-ata-log")
		table := log.Extended.Table
		if len(table) == 0 {
			table = log.Standard.Table
		}
		if len(table) > 0 {
			r.HistoryFingerprint = hashValue(table[0])
			if doc.ATA.Self.Status.Value != nil && *doc.ATA.Self.Status.Value == 0 {
				r.SelfState = "completed"
			}
		}
	}
	if doc.NVMe.Current != nil {
		r.HistoryFingerprint = hashValue("empty-nvme-log")
		r.SelfState = "unknown"
		if doc.NVMe.Current.Value != 0 {
			r.SelfState = "running"
		} else if len(doc.NVMe.Table) > 0 && doc.NVMe.Table[0].Result.Value != nil {
			v := *doc.NVMe.Table[0].Result.Value
			switch v {
			case 0:
				r.SelfState = "completed"
			case 1, 2, 3, 4:
				r.SelfState = "aborted"
			default:
				r.SelfState = "failed"
			}
			r.HistoryFingerprint = hashValue(doc.NVMe.Table[0])
			r.Message = doc.NVMe.Table[0].Result.String
		}
	}
	r.State = r.SelfState
	if r.State == "" {
		r.State = "unknown"
	}
	if r.OfflineState == "running" {
		r.State = "running"
	}
	if r.Message == "" {
		r.Message = "设备自检状态：" + r.State
	}
	return r, nil
}
