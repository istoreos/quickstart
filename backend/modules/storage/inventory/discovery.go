package inventory

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
)

func unescape(s string) string {
	return strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, `\`).Replace(s)
}

type mount struct{ device, target, source, fs, options, root string }

func parseMounts(raw []byte) []mount {
	result := []mount{}
	for _, line := range strings.Split(string(raw), "\n") {
		fields := strings.Fields(line)
		split := -1
		for i, v := range fields {
			if v == "-" {
				split = i
				break
			}
		}
		if split < 6 || len(fields) < split+4 {
			continue
		}
		result = append(result, mount{fields[2], unescape(fields[4]), unescape(fields[split+2]), fields[split+1], fields[5] + "," + fields[split+3], unescape(fields[3])})
	}
	return result
}
func (c *Collector) mounts(s *Snapshot, deviceNames map[string]string) {
	raw, err := c.host.ReadFile("/proc/self/mountinfo")
	c.source(s, "mounts", err)
	if err != nil {
		for i := range s.Resources {
			s.Resources[i].Details = ensure(s.Resources[i].Details)
			s.Resources[i].Details["mountState"] = "unknown"
		}
		return
	}
	mounts := parseMounts(raw)
	protected := map[string]bool{}
	for _, m := range mounts {
		if m.target == "/" || m.target == "/rom" || m.target == "/overlay" || m.target == "/boot" {
			protected[m.device] = true
		}
		// Only the host root overlay defines system storage. Container overlay
		// layers are application consumers and must not turn their data disk
		// into the host root disk when a container starts.
		if m.fs == "overlay" && m.target == "/" {
			for _, option := range strings.Split(m.options, ",") {
				if !strings.HasPrefix(option, "upperdir=") && !strings.HasPrefix(option, "workdir=") && !strings.HasPrefix(option, "lowerdir=") {
					continue
				}
				for _, dir := range strings.Split(strings.SplitN(option, "=", 2)[1], ":") {
					best := mount{}
					for _, candidate := range mounts {
						if (dir == candidate.target || strings.HasPrefix(dir, strings.TrimRight(candidate.target, "/")+"/")) && len(candidate.target) > len(best.target) {
							best = candidate
						}
					}
					if best.device != "" {
						protected[best.device] = true
					}
				}
			}
		}
	}
	swaps, e := c.host.ReadFile("/proc/swaps")
	c.source(s, "swap", e)
	for _, line := range strings.Split(string(swaps), "\n")[1:] {
		fields := strings.Fields(line)
		if len(fields) > 0 {
			p := unescape(fields[0])
			if id := deviceNames[p]; id != "" {
				for _, r := range s.Resources {
					if r.ID == id {
						protected[r.Details["majorMinor"]] = true
					}
				}
			} else {
				best := mount{}
				for _, m := range mounts {
					if strings.HasPrefix(p, strings.TrimRight(m.target, "/")+"/") && len(m.target) > len(best.target) {
						best = m
					}
				}
				if best.device != "" {
					protected[best.device] = true
				}
			}
		}
	}
	for i := range s.Resources {
		r := &s.Resources[i]
		r.Details = ensure(r.Details)
		r.Details["mountState"] = "fresh"
		r.Details["mountRecords"] = MountRecords(raw, r.Details["majorMinor"])
		readOnlyMounts := []string{}
		hasWritableMount := false
		for _, m := range mounts {
			matches := r.Details["majorMinor"] == m.device
			// mountinfo's source is descriptive text. In particular a historic
			// /proc/self/fd/N belongs to the mounting process and must never be
			// resolved in this reader's current descriptor table. Real block
			// major:minor is authoritative; only pseudo-device filesystems need
			// a verified /dev path fallback (for example multi-device Btrfs).
			if !matches && strings.HasPrefix(m.device, "0:") && strings.HasPrefix(m.source, "/dev/") {
				matches = r.CurrentPath == c.host.Resolve(m.source)
			}
			if !matches {
				continue
			}
			r.Mounts = unique(append(r.Mounts, m.target))
			r.Consumers = append(r.Consumers, Consumer{ID: "mount:" + m.target, Purpose: "挂载于 " + m.target})
			if strings.Contains(","+m.options+",", ",ro,") {
				readOnlyMounts = append(readOnlyMounts, m.target)
			} else if strings.Contains(","+m.options+",", ",rw,") {
				hasWritableMount = true
			}
			if protected[m.device] {
				r.Protected = true
				r.Owner = "system"
			}

		}
		// A read-only bind of one directory does not make every other view of
		// its backing filesystem read-only. Device RO still comes from lsblk;
		// each application additionally probes the exact directory mount FD.
		if len(readOnlyMounts) > 0 {
			raw, _ := json.Marshal(readOnlyMounts)
			r.Details["readOnlyMounts"] = string(raw)
			if !hasWritableMount {
				r.ReadOnly = true
			}
		}
		if protected[r.Details["majorMinor"]] {
			r.Protected = true
			r.Owner = "system"
		}
	}
	// System protection is propagated to block parents, never inferred from a
	// name such as sda. Both ordinary and external overlay backing devices count.
	for changed := true; changed; {
		changed = false
		for _, r := range s.Resources {
			if !r.Protected {
				continue
			}
			for _, id := range r.Parents {
				for i := range s.Resources {
					if s.Resources[i].ID == id && !s.Resources[i].Protected {
						s.Resources[i].Protected = true
						s.Resources[i].Owner = "system"
						changed = true
					}
				}
			}
		}
	}
}
func ensure(m map[string]string) map[string]string {
	if m == nil {
		return map[string]string{}
	}
	return m
}

func (c *Collector) partitionRanges(ctx context.Context, s *Snapshot) {
	if !c.host.LookPath("parted") {
		c.source(s, "partition-ranges", fmt.Errorf("缺少 parted，范围未知"))
		return
	}
	// Iterate a copy: discovered ranges append to the snapshot.
	disks := append([]Resource{}, s.Resources...)
	for _, disk := range disks {
		// An assembled MD device is a partitionable block device. Its member
		// disks are parents, not the place where data partitions are planned.
		if (disk.Kind != "disk" && disk.Kind != "md") || disk.PartitionTable == "" {
			continue
		}
		raw, err := c.host.Output(ctx, "parted", "--script", "--machine", disk.CurrentPath, "unit", "s", "print", "free")
		if err != nil {
			c.source(s, "ranges:"+disk.ID, err)
			continue
		}
		lines := strings.Split(string(raw), "\n")
		sector := ""
		for _, line := range lines {
			if strings.HasPrefix(line, disk.CurrentPath+":") {
				f := strings.Split(line, ":")
				if len(f) > 5 {
					sector = f[3]
				}
			}
		}
		if n, e := strconv.ParseUint(sector, 10, 64); e != nil || n == 0 {
			c.source(s, "ranges:"+disk.ID, fmt.Errorf("invalid logical sector size"))
			continue
		}
		for _, line := range lines {
			fields := strings.Split(strings.TrimSuffix(strings.TrimSpace(line), ";"), ":")
			if len(fields) < 5 {
				continue
			}
			start, end, length := strings.TrimSuffix(fields[1], "s"), strings.TrimSuffix(fields[2], "s"), strings.TrimSuffix(fields[3], "s")
			a, e1 := strconv.ParseUint(start, 10, 64)
			b, e2 := strconv.ParseUint(end, 10, 64)
			n, e3 := strconv.ParseUint(length, 10, 64)
			if e1 != nil || e2 != nil || e3 != nil || b < a || b-a+1 != n {
				continue
			}
			extent := &Extent{start, length, sector}
			if fields[4] == "free" {
				r := blankResource("range:"+digest([]any{disk.Identity.Key, start, length}), "unallocated-range", "未分配空间", s.SampledAt)
				r.CurrentPath = disk.CurrentPath
				r.Parents = []string{disk.ID}
				r.Identity = disk.Identity
				r.Owner = "system"
				r.Extent = extent
				logical, _ := strconv.ParseUint(sector, 10, 64)
				if n > ^uint64(0)/logical {
					continue
				}
				bytes := strconv.FormatUint(n*logical, 10)
				r.Capacity.BlockBytes = &bytes
				r.Capacity.Source = "parted"
				r.ReadOnly = disk.ReadOnly
				s.Resources = append(s.Resources, r)
			} else {
				for i := range s.Resources {
					r := &s.Resources[i]
					suffix := strings.TrimPrefix(strings.TrimPrefix(r.CurrentPath, disk.CurrentPath), "p")
					if r.Kind == "partition" && len(r.Parents) == 1 && r.Parents[0] == disk.ID && suffix == fields[0] {
						r.Extent = extent
						r.Details = ensure(r.Details)
						r.Details["partitionNumber"] = fields[0]
					}
				}
			}
		}
		c.source(s, "ranges:"+disk.ID, nil)
	}
}

func (c *Collector) capabilities(ctx context.Context, at string) []Capability {
	result := []Capability{}
	add := func(feature string, ready bool, code, message, next string) {
		state := "missing"
		if ready {
			state = "ready"
			code = ""
			message = "已检测到所需工具或运行能力"
			next = ""
		}
		result = append(result, Capability{feature, state, code, message, next, at})
	}
	for _, spec := range []struct{ feature, tool string }{{"partition", "parted"}, {"ext4", "mkfs.ext4"}, {"ext4grow", "resize2fs"}, {"mount", "mount"}, {"persistent-mount", "uci"}, {"lvm", "lvm"}, {"raid", "mdadm"}, {"smart", "smartctl"}, {"smart-monitor", "smartd"}, {"sandbox", "/usr/sbin/sandbox"}, {"lighthost", "incus"}} {
		add(spec.feature, c.host.LookPath(spec.tool), "TOOL_MISSING", "未检测到 "+spec.tool, "核对固件兼容组件后重新检测")
	}
	result = append(result, c.lvmFileLock(ctx, at))
	fsRaw, fsErr := c.host.ReadFile("/proc/filesystems")
	ext4Kernel := false
	for _, field := range strings.Fields(string(fsRaw)) {
		if field == "ext4" {
			ext4Kernel = true
		}
	}
	kernel := Capability{Feature: "ext4-mount", State: "unknown", ReasonCode: "KERNEL_NOT_CONFIRMED", Message: "尚未核实EXT4内核挂载能力；不自动加载组件", SampledAt: at}
	if fsErr != nil {
		kernel.State = "error"
		kernel.ReasonCode = "PROBE_FAILED"
		kernel.Message = "EXT4内核能力读取失败"
	} else if ext4Kernel {
		kernel.State = "ready"
		kernel.ReasonCode = ""
		kernel.Message = "内核已报告EXT4文件系统"
	}
	result = append(result, kernel)
	for _, spec := range []struct{ filesystem, tool, kernel string }{{"btrfs", "mkfs.btrfs", "btrfs"}, {"ntfs", "mkntfs", "ntfs3"}, {"exfat", "mkfs.exfat", "exfat"}, {"vfat", "mkfs.vfat", "vfat"}} {
		add("format:"+spec.filesystem, c.host.LookPath(spec.tool), "TOOL_MISSING", "未检测到 "+spec.tool, "从高级设置安装兼容格式化组件")
		ready := false
		if fsErr == nil {
			for _, field := range strings.Fields(string(fsRaw)) {
				if field == spec.kernel {
					ready = true
				}
			}
		}
		add("mount:"+spec.filesystem, ready, "KERNEL_NOT_CONFIRMED", "内核尚未报告 "+spec.kernel+" 挂载能力", "从高级设置核对文件系统组件")
	}
	add("editor-format:exfat", c.host.LookPath("mkfs.exfat"), "TOOL_MISSING", "缺少 mkfs.exfat，无法创建 exFAT 文件系统", "安装兼容的 exFAT 格式化组件后重新检测")
	add("editor-format:ntfs", c.host.LookPath("mkntfs") && c.host.LookPath("ntfslabel"), "TOOL_MISSING", "缺少 mkntfs 或 ntfslabel，无法创建并固定 NTFS 文件系统 UUID", "安装兼容的 NTFS 格式化与卷标组件后重新检测")
	add("editor-data-erase", true, "", "", "")
	online := Capability{Feature: "ext4-online-grow", State: "unknown", ReasonCode: "KERNEL_NOT_CONFIRMED", Message: "尚未核实EXT4在线扩容内核能力；离线扩容另查资格", SampledAt: at}
	resizeFeature, resizeErr := c.host.ReadFile("/sys/fs/ext4/features/meta_bg_resize")
	if !c.host.LookPath("resize2fs") {
		online.State, online.ReasonCode, online.Message = "missing", "TOOL_MISSING", "缺少EXT4扩容工具resize2fs"
	} else if resizeErr != nil && !os.IsNotExist(resizeErr) {
		online.State, online.ReasonCode, online.Message = "error", "PROBE_FAILED", "EXT4在线扩容内核能力读取失败"
	} else if ext4Kernel && resizeErr == nil && strings.TrimSpace(string(resizeFeature)) == "supported" {
		online.State, online.ReasonCode, online.Message = "ready", "", "内核已报告EXT4在线扩容能力；操作前仍核实文件系统和权限"
	}
	result = append(result, online)

	_, filesErr := c.host.ReadFile("/usr/lib/lua/luci/controller/linkease_file.lua")
	add("files-ui", filesErr == nil, "FILES_COMPONENT_MISSING", "尚未确认文件管理组件入口", "安装或启用易有云文件管理")
	_, sharingErr := c.host.ReadFile("/usr/share/luci/menu.d/luci-app-samba4.json")
	if sharingErr != nil {
		_, sharingErr = c.host.ReadFile("/usr/lib/lua/luci/controller/samba4.lua")
	}
	add("sharing-ui", sharingErr == nil, "SHARING_COMPONENT_MISSING", "尚未确认Samba共享设置入口", "从iStore安装Samba4共享组件")

	for i := range result {
		if result[i].Feature == "lighthost" && result[i].State == "ready" {
			result[i].State = "unknown"
			result[i].ReasonCode = "OWNER_NOT_READY"
			result[i].Message = "LightHost 接收与初始化尚需核实"
		}
	}
	data, err := c.host.Output(ctx, "dmsetup", "targets")
	thin := Capability{Feature: "thin", State: "error", ReasonCode: "PROBE_FAILED", Message: "无法读取 device-mapper thin target；检测失败不代表系统不支持", SampledAt: at}
	if err == nil {
		thin.State = "unknown"
		thin.ReasonCode = "KERNEL_NOT_CONFIRMED"
		thin.Message = "当前未加载 thin-pool，尚未核实可用模块；不能据此判断系统不支持"
		if strings.Contains(string(data), "thin-pool") {
			thin.State = "ready"
			thin.ReasonCode = ""
			thin.Message = "内核已报告 thin-pool target"
		}
	} else if !c.host.LookPath("dmsetup") {
		thin.State = "missing"
		thin.ReasonCode = "TOOL_MISSING"
	}
	result = append(result, thin)
	result = append(result, c.thinCheck(ctx, at))
	add("thin-size", c.host.LookPath("thin_metadata_size"), "THIN_ESTIMATOR_MISSING", "缺少thin元数据容量估算工具", "核对固件兼容的thin-provisioning-tools")
	add("thin-monitor", c.host.LookPath("dmeventd"), "THIN_MONITOR_MISSING", "未检测到thin-pool事件监控进程；不能承诺自动扩展", "核对目标固件的LVM监控组件")
	md, err := c.host.ReadFile("/proc/mdstat")
	for _, level := range []string{"linear", "raid0", "raid1", "raid5", "raid6", "raid10"} {
		cap := Capability{Feature: "raid:" + level, State: "unknown", ReasonCode: "KERNEL_UNKNOWN", Message: "尚未确认该 RAID 级别的内核能力", SampledAt: at}
		if err == nil && strings.Contains(string(md), "["+level+"]") {
			cap.State = "ready"
			cap.ReasonCode = ""
			cap.Message = "内核已加载该 RAID personality"
		}
		result = append(result, cap)
	}
	return result
}

func (c *Collector) report(ctx context.Context, tool, fields, key string) ([]map[string]any, error) {
	args := []string{"--readonly", "--reportformat", "json", "--units", "b", "--nosuffix", "-o", fields}
	if tool == "lvs" {
		args = append(args, "-a") // Pool data/metadata/spare must remain visible.
	}
	raw, err := c.host.Output(ctx, tool, args...)
	if err != nil {
		return nil, err
	}
	var envelope struct {
		Reports []map[string][]map[string]any `json:"report"`
	}
	if err = json.Unmarshal(raw, &envelope); err != nil {
		return nil, err
	}
	rows := []map[string]any{}
	valid := false
	for _, report := range envelope.Reports {
		if _, ok := report[key]; ok {
			valid = true
		}
		rows = append(rows, report[key]...)
	}
	if !valid {
		return nil, fmt.Errorf("%s report missing %s", tool, key)
	}
	return rows, nil
}
func lvmQuantity(v any) *string {
	str := strings.TrimSpace(text(v))
	parts := strings.Split(str, ".")
	if len(parts) > 1 && strings.Trim(parts[1], "0") != "" {
		return nil
	}
	return quantity(parts[0])
}
func percentage(v any) *float64 {
	f, err := strconv.ParseFloat(text(v), 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) || f < 0 || f > 100 {
		return nil
	}
	return &f
}

func lightHostDisabled(raw []byte) bool {
	for _, line := range strings.Split(string(raw), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 3 && fields[0] == "option" && fields[1] == "enabled" {
			return strings.Trim(fields[2], "'\"") == "0"
		}
	}
	return false
}

func (c *Collector) incus(ctx context.Context, s *Snapshot) (map[string]string, []appPath) {
	paths := []appPath{}
	ownerByVG := map[string]string{}
	incus, incusErr := c.host.Output(ctx, "incus", "storage", "list", "--format", "json")
	var pools []struct {
		Driver string            `json:"driver"`
		Config map[string]string `json:"config"`
	}
	if incusErr == nil {
		incusErr = json.Unmarshal(incus, &pools)
		if incusErr == nil && pools == nil {
			incusErr = fmt.Errorf("Incus pool list missing")
		}
	}
	if incusErr == nil {
		for _, p := range pools {
			if p.Driver == "dir" && strings.HasPrefix(p.Config["source"], "/") {
				c.consumePath(s, "incus", p.Config["source"])
				paths = append(paths, appPath{"incus", p.Config["source"]})
			}
			if p.Driver == "lvm" {
				name := p.Config["lvm.vg_name"]
				if name == "" {
					name = p.Config["source"]
				}
				if name != "" {
					ownerByVG[name] = "incus"
				}
			}
		}
	}
	_, installedErr := c.host.ReadFile("/etc/init.d/lighthost")
	config, configErr := c.host.ReadFile("/etc/config/lighthost")
	disabled := installedErr == nil && configErr == nil && lightHostDisabled(config)
	if incusErr != nil && installedErr == nil {
		if disabled {
			incusErr = fmt.Errorf("LightHost 尚未启用，Incus 存储来源未读取")
		} else {
			incusErr = fmt.Errorf("LightHost 已安装，但 Incus 服务尚未就绪")
		}
	}
	c.source(s, "incus", incusErr)
	for i := range s.Capabilities {
		cap := &s.Capabilities[i]
		if cap.Feature != "lighthost" {
			continue
		}
		if os.IsNotExist(installedErr) {
			cap.State = "missing"
			cap.ReasonCode = "OWNER_NOT_INSTALLED"
			cap.Message = "未安装 LightHost"
		} else if installedErr != nil {
			cap.State = "failed"
			cap.ReasonCode = "OWNER_INSTALL_CHECK_FAILED"
			cap.Message = "无法读取 LightHost 安装信息，请检查权限或重试"
		} else if disabled {
			cap.State = "disabled"
			cap.ReasonCode = "OWNER_DISABLED"
			cap.Message = "LightHost 尚未启用"
		} else {
			cap.State = "unknown"
			cap.ReasonCode = "OWNER_NOT_READY"
			cap.Message = "LightHost 初始化及存储接收尚需核实"
		}
		if incusErr != nil && installedErr == nil && !disabled {
			cap.Message = "LightHost 已安装，所有者服务尚未就绪"
		}
	}
	return ownerByVG, paths
}

func (c *Collector) lvm(ctx context.Context, s *Snapshot, ownerByVG map[string]string, systemRegistry ownership.Registry) {
	if !c.host.LookPath("lvm") {
		c.source(s, "lvm", fmt.Errorf("LVM tools unavailable; detected signatures remain protected"))
		return
	}
	pvs, pErr := c.report(ctx, "pvs", "pv_name,pv_uuid,vg_uuid", "pv")
	vgs, vErr := c.report(ctx, "vgs", "vg_name,vg_uuid,vg_size,vg_free,vg_extent_size,vg_tags,pv_count", "vg")
	lvs, lErr := c.report(ctx, "lvs", "lv_name,lv_uuid,lv_path,vg_uuid,lv_size,segtype,pool_lv,data_percent,metadata_percent,lv_attr,chunk_size,discards,seg_monitor,lv_metadata_size,lv_health_status,origin,lv_role,lv_tags", "lv")
	if pErr != nil || vErr != nil || lErr != nil {
		c.source(s, "lvm", fmt.Errorf("LVM report unavailable (pvs=%v vgs=%v lvs=%v)", pErr, vErr, lErr))
		return
	}
	// Registered system VGs require their UUID; names alone never claim a foreign VG.
	registry := map[string]string{}
	registryBytes, registryErr := c.host.ReadFile("/etc/quickstart/storage/owners.json")
	if os.IsNotExist(registryErr) {
		registryErr = nil
	} else if registryErr == nil {
		candidate := map[string]string{}
		registryErr = json.Unmarshal(registryBytes, &candidate)
		if registryErr == nil && candidate == nil {
			registryErr = fmt.Errorf("storage owner registration must be an object")
		}
		if registryErr == nil {
			for uuid, owner := range candidate {
				if uuid == "" || owner != "system" {
					registryErr = fmt.Errorf("invalid storage owner registration")
					break
				}
			}
		}
		if registryErr == nil {
			registry = candidate
		}
	}
	c.source(s, "ownership", registryErr)
	systemPools := c.systemOwners(s, systemRegistry, pvs, vgs, lvs)
	// Orphan PVs also have identity and must never appear to be empty disks.
	for _, pv := range pvs {
		path := c.host.Resolve(text(pv["pv_name"]))
		for i := range s.Resources {
			if c.blockMatches(path, s.Resources[i]) {
				s.Resources[i].Details = ensure(s.Resources[i].Details)
				s.Resources[i].Details["pvUUID"] = text(pv["pv_uuid"])
				s.Resources[i].Details["vgUUID"] = text(pv["vg_uuid"])
			}
		}
	}
	vgIDs := map[string]string{}
	poolIDs := map[string]string{}
	for _, v := range vgs {
		uuid, name := text(v["vg_uuid"]), text(v["vg_name"])
		if uuid == "" {
			continue
		}
		r := blankResource("vg:"+uuid, "vg", name, s.SampledAt)
		r.Identity = Identity{Key: "vg:" + uuid, UUID: uuid, Reliable: true}
		r.Owner = "foreign"
		if registryErr != nil || sourceState(*s, "incus") != Fresh {
			r.Owner = "unknown"
		}
		if registry[uuid] == "system" {
			r.Owner = "system"
		}
		if _, proved := systemPools[uuid]; proved {
			r.Owner = "system"
		}
		if ownerByVG[name] == "incus" {
			r.Owner = "incus"
		}
		r.Capacity = Capacity{BlockBytes: lvmQuantity(v["vg_size"]), VGFreeBytes: lvmQuantity(v["vg_free"]), Source: "vgs", SampledAt: s.SampledAt}
		r.Details = map[string]string{"vgExtentBytes": text(v["vg_extent_size"]), "vgTags": text(v["vg_tags"]), "pvCount": text(v["pv_count"])}
		if pool, proved := systemPools[uuid]; proved {
			r.Details["systemPoolID"], r.Details["systemOwnershipState"] = pool.ID, "verified"
		}
		for _, pv := range pvs {
			if text(pv["vg_uuid"]) != uuid {
				continue
			}
			pvPath := c.host.Resolve(text(pv["pv_name"]))
			for i := range s.Resources {
				if c.blockMatches(pvPath, s.Resources[i]) {
					r.Parents = append(r.Parents, s.Resources[i].ID)
					s.Resources[i].Owner = r.Owner
					s.Resources[i].Details = ensure(s.Resources[i].Details)
					s.Resources[i].Details["pvUUID"] = text(pv["pv_uuid"])
				}
			}
		}
		vgIDs[uuid] = r.ID
		s.Resources = append(s.Resources, r)
	}
	for _, lv := range lvs {
		if text(lv["segtype"]) == "thin-pool" {
			poolIDs[text(lv["vg_uuid"])+":"+text(lv["lv_name"])] = "lv:" + text(lv["lv_uuid"])
		}
	}
	for _, lv := range lvs {
		uuid, vg := text(lv["lv_uuid"]), text(lv["vg_uuid"])
		if uuid == "" || vgIDs[vg] == "" {
			continue
		}
		kind := "lv"
		if text(lv["segtype"]) == "thin-pool" {
			kind = "thin-pool"
		}
		path := c.host.Resolve(text(lv["lv_path"]))
		parent := vgIDs[vg]
		if p := poolIDs[vg+":"+text(lv["pool_lv"])]; p != "" {
			parent = p
		}
		r := blankResource("lv:"+uuid, kind, text(lv["lv_name"]), s.SampledAt)
		r.Parents = []string{parent}
		r.CurrentPath = path
		r.Identity = Identity{Key: "lv:" + uuid, UUID: uuid, Reliable: true}
		r.Capacity = Capacity{BlockBytes: lvmQuantity(lv["lv_size"]), DataUsedPercent: percentage(lv["data_percent"]), MetadataUsedPercent: percentage(lv["metadata_percent"]), Source: "lvs", SampledAt: s.SampledAt}
		if vgResource, ok := s.Resource(vgIDs[vg]); ok {
			r.Owner = vgResource.Owner
		}
		index := -1
		for i := range s.Resources {
			dm := "LVM-" + strings.ReplaceAll(vg, "-", "") + strings.ReplaceAll(uuid, "-", "")
			actual := s.Resources[i].Details["dmUUID"]
			matchesUUID := actual == dm || actual == dm+"-tpool" || actual == dm+"-tdata" || actual == dm+"-tmeta"
			if kind == "thin-pool" {
				matchesUUID = actual == dm+"-tpool"
			}
			if s.Resources[i].Kind == "lv" && ((kind != "thin-pool" && path != "" && s.Resources[i].CurrentPath == path) || matchesUUID) {
				index = i
				break
			}
		}
		if index >= 0 {
			old := s.Resources[index]
			oldID := old.ID
			r.Mounts = old.Mounts
			r.Consumers = old.Consumers
			r.ReadOnly = old.ReadOnly
			r.Protected = old.Protected
			r.Details = old.Details
			r.Filesystem = old.Filesystem
			r.CurrentPath = c.lvmNode(old, path)
			s.Resources[index] = r
			for i := range s.Resources {
				for j, id := range s.Resources[i].Parents {
					if id == oldID {
						s.Resources[i].Parents[j] = r.ID
					}
				}
				if s.Resources[i].Kind == "filesystem" && len(s.Resources[i].Parents) == 1 && s.Resources[i].Parents[0] == r.ID {
					s.Resources[i].CurrentPath = r.CurrentPath
					s.Resources[i].ID = "filesystem:" + digest(r.ID+":"+s.Resources[i].Identity.UUID)
					s.Resources[i].Owner = r.Owner
					s.Resources[i].Identity.Key = r.Identity.Key
					if s.Resources[i].Identity.UUID != "" && s.Resources[i].Identity.Reason != "DUPLICATE_UUID" {
						s.Resources[i].Identity.Reliable = r.Identity.Reliable
						s.Resources[i].Identity.Reason = ""
					}
				}
			}
		} else {
			s.Resources = append(s.Resources, r)
			index = len(s.Resources) - 1
		}
		// Operational health/usage is sampled independently from static identity.
		d := ensure(s.Resources[index].Details)
		for _, field := range []string{"lv_attr", "chunk_size", "discards", "seg_monitor", "lv_metadata_size", "lv_health_status", "origin", "lv_role", "lv_tags", "segtype", "pool_lv"} {
			d[field] = text(lv[field])
		}
		d["vgUUID"] = vg
		if pool, proved := systemPools[vg]; proved {
			d["systemPoolID"], d["systemOwnershipState"] = pool.ID, "verified"
		}
		s.Resources[index].Details = d
	}
	c.poolViews(s)
	c.source(s, "lvm", nil)
	c.thinStatus(ctx, s)
}

// Native LVM preinit can create /dev/mapper nodes before udev creates dm-N.
// Prefer the usual kernel name only if it denotes this actual device. Every
// fallback is resolved and checked against the same kernel major:minor; later
// native opens still pin and recheck the block instance with O_NOFOLLOW.
func (c *Collector) lvmNode(old Resource, reported string) string {
	kernel := ""
	if name := old.Details["kernelName"]; name != "" && filepath.Base(name) == name {
		kernel = "/dev/" + name
	}
	host, checksNodes := c.host.(interface{ BlockDeviceKey(string) string })
	if !checksNodes {
		if kernel != "" {
			return kernel
		}
		if reported != "" {
			return reported
		}
		return old.CurrentPath
	}
	key := old.Details["majorMinor"]
	if key == "" {
		return ""
	}
	for _, path := range []string{kernel, old.CurrentPath, reported} {
		path = c.host.Resolve(path)
		if strings.HasPrefix(path, "/dev/") && filepath.Clean(path) == path && host.BlockDeviceKey(path) == key {
			return path
		}
	}
	return ""
}

// MountRecords commits the kernel mount ID, root, destination and flags for a
// block instance. A remount at the same path invalidates an earlier plan.
func MountRecords(raw []byte, device string) string {
	lines := []string{}
	for _, line := range strings.Split(string(raw), "\n") {
		fields := strings.Fields(line)
		if len(fields) > 6 && fields[2] == device {
			lines = append(lines, line)
		}
	}
	sort.Strings(lines)
	return strings.Join(lines, "\n")
}
