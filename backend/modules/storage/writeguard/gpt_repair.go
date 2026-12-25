package writeguard

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
)

// GPTRepair grants one metadata-only task. The domain repair module validates
// the raw tables and exact write set; this policy preserves the live resource
// and usage facts without treating mounted system partitions as erase targets.
type GPTRepair struct {
	DiskID        string `json:"diskId"`
	BeforeDigest  string `json:"beforeDigest"`
	EntriesDigest string `json:"entriesDigest"`
}

func evaluateGPTRepair(s inventory.Snapshot, req Request) (Check, error) {
	check := Check{LockKeys: []string{}, Resources: []inventory.Resource{}}
	proof := req.GPTRepair
	if proof == nil || proof.DiskID == "" || len(proof.BeforeDigest) != 64 || len(proof.EntriesDigest) != 64 || len(req.Targets) != 1 || req.Targets[0].ID != proof.DiskID || req.Targets[0].Mode != "gpt-metadata" || len(req.Capabilities) != 1 || req.Capabilities[0] != "partition" || req.MBRRebuild != nil || req.WholeDeviceReplacement != nil || req.FilesystemReplacement != nil || req.RootSandboxClaim != nil || len(req.MountBindings) != 0 {
		return check, deny("GPT_REPAIR_SCOPE_INVALID", proofID(proof), "仅允许已核实磁盘的 GPT 元数据修复")
	}
	for _, source := range []string{"blocks", "mounts", "swap", "applications"} {
		fresh := false
		for _, item := range s.Sources {
			if item.ID == source && item.ReadState == inventory.Fresh {
				fresh = true
				break
			}
		}
		if !fresh {
			return check, deny("SOURCE_UNKNOWN", source, "依赖来源未成功读取："+source)
		}
	}
	if !s.Has("partition") {
		return check, deny("CAPABILITY_UNAVAILABLE", proof.DiskID, "分区能力尚未就绪")
	}
	disk, ok := s.Resource(proof.DiskID)
	if !ok || disk.Kind != "disk" || disk.PartitionTable != "gpt" || disk.ReadState != inventory.Fresh || !disk.Identity.Reliable || disk.Identity.Key == "" {
		return check, deny("GPT_REPAIR_DISK_INVALID", proof.DiskID, "硬盘身份或分区表状态尚未核实")
	}
	if disk.ReadOnly || disk.Details["holdersState"] != "fresh" || disk.Details["maintenanceBusy"] != "" || disk.Details["recoveryFreezeState"] != "" || disk.Owner == "foreign" || disk.Owner == "incus" {
		return check, deny("GPT_REPAIR_DISK_BUSY", proof.DiskID, "硬盘只读、受管或使用状态尚未核实")
	}
	for _, c := range disk.Consumers {
		if strings.HasPrefix(c.ID, "holder:") {
			return check, deny("GPT_REPAIR_DISK_BUSY", proof.DiskID, "硬盘仍被映射使用")
		}
	}
	type fact struct {
		ID, Revision, Path, Kind string
		Identity                 inventory.Identity
		Mounts                   []string
		Consumers                []inventory.Consumer
		Protected, ReadOnly      bool
		Details                  map[string]string
	}
	facts := []fact{}
	for _, r := range s.Resources {
		belongs := r.ID == disk.ID
		for _, parent := range r.Parents {
			if parent == disk.ID {
				belongs = true
			}
		}
		if !belongs {
			continue
		}
		if r.ReadState != inventory.Fresh || r.Details["maintenanceBusy"] != "" || r.Details["recoveryFreezeState"] != "" {
			return check, deny("GPT_REPAIR_SOURCE_UNKNOWN", r.ID, "硬盘或子资源状态未核实")
		}
		if r.Kind == "partition" && (r.Details["kernelRangeState"] != "fresh" || !r.Identity.Reliable) {
			return check, deny("GPT_REPAIR_KERNEL_UNKNOWN", r.ID, "内核分区位置或身份未核实")
		}
		facts = append(facts, fact{r.ID, r.Revision, r.CurrentPath, r.Kind, r.Identity, r.Mounts, r.Consumers, r.Protected, r.ReadOnly, r.Details})
	}
	sort.Slice(facts, func(i, j int) bool { return facts[i].ID < facts[j].ID })
	raw, _ := json.Marshal([]any{req, disk.Capacity.BlockBytes, s.UsageRevision, facts})
	sum := sha256.Sum256(raw)
	check.Fingerprint = hex.EncodeToString(sum[:])
	check.LockKeys = []string{disk.ID}
	check.Resources = []inventory.Resource{disk}
	return check, nil
}

func proofID(proof *GPTRepair) string {
	if proof == nil {
		return ""
	}
	return proof.DiskID
}
