package mdadmconfig

import (
	"context"
	"slices"
	"strings"
	"time"
)

// Discovery deliberately exposes only read methods. It cannot save, assemble,
// enable or restart anything; failed sources remain distinct from empty data.
type DiscoveryStore interface {
	Current(context.Context) ([]Array, error)
	Scan(context.Context) (string, error)
	DiscoverMemberUUIDs(context.Context) (string, error)
}
type DiscoverySource[T any] struct {
	State string `json:"state"`
	Data  []T    `json:"data"`
	Error string `json:"error,omitempty"`
}
type Discovery struct {
	SampledAt  time.Time               `json:"sampledAt"`
	Configured DiscoverySource[Array]  `json:"configured"`
	Active     DiscoverySource[Array]  `json:"active"`
	Members    DiscoverySource[string] `json:"members"`
}

func discoverySource[T any](data []T, err error) DiscoverySource[T] {
	if err != nil {
		return DiscoverySource[T]{State: "failed", Data: []T{}, Error: err.Error()}
	}
	if data == nil {
		data = []T{}
	}
	return DiscoverySource[T]{State: "fresh", Data: data}
}
func Discover(ctx context.Context, store DiscoveryStore) Discovery {
	current, currentErr := store.Current(ctx)
	raw, scanErr := store.Scan(ctx)
	active := []Array{}
	if scanErr == nil {
		active, scanErr = ParseScan(raw)
	}
	rawMembers, memberErr := store.DiscoverMemberUUIDs(ctx)
	members := []string{}
	if memberErr == nil {
		for _, rawUUID := range strings.Fields(rawMembers) {
			uuid, err := NormalizeUUID(rawUUID)
			if err != nil {
				memberErr = err
				break
			}
			if !slices.Contains(members, uuid) {
				members = append(members, uuid)
			}
		}
	}
	return Discovery{SampledAt: time.Now().UTC(), Configured: discoverySource(current, currentErr), Active: discoverySource(active, scanErr), Members: discoverySource(members, memberErr)}
}
