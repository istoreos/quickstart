// Package sandboxboot owns the fixed pre-root seam. It has no general mount,
// command or path API exposed to HTTP callers.
package sandboxboot

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/storage/appmount"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"golang.org/x/sys/unix"
)

const ManifestPath = "/usr/share/quickstart/root-sandbox.json"
const GuardPath = "/usr/libexec/quickstart-storage-guard"
const BackendPath = "/usr/sbin/quickstart"
const BaseControl = "/overlay/upper/etc/quickstart/storage"
const Stage = "/tmp/extroot/overlay"

type Firmware struct {
	Version  int               `json:"version"`
	Protocol string            `json:"protocol"`
	Kernel   string            `json:"kernel"`
	Files    map[string]string `json:"files"`
}

var digestPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)
var firmwareFiles = []string{"/usr/sbin/mount_root", GuardPath, "/usr/sbin/thin_check", "/sbin/lvm", "/sbin/dmsetup", "/usr/bin/lsblk", "/lib/preinit/80_lvm2"}
var firmwareFilesV6 = []string{"/usr/sbin/mount_root", BackendPath, "/usr/sbin/thin_check", "/sbin/lvm", "/sbin/dmsetup", "/usr/bin/lsblk", "/lib/preinit/80_lvm2"}

func (f Firmware) files() []string {
	if f.Version == 6 {
		return firmwareFilesV6
	}
	return firmwareFiles
}

func (f Firmware) Validate() error {
	if (f.Version < 1 || f.Version > 6) || f.Protocol != ownership.SandboxProtocol || f.Kernel == "" || len(f.Kernel) > 128 || strings.ContainsAny(f.Kernel, "/\x00\r\n") || len(f.Files) != len(f.files()) {
		return errors.New("SANDBOX_FIRMWARE_INVALID")
	}
	for _, path := range f.files() {
		if !digestPattern.MatchString(f.Files[path]) {
			return errors.New("SANDBOX_FIRMWARE_FILES_INVALID")
		}
	}
	return nil
}

// Version two binds a guard with the external restore-intent boot gate.
// Version one remains valid for existing enable/create/delete installations.
func (f Firmware) RootRestoreCapable() bool { return f.Validate() == nil && f.Version >= 2 }

// A new version-three immutable artifact is required for offline upper/work
// reset. Runtime updates cannot retroactively grant it to v1/v2 installations.
func (f Firmware) RootResetCapable() bool { return f.Validate() == nil && f.Version >= 3 }

// Version four checks the signed independent mount configuration before the
// first unlink. A runtime backend cannot grant that guarantee to old v3 ROMs.
func (f Firmware) RootResetConfigCapable() bool { return f.Validate() == nil && f.Version >= 4 }

// Only a new immutable v5 artifact may own writes to the mutable base upper.
func (f Firmware) RootCommitCapable() bool { return f.Validate() == nil && f.Version >= 5 }

func DecodeFirmware(raw []byte) (Firmware, error) {
	var f Firmware
	if len(raw) > 16384 {
		return f, errors.New("SANDBOX_FIRMWARE_TOO_LARGE")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(&f); err != nil {
		return f, err
	}
	if d.Decode(new(any)) != io.EOF {
		return f, errors.New("SANDBOX_FIRMWARE_INVALID")
	}
	return f, f.Validate()
}
func (f Firmware) ID() string {
	raw, _ := json.Marshal(f)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// Audit reads immutable firmware, never the runtime upper's replacement files.
// root is only '/' during pre-root or '/rom' after pivot; tests audit a fixture
// through auditFiles instead of weakening this immutable-mount requirement.
func Audit(early bool) (Firmware, error) {
	if os.Geteuid() != 0 {
		return Firmware{}, errors.New("SANDBOX_ROOT_REQUIRED")
	}
	root := "/rom"
	if early {
		root = "/"
	}
	var fs unix.Statfs_t
	if err := unix.Statfs(root, &fs); err != nil {
		return Firmware{}, err
	}
	if fs.Type != unix.SQUASHFS_MAGIC || fs.Flags&unix.ST_RDONLY == 0 {
		return Firmware{}, errors.New("SANDBOX_FIRMWARE_NOT_IMMUTABLE")
	}
	kernel, err := os.ReadFile("/proc/sys/kernel/osrelease")
	if err != nil {
		return Firmware{}, err
	}
	return auditFiles(root, strings.TrimSpace(string(kernel)))
}
func auditFiles(root, kernel string) (Firmware, error) {
	raw, err := readFirmwareFile(root, ManifestPath, 16384)
	if err != nil {
		return Firmware{}, err
	}
	f, err := DecodeFirmware(raw)
	if err != nil {
		return f, err
	}
	if kernel != f.Kernel {
		return f, errors.New("SANDBOX_FIRMWARE_KERNEL_CHANGED")
	}
	for _, path := range f.files() {
		raw, err = readFirmwareFile(root, path, 64*1024*1024)
		if err != nil {
			return f, err
		}
		sum := sha256.Sum256(raw)
		if hex.EncodeToString(sum[:]) != f.Files[path] {
			return f, errors.New("SANDBOX_FIRMWARE_FILE_CHANGED: " + path)
		}
	}
	return f, nil
}
func readFirmwareFile(root, path string, limit int64) ([]byte, error) {
	parent, err := appmount.Open(filepath.Join(root, filepath.Dir(path)), false)
	if err != nil {
		return nil, err
	}
	defer parent.Close()
	fd, err := unix.Openat(int(parent.Fd()), filepath.Base(path), unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	file := os.NewFile(uintptr(fd), path)
	defer file.Close()
	var st unix.Stat_t
	if err = unix.Fstat(fd, &st); err != nil {
		return nil, err
	}
	if st.Uid != uint32(os.Geteuid()) || st.Mode&unix.S_IFMT != unix.S_IFREG || st.Mode&0022 != 0 || st.Size > limit {
		return nil, errors.New("SANDBOX_FIRMWARE_FILE_UNTRUSTED")
	}
	raw, err := io.ReadAll(io.LimitReader(file, limit+1))
	if int64(len(raw)) > limit {
		return nil, errors.New("SANDBOX_FIRMWARE_FILE_TOO_LARGE")
	}
	return raw, err
}
