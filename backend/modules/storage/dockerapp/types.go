// Package dockerapp owns the single Docker data-root handoff. It never erases
// the source or automatically rolls a started destination back to old data.
package dockerapp

import (
	"context"
	"github.com/istoreos/quickstart/backend/modules/storage/appvolume"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
)

const StatePath = "/etc/quickstart/storage/docker.json"

type Reader interface {
	Snapshot(context.Context, bool) inventory.Snapshot
}
type Draft struct {
	Kind       string `json:"kind"`           // migrate, resume. Resume always continues toward the new root.
	Mode       string `json:"mode,omitempty"` // copy (default), switch, replace; resume keeps the recorded mode.
	ResourceID string `json:"resourceId"`
	MountPoint string `json:"mountPoint,omitempty"`
	Path       string `json:"path,omitempty"`
}
type Binding = appvolume.Binding
type Runtime struct {
	Path                  string   `json:"path"`
	ConfigDigest          string   `json:"configDigest"`
	Running               bool     `json:"running"`
	LiveRestore           bool     `json:"liveRestore"`
	Driver                string   `json:"driver"`
	ContainerdSnapshotter bool     `json:"containerdSnapshotter,omitempty"`
	ContainerdRoot        string   `json:"containerdRoot,omitempty"`
	Bytes                 uint64   `json:"bytes,string"`
	BytesKnown            bool     `json:"bytesKnown"`
	Containers            int      `json:"containers"`
	ContainerIDs          []string `json:"containerIds"`
	WorkloadKnown         bool     `json:"workloadKnown"`
	WorkloadEmpty         bool     `json:"workloadEmpty"`
}
type Parameters struct {
	Kind               string   `json:"kind"`
	Mode               string   `json:"mode,omitempty"`
	Source             Binding  `json:"source"`
	Target             Binding  `json:"target"`
	Runtime            Runtime  `json:"runtime"`
	BackupPath         string   `json:"backupPath,omitempty"`
	TargetContents     string   `json:"targetContents,omitempty"`
	TargetContainerIDs []string `json:"targetContainerIds,omitempty"`
	RequiredBytes      uint64   `json:"requiredBytes,string"`
	StateDigest        string   `json:"stateDigest"`
}
type Preview struct {
	Plan           execution.Plan `json:"plan"`
	Source         Binding        `json:"source"`
	Target         Binding        `json:"target"`
	RequiredBytes  uint64         `json:"requiredBytes,string"`
	AvailableBytes *string        `json:"availableBytes"`
	Steps          []string       `json:"steps"`
	Confirmation   string         `json:"confirmation"`
	Mode           string         `json:"mode"`
	TargetContents string         `json:"targetContents"`
	BackupPath     string         `json:"backupPath,omitempty"`
}
type TargetState struct {
	Exists       bool
	Empty        bool
	DockerData   bool
	ContainerIDs []string
}
type State struct {
	ConfiguredDigest string     `json:"configuredDigest,omitempty"`
	Version          int        `json:"version"`
	Phase            string     `json:"phase"`
	Parameters       Parameters `json:"parameters"`
	UpdatedAt        string     `json:"updatedAt"`
}
type Status struct {
	CanPlan  bool     `json:"canPlan"`
	Runtime  *Runtime `json:"runtime"`
	Handoff  *State   `json:"handoff"`
	Ready    bool     `json:"ready"`
	Reason   string   `json:"reason"`
	Recovery string   `json:"recovery"`
}
type Provider interface {
	Prerequisites(context.Context) error
	CopyPrerequisites(context.Context) error
	Configuration(context.Context) (Runtime, error)
	Inspect(context.Context) (Runtime, error)
	InspectStatus(context.Context) (Runtime, error)
	Directory(context.Context, string) (string, string, uint64, error)
	Check(context.Context, Binding, bool) (*string, error)
	Prepare(context.Context, Parameters) (Binding, error)
	PrepareExisting(context.Context, Parameters) (Binding, error)
	InspectTarget(context.Context, Binding, Runtime) (TargetState, error)
	VerifyStorage(context.Context, Binding, string, bool) error
	StageTarget(context.Context, Parameters) error
	Stop(context.Context) error
	Copy(context.Context, Parameters) error
	Verify(context.Context, Parameters) error
	Switch(context.Context, Parameters) (string, error)
	Start(context.Context, Binding) error
}
type Service struct {
	reader   Reader
	tasks    *execution.Manager
	provider Provider
	store    Store
}

func effectiveMode(mode string) string {
	if mode == "" {
		return "copy"
	}
	return mode
}
func validMode(mode string) bool {
	switch effectiveMode(mode) {
	case "copy", "switch", "replace":
		return true
	}
	return false
}

func New(reader Reader, tasks *execution.Manager, provider Provider, store Store) *Service {
	return &Service{reader, tasks, provider, store}
}
