// Package ext4 implements fixed ordinary-file-storage use cases. It does not
// create LVM, modify Incus volumes, or invoke RAID business operations.
package ext4

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strconv"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/writeguard"
)

type Bounds struct {
	Start uint64 `json:"start,string"`
	End   uint64 `json:"end,string"`
}
type Draft struct {
	Kind        string `json:"kind"`
	ResourceID  string `json:"resourceId"`
	MountPoint  string `json:"mountPoint,omitempty"`
	FormatOnly  bool   `json:"formatOnly,omitempty"`
	AutoMount   *bool  `json:"autoMount,omitempty"`
	Ext4Journal *bool  `json:"ext4Journal,omitempty"`
}
type Operation struct {
	EditorMBR         *writeguard.MBRRebuild        `json:"editorMBR,omitempty"`
	FilesystemBinding *writeguard.FilesystemBinding `json:"filesystemBinding,omitempty"`
	ScopeFingerprint  string                        `json:"scopeFingerprint"`
	UsageRevision     string                        `json:"usageRevision,omitempty"`
	FSUUID            string                        `json:"fsUUID,omitempty"`
	Kind              string                        `json:"kind"`
	Resource          inventory.Resource            `json:"resource"`
	Parent            inventory.Resource            `json:"parent"`
	MountPoint        string                        `json:"mountPoint,omitempty"`
	AutoMount         *bool                         `json:"autoMount,omitempty"`
	Ext4Journal       bool                          `json:"ext4Journal"`
	Bounds            Bounds                        `json:"bounds"`
	Sector            uint64                        `json:"sector,string"`
	Number            uint32                        `json:"number,omitempty"`
	GPTDigest         string                        `json:"gptDigest,omitempty"`
	OldUUIDs          []string                      `json:"oldUUIDs"`
}
type Parameters struct {
	Operations        []Operation  `json:"operations"`
	EditorPreparation *EditorScope `json:"editorPreparation,omitempty"`
	MBRPreparation    *EditorScope `json:"mbrPreparation,omitempty"`
}
type Impact struct {
	Identity   inventory.Identity `json:"identity"`
	Model      string             `json:"model"`
	ResourceID string             `json:"resourceId"`
	Name       string             `json:"name"`
	Path       string             `json:"path"`
	Effect     string             `json:"effect"`
	Range      inventory.Extent   `json:"range"`
	Metadata   []inventory.Extent `json:"metadata"`
	Preserved  []string           `json:"preserved"`
}
type Preview struct {
	Plan         execution.Plan `json:"plan"`
	Impacts      []Impact       `json:"impacts"`
	Steps        []string       `json:"steps"`
	Confirmation string         `json:"confirmation"`
}
type MountIntent struct {
	UUID          string
	Source        string
	Target        string
	ReplacedUUIDs []string
	RestoreOnly   bool
	Mounted       bool
}
type BlockIntent struct {
	Source              inventory.Resource
	Request             writeguard.Request
	Fingerprint         string
	GPTDigest           string
	UnknownDigest       string
	MBRDigest           string
	UsageRevision       string
	ClearFilesystemUUID string
}
type Provider interface {
	Run(context.Context, string, string, ...string) error
	RunBlock(context.Context, string, string, BlockIntent, ...string) error
	ValidateFormat(context.Context, uint64) error
	GPT(context.Context, inventory.Resource) (GPT, error)
	CheckMount(context.Context, MountIntent) error
	Mount(context.Context, inventory.Resource, string) error
	Unmount(context.Context, string) error
	MountFilesystem(context.Context, inventory.Resource, string, writeguard.FilesystemBinding) error
	UnmountFilesystem(context.Context, inventory.Resource, string, writeguard.FilesystemBinding) error
	Fstab(context.Context, string, string, bool) error
	CheckFstab(context.Context, string, string) error
}
type Reader interface {
	Snapshot(context.Context, bool) inventory.Snapshot
}
type Service struct {
	reader       Reader
	tasks        *execution.Manager
	provider     Provider
	mountName    func(context.Context, string) (string, error)
	editorOwners EditorOwners
}

func New(reader Reader, tasks *execution.Manager, provider Provider) *Service {
	return &Service{reader: reader, tasks: tasks, provider: provider}
}
func digest(value any) string {
	raw, _ := json.Marshal(value)
	h := sha256.Sum256(raw)
	return hex.EncodeToString(h[:])
}
func integer(value string) (uint64, error) {
	n, err := strconv.ParseUint(value, 10, 64)
	if err != nil {
		return 0, errors.New("INTEGER_INVALID: 容量或扇区必须为无符号十进制整数")
	}
	return n, nil
}
func quantity(value *string) (uint64, error) {
	if value == nil {
		return 0, errors.New("CAPACITY_UNKNOWN: 块容量尚未核实")
	}
	return integer(*value)
}
func geometry(r inventory.Resource) (uint64, uint64, error) {
	size, err := quantity(r.Capacity.BlockBytes)
	if err != nil {
		return 0, 0, err
	}
	sector, err := integer(r.Details["logicalSectorBytes"])
	if err != nil || (sector != 512 && sector != 4096) || size%sector != 0 || size/sector < 128 {
		return 0, 0, errors.New("GEOMETRY_UNSUPPORTED: 仅开放已验证的512/4096逻辑扇区组合")
	}
	return size, sector, nil
}
func extent(b Bounds, sector uint64) inventory.Extent {
	return inventory.Extent{StartSector: strconv.FormatUint(b.Start, 10), LengthSectors: strconv.FormatUint(b.End-b.Start+1, 10), LogicalSectorBytes: strconv.FormatUint(sector, 10)}
}
func aligned(start, end, sector uint64) (Bounds, error) {
	alignment := uint64(1024*1024) / sector
	if end < start || start > ^uint64(0)-(alignment-1) {
		return Bounds{}, errors.New("RANGE_INVALID")
	}
	first := (start + alignment - 1) / alignment * alignment
	if first < alignment {
		first = alignment
	}
	if end == ^uint64(0) {
		return Bounds{}, errors.New("RANGE_OVERFLOW")
	}
	lastExclusive := (end + 1) / alignment * alignment
	if lastExclusive <= first || (lastExclusive-first) < 16*1024*1024/sector {
		return Bounds{}, errors.New("RANGE_TOO_SMALL: 对齐后空间不足16 MiB")
	}
	return Bounds{first, lastExclusive - 1}, nil
}
