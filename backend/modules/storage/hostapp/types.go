// Package hostapp owns the finite QuickStart-to-LightHost handoff. Incus alone
// creates and changes the dedicated host VG; management files remain EXT4.
package hostapp

import (
	"context"
	"github.com/istoreos/quickstart/backend/modules/storage/appvolume"
	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
)

const StatePath = "/etc/quickstart/storage/lighthost.json"
const MinimumAvailableBytes = uint64(768 * 1024 * 1024) // Installed LightHost 10.3 onboarding contract.
type Reader = appvolume.Reader
type Draft struct {
	Kind       string `json:"kind"`
	ResourceID string `json:"resourceId"`
	MountPoint string `json:"mountPoint,omitempty"`
	Path       string `json:"path,omitempty"`
}
type Pool struct {
	Name     string `json:"name"`
	SourceID string `json:"sourceId"`
	Identity string `json:"identity"`
	PVUUID   string `json:"pvUUID"`
	VGUUID   string `json:"vgUUID"`
	VGName   string `json:"vgName"`
	ThinUUID string `json:"thinUUID"`
}
type State struct {
	ConfigDigest string            `json:"configDigest,omitempty"`
	OwnerKey     string            `json:"ownerKey"`
	OwnerStatus  string            `json:"ownerStatus,omitempty"`
	Intent       Parameters        `json:"intent"`
	UpdatedAt    string            `json:"updatedAt"`
	Version      int               `json:"version"`
	Phase        string            `json:"phase"`
	Management   appvolume.Binding `json:"management"`
	Pool         *Pool             `json:"pool,omitempty"`
	OperationID  string            `json:"operationId,omitempty"`
}
type PoolSource struct {
	GPTDigest     string             `json:"gptDigest,omitempty"`
	Resource      inventory.Resource `json:"resource"`
	Fingerprint   string             `json:"fingerprint"`
	UsageRevision string             `json:"usageRevision"`
}

type Parameters struct {
	ConfigDigest   string            `json:"configDigest,omitempty"`
	OwnerKey       string            `json:"ownerKey"`
	Kind           string            `json:"kind"`
	Management     appvolume.Binding `json:"management"`
	Source         *PoolSource       `json:"source,omitempty"`
	PoolName       string            `json:"poolName,omitempty"`
	PreviousDigest string            `json:"previousDigest"`
	RuntimeDigest  string            `json:"runtimeDigest"`
	ReturnTo       string            `json:"returnTo"`
}
type Preview struct {
	Plan                  execution.Plan    `json:"plan"`
	Management            appvolume.Binding `json:"management"`
	MinimumAvailableBytes uint64            `json:"minimumAvailableBytes,string"`
	AvailableBytes        *string           `json:"availableBytes"`
	Confirmation          string            `json:"confirmation"`
	Steps                 []string          `json:"steps"`
	ReturnTo              string            `json:"returnTo"`
}
type Status struct {
	State    *State `json:"state"`
	Ready    bool   `json:"ready"`
	CanPlan  bool   `json:"canPlan"`
	Reason   string `json:"reason"`
	OwnerURL string `json:"ownerURL"`
	ReturnTo string `json:"returnTo"`
}
type Provider interface {
	Installation(context.Context) error
	Configuration(context.Context) (string, error)
	CheckRegisteredConfig(context.Context, State) error
	Source(context.Context, inventory.Snapshot, inventory.Resource) (PoolSource, error)
	Prerequisites(context.Context, appvolume.Binding) (string, error)
	Check(context.Context, appvolume.Binding) (*string, error)
	Prepare(context.Context, appvolume.Binding) (appvolume.Binding, error)
	Configure(context.Context, State) (string, error)
	Start(context.Context, State) error
	Verify(context.Context, State, string, func(string, string) error) (string, error)
	OwnerReady(context.Context, State, string) (bool, error)
	CreatePool(context.Context, PoolSource, string) (Pool, error)
	CheckPool(context.Context, Pool) error
}
type Service struct {
	reader   Reader
	tasks    *execution.Manager
	provider Provider
	store    Store
}

func New(r Reader, t *execution.Manager, p Provider, s Store) *Service { return &Service{r, t, p, s} }
