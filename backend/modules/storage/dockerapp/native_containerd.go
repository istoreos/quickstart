package dockerapp

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const dockerContainerdConfig = "/var/run/docker/containerd/containerd.toml"

// managedContainerdRoot only recognizes Docker's own containerd process and
// generated configuration. An external containerd service cannot be moved by
// changing dockerd.globals.data_root, even if it uses the overlayfs snapshotter.
func managedContainerdRoot(dataRoot string) string {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return ""
	}
	matches := 0
	for _, entry := range entries {
		if _, err := strconv.Atoi(entry.Name()); err != nil {
			continue
		}
		base := filepath.Join("/proc", entry.Name())
		comm, err := os.ReadFile(filepath.Join(base, "comm"))
		if err != nil || strings.TrimSpace(string(comm)) != "containerd" {
			continue
		}
		cmdline, err := os.ReadFile(filepath.Join(base, "cmdline"))
		if err != nil {
			return ""
		}
		args := strings.Split(string(cmdline), "\x00")
		for i := 0; i+1 < len(args); i++ {
			if args[i] == "--config" && args[i+1] == dockerContainerdConfig {
				matches++
			}
		}
	}
	if matches != 1 {
		return ""
	}
	info, err := os.Lstat(dockerContainerdConfig)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 256*1024 {
		return ""
	}
	raw, err := os.ReadFile(dockerContainerdConfig)
	if err != nil {
		return ""
	}
	root, state := containerdConfigPaths(raw)
	if state != "/var/run/docker/containerd/daemon" || root != filepath.Join(dataRoot, "containerd", "daemon") {
		return ""
	}
	for _, part := range []string{filepath.Join(dataRoot, "containerd"), root} {
		info, err := os.Lstat(part)
		if err != nil || !info.IsDir() {
			return ""
		}
	}
	return root
}

// Only top-level literal paths are accepted. Docker's generated TOML uses
// these simple assignments; imports or ambiguous values require a different
// migration path that can account for every data directory.
func containerdConfigPaths(raw []byte) (root, state string) {
	seenRoot, seenState := false, false
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") {
			break
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key, value = strings.TrimSpace(key), strings.TrimSpace(value)
		switch key {
		case "imports":
			if value != "[]" {
				return "", ""
			}
		case "root":
			if seenRoot {
				return "", ""
			}
			root, seenRoot = literalTOMLPath(value), true
		case "state":
			if seenState {
				return "", ""
			}
			state, seenState = literalTOMLPath(value), true
		}
	}
	return root, state
}

func literalTOMLPath(value string) string {
	if len(value) < 3 || value[0] != value[len(value)-1] || value[0] != '\'' && value[0] != '"' {
		return ""
	}
	path := value[1 : len(value)-1]
	if strings.ContainsAny(path, "\\\r\n"+value[:1]) || !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return ""
	}
	return path
}
