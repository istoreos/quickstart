// Package lvm implements fixed system-owned thin storage operations. Incus and
// foreign VGs are never command targets of this module.
package lvm

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unsafe"

	"github.com/istoreos/quickstart/backend/modules/storage/ext4"
	"github.com/istoreos/quickstart/backend/modules/storage/hotplug"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"golang.org/x/sys/unix"
)

type Reader interface {
	Snapshot(context.Context, bool) inventory.Snapshot
}

// Native binds each command to a pinned PV source. The workflow supplies the
// signed-scope check, including ownership and the exact allowed transition.
type Native struct{ Reader Reader }

func (Native) BeginHotplugMasks(ctx context.Context, parents []string) (context.Context, func() error, error) {
	return (hotplug.Native{}).BeginHotplugMasks(ctx, parents)
}

func (n Native) ValidateFormat(ctx context.Context, size uint64) error {
	return (ext4.System{}).ValidateFormat(ctx, size)
}
func (n Native) GPT(ctx context.Context, r inventory.Resource) (ext4.GPT, error) {
	return (ext4.System{}).GPT(ctx, r)
}

type Session struct {
	volumeNamespace  *volumeNamespace
	poolRemovalPhase *int
	reader           Reader
	source           inventory.Resource
	file             *os.File
	dir, alias       string
	check            func(context.Context) error
	parent           *os.File
	parentSource     inventory.Resource
	gptDigest        string
}

func sourceGeometry(f *os.File, r inventory.Resource) error {
	var stat unix.Stat_t
	if err := unix.Fstat(int(f.Fd()), &stat); err != nil {
		return err
	}
	if stat.Mode&unix.S_IFMT != unix.S_IFBLK || fmt.Sprintf("%d:%d", unix.Major(uint64(stat.Rdev)), unix.Minor(uint64(stat.Rdev))) != r.Details["majorMinor"] {
		return errors.New("LVM_BLOCK_INSTANCE_CHANGED")
	}
	if r.Capacity.BlockBytes == nil {
		return errors.New("LVM_CAPACITY_UNKNOWN")
	}
	wanted, err := strconv.ParseUint(*r.Capacity.BlockBytes, 10, 64)
	if err != nil || wanted == 0 {
		return errors.New("LVM_CAPACITY_UNKNOWN")
	}
	var actual uint64
	_, _, errno := unix.Syscall(unix.SYS_IOCTL, f.Fd(), uintptr(unix.BLKGETSIZE64), uintptr(unsafe.Pointer(&actual)))
	if errno != 0 {
		return errno
	}
	if actual != wanted {
		return errors.New("LVM_SOURCE_SIZE_CHANGED")
	}
	sector, err := unix.IoctlGetInt(int(f.Fd()), unix.BLKSSZGET)
	if err != nil || strconv.Itoa(sector) != r.Details["logicalSectorBytes"] || (sector != 512 && sector != 4096) {
		return errors.New("LVM_SOURCE_SECTOR_CHANGED")
	}
	return nil
}

func (n Native) Open(ctx context.Context, source inventory.Resource, check func(context.Context) error) (Bound, error) {
	if os.Geteuid() != 0 || n.Reader == nil || check == nil {
		return nil, errors.New("LVM_NATIVE_CONTEXT_REQUIRED")
	}
	if source.Kind != "disk" && source.Kind != "partition" {
		return nil, errors.New("LVM_PV_SOURCE_REQUIRED")
	}
	if err := check(ctx); err != nil {
		return nil, err
	}
	fd, err := unix.Open(source.CurrentPath, unix.O_RDWR|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	s := &Session{reader: n.Reader, source: source, file: os.NewFile(uintptr(fd), source.CurrentPath), check: check}
	s.volumeNamespace, _ = ctx.Value(volumeNamespaceKey{}).(*volumeNamespace)
	s.poolRemovalPhase, _ = ctx.Value(poolRemovalKey{}).(*int)
	accepted := false
	defer func() {
		if !accepted {
			s.Close()
		}
	}()
	if err = s.verify(ctx); err != nil {
		return nil, err
	}
	if source.Kind == "partition" {
		if len(source.Parents) != 1 {
			return nil, errors.New("LVM_PARENT_UNKNOWN")
		}
		parent, ok := n.Reader.Snapshot(ctx, true).Resource(source.Parents[0])
		if !ok || (parent.Kind != "disk" && parent.Kind != "md") || inventory.MDLayoutIssue(parent) != "" || !parent.Identity.Reliable || parent.ReadState != inventory.Fresh || parent.PartitionTable != "gpt" {
			return nil, errors.New("LVM_PARENT_UNVERIFIED")
		}
		parentFD, e := unix.Open(parent.CurrentPath, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		if e != nil {
			return nil, e
		}
		s.parent, s.parentSource = os.NewFile(uintptr(parentFD), parent.CurrentPath), parent
		if err = sourceGeometry(s.parent, parent); err != nil {
			return nil, err
		}
		total, e := blockBytes(parent)
		if e != nil {
			return nil, e
		}
		sector, e := number(parent.Details["logicalSectorBytes"])
		if e != nil {
			return nil, e
		}
		table, e := ext4.ReadGPTFrom(s.parent, sector, total)
		if e != nil {
			return nil, e
		}
		s.gptDigest = table.Digest
	}
	var st unix.Stat_t
	if err = unix.Lstat("/dev", &st); err != nil || st.Uid != 0 || st.Mode&unix.S_IFMT != unix.S_IFDIR || st.Mode&0022 != 0 {
		return nil, errors.New("LVM_DEV_DIRECTORY_UNTRUSTED")
	}
	s.dir, err = os.MkdirTemp("/dev", "quickstart-lvm-")
	if err != nil {
		return nil, err
	}
	s.alias = filepath.Join(s.dir, "pv")
	if err = os.Link(source.CurrentPath, s.alias); err != nil {
		return nil, err
	}
	var linked, original unix.Stat_t
	if err = unix.Fstat(fd, &original); err != nil {
		return nil, err
	}
	if err = unix.Lstat(s.alias, &linked); err != nil || linked.Rdev != original.Rdev || linked.Ino != original.Ino || linked.Dev != original.Dev || linked.Mode&unix.S_IFMT != unix.S_IFBLK {
		return nil, errors.New("LVM_ALIAS_CHANGED")
	}
	if err = s.verify(ctx); err != nil {
		return nil, err
	}
	accepted = true
	return s, nil
}

func (n Native) MetadataBytes(ctx context.Context, poolBytes, chunk uint64, thins int) (uint64, error) {
	if poolBytes == 0 || chunk != chunkBytes || thins != metadataMaxThins {
		return 0, errors.New("LVM_ESTIMATE_INPUT_INVALID")
	}
	cmd := exec.CommandContext(ctx, "thin_metadata_size", "--block-size", strconv.FormatUint(chunk, 10)+"b", "--pool-size", strconv.FormatUint(poolBytes, 10)+"b", "--max-thins", strconv.Itoa(thins), "--unit", "b", "--numeric-only")
	out := &output{}
	cmd.Stdout = out
	if err := cmd.Run(); err != nil {
		return 0, fmt.Errorf("THIN_ESTIMATE_UNAVAILABLE: %w", err)
	}
	return number(strings.TrimSpace(out.String()))
}
func (s *Session) Close() {
	if s.alias != "" {
		os.Remove(s.alias)
	}
	if s.dir != "" {
		os.Remove(s.dir)
	}
	if s.file != nil {
		s.file.Close()
		s.file = nil
	}
	if s.parent != nil {
		s.parent.Close()
		s.parent = nil
	}
}
func (s *Session) verify(ctx context.Context) error {
	if s.file == nil {
		return errors.New("LVM_SESSION_CLOSED")
	}
	if err := s.check(ctx); err != nil {
		return err
	}
	r, ok := s.reader.Snapshot(ctx, true).Resource(s.source.ID)
	if !ok || r.ReadState != inventory.Fresh && !(s.poolRemovalPhase != nil && *s.poolRemovalPhase > 0 && r.ReadState == inventory.Stale) || !r.Identity.Reliable || r.Identity.Key != s.source.Identity.Key || r.CurrentPath != s.source.CurrentPath || !slices.Equal(r.Parents, s.source.Parents) || r.Protected && s.volumeNamespace == nil || r.ReadOnly || r.Owner == "incus" {
		return errors.New("LVM_SOURCE_CHANGED")
	}
	if ns := s.volumeNamespace; ns != nil {
		pv, _, _, err := poolFacts(s.reader.Snapshot(ctx, true), ns.pool)
		if err != nil || pv.ID != r.ID || pv.Identity != r.Identity {
			return errors.New("LVM_VOLUME_PV_NAMESPACE_CHANGED")
		}
	}
	if err := sourceGeometry(s.file, r); err != nil {
		return err
	}
	if s.parent != nil {
		parent, ok := s.reader.Snapshot(ctx, true).Resource(s.parentSource.ID)
		if !ok || parent.ReadState != inventory.Fresh || inventory.MDLayoutIssue(parent) != "" || !parent.Identity.Reliable || parent.Identity.Key != s.parentSource.Identity.Key || parent.CurrentPath != s.parentSource.CurrentPath || parent.Revision != s.parentSource.Revision {
			return errors.New("LVM_PARENT_CHANGED")
		}
		if err := sourceGeometry(s.parent, parent); err != nil {
			return err
		}
		total, e := blockBytes(parent)
		if e != nil {
			return e
		}
		sector, e := number(parent.Details["logicalSectorBytes"])
		if e != nil {
			return e
		}
		table, e := ext4.ReadGPTFrom(s.parent, sector, total)
		if e != nil {
			return e
		}
		if table.Digest != s.gptDigest {
			return errors.New("LVM_GPT_CHANGED")
		}
	}
	return nil
}

type output struct{ strings.Builder }

func (o *output) Write(data []byte) (int, error) {
	n := len(data)
	if o.Len() < 8192 {
		keep := min(8192-o.Len(), n)
		o.Builder.Write(data[:keep])
	}
	return n, nil
}

func (s *Session) run(ctx context.Context, phase, tool string, args ...string) (string, error) {
	return s.runWithFiles(ctx, nil, phase, tool, args...)
}
func (s *Session) runWithFiles(ctx context.Context, files []*os.File, phase, tool string, args ...string) (string, error) {
	if err := s.verify(ctx); err != nil {
		return "", err
	}
	var result string
	err := lease.Run(ctx, phase, func() error {
		// LVM closes inherited descriptors itself. A fixed waiting supervisor
		// retains the PV and host lease until LVM exits, even if this worker dies.
		// Only literal positional argv crosses this shell; no argument is parsed
		// as shell source. Once a write starts, cancellation must not kill the
		// supervisor while leaving a detached writer without its pinned source.
		argv := append([]string{"-c", `"$@"; quickstart_status=$?; exit "$quickstart_status"`, "quickstart-lvm-command", tool}, args...)
		cmd := exec.Command("/bin/sh", argv...)
		lease.Attach(ctx, cmd)
		cmd.ExtraFiles = append(cmd.ExtraFiles, s.file)
		if s.parent != nil {
			cmd.ExtraFiles = append(cmd.ExtraFiles, s.parent)
		}
		cmd.ExtraFiles = append(cmd.ExtraFiles, files...)
		out := &output{}
		cmd.Stdout = out
		cmd.Stderr = out
		err := cmd.Run()
		result = strings.TrimSpace(out.String())
		if err != nil {
			return fmt.Errorf("%s: %w; %s", phase, err, result)
		}
		return nil
	})
	return result, err
}

func validPool(p ownership.Pool) error {
	r := ownership.Registry{Version: 1, Pools: []ownership.Pool{p}, Volumes: []ownership.Volume{}}
	return r.Validate()
}
func (s *Session) CreatePV(ctx context.Context, p ownership.Pool) error {
	if err := s.poolInitializationAllowed(); err != nil {
		return err
	}
	if err := validPool(p); err != nil {
		return err
	}
	_, err := s.run(ctx, "创建专属PV", "pvcreate", "--yes", "--zero", "y", "--dataalignment", "1m", "--devices", s.alias, "--nohints", s.alias)
	return err
}
func (s *Session) CreateVG(ctx context.Context, p ownership.Pool) error {
	if err := s.poolInitializationAllowed(); err != nil {
		return err
	}
	if err := validPool(p); err != nil {
		return err
	}
	_, err := s.run(ctx, "创建系统应用VG", "vgcreate", "--yes", "--physicalextentsize", "4m", "--addtag", p.Tag, "--devices", s.alias, "--nohints", p.VGName, s.alias)
	return err
}

// Explicit sizes are generated by the server capacity policy, never percentages
// of FREE or unbounded command strings. Native reports verify the actual sizes.
func (s *Session) CreatePool(ctx context.Context, p ownership.Pool, data, metadata, chunk uint64) error {
	if err := s.poolInitializationAllowed(); err != nil {
		return err
	}
	if err := validPool(p); err != nil {
		return err
	}
	if data == 0 || metadata == 0 || chunk == 0 || data%512 != 0 || metadata%512 != 0 || chunk%1024 != 0 {
		return errors.New("LVM_POOL_GEOMETRY_INVALID")
	}
	_, err := s.run(ctx, "创建系统thin-pool", "lvcreate", "--yes", "--type", "thin-pool", "--name", p.PoolName, "--size", strconv.FormatUint(data/512, 10)+"s", "--poolmetadatasize", strconv.FormatUint(metadata/512, 10)+"s", "--chunksize", strconv.FormatUint(chunk/1024, 10)+"k", "--poolmetadataspare", "y", "--zero", "y", "--discards", "passdown", "--monitor", "n", "--addtag", p.Tag, "--devices", s.alias, "--nohints", p.VGName)
	return err
}

func (s *Session) SetFullPolicy(ctx context.Context, p ownership.Pool) error {
	if err := s.poolInitializationAllowed(); err != nil {
		return err
	}
	if err := validPool(p); err != nil {
		return err
	}
	_, err := s.run(ctx, "设置满池停止分配策略", "lvchange", "--errorwhenfull", "y", "--devices", s.alias, "--nohints", p.VGName+"/"+p.PoolName)
	return err
}

// Pool teardown runs only from the signed empty-pool workflow. The pinned PV
// alias and the workflow's phase check are revalidated before every command.
func (s *Session) DeleteThinPool(ctx context.Context, p ownership.Pool) error {
	if err := s.poolInitializationAllowed(); err != nil {
		return err
	}
	if err := validPool(p); err != nil {
		return err
	}
	_, err := s.run(ctx, "删除空的系统thin-pool", "lvremove", "--yes", "--force", "--devices", s.alias, "--nohints", p.VGName+"/"+p.PoolName)
	return err
}
func (s *Session) DeleteVG(ctx context.Context, p ownership.Pool) error {
	if err := s.poolInitializationAllowed(); err != nil {
		return err
	}
	if err := validPool(p); err != nil {
		return err
	}
	_, err := s.run(ctx, "删除系统专属VG", "vgremove", "--yes", "--force", "--devices", s.alias, "--nohints", p.VGName)
	return err
}
func (s *Session) DeletePV(ctx context.Context, p ownership.Pool) error {
	if err := s.poolInitializationAllowed(); err != nil {
		return err
	}
	if err := validPool(p); err != nil {
		return err
	}
	_, err := s.run(ctx, "移除来源PV标记", "pvremove", "--yes", "--force", "--devices", s.alias, "--nohints", s.alias)
	return err
}
