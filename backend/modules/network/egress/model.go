package egress

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"sort"
	"strings"
)

var (
	ErrConflict    = errors.New("network changed; preview again")
	ErrUnsupported = errors.New("egress route is not eligible")
)

// WAN IDs are OpenWrt logical interface section names. The kernel device is
// observed at apply time and is never accepted from a browser request.
type WAN struct {
	ID         string   `json:"id"`
	Zone       string   `json:"zone"`
	Device     string   `json:"device"`
	Address    string   `json:"address"`
	Gateway    string   `json:"gateway"`
	Prefix     string   `json:"prefix,omitempty"`
	DNSServers []string `json:"dnsServers,omitempty"`
	State      string   `json:"state"`
	Reason     string   `json:"reason,omitempty"`
}

type LAN struct {
	ID        string   `json:"id"`
	Up        bool     `json:"up"`
	Device    string   `json:"device"`
	Zone      string   `json:"zone"`
	WANZones  []string `json:"wanZones"`
	Prefix    string   `json:"prefix,omitempty"`
	Address   string   `json:"address,omitempty"`
	PoolStart int      `json:"egressPoolStart"`
	PoolLimit int      `json:"egressPoolLimit"`
}

type Catalog struct {
	Version string `json:"version"`
	LANs    []LAN  `json:"lans"`
	WANs    []WAN  `json:"wans"`
}

type Policy struct {
	NetworkID string `json:"networkId"`
	MAC       string `json:"macAddress"`
	WANID     string `json:"wanId"`
	SourceIP  string `json:"sourceIp,omitempty"`
	Gateway   string `json:"gateway,omitempty"`
	Slot      int    `json:"slot"`
}

type State struct {
	Policies         []Policy      `json:"policies"`
	Reservations     []Reservation `json:"reservations,omitempty"`
	Blocked          bool          `json:"blocked"`
	RetiredSlots     []int         `json:"retiredSlots,omitempty"`
	RetiringPolicies []Policy      `json:"retiringPolicies,omitempty"`
	LastKey          string        `json:"lastKey,omitempty"`
	LastDigest       string        `json:"lastDigest,omitempty"`
}

// Reservation binds a stable application identity to a LAN IPv4. Source IPs
// are allocated by Quickstart, never chosen by the browser or Docker Manager.
type Reservation struct {
	NetworkID string `json:"networkId"`
	MAC       string `json:"macAddress"`
	AppID     string `json:"appId"`
	SourceIP  string `json:"sourceIp"`
}

type Change struct {
	NetworkID       string `json:"networkId"`
	MAC             string `json:"macAddress"`
	AppID           string `json:"appId,omitempty"`
	WANID           string `json:"wanId"` // empty means follow the system default
	SourceIP        string `json:"sourceIp,omitempty"`
	Gateway         string `json:"gateway,omitempty"`
	ExpectedVersion string `json:"expectedVersion"`
	IdempotencyKey  string `json:"idempotencyKey,omitempty"`
}

type Plan struct {
	Version           string `json:"version"`
	NetworkID         string `json:"networkId"`
	MAC               string `json:"macAddress"`
	SourceIP          string `json:"sourceIp,omitempty"`
	AppID             string `json:"appId,omitempty"`
	CurrentGateway    string `json:"currentGateway,omitempty"`
	TargetGateway     string `json:"targetGateway,omitempty"`
	CurrentWANID      string `json:"currentWanId,omitempty"`
	TargetWANID       string `json:"targetWanId,omitempty"`
	CanApply          bool   `json:"canApply"`
	Reason            string `json:"reason,omitempty"`
	IPv4Coverage      string `json:"ipv4Coverage"`
	IPv6Coverage      string `json:"ipv6Coverage"`
	RequiresReconnect bool   `json:"requiresReconnect"`
}

func normalizedMAC(value string) (string, error) {
	parsed, err := net.ParseMAC(value)
	if err != nil || len(parsed) != 6 {
		return "", ErrUnsupported
	}
	return strings.ToLower(parsed.String()), nil
}

func validIdentifier(value string, maximum int) bool {
	if len(value) == 0 || len(value) > maximum || strings.ContainsAny(value, " \t\r\n/\"'\\") {
		return false
	}
	for _, c := range value {
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '-' || c == '.') {
			return false
		}
	}
	return true
}

func validDevice(value string) bool { return validIdentifier(value, 15) }
func validID(value string) bool     { return validIdentifier(value, 32) }

func (catalog Catalog) Validate(policy Policy) error {
	if !validID(policy.NetworkID) || !validID(policy.WANID) || policy.Slot < 1 || policy.Slot > 64 {
		return ErrUnsupported
	}
	if _, err := normalizedMAC(policy.MAC); err != nil {
		return err
	}
	var lan *LAN
	var wan *WAN
	lans, wans := 0, 0
	for i := range catalog.LANs {
		if catalog.LANs[i].ID == policy.NetworkID {
			lan = &catalog.LANs[i]
			lans++
		}
	}
	for i := range catalog.WANs {
		if catalog.WANs[i].ID == policy.WANID {
			wan = &catalog.WANs[i]
			wans++
		}
	}
	if lan == nil || wan == nil || lans != 1 || wans != 1 || !lan.Up || wan.State != "up" || wan.Reason != "" || !validDevice(lan.Device) || !validDevice(wan.Device) {
		return ErrUnsupported
	}
	allowed := false
	for _, zone := range lan.WANZones {
		if zone == wan.Zone {
			allowed = true
		}
	}
	if !allowed || lan.Device == wan.Device {
		return ErrUnsupported
	}
	if policy.SourceIP != "" {
		ip, ipErr := netip.ParseAddr(policy.SourceIP)
		prefix, prefixErr := netip.ParsePrefix(lan.Prefix)
		if ipErr != nil || prefixErr != nil || !ip.Is4() || !prefix.Contains(ip) || ip.String() == lan.Address || ip == prefix.Masked().Addr() || isBroadcast(ip, prefix) {
			return ErrUnsupported
		}
	}
	for _, candidate := range catalog.WANs {
		if candidate.Device == lan.Device {
			return ErrUnsupported
		}
	}
	if ip, err := netip.ParseAddr(wan.Address); err != nil || !ip.Is4() {
		return ErrUnsupported
	}
	if wan.Gateway != "" {
		if ip, err := netip.ParseAddr(wan.Gateway); err != nil || !ip.Is4() {
			return ErrUnsupported
		}
	}
	if policy.Gateway != "" {
		gateway, gatewayErr := netip.ParseAddr(policy.Gateway)
		prefix, prefixErr := netip.ParsePrefix(wan.Prefix)
		if policy.SourceIP == "" || gatewayErr != nil || prefixErr != nil || !gateway.Is4() || !prefix.Contains(gateway) || gateway.String() == wan.Address || (prefix.Bits() < 31 && (gateway == prefix.Masked().Addr() || isBroadcast(gateway, prefix))) {
			return ErrUnsupported
		}
	}
	return nil
}

func (catalog *Catalog) SetVersion(state State) {
	copy := *catalog
	copy.Version = ""
	state.Blocked = false
	state.RetiredSlots = nil
	state.RetiringPolicies = nil
	state.LastKey = ""
	state.LastDigest = ""
	bytes, _ := json.Marshal(struct {
		Catalog Catalog `json:"catalog"`
		State   State   `json:"state"`
	}{copy, state})
	sum := sha256.Sum256(bytes)
	catalog.Version = hex.EncodeToString(sum[:])
}

func policyKey(network, mac, sourceIP string) string { return network + "/" + mac + "/" + sourceIP }

func isBroadcast(ip netip.Addr, prefix netip.Prefix) bool {
	if !ip.Is4() || !prefix.Addr().Is4() || prefix.Bits() >= 31 {
		return false
	}
	address, network := ip.As4(), prefix.Masked().Addr().As4()
	mask := uint32(0xffffffff) << uint(32-prefix.Bits())
	to32 := func(value [4]byte) uint32 {
		return uint32(value[0])<<24 | uint32(value[1])<<16 | uint32(value[2])<<8 | uint32(value[3])
	}
	return to32(address) == to32(network)|^mask
}

func sortedPolicies(values []Policy) []Policy {
	copy := append([]Policy(nil), values...)
	sort.Slice(copy, func(i, j int) bool {
		return policyKey(copy[i].NetworkID, copy[i].MAC, copy[i].SourceIP) < policyKey(copy[j].NetworkID, copy[j].MAC, copy[j].SourceIP)
	})
	return copy
}

func mark(slot int) string  { return fmt.Sprintf("0x4c48%04x", slot) }
func table(slot int) string { return fmt.Sprint(10400 + slot) }
