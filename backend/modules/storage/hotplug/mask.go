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
	MaskPath      = "/etc/hotplug.d/block"
	maskLockPath  = "/var/lock/quickstart-hotplug-mask.lock"
	maskStatePath = "/run/quickstart/hotplug-mask.json"
	maskScript    = "00-quickstart-mask-fence"
	maskRequest   = "/run/quickstart/hotplug-mask.request"
	maskAck       = "/run/quickstart/hotplug-mask.ack"
)

type maskState struct {
	Token   string `json:"token"`
	Parent  string `json:"parent"`
	MountID int    `json:"mountId"`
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
	if err = unix.Fstat(fd, &stat); err != nil || stat.Mode&unix.S_IFMT != unix.S_IFREG || stat.Uid != uint32(os.Geteuid()) || stat.Mode&0077 != 0 || stat.Size > 1024 {
		return nil, errors.New("HOTPLUG_MASK_STATE_UNTRUSTED")
	}
	raw, err := io.ReadAll(io.LimitReader(f, 1025))
	if err != nil {
		return nil, err
	}
	var state maskState
	if err = json.Unmarshal(raw, &state); err != nil || len(state.Token) != 32 || strings.Trim(state.Token, "0123456789abcdef") != "" || !kernelBlockName.MatchString(state.Parent) {
		return nil, errors.New("HOTPLUG_MASK_STATE_UNTRUSTED")
	}
	return &state, nil
}

func unmountMask(state maskState) error {
	current, err := currentMaskMount()
	if err != nil {
		return err
	}
	if current == nil {
		return os.Remove(maskStatePath)
	}
	if current.Type != "tmpfs" || current.Source != "tmpfs" || state.MountID != 0 && current.ID != state.MountID {
		return errors.New("HOTPLUG_MASK_MOUNT_CHANGED")
	}
	for attempt := 0; attempt < 50; attempt++ {
		err = unix.Unmount(MaskPath, 0)
		if err == nil {
			return os.Remove(maskStatePath)
		}
		if !errors.Is(err, unix.EBUSY) {
			return err
		}
		time.Sleep(100 * time.Millisecond)
	}
	return err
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
	return unmountMask(*state)
}

type Mask struct {
	state  maskState
	lock   *os.File
	pipe   *os.File
	cancel context.CancelFunc
	done   chan struct{}
}

func (m *Mask) fence(ctx context.Context, parent string) error {
	state := m.state
	state.Parent = parent
	return fenceMask(ctx, state)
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
	if err := unix.Mount("tmpfs", MaskPath, "tmpfs", unix.MS_RDONLY|unix.MS_NODEV|unix.MS_NOSUID|unix.MS_NOEXEC, "size=1M,mode=0700"); err != nil {
		return err
	}
	current, err := currentMaskMount()
	if err != nil || current == nil || current.Type != "tmpfs" || current.Source != "tmpfs" || !current.ReadOnly {
		return errors.New("HOTPLUG_MASK_MOUNT_UNVERIFIED")
	}
	state.MountID = current.ID
	if err = writeMaskState(*state); err != nil {
		return err
	}
	if err = unix.Mount("tmpfs", MaskPath, "tmpfs", unix.MS_REMOUNT|unix.MS_NODEV|unix.MS_NOSUID|unix.MS_NOEXEC, "size=1M"); err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(MaskPath, maskScript), []byte(maskFenceScript(maskRequest, maskAck)), 0644); err != nil {
		return err
	}
	if err = unix.Mount("tmpfs", MaskPath, "tmpfs", unix.MS_REMOUNT|unix.MS_RDONLY|unix.MS_NODEV|unix.MS_NOSUID|unix.MS_NOEXEC, "size=1M"); err != nil {
		return err
	}
	current, err = currentMaskMount()
	if err != nil || current == nil || current.ID != state.MountID || !current.ReadOnly {
		return errors.New("HOTPLUG_MASK_READONLY_UNVERIFIED")
	}
	return nil
}

func fenceMask(ctx context.Context, state maskState) error {
	current, err := currentMaskMount()
	if err != nil || current == nil || current.ID != state.MountID || !current.ReadOnly {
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

// BeginMask hides every block hotplug script from the system mount namespace.
// Only one editor may own this global interruption. It stays active through
// partitioning, formatting, and the planned mount handoff.
func BeginMask(ctx context.Context, parent string) (context.Context, *Mask, error) {
	if !kernelBlockName.MatchString(parent) {
		return ctx, nil, errors.New("HOTPLUG_MASK_PARENT_INVALID")
	}
	if err := sameMountNamespace(); err != nil {
		return ctx, nil, err
	}
	if err := trustedMaskPaths(); err != nil {
		return ctx, nil, err
	}
	if _, err := os.Stat(filepath.Join("/sys/class/block", parent, "uevent")); err != nil {
		return ctx, nil, errors.New("HOTPLUG_MASK_PARENT_MISSING")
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
	state := maskState{Token: hex.EncodeToString(nonce[:]), Parent: parent}
	if err = writeMaskState(state); err == nil {
		err = mountMask(&state)
	}
	if err == nil {
		err = fenceMask(ctx, state)
	}
	if err != nil {
		_ = unmountMask(state)
		lock.Close()
		watchPipe.Close()
		return ctx, nil, err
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
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	fenceErr := fenceMask(ctx, m.state)
	unmountErr := unmountMask(m.state)
	close(m.done)
	m.lock.Close()
	m.pipe.Close()
	return errors.Join(fenceErr, unmountErr)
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
