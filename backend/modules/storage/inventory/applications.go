package inventory

import (
	"context"
	"fmt"
	"strings"
)

// Read UCI's exported (including staged) state. Only allowlisted path fields
// survive parsing; credentials and unrelated values never enter the snapshot.
type appPath struct{ app, path string }

func (c *Collector) applications(ctx context.Context, s *Snapshot, additional []appPath) {
	raw, err := c.host.Output(ctx, "uci", "export")
	if err != nil {
		c.source(s, "applications", fmt.Errorf("应用占用配置读取失败"))
		return
	}
	pkg := ""
	paths := append([]appPath(nil), additional...)
	fields := map[string]map[string]bool{
		"dockerd": {"data_root": true}, "lighthost": {"data_dir": true},
		"samba4": {"path": true}, "samba": {"path": true}, "ksmbd": {"path": true},
		"aria2":        {"dir": true, "config_dir": true},
		"qbittorrent":  {"download_dir": true, "save_path": true, "profile_dir": true, "profile": true, "SavePath": true, "DownloadPath": true},
		"transmission": {"download_dir": true, "incomplete_dir": true, "config_dir": true},
		"quickstart":   {"home": true, "public": true, "downloads": true, "configs": true, "caches": true, "main_dir": true, "conf_dir": true, "pub_dir": true, "dl_dir": true, "tmp_dir": true},
	}
	lines, parseErr := uciLines(string(raw))
	if parseErr != nil {
		c.source(s, "applications", fmt.Errorf("应用占用配置无法完整解析"))
		return
	}
	for _, line := range lines {
		tokens, e := uciTokens(line)
		if e != nil {
			c.source(s, "applications", fmt.Errorf("应用占用配置无法完整解析"))
			return
		}
		if len(tokens) == 2 && tokens[0] == "package" {
			pkg = tokens[1]
		}
		if len(tokens) == 3 && (tokens[0] == "option" || tokens[0] == "list") && fields[pkg][tokens[1]] && strings.HasPrefix(tokens[2], "/") {
			paths = append(paths, appPath{pkg, c.host.Resolve(tokens[2])})
		}
	}
	mounts, parseErr := ParseFstab(raw)
	if parseErr != nil {
		c.source(s, "applications", fmt.Errorf("开机挂载引用无法完整核对"))
		return
	}
	protectLabelSources(s, mounts)
	c.observeConfiguredMounts(s, mounts)
	for _, p := range paths {
		c.consumePath(s, p.app, p.path)
		c.consumeConfiguredPath(s, p.app, p.path, mounts)
	}

	c.source(s, "applications", nil)
	s.UsageFacts = c.usageFacts(paths, mounts)
	s.UsageRevision = UsageRevision(s.UsageFacts)
}

// UCI export uses shell-style quoting, but contains no executable language.
// Decode tokens without a shell, rejecting incomplete lines rather than guessing.
func uciTokens(line string) ([]string, error) {
	tokens := []string{}
	var value strings.Builder
	quote := rune(0)
	escaped := false
	active := false
	flush := func() {
		if active {
			tokens = append(tokens, value.String())
			value.Reset()
			active = false
		}
	}
	for _, ch := range line {
		if escaped {
			value.WriteRune(ch)
			escaped = false
			active = true
			continue
		}
		if ch == '\\' && quote != '\'' {
			escaped = true
			active = true
			continue
		}
		if quote != 0 {
			if ch == quote {
				quote = 0
			} else {
				value.WriteRune(ch)
			}
			continue
		}
		if ch == '\'' || ch == '"' {
			quote = ch
			active = true
			continue
		}
		if ch == '#' {
			break
		}
		if ch == ' ' || ch == '\t' || ch == '\r' {
			flush()
			continue
		}
		active = true
		value.WriteRune(ch)
	}
	if escaped || quote != 0 {
		return nil, fmt.Errorf("incomplete UCI token")
	}
	flush()
	return tokens, nil
}

func uciLines(raw string) ([]string, error) {
	lines := []string{}
	start := 0
	quote := byte(0)
	escaped := false
	for i := 0; i < len(raw); i++ {
		ch := raw[i]
		if escaped {
			escaped = false
			continue
		}
		if ch == '\\' && quote != '\'' {
			escaped = true
			continue
		}
		if quote != 0 {
			if ch == quote {
				quote = 0
			}
			continue
		}
		if ch == '\'' || ch == '"' {
			quote = ch
			continue
		}
		if ch == '\n' {
			lines = append(lines, raw[start:i])
			start = i + 1
		}
	}
	if quote != 0 || escaped {
		return nil, fmt.Errorf("incomplete UCI export")
	}
	if start < len(raw) {
		lines = append(lines, raw[start:])
	}
	return lines, nil
}

func (c *Collector) consumePath(s *Snapshot, app, path string) {
	path = c.host.Resolve(path)
	best := ""
	for _, r := range s.Resources {
		for _, mount := range r.Mounts {
			if (path == mount || strings.HasPrefix(path, strings.TrimRight(mount, "/")+"/")) && len(mount) > len(best) {
				best = mount
			}
		}
	}
	if best == "" {
		return
	}
	for i := range s.Resources {
		r := &s.Resources[i]
		for _, mount := range r.Mounts {
			if mount == best {
				r.Consumers = append(r.Consumers, Consumer{ID: "app:" + app + ":" + path, Purpose: app + " 使用 " + path, Destination: path})
				break
			}
		}
	}
}

func (c *Collector) consumeConfiguredPath(s *Snapshot, app, path string, mounts []FstabMount) {
	path = c.host.Resolve(path)
	for _, mount := range mounts {
		// Disabling automatic mounting does not release an application's data
		// reference. Retain its offline source until the owning app is changed.
		if (mount.UUID == "" && mount.Device == "" && mount.Label == "") || mount.Target == "" {
			continue
		}
		if path != mount.Target && !strings.HasPrefix(path, strings.TrimRight(mount.Target, "/")+"/") {
			continue
		}
		ids := map[string]bool{}
		for i := range s.Resources {
			r := &s.Resources[i]
			if c.configuredMountMatches(*r, mount) {
				ids[r.ID] = true
				for _, parent := range r.Parents {
					ids[parent] = true
				}
			}
		}
		for i := range s.Resources {
			r := &s.Resources[i]
			if ids[r.ID] {
				r.Consumers = append(r.Consumers, Consumer{ID: "app:" + app + ":" + path, Purpose: app + " 配置引用 " + path + "（开机挂载来源）", Destination: path})
			}
		}
	}
}

// Label-only and mixed selectors are retained as protected references until
// the admin explicitly replaces them with a unique UUID in system settings.
// This avoids silently leaving two boot entries for the same filesystem.
func protectLabelSources(s *Snapshot, mounts []FstabMount) {
	for _, mount := range mounts {
		if mount.Label == "" {
			continue
		}
		ids := map[string]bool{}
		for _, r := range s.Resources {
			if r.Kind == "filesystem" && r.Details["label"] == mount.Label {
				ids[r.ID] = true
				for _, id := range r.Parents {
					ids[id] = true
				}
			}
		}
		for i := range s.Resources {
			r := &s.Resources[i]
			if ids[r.ID] {
				r.Consumers = append(r.Consumers, Consumer{ID: "fstab-label:" + mount.Section, Purpose: "存在按卷标挂载配置，请先在系统挂载设置改为唯一UUID并核对来源", Destination: mount.Target})
			}
		}
	}
}
