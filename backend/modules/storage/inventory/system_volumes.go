package inventory

import (
	"os"
	"strconv"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
)

// Registration describes intent. Actual filesystem/consumer facts decide the
// displayed state; a completed create task alone never means app handoff ready.
func (c *Collector) systemVolumes(s *Snapshot) {
	raw, err := c.host.ReadFile(ownership.Path)
	if os.IsNotExist(err) {
		c.source(s, "system-volumes", nil)
		return
	}
	var registry ownership.Registry
	if err == nil {
		registry, err = ownership.Decode(raw)
	}
	c.source(s, "system-volumes", err)
	if err != nil {
		if c.last != nil {
			for i := range s.Resources {
				r := &s.Resources[i]
				old, ok := c.last.Resource(r.ID)
				if !ok || old.Details["systemVolumeID"] == "" {
					continue
				}
				r.Details = ensure(r.Details)
				for _, key := range []string{"systemVolumeID", "systemVolumePurpose", "systemVolumeReservationBytes", "systemVolumeSampledAt", "systemVolumeInitialization", "systemVolumeMountPoint", "systemVolumeAutoMount"} {
					r.Details[key] = old.Details[key]
				}
				r.Details["systemVolumeState"] = "unknown"
				r.Details["systemVolumeReason"] = "卷登记读取失败，保留上次信息"
			}
		}
		return
	}
	for _, v := range registry.Volumes {
		for i := range s.Resources {
			r := &s.Resources[i]
			pending := false
			if v.UUID == "" && v.Purpose == "generic" && v.State == "preparing" && r.Kind == "lv" && r.Name == v.Name && hasTag(r.Details["lv_tags"], ownership.VolumeTag(v.ID)) {
				for _, pool := range registry.Pools {
					if pool.ID == v.PoolID && r.Details["vgUUID"] == pool.VGUUID && r.Details["pool_lv"] == pool.PoolName && hasTag(r.Details["lv_tags"], pool.Tag) {
						pending = true
					}
				}
			}
			if r.Kind != "lv" || (v.UUID == "" && !pending) || v.UUID != "" && r.Identity.UUID != v.UUID {
				continue
			}
			r.Details = ensure(r.Details)
			r.Details["systemVolumeID"], r.Details["systemVolumePurpose"], r.Details["systemVolumeReservationBytes"], r.Details["systemVolumeSampledAt"] = v.ID, v.Purpose, v.ReservationBytes, s.SampledAt
			r.Details["systemVolumeInitialization"], r.Details["systemVolumeMountPoint"], r.Details["systemVolumeAutoMount"] = v.Initialization, v.MountPoint, strconv.FormatBool(v.AutoMount)
			state, reason := v.State, ""
			if r.Owner != "system" || r.ReadState != Fresh || r.Details["systemOwnershipState"] != "verified" || r.Details["systemPoolID"] != v.PoolID {
				state, reason = "unknown", "卷归属或来源尚未核实"
			} else if v.State == "ready" {
				state, reason = "needs-attention", "登记卷的EXT4类型、UUID或容量尚未核实"
				foundFS := false
				for _, fs := range s.Resources {
					if fs.Kind == "filesystem" && len(fs.Parents) == 1 && fs.Parents[0] == r.ID {
						foundFS = true
					}
					if fs.Kind != "filesystem" || len(fs.Parents) != 1 || fs.Parents[0] != r.ID || fs.Identity.UUID != v.FSUUID || !fs.Identity.Reliable || fs.ReadState != Fresh || fs.Filesystem != "ext4" || fs.Details["ext4GeometryState"] != "fresh" {
						continue
					}
					state, reason = "unattached", "卷已创建，尚未由Docker/LightHost接收"
					if v.Purpose == "generic" {
						state, reason = "formatted", "EXT4 已核实，尚未挂载"
						if len(fs.Mounts) == 1 {
							state, reason = "mounted", "已挂载，可打开文件或选择后续使用方"
						}
						if len(fs.Mounts) > 1 {
							state, reason = "needs-attention", "存在多重挂载，请先核对实际使用范围"
						}
					}
					for _, resource := range []Resource{*r, fs} {
						for _, consumer := range resource.Consumers {
							if strings.HasPrefix(consumer.ID, "app:") {
								state, reason = "application-referenced", "已发现应用引用；实际接收与运行就绪由归属模块核实"
							}
						}
					}
				}
				if v.Purpose == "generic" && v.Initialization == "raw" && !foundFS && r.Filesystem == "" {
					state, reason = "unformatted", "卷已创建，尚未格式化"
				}
				if r.Details["rootSandboxClaim"] != "" {
					state, reason = "application-referenced", "系统沙箱已预留；由沙箱模块核对启动和剩余步骤"
				}
				if sourceState(*s, "applications") != Fresh {
					state, reason = "unknown", "应用引用读取失败，尚未核实接收状态"
				}
			} else if v.State == "reformatting" {
				reason = "重新格式化结果待核实；不能自动重试格式化，请查看原任务"
			} else if v.State == "growing" {
				reason = "扩容步骤尚未全部完成，分别查看块容量和EXT4容量"
			} else {
				reason = "初始化尚未全部完成，查看原任务及剩余步骤"
				if pending {
					reason = "已发现带创建标记的卷，UUID登记待核对；不会重新创建LV"
				}
			}
			r.Details["systemVolumeState"], r.Details["systemVolumeReason"] = state, reason
		}
	}
}
