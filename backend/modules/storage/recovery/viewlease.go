package recovery

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/appmount"
	"github.com/istoreos/quickstart/backend/modules/storage/guestfs"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"github.com/istoreos/quickstart/backend/modules/storage/statefile"
	"golang.org/x/sys/unix"
)

// The kernel flock, inherited by readers, is authoritative. Expiry never
// permits deleting a view while any admitted process still holds its lease.
type ViewRecord struct {
	Version           int             `json:"version"`
	ID                string          `json:"id"`
	Source            Source          `json:"source"`
	Point             Point           `json:"point"`
	State             string          `json:"state"`
	BootID            string          `json:"bootId"`
	ExpiresAt         time.Time       `json:"expiresAt"`
	Image             string          `json:"image,omitempty"`
	TemporaryInstance string          `json:"temporaryInstance,omitempty"`
	MountID           uint64          `json:"mountId,omitempty"`
	MountDevice       string          `json:"mountDevice,omitempty"`
	Materialized      *Materialized   `json:"materialized,omitempty"`
	System            *SystemPoint    `json:"system,omitempty"`
	Guest             *guestfs.Record `json:"guest,omitempty"`
}
type ViewDriver interface {
	// Guard must revalidate the workspace filesystem identity, including after
	// restart. A pathname alone must never authorise creating or removing data.
	Guard(context.Context) error
	Prepare(context.Context, string, *ViewRecord, func() error) error
	Cleanup(context.Context, string, ViewRecord) error
}
type viewLockKey struct{}
type viewDirectory interface {
	Directory(string, ViewRecord) (string, error)
}

func attachView(ctx context.Context, cmd *exec.Cmd) {
	if file, ok := ctx.Value(viewLockKey{}).(*os.File); ok {
		cmd.ExtraFiles = append(cmd.ExtraFiles, file)
	}
}

type Views struct {
	Root   string
	Driver ViewDriver
	TTL    time.Duration
}
type ViewLease struct {
	mu       sync.Mutex
	manager  *Views
	Record   ViewRecord
	Path     string
	file     *os.File
	previous []byte
}

var viewID = regexp.MustCompile(`^[a-f0-9]{32}$`)

func bootID() string {
	raw, _ := os.ReadFile("/proc/sys/kernel/random/boot_id")
	return strings.TrimSpace(string(raw))
}
func (m *Views) ttl() time.Duration {
	if m.TTL <= 0 || m.TTL > time.Hour {
		return 5 * time.Minute
	}
	return m.TTL
}
func (m *Views) open(ctx context.Context) (*os.File, error) {
	if m.Driver == nil {
		return nil, errors.New("RECOVERY_VIEW_DRIVER_REQUIRED")
	}
	if e := m.Driver.Guard(ctx); e != nil {
		return nil, e
	}
	root, e := appmount.Open(m.Root, true)
	if e != nil {
		return nil, e
	}
	st, e := root.Stat()
	if e != nil || st.Mode().Perm()&0077 != 0 {
		root.Close()
		return nil, errors.New("RECOVERY_VIEW_DIRECTORY_PRIVATE_REQUIRED")
	}
	return root, nil
}
func viewLock(root *os.File, name string) (*os.File, error) {
	fd, e := unix.Openat(int(root.Fd()), name, unix.O_CREAT|unix.O_RDWR|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0600)
	if e != nil {
		return nil, e
	}
	file := os.NewFile(uintptr(fd), name)
	var st unix.Stat_t
	if e = unix.Fstat(fd, &st); e != nil || st.Mode&unix.S_IFMT != unix.S_IFREG || st.Uid != uint32(os.Geteuid()) || st.Mode&0077 != 0 || st.Nlink != 1 {
		file.Close()
		return nil, errors.New("RECOVERY_VIEW_LOCK_UNTRUSTED")
	}
	if e = unix.Flock(fd, unix.LOCK_EX|unix.LOCK_NB); e != nil {
		file.Close()
		return nil, e
	}
	return file, nil
}
func (m *Views) store(id string) statefile.Store {
	return statefile.Store{Path: filepath.Join(m.Root, id+".json"), Limit: 64 * 1024}
}
func (m *Views) Acquire(ctx context.Context, source Source, point Point) (_ *ViewLease, resultError error) {
	if point.State != "available" || point.SourceID != source.ID || point.Owner != source.Owner || point.ID == "" {
		return nil, errors.New("RECOVERY_VIEW_POINT_INVALID")
	}
	root, e := m.open(ctx)
	if e != nil {
		return nil, e
	}
	defer root.Close()
	global, e := viewLock(root, ".admission.lock")
	if e != nil {
		return nil, e
	}
	defer func() {
		if global != nil {
			global.Close()
		}
	}()
	entries, e := os.ReadDir(m.Root)
	if e != nil {
		return nil, e
	}
	count := 0
	for _, v := range entries {
		if strings.HasSuffix(v.Name(), ".json") {
			count++
		}
	}
	if count >= 64 {
		return nil, errors.New("RECOVERY_VIEW_LIMIT: 请先核对并回收旧视图")
	}
	var random [16]byte
	if _, e = rand.Read(random[:]); e != nil {
		return nil, e
	}
	id := hex.EncodeToString(random[:])
	lock, e := viewLock(root, id+".lock")
	if e != nil {
		return nil, e
	}
	v := &ViewLease{manager: m, file: lock, Path: filepath.Join(m.Root, id), Record: ViewRecord{Version: 1, ID: id, Source: source, Point: point, State: "creating", BootID: bootID(), ExpiresAt: time.Now().UTC().Add(m.ttl())}}
	defer func() {
		if resultError != nil {
			cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
			defer cancel()
			resultError = errors.Join(resultError, v.Close(cleanup))
		}
	}()
	if e = v.save(); e != nil {
		lock.Close()
		v.file = nil
		return nil, e
	}
	global.Close()
	global = nil
	if e = unix.Mkdirat(int(root.Fd()), id, 0700); e != nil {
		return nil, e
	}
	if e = m.Driver.Prepare(context.WithValue(ctx, viewLockKey{}, v.file), v.Path, &v.Record, v.save); e != nil {
		return nil, e
	}
	v.Record.State = "ready"
	if e = v.save(); e != nil {
		return nil, e
	}
	return v, nil
}
func (v *ViewLease) save() error {
	raw, e := v.manager.store(v.Record.ID).Save(v.Record, v.previous)
	if e == nil {
		v.previous = raw
	}
	return e
}
func (v *ViewLease) Renew(ctx context.Context) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.file == nil || v.Record.State != "ready" {
		return errors.New("RECOVERY_VIEW_RELEASED")
	}
	if e := v.manager.Driver.Guard(ctx); e != nil {
		return e
	}
	v.Record.ExpiresAt = time.Now().UTC().Add(v.manager.ttl())
	return v.save()
}

// Attach must be called for every process reading this view. Closing the
// parent FD on a crash does not release a child's reference to the flock.
func (v *ViewLease) Attach(cmd *exec.Cmd) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.file == nil || v.Record.State != "ready" {
		return errors.New("RECOVERY_VIEW_RELEASED")
	}
	cmd.ExtraFiles = append(cmd.ExtraFiles, v.file)
	return nil
}
func (v *ViewLease) Close(ctx context.Context) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.file == nil {
		return nil
	}
	defer func() { v.file.Close(); v.file = nil }()
	if e := v.manager.cleanup(lease.ForCleanup(ctx), v.Record); e != nil {
		v.Record.State = "cleanup-failed"
		v.Record.ExpiresAt = time.Now().UTC()
		_ = v.save()
		return e
	}
	return nil
}
func (m *Views) cleanup(ctx context.Context, r ViewRecord) error {
	if e := m.Driver.Guard(ctx); e != nil {
		return e
	}
	if e := m.Driver.Cleanup(ctx, filepath.Join(m.Root, r.ID), r); e != nil {
		return e
	}
	// Drivers must remove their own verified mounts first. Never recurse into
	// an unrelated overmount, even if the private directory name matches.
	if e := noNestedMounts(filepath.Join(m.Root, r.ID)); e != nil {
		return e
	}
	root, e := os.OpenRoot(m.Root)
	if e != nil {
		return e
	}
	defer root.Close()
	if e = root.RemoveAll(r.ID); e != nil {
		return e
	}
	if e = root.Remove(r.ID + ".json"); e != nil && !os.IsNotExist(e) {
		return e
	}
	// Keep the tiny lock inode. Unlinking it permits a stale opener and a new
	// opener to lock different inodes under the same lease identity.
	return nil
}
func noNestedMounts(path string) error {
	raw, e := os.ReadFile("/proc/self/mountinfo")
	if e != nil {
		return e
	}
	decode := strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, `\`).Replace
	for _, line := range strings.Split(string(raw), "\n") {
		f := strings.Fields(line)
		if len(f) > 5 && appmount.Within(decode(f[4]), path) {
			return errors.New("RECOVERY_VIEW_MOUNT_STILL_PRESENT")
		}
	}
	return nil
}
func (m *Views) Collect(ctx context.Context, now time.Time) ([]string, error) {
	root, e := m.open(ctx)
	if e != nil {
		return nil, e
	}
	defer root.Close()
	global, e := viewLock(root, ".admission.lock")
	if e != nil {
		return nil, e
	}
	defer global.Close()
	entries, e := os.ReadDir(m.Root)
	if e != nil {
		return nil, e
	}
	removed := []string{}
	var failures []error
	for _, entry := range entries {
		id := strings.TrimSuffix(entry.Name(), ".json")
		if id == entry.Name() || !viewID.MatchString(id) {
			continue
		}
		lock, e := viewLock(root, id+".lock")
		if e == unix.EWOULDBLOCK || e == unix.EAGAIN {
			continue
		}
		if e != nil {
			failures = append(failures, e)
			continue
		}
		func() {
			defer lock.Close()
			var r ViewRecord
			_, e := m.store(id).Load(&r)
			if e != nil || r.Version != 1 || r.ID != id || r.BootID == "" {
				failures = append(failures, errors.New("RECOVERY_VIEW_RECORD_INVALID"))
				return
			}
			if r.BootID == bootID() && now.Before(r.ExpiresAt) {
				return
			}
			if e = m.cleanup(ctx, r); e != nil {
				failures = append(failures, e)
				return
			}
			removed = append(removed, id)
		}()
	}
	return removed, errors.Join(failures...)
}
