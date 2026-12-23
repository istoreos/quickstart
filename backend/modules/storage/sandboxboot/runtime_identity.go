package sandboxboot

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"

	"github.com/istoreos/quickstart/backend/modules/storage/appmount"
	"golang.org/x/sys/unix"
)

// RuntimeIdentity is independent of filesystem consistency. V1 keeps the
// historical guard hash; V2 records the single installed backend binary.
const RuntimeProtocol = "quickstart-root-runtime-v1"
const RuntimeProtocolV2 = "quickstart-root-runtime-v2"

var rootStartupName = regexp.MustCompile(`^S[0-9]{2}quickstart$`)

type RuntimeIdentity struct {
	Protocol      string `json:"protocol"`
	BackendSHA256 string `json:"backendSHA256"`
	GuardSHA256   string `json:"guardSHA256,omitempty"`
	ServiceSHA256 string `json:"serviceSHA256"`
	WebSHA256     string `json:"webSHA256"`
}

func (r RuntimeIdentity) Valid() bool {
	if r.Protocol != RuntimeProtocol && r.Protocol != RuntimeProtocolV2 {
		return false
	}
	if r.Protocol == RuntimeProtocolV2 && r.GuardSHA256 != "" {
		return false
	}
	hashes := []string{r.BackendSHA256, r.ServiceSHA256, r.WebSHA256}
	if r.Protocol == RuntimeProtocol {
		hashes = append(hashes, r.GuardSHA256)
	}
	for _, hash := range hashes {
		decoded, err := hex.DecodeString(hash)
		if err != nil || len(decoded) != 32 {
			return false
		}
	}
	return true
}

// The path seam is read-only and for trusted module/test callers. HTTP accepts
// no paths. Production always uses the fixed CurrentRuntime wrapper below.
type RuntimePaths struct{ Backend, Self, Guard, Service, Web, Startup string }

func CurrentRuntime() (RuntimeIdentity, error) {
	return InspectRuntimeFiles(RuntimePaths{Backend: BackendPath, Self: "/proc/self/exe", Service: "/etc/init.d/quickstart", Web: "/www/luci-static/quickstart/index.js", Startup: "/etc/rc.d"})
}

func runtimeFileHash(path string, executable bool) (string, error) {
	parent, e := appmount.Open(filepath.Dir(path), false)
	if e != nil {
		return "", e
	}
	defer parent.Close()
	fd, e := unix.Openat(int(parent.Fd()), filepath.Base(path), unix.O_PATH|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if e != nil {
		return "", e
	}
	pinned := os.NewFile(uintptr(fd), "runtime-file")
	defer pinned.Close()
	return hashRuntimeDescriptor(pinned, executable, false)
}

// A pinned O_PATH entry is type checked before it is opened for data I/O. FIFO,
// device and symlink nodes cannot block or redirect runtime qualification.
func hashRuntimeDescriptor(pinned *os.File, executable, overlayFlags bool) (string, error) {
	var before, after unix.Stat_t
	if unix.Fstat(int(pinned.Fd()), &before) != nil || before.Mode&unix.S_IFMT != unix.S_IFREG || before.Uid != uint32(os.Geteuid()) || before.Mode&0022 != 0 || before.Size <= 0 || before.Size > 64<<20 || executable && before.Mode&0100 == 0 {
		return "", errors.New("ROOT_RUNTIME_FILE_UNTRUSTED")
	}
	f, e := os.Open(fmt.Sprintf("/proc/self/fd/%d", pinned.Fd()))
	if e != nil {
		return "", e
	}
	defer f.Close()
	if unix.Fstat(int(f.Fd()), &after) != nil || before.Dev != after.Dev || before.Ino != after.Ino || before.Mode != after.Mode {
		return "", errors.New("ROOT_RUNTIME_FILE_CHANGED")
	}
	if overlayFlags {
		if e = transparentRuntimeDirectory(int(f.Fd())); e != nil {
			return "", e
		}
	}
	h := sha256.New()
	n, e := io.Copy(h, io.LimitReader(f, 64<<20+1))
	if e != nil {
		return "", e
	}
	if unix.Fstat(int(f.Fd()), &after) != nil || before.Dev != after.Dev || before.Ino != after.Ino || before.Size != after.Size || before.Mtim != after.Mtim || before.Ctim != after.Ctim || n != before.Size {
		return "", errors.New("ROOT_RUNTIME_FILE_CHANGED")
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func InspectRuntimeFiles(paths RuntimePaths) (RuntimeIdentity, error) {
	r := RuntimeIdentity{Protocol: RuntimeProtocolV2}
	if paths.Guard != "" {
		r.Protocol = RuntimeProtocol
	}
	var e error
	if r.BackendSHA256, e = runtimeFileHash(paths.Backend, true); e != nil {
		return r, e
	}
	// Only the kernel-owned self reference may be followed. It must match the
	// actual installed backend, rather than an older/replaced running process.
	f, e := os.Open(paths.Self)
	if e != nil {
		return r, e
	}
	h := sha256.New()
	_, e = io.Copy(h, io.LimitReader(f, 64<<20+1))
	f.Close()
	if e != nil || hex.EncodeToString(h.Sum(nil)) != r.BackendSHA256 {
		return r, errors.New("ROOT_RUNTIME_BACKEND_NOT_INSTALLED")
	}
	items := []struct {
		path       string
		target     *string
		executable bool
	}{{paths.Service, &r.ServiceSHA256, true}, {paths.Web, &r.WebSHA256, false}}
	if paths.Guard != "" {
		items = append(items, struct {
			path       string
			target     *string
			executable bool
		}{paths.Guard, &r.GuardSHA256, true})
	}
	for _, item := range items {
		if *item.target, e = runtimeFileHash(item.path, item.executable); e != nil {
			return r, e
		}
	}
	dir, e := appmount.Open(paths.Startup, false)
	if e != nil {
		return r, e
	}
	defer dir.Close()
	entries, e := dir.ReadDir(-1)
	if e != nil {
		return r, e
	}
	for _, entry := range entries {
		if !rootStartupName.MatchString(entry.Name()) {
			continue
		}
		buf := make([]byte, 256)
		size, e := unix.Readlinkat(int(dir.Fd()), entry.Name(), buf)
		if e == nil && string(buf[:size]) == "../init.d/quickstart" {
			return r, nil
		}
	}
	return r, errors.New("ROOT_RUNTIME_STARTUP_DISABLED: 管理服务未启用开机启动，恢复后无法继续核对")
}
