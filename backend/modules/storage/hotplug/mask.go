package hotplug

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"golang.org/x/sys/unix"
)

const (
	MaskPath          = "/etc/hotplug.d/block"
	maskLockPath      = "/var/lock/quickstart-hotplug-mask.lock"
	maskStatePath     = "/run/quickstart/hotplug-mask.json"
	maskScript        = "00-quickstart-mask-fence"
	maskRequest       = "/run/quickstart/hotplug-mask.request"
	maskAck           = "/run/quickstart/hotplug-mask.ack"
	maxMaskStateBytes = 256 * 1024
)

type maskState struct {
	Token   string   `json:"token"`
	Parent  string   `json:"parent"`
	Parents []string `json:"parents,omitempty"`
	MountID int      `json:"mountId"`
	Armed   bool     `json:"armed,omitempty"`
}

func maskSource(token string) string { return "quickstart-mask-" + token }

func (s maskState) parents() []string {
	if len(s.Parents) != 0 {
		return s.Parents
	}
	return []string{s.Parent} // Journals written by earlier versions.
}

type maskMount struct {
	ID       int
	Type     string
	Source   string
	ReadOnly bool
}

// The script is held inside the temporary read-only tmpfs. It acknowledges a
// change event after earlier block handlers, without calling Quickstart or
// consulting a device-name list. It is never written to the firmware directory.
func maskFenceScript(request, ack string) string {
	return "[ \"$ACTION\" = change ] || return 0\n" +
		"request=" + request + "\n" +
		"[ -f \"$request\" ] || return 0\n" +
		"read -r device floor token < \"$request\"\n" +
		"case \"$floor\" in ''|*[!0-9]*) return 0 ;; esac\n" +
		"case \"$SEQNUM\" in ''|*[!0-9]*) return 0 ;; esac\n" +
		"case \"$token\" in ''|*[!0-9a-f]*) return 0 ;; esac\n" +
		"[ \"$DEVNAME\" = \"$device\" ] || return 0\n" +
		"[ \"$SEQNUM\" -gt \"$floor\" ] || return 0\n" +
		"printf '%s\\n' \"$token\" > " + ack + "\n"
}

func maskMountAt(mountinfo, path string) (*maskMount, error) {
	var found *maskMount
	for _, line := range strings.Split(mountinfo, "\n") {
		left, right, ok := strings.Cut(line, " - ")
		if !ok {
			continue
		}
		fields, fs := strings.Fields(left), strings.Fields(right)
		if len(fields) < 6 || len(fs) < 2 || fields[4] != path {
			continue
		}
		id, err := strconv.Atoi(fields[0])
		if err != nil {
			return nil, err
		}
		found = &maskMount{ID: id, Type: fs[0], Source: fs[1], ReadOnly: strings.Contains(","+fields[5]+",", ",ro,")}
	}
	return found, nil
}

func currentMaskMount() (*maskMount, error) {
	raw, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		return nil, err
	}
	return maskMountAt(string(raw), MaskPath)
}

func sameMountNamespace() error {
	self, err := os.Readlink("/proc/self/ns/mnt")
	if err != nil {
		return err
	}
	init, err := os.Readlink("/proc/1/ns/mnt")
	if err != nil {
		return err
	}
	if self != init {
		return errors.New("HOTPLUG_MASK_NAMESPACE: procd cannot see this mount")
	}
	return nil
}

func trustedMaskPaths() error {
	if err := os.MkdirAll(filepath.Dir(maskStatePath), 0750); err != nil {
		return err
	}
	for _, path := range []string{MaskPath, filepath.Dir(maskStatePath), filepath.Dir(maskLockPath)} {
		info, err := os.Lstat(path)
		if err != nil || !info.IsDir() || info.Mode().Perm()&0022 != 0 {
			return errors.New("HOTPLUG_MASK_PATH_UNTRUSTED: " + path)
		}
		var st unix.Stat_t
		if err = unix.Lstat(path, &st); err != nil || st.Uid != 0 {
			return errors.New("HOTPLUG_MASK_PATH_UNTRUSTED: " + path)
		}
	}
	return nil
}

func lockMask(ctx context.Context) (*os.File, error) {
	fd, err := unix.Open(maskLockPath, unix.O_CREAT|unix.O_RDWR|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0600)
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(fd), maskLockPath)
	var st unix.Stat_t
	if err = unix.Fstat(fd, &st); err != nil || st.Mode&unix.S_IFMT != unix.S_IFREG || st.Uid != uint32(os.Geteuid()) || st.Mode&0077 != 0 || st.Nlink != 1 {
		f.Close()
		return nil, errors.New("HOTPLUG_MASK_LOCK_UNTRUSTED")
	}
	for {
		if err = unix.Flock(fd, unix.LOCK_EX|unix.LOCK_NB); err == nil {
			return f, nil
		}
		if !errors.Is(err, unix.EWOULDBLOCK) && !errors.Is(err, unix.EAGAIN) {
			f.Close()
			return nil, err
		}
		select {
		case <-ctx.Done():
			f.Close()
			return nil, ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
}

func writeMaskState(state maskState) error {
	if err := os.MkdirAll(filepath.Dir(maskStatePath), 0750); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(maskStatePath), ".hotplug-mask-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if err = f.Chmod(0600); err != nil {
		return err
	}
	if err = json.NewEncoder(f).Encode(state); err != nil {
		return err
	}
	if info, statErr := f.Stat(); statErr != nil || info.Size() > maxMaskStateBytes {
		return errors.New("HOTPLUG_MASK_STATE_TOO_LARGE")
	}
	if err = f.Sync(); err != nil {
		return err
	}
	return os.Rename(f.Name(), maskStatePath)
}

func readMaskState() (*maskState, error) {
	fd, err := unix.Open(maskStatePath, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(fd), maskStatePath)
	defer f.Close()
	var stat unix.Stat_t
	if err = unix.Fstat(fd, &stat); err != nil || stat.Mode&unix.S_IFMT != unix.S_IFREG || stat.Uid != uint32(os.Geteuid()) || stat.Mode&0077 != 0 || stat.Size > maxMaskStateBytes {
		return nil, errors.New("HOTPLUG_MASK_STATE_UNTRUSTED")
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxMaskStateBytes+1))
	if err != nil {
		return nil, err
	}
	var state maskState
	if err = json.Unmarshal(raw, &state); err != nil || !validMaskState(state) {
		return nil, errors.New("HOTPLUG_MASK_STATE_UNTRUSTED")
	}
	return &state, nil
}

func validMaskState(state maskState) bool {
	if len(state.Token) != 32 || strings.Trim(state.Token, "0123456789abcdef") != "" || !kernelBlockName.MatchString(state.Parent) || state.MountID < 0 || state.Armed && state.MountID == 0 {
		return false
	}
	if len(state.Parents) != 0 {
		if state.Parents[0] != state.Parent {
			return false
		}
		seen := make(map[string]bool, len(state.Parents))
		for _, parent := range state.Parents {
			if !kernelBlockName.MatchString(parent) || seen[parent] {
				return false
			}
			seen[parent] = true
		}
	}
	return true
}

func ownedMaskMount(state maskState, current *maskMount) bool {
	if current == nil || current.Type != "tmpfs" || state.MountID != 0 && current.ID != state.MountID {
		return false
	}
	if current.Source == maskSource(state.Token) {
		return true
	}
	return state.MountID != 0 && len(state.Parents) == 0 && current.Source == "tmpfs"
}

func removeMaskState() error {
	err := os.Remove(maskStatePath)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func unmountMask(state maskState) error {
	current, err := currentMaskMount()
	if err != nil {
		return err
	}
	if current == nil {
		return removeMaskState()
	}
	if !ownedMaskMount(state, current) {
		return errors.New("HOTPLUG_MASK_MOUNT_CHANGED")
	}
	for attempt := 0; attempt < 50; attempt++ {
		err = unix.Unmount(MaskPath, 0)
		if err == nil {
			return removeMaskState()
		}
		if !errors.Is(err, unix.EBUSY) {
			return err
		}
		time.Sleep(100 * time.Millisecond)
	}
	return err
}

func fenceMaskParents(ctx context.Context, state maskState, fence func(context.Context, maskState) error) error {
	var result error
	for _, parent := range state.parents() {
		if err := ctx.Err(); err != nil {
			return errors.Join(result, err)
		}
		current := state
		current.Parent = parent
		result = errors.Join(result, fence(ctx, current))
	}
	return result
}

func restoreMask(ctx context.Context, state maskState, fence func(context.Context, maskState) error, unmount func(maskState) error) error {
	var fenceErr error
	if state.Armed || len(state.Parents) == 0 && state.MountID != 0 {
		fenceCtx, cancel := context.WithTimeout(ctx, time.Duration(len(state.parents()))*25*time.Second)
		fenceErr = fenceMaskParents(fenceCtx, state, fence)
		cancel()
	}
	// Always restore the original scripts, even when an event cannot be fenced.
	return errors.Join(fenceErr, unmount(state))
}

// RecoverMask runs before the backend accepts requests and in the independent
// watcher after its parent dies. It waits for any write child that inherited
// the lock, then removes only the journaled mount.
func RecoverMask(ctx context.Context) error {
	state, err := readMaskState()
	if err != nil {
		return err
	}
	current, err := currentMaskMount()
	if err != nil {
		return err
	}
	if state == nil && current == nil {
		return nil
	}
	if err := trustedMaskPaths(); err != nil {
		return err
	}
	lock, err := lockMask(ctx)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err = sameMountNamespace(); err != nil {
		return err
	}
	state, err = readMaskState()
	if err != nil {
		return err
	}
	if state == nil {
		current, e := currentMaskMount()
		if e != nil {
			return e
		}
		if current != nil && current.Type == "tmpfs" {
			return errors.New("HOTPLUG_MASK_UNOWNED")
		}
		return nil
	}
	current, err = currentMaskMount()
	if err != nil {
		return err
	}
	if current == nil {
		return unmountMask(*state)
	}
	if !ownedMaskMount(*state, current) {
		return errors.New("HOTPLUG_MASK_MOUNT_CHANGED")
	}
	return restoreMask(ctx, *state, fenceMask, unmountMask)
}

type Mask struct {
	state  maskState
	lock   *os.File
	pipe   *os.File
	cancel context.CancelFunc
	done   chan struct{}
}

func startMaskWatcher() (*os.File, <-chan error, error) {
	r, w, err := os.Pipe()
	if err != nil {
		return nil, nil, err
	}
	cmd := exec.Command("/proc/self/exe", "hotplug-mask-watch")
	cmd.ExtraFiles = []*os.File{r}
	cmd.Stdout, cmd.Stderr = io.Discard, os.Stderr
	if err = cmd.Start(); err != nil {
		r.Close()
		w.Close()
		return nil, nil, err
	}
	r.Close()
	finished := make(chan error, 1)
	go func() { finished <- cmd.Wait() }()
	return w, finished, nil
}

func mountMask(state *maskState) error {
	if err := unix.Mount(maskSource(state.Token), MaskPath, "tmpfs", unix.MS_RDONLY|unix.MS_NODEV|unix.MS_NOSUID|unix.MS_NOEXEC, "size=1M,mode=0700"); err != nil {
		return err
	}
	current, err := currentMaskMount()
	if err != nil || current == nil || current.Type != "tmpfs" || current.Source != maskSource(state.Token) || !current.ReadOnly {
		return errors.New("HOTPLUG_MASK_MOUNT_UNVERIFIED")
	}
	state.MountID = current.ID
	if err = writeMaskState(*state); err != nil {
		return err
	}
	if err = unix.Mount(maskSource(state.Token), MaskPath, "tmpfs", unix.MS_REMOUNT|unix.MS_NODEV|unix.MS_NOSUID|unix.MS_NOEXEC, "size=1M"); err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(MaskPath, maskScript), []byte(maskFenceScript(maskRequest, maskAck)), 0644); err != nil {
		return err
	}
	if err = unix.Mount(maskSource(state.Token), MaskPath, "tmpfs", unix.MS_REMOUNT|unix.MS_RDONLY|unix.MS_NODEV|unix.MS_NOSUID|unix.MS_NOEXEC, "size=1M"); err != nil {
		return err
	}
	current, err = currentMaskMount()
	if err != nil || !ownedMaskMount(*state, current) || !current.ReadOnly {
		return errors.New("HOTPLUG_MASK_READONLY_UNVERIFIED")
	}
	return nil
}

func fenceMask(ctx context.Context, state maskState) error {
	current, err := currentMaskMount()
	if err != nil || !ownedMaskMount(state, current) || state.MountID == 0 || !current.ReadOnly {
		return errors.New("HOTPLUG_MASK_FENCE_MOUNT_CHANGED")
	}
	seq, err := os.ReadFile("/sys/kernel/uevent_seqnum")
	if err != nil {
		return err
	}
	floor := strings.TrimSpace(string(seq))
	if _, err = strconv.ParseUint(floor, 10, 64); err != nil {
		return err
	}
	if err = os.Remove(maskAck); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	request, err := os.CreateTemp(filepath.Dir(maskRequest), ".hotplug-mask-request-*")
	if err != nil {
		return err
	}
	defer os.Remove(request.Name())
	if err = request.Chmod(0600); err == nil {
		_, err = request.WriteString(state.Parent + " " + floor + " " + state.Token + "\n")
	}
	if err == nil {
		err = request.Sync()
	}
	closeErr := request.Close()
	if err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Rename(request.Name(), maskRequest)
	}
	if err != nil {
		return err
	}
	defer os.Remove(maskRequest)
	defer os.Remove(maskAck)
	if err = os.WriteFile(filepath.Join("/sys/class/block", state.Parent, "uevent"), []byte("change\n"), 0); err != nil {
		return err
	}
	deadline := time.NewTimer(20 * time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	for {
		raw, e := os.ReadFile(maskAck)
		if e == nil && strings.TrimSpace(string(raw)) == state.Token {
			return nil
		}
		if e != nil && !errors.Is(e, os.ErrNotExist) {
			return e
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline.C:
			return errors.New("HOTPLUG_MASK_FENCE_TIMEOUT")
		case <-ticker.C:
		}
	}
}

// BeginMask keeps the existing single-device entry point for diagnostics.
func BeginMask(ctx context.Context, parent string) (context.Context, *Mask, error) {
	return BeginMasks(ctx, []string{parent})
}

// BeginMasks hides every block hotplug script in the system mount namespace.
// One mask covers all signed parents through the planned mount handoff.
func BeginMasks(ctx context.Context, parents []string) (context.Context, *Mask, error) {
	if len(parents) == 0 {
		return ctx, nil, errors.New("HOTPLUG_MASK_PARENTS_INVALID")
	}
	unique := make([]string, 0, len(parents))
	seen := make(map[string]bool, len(parents))
	for _, parent := range parents {
		if !kernelBlockName.MatchString(parent) {
			return ctx, nil, errors.New("HOTPLUG_MASK_PARENT_INVALID")
		}
		if !seen[parent] {
			seen[parent] = true
			unique = append(unique, parent)
		}
	}
	if err := sameMountNamespace(); err != nil {
		return ctx, nil, err
	}
	if err := trustedMaskPaths(); err != nil {
		return ctx, nil, err
	}
	for _, parent := range unique {
		if _, err := os.Stat(filepath.Join("/sys/class/block", parent, "uevent")); err != nil {
			return ctx, nil, errors.New("HOTPLUG_MASK_PARENT_MISSING")
		}
	}
	lock, err := lockMask(ctx)
	if err != nil {
		return ctx, nil, err
	}
	current, err := currentMaskMount()
	if err != nil || current != nil {
		lock.Close()
		return ctx, nil, errors.New("HOTPLUG_MASK_ALREADY_MOUNTED")
	}
	if state, e := readMaskState(); e != nil || state != nil {
		lock.Close()
		return ctx, nil, errors.New("HOTPLUG_MASK_RECOVERY_REQUIRED")
	}
	var nonce [16]byte
	if _, err = rand.Read(nonce[:]); err != nil {
		lock.Close()
		return ctx, nil, err
	}
	watchPipe, watchDone, err := startMaskWatcher()
	if err != nil {
		lock.Close()
		return ctx, nil, err
	}
	state := maskState{Token: hex.EncodeToString(nonce[:]), Parent: unique[0], Parents: unique}
	if err = writeMaskState(state); err == nil {
		err = mountMask(&state)
	}
	if err == nil {
		state.Armed = true
		err = writeMaskState(state)
	}
	if err == nil {
		err = fenceMaskParents(ctx, state, fenceMask)
	}
	if err != nil {
		cleanupErr := restoreMask(context.Background(), state, fenceMask, unmountMask)
		lock.Close()
		watchPipe.Close()
		return ctx, nil, errors.Join(err, cleanupErr)
	}
	guarded, cancel := context.WithCancel(ctx)
	m := &Mask{state: state, lock: lock, pipe: watchPipe, cancel: cancel, done: make(chan struct{})}
	go func() {
		<-watchDone
		select {
		case <-m.done:
		default:
			cancel()
		}
	}()
	return lease.WithAuxLock(guarded, lock), m, nil
}

// Close stops writes first, drains older block events, then restores all
// original scripts. A failed fence still restores the global directory and
// returns an error so the interrupted disk operation is not called complete.
func (m *Mask) Close() error {
	defer m.cancel()
	err := restoreMask(context.Background(), m.state, fenceMask, unmountMask)
	close(m.done)
	m.lock.Close()
	m.pipe.Close()
	return err
}

// RunMaskWatcher is invoked by this same executable in a separate process.
// It cannot keep the editor lock alive and only acts after its parent closes
// the pipe or dies. A surviving write child must first release the lock.
func RunMaskWatcher() int {
	pipe := os.NewFile(3, "mask-parent")
	if pipe == nil {
		return 1
	}
	_, _ = io.Copy(io.Discard, bufio.NewReader(pipe))
	pipe.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	if err := RecoverMask(ctx); err != nil {
		fmt.Fprintln(os.Stderr, "hotplug mask recovery:", err)
		return 1
	}
	return 0
}
