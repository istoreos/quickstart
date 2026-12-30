package egress

import (
	"context"
	"strconv"
	"strings"
)

// Observe reports kernel/firewall evidence, not an asserted public IP. NAT,
// upstream gateways and CGNAT can change the address seen by remote peers.
func (s *Service) observe(ctx context.Context, status Status) []Observation {
	result := make([]Observation, 0, len(status.State.Policies))
	if len(status.State.Policies) == 0 {
		return result
	}
	rules, ruleErr := s.output(ctx, "/sbin/ip", "-4", "rule", "show")
	firewall, firewallErr := s.output(ctx, "/usr/sbin/nft", "list", "chain", "inet", "fw4", "qs_egress_mark")
	for _, policy := range status.State.Policies {
		item := Observation{NetworkID: policy.NetworkID, MAC: policy.MAC, SourceIP: policy.SourceIP, WANID: policy.WANID, State: "pending"}
		if status.State.Blocked {
			item.State, item.Reason = "blocked", "apply_pending_or_failed"
			result = append(result, item)
			continue
		}
		if status.Catalog.Validate(policy) != nil {
			item.State, item.Reason = "blocked", "wan_or_lan_unavailable"
			result = append(result, item)
			continue
		}
		if ruleErr != nil || firewallErr != nil {
			item.Reason = "kernel_observation_unavailable"
			result = append(result, item)
			continue
		}
		wantRule := "fwmark " + mark(policy.Slot) + " lookup " + table(policy.Slot)
		ruleFound := false
		for _, line := range strings.Split(rules, "\n") {
			if strings.HasPrefix(line, table(policy.Slot)+":") && strings.Contains(line, wantRule) {
				ruleFound = true
			}
		}
		routes, routeErr := s.output(ctx, "/sbin/ip", "-4", "route", "show", "table", table(policy.Slot))
		wan := wanFor(status.Catalog, policy.WANID)
		routeFound := false
		gateway := wan.Gateway
		if policy.Gateway != "" {
			gateway = policy.Gateway
		}
		if routeErr == nil {
			for _, line := range strings.Split(routes, "\n") {
				if strings.HasPrefix(line, "default ") && strings.Contains(line, " dev "+wan.Device+" ") && strings.Contains(line, " src "+wan.Address+" ") && (gateway == "" || strings.Contains(line, " via "+gateway+" ")) {
					routeFound = true
				}
			}
		}
		markFound := false
		for _, line := range strings.Split(firewall, "\n") {
			if !strings.Contains(line, "ether saddr "+policy.MAC) || !strings.Contains(line, "meta mark set "+mark(policy.Slot)) || (policy.SourceIP != "" && !strings.Contains(line, "ip saddr "+policy.SourceIP)) {
				continue
			}
			markFound = true
			fields := strings.Fields(line)
			for i := 0; i+2 < len(fields); i++ {
				if fields[i] == "counter" && fields[i+1] == "packets" {
					item.MarkPackets, _ = strconv.ParseUint(fields[i+2], 10, 64)
					break
				}
			}
		}
		if !ruleFound || !routeFound || !markFound {
			item.Reason = "kernel_rule_or_route_missing"
		} else if item.MarkPackets > 0 {
			item.State = "traffic_observed"
		} else {
			item.State = "route_installed"
		}
		result = append(result, item)
	}
	return result
}
