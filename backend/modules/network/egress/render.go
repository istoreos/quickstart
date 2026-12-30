package egress

import (
	"fmt"
	"sort"
	"strings"
)

// RenderFirewall produces a firewall4 table fragment. During apply, blocked
// renders are loaded first, so a missing ip rule or a WAN change cannot send
// selected traffic through a different WAN while routes are being replaced.
func RenderFirewall(catalog Catalog, state State, blocked bool) string {
	var out strings.Builder
	out.WriteString("# Managed by Quickstart. Do not edit. Host IPv6 is blocked for host fixed egress; app IPv6 requires a guest guard.\n")
	out.WriteString("chain qs_egress_mark { type filter hook prerouting priority mangle; policy accept;\n")
	internalDevices := []string{"docker0"} // OpenWrt Docker zone uses a subnet, not a network.interface binding.
	seen := map[string]bool{}
	seen["docker0"] = true
	wanDevices := map[string]bool{}
	for _, wan := range catalog.WANs {
		if validDevice(wan.Device) {
			wanDevices[wan.Device] = true
		}
	}
	for _, lan := range catalog.LANs {
		if validDevice(lan.Device) && !wanDevices[lan.Device] && !seen[lan.Device] {
			internalDevices = append(internalDevices, lan.Device)
			seen[lan.Device] = true
		}
	}
	sort.Strings(internalDevices)
	internalSet := quotedSet(internalDevices)
	appSources := map[string][]string{}
	for _, policy := range state.Policies {
		if policy.SourceIP != "" {
			appSources[policy.MAC] = append(appSources[policy.MAC], policy.SourceIP)
		}
	}
	for _, policy := range sortedPolicies(state.Policies) {
		if blocked || catalog.Validate(policy) != nil {
			continue
		}
		lan := lanFor(catalog, policy.NetworkID)
		fmt.Fprintf(&out, "iifname %q ether saddr %s %s%smeta nfproto ipv4 fib daddr oifname != %s counter meta mark set %s\n", lan.Device, policy.MAC, sourceMatch(policy), sourceExclude(policy, appSources), internalSet, mark(policy.Slot))
	}
	out.WriteString("}\nchain qs_egress_guard { type filter hook forward priority -1; policy accept;\n")
	for _, policy := range sortedPolicies(state.Policies) {
		mac, err := normalizedMAC(policy.MAC)
		if err != nil {
			continue
		}
		if policy.SourceIP == "" {
			fmt.Fprintf(&out, "ether saddr %s meta nfproto ipv6 counter drop\n", mac)
		}
		if blocked || catalog.Validate(policy) != nil {
			fmt.Fprintf(&out, "ether saddr %s %s%smeta nfproto ipv4 counter drop\n", mac, sourceMatch(policy), sourceExclude(policy, appSources))
			continue
		}
		wan := wanFor(catalog, policy.WANID)
		fmt.Fprintf(&out, "ether saddr %s %s%smeta nfproto ipv4 oifname != %q oifname != %s counter drop\n", mac, sourceMatch(policy), sourceExclude(policy, appSources), wan.Device, internalSet)
	}
	out.WriteString("}\n")
	return out.String()
}

func sourceMatch(policy Policy) string {
	if policy.SourceIP == "" {
		return ""
	}
	return "ip saddr " + policy.SourceIP + " "
}

func sourceExclude(policy Policy, appSources map[string][]string) string {
	if policy.SourceIP != "" || len(appSources[policy.MAC]) == 0 {
		return ""
	}
	return "ip saddr != " + quotedIPs(appSources[policy.MAC]) + " "
}

func quotedIPs(values []string) string {
	sort.Strings(values)
	return "{ " + strings.Join(values, ", ") + " }"
}

func quotedSet(items []string) string {
	quoted := make([]string, len(items))
	for i, item := range items {
		quoted[i] = fmt.Sprintf("%q", item)
	}
	return "{ " + strings.Join(quoted, ", ") + " }"
}

func lanFor(catalog Catalog, id string) LAN {
	for _, lan := range catalog.LANs {
		if lan.ID == id {
			return lan
		}
	}
	return LAN{}
}

func wanFor(catalog Catalog, id string) WAN {
	for _, wan := range catalog.WANs {
		if wan.ID == id {
			return wan
		}
	}
	return WAN{}
}
