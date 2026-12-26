// Package writeguard is the single write eligibility boundary. Display flags
// are not authority; every apply obtains a new snapshot and runs this policy.
package writeguard

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
)

type Target struct {
	ID   string `json:"id"`
	Mode string `json:"mode"` // erase, mount, unmount, maintain, use, array
}
type Request struct {
	FilesystemReplacement  *FilesystemReplacement       `json:"filesystemReplacement,omitempty"`
	WholeDeviceReplacement *WholeDeviceReplacement      `json:"wholeDeviceReplacement,omitempty"`
	MBRRebuild             *MBRRebuild                  `json:"mbrRebuild,omitempty"`
	GPTRepair              *GPTRepair                   `json:"gptRepair,omitempty"`
	UnknownInitialize      *UnknownInitialize           `json:"unknownInitialize,omitempty"`
	RootSandboxClaim       *RootSandboxClaim            `json:"rootSandboxClaim,omitempty"`
	MountBindings          map[string]FilesystemBinding `json:"mountBindings,omitempty"`
	Action                 string                       `json:"action"`
	Targets                []Target                     `json:"targets"`
	Capabilities           []string                     `json:"capabilities"`
	Parameters             json.RawMessage              `json:"parameters"`
}

// A root owner's signed resume may retain its own pending reservation. This
// never grants permission to a running/protected root or to another consumer.
type RootSandboxClaim struct {
	VolumeID string `json:"volumeId"`
	TaskID   string `json:"taskId"`
}
type Check struct {
	Fingerprint string               `json:"fingerprint"`
	LockKeys    []string             `json:"lockKeys"`
	Resources   []inventory.Resource `json:"resources"`
}
type Denial struct{ Code, ResourceID, Message string }

func (d *Denial) Error() string           { return d.Code + ": " + d.Message }
func deny(code, id, message string) error { return &Denial{code, id, message} }

func Evaluate(s inventory.Snapshot, req Request, allowed bool) (Check, error) {
	result := Check{LockKeys: []string{}, Resources: []inventory.Resource{}}
	if !allowed {
		return result, deny("PERMISSION_DENIED", "", "当前会话无存储操作权限")
	}
	if req.Action == "gpt-metadata-repair" {
		return evaluateGPTRepair(s, req)
	}
	if req.Action == "unknown-initialize-gpt" {
		return evaluateUnknownInitialize(s, req)
	}
	if req.UnknownInitialize != nil {
		return result, deny("UNKNOWN_INITIALIZE_SCOPE_INVALID", "", "设备初始化证明不能用于其他操作")
	}
	if req.GPTRepair != nil {
		return result, deny("GPT_REPAIR_SCOPE_INVALID", "", "分区表修复证明不能用于其他操作")
	}
	if s.RootSandboxTask != "" {
		switch req.Action {
		case "nas/sandbox", "nas/sandbox/commit", "nas/sandbox/reset", "nas/sandbox/exit":
			return result, deny("SANDBOX_OWNED", "", "已有系统沙箱关联，请从系统沙箱模块继续或维护；旧入口不能改用另一来源")
		}
	}
	rootScope, scopeErr := rootResumeScope(s, req)
	if scopeErr != nil {
		return result, scopeErr
	}
	metadataOnly := req.Action == "guide/global-folders"
	if req.Action == "quickstart/set" || req.Action == "quickstart/delete" {
		var params map[string]string
		_ = json.Unmarshal(req.Parameters, &params)
		metadataOnly = IsStorageConfigKey(params["configKey"])
	}
	if req.Action == "" || (!metadataOnly && len(req.Targets) == 0) || len(req.Targets) > 32 {
		return result, deny("INVALID_PLAN", "", "操作及目标必须明确")
	}
	if metadataOnly {
		if len(req.Targets) != 0 {
			return result, deny("INVALID_PLAN", "", "目录配置更新不能附带设备操作")
		}
		raw, err := json.Marshal(req)
		if err != nil {
			return result, err
		}
		sum := sha256.Sum256(raw)
		result.Fingerprint = hex.EncodeToString(sum[:])
		result.LockKeys = []string{"host:storage-path-config"}
		return result, nil
	}

	for _, id := range []string{"blocks", "mounts", "swap", "applications"} {
		fresh := false
		for _, source := range s.Sources {
			if source.ID == id && source.ReadState == inventory.Fresh {
				fresh = true
			}
		}
		if !fresh {
			return result, deny("SOURCE_UNKNOWN", id, "依赖来源未成功读取："+id)
		}
	}
	for _, feature := range req.Capabilities {
		if !s.Has(feature) {
			message := "所需能力尚未就绪：" + feature
			for _, capability := range s.Capabilities {
				if capability.Feature == feature && capability.Message != "" {
					message = capability.Message
				}
			}
			return result, deny("CAPABILITY_UNAVAILABLE", feature, message)
		}
	}
	if req.Action == "nas/disk/partition/mount" {
		var params map[string]string
		if json.Unmarshal(req.Parameters, &params) != nil {
			return result, deny("INVALID_PLAN", "", "挂载确认内容无效")
		}
		if err := ValidateMountDestination(s, params["sourcePath"], params["mountPoint"]); err != nil {
			return result, err
		}
	}
	for _, target := range req.Targets {
		if target.Mode == "pool-allocate" || target.Mode == "pool-delete" || target.Mode == "volume-grow" || target.Mode == "volume-delete" || target.Mode == "volume-initialize" || req.Action == "system-lvm" && (target.Mode == "mount" || target.Mode == "unmount") {
			if req.Action != "system-lvm" {
				return result, deny("INVALID_MODE", target.ID, "系统卷操作仅供归属模块使用")
			}
			for _, source := range []string{"lvm", "system-ownership"} {
				found := false
				for _, fact := range s.Sources {
					if fact.ID == source && fact.ReadState == inventory.Fresh {
						found = true
					}
				}
				if !found {
					return result, deny("SOURCE_UNKNOWN", source, "系统卷事实或所有权未成功读取")
				}
			}
		}
		if target.Mode == "system-runtime" && req.Action != "nas/sandbox/commit" && req.Action != "nas/sandbox/reset" && req.Action != "nas/sandbox/exit" {
			return result, deny("INVALID_MODE", target.ID, "仅沙箱归属模块可以执行此系统维护")
		}
	}

	filesystemScope, err := filesystemBindingScope(s, req)
	if err != nil {
		return result, err
	}
	rebuildScope, err := mbrRebuildScope(s, req)
	if err != nil {
		return result, err
	}
	replacement, err := filesystemReplacementScope(s, req)
	if err != nil {
		return result, err
	}
	if _, err = wholeDeviceReplacementScope(s, req); err != nil {
		return result, err
	}
	byID := map[string]inventory.Resource{}
	children := map[string][]string{}
	for _, r := range s.Resources {
		if _, exists := byID[r.ID]; exists {
			return result, deny("DUPLICATE_RESOURCE", r.ID, "资源身份重复")
		}
		byID[r.ID] = r
		for _, parent := range r.Parents {
			children[parent] = append(children[parent], r.ID)
		}
	}
	keys := map[string]bool{}
	facts := []any{req.Action, req.Targets, req.Capabilities, req.Parameters}
	if req.MBRRebuild != nil {
		facts = append(facts, req.MBRRebuild)
	}
	if req.FilesystemReplacement != nil {
		facts = append(facts, req.FilesystemReplacement)
	}
	if req.WholeDeviceReplacement != nil {
		facts = append(facts, req.WholeDeviceReplacement)
	}
	seen := map[string]bool{}
	visiting := map[string]bool{}
	var activeFilesystemScope map[string]bool
	poolRemovalStale := false
	var ancestors func(string) error
	ancestors = func(id string) error {
		if visiting[id] {
			return deny("INVALID_TOPOLOGY", id, "资源来源存在循环")
		}
		visiting[id] = true
		defer delete(visiting, id)
		r, ok := byID[id]
		if r.Details["recoveryFreezeState"] != "" && req.Action != "recovery-inspect" {
			return deny("RECOVERY_FREEZE_UNCONFIRMED", id, "所选范围冻结或解冻结果未确认，请先核对所属模块原任务")
		}
		if r.Details["maintenanceBusy"] != "" && !(req.Action == "smart/config" && r.Details["maintenanceBusy"] == "unknown") {
			return deny("MAINTENANCE_BUSY", id, "同物理来源维护中或结果待核实，请先查看维护记录")
		}
		if !ok {
			return deny("SOURCE_MISSING", id, "来源已丢失")
		}
		if (!r.Identity.Reliable || r.Identity.Key == "") && !activeFilesystemScope[id] {
			return deny("IDENTITY_UNRELIABLE", id, "不能确认稳定身份")
		}
		if keys[id] {
			return nil
		}
		if req.Action == "nas/sandbox" && r.Protected {
			return deny("SYSTEM_PROTECTED", id, "系统硬盘不能用于沙箱格式化")
		}
		if r.ReadState != inventory.Fresh && !(poolRemovalStale && r.ReadState == inventory.Stale && r.Owner == "system" && (r.Kind == "partition" || r.Kind == "disk" || r.Kind == "vg")) {
			return deny("STALE_SOURCE", id, "来源记录已过期")
		}
		keys[id] = true
		facts = append(facts, struct {
			ID, Revision, Path string
			Identity           inventory.Identity
		}{id, r.Revision, r.CurrentPath, r.Identity})
		for _, parent := range r.Parents {
			if err := ancestors(parent); err != nil {
				return err
			}
		}
		return nil
	}
	for _, target := range req.Targets {
		if seen[target.ID] {
			return result, deny("DUPLICATE_TARGET", target.ID, "重复选择同一资源")
		}
		seen[target.ID] = true
		r, ok := byID[target.ID]
		if !ok {
			return result, deny("RESOURCE_MISSING", target.ID, "目标已丢失")
		}
		poolRemovalStale = req.Action == "system-lvm" && target.Mode == "pool-delete" && (r.Kind == "vg" || r.Kind == "partition" || r.Kind == "disk")
		if target.Mode == "pool-allocate" || target.Mode == "pool-delete" || target.Mode == "volume-grow" || target.Mode == "volume-delete" || target.Mode == "volume-initialize" || req.Action == "system-lvm" && (target.Mode == "mount" || target.Mode == "unmount") {
			validKind := (target.Mode == "pool-allocate" || target.Mode == "pool-delete") && r.Kind == "thin-pool" || poolRemovalStale && r.Kind == "vg" && r.Details["pvCount"] == "1" || poolRemovalStale && (r.Kind == "partition" || r.Kind == "disk") && r.Details["vgUUID"] == "" || target.Mode != "pool-allocate" && target.Mode != "pool-delete" && r.Kind == "lv" && r.Details["segtype"] == "thin"
			if !validKind || (r.Owner != "system" && !(poolRemovalStale && r.Owner == "unknown")) || !poolRemovalStale && r.Details["systemOwnershipState"] != "verified" {
				return result, deny("SYSTEM_OWNERSHIP_REQUIRED", r.ID, "必须核实系统专属池/卷、UUID与来源登记")
			}
		}
		// Allocation changes this verified thin pool's metadata, not its existing
		// child volumes. A root child propagates protection upwards; it must stay
		// protected while an unrelated new volume is allocated beside it.
		allocation := req.Action == "system-lvm" && (target.Mode == "pool-allocate" || target.Mode == "pool-delete") && r.Kind == "thin-pool" && r.Owner == "system" && r.Details["systemOwnershipState"] == "verified" && r.Filesystem == "" && len(r.Mounts) == 0
		if r.Protected && !allocation && target.Mode != "maintain" && target.Mode != "system-runtime" {
			return result, deny("SYSTEM_PROTECTED", r.ID, "系统使用中的范围受保护")
		}
		activeFilesystemScope = filesystemScope[target.ID]
		if err := ancestors(r.ID); err != nil {
			return result, err
		}
		if target.Mode != "maintain" && target.Mode != "system-runtime" {
			visited := map[string]bool{}
			var checkParents func(string) error
			checkParents = func(id string) error {
				if visited[id] {
					return nil
				}
				visited[id] = true
				parent := byID[id]
				// A child partition never bypasses the assembled array's live
				// health check. RAID members are checked by the RAID module only.
				if parent.Kind == "md" && (target.Mode == "erase" || target.Mode == "pool-allocate") {
					if issue := inventory.MDLayoutIssue(parent); issue != "" {
						return deny(issue, id, "阵列状态未就绪，请先在磁盘阵列中核对")
					}
				}
				if parent.Details["rootSandboxClaim"] != "" && !rootScope[id] {
					return deny("SANDBOX_OWNED", id, "来源已由系统沙箱预留或使用，请从沙箱模块处理")
				}
				if parent.ReadOnly {
					return deny("READ_ONLY", id, "来源为只读")
				}
				if parent.Owner == "incus" {
					return deny("OWNER_INCUS", id, "来源由LightHost/Incus管理")
				}
				if parent.Owner == "system" && (target.Mode == "erase" || target.Mode == "array") && (parent.Kind == "vg" || parent.Kind == "lv" || parent.Kind == "thin-pool" || parent.Details["pvUUID"] != "") {
					return deny("OWNER_SYSTEM", id, "系统应用存储只能通过所属卷操作修改")
				}
				for _, ancestor := range parent.Parents {
					if err := checkParents(ancestor); err != nil {
						return err
					}
				}
				return nil
			}
			if err := checkParents(r.ID); err != nil {
				return result, err
			}
		}

		switch target.Mode {
		case "erase", "mount", "unmount", "maintain", "use", "array", "system-runtime", "pool-allocate", "pool-delete", "volume-grow", "volume-delete", "volume-initialize":
		default:
			return result, deny("INVALID_MODE", r.ID, "不支持的操作范围")
		}
		affected := map[string]bool{}
		var descend func(string)
		descend = func(id string) {
			if affected[id] {
				return
			}
			affected[id] = true
			if allocation {
				return
			}
			for _, child := range children[id] {
				descend(child)
			}
		}
		descend(r.ID)
		ids := []string{}
		for id := range affected {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for _, id := range ids {
			a := byID[id]
			if a.Details["recoveryFreezeState"] != "" && req.Action != "recovery-inspect" {
				return result, deny("RECOVERY_FREEZE_UNCONFIRMED", id, "所选范围冻结或解冻结果未确认，请先核对所属模块原任务")
			}

			if a.Kind == "md" && target.Mode != "maintain" && target.Mode != "system-runtime" {
				if a.Details["mdActivityState"] != "fresh" {
					return result, deny("MD_ACTIVITY_UNKNOWN", id, "阵列内核活动尚未核实")
				}
				if action := a.Details["mdSyncAction"]; action != "idle" && action != "frozen" {
					return result, deny("MD_BUSY", id, "阵列正在进行 "+action+"，请等待结束")
				}
			}
			if a.ReadState != inventory.Fresh && !(poolRemovalStale && a.ReadState == inventory.Stale && a.Owner == "system" && a.Kind == "vg") {
				return result, deny("STALE_SOURCE", id, "已知记录已过期，暂停修改")
			}
			if a.Details["rootSandboxClaim"] != "" && target.Mode != "maintain" && !rootScope[id] {
				return result, deny("SANDBOX_OWNED", id, "此卷已由系统沙箱预留或使用，请从沙箱模块处理；普通卷操作不能解除启动引用")
			}
			if a.Protected && !allocation && target.Mode != "maintain" && target.Mode != "system-runtime" {
				return result, deny("SYSTEM_PROTECTED", id, "系统、启动、overlay或swap来源受保护")
			}
			if a.ReadOnly && target.Mode != "maintain" && target.Mode != "system-runtime" {
				return result, deny("READ_ONLY", id, "目标为只读")
			}
			if a.Details["holdersState"] == "unknown" {
				return result, deny("HOLDERS_UNKNOWN", id, "块设备使用情况未知")
			}
			if a.Owner == "incus" && target.Mode != "maintain" && target.Mode != "system-runtime" {
				return result, deny("OWNER_INCUS", id, "由LightHost/Incus管理，请从归属模块操作")
			}
			managed := a.Kind == "vg" || a.Kind == "lv" || a.Kind == "thin-pool" || a.Details["pvUUID"] != ""
			if managed && a.Owner == "system" && (target.Mode == "erase" || target.Mode == "array") {
				return result, deny("OWNER_SYSTEM", id, "系统应用存储只能通过所属卷操作修改，不能从通用格式化或RAID入口清空")
			}
			if managed && target.Mode != "maintain" && target.Mode != "system-runtime" && (a.Owner == "unknown" || a.Owner == "foreign") && !(poolRemovalStale && id == r.ID && a.Owner == "unknown") {
				return result, deny("OWNER_UNKNOWN", id, "未获准修改此外来结构")
			}
			if target.Mode == "erase" && a.Filesystem != "" && a.Filesystem != "ext4" && a.Filesystem != "btrfs" && !((req.Action == "ordinary-editor-layout" || req.Action == "ordinary-editor-ready") && slices.Contains(req.Capabilities, "editor-data-erase") && (a.Filesystem == "exfat" || a.Filesystem == "ntfs")) && a.Kind != "filesystem" && !rebuildScope[id] && replacement != id {
				return result, deny("FOREIGN_SIGNATURE", id, "存在未获准清空的结构："+a.Filesystem)
			}
			for _, consumer := range a.Consumers {
				if strings.HasPrefix(consumer.ID, "fstab-label:") && target.Mode != "maintain" && target.Mode != "system-runtime" {
					return result, deny("FSTAB_LABEL_REFERENCE", id, consumer.Purpose)
				}
				if strings.HasPrefix(consumer.ID, "app:") && target.Mode != "maintain" && target.Mode != "system-runtime" && target.Mode != "use" && target.Mode != "pool-allocate" && target.Mode != "volume-grow" && !(target.Mode == "mount" && (req.Action == "ordinary-ext4" || req.Action == "ordinary-filesystem" || req.Action == "system-lvm")) {
					return result, deny("APPLICATION_BUSY", id, consumer.Purpose)
				}
				if strings.HasPrefix(consumer.ID, "holder:") && target.Mode != "maintain" && target.Mode != "system-runtime" && target.Mode != "array" && target.Mode != "pool-allocate" && target.Mode != "volume-grow" {
					return result, deny("BLOCK_BUSY", id, consumer.Purpose)
				}
			}
			if a.Kind == "filesystem" && a.Filesystem == "ext4" && a.Identity.UUID == "" && target.Mode != "maintain" && target.Mode != "system-runtime" {
				return result, deny("FILESYSTEM_IDENTITY_UNKNOWN", id, "现有EXT4的UUID未核实，无法核对应用与开机引用")
			}
			if (target.Mode == "erase" || target.Mode == "volume-delete" || target.Mode == "volume-initialize") && len(a.Mounts) > 0 {
				return result, deny("MOUNTED", id, "目标或子资源仍挂载")
			}
			if target.Mode == "mount" && id != r.ID && a.Kind != "filesystem" && len(a.Mounts) > 0 {
				return result, deny("CHILD_MOUNTED", id, "子资源已挂载")
			}
			facts = append(facts, struct {
				ID, Revision string
				Mounts       []string
				Consumers    []inventory.Consumer
			}{id, a.Revision, a.Mounts, a.Consumers})
		}
		result.Resources = append(result.Resources, r)
	}
	for key := range keys {
		result.LockKeys = append(result.LockKeys, key)
	}
	sort.Strings(result.LockKeys)
	// Live usage/temperature/time are deliberately absent from this commitment.
	caps := []string{}
	for _, feature := range req.Capabilities {
		for _, cap := range s.Capabilities {
			if cap.Feature == feature {
				caps = append(caps, cap.Feature+":"+cap.State+":"+cap.ReasonCode)
			}
		}
	}
	sort.Strings(caps)
	facts = append(facts, caps)
	raw, err := json.Marshal(facts)
	if err != nil {
		return result, fmt.Errorf("encode plan: %w", err)
	}
	sum := sha256.Sum256(raw)
	result.Fingerprint = hex.EncodeToString(sum[:])
	return result, nil
}

func IsStorageConfigKey(key string) bool {
	switch key {
	case "main_dir", "conf_dir", "pub_dir", "dl_dir", "tmp_dir":
		return true
	}
	return false
}
