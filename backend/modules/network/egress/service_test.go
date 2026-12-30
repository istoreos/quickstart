package egress

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fixture(t *testing.T, duplicateDevice bool) CatalogReader {
	t.Helper()
	dir := t.TempDir()
	for name, content := range map[string]string{
		"network":  "config interface 'lan'\n option proto 'static'\n option device 'br-lan'\nconfig interface 'wan'\n option proto 'static'\n option device 'eth0'\nconfig interface 'wan2'\n option proto 'static'\n option device 'eth2'\n",
		"firewall": "config zone 'home'\n option name 'lan'\n list network 'lan'\nconfig zone 'internet'\n option name 'wan'\n list network 'wan'\n list network 'wan2'\n option masq '1'\nconfig forwarding 'out'\n option src 'lan'\n option dest 'wan'\n",
		"dhcp":     "config dhcp 'lan'\n option interface 'lan'\n option start '100'\n option limit '150'\nconfig host 'reserved'\n option ip '192.168.100.11'\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	secondDevice := "eth2"
	if duplicateDevice {
		secondDevice = "eth0"
	}
	return CatalogReader{ConfigDir: dir, LeasePath: filepath.Join(dir, "dhcp.leases"), Runtime: func(context.Context) ([]RuntimeInterface, error) {
		return []RuntimeInterface{
			{ID: "lan", Up: true, L3Device: "br-lan", IPv4: []RuntimeAddress{{Address: "192.168.100.1", Mask: 24}}},
			{ID: "wan", Up: true, L3Device: "eth0", Proto: "static", IPv4: []RuntimeAddress{{Address: "192.0.2.2", Mask: 24}}, Routes: []RuntimeRoute{{Target: "0.0.0.0", Mask: 0, Nexthop: "192.0.2.1"}}, DNSServers: []string{"192.0.2.53", "127.0.0.1", "192.0.2.53"}},
			{ID: "wan2", Up: true, L3Device: secondDevice, Proto: "static", IPv4: []RuntimeAddress{{Address: "198.51.100.2", Mask: 24}}, Routes: []RuntimeRoute{{Target: "0.0.0.0", Mask: 0, Nexthop: "198.51.100.1"}}},
		}, nil
	}}
}

type fakeRunner struct {
	commands          []string
	include           string
	failRoute         bool
	failCheck         bool
	failRetire        bool
	blockedAtRoute    bool
	ruleOutput        string
	routeOutput       string
	nftOutput         string
	occupiedNeighbors map[string]bool
	neighborMAC       map[string]string
	failConntrack     bool
	pingErr           error
	pingOutput        string
	pingReply         bool
}

type pingNoReply struct{}

func (pingNoReply) Error() string { return "no ping reply" }
func (pingNoReply) ExitCode() int { return 1 }

func (runner *fakeRunner) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	command := name + " " + strings.Join(args, " ")
	runner.commands = append(runner.commands, command)
	if strings.Contains(command, "/usr/sbin/conntrack -L ") {
		if runner.failConntrack {
			return []byte("icmp src=192.168.100.250 dst=192.0.2.1\n1 flow entries have been shown."), nil
		}
		return []byte("0 flow entries have been shown."), nil
	}
	if strings.Contains(command, "rule show") {
		return []byte(runner.ruleOutput), nil
	}
	if strings.Contains(command, "rule add") {
		runner.ruleOutput = "10401:\tfrom all fwmark 0x4c480001 lookup 10401\n"
		return nil, nil
	}
	if strings.Contains(command, "rule del") {
		runner.ruleOutput = ""
		return nil, nil
	}
	if strings.Contains(command, "route show") {
		return []byte(runner.routeOutput), nil
	}
	if strings.Contains(command, "nft list chain") {
		return []byte(runner.nftOutput), nil
	}
	if strings.Contains(command, "neigh show to") {
		for address, mac := range runner.neighborMAC {
			if strings.Contains(command, "to "+address+" ") {
				return []byte(address + " lladdr " + mac + " STALE"), nil
			}
		}
		for address := range runner.occupiedNeighbors {
			if strings.Contains(command, "to "+address+" ") {
				return []byte(address + " lladdr aa:bb:cc:dd:ee:ff STALE"), nil
			}
		}
		return nil, nil
	}
	if strings.Contains(command, "/bin/ping ") {
		if runner.pingErr != nil {
			return []byte(runner.pingOutput), runner.pingErr
		}
		if runner.pingReply {
			return []byte("1 packets received"), nil
		}
		return []byte("1 packets transmitted, 0 packets received, 100% packet loss"), pingNoReply{}
	}
	if runner.failCheck && strings.Contains(command, "fw4 check") {
		return []byte("injected firewall failure"), errors.New("fw4 failed")
	}
	if runner.failRetire && strings.Contains(command, "route flush table") {
		return []byte("injected retirement failure"), errors.New("retire failed")
	}
	if strings.Contains(command, "route replace") {
		fragment, err := os.ReadFile(runner.include)
		if err != nil {
			return nil, err
		}
		runner.blockedAtRoute = strings.Contains(string(fragment), "meta nfproto ipv4 counter drop")
		if runner.failRoute {
			return []byte("injected route failure"), errors.New("route failed")
		}
	}
	return nil, nil
}

func TestReconcileWithoutPoliciesLeavesExistingNetworkUntouched(t *testing.T) {
	dir := t.TempDir()
	runner := &fakeRunner{include: filepath.Join(dir, "egress.nft")}
	service := &Service{Reader: fixture(t, false), StatePath: filepath.Join(dir, "state.json"), IncludePath: runner.include, Runner: runner}
	if err := service.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(runner.commands) != 0 {
		t.Fatalf("empty egress state changed system routes or firewall: %v", runner.commands)
	}
	if _, err := os.Stat(runner.include); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("empty egress state wrote a firewall fragment: %v", err)
	}
}

func TestCatalogRequiresDistinctWANDevicesAndForwarding(t *testing.T) {
	catalog, err := fixture(t, false).Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(catalog.LANs) != 1 || len(catalog.WANs) != 2 {
		t.Fatalf("unexpected catalog: %+v", catalog)
	}
	if len(catalog.WANs[0].DNSServers) != 1 || catalog.WANs[0].DNSServers[0] != "192.0.2.53" {
		t.Fatalf("WAN DNS not filtered and deduplicated: %+v", catalog.WANs[0])
	}
	if err := catalog.Validate(Policy{NetworkID: "lan", MAC: "aa:bb:cc:dd:ee:01", WANID: "wan2", Slot: 1}); err != nil {
		t.Fatal(err)
	}
	duplicate, err := fixture(t, true).Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if duplicate.WANs[0].Reason != "shared_kernel_device" || duplicate.WANs[1].Reason != "shared_kernel_device" {
		t.Fatalf("shared device accepted: %+v", duplicate.WANs)
	}
}

func TestTwoApplicationsOnSameHostKeepIndependentExitRoutes(t *testing.T) {
	dir := t.TempDir()
	runner := &fakeRunner{include: filepath.Join(dir, "egress.nft")}
	service := &Service{Reader: fixture(t, false), StatePath: filepath.Join(dir, "state.json"), IncludePath: runner.include, Runner: runner}
	status, err := service.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	apply := func(source, wan, gateway, key string) {
		t.Helper()
		appID := ""
		if key == "test-app-one" {
			appID = "app-one"
		} else if key == "test-app-two" {
			appID = "app-two"
		}
		change := Change{NetworkID: "lan", MAC: "aa:bb:cc:dd:ee:01", AppID: appID, SourceIP: source, WANID: wan, Gateway: gateway, ExpectedVersion: status.Catalog.Version, IdempotencyKey: key}
		preview, err := service.Plan(context.Background(), change)
		if err != nil || !preview.CanApply {
			t.Fatalf("plan %s: %+v %v", source, preview, err)
		}
		if source != "" && preview.IPv6Coverage != "guest_block_required" {
			t.Fatalf("app IPv6 falsely claimed blocked: %+v", preview)
		}
		result, err := service.Apply(context.Background(), change)
		if err != nil || !result.Changed {
			t.Fatalf("apply %s: %+v %v", source, result, err)
		}
		status = result.Status
	}
	apply("", "wan", "", "test-host-egress")
	first, err := service.Reserve(context.Background(), Claim{NetworkID: "lan", MAC: "aa:bb:cc:dd:ee:01", AppID: "app-one", ExpectedVersion: status.Catalog.Version})
	if err != nil {
		t.Fatal(err)
	}
	status, err = service.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	second, err := service.Reserve(context.Background(), Claim{NetworkID: "lan", MAC: "aa:bb:cc:dd:ee:01", AppID: "app-two", ExpectedVersion: status.Catalog.Version})
	if err != nil {
		t.Fatal(err)
	}
	status, err = service.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if first.SourceIP != "192.168.100.250" || second.SourceIP != "192.168.100.251" {
		t.Fatalf("unexpected pool claims: %+v %+v", first, second)
	}
	apply(first.SourceIP, "wan2", "198.51.100.9", "test-app-one")
	apply(second.SourceIP, "wan", "192.0.2.9", "test-app-two")
	if len(status.State.Policies) != 3 {
		t.Fatalf("policies: %+v", status.State.Policies)
	}
	fragment, err := os.ReadFile(runner.include)
	if err != nil {
		t.Fatal(err)
	}
	rules := string(fragment)
	for _, want := range []string{"ip saddr 192.168.100.250", "ip saddr 192.168.100.251", "ip saddr != { 192.168.100.250, 192.168.100.251 }", "meta mark set 0x4c480002", "meta mark set 0x4c480003"} {
		if !strings.Contains(rules, want) {
			t.Fatalf("missing %q in %s", want, rules)
		}
	}
	commands := strings.Join(runner.commands, "\n")
	for _, want := range []string{"via 198.51.100.9 dev eth2", "via 192.0.2.9 dev eth0"} {
		if !strings.Contains(commands, want) {
			t.Fatalf("missing route %q", want)
		}
	}
	change := Change{NetworkID: "lan", MAC: "aa:bb:cc:dd:ee:01", AppID: "app-one", SourceIP: first.SourceIP, WANID: "wan", ExpectedVersion: status.Catalog.Version, IdempotencyKey: "test-app-one-change"}
	changed, err := service.Apply(context.Background(), change)
	if err != nil {
		t.Fatal(err)
	}
	if len(changed.Status.State.Policies) != 3 {
		t.Fatalf("other app lost: %+v", changed.Status.State.Policies)
	}
	bySource := map[string]Policy{}
	for _, policy := range changed.Status.State.Policies {
		bySource[policy.SourceIP] = policy
	}
	if bySource[first.SourceIP].WANID != "wan" || bySource[second.SourceIP].WANID != "wan" || bySource[second.SourceIP].Gateway != "192.0.2.9" || bySource[""].WANID != "wan" {
		t.Fatalf("app route crossed identity: %+v", changed.Status.State.Policies)
	}
}

func TestApplicationAddressReleasedOnlyAfterRouteRemoved(t *testing.T) {
	dir := t.TempDir()
	runner := &fakeRunner{include: filepath.Join(dir, "egress.nft")}
	service := &Service{Reader: fixture(t, false), StatePath: filepath.Join(dir, "state.json"), IncludePath: runner.include, Runner: runner}
	status, err := service.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	claim := Claim{NetworkID: "lan", MAC: "aa:bb:cc:dd:ee:01", AppID: "app-one", ExpectedVersion: status.Catalog.Version}
	first, err := service.Reserve(context.Background(), claim)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.Release(context.Background(), claim); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale release: %v", err)
	}
	status, err = service.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	claim.ExpectedVersion = status.Catalog.Version
	change := Change{NetworkID: claim.NetworkID, MAC: claim.MAC, AppID: claim.AppID, SourceIP: first.SourceIP, WANID: "wan2", ExpectedVersion: claim.ExpectedVersion, IdempotencyKey: "test-release-enable"}
	runner.failConntrack = true
	if _, err := service.Apply(context.Background(), change); !errors.Is(err, ErrConflict) {
		t.Fatalf("WAN change accepted with undrained router flow: %v", err)
	}
	if unchanged, err := service.Read(context.Background()); err != nil || len(unchanged.State.Policies) != 0 || unchanged.State.Blocked {
		t.Fatalf("failed WAN change modified durable state: %+v %v", unchanged.State, err)
	}
	runner.failConntrack = false
	applied, err := service.Apply(context.Background(), change)
	if err != nil {
		t.Fatal(err)
	}
	claim.ExpectedVersion = applied.Status.Catalog.Version
	if _, err := service.Release(context.Background(), claim); !errors.Is(err, ErrConflict) {
		t.Fatalf("active route released: %v", err)
	}
	change.WANID = ""
	change.ExpectedVersion = claim.ExpectedVersion
	change.IdempotencyKey = "test-release-disable"
	applied, err = service.Apply(context.Background(), change)
	if err != nil {
		t.Fatal(err)
	}
	claim.ExpectedVersion = applied.Status.Catalog.Version
	runner.failConntrack = true
	if _, err := service.Release(context.Background(), claim); !errors.Is(err, ErrConflict) {
		t.Fatalf("live router connection released: %v", err)
	}
	runner.failConntrack = false
	released, err := service.Release(context.Background(), claim)
	if err != nil || released.SourceIP != first.SourceIP {
		t.Fatalf("release=%+v err=%v", released, err)
	}
	commands := strings.Join(runner.commands, "\n")
	for _, want := range []string{"/usr/sbin/conntrack -D -f ipv4 -s " + first.SourceIP, "/usr/sbin/conntrack -D -f ipv4 -d " + first.SourceIP} {
		if !strings.Contains(commands, want) {
			t.Fatalf("router flows not drained in both directions: %s", commands)
		}
	}
	status, err = service.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	other, err := service.Reserve(context.Background(), Claim{NetworkID: "lan", MAC: claim.MAC, AppID: "app-two", ExpectedVersion: status.Catalog.Version})
	if err != nil || other.SourceIP != first.SourceIP {
		t.Fatalf("pool was not recycled: %+v %v", other, err)
	}
}

func TestAppSourceAndGatewayMustMatchObservedLANAndWAN(t *testing.T) {
	catalog, err := fixture(t, false).Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	base := Policy{NetworkID: "lan", MAC: "aa:bb:cc:dd:ee:01", WANID: "wan", SourceIP: "192.168.100.201", Gateway: "192.0.2.9", Slot: 1}
	if err := catalog.Validate(base); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*Policy){
		func(p *Policy) { p.SourceIP = "192.168.100.1" },
		func(p *Policy) { p.SourceIP = "192.168.100.255" },
		func(p *Policy) { p.SourceIP = "192.168.9.201" },
		func(p *Policy) { p.SourceIP = "192.168.100.201;drop" },
		func(p *Policy) { p.Gateway = "198.51.100.9" },
		func(p *Policy) { p.Gateway = "192.0.2.2" },
		func(p *Policy) { p.Gateway = "192.0.2.0" },
		func(p *Policy) { p.Gateway = "192.0.2.255" },
		func(p *Policy) { p.Gateway = "192.0.2.9;drop" },
	} {
		invalid := base
		change(&invalid)
		if err := catalog.Validate(invalid); err == nil {
			t.Fatalf("accepted invalid policy %+v", invalid)
		}
	}
}

func TestQuickstartAllocatesOutsideDHCPAndObservedCollisions(t *testing.T) {
	dir := t.TempDir()
	reader := fixture(t, false)
	if err := os.WriteFile(reader.LeasePath, []byte("1 aa:bb:cc:dd:ee:ee 192.168.100.250 host *\n"), 0600); err != nil {
		t.Fatal(err)
	}
	runner := &fakeRunner{include: filepath.Join(dir, "egress.nft"), occupiedNeighbors: map[string]bool{"192.168.100.251": true, "192.168.100.252": true}}
	svc := &Service{Reader: reader, StatePath: filepath.Join(dir, "state.json"), IncludePath: runner.include, Runner: runner}
	status, err := svc.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	claim := Claim{NetworkID: "lan", MAC: "aa:bb:cc:dd:ee:01", AppID: "photos", ExpectedVersion: status.Catalog.Version}
	first, err := svc.Reserve(context.Background(), claim)
	if err != nil || first.SourceIP != "192.168.100.253" {
		t.Fatalf("claim: %+v %v", first, err)
	}
	if _, err := svc.Reserve(context.Background(), claim); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale allocation accepted: %v", err)
	}
	status, err = svc.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	claim.ExpectedVersion = status.Catalog.Version
	replay, err := svc.Reserve(context.Background(), claim)
	if err != nil || replay != first {
		t.Fatalf("reservation not stable: %+v %v", replay, err)
	}
	runner.neighborMAC = map[string]string{first.SourceIP: "aa:bb:cc:dd:ee:ff"}
	if _, err := svc.Reserve(context.Background(), claim); !errors.Is(err, ErrConflict) {
		t.Fatalf("foreign neighbor reused reserved address: %v", err)
	}
	runner.neighborMAC[first.SourceIP] = first.MAC
	if replay, err := svc.Reserve(context.Background(), claim); err != nil || replay != first {
		t.Fatalf("own neighbor prevented idempotent reservation: %+v %v", replay, err)
	}
	runner.pingErr = errors.New("LAN interface unavailable")
	if _, err := svc.Reserve(context.Background(), claim); err == nil {
		t.Fatal("failed LAN probe accepted as available")
	}
	runner.pingErr = pingNoReply{}
	runner.pingOutput = "ping: bad address 'br-lan'"
	if _, err := svc.Reserve(context.Background(), claim); err == nil {
		t.Fatal("bad interface misread as an unanswered ping")
	}
	runner.pingErr = nil
	runner.pingOutput = ""
	runner.neighborMAC = nil
	runner.pingReply = true
	if _, err := svc.Reserve(context.Background(), claim); !errors.Is(err, ErrConflict) {
		t.Fatalf("ping reply without an owned neighbor reused address: %v", err)
	}
	runner.pingReply = false
	claim.MAC = "aa:bb:cc:dd:ee:02"
	if _, err := svc.Reserve(context.Background(), claim); !errors.Is(err, ErrConflict) {
		t.Fatalf("app owner changed: %v", err)
	}
	unsafe := Change{NetworkID: "lan", MAC: first.MAC, AppID: first.AppID, SourceIP: "192.168.100.254", WANID: "wan", ExpectedVersion: status.Catalog.Version}
	if _, err := svc.Plan(context.Background(), unsafe); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("unreserved source accepted: %v", err)
	}
	unsafe.SourceIP = first.SourceIP
	if plan, err := svc.Plan(context.Background(), unsafe); err != nil || !plan.CanApply {
		t.Fatalf("reserved source rejected: %+v %v", plan, err)
	}
	if err := os.WriteFile(filepath.Join(reader.ConfigDir, "dhcp"), []byte("config dhcp 'lan'\n option interface 'lan'\n option start '10'\n option limit '245'\n"), 0600); err != nil {
		t.Fatal(err)
	}
	claim.MAC = first.MAC
	if _, err := svc.Reserve(context.Background(), claim); !errors.Is(err, ErrConflict) {
		t.Fatalf("DHCP overlap not detected on replay: %v", err)
	}
}

func TestAddressPoolRejectsUnavailableLAN(t *testing.T) {
	reader := fixture(t, false)
	runtime := reader.Runtime
	reader.Runtime = func(ctx context.Context) ([]RuntimeInterface, error) {
		interfaces, err := runtime(ctx)
		interfaces[0].Up = false
		return interfaces, err
	}
	dir := t.TempDir()
	runner := &fakeRunner{include: filepath.Join(dir, "egress.nft")}
	service := &Service{Reader: reader, StatePath: filepath.Join(dir, "state.json"), IncludePath: runner.include, Runner: runner}
	status, err := service.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	claim := Claim{NetworkID: "lan", MAC: "aa:bb:cc:dd:ee:01", AppID: "app-one", ExpectedVersion: status.Catalog.Version}
	if _, err := service.Reserve(context.Background(), claim); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("down LAN allocated an address: %v", err)
	}
	if len(runner.commands) != 0 {
		t.Fatalf("down LAN reached address probing: %v", runner.commands)
	}
}

func TestQuickstartEgressPoolCanBeConfiguredPerLAN(t *testing.T) {
	reader := fixture(t, false)
	before, err := reader.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	before.SetVersion(State{Policies: []Policy{}})
	start, limit, err := reader.egressPool("lan")
	if err != nil || start != 250 || limit != 5 {
		t.Fatalf("default pool = %d + %d, %v", start, limit, err)
	}
	config := "config egress_pool 'app_lan'\n option network 'lan'\n option start '80'\n option limit '12'\n"
	if err := os.WriteFile(filepath.Join(reader.ConfigDir, "quickstart"), []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	start, limit, err = reader.egressPool("lan")
	if err != nil || start != 80 || limit != 12 {
		t.Fatalf("configured pool = %d + %d, %v", start, limit, err)
	}
	after, err := reader.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	after.SetVersion(State{Policies: []Policy{}})
	if before.Version == after.Version || after.LANs[0].PoolStart != 80 || after.LANs[0].PoolLimit != 12 {
		t.Fatalf("pool change did not invalidate preview: before=%s after=%s", before.Version, after.Version)
	}
	if err := os.WriteFile(filepath.Join(reader.ConfigDir, "quickstart"), []byte(strings.Replace(config, "limit '12'", "limit '200'", 1)), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := reader.egressPool("lan"); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("invalid pool accepted: %v", err)
	}
}

func TestApplyStagesBlockBeforeRoutesAndIsIdempotent(t *testing.T) {
	dir := t.TempDir()
	runner := &fakeRunner{include: filepath.Join(dir, "egress.nft")}
	service := &Service{Reader: fixture(t, false), StatePath: filepath.Join(dir, "state.json"), IncludePath: runner.include, Runner: runner}
	status, err := service.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	change := Change{NetworkID: "lan", MAC: "AA:BB:CC:DD:EE:01", WANID: "wan2", ExpectedVersion: status.Catalog.Version, IdempotencyKey: "test-apply-one"}
	preview, err := service.Plan(context.Background(), change)
	if err != nil || !preview.CanApply || preview.IPv6Coverage != "blocked" {
		t.Fatalf("bad plan: %+v %v", preview, err)
	}
	applied, err := service.Apply(context.Background(), change)
	if err != nil || !applied.Changed || !runner.blockedAtRoute {
		t.Fatalf("unsafe apply: %+v %v; commands=%v", applied, err, runner.commands)
	}
	fragment, err := os.ReadFile(runner.include)
	if err != nil || !strings.Contains(string(fragment), `oifname != "eth2" oifname !=`) || !strings.Contains(string(fragment), "meta nfproto ipv6 counter drop") {
		t.Fatalf("invalid final guard: %s %v", fragment, err)
	}
	if !strings.Contains(strings.Join(runner.commands, "\n"), "rule add fwmark 0x4c480001/0xffffffff lookup 10401 priority 10401") {
		t.Fatalf("rule absent: %v", runner.commands)
	}
	retry, err := service.Apply(context.Background(), change)
	if err != nil || retry.Changed {
		t.Fatalf("idempotent retry failed: %+v %v", retry, err)
	}
	if _, err := service.Plan(context.Background(), change); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale preview accepted: %v", err)
	}
}

func TestRouteFailureLeavesPersistentBlock(t *testing.T) {
	dir := t.TempDir()
	runner := &fakeRunner{include: filepath.Join(dir, "egress.nft"), failRoute: true}
	service := &Service{Reader: fixture(t, false), StatePath: filepath.Join(dir, "state.json"), IncludePath: runner.include, Runner: runner}
	status, err := service.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	change := Change{NetworkID: "lan", MAC: "aa:bb:cc:dd:ee:01", WANID: "wan", ExpectedVersion: status.Catalog.Version, IdempotencyKey: "test-failure"}
	if _, err := service.Apply(context.Background(), change); err == nil {
		t.Fatal("expected route failure")
	}
	fragment, _ := os.ReadFile(runner.include)
	if !runner.blockedAtRoute || !strings.Contains(string(fragment), "meta nfproto ipv4 counter drop") {
		t.Fatalf("route failed open: %s", fragment)
	}
	state, err := readState(service.StatePath)
	if err != nil || !state.Blocked || len(state.Policies) != 1 {
		t.Fatalf("failed state lost: %+v %v", state, err)
	}
	blocked, err := service.Read(context.Background())
	if err != nil || blocked.Observations[0].Reason != "apply_pending_or_failed" {
		t.Fatalf("failure reason missing: %+v %v", blocked.Observations, err)
	}
	runner.failRoute = false
	retried, err := service.Apply(context.Background(), change)
	if err != nil || !retried.Changed || retried.Status.State.Blocked {
		t.Fatalf("idempotent retry did not finish blocked intent: %+v %v", retried, err)
	}
}

func TestInterruptedRemovalIsReplayedFromDurableRetiredSlot(t *testing.T) {
	dir := t.TempDir()
	runner := &fakeRunner{include: filepath.Join(dir, "egress.nft")}
	service := &Service{Reader: fixture(t, false), StatePath: filepath.Join(dir, "state.json"), IncludePath: runner.include, Runner: runner}
	status, err := service.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	_, err = service.Apply(context.Background(), Change{NetworkID: "lan", MAC: "aa:bb:cc:dd:ee:01", WANID: "wan", ExpectedVersion: status.Catalog.Version, IdempotencyKey: "initial"})
	if err != nil {
		t.Fatal(err)
	}
	status, err = service.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	runner.failRetire = true
	_, err = service.Apply(context.Background(), Change{NetworkID: "lan", MAC: "aa:bb:cc:dd:ee:01", WANID: "", ExpectedVersion: status.Catalog.Version, IdempotencyKey: "remove"})
	if err == nil {
		t.Fatal("expected interrupted removal")
	}
	state, err := readState(service.StatePath)
	if err != nil || !state.Blocked || len(state.RetiredSlots) != 1 || state.RetiredSlots[0] != 1 || len(state.RetiringPolicies) != 1 || state.RetiringPolicies[0].MAC != "aa:bb:cc:dd:ee:01" {
		t.Fatalf("retirement journal missing: %+v %v", state, err)
	}
	fragment, err := os.ReadFile(runner.include)
	if err != nil || !strings.Contains(string(fragment), "ether saddr aa:bb:cc:dd:ee:01 meta nfproto ipv4 counter drop") {
		t.Fatalf("removed source lost its guard: %q %v", fragment, err)
	}
	// Reconstruct the service as on daemon restart while route cleanup still fails.
	service = &Service{Reader: service.Reader, StatePath: service.StatePath, IncludePath: service.IncludePath, Runner: runner}
	if err := service.Reconcile(context.Background()); err == nil {
		t.Fatal("interrupted route cleanup unexpectedly succeeded")
	}
	fragment, err = os.ReadFile(runner.include)
	if err != nil || !strings.Contains(string(fragment), "ether saddr aa:bb:cc:dd:ee:01 meta nfproto ipv4 counter drop") {
		t.Fatalf("restart lost retired source guard: %q %v", fragment, err)
	}
	runner.failRetire = false
	if err := service.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	state, err = readState(service.StatePath)
	if err != nil || state.Blocked || len(state.RetiredSlots) != 0 || len(state.RetiringPolicies) != 0 || len(state.Policies) != 0 || runner.ruleOutput != "" {
		t.Fatalf("retired rule remained: %+v %v, rule=%q", state, err, runner.ruleOutput)
	}
}

func TestInterruptedAppRemovalKeepsSourceBlockedAndReserved(t *testing.T) {
	dir := t.TempDir()
	runner := &fakeRunner{include: filepath.Join(dir, "egress.nft")}
	service := &Service{Reader: fixture(t, false), StatePath: filepath.Join(dir, "state.json"), IncludePath: runner.include, Runner: runner}
	status, err := service.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	claim := Claim{NetworkID: "lan", MAC: "aa:bb:cc:dd:ee:01", AppID: "app-one", ExpectedVersion: status.Catalog.Version}
	reserved, err := service.Reserve(context.Background(), claim)
	if err != nil {
		t.Fatal(err)
	}
	status, err = service.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	change := Change{NetworkID: claim.NetworkID, MAC: claim.MAC, AppID: claim.AppID, SourceIP: reserved.SourceIP, WANID: "wan", ExpectedVersion: status.Catalog.Version, IdempotencyKey: "app-route"}
	if _, err := service.Apply(context.Background(), change); err != nil {
		t.Fatal(err)
	}
	status, err = service.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	change.WANID, change.ExpectedVersion, change.IdempotencyKey = "", status.Catalog.Version, "remove-app-route"
	runner.failRetire = true
	if _, err := service.Apply(context.Background(), change); err == nil {
		t.Fatal("expected interrupted app route removal")
	}
	fragment, err := os.ReadFile(runner.include)
	if err != nil || !strings.Contains(string(fragment), "ip saddr "+reserved.SourceIP+" meta nfproto ipv4 counter drop") {
		t.Fatalf("app source escaped pending guard: %q %v", fragment, err)
	}
	status, err = service.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	claim.ExpectedVersion = status.Catalog.Version
	if _, err := service.Release(context.Background(), claim); !errors.Is(err, ErrConflict) {
		t.Fatalf("pending source address released: %v", err)
	}
	if _, err := service.Reserve(context.Background(), Claim{NetworkID: "lan", MAC: claim.MAC, AppID: "app-two", ExpectedVersion: status.Catalog.Version}); !errors.Is(err, ErrConflict) {
		t.Fatalf("new address allocated during pending cleanup: %v", err)
	}
	runner.failRetire = false
	if err := service.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	status, err = service.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	claim.ExpectedVersion = status.Catalog.Version
	if _, err := service.Release(context.Background(), claim); err != nil {
		t.Fatalf("completed source address could not be released: %v", err)
	}
}

func TestFirewallCheckFailurePreservesPreviousIntent(t *testing.T) {
	dir := t.TempDir()
	runner := &fakeRunner{include: filepath.Join(dir, "egress.nft"), failCheck: true}
	service := &Service{Reader: fixture(t, false), StatePath: filepath.Join(dir, "state.json"), IncludePath: runner.include, Runner: runner}
	status, err := service.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	_, err = service.Apply(context.Background(), Change{NetworkID: "lan", MAC: "aa:bb:cc:dd:ee:01", WANID: "wan", ExpectedVersion: status.Catalog.Version, IdempotencyKey: "failed-first-stage"})
	if err == nil {
		t.Fatal("expected firewall check failure")
	}
	state, err := readState(service.StatePath)
	if err != nil || len(state.Policies) != 0 {
		t.Fatalf("intent advanced before guard: %+v %v", state, err)
	}
	if _, err := os.Stat(runner.include); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("invalid firewall include left behind: %v", err)
	}
}

func TestForeignRulePriorityCannotBeOverwritten(t *testing.T) {
	dir := t.TempDir()
	runner := &fakeRunner{include: filepath.Join(dir, "egress.nft"), ruleOutput: "10401:\tfrom all lookup main\n"}
	service := &Service{Reader: fixture(t, false), StatePath: filepath.Join(dir, "state.json"), IncludePath: runner.include, Runner: runner}
	status, _ := service.Read(context.Background())
	_, err := service.Apply(context.Background(), Change{NetworkID: "lan", MAC: "aa:bb:cc:dd:ee:01", WANID: "wan", ExpectedVersion: status.Catalog.Version, IdempotencyKey: "foreign-priority"})
	if err == nil || !strings.Contains(err.Error(), "occupied") {
		t.Fatalf("foreign rule overwritten: %v", err)
	}
	fragment, _ := os.ReadFile(runner.include)
	if !strings.Contains(string(fragment), "meta nfproto ipv4 counter drop") {
		t.Fatalf("foreign collision failed open: %s", fragment)
	}
}

func TestObservationNeedsKernelRouteRuleAndMatchedTraffic(t *testing.T) {
	runner := &fakeRunner{
		ruleOutput:  "10401:\tfrom all fwmark 0x4c480001 lookup 10401\n",
		routeOutput: "default via 192.0.2.1 dev eth0 src 192.0.2.2 metric 100 onlink\nunreachable default metric 4278198272\n",
		nftOutput:   `iifname "br-lan" ether saddr aa:bb:cc:dd:ee:01 meta nfproto ipv4 counter packets 3 bytes 252 meta mark set 0x4c480001`,
	}
	service := &Service{Runner: runner}
	catalog, err := fixture(t, false).Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	status := Status{Catalog: catalog, State: State{Policies: []Policy{{NetworkID: "lan", MAC: "aa:bb:cc:dd:ee:01", WANID: "wan", Slot: 1}}}}
	observed := service.observe(context.Background(), status)
	if len(observed) != 1 || observed[0].State != "traffic_observed" || observed[0].MarkPackets != 3 {
		t.Fatalf("actual match not observed: %+v", observed)
	}
	runner.routeOutput = "unreachable default metric 4278198272"
	observed = service.observe(context.Background(), status)
	if observed[0].State != "pending" {
		t.Fatalf("missing route presented as active: %+v", observed)
	}
}
