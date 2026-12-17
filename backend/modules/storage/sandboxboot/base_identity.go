package sandboxboot

import (
	"bytes"
	"context"
	"errors"
	"os"
	"regexp"
	"strings"

	"github.com/istoreos/quickstart/backend/modules/storage/appmount"
	"github.com/istoreos/quickstart/backend/modules/storage/lease"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
	"golang.org/x/sys/unix"
)

// BaseIdentity identifies the lower content a root snapshot depends on. The
// fixed control subtrees are external authority, not part of the restored view.
// No filenames, per-file hashes or file contents cross this boundary.
type BaseIdentity struct {
	Version    int    `json:"version"`
	FirmwareID string `json:"firmwareId"`
	BaseUUID   string `json:"baseUuid"`
	Digest     string `json:"digest"`
	Objects    int    `json:"objects"`
	Bytes      uint64 `json:"bytes,string"`
}

var baseUUIDPattern = regexp.MustCompile(`^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$`)

func (b BaseIdentity) Validate() error {
	if b.Version != 1 || !digestPattern.MatchString(b.FirmwareID) || !baseUUIDPattern.MatchString(b.BaseUUID) || !digestPattern.MatchString(b.Digest) || b.Objects < 1 || b.Objects > 65536 || b.Bytes > 4<<30 {
		return errors.New("SANDBOX_BASE_IDENTITY_INVALID")
	}
	return nil
}
func (b BaseIdentity) Compatible(other BaseIdentity) bool {
	return b.Validate() == nil && other.Validate() == nil && b.FirmwareID == other.FirmwareID && b.BaseUUID == other.BaseUUID && b.Digest == other.Digest
}

func baseUpperMounts(raw []byte) error {
	unescape := strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, `\`)
	for _, line := range strings.Split(string(raw), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 10 {
			continue
		}
		target := unescape.Replace(fields[4])
		if target != "/overlay/upper" && !strings.HasPrefix(target, "/overlay/upper/") {
			continue
		}
		return errors.New("SANDBOX_BASE_NESTED_MOUNT: 基础层包含未核实的覆盖挂载")
	}
	return nil
}

// SampleBase is read-only and deliberately has no caller-chosen path. The
// owning task holds the host lease and must already be the actual running root.
// Every create/restore compares fresh samples; a firmware string alone is never
// proof that the mutable base upper still matches a saved root snapshot.
func SampleBase(ctx context.Context, root ownership.SandboxRoot) (BaseIdentity, error) {
	var result BaseIdentity
	if !lease.Held(ctx) {
		return result, errors.New("SANDBOX_BASE_HOST_LEASE_REQUIRED")
	}
	observation, err := Observe(ctx, root)
	if err != nil {
		return result, err
	}
	if root.Phase != "active" || root.ObservedBootID != observation.BootID {
		return result, errors.New("SANDBOX_BASE_ACTIVE_ROOT_REQUIRED")
	}
	return sampleActualBase(ctx, root)
}

// The tree sampler has no caller-selected directory. Admission differs between
// the already-running root and the immutable, not-yet-mounted boot owner.
func sampleActualBase(ctx context.Context, root ownership.SandboxRoot) (BaseIdentity, error) {
	var result BaseIdentity
	var rootfs unix.Statfs_t
	if unix.Statfs("/", &rootfs) != nil {
		return result, errBaseRead
	}
	fw, err := Audit(rootfs.Type == unix.SQUASHFS_MAGIC)
	if err != nil || fw.ID() != root.FirmwareID {
		return result, errors.Join(err, errBaseGeneration)
	}
	var generation []byte
	if fw.RootCommitCapable() {
		_, generation, err = (baseGenerationStore{}).load(root)
		if err != nil {
			return result, err
		}
	}
	raw, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		return result, errBaseRead
	}
	if err = baseUpperMounts(raw); err != nil {
		return result, err
	}
	upper, err := appmount.Open("/overlay/upper", false)
	if err != nil {
		return result, errBaseRead
	}
	defer upper.Close()
	base, err := appmount.Open("/overlay", false)
	if err != nil {
		return result, errBaseRead
	}
	defer base.Close()
	var before, backing unix.Stat_t
	if unix.Fstat(int(upper.Fd()), &before) != nil || unix.Fstat(int(base.Fd()), &backing) != nil || before.Dev != backing.Dev {
		return result, errBaseRead
	}
	sample, err := digestBaseTree(ctx, upper, baseTreeLimits{objects: 65536, bytes: 4 << 30, depth: 64})
	if err != nil {
		return result, err
	}
	current, err := appmount.Open("/overlay/upper", false)
	if err != nil {
		return result, errBaseChanged
	}
	defer current.Close()
	var after unix.Stat_t
	if unix.Fstat(int(current.Fd()), &after) != nil || !baseStable(before, after) {
		return result, errBaseChanged
	}
	if err = unchangedControl(&root); err != nil {
		return result, err
	}
	raw, err = os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		return result, errBaseRead
	}
	if err = baseUpperMounts(raw); err != nil {
		return result, err
	}
	result, err = baseWithGeneration(fw, root, sample, baseGenerationStore{})
	if err != nil {
		return BaseIdentity{}, err
	}
	if fw.RootCommitCapable() {
		_, actual, err := (baseGenerationStore{}).load(root)
		if err != nil || !bytes.Equal(actual, generation) {
			return BaseIdentity{}, errBaseGeneration
		}
	}
	return result, nil
}
