package inventory

import (
	"context"
	"path/filepath"
	"strconv"
	"strings"
)

func lvmLayout(r Resource) []string {
	keys := []string{"pvUUID", "vgUUID", "vgExtentBytes", "vgTags", "pvCount", "segtype", "pool_lv", "origin", "lv_role", "lv_tags", "chunk_size", "lv_metadata_size"}
	facts := make([]string, 0, len(keys))
	for _, key := range keys {
		if value := r.Details[key]; value != "" {
			facts = append(facts, key+"="+value)
		}
	}
	return facts
}

// Read the actual configured executable. An installed thin_check does not make
// a configuration with checking disabled safe to activate.
func (c *Collector) thinCheck(ctx context.Context, at string) Capability {
	cap := Capability{Feature: "thin-check", State: "unknown", ReasonCode: "THIN_CHECK_UNKNOWN", Message: "尚未核实LVM配置的thin元数据检查工具", SampledAt: at}
	if !c.host.LookPath("lvmconfig") {
		cap.State, cap.ReasonCode, cap.Message = "missing", "TOOL_MISSING", "缺少lvmconfig，无法核实thin元数据检查配置"
		return cap
	}
	raw, err := c.host.Output(ctx, "lvmconfig", "--type", "full", "global/thin_check_executable")
	if err != nil {
		cap.State, cap.ReasonCode = "error", "PROBE_FAILED"
		return cap
	}
	line := strings.TrimSpace(string(raw))
	value, ok := strings.CutPrefix(line, "thin_check_executable=")
	path, err := strconv.Unquote(strings.TrimSpace(value))
	if !ok || err != nil || path == "" || !filepath.IsAbs(path) || filepath.Clean(path) != path {
		cap.ReasonCode, cap.Message = "THIN_CHECK_NOT_CONFIGURED", "thin元数据检查未配置为可核实的绝对路径；暂停thin写操作"
		return cap
	}
	if !c.host.LookPath(path) {
		cap.State, cap.ReasonCode, cap.Message = "missing", "THIN_CHECK_MISSING", "LVM配置的thin元数据检查工具不存在："+path
		return cap
	}
	version, err := c.host.Output(ctx, path, "--version")
	if err != nil || strings.TrimSpace(string(version)) == "" {
		cap.State, cap.ReasonCode, cap.Message = "error", "THIN_CHECK_PROBE_FAILED", "thin检查工具存在，但无写版本检测失败；暂停thin写操作"
		return cap
	}
	cap.State, cap.ReasonCode, cap.Message = "ready", "", "已核实LVM配置的thin元数据检查工具"
	return cap
}
