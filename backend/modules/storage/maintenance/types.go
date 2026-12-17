// Package maintenance owns SMART/MD sampling, durable schedules and finite
// maintenance jobs. Execution owns task identity, journal and host leases.
package maintenance

import (
	"context"
	"github.com/istoreos/quickstart/backend/models"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
)

const StatePath = "/etc/quickstart/storage/maintenance.json"

type Reader interface {
	Snapshot(context.Context, bool) inventory.Snapshot
}
type Binding struct {
	ID       string   `json:"id"`
	Identity string   `json:"identity"`
	Physical []string `json:"physical"`
}
type Report struct {
	SelfState           string    `json:"selfState,omitempty"`
	OfflineState        string    `json:"offlineState,omitempty"`
	HistoryFingerprint  string    `json:"historyFingerprint,omitempty"`
	BaselineFingerprint string    `json:"baselineFingerprint,omitempty"`
	ObservedRunning     bool      `json:"observedRunning,omitempty"`
	EvidenceCursor      string    `json:"evidenceCursor,omitempty"`
	EvidenceBoot        string    `json:"evidenceBoot,omitempty"`
	RequestedAction     string    `json:"requestedAction,omitempty"`
	State               string    `json:"state"`
	Message             string    `json:"message"`
	SampledAt           time.Time `json:"sampledAt"`
	ExitStatus          *int      `json:"exitStatus,omitempty"`
	Health              string    `json:"health,omitempty"`
	Action              string    `json:"action,omitempty"`
	Completed           *string   `json:"completed,omitempty"`
	Total               *string   `json:"total,omitempty"`
	MismatchSectors     *string   `json:"mismatchSectors,omitempty"`
	Degraded            *string   `json:"degraded,omitempty"`
	Details             string    `json:"details,omitempty"`
}
type Schedule struct {
	Calendar      *models.SmartConfigTask `json:"calendar,omitempty"`
	ID            string                  `json:"id"`
	Binding       Binding                 `json:"binding"`
	Action        string                  `json:"action"`
	IntervalHours int                     `json:"intervalHours"`
	NextAt        time.Time               `json:"nextAt"`
	Enabled       bool                    `json:"enabled"`
	LastTask      string                  `json:"lastTask,omitempty"`
	Deferred      string                  `json:"deferred,omitempty"`
}
type Active struct {
	Binding   Binding   `json:"binding"`
	Action    string    `json:"action"`
	Key       string    `json:"key"`
	TaskID    string    `json:"taskId"`
	StartedAt time.Time `json:"startedAt"`
	Report    Report    `json:"report"`
}
type Sample struct {
	Binding Binding `json:"binding"`
	Report  Report  `json:"report"`
}
type DevicePreference struct {
	Binding Binding `json:"binding"`
	TmpDiff int64   `json:"tmpDiff"`
	TmpMax  int64   `json:"tmpMax"`
}
type State struct {
	PendingLegacy     bool               `json:"pendingLegacy,omitempty"`
	DevicePreferences []DevicePreference `json:"devicePreferences,omitempty"`
	Version           int                `json:"version"`
	Schedules         []Schedule         `json:"schedules"`
	Active            []Active           `json:"active"`
	Samples           []Sample           `json:"samples"`
	Events            []Event            `json:"events"`
}
type Event struct {
	At         time.Time `json:"at"`
	ResourceID string    `json:"resourceId"`
	State      string    `json:"state"`
	Message    string    `json:"message"`
	TaskID     string    `json:"taskId,omitempty"`
}
type Provider interface {
	Read(context.Context, inventory.Resource) (Report, error)
	Poll(context.Context, inventory.Resource, Report) (Report, error)
	Busy(context.Context, inventory.Snapshot, Binding) error
	Start(context.Context, inventory.Resource, string) (Report, error)
}
type Preview struct {
	Binding Binding        `json:"binding"`
	Action  string         `json:"action"`
	Impact  string         `json:"impact"`
	Plan    execution.Plan `json:"plan"`
}
type Apply struct {
	Preview Preview `json:"preview"`
	Key     string  `json:"key"`
	Confirm string  `json:"confirm"`
}
