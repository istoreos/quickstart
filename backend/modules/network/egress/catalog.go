package egress

import (
	"context"
	"encoding/json"
	"net/netip"
	"os/exec"
	"sort"

	"github.com/digineo/go-uci"
)

type RuntimeAddress struct {
	Address string `json:"address"`
	Mask    int    `json:"mask"`
}

type RuntimeRoute struct {
	Target  string `json:"target"`
	Mask    int    `json:"mask"`
	Nexthop string `json:"nexthop"`
}

type RuntimeInterface struct {
	ID         string           `json:"interface"`
	Up         bool             `json:"up"`
	Proto      string           `json:"proto"`
	L3Device   string           `json:"l3_device"`
	IPv4       []RuntimeAddress `json:"ipv4-address"`
	Routes     []RuntimeRoute   `json:"route"`
	DNSServers []string         `json:"dns-server"`
}

type CatalogReader struct {
	ConfigDir string
	LeasePath string
	Runtime   func(context.Context) ([]RuntimeInterface, error)
}

func (reader CatalogReader) Read(ctx context.Context) (Catalog, error) {
	configDir := reader.ConfigDir
	if configDir == "" {
		configDir = "/etc/config"
	}
	tree := uci.NewTree(configDir)
	for _, name := range []string{"network", "firewall"} {
		if err := tree.LoadConfig(name, true); err != nil {
			return Catalog{}, err
		}
	}
	readRuntime := reader.Runtime
	if readRuntime == nil {
		readRuntime = systemRuntime
	}
	runtime, err := readRuntime(ctx)
	if err != nil {
		return Catalog{}, err
	}
	catalog := buildCatalog(tree, runtime)
	for index := range catalog.LANs {
		start, limit, err := reader.egressPool(catalog.LANs[index].ID)
		if err != nil {
			return Catalog{}, err
		}
		catalog.LANs[index].PoolStart = start
		catalog.LANs[index].PoolLimit = limit
	}
	return catalog, nil
}

func systemRuntime(ctx context.Context) ([]RuntimeInterface, error) {
	output, err := exec.CommandContext(ctx, "/bin/ubus", "-S", "call", "network.interface", "dump").Output()
	if err != nil {
		return nil, err
	}
	var dump struct {
		Interfaces []RuntimeInterface `json:"interface"`
	}
	if err := json.Unmarshal(output, &dump); err != nil {
		return nil, err
	}
	return dump.Interfaces, nil
}

func buildCatalog(tree uci.Tree, runtime []RuntimeInterface) Catalog {
	byID := make(map[string]RuntimeInterface, len(runtime))
	for _, item := range runtime {
		byID[item.ID] = item
	}
	type zone struct {
		name     string
		networks []string
		masq     bool
	}
	zones := make([]zone, 0)
	sections, _ := tree.GetSections("firewall", "zone")
	for _, section := range sections {
		name, _ := tree.GetLast("firewall", section, "name")
		networks, _ := tree.Get("firewall", section, "network")
		masq, _ := tree.GetLast("firewall", section, "masq")
		if !validID(name) {
			continue
		}
		zones = append(zones, zone{name, networks, masq == "1"})
	}
	forwarded := map[string]map[string]bool{}
	forwardSections, _ := tree.GetSections("firewall", "forwarding")
	for _, section := range forwardSections {
		src, _ := tree.GetLast("firewall", section, "src")
		dst, _ := tree.GetLast("firewall", section, "dest")
		if forwarded[src] == nil {
			forwarded[src] = map[string]bool{}
		}
		forwarded[src][dst] = true
	}
	catalog := Catalog{LANs: []LAN{}, WANs: []WAN{}}
	for _, group := range zones {
		for _, id := range group.networks {
			if !validID(id) {
				continue
			}
			interfaceConfig, _ := tree.GetSections("network", "interface")
			configured := false
			for _, name := range interfaceConfig {
				if name == id {
					configured = true
					break
				}
			}
			if !configured {
				continue
			}
			netif := byID[id]
			device := netif.L3Device
			if device == "" {
				device, _ = tree.GetLast("network", id, "device")
			}
			if group.masq {
				wan := WAN{ID: id, Zone: group.name, Device: device, State: "down"}
				for _, value := range netif.DNSServers {
					address, err := netip.ParseAddr(value)
					if err != nil || !address.Is4() || !address.IsGlobalUnicast() {
						continue
					}
					known := false
					for _, existing := range wan.DNSServers {
						known = known || existing == address.String()
					}
					if !known && len(wan.DNSServers) < 3 {
						wan.DNSServers = append(wan.DNSServers, address.String())
					}
				}
				if !netif.Up || !validDevice(device) {
					wan.Reason = "interface_down"
				} else if len(netif.IPv4) != 1 {
					wan.Reason = "ipv4_address_unavailable"
				} else {
					wan.Address = netif.IPv4[0].Address
					if ip, err := netip.ParseAddr(wan.Address); err == nil && netif.IPv4[0].Mask >= 0 && netif.IPv4[0].Mask <= 32 {
						wan.Prefix = netip.PrefixFrom(ip, netif.IPv4[0].Mask).Masked().String()
					}
					defaults := 0
					for _, route := range netif.Routes {
						if route.Target == "0.0.0.0" && route.Mask == 0 {
							defaults++
							wan.Gateway = route.Nexthop
						}
					}
					if defaults != 1 || (wan.Gateway == "" && netif.Proto != "pppoe") {
						wan.Reason = "ipv4_default_route_unavailable"
					} else {
						wan.State = "up"
					}
				}
				catalog.WANs = append(catalog.WANs, wan)
				continue
			}
			lan := LAN{ID: id, Up: netif.Up, Device: device, Zone: group.name, WANZones: []string{}}
			if len(netif.IPv4) == 1 {
				lan.Address = netif.IPv4[0].Address
				if ip, err := netip.ParseAddr(lan.Address); err == nil && netif.IPv4[0].Mask >= 0 && netif.IPv4[0].Mask <= 32 {
					lan.Prefix = netip.PrefixFrom(ip, netif.IPv4[0].Mask).Masked().String()
				}
			}
			for target := range forwarded[group.name] {
				if target != group.name {
					lan.WANZones = append(lan.WANZones, target)
				}
			}
			sort.Strings(lan.WANZones)
			catalog.LANs = append(catalog.LANs, lan)
		}
	}
	// Two logical WANs on one kernel device cannot be distinguished by the
	// forward guard. Do not offer fixed egress for either one.
	count := map[string]int{}
	for _, wan := range catalog.WANs {
		if wan.State == "up" {
			count[wan.Device]++
		}
	}
	for i := range catalog.WANs {
		if catalog.WANs[i].State == "up" && count[catalog.WANs[i].Device] > 1 {
			catalog.WANs[i].State = "unsupported"
			catalog.WANs[i].Reason = "shared_kernel_device"
		}
	}
	sort.Slice(catalog.LANs, func(i, j int) bool { return catalog.LANs[i].ID < catalog.LANs[j].ID })
	sort.Slice(catalog.WANs, func(i, j int) bool { return catalog.WANs[i].ID < catalog.WANs[j].ID })
	return catalog
}
