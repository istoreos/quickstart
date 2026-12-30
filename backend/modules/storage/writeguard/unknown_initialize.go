package writeguard

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
)

// UnknownInitialize is a signed, single-device exception for unrecognized
// edge bytes on an unowned data disk or an assembled RAID device. It does not
// make that device appear blank.
type UnknownInitialize struct {
	DeviceID   string `json:"deviceId"`
	EdgeDigest string `json:"edgeDigest"`
}

func evaluateUnknownInitialize(s inventory.Snapshot, req Request) (Check, error) {
	check := Check{LockKeys: []string{}, Resources: []inventory.Resource{}}
	proof := req.UnknownInitialize
	if proof == nil || proof.DeviceID == "" || len(proof.EdgeDigest) != 64 || len(req.Targets) != 1 || req.Targets[0] != (Target{ID: proof.DeviceID, Mode: "erase"}) || len(req.Capabilities) != 1 || req.Capabilities[0] != "partition" || req.GPTRepair != nil || req.MBRRebuild != nil || req.WholeDeviceReplacement != nil || req.FilesystemReplacement != nil || req.RootSandboxClaim != nil || len(req.MountBindings) != 0 {
		return check, deny("UNKNOWN_INITIALIZE_SCOPE_INVALID", "", "仅允许明确确认的单个数据设备初始化")
	}
	for _, id := range []string{"blocks", "mounts", "swap", "applications"} {
		fresh := false
		for _, source := range s.Sources {
			if source.ID == id && source.ReadState == inventory.Fresh {
				fresh = true
				break
			}
		}
		if !fresh {
			return check, deny("SOURCE_UNKNOWN", id, "依赖来源未成功读取："+id)
		}
	}
	if !s.Has("partition") || s.UsageRevision == "" || inventory.UsageRevision(s.UsageFacts) != s.UsageRevision {
		return check, deny("UNKNOWN_INITIALIZE_FACTS_UNKNOWN", proof.DeviceID, "分区能力或使用记录尚未核实")
	}
	device, ok := s.Resource(proof.DeviceID)
	if !ok || device.Kind != "md" && device.Kind != "disk" || device.ReadState != inventory.Fresh || !device.Identity.Reliable || device.Identity.Key == "" || device.Capacity.BlockBytes == nil || device.PartitionTable != "" || device.Filesystem != "" || device.Owner != "unknown" && device.Owner != "" || device.Protected || device.ReadOnly || len(device.Mounts) != 0 || len(device.Consumers) != 0 || device.Details["holdersState"] != "fresh" || device.Details["maintenanceBusy"] != "" || device.Details["recoveryFreezeState"] != "" || inventory.MDLayoutIssue(device) != "" {
		return check, deny("UNKNOWN_INITIALIZE_DEVICE_UNSAFE", proof.DeviceID, "设备身份、布局、占用或阵列状态不满足初始化条件")
	}
	for _, resource := range s.Resources {
		if resource.ID == device.ID {
			continue
		}
		for _, parent := range resource.Parents {
			if parent == device.ID && resource.Kind != "unallocated-range" {
				return check, deny("UNKNOWN_INITIALIZE_DEVICE_IN_USE", resource.ID, "设备已有分区或其他使用者")
			}
		}
	}
	for _, fact := range s.UsageFacts {
		if fact.Device == device.CurrentPath || fact.DeviceKey != "" && fact.DeviceKey == device.Details["majorMinor"] || fact.UUID != "" && strings.EqualFold(fact.UUID, device.Identity.UUID) {
			return check, deny("UNKNOWN_INITIALIZE_DEVICE_REFERENCED", device.ID, "设备仍被配置引用")
		}
	}
	// Snapshot display operations and sampled capacities are not write facts.
	// Keep the same fingerprint across the planner and the native pinned check.
	keys := []string{"majorMinor", "logicalSectorBytes", "holdersState", "mdActivityState", "mdArrayState", "mdLevel", "mdDegraded", "mdSyncAction", "mdRaidDevices", "filesystemUUID"}
	details := map[string]string{}
	for _, key := range keys {
		details[key] = device.Details[key]
	}
	raw, _ := json.Marshal([]any{req, device.ID, device.Revision, device.CurrentPath, device.Kind, device.Identity, device.Capacity.BlockBytes, device.ReadState, device.ReadOnly, device.Protected, device.Owner, device.Filesystem, device.PartitionTable, device.Mounts, device.Consumers, details, s.UsageRevision})
	sum := sha256.Sum256(raw)
	check.Fingerprint = hex.EncodeToString(sum[:])
	check.LockKeys = []string{device.ID}
	check.Resources = []inventory.Resource{device}
	return check, nil
}
