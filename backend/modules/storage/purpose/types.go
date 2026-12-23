// Package purpose owns finite non-RAID layout templates. Ordinary file storage
// remains EXT4; system applications and host storage never share a VG.
package purpose

import (
	"context"
	"errors"
	"strconv"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/ext4"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
	"github.com/istoreos/quickstart/backend/modules/storage/lvm"
	"github.com/istoreos/quickstart/backend/modules/storage/ownership"
)

type Use struct {
	Purpose   string `json:"purpose"` // files, host, apps; fixed physical order.
	Bytes     string `json:"bytes,omitempty"`
	Remaining bool   `json:"remaining,omitempty"`
}
type Draft struct {
	Kind         string `json:"kind"`
	ResourceID   string `json:"resourceId"`
	KeepExisting bool   `json:"keepExisting"`
	Uses         []Use  `json:"uses"`
	MountPoint   string `json:"mountPoint,omitempty"`
}
type Part struct {
	Purpose      string              `json:"purpose"`
	Number       uint32              `json:"number"`
	Name         string              `json:"name"`
	Bounds       ext4.Bounds         `json:"bounds"`
	Bytes        uint64              `json:"bytes,string"`
	FSUUID       string              `json:"fsUUID,omitempty"`
	Pool         ownership.Pool      `json:"pool"`
	PoolCapacity *lvm.CapacityPolicy `json:"poolCapacity,omitempty"`
}
type Parameters struct {
	Source           inventory.Resource    `json:"source"`
	Parent           inventory.Resource    `json:"parent"`
	Original         []inventory.Resource  `json:"original"`
	Usage            []inventory.UsageFact `json:"usage"`
	UsageRevision    string                `json:"usageRevision"`
	ScopeFingerprint string                `json:"scopeFingerprint"`
	Sector           uint64                `json:"sector,string"`
	Clear            ext4.Bounds           `json:"clear"`
	Before           ext4.GPT              `json:"before"`
	BeforeEntries    []byte                `json:"beforeEntries,omitempty"`
	ResetDisk        bool                  `json:"resetDisk"`
	ReplacedNumber   uint32                `json:"replacedNumber,omitempty"`
	OldUUIDs         []string              `json:"oldUUIDs"`
	MountPoint       string                `json:"mountPoint,omitempty"`
	Parts            []Part                `json:"parts"`
	Capabilities     []string              `json:"capabilities"`
}
type Preview struct {
	Plan           *execution.Plan      `json:"plan"`
	Clear          inventory.Extent     `json:"clear"`
	Metadata       []inventory.Extent   `json:"metadata"`
	Preserved      []inventory.Resource `json:"preserved"`
	Parts          []Part               `json:"parts"`
	UnusedBytes    string               `json:"unusedBytes"`
	AlignmentBytes string               `json:"alignmentBytes"`
	Steps          []string             `json:"steps"`
	BlockedReasons []inventory.Reason   `json:"blockedReasons"`
	Confirmation   string               `json:"confirmation"`
}
type Reader interface {
	Snapshot(context.Context, bool) inventory.Snapshot
}
type Blocks interface {
	GPT(context.Context, inventory.Resource) (ext4.GPT, error)
	RunBlock(context.Context, string, string, ext4.BlockIntent, ...string) error
	ClearLayoutRange(context.Context, ext4.LayoutRangeClear) error
	ClearHeader(context.Context, ext4.BlockIntent) error
	ValidateFormat(context.Context, uint64) error
	CheckMount(context.Context, ext4.MountIntent) error
	Fstab(context.Context, string, string, bool) error
}
type HostReceiver interface {
	Ready(context.Context) error
	LayoutStep(context.Context, inventory.Snapshot, string, string, string) (execution.Step, error)
}

type Service struct {
	hosts  HostReceiver
	reader Reader
	tasks  *execution.Manager
	blocks Blocks
	files  *ext4.Service
	apps   *lvm.Service
}

func New(reader Reader, tasks *execution.Manager, blocks Blocks, files *ext4.Service, apps *lvm.Service) *Service {
	return &Service{reader: reader, tasks: tasks, blocks: blocks, files: files, apps: apps}
}
func number(value string) (uint64, error) {
	n, err := strconv.ParseUint(value, 10, 64)
	if err != nil || strconv.FormatUint(n, 10) != value {
		return 0, errors.New("PURPOSE_INTEGER_INVALID: 容量和扇区必须为十进制整数字符串")
	}
	return n, nil
}
func quantity(value *string) (uint64, error) {
	if value == nil {
		return 0, errors.New("PURPOSE_CAPACITY_UNKNOWN")
	}
	return number(*value)
}
func extent(b ext4.Bounds, sector uint64) inventory.Extent {
	return inventory.Extent{StartSector: strconv.FormatUint(b.Start, 10), LengthSectors: strconv.FormatUint(b.End-b.Start+1, 10), LogicalSectorBytes: strconv.FormatUint(sector, 10)}
}
func fresh(s inventory.Snapshot, id string) bool {
	for _, source := range s.Sources {
		if source.ID == id {
			return source.ReadState == inventory.Fresh
		}
	}
	return false
}

func (m *Service) SetHostReceiver(h HostReceiver) { m.hosts = h }
