// Package raidexec binds native RAID commands to the original approved block
// instances. Business ordering remains in raid/writeflow.
package raidexec

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unsafe"

	"github.com/istoreos/quickstart/backend/modules/storage/approved"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"golang.org/x/sys/unix"
)

type Handle struct {
	Resource      inventory.Resource
	file          *os.File
	alias         string
	referenceOnly bool
}
type Handles struct {
	dir, nonce string
	items      []*Handle
}

func NewHandles() (*Handles, error) {
	if os.Geteuid() != 0 {
		return nil, errors.New("RAID_ROOT_REQUIRED")
	}
	// mdadm accepts named MD devices only in the standard /dev/md namespace.
	if err := os.Mkdir("/dev/md", 0755); err != nil && !os.IsExist(err) {
		return nil, err
	}
	info, err := os.Lstat("/dev/md")
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm()&0022 != 0 {
		return nil, errors.New("RAID_ALIAS_DIRECTORY_UNTRUSTED")
	}
	for _, path := range []string{"/dev", "/dev/md"} {
		var stat unix.Stat_t
		if err = unix.Lstat(path, &stat); err != nil || stat.Mode&unix.S_IFMT != unix.S_IFDIR || stat.Uid != 0 || stat.Mode&0022 != 0 {
			return nil, errors.New("RAID_ALIAS_DIRECTORY_UNTRUSTED")
		}
	}
	dir, err := os.MkdirTemp("/dev", "quickstart-raid-")
	if err != nil {
		return nil, err
	}
	var nonce [16]byte
	if _, err = rand.Read(nonce[:]); err != nil {
		os.Remove(dir)
		return nil, err
	}
	// mdadm's named-device component is limited to 32 bytes. A 64-bit random
	// suffix plus exclusive hard-link creation keeps the whole name below it.
	return &Handles{dir: dir, nonce: hex.EncodeToString(nonce[:8])}, nil
}
func (h *Handles) Close() {
	for _, item := range h.items {
		os.Remove(item.alias)
		item.file.Close()
	}
	os.Remove(h.dir)
	h.items = nil
	h.dir = ""
}
func geometry(file *os.File, r inventory.Resource) error {
	var stat unix.Stat_t
	fd := int(file.Fd())
	if err := unix.Fstat(fd, &stat); err != nil {
		return err
	}
	majorMinor := fmt.Sprintf("%d:%d", unix.Major(uint64(stat.Rdev)), unix.Minor(uint64(stat.Rdev)))
	if stat.Mode&unix.S_IFMT != unix.S_IFBLK || majorMinor != r.Details["majorMinor"] {
		return errors.New("RAID_BLOCK_INSTANCE_CHANGED")
	}
	if r.Capacity.BlockBytes == nil {
		return errors.New("RAID_CAPACITY_UNKNOWN")
	}
	wanted, err := strconv.ParseUint(*r.Capacity.BlockBytes, 10, 64)
	if err != nil || wanted == 0 {
		return errors.New("RAID_CAPACITY_UNKNOWN")
	}
	var size uint64
	_, _, errno := unix.Syscall(unix.SYS_IOCTL, file.Fd(), uintptr(unix.BLKGETSIZE64), uintptr(unsafe.Pointer(&size)))
	if errno != 0 {
		return errno
	}
	if size != wanted {
		return errors.New("RAID_CAPACITY_CHANGED")
	}
	wantedSector, err := strconv.ParseUint(r.Details["logicalSectorBytes"], 10, 64)
	sector, sectorErr := unix.IoctlGetInt(fd, unix.BLKSSZGET)
	if err != nil || sectorErr != nil || uint64(sector) != wantedSector || (wantedSector != 512 && wantedSector != 4096) {
		return errors.New("RAID_SECTOR_CHANGED")
	}
	return nil
}
func (h *Handles) Pin(ctx context.Context, reader approved.Reader, expected inventory.Resource, write bool) (*Handle, error) {
	return h.pin(ctx, reader, expected, write, false)
}
func (h *Handles) pinReference(ctx context.Context, reader approved.Reader, expected inventory.Resource) (*Handle, error) {
	return h.pin(ctx, reader, expected, false, true)
}
func (h *Handles) pin(ctx context.Context, reader approved.Reader, expected inventory.Resource, write, reference bool) (*Handle, error) {
	if h.dir == "" || reader == nil {
		return nil, errors.New("RAID_HANDLES_CLOSED")
	}
	if expected.Kind != "disk" && expected.Kind != "partition" && expected.Kind != "md" {
		return nil, errors.New("RAID_SOURCE_KIND_INVALID")
	}
	if !expected.Identity.Reliable || expected.Identity.Key == "" || expected.ReadState != inventory.Fresh || (!reference && (expected.Protected || expected.ReadOnly)) {
		return nil, errors.New("RAID_SOURCE_NOT_ELIGIBLE")
	}
	for _, item := range h.items {
		if item.Resource.ID == expected.ID {
			if item.Resource.Identity.Key != expected.Identity.Key || item.Resource.CurrentPath != expected.CurrentPath {
				return nil, errors.New("RAID_PIN_ALREADY_BOUND")
			}
			return item, geometry(item.file, expected)
		}
	}
	// Up to 32 admitted disk targets can produce 32 child members and one MD.
	if len(h.items) >= 96 {
		return nil, errors.New("RAID_SOURCE_LIMIT")
	}
	flags := unix.O_RDONLY | unix.O_NOFOLLOW | unix.O_CLOEXEC
	if write {
		flags = unix.O_RDWR | unix.O_NOFOLLOW | unix.O_CLOEXEC
	}
	fd, err := unix.Open(expected.CurrentPath, flags, 0)
	if err != nil {
		return nil, err
	}
	file := os.NewFile(uintptr(fd), expected.CurrentPath)
	accepted := false
	defer func() {
		if !accepted {
			file.Close()
		}
	}()
	if err = geometry(file, expected); err != nil {
		return nil, err
	}
	current, ok := reader.Snapshot(ctx, true).Resource(expected.ID)
	if !ok || current.ReadState != inventory.Fresh || current.Identity.Key != expected.Identity.Key || !current.Identity.Reliable || current.Revision != expected.Revision || current.CurrentPath != expected.CurrentPath || !slices.Equal(current.Parents, expected.Parents) || (!reference && (current.Protected || current.ReadOnly)) {
		return nil, errors.New("RAID_SOURCE_CHANGED_AFTER_OPEN")
	}
	if err = geometry(file, current); err != nil {
		return nil, err
	}
	if reference {
		item := &Handle{Resource: expected, file: file, referenceOnly: true}
		h.items = append(h.items, item)
		accepted = true
		return item, nil
	}
	alias := filepath.Join(h.dir, "member"+strconv.Itoa(len(h.items)))
	if expected.Kind == "md" {
		alias = filepath.Join("/dev/md", "quickstart_"+h.nonce+"_"+strconv.Itoa(len(h.items)))
	}
	// A private hard link preserves the block inode independently of udev's
	// public pathname. Held descriptors preserve the kernel instance as tested
	// on the VM. Never follow a public symlink to construct an alias.
	if err = os.Link(expected.CurrentPath, alias); err != nil {
		return nil, err
	}
	var original, linked unix.Stat_t
	if err = unix.Fstat(fd, &original); err == nil {
		err = unix.Lstat(alias, &linked)
	}
	if err != nil || linked.Mode&unix.S_IFMT != unix.S_IFBLK || linked.Rdev != original.Rdev || linked.Ino != original.Ino || linked.Dev != original.Dev {
		os.Remove(alias)
		return nil, errors.New("RAID_ALIAS_CHANGED")
	}
	item := &Handle{Resource: expected, file: file, alias: alias}
	h.items = append(h.items, item)
	accepted = true
	return item, nil
}
func (h *Handle) Alias() string { return h.alias }

type boundedOutput struct{ strings.Builder }

func (b *boundedOutput) Write(data []byte) (int, error) {
	n := len(data)
	if b.Len() < 8192 {
		keep := 8192 - b.Len()
		if keep > n {
			keep = n
		}
		_, _ = b.Builder.Write(data[:keep])
	}
	return n, nil
}

// The provider passes literal argv. There is no shell parsing or command-string
// replacement, and every pinned source plus the storage lock survives in the
// child if the supervising process disappears.
func (h *Handles) Run(ctx context.Context, phase, tool string, args ...string) (string, error) {
	if h.dir == "" || len(h.items) == 0 {
		return "", errors.New("RAID_SOURCES_NOT_BOUND")
	}
	switch tool {
	case "mdadm", "parted", "dd", "mkfs.ext4", "partprobe":
	case "/etc/init.d/mdadm":
		if len(args) != 1 || args[0] != "restart" {
			return "", errors.New("RAID_SERVICE_ACTION_NOT_APPROVED")
		}
	default:
		return "", errors.New("RAID_TOOL_NOT_ALLOWED")
	}
	var output string
	err := lease.Run(ctx, phase, func() error {
		cmd := exec.CommandContext(ctx, tool, args...)
		lease.Attach(ctx, cmd)
		for _, item := range h.items {
			cmd.ExtraFiles = append(cmd.ExtraFiles, item.file)
		}
		out := &boundedOutput{}
		cmd.Stdout = out
		cmd.Stderr = out
		err := cmd.Run()
		output = strings.TrimSpace(out.String())
		if err != nil {
			return fmt.Errorf("%s: %w; %s", phase, err, output)
		}
		return nil
	})
	return output, err
}
