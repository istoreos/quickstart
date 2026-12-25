// Package attention owns durable storage alerts, aliases and notification delivery.
// It observes storage facts; it never changes a disk or an owning application's volumes.
package attention

import (
	"context"
	"time"

	"github.com/istoreos/quickstart/backend/modules/storage/execution"
	"github.com/istoreos/quickstart/backend/modules/storage/inventory"
)

const StatePath = "/etc/quickstart/storage/attention.json"

type Binding struct {
	ID       string `json:"id"`
	Identity string `json:"identity"`
}
type Signal struct {
	Binding       Binding
	Kind          string
	Known, Active bool
	Message       string
}
type Observation struct {
	Snapshot          inventory.Snapshot
	Signals           []Signal
	Partial           bool
	RetiredImages     map[string]string
	BackupCorrections []BackupCorrection
}
type Source interface {
	Observe(context.Context) (Observation, error)
}
type Event struct {
	ID          string     `json:"id"`
	Binding     Binding    `json:"binding"`
	Kind        string     `json:"kind"`
	Message     string     `json:"message"`
	Active      bool       `json:"active"`
	Read        bool       `json:"read"`
	Occurrence  uint64     `json:"occurrence"`
	FirstAt     time.Time  `json:"firstAt"`
	ChangedAt   time.Time  `json:"changedAt"`
	RecoveredAt *time.Time `json:"recoveredAt,omitempty"`
	Resolution  string     `json:"resolution,omitempty"`
}
type Alias struct {
	Binding Binding `json:"binding"`
	Name    string  `json:"name"`
}
type Channel struct {
	Enabled bool   `json:"enabled"`
	URL     string `json:"url"`
	Secret  string `json:"secret"`
}

// ChannelView never reveals a destination path or credential to a read-only role.
type ChannelView struct {
	Enabled     bool   `json:"enabled"`
	Configured  bool   `json:"configured"`
	HasSecret   bool   `json:"hasSecret"`
	Destination string `json:"destination"`
}
type ChannelUpdate struct {
	Enabled     bool   `json:"enabled"`
	URL         string `json:"url"`
	Secret      string `json:"secret"`
	ClearSecret bool   `json:"clearSecret"`
}
type Delivery struct {
	ID            string    `json:"id"`
	EventID       string    `json:"eventId"`
	Occurrence    uint64    `json:"occurrence"`
	Transition    string    `json:"transition"`
	State         string    `json:"state"` // pending, sending, unknown, failed, accepted, disabled
	Attempts      int       `json:"attempts"`
	RoundAttempts int       `json:"roundAttempts"`
	CreatedAt     time.Time `json:"createdAt"`
	NextAt        time.Time `json:"nextAt"`
	UpdatedAt     time.Time `json:"updatedAt"`
	Message       string    `json:"message"`
}
type document struct {
	Version          int        `json:"version"`
	Salt             string     `json:"salt"`
	Channel          Channel    `json:"channel"`
	Events           []Event    `json:"events"`
	Aliases          []Alias    `json:"aliases"`
	Expected         []Binding  `json:"expected"`
	Rebuilds         []Binding  `json:"rebuilds"`
	Deliveries       []Delivery `json:"deliveries"`
	SampledAt        time.Time  `json:"sampledAt"`
	ObservationState string     `json:"observationState"`
}
type State struct {
	Version          int         `json:"version"`
	Channel          ChannelView `json:"channel"`
	Events           []Event     `json:"events"`
	Aliases          []Alias     `json:"aliases"`
	Deliveries       []Delivery  `json:"deliveries"`
	SampledAt        time.Time   `json:"sampledAt"`
	ObservationState string      `json:"observationState"`
}
type Payload struct {
	Version    int       `json:"version"`
	DeliveryID string    `json:"deliveryId"`
	EventID    string    `json:"eventId"`
	Resource   string    `json:"resource"` // salted reference; no serial, path, alias or credential
	Kind       string    `json:"kind"`
	Transition string    `json:"transition"`
	Occurrence uint64    `json:"occurrence"`
	At         time.Time `json:"at"`
}
type Sender interface {
	Send(context.Context, Channel, Payload) error
}
type Locker interface {
	WithHostLease(context.Context, func(context.Context) error) error
}
type TaskReader interface {
	List() ([]execution.Task, error)
}

// BackupCorrection only covers alerts activated after an acknowledged uncertain task.
type BackupCorrection struct {
	Binding
	NotBefore time.Time
}
