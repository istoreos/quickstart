package ext4

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
	"unsafe"

	"github.com/istoreos/quickstart/backend/modules/storage/blockprobe"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"golang.org/x/sys/unix"
)

type mbrReader interface {
	MBR(context.Context, inventory.Resource) (MBR, error)
}

// A rebuild proof permits only the reviewed slot deletion or initialization
// after every original slot has disappeared. Formatting stays GPT-only.
func validateMBRCommand(ctx context.Context, tool string, intent BlockIntent, args []string) error {
	proof := intent.Request.MBRRebuild
	if proof == nil && intent.MBRDigest == "" {
		return nil
	}
	invalid := errors.New("MBR_COMMAND_SCOPE_INVALID")
	if proof == nil || intent.MBRDigest == "" || proof.Digest != intent.MBRDigest || intent.GPTDigest != "" || ctx.Value(editorExecutionKey{}) != true || intent.Request.Action != "ordinary-editor-layout" || intent.Source.Kind != "disk" || intent.Source.ID != proof.DiskID || tool != "parted" || len(args) != 4 || args[0] != "--script" || args[1] != intent.Source.CurrentPath || len(intent.Request.Targets) != 1 || intent.Request.Targets[0].Mode != "erase" {
		return invalid
	}
	target := intent.Request.Targets[0].ID
	if args[2] == "mklabel" && args[3] == "gpt" && target == proof.DiskID && len(proof.Partitions) == 0 {
		return nil
	}
	claim, ok := proof.Partitions[target]
	if args[2] != "rm" || !ok || claim.Number < 1 || claim.Number > 4 || args[3] != strconv.FormatUint(uint64(claim.Number), 10) {
		return invalid
	}
	return nil
}

// MBR holds a verified read-only descriptor across both the raw-slot parser
// and libblkid's independent signature check. Neither check reopens /dev.
func (System) MBR(ctx context.Context, disk inventory.Resource) (MBR, error) {
	release, err := blockprobe.Read(ctx)
	if err != nil {
		return MBR{}, err
	}
	defer release()
	size, sector, err := geometry(disk)
	if err != nil || disk.Kind != "disk" || !disk.Identity.Reliable || disk.Identity.Key == "" {
		return MBR{}, errors.New("MBR_SOURCE_UNKNOWN")
	}
	fd, err := unix.Open(disk.CurrentPath, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return MBR{}, err
	}
	file := os.NewFile(uintptr(fd), disk.CurrentPath)
	defer file.Close()
	if err = checkMBRDescriptor(fd, disk, size, sector); err != nil {
		return MBR{}, err
	}
	table, err := readMBR(file, sector, size)
	if err != nil {
		return MBR{}, err
	}
	if err = checkMBRSignature(ctx, file, table); err != nil {
		return MBR{}, err
	}
	return readMBRFilesystems(ctx, file, table)
}

func checkMBRDescriptor(fd int, disk inventory.Resource, size, sector uint64) error {
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		return err
	}
	actual := fmt.Sprintf("%d:%d", unix.Major(uint64(st.Rdev)), unix.Minor(uint64(st.Rdev)))
	if st.Mode&unix.S_IFMT != unix.S_IFBLK || actual != disk.Details["majorMinor"] {
		return errors.New("MBR_DEVICE_CHANGED_AFTER_OPEN")
	}
	var bytes uint64
	_, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), unix.BLKGETSIZE64, uintptr(unsafe.Pointer(&bytes)))
	logical, err := unix.IoctlGetInt(fd, unix.BLKSSZGET)
	if errno != 0 || bytes != size || err != nil || logical <= 0 || uint64(logical) != sector {
		return errors.New("MBR_GEOMETRY_CHANGED_AFTER_OPEN")
	}
	if disk.Details["bootID"] != "" {
		raw, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
		if err != nil || strings.TrimSpace(string(raw)) != disk.Details["bootID"] {
			return errors.New("MBR_BOOT_CHANGED_AFTER_OPEN")
		}
	}
	if disk.Details["diskSequence"] != "" {
		var sequence uint64
		_, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), unix.BLKGETDISKSEQ, uintptr(unsafe.Pointer(&sequence)))
		if errno != 0 || strconv.FormatUint(sequence, 10) != disk.Details["diskSequence"] {
			return errors.New("MBR_INSTANCE_CHANGED_AFTER_OPEN")
		}
	}
	return nil
}

func checkMBRSignature(ctx context.Context, file *os.File, table MBR) error {
	fields, err := pinnedBlkid(ctx, file)
	if err != nil {
		return err
	}
	if fields["PTTYPE"] != "dos" || fields["TYPE"] != "" || !strings.EqualFold(fields["PTUUID"], fmt.Sprintf("%08x", table.Signature)) {
		return errors.New("MBR_SIGNATURE_CONFLICT: 分区表或整盘文件系统签名未核实")
	}
	return nil
}

func pinnedBlkid(ctx context.Context, file *os.File, extra ...string) (map[string]string, error) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	args := append([]string{"-p", "-o", "export"}, extra...)
	args = append(args, "/proc/self/fd/3")
	command := exec.CommandContext(ctx, "blkid", args...)
	command.ExtraFiles = []*os.File{file}
	raw, err := command.Output()
	if err != nil {
		return nil, errors.New("MBR_SIGNATURE_UNKNOWN: 签名有歧义或核对失败")
	}
	fields := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		key, value, ok := strings.Cut(line, "=")
		if !ok || key == "" || value == "" || fields[key] != "" {
			return nil, errors.New("MBR_SIGNATURE_UNKNOWN")
		}
		fields[key] = value
	}
	return fields, nil
}

func readMBRFilesystems(ctx context.Context, file *os.File, table MBR) (MBR, error) {
	table.Partitions = append([]MBRPartition(nil), table.Partitions...)
	for i, part := range table.Partitions {
		if part.Bounds.End < part.Bounds.Start || part.Bounds.End >= table.Total || table.Sector != 512 && table.Sector != 4096 || table.Total > uint64(^uint64(0)>>1)/table.Sector {
			return MBR{}, errors.New("MBR_PARTITION_INVALID")
		}
		fields, err := pinnedBlkid(ctx, file, "-O", strconv.FormatUint(part.Bounds.Start*table.Sector, 10), "-S", strconv.FormatUint((part.Bounds.End-part.Bounds.Start+1)*table.Sector, 10))
		if err != nil {
			return MBR{}, err
		}
		if fields["PTTYPE"] != "" || !part.filesystemMatches(fields["TYPE"]) || !dataFilesystemUUID(fields["TYPE"], fields["UUID"]) {
			return MBR{}, errors.New("MBR_FILESYSTEM_UNKNOWN: 原分区实际文件系统或UUID未核实")
		}
		table.Partitions[i].Filesystem, table.Partitions[i].UUID = fields["TYPE"], fields["UUID"]
	}
	return table, nil
}

func dataFilesystemUUID(kind, value string) bool {
	if kind == "ext4" || kind == "btrfs" {
		return uuidPattern.MatchString(value)
	}
	if kind == "vfat" || kind == "exfat" {
		if len(value) != 9 || value[4] != '-' {
			return false
		}
		value = value[:4] + value[5:]
	} else if kind != "ntfs" || len(value) != 16 {
		return false
	}
	for _, c := range value {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
			return false
		}
	}
	return true
}
