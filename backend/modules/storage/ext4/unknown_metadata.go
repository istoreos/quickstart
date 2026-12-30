package ext4

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"os/exec"
	"strconv"

	"github.com/istoreos/quickstart/backend/modules/storage/blockprobe"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"golang.org/x/sys/unix"
)

// ProbeUnknownMetadata returns a short digest of the exact edge bytes that
// blocked EmptyTable. A recognized signature, an actually empty device, or an
// uncertain probe cannot enter the explicit initialization flow.
func (System) ProbeUnknownMetadata(ctx context.Context, device inventory.Resource) (string, error) {
	if device.Kind != "md" && device.Kind != "disk" || device.PartitionTable != "" || device.Filesystem != "" || device.Protected || device.ReadOnly {
		return "", errors.New("UNKNOWN_INITIALIZE_DEVICE_INVALID")
	}
	release, err := blockprobe.Read(ctx)
	if err != nil {
		return "", err
	}
	defer release()
	size, _, err := geometry(device)
	if err != nil {
		return "", err
	}
	fd, err := unix.Open(device.CurrentPath, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return "", err
	}
	file := os.NewFile(uintptr(fd), device.CurrentPath)
	defer file.Close()
	var stat unix.Stat_t
	if err = unix.Fstat(fd, &stat); err != nil || stat.Mode&unix.S_IFMT != unix.S_IFBLK || strconv.FormatUint(uint64(unix.Major(uint64(stat.Rdev))), 10)+":"+strconv.FormatUint(uint64(unix.Minor(uint64(stat.Rdev))), 10) != device.Details["majorMinor"] {
		return "", errors.New("UNKNOWN_INITIALIZE_DEVICE_CHANGED")
	}
	return probeUnknownMetadataFD(ctx, file, size)
}

func probeUnknownMetadataFD(ctx context.Context, file *os.File, size uint64) (string, error) {
	if size < 32*1024*1024 || size > uint64(^uint64(0)>>1) {
		return "", errors.New("UNKNOWN_INITIALIZE_SIZE_UNSUPPORTED")
	}
	cmd := exec.CommandContext(ctx, "blkid", "-p", "-o", "export", "/proc/self/fd/3")
	cmd.ExtraFiles = []*os.File{file}
	raw, err := cmd.Output()
	var exit *exec.ExitError
	if len(raw) != 0 || !errors.As(err, &exit) || exit.ExitCode() != 2 {
		return "", errors.New("UNKNOWN_INITIALIZE_SIGNATURE_UNKNOWN: 存在已识别签名或签名探测失败")
	}
	const edge = 1024 * 1024
	data := make([]byte, 2*edge)
	if _, err = io.ReadFull(io.NewSectionReader(file, 0, edge), data[:edge]); err != nil {
		return "", err
	}
	if _, err = io.ReadFull(io.NewSectionReader(file, int64(size)-edge, edge), data[edge:]); err != nil {
		return "", err
	}
	nonzero := false
	for _, b := range data {
		if b != 0 {
			nonzero = true
			break
		}
	}
	if !nonzero {
		return "", errors.New("UNKNOWN_INITIALIZE_ALREADY_EMPTY")
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}
