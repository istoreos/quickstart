package dockerapp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/appmount"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"golang.org/x/sys/unix"
)

type Native struct {
	Reader    Reader
	Init      string
	ConfigDir string
}

func (n Native) paths() (string, string) {
	init, dir := n.Init, n.ConfigDir
	if init == "" {
		init = "/etc/init.d/dockerd"
	}
	if dir == "" {
		dir = "/etc/config"
	}
	return init, dir
}

type boundedOutput struct {
	bytes.Buffer
	limit int
}

func (b *boundedOutput) Write(p []byte) (int, error) {
	if len(p) > b.limit-b.Len() {
		return 0, errors.New("DOCKER_COMMAND_OUTPUT_LIMIT")
	}
	return b.Buffer.Write(p)
}
func command(ctx context.Context, files []*os.File, name string, args ...string) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, name, args...)
	if len(files) > 0 {
		cmd = exec.Command(name, args...)
	}
	cmd.Env = []string{"PATH=/usr/sbin:/usr/bin:/sbin:/bin", "LC_ALL=C"}
	cmd.ExtraFiles = append(cmd.ExtraFiles, files...)
	lease.Attach(ctx, cmd)
	out := &boundedOutput{limit: 1024 * 1024}
	diagnostic := &boundedOutput{limit: 64 * 1024}
	cmd.Stdout = out
	cmd.Stderr = diagnostic
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("DOCKER_COMMAND_FAILED: %s: %w (%s)", filepath.Base(name), err, strings.TrimSpace(diagnostic.String()))
	}
	return out.Bytes(), nil
}
func (n Native) config(ctx context.Context) ([]byte, string, error) {
	_, dir := n.paths()
	path := filepath.Join(dir, "dockerd")
	f, err := appmount.Open(dir, false)
	if err != nil {
		return nil, "", err
	}
	defer f.Close()
	info, err := os.Lstat(path)
	if err != nil {
		return nil, "", err
	}
	if !info.Mode().IsRegular() || info.Size() > 256*1024 || info.Mode().Perm()&0022 != 0 {
		return nil, "", errors.New("DOCKER_CONFIG_UNTRUSTED")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, "", err
	}
	changes, err := command(ctx, nil, "/sbin/uci", "-q", "changes", "dockerd")
	if err != nil {
		return nil, "", err
	}
	if len(bytes.TrimSpace(changes)) != 0 {
		return nil, "", errors.New("DOCKER_PENDING_CONFIG: 请先保存或撤销其他Docker配置")
	}
	root, err := command(ctx, nil, "/sbin/uci", "-q", "-c", dir, "get", "dockerd.globals.data_root")
	if err != nil {
		return nil, "", err
	}
	alt, altErr := command(ctx, nil, "/sbin/uci", "-q", "-c", dir, "get", "dockerd.globals.alt_config_file")
	if altErr == nil && len(bytes.TrimSpace(alt)) > 0 {
		return nil, "", errors.New("DOCKER_ALT_CONFIG_UNSUPPORTED")
	}
	current, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(current, raw) {
		return nil, "", errors.New("DOCKER_CONFIG_CHANGED")
	}
	value := strings.TrimRight(strings.TrimSuffix(string(root), "\n"), "/")
	if !appmount.Clean(value) {
		return nil, "", errors.New("DOCKER_DATA_ROOT_INVALID")
	}
	return raw, value, nil
}

// Configuration is read-only and works even when Docker or its data disk is absent.
func (n Native) Configuration(ctx context.Context) (Runtime, error) {
	raw, path, err := n.config(ctx)
	return Runtime{Path: path, ConfigDigest: digest(raw)}, err
}
func (n Native) Inspect(ctx context.Context) (Runtime, error) {
	return n.inspect(ctx, true)
}

// InspectStatus omits the full data-root walk. A signed migration plan still
// calls Inspect and measures the source before it can authorize a copy.
func (n Native) InspectStatus(ctx context.Context) (Runtime, error) {
	return n.inspect(ctx, false)
}
func (n Native) inspect(ctx context.Context, measure bool) (Runtime, error) {
	var result Runtime
	raw, path, err := n.config(ctx)
	if err != nil {
		return result, err
	}
	result.Path, result.ConfigDigest = path, digest(raw)
	if stopped() {
		if measure {
			result.Bytes, err = treeBytes(path)
			result.BytesKnown = err == nil
		}
		return result, err
	}
	info, err := command(ctx, nil, "/usr/bin/docker", "--host", "unix:///var/run/docker.sock", "info", "--format", `{"path":{{json .DockerRootDir}},"live":{{json .LiveRestoreEnabled}},"driver":{{json .Driver}},"status":{{json .DriverStatus}},"swarm":{{json .Swarm.LocalNodeState}}}`)
	if err != nil {
		if !stopped() {
			return result, err
		}
		// Driver, live-restore and the retained container set remain unknown.
		// A new migration must read them from a running daemon first.
	} else {
		var runtime struct {
			Path   string     `json:"path"`
			Live   bool       `json:"live"`
			Driver string     `json:"driver"`
			Status [][]string `json:"status"`
			Swarm  string     `json:"swarm"`
		}
		if json.Unmarshal(info, &runtime) != nil || runtime.Path == "" || runtime.Driver == "" {
			return result, errors.New("DOCKER_RUNTIME_UNKNOWN: Docker运行信息尚未就绪")
		}
		if runtime.Path != path {
			return result, errors.New("DOCKER_RUNTIME_CONFIG_MISMATCH")
		}
		result.Running, result.LiveRestore, result.Driver = true, runtime.Live, runtime.Driver
		for _, pair := range runtime.Status {
			if len(pair) == 2 && pair[0] == "driver-type" && pair[1] == "io.containerd.snapshotter.v1" {
				result.ContainerdSnapshotter = true
			}
		}
		if result.Driver == "overlayfs" && result.ContainerdSnapshotter {
			result.ContainerdRoot = managedContainerdRoot(path)
		}
		ids, e := command(ctx, nil, "/usr/bin/docker", "--host", "unix:///var/run/docker.sock", "ps", "-aq", "--no-trunc")
		if e != nil {
			return result, e
		}
		result.ContainerIDs = strings.Fields(string(ids))
		sort.Strings(result.ContainerIDs)
		result.Containers = len(result.ContainerIDs)
		if result.Containers > 1024 {
			return result, errors.New("DOCKER_CONTAINER_LIMIT: 本次有界迁移最多核对1024个容器")
		}
		result.WorkloadKnown, result.WorkloadEmpty = dockerWorkload(ctx, runtime.Swarm, result.Containers)
	}
	if measure {
		result.Bytes, err = treeBytes(path)
		result.BytesKnown = err == nil
	}
	return result, err
}

// A failed or unrecognised probe is unknown. The UI then recommends copying,
// and a fresh empty target cannot be selected for a path-only switch.
func dockerWorkload(ctx context.Context, swarm string, containers int) (bool, bool) {
	if swarm != "inactive" && swarm != "active" && swarm != "pending" && swarm != "locked" {
		return false, false
	}
	usage, err := command(ctx, nil, "/usr/bin/docker", "--host", "unix:///var/run/docker.sock", "system", "df", "--format", `{{.Type}}:{{.TotalCount}}`)
	if err != nil {
		return false, false
	}
	counts, ok := parseDockerUsage(string(usage))
	if !ok {
		return false, false
	}
	empty := containers == 0 && swarm == "inactive"
	for _, count := range counts {
		if count != 0 {
			empty = false
		}
	}
	for _, args := range [][]string{{"volume", "ls", "-q"}, {"plugin", "ls", "-q"}, {"network", "ls", "--filter", "type=custom", "-q"}} {
		output, e := command(ctx, nil, "/usr/bin/docker", append([]string{"--host", "unix:///var/run/docker.sock"}, args...)...)
		if e != nil {
			return false, false
		}
		if len(strings.Fields(string(output))) != 0 {
			empty = false
		}
	}
	return true, empty
}

func parseDockerUsage(output string) (map[string]uint64, bool) {
	counts := map[string]uint64{}
	for _, line := range strings.Split(strings.TrimSpace(output), "\n") {
		parts := strings.SplitN(strings.TrimSpace(line), ":", 2)
		if len(parts) != 2 {
			return nil, false
		}
		name := strings.TrimSpace(parts[0])
		switch name {
		case "Images", "Containers", "Local Volumes", "Build Cache":
		default:
			return nil, false
		}
		if _, exists := counts[name]; exists {
			return nil, false
		}
		value, err := strconv.ParseUint(strings.TrimSpace(parts[1]), 10, 64)
		if err != nil {
			return nil, false
		}
		counts[name] = value
	}
	return counts, len(counts) == 4
}
func treeBytes(path string) (uint64, error) {
	root, err := appmount.Open(path, false)
	if err != nil {
		return 0, err
	}
	defer root.Close()
	return directoryBytes(root)
}
func directoryBytes(root *os.File) (uint64, error) {
	var stat unix.Stat_t
	if err := unix.Fstat(int(root.Fd()), &stat); err != nil {
		return 0, err
	}
	var size uint64
	count := 0
	err := filepath.WalkDir(fmt.Sprintf("/proc/self/fd/%d/", root.Fd()), func(path string, entry os.DirEntry, e error) error {
		if e != nil {
			return e
		}
		count++
		if count > 2000000 {
			return errors.New("DOCKER_TREE_LIMIT")
		}
		info, e := entry.Info()
		if e != nil {
			return e
		}
		// FileInfo uses syscall.Stat_t, while Lstat below gives a portable
		// Linux device comparison and does not follow data-tree symlinks.
		var actual unix.Stat_t
		if e = unix.Lstat(path, &actual); e != nil {
			return e
		}
		if actual.Dev != stat.Dev {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return errors.New("DOCKER_NESTED_FILESYSTEM")
		}
		if info.Mode().IsRegular() {
			if info.Size() < 0 || uint64(info.Size()) > ^uint64(0)-size {
				return errors.New("DOCKER_TREE_SIZE_OVERFLOW")
			}
			size += uint64(info.Size())
		}
		return nil
	})
	return size, err
}
func stopped() bool {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return false
	}
	for _, e := range entries {
		if _, err = strconv.Atoi(e.Name()); err != nil {
			continue
		}
		raw, err := os.ReadFile(filepath.Join("/proc", e.Name(), "comm"))
		if err != nil {
			continue
		}
		comm := strings.TrimSpace(string(raw))
		if comm == "dockerd" || strings.HasPrefix(comm, "containerd-shim") {
			return false
		}
		if comm == "containerd" {
			cmdline, _ := os.ReadFile(filepath.Join("/proc", e.Name(), "cmdline"))
			if bytes.Contains(cmdline, []byte("/docker/containerd/")) {
				return false
			}
		}
	}
	return true
}
func (n Native) Stop(ctx context.Context) error {
	init, _ := n.paths()
	if _, err := command(ctx, nil, init, "stop"); err != nil {
		return err
	}
	deadline := time.NewTimer(60 * time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()
	for {
		if stopped() {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline.C:
			return errors.New("DOCKER_STOP_NOT_CONFIRMED: 仍有daemon或容器进程，未开始复制")
		case <-ticker.C:
		}
	}
}
func (n Native) Start(ctx context.Context, b Binding) error {
	cfg, err := n.Configuration(ctx)
	if err != nil {
		return err
	}
	if cfg.Path != b.Path {
		return registrationChanged()
	}

	if _, err := n.Check(ctx, b, false); err != nil {
		return err
	}
	init, _ := n.paths()
	if _, err := command(ctx, nil, init, "start"); err != nil {
		return err
	}
	deadline := time.NewTimer(60 * time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for {
		actual, err := n.Inspect(ctx)
		if err == nil && actual.Running && actual.Path == b.Path {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline.C:
			return errors.New("DOCKER_START_NOT_VERIFIED: 保留新目录，核对原生服务和daemon日志后仅继续启动")
		case <-ticker.C:
		}
	}
}

func sameContainers(a, b Runtime) bool {
	return a.Containers == b.Containers && reflect.DeepEqual(a.ContainerIDs, b.ContainerIDs)
}
