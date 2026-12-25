package attention

import (
	"strconv"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
)

// Several owners can use different directories on one EXT4. One known failure
// keeps their shared condition active; recovery requires every owner to be known
// healthy. Sequentially merging each owner would invent a recovery every poll.
func coalesce(values []Signal) []Signal {
	out := []Signal{}
	index := map[string]int{}
	for _, v := range values {
		key := v.Binding.ID + "|" + v.Binding.Identity + "|" + v.Kind
		i, ok := index[key]
		if !ok {
			index[key] = len(out)
			out = append(out, v)
			continue
		}
		previous := out[i]
		failed := previous.Known && previous.Active || v.Known && v.Active
		known := failed || previous.Known && v.Known
		message := previous.Message
		if v.Known && v.Active {
			if !previous.Known || !previous.Active {
				message = v.Message
			} else if !strings.Contains(message, v.Message) {
				message += "；" + v.Message
			}
		}
		out[i] = Signal{previous.Binding, previous.Kind, known, failed, message}
	}
	return out
}

func unique(s inventory.Snapshot, b Binding) bool {
	target, ok := s.Resource(b.ID)
	if !ok || target.Identity.Key != b.Identity || !target.Identity.Reliable || target.ReadState != inventory.Fresh {
		return false
	}
	count := 0
	for _, r := range s.Resources {
		// Filesystem projections intentionally retain their carrier's identity;
		// they are not a second disk/array. Ambiguity is checked within the kind.
		if r.Kind == target.Kind && r.Identity.Key == b.Identity {
			if r.ID != b.ID || !r.Identity.Reliable || r.ReadState != inventory.Fresh {
				return false
			}
			count++
		}
	}
	return count == 1
}
func signals(o Observation, expected []Binding) []Signal {
	out := append([]Signal{}, o.Signals...)
	for _, r := range o.Snapshot.Resources {
		b := Binding{r.ID, r.Identity.Key}
		if !unique(o.Snapshot, b) {
			continue
		}
		if r.Kind == "md" {
			degraded, e := strconv.ParseUint(r.Details["mdDegraded"], 10, 64)
			out = append(out, Signal{b, "md-degraded", e == nil && r.Details["mdActivityState"] == "fresh", degraded > 0, "阵列成员缺失；查看成员及恢复资格"})
		}
		if r.Kind == "thin-pool" {
			fresh := r.Details["thinStatusState"] == "fresh"
			out = append(out, Signal{b, "thin-data", fresh && r.Capacity.DataUsedPercent != nil, r.Capacity.DataUsedPercent != nil && *r.Capacity.DataUsedPercent >= 85, "thin数据占用达到85%；前往所属模块处理容量"})
			out = append(out, Signal{b, "thin-metadata", fresh && r.Capacity.MetadataUsedPercent != nil, r.Capacity.MetadataUsedPercent != nil && *r.Capacity.MetadataUsedPercent >= 75, "thin元数据占用达到75%；核对余量与扩容能力"})
		}
	}
	// Only a complete fresh physical inventory can prove absence. Duplicate or
	// unreliable identities remain unknown, never recover an existing alert.
	if o.Snapshot.ReadState == inventory.Fresh {
		for _, b := range expected {
			_, present := o.Snapshot.Resource(b.ID)
			known := !present || unique(o.Snapshot, b)
			if !present {
				for _, r := range o.Snapshot.Resources {
					if r.Kind == "disk" && !r.Identity.Reliable && (r.Identity.Key == b.Identity || r.Identity.Reason == "DUPLICATE_IDENTITY" && strings.HasPrefix(r.Identity.Key, b.Identity+":")) {
						known = false
					}
				}
			}
			out = append(out, Signal{b, "device-missing", known, !present, "已登记硬盘未发现；核对连接与稳定身份"})
		}
	}
	return out
}
