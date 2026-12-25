// Package loopdisk implements fixed, journalled file-backed disk use cases.
package loopdisk

import (
	"context"
	"encoding/json"
	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/filebacking"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
)

type Reader interface {
	Snapshot(context.Context, bool) inventory.Snapshot
}
type Draft struct {
	Action     string `json:"action"`
	ID         string `json:"id,omitempty"`
	ResourceID string `json:"resourceId,omitempty"`
	MountPoint string `json:"mountPoint,omitempty"`
	Name       string `json:"name,omitempty"`
	Purpose    string `json:"purpose,omitempty"`
	Path       string `json:"path,omitempty"`
	Bytes      string `json:"bytes,omitempty"`
	Allocation string `json:"allocation,omitempty"`
	ReadOnly   bool   `json:"readOnly"`
	AutoAttach bool   `json:"autoAttach"`
}
type Parameters struct {
	Action     string            `json:"action"`
	Image      filebacking.Image `json:"image"`
	Previous   string            `json:"previous"`
	Allocation string            `json:"allocation,omitempty"`
}
type Preview struct {
	Plan         execution.Plan    `json:"plan"`
	Confirmation string            `json:"confirmation"`
	Impact       string            `json:"impact"`
	Image        filebacking.Image `json:"image"`
	Steps        []string          `json:"steps"`
}
type Item struct {
	Image          filebacking.Image `json:"image"`
	Devices        []string          `json:"devices"`
	State          string            `json:"state"`
	Reason         string            `json:"reason,omitempty"`
	Consumers      []string          `json:"consumers"`
	AllocatedBytes string            `json:"allocatedBytes,omitempty"`
	Allowed        map[string]string `json:"allowed"`
}
type Status struct {
	Items        []Item            `json:"items"`
	Capabilities map[string]string `json:"capabilities"`
	Error        string            `json:"error,omitempty"`
}
type Provider interface {
	Carrier(context.Context, inventory.Snapshot, Draft) (filebacking.Carrier, error)
	Inspect(context.Context, filebacking.Image) (Item, error)
	Validate(context.Context, inventory.Snapshot, Parameters) error
	Execute(context.Context, Parameters) (filebacking.Image, error)
	Prerequisites() error
}
type Service struct {
	reader   Reader
	tasks    *execution.Manager
	provider Provider
	store    filebacking.Store
}

func New(r Reader, m *execution.Manager, p Provider, store filebacking.Store) *Service {
	return &Service{r, m, p, store}
}
func Encode(v any) json.RawMessage { raw, _ := json.Marshal(v); return raw }
