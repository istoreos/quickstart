// Package inventory provides a read-only storage snapshot. It never installs
// packages, activates volumes, mounts filesystems or runs recovery commands.
package inventory

import "time"

type State string

const (
	Fresh       State = "fresh"
	Stale       State = "stale"
	Unavailable State = "unavailable"
)

type Identity struct {
	Key string `json:"key"`
	// Empty scope preserves hardware/owner identity. Boot scope is valid only
	// for this observed kernel disk instance; it is not a hardware serial.
	Scope        string `json:"scope,omitempty"`
	BootID       string `json:"bootId,omitempty"`
	DiskSequence string `json:"diskSequence,omitempty"`
	Reliable     bool   `json:"reliable"`
	WWN          string `json:"wwn,omitempty"`
	Serial       string `json:"serial,omitempty"`
	UUID         string `json:"uuid,omitempty"`
	Reason       string `json:"reasonCode,omitempty"`
}
type Capacity struct {
	BlockBytes          *string  `json:"blockBytes"`
	FilesystemBytes     *string  `json:"filesystemBytes"`
	UsedBytes           *string  `json:"usedBytes"`
	AvailableBytes      *string  `json:"availableBytes"`
	MetadataUsedPercent *float64 `json:"metadataUsedPercent"`
	DataUsedPercent     *float64 `json:"dataUsedPercent"`
	VGFreeBytes         *string  `json:"vgFreeBytes"`
	Source              string   `json:"source"`
	SampledAt           string   `json:"sampledAt"`
}
type Extent struct {
	StartSector        string `json:"startSector"`
	LengthSectors      string `json:"lengthSectors"`
	LogicalSectorBytes string `json:"logicalSectorBytes"`
}
type Reason struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}
type Operation struct {
	Name    string   `json:"name"`
	Allowed bool     `json:"allowed"`
	Reasons []Reason `json:"reasons"`
}
type Consumer struct {
	ID          string `json:"id"`
	Purpose     string `json:"purpose"`
	Destination string `json:"destination,omitempty"`
}
type Resource struct {
	ID             string            `json:"id"`
	Kind           string            `json:"kind"`
	Name           string            `json:"name"`
	Parents        []string          `json:"parents"`
	Owner          string            `json:"owner"`
	CurrentPath    string            `json:"currentPath"`
	Identity       Identity          `json:"identity"`
	Revision       string            `json:"revision"`
	ReadState      State             `json:"readState"`
	Capacity       Capacity          `json:"capacity"`
	Extent         *Extent           `json:"extent"`
	Consumers      []Consumer        `json:"consumers"`
	Operations     []Operation       `json:"operations"`
	Protected      bool              `json:"protected"`
	ReadOnly       bool              `json:"readOnly"`
	Filesystem     string            `json:"filesystem,omitempty"`
	PartitionTable string            `json:"partitionTable,omitempty"`
	Model          string            `json:"model,omitempty"`
	Transport      string            `json:"transport,omitempty"`
	Mounts         []string          `json:"mounts"`
	Details        map[string]string `json:"details,omitempty"`
}
type Capability struct {
	Feature    string `json:"feature"`
	State      string `json:"state"`
	ReasonCode string `json:"reasonCode"`
	Message    string `json:"message"`
	NextAction string `json:"nextAction,omitempty"`
	SampledAt  string `json:"sampledAt"`
}
type Source struct {
	ID               string `json:"id"`
	ReadState        State  `json:"readState"`
	LastError        string `json:"lastError,omitempty"`
	SampledAt        string `json:"sampledAt"`
	LastSuccessfulAt string `json:"lastSuccessfulAt,omitempty"`
}
type Snapshot struct {
	SchemaVersion      int          `json:"schemaVersion"`
	SampledAt          string       `json:"sampledAt"`
	TopologyRevision   string       `json:"topologyRevision"`
	CapabilityRevision string       `json:"capabilityRevision"`
	ReadState          State        `json:"readState"`
	Sources            []Source     `json:"sources"`
	Capabilities       []Capability `json:"capabilities"`
	Resources          []Resource   `json:"resources"`
	UsageRevision      string       `json:"usageRevision,omitempty"`
	UsageFacts         []UsageFact  `json:"-"` // internal planning facts, cloned separately.
	RootSandboxTask    string       `json:"-"` // global ownership survives an absent LV; never inferred from resources.
}

func (s Snapshot) Resource(id string) (Resource, bool) {
	for _, r := range s.Resources {
		if r.ID == id {
			return r, true
		}
	}
	return Resource{}, false
}
func (s Snapshot) Has(feature string) bool {
	for _, c := range s.Capabilities {
		if c.Feature == feature {
			return c.State == "ready"
		}
	}
	return false
}
func timestamp() string { return time.Now().UTC().Format(time.RFC3339Nano) }
