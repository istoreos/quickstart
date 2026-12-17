package recovery

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"golang.org/x/sys/unix"
)

type Engine struct{ Path string }
type engineEnvelope struct {
	SchemaVersion int                        `json:"schemaVersion"`
	Status        string                     `json:"status"`
	Result        map[string]json.RawMessage `json:"result"`
	Error         struct {
		Code string `json:"code"`
	} `json:"error"`
}

var engineCode = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,80}$`)

func (e Engine) binary() (*os.File, error) {
	name := e.Path
	if name == "" {
		name = "/usr/bin/backuprepo"
	}
	f, err := os.Open(name)
	if err != nil {
		return nil, errors.New("BACKUPREPO_UNAVAILABLE: 备份引擎尚未安装")
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, err
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || !info.Mode().IsRegular() || info.Mode().Perm()&0022 != 0 || info.Mode().Perm()&0111 == 0 || (st.Uid != 0 && st.Uid != uint32(os.Geteuid())) {
		f.Close()
		return nil, errors.New("BACKUPREPO_BINARY_UNTRUSTED")
	}
	return f, nil
}

// The binary, repository, workspace and source are pinned descriptors. No
// session, remote target URL, secret or arbitrary command crosses this seam.
func (e Engine) invoke(ctx context.Context, repo, state *os.File, view *ViewLease, extra []*os.File, build func([]string) []string) (map[string]json.RawMessage, error) {
	return e.invokeIn(ctx, repo, state, view, extra, nil, build)
}
func (e Engine) invokeIn(ctx context.Context, repo, state *os.File, view *ViewLease, extra []*os.File, cwd *os.File, build func([]string) []string) (map[string]json.RawMessage, error) {
	binary, err := e.binary()
	if err != nil {
		return nil, err
	}
	defer binary.Close()
	cmd := exec.CommandContext(ctx, "/not-used-until-descriptors-are-assigned")
	// Cancellation must also release descendants' inherited host/view leases
	// and pipes. Worker death still leaves a running reader's lease intact.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.WaitDelay = 200 * time.Millisecond
	cmd.Cancel = func() error {
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if err == syscall.ESRCH {
			return os.ErrProcessDone
		}
		return err
	}
	// Linux chdir runs before descriptor remapping in the pinned Go runtime.
	// The child keeps the admitted directory as cwd; the legacy restore writer
	// can use a real relative root without traversing a procfs symlink path.
	if cwd != nil {
		cmd.Dir = fmt.Sprintf("/proc/self/fd/%d", cwd.Fd())
	}
	lease.Attach(ctx, cmd)
	if view != nil {
		if err = view.Attach(cmd); err != nil {
			return nil, err
		}
	}
	fdPath := func(file *os.File) string {
		fd := 3 + len(cmd.ExtraFiles)
		cmd.ExtraFiles = append(cmd.ExtraFiles, file)
		return "/proc/self/fd/" + strconv.Itoa(fd)
	}
	cmd.Path = fdPath(binary)
	coordinates := []string{}
	if repo != nil {
		coordinates = append(coordinates, fdPath(repo))
	}
	if state != nil {
		coordinates = append(coordinates, fdPath(state))
	}
	for _, file := range extra {
		coordinates = append(coordinates, fdPath(file))
	}
	args := build(coordinates)
	args = append(args, "--json", "--non-interactive", "--no-progress")
	if repo != nil {
		args = append(args, "--target", "local://"+coordinates[0])
	}
	if state != nil {
		args = append(args, "--state-dir", coordinates[1], "--config-dir", coordinates[1]+"/config")
	}
	cmd.Args = append([]string{"backuprepo"}, args...)
	for _, item := range os.Environ() {
		if !strings.HasPrefix(item, "BACKUPREPO_") {
			cmd.Env = append(cmd.Env, item)
		}
	}
	stdout := &boundedOutput{limit: 1024 * 1024}
	stderr := &boundedOutput{limit: 16 * 1024}
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	runErr := cmd.Run()
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	var wire engineEnvelope
	if stdout.overflow || json.Unmarshal(stdout.data, &wire) != nil || wire.SchemaVersion != 1 {
		return nil, repositoryFailure(repo, errors.New("BACKUPREPO_RESPONSE_INVALID"))
	}
	if runErr != nil || wire.Status != "succeeded" {
		code := wire.Error.Code
		if !engineCode.MatchString(code) {
			code = "COMMAND_FAILED"
		}
		return nil, repositoryFailure(repo, fmt.Errorf("BACKUPREPO_%s: 备份引擎未完成操作，保留原数据和任务记录", code))
	}
	return wire.Result, nil
}

func repositoryFailure(repo *os.File, cause error) error {
	if repo == nil {
		return cause
	}
	var facts unix.Statfs_t
	if err := unix.Fstatfs(int(repo.Fd()), &facts); err != nil {
		return cause
	}
	if facts.Flags&unix.ST_RDONLY != 0 {
		return fmt.Errorf("BACKUP_REPOSITORY_READ_ONLY: 备份目标变为只读，请核对目标文件系统；原记录保留: %w", cause)
	}
	if facts.Bavail == 0 {
		return fmt.Errorf("BACKUP_REPOSITORY_FULL: 备份目标可用空间已耗尽，请释放空间后按新任务核对；原数据与恢复点保留: %w", cause)
	}
	return cause
}
func (e Engine) Capabilities(ctx context.Context) error {
	result, err := e.invoke(ctx, nil, nil, nil, nil, func([]string) []string { return []string{"capabilities"} })
	if err != nil {
		return err
	}
	var features []string
	if json.Unmarshal(result["machineFeatures"], &features) != nil {
		return errors.New("BACKUPREPO_CAPABILITIES_UNKNOWN")
	}
	for _, required := range []string{"capture-options-v1", "restore-options-v1", "source-descriptor-options-v1", "revision-check-v1"} {
		found := false
		for _, feature := range features {
			if feature == required {
				found = true
			}
		}
		if !found {
			return errors.New("BACKUPREPO_CAPABILITY_UNSUPPORTED: " + required)
		}
	}
	return nil
}
func canonicalRoots(roots []string) ([]string, error) {
	if len(roots) == 0 || len(roots) > 32 {
		return nil, errors.New("BACKUP_ROOTS_REQUIRED: 请选择至多32个相对目录")
	}
	out := append([]string(nil), roots...)
	sort.Strings(out)
	for i, root := range out {
		if root == "" || root == "." || len(root) > 4096 || strings.HasPrefix(root, "/") || path.Clean(root) != root || root == ".." || strings.HasPrefix(root, "../") || strings.ContainsAny(root, "\x00\r\n\\") {
			return nil, errors.New("BACKUP_ROOT_INVALID")
		}
		for _, parent := range out[:i] {
			if root == parent || strings.HasPrefix(root, parent+"/") {
				return nil, errors.New("BACKUP_ROOTS_OVERLAP")
			}
		}
	}
	return out, nil
}
func (e Engine) Init(ctx context.Context, repo, state *os.File, id string) (string, error) {
	if !engineCode.MatchString(id) {
		return "", errors.New("BACKUP_REPOSITORY_ID_INVALID")
	}
	result, err := e.invoke(ctx, repo, state, nil, nil, func([]string) []string { return []string{"repo", "init", "--repo-id", id} })
	if err != nil {
		return "", err
	}
	return engineString(result, "repoID")
}
func (e Engine) Probe(ctx context.Context, repo, state *os.File) (string, error) {
	result, err := e.invoke(ctx, repo, state, nil, nil, func([]string) []string { return []string{"repo", "probe"} })
	if err != nil {
		return "", err
	}
	return engineString(result, "repoID")
}
func engineString(result map[string]json.RawMessage, key string) (string, error) {
	var value string
	if json.Unmarshal(result[key], &value) != nil || !engineCode.MatchString(value) {
		return "", errors.New("BACKUPREPO_RESULT_ID_INVALID")
	}
	return value, nil
}

type BackupResult struct {
	RepositoryID string   `json:"repositoryId"`
	RevisionID   string   `json:"revisionId"`
	Roots        []string `json:"roots"`
	Verified     bool     `json:"repositoryVerified"`
}

func (e Engine) Backup(ctx context.Context, repo, state *os.File, view *ViewLease, roots []string, writer string) (BackupResult, error) {
	var result BackupResult
	selected, err := canonicalRoots(roots)
	if err != nil {
		return result, err
	}
	if view == nil {
		return result, errors.New("BACKUP_LEASE_REQUIRED")
	}
	directory, err := view.ReadOnlyDirectory()
	if err != nil {
		return result, err
	}
	root, err := os.OpenRoot(directory)
	if err != nil {
		return result, err
	}
	for _, selectedRoot := range selected {
		info, e := root.Lstat(selectedRoot)
		if e != nil || !info.IsDir() {
			root.Close()
			return result, errors.New("BACKUP_ROOT_DIRECTORY_REQUIRED: 所选范围需为恢复点内的真实目录，不能是文件或符号链接")
		}
	}
	root.Close()
	// The legacy CLI rejects a symlink as the source root itself. Pin its
	// private parent instead: the final "view" component is a real RO mount,
	// while an overmount/rename of the workspace cannot redirect the parent.
	source, err := os.Open(view.Path)
	if err != nil {
		return result, err
	}
	defer source.Close()
	if path.Base(directory) != "view" {
		return result, errors.New("BACKUP_VIEW_PATH_INVALID")
	}
	if !engineCode.MatchString(writer) {
		return result, errors.New("BACKUP_WRITER_ID_INVALID")
	}
	sourceKind := "quickstart-container-point-files"
	if view.Record.Source.Owner == "system" {
		sourceKind = "quickstart-system-point-files"
	}
	if view.Record.Source.Kind == "virtual_machine" {
		sourceKind = "quickstart-vm-ext4-point-files"
	}
	sourceDetails := map[string]string{"owner": view.Record.Source.Owner, "sourceId": view.Record.Source.ID, "pointId": view.Record.Point.ID, "scope": view.Record.Point.Scope, "consistency": view.Record.Point.Consistency, "excluded": "external mounts; devices/IPC; ACL/xattr/original UID/GID/mtime; owner configuration outside root filesystem"}
	if guest := view.Record.Guest; guest != nil {
		sourceDetails["guestFilesystem"] = guest.Layout.Filesystem
		sourceDetails["guestFilesystemUUID"] = guest.Layout.UUID
		sourceDetails["guestPartitionTable"] = guest.Layout.Table
		sourceDetails["guestOffset"] = strconv.FormatUint(guest.Layout.Offset, 10)
	}
	options := map[string]any{"roots": selected, "readRetries": 0, "enabledFeatures": []string{"hardlink"}, "reportRepositoryExclusions": true, "sourceDescriptor": map[string]any{"schemaVersion": 1, "sourceKind": sourceKind, "displayName": view.Record.Source.Name, "roots": selected, "capabilities": []string{"stable-read-only-view", "files", "symlinks", "hardlinks"}, "private": map[string]map[string]string{"quickstart": sourceDetails}}}
	raw, _ := json.Marshal(options)
	wire, err := e.invoke(ctx, repo, state, view, []*os.File{source}, func(paths []string) []string {
		return []string{"backup", "run", "--source", paths[2] + "/view", "--source-id", view.Record.Source.Owner + ":" + view.Record.Source.ID, "--writer-id", writer, "--capture-options", string(raw)}
	})
	if err != nil {
		return result, err
	}
	if _, err = view.ReadOnlyDirectory(); err != nil {
		return result, err
	}
	result.RepositoryID, err = engineString(wire, "repoID")
	if err != nil {
		return result, err
	}
	result.RevisionID, err = engineString(wire, "revisionID")
	result.Roots = selected
	if err == nil {
		_, err = e.invoke(ctx, repo, state, nil, nil, func([]string) []string { return []string{"check", "--revision", result.RevisionID} })
		result.Verified = err == nil
	}
	return result, err
}
func (e Engine) Restore(ctx context.Context, repo, state, destination *os.File, revision string) error {
	if !engineCode.MatchString(revision) {
		return errors.New("BACKUP_REVISION_INVALID")
	}
	wanted, err := destination.Stat()
	if err != nil || !wanted.IsDir() {
		return errors.New("RESTORE_DESTINATION_DIRECTORY_REQUIRED")
	}
	_, err = e.invokeIn(ctx, repo, state, nil, []*os.File{destination}, destination, func([]string) []string {
		return []string{"restore", "--revision", revision, "--directory", "--target-dir", ".", "--restore-options", `{"restoreOwnership":false,"enabledFeatures":["hardlink"]}`}
	})
	return err
}
func (e Engine) RestoreAndVerify(ctx context.Context, repo, state, destination *os.File, repository, revision string) (FileVerification, error) {
	var proof FileVerification
	if err := e.Restore(ctx, repo, state, destination, revision); err != nil {
		return proof, err
	}
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return proof, err
	}
	name := "restore-verify-" + hex.EncodeToString(nonce[:]) + ".jsonl"
	_, err := e.invoke(ctx, repo, state, nil, nil, func(paths []string) []string {
		return []string{"revision", "manifest", "--revision", revision, "--output", paths[1] + "/" + name}
	})
	if err != nil {
		return proof, err
	}
	root, err := os.OpenRoot(fmt.Sprintf("/proc/self/fd/%d", state.Fd()))
	if err != nil {
		return proof, err
	}
	defer root.Close()
	defer root.Remove(name)
	manifest, err := root.Open(name)
	if err != nil {
		return proof, err
	}
	defer manifest.Close()
	restored, err := os.OpenRoot(fmt.Sprintf("/proc/self/fd/%d", destination.Fd()))
	if err != nil {
		return proof, err
	}
	defer restored.Close()
	return VerifyRestored(ctx, manifest, restored, repository, revision)
}
