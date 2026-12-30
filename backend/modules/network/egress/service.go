package egress

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
)

type Runner interface {
	Run(context.Context, string, ...string) ([]byte, error)
}
type systemRunner struct{}

func (systemRunner) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	return exec.CommandContext(ctx, name, args...).CombinedOutput()
}

type Service struct {
	mu          sync.Mutex
	Reader      CatalogReader
	StatePath   string
	IncludePath string
	Runner      Runner
}

type Status struct {
	Catalog      Catalog       `json:"catalog"`
	State        State         `json:"state"`
	Observations []Observation `json:"observations"`
}

type Observation struct {
	NetworkID   string `json:"networkId"`
	MAC         string `json:"macAddress"`
	SourceIP    string `json:"sourceIp,omitempty"`
	WANID       string `json:"wanId"`
	State       string `json:"state"` // blocked, pending, route_installed, traffic_observed
	Reason      string `json:"reason,omitempty"`
	MarkPackets uint64 `json:"markPackets"` // since the last firewall4 reload
}

type Applied struct {
	Status  Status `json:"status"`
	Changed bool   `json:"changed"`
}

func (s *Service) paths() (string, string) {
	state := s.StatePath
	include := s.IncludePath
	if state == "" {
		state = "/etc/quickstart/egress-policies.json"
	}
	if include == "" {
		include = "/etc/nftables.d/95-quickstart-egress.nft"
	}
	return state, include
}

func (s *Service) runner() Runner {
	if s.Runner != nil {
		return s.Runner
	}
	return systemRunner{}
}

func (s *Service) read(ctx context.Context) (Status, error) {
	path, _ := s.paths()
	state, err := readState(path)
	if err != nil {
		return Status{}, err
	}
	catalog, err := s.Reader.Read(ctx)
	if err != nil {
		return Status{}, err
	}
	catalog.SetVersion(state)
	status := Status{Catalog: catalog, State: state, Observations: []Observation{}}
	status.Observations = s.observe(ctx, status)
	return status, nil
}

func (s *Service) Read(ctx context.Context) (Status, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.read(ctx)
}

func (s *Service) Plan(ctx context.Context, change Change) (Plan, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	status, err := s.read(ctx)
	if err != nil {
		return Plan{}, err
	}
	return plan(status, change)
}

func plan(status Status, change Change) (Plan, error) {
	mac, err := normalizedMAC(change.MAC)
	if err != nil || !validID(change.NetworkID) {
		return Plan{}, ErrUnsupported
	}
	if change.ExpectedVersion != status.Catalog.Version {
		return Plan{}, ErrConflict
	}
	if (change.SourceIP == "") != (change.AppID == "") {
		return Plan{}, ErrUnsupported
	}
	if change.SourceIP != "" {
		owned := false
		for _, reserved := range status.State.Reservations {
			if reserved.NetworkID == change.NetworkID && reserved.MAC == mac && reserved.AppID == change.AppID && reserved.SourceIP == change.SourceIP {
				owned = true
			}
		}
		if !owned {
			return Plan{}, ErrUnsupported
		}
	}
	result := Plan{Version: status.Catalog.Version, NetworkID: change.NetworkID, MAC: mac, AppID: change.AppID, SourceIP: change.SourceIP, TargetWANID: change.WANID, TargetGateway: change.Gateway, IPv4Coverage: "system_default", IPv6Coverage: "system_default", RequiresReconnect: false}
	for _, existing := range status.State.Policies {
		if existing.MAC == mac && existing.NetworkID != change.NetworkID {
			return Plan{}, ErrUnsupported
		}
		if change.SourceIP != "" && existing.SourceIP == change.SourceIP && existing.MAC != mac {
			return Plan{}, ErrUnsupported
		}
		if existing.MAC == mac && existing.SourceIP == change.SourceIP {
			result.CurrentWANID = existing.WANID
			result.CurrentGateway = existing.Gateway
		}
	}
	if change.WANID == "" {
		if change.Gateway != "" {
			return Plan{}, ErrUnsupported
		}
		result.CanApply = true
		return result, nil
	}
	if !validID(change.WANID) {
		return Plan{}, ErrUnsupported
	}
	policy := Policy{NetworkID: change.NetworkID, MAC: mac, WANID: change.WANID, SourceIP: change.SourceIP, Gateway: change.Gateway, Slot: 1}
	if err := status.Catalog.Validate(policy); err != nil {
		result.Reason = "wan_or_lan_unavailable"
		return result, nil
	}
	result.CanApply = true
	result.IPv4Coverage = "fixed_wan"
	result.IPv6Coverage = "blocked"
	if change.SourceIP != "" {
		result.IPv6Coverage = "guest_block_required"
	}
	result.RequiresReconnect = result.CurrentWANID != change.WANID || result.CurrentGateway != change.Gateway
	return result, nil
}

func (s *Service) Apply(ctx context.Context, change Change) (Applied, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var result Applied
	err := s.withLock(func() error {
		var applyErr error
		result, applyErr = s.applyLocked(ctx, change)
		return applyErr
	})
	return result, err
}

func (s *Service) applyLocked(ctx context.Context, change Change) (Applied, error) {
	status, err := s.read(ctx)
	if err != nil {
		return Applied{}, err
	}
	if change.IdempotencyKey == "" || len(change.IdempotencyKey) > 128 {
		return Applied{}, ErrUnsupported
	}
	digest := changeDigest(change)
	if status.State.LastKey == change.IdempotencyKey {
		if status.State.LastDigest != digest {
			return Applied{}, ErrConflict
		}
		if status.State.Blocked {
			status, err = s.finishPending(ctx, status)
			if err != nil {
				return Applied{}, err
			}
			return Applied{Status: status, Changed: true}, nil
		}
		return Applied{Status: status, Changed: false}, nil
	}
	if status.State.Blocked {
		status, err = s.finishPending(ctx, status)
		if err != nil {
			return Applied{}, err
		}
	}
	preview, err := plan(status, change)
	if err != nil {
		return Applied{}, err
	}
	if !preview.CanApply {
		return Applied{}, ErrUnsupported
	}
	next := status.State
	next.Policies = append([]Policy{}, status.State.Policies...)
	index := -1
	for i, policy := range next.Policies {
		if policy.NetworkID == preview.NetworkID && policy.MAC == preview.MAC && policy.SourceIP == preview.SourceIP {
			index = i
			break
		}
	}
	if preview.TargetWANID == preview.CurrentWANID && preview.TargetGateway == preview.CurrentGateway {
		return Applied{Status: status, Changed: false}, nil
	}
	old := Policy{}
	if index >= 0 {
		old = next.Policies[index]
		next.Policies = append(next.Policies[:index], next.Policies[index+1:]...)
	}
	if change.WANID != "" {
		slot := old.Slot
		if slot == 0 {
			slot = freeSlot(next.Policies)
		}
		if slot == 0 {
			return Applied{}, ErrUnsupported
		}
		next.Policies = append(next.Policies, Policy{NetworkID: preview.NetworkID, MAC: preview.MAC, WANID: change.WANID, SourceIP: change.SourceIP, Gateway: change.Gateway, Slot: slot})
	} else if old.Slot != 0 {
		next.RetiredSlots = append(next.RetiredSlots, old.Slot)
		next.RetiringPolicies = append(next.RetiringPolicies, old)
	}
	next.Policies = sortedPolicies(next.Policies)
	if next.Policies == nil {
		next.Policies = []Policy{}
	}
	next.LastKey, next.LastDigest, next.Blocked = change.IdempotencyKey, digest, true
	statePath, _ := s.paths()
	// Guard both the old and new source before changing durable intent. If
	// firewall4 rejects the include, the previous intent and rules remain.
	blocking := withRetiringPolicies(next)
	if err := s.firewall(ctx, RenderFirewall(status.Catalog, blocking, true)); err != nil {
		return Applied{}, err
	}
	if change.SourceIP != "" {
		if err := s.drainRouterConnections(ctx, change.SourceIP); err != nil {
			// The old route is still authoritative. Restore its filter when a
			// conntrack drain cannot be verified; a failed restoration leaves
			// the temporary block in place rather than opening a new exit.
			_ = s.firewall(ctx, RenderFirewall(status.Catalog, withRetiringPolicies(status.State), status.State.Blocked))
			return Applied{}, err
		}
	}
	if err := writeAtomic(statePath, next); err != nil {
		_ = s.firewall(ctx, RenderFirewall(status.Catalog, withRetiringPolicies(status.State), status.State.Blocked))
		return Applied{}, err
	}
	if err := s.routes(ctx, status.Catalog, next); err != nil {
		return Applied{}, err
	}
	if err := s.installHotplug(); err != nil {
		return Applied{}, err
	}
	if err := s.firewall(ctx, RenderFirewall(status.Catalog, next, false)); err != nil {
		return Applied{}, err
	}
	completed := next
	completed.Blocked = false
	completed.RetiredSlots = nil
	completed.RetiringPolicies = nil
	if err := writeAtomic(statePath, completed); err != nil {
		_ = s.firewall(ctx, RenderFirewall(status.Catalog, withRetiringPolicies(next), true))
		return Applied{}, err
	}
	status.State = completed
	status.Catalog.SetVersion(completed)
	status.Observations = s.observe(ctx, status)
	return Applied{Status: status, Changed: true}, nil
}

func freeSlot(policies []Policy) int {
	used := map[int]bool{}
	for _, policy := range policies {
		used[policy.Slot] = true
	}
	for slot := 1; slot <= 64; slot++ {
		if !used[slot] {
			return slot
		}
	}
	return 0
}

// Keep a removed source blocked until its rule and conntrack cleanup finish.
func withRetiringPolicies(state State) State {
	state.Policies = append(append([]Policy(nil), state.Policies...), state.RetiringPolicies...)
	return state
}

func changeDigest(change Change) string {
	bytes, _ := json.Marshal(struct{ NetworkID, MAC, AppID, WANID, SourceIP, Gateway string }{change.NetworkID, strings.ToLower(change.MAC), change.AppID, change.WANID, change.SourceIP, change.Gateway})
	sum := sha256.Sum256(bytes)
	return hex.EncodeToString(sum[:])
}

func readState(path string) (State, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return State{Policies: []Policy{}}, nil
	}
	if err != nil {
		return State{}, err
	}
	var state State
	if err := json.Unmarshal(data, &state); err != nil {
		return State{}, err
	}
	keys := map[string]bool{}
	macNetworks := map[string]string{}
	sources := map[string]string{}
	slots := map[int]bool{}
	for _, policy := range state.Policies {
		mac, err := normalizedMAC(policy.MAC)
		if err != nil || mac != policy.MAC || !validID(policy.NetworkID) || !validID(policy.WANID) || policy.Slot < 1 || policy.Slot > 64 || keys[policyKey(policy.NetworkID, mac, policy.SourceIP)] || (macNetworks[mac] != "" && macNetworks[mac] != policy.NetworkID) || slots[policy.Slot] {
			return State{}, fmt.Errorf("invalid saved egress policy")
		}
		for _, value := range []string{policy.SourceIP, policy.Gateway} {
			if value != "" {
				ip, err := netip.ParseAddr(value)
				if err != nil || !ip.Is4() || ip.String() != value {
					return State{}, fmt.Errorf("invalid saved egress address")
				}
			}
		}
		if policy.Gateway != "" && policy.SourceIP == "" {
			return State{}, fmt.Errorf("saved gateway has no app identity")
		}
		if policy.SourceIP != "" && sources[policy.SourceIP] != "" && sources[policy.SourceIP] != mac {
			return State{}, fmt.Errorf("duplicate saved app identity")
		}
		keys[policyKey(policy.NetworkID, mac, policy.SourceIP)], slots[policy.Slot] = true, true
		macNetworks[mac] = policy.NetworkID
		if policy.SourceIP != "" {
			sources[policy.SourceIP] = mac
		}
	}
	reservationKeys := map[string]bool{}
	reservationIPs := map[string]bool{}
	for _, reservation := range state.Reservations {
		mac, err := normalizedMAC(reservation.MAC)
		key := reservation.NetworkID + "/" + mac + "/" + reservation.AppID
		ip, ipErr := netip.ParseAddr(reservation.SourceIP)
		if err != nil || mac != reservation.MAC || !validID(reservation.NetworkID) || !validIdentifier(reservation.AppID, 128) || ipErr != nil || !ip.Is4() || ip.String() != reservation.SourceIP || reservationKeys[key] || reservationIPs[reservation.SourceIP] {
			return State{}, fmt.Errorf("invalid saved app address reservation")
		}
		reservationKeys[key], reservationIPs[reservation.SourceIP] = true, true
	}
	for _, slot := range state.RetiredSlots {
		if slot < 1 || slot > 64 {
			return State{}, fmt.Errorf("invalid retired egress slot")
		}
	}
	// Older interrupted removals saved only a slot, so their source cannot
	// safely be reconstructed. Leave the existing firewall guard untouched.
	if len(state.RetiredSlots) != len(state.RetiringPolicies) {
		return State{}, fmt.Errorf("incomplete retiring egress journal")
	}
	for _, policy := range state.RetiringPolicies {
		mac, err := normalizedMAC(policy.MAC)
		if err != nil || mac != policy.MAC || !validID(policy.NetworkID) || !validID(policy.WANID) || policy.Slot < 1 || policy.Slot > 64 {
			return State{}, fmt.Errorf("invalid retiring egress policy")
		}
		for _, value := range []string{policy.SourceIP, policy.Gateway} {
			if value != "" {
				ip, err := netip.ParseAddr(value)
				if err != nil || !ip.Is4() || ip.String() != value {
					return State{}, fmt.Errorf("invalid retiring egress address")
				}
			}
		}
		found := false
		for _, slot := range state.RetiredSlots {
			found = found || slot == policy.Slot
		}
		if !found || !state.Blocked {
			return State{}, fmt.Errorf("invalid retiring egress journal")
		}
	}
	if state.Policies == nil {
		state.Policies = []Policy{}
	}
	return state, nil
}

func writeAtomic(path string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return writeBytesAtomic(path, data)
}

func writeBytesAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".qs-egress-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if err := file.Chmod(0600); err != nil {
		file.Close()
		return err
	}
	if _, err := file.Write(data); err != nil {
		file.Close()
		return err
	}
	if err := file.Sync(); err != nil {
		file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}
