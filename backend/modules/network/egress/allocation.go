package egress

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"strconv"
	"strings"

	"github.com/digineo/go-uci"
)

// Claim is a privileged allocation request. The caller must derive MAC and
// AppID from the owned LightHost instance and its Compose project.
type Claim struct {
	NetworkID       string `json:"networkId"`
	MAC             string `json:"macAddress"`
	AppID           string `json:"appId"`
	ExpectedVersion string `json:"expectedVersion"`
}

func (s *Service) Reserve(ctx context.Context, claim Claim) (Reservation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var reserved Reservation
	err := s.withLock(func() error {
		status, err := s.read(ctx)
		if err != nil {
			return err
		}
		if status.State.Blocked || len(status.State.RetiredSlots) != 0 || len(status.State.RetiringPolicies) != 0 {
			return ErrConflict
		}
		if status.Catalog.Version != claim.ExpectedVersion {
			return ErrConflict
		}
		mac, err := normalizedMAC(claim.MAC)
		if err != nil || !validID(claim.NetworkID) || !validIdentifier(claim.AppID, 128) {
			return ErrUnsupported
		}
		var lan LAN
		for _, item := range status.Catalog.LANs {
			if item.ID == claim.NetworkID {
				lan = item
			}
		}
		if lan.ID == "" || !lan.Up || !validDevice(lan.Device) {
			return ErrUnsupported
		}
		for _, old := range status.State.Reservations {
			if old.NetworkID == claim.NetworkID && old.MAC == mac && old.AppID == claim.AppID {
				start, limit, poolErr := s.Reader.egressPool(claim.NetworkID)
				if poolErr != nil {
					return poolErr
				}
				oldIP, parseErr := netip.ParseAddr(old.SourceIP)
				if parseErr != nil || !oldIP.Is4() || int(oldIP.As4()[3]) < start || int(oldIP.As4()[3]) >= start+limit {
					return ErrConflict
				}
				occupied, checkErr := s.Reader.occupiedLANIPv4(claim.NetworkID, lan)
				if checkErr != nil {
					return checkErr
				}
				if occupied[old.SourceIP] {
					return ErrConflict
				}
				if err := s.probeLANAddress(ctx, lan.Device, old.SourceIP, mac); err != nil {
					return err
				}
				reserved = old
				return nil
			}
			if old.AppID == claim.AppID {
				return ErrConflict
			}
		}
		occupied, err := s.Reader.occupiedLANIPv4(claim.NetworkID, lan)
		if err != nil {
			return err
		}
		for _, item := range status.State.Reservations {
			occupied[item.SourceIP] = true
		}
		for _, item := range status.State.Policies {
			if item.SourceIP != "" {
				occupied[item.SourceIP] = true
			}
		}
		prefix, err := netip.ParsePrefix(lan.Prefix)
		if err != nil || !prefix.Addr().Is4() || prefix.Bits() != 24 {
			return ErrUnsupported
		}
		start, limit, err := s.Reader.egressPool(claim.NetworkID)
		if err != nil {
			return err
		}
		base := prefix.Masked().Addr().As4()
		for suffix := start; suffix < start+limit; suffix++ {
			candidate := netip.AddrFrom4([4]byte{base[0], base[1], base[2], byte(suffix)}).String()
			if occupied[candidate] {
				continue
			}
			if err := s.probeLANAddress(ctx, lan.Device, candidate, ""); err != nil {
				if errors.Is(err, ErrConflict) {
					occupied[candidate] = true
					continue
				}
				return err
			}
			reserved = Reservation{NetworkID: claim.NetworkID, MAC: mac, AppID: claim.AppID, SourceIP: candidate}
			status.State.Reservations = append(status.State.Reservations, reserved)
			path, _ := s.paths()
			return writeAtomic(path, status.State)
		}
		return ErrUnsupported
	})
	return reserved, err
}

// Release returns an address to Quickstart's pool only after its routed policy
// has been removed. This keeps deleted or reverted Compose projects from
// permanently consuming the small dedicated pool.
func (s *Service) Release(ctx context.Context, claim Claim) (Reservation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var released Reservation
	err := s.withLock(func() error {
		status, err := s.read(ctx)
		if err != nil {
			return err
		}
		if status.State.Blocked || len(status.State.RetiredSlots) != 0 || len(status.State.RetiringPolicies) != 0 {
			return ErrConflict
		}
		if status.Catalog.Version != claim.ExpectedVersion {
			return ErrConflict
		}
		mac, err := normalizedMAC(claim.MAC)
		if err != nil || !validID(claim.NetworkID) || !validIdentifier(claim.AppID, 128) {
			return ErrUnsupported
		}
		index := -1
		for i, item := range status.State.Reservations {
			if item.AppID != claim.AppID {
				continue
			}
			if item.NetworkID != claim.NetworkID || item.MAC != mac || index >= 0 {
				return ErrConflict
			}
			index, released = i, item
		}
		if index < 0 {
			return ErrConflict
		}
		for _, policy := range status.State.Policies {
			if policy.NetworkID == claim.NetworkID && policy.MAC == mac && policy.SourceIP == released.SourceIP {
				return ErrConflict
			}
		}
		// A router conntrack tuple can outlive the policy and the guest's NAT
		// rule. Do not return this IPv4 to another app while any tuple still
		// references it in either direction.
		if err := s.drainRouterConnections(ctx, released.SourceIP); err != nil {
			return err
		}
		status.State.Reservations = append(status.State.Reservations[:index], status.State.Reservations[index+1:]...)
		path, _ := s.paths()
		return writeAtomic(path, status.State)
	})
	return released, err
}

func (s *Service) drainRouterConnections(ctx context.Context, address string) error {
	for _, direction := range []string{"-s", "-d"} {
		_, _ = s.runner().Run(ctx, "/usr/sbin/conntrack", "-D", "-f", "ipv4", direction, address)
		output, err := s.runner().Run(ctx, "/usr/sbin/conntrack", "-L", "-f", "ipv4", direction, address)
		if err != nil {
			return fmt.Errorf("verify router connections for %s: %w", address, err)
		}
		if !strings.Contains(string(output), "0 flow entries have been shown.") {
			return ErrConflict
		}
	}
	return nil
}

// Quickstart owns a small default address pool at the high end of each /24.
// An administrator can expand or move it with a per-LAN egress_pool section in
// /etc/config/quickstart. DHCP ranges and known leases are excluded separately.
func (reader CatalogReader) egressPool(networkID string) (int, int, error) {
	configDir := reader.ConfigDir
	if configDir == "" {
		configDir = "/etc/config"
	}
	if _, err := os.Stat(configDir + "/quickstart"); errors.Is(err, os.ErrNotExist) {
		return 250, 5, nil
	} else if err != nil {
		return 0, 0, err
	}
	tree := uci.NewTree(configDir)
	if err := tree.LoadConfig("quickstart", true); err != nil {
		return 0, 0, err
	}
	sections, _ := tree.GetSections("quickstart", "egress_pool")
	matched := false
	start, limit := 250, 5
	for _, section := range sections {
		lan, _ := tree.GetLast("quickstart", section, "network")
		if lan != networkID {
			continue
		}
		if matched {
			return 0, 0, ErrUnsupported
		}
		matched = true
		rawStart, _ := tree.GetLast("quickstart", section, "start")
		rawLimit, _ := tree.GetLast("quickstart", section, "limit")
		var err error
		start, err = strconv.Atoi(rawStart)
		if err != nil {
			return 0, 0, ErrUnsupported
		}
		limit, err = strconv.Atoi(rawLimit)
		if err != nil || start < 2 || limit < 1 || limit > 64 || start+limit > 255 {
			return 0, 0, ErrUnsupported
		}
	}
	return start, limit, nil
}

func (reader CatalogReader) occupiedLANIPv4(networkID string, lan LAN) (map[string]bool, error) {
	configDir := reader.ConfigDir
	if configDir == "" {
		configDir = "/etc/config"
	}
	tree := uci.NewTree(configDir)
	if err := tree.LoadConfig("dhcp", true); err != nil {
		return nil, err
	}
	occupied := map[string]bool{lan.Address: true}
	sections, _ := tree.GetSections("dhcp", "dhcp")
	start, limit, found := 0, 0, false
	for _, section := range sections {
		owner, _ := tree.GetLast("dhcp", section, "interface")
		if owner != networkID {
			continue
		}
		if found {
			return nil, ErrUnsupported
		}
		found = true
		rawStart, _ := tree.GetLast("dhcp", section, "start")
		rawLimit, _ := tree.GetLast("dhcp", section, "limit")
		var err error
		start, err = strconv.Atoi(rawStart)
		if err != nil {
			return nil, ErrUnsupported
		}
		limit, err = strconv.Atoi(rawLimit)
		if err != nil || start < 0 || limit < 0 || start+limit > 255 {
			return nil, ErrUnsupported
		}
	}
	if !found {
		return nil, ErrUnsupported
	}
	prefix, err := netip.ParsePrefix(lan.Prefix)
	if err != nil || prefix.Bits() != 24 {
		return nil, ErrUnsupported
	}
	base := prefix.Masked().Addr().As4()
	for n := start; n < start+limit; n++ {
		occupied[netip.AddrFrom4([4]byte{base[0], base[1], base[2], byte(n)}).String()] = true
	}
	hosts, _ := tree.GetSections("dhcp", "host")
	for _, section := range hosts {
		value, _ := tree.GetLast("dhcp", section, "ip")
		if ip, err := netip.ParseAddr(value); err == nil && ip.Is4() {
			occupied[ip.String()] = true
		}
	}
	leasePath := reader.LeasePath
	if leasePath == "" {
		leasePath = "/tmp/dhcp.leases"
	}
	content, err := os.ReadFile(leasePath)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	for _, line := range strings.Split(string(content), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 3 {
			if ip, err := netip.ParseAddr(fields[2]); err == nil && ip.Is4() {
				occupied[ip.String()] = true
			}
		}
	}
	return occupied, nil
}

// A ping forces neighbor discovery. We reject any address with a resolved
// neighbor; a failed probe command is not treated as proof of availability.
func (s *Service) probeLANAddress(ctx context.Context, device, address, expectedMAC string) error {
	output, pingErr := s.runner().Run(ctx, "/bin/ping", "-c", "1", "-W", "1", "-I", device, address)
	if pingErr != nil {
		var exit interface{ ExitCode() int }
		probeOutput := string(output)
		noReply := (strings.Contains(probeOutput, "1 packets transmitted, 0 packets received") || strings.Contains(probeOutput, "1 packets transmitted, 0 received")) &&
			strings.Contains(probeOutput, "100% packet loss") && !strings.Contains(probeOutput, "ping:")
		if !errors.As(pingErr, &exit) || exit.ExitCode() != 1 || !noReply {
			return fmt.Errorf("probe LAN address: %w", pingErr)
		}
	}
	output, err := s.runner().Run(ctx, "/sbin/ip", "-4", "neigh", "show", "to", address, "dev", device)
	if err != nil {
		return fmt.Errorf("inspect address collision: %w", err)
	}
	owned := false
	for _, line := range strings.Split(string(output), "\n") {
		fields := strings.Fields(line)
		for i := 0; i+1 < len(fields); i++ {
			if fields[i] != "lladdr" {
				continue
			}
			mac, parseErr := normalizedMAC(fields[i+1])
			if parseErr != nil || expectedMAC == "" || mac != expectedMAC {
				return ErrConflict
			}
			owned = true
		}
	}
	if pingErr == nil && !owned {
		return ErrConflict
	}
	return nil
}
