package relay

import (
	"fmt"
	"testing"
	"time"

	"github.com/mihob/mihob/internal/model"
	"github.com/mihob/mihob/internal/protocol"
)

type stubStore struct {
	nodes          map[int64]model.Node
	inbounds       map[int64]model.Inbound
	pools          map[int64]model.RelayPool
	providers      map[int64]model.RelayProvider
	routes         []model.RelayRoute
	inboundTraffic map[int64][2]int64
	routeTraffic   map[int64][2]int64
	poolTraffic    map[int64][3]int64
	resetPools     []int64
}

func newStubStore() *stubStore {
	return &stubStore{
		nodes:          make(map[int64]model.Node),
		inbounds:       make(map[int64]model.Inbound),
		pools:          make(map[int64]model.RelayPool),
		providers:      make(map[int64]model.RelayProvider),
		inboundTraffic: make(map[int64][2]int64),
		routeTraffic:   make(map[int64][2]int64),
		poolTraffic:    make(map[int64][3]int64),
	}
}

func (s *stubStore) GetNode(id int64) (*model.Node, error) {
	n, ok := s.nodes[id]
	if !ok {
		return nil, fmt.Errorf("node %d not found", id)
	}
	return &n, nil
}

func (s *stubStore) ListNodes() ([]model.Node, error) {
	out := make([]model.Node, 0, len(s.nodes))
	for _, n := range s.nodes {
		out = append(out, n)
	}
	return out, nil
}

func (s *stubStore) GetInbound(id int64) (*model.Inbound, error) {
	inb, ok := s.inbounds[id]
	if !ok {
		return nil, fmt.Errorf("inbound %d not found", id)
	}
	return &inb, nil
}

func (s *stubStore) ListInboundsByNode(nodeID int64) ([]model.Inbound, error) {
	var out []model.Inbound
	for _, inb := range s.inbounds {
		if inb.NodeID == nodeID {
			out = append(out, inb)
		}
	}
	return out, nil
}

func (s *stubStore) ListAllInbounds() ([]model.Inbound, error) {
	out := make([]model.Inbound, 0, len(s.inbounds))
	for _, inb := range s.inbounds {
		out = append(out, inb)
	}
	return out, nil
}

func (s *stubStore) AddInboundTraffic(id, up, down int64) error {
	cur := s.inboundTraffic[id]
	cur[0] += up
	cur[1] += down
	s.inboundTraffic[id] = cur
	return nil
}

func (s *stubStore) HasInboundPortConflict(nodeID int64, port int, excludeInboundID int64) (bool, error) {
	for _, inb := range s.inbounds {
		if inb.NodeID == nodeID && inb.Port == port && inb.ID != excludeInboundID {
			return true, nil
		}
	}
	return false, nil
}

func (s *stubStore) ListRelayPools() ([]model.RelayPool, error) {
	out := make([]model.RelayPool, 0, len(s.pools))
	for _, p := range s.pools {
		out = append(out, p)
	}
	return out, nil
}

func (s *stubStore) GetRelayPool(id int64) (*model.RelayPool, error) {
	p, ok := s.pools[id]
	if !ok {
		return nil, fmt.Errorf("pool %d not found", id)
	}
	return &p, nil
}

func (s *stubStore) UpdateRelayPoolExpireAt(id int64, expireAt time.Time) error {
	if p, ok := s.pools[id]; ok {
		exp := expireAt
		p.ExpireAt = &exp
		s.pools[id] = p
	}
	return nil
}

func (s *stubStore) AddRelayPoolTraffic(id, up, down, usedDelta int64) error {
	cur := s.poolTraffic[id]
	cur[0] += up
	cur[1] += down
	cur[2] += usedDelta
	s.poolTraffic[id] = cur
	p := s.pools[id]
	p.UploadUsed += up
	p.DownloadUsed += down
	p.TrafficUsed += usedDelta
	s.pools[id] = p
	return nil
}

func (s *stubStore) ResetRelayPoolTraffic(id int64) error {
	s.resetPools = append(s.resetPools, id)
	p := s.pools[id]
	p.TrafficUsed = 0
	p.UploadUsed = 0
	p.DownloadUsed = 0
	s.pools[id] = p
	return nil
}

func (s *stubStore) ListRelayProviders() ([]model.RelayProvider, error) {
	out := make([]model.RelayProvider, 0, len(s.providers))
	for _, p := range s.providers {
		out = append(out, p)
	}
	return out, nil
}

func (s *stubStore) GetRelayProvider(id int64) (*model.RelayProvider, error) {
	p, ok := s.providers[id]
	if !ok {
		return nil, fmt.Errorf("provider %d not found", id)
	}
	return &p, nil
}

func (s *stubStore) UpdateRelayProviderSync(p *model.RelayProvider) error {
	s.providers[p.ID] = *p
	return nil
}

func (s *stubStore) ListRelayRoutes() ([]model.RelayRoute, error) {
	out := make([]model.RelayRoute, len(s.routes))
	copy(out, s.routes)
	return out, nil
}

func (s *stubStore) AddRelayRouteTraffic(id, up, down int64) error {
	cur := s.routeTraffic[id]
	cur[0] += up
	cur[1] += down
	s.routeTraffic[id] = cur
	return nil
}

func (s *stubStore) HasRelayRoutePortConflict(nodeID int64, port int, excludeRouteID int64) (bool, error) {
	for _, r := range s.routes {
		if !r.IsExternal() && r.EntryNodeID != nil && *r.EntryNodeID == nodeID && r.EntryPort == port && r.ID != excludeRouteID {
			return true, nil
		}
	}
	return false, nil
}

func TestPlanNodeServerAndClientEntries(t *testing.T) {
	now := time.Date(2026, time.May, 10, 12, 0, 0, 0, time.UTC)
	entryNodeID := int64(1)
	landingNodeID := int64(2)
	poolID := int64(10)
	dedicatedInID := int64(21)
	publicInID := int64(22)

	nodes := []model.Node{
		{ID: entryNodeID, Name: "SZ-Entry", Host: "sz.example.com", Enabled: true},
		{ID: landingNodeID, Name: "HK-Landing", Host: "hk.example.com", Enabled: true},
	}
	inbounds := []model.Inbound{
		{ID: dedicatedInID, NodeID: landingNodeID, Name: "ss-dedicated", Listen: "0.0.0.0", Port: 9443, Enabled: true, Settings: model.InboundSettings{RelayOnly: true}},
		{ID: publicInID, NodeID: landingNodeID, Name: "ss-public", Listen: "0.0.0.0", Port: 8443, Enabled: true},
	}

	activePool := model.RelayPool{
		ID:           poolID,
		Name:         "Transit-A",
		Enabled:      true,
		DefaultHost:  "transit-a.example.net",
		TrafficLimit: 1000,
		TrafficUsed:  200,
	}
	extRoute := model.RelayRoute{
		ID:              100,
		Enabled:         true,
		Mode:            model.RelayRouteModeExternal,
		PoolID:          &poolID,
		EntryPort:       20001,
		TargetInboundID: &dedicatedInID,
	}
	nodeRoute := model.RelayRoute{
		ID:              101,
		Enabled:         true,
		Mode:            model.RelayRouteModeNode,
		EntryNodeID:     &entryNodeID,
		EntryPort:       30001,
		TargetInboundID: &publicInID,
	}

	state := ClusterState{
		Nodes:    nodes,
		Inbounds: inbounds,
		Pools:    []model.RelayPool{activePool},
		Routes:   []model.RelayRoute{extRoute, nodeRoute},
	}

	landingPlan := PlanNodeServer(&nodes[1], state, now)
	if landingPlan.DisabledInboundIDs[dedicatedInID] {
		t.Fatalf("expected dedicated inbound to remain enabled while pool is active")
	}

	entryPlan := PlanNodeServer(&nodes[0], state, now)
	if len(entryPlan.Tunnels) != 1 || entryPlan.Tunnels[0].TargetAddr != "hk.example.com:8443" {
		t.Fatalf("unexpected entry node tunnel plan: %+v", entryPlan.Tunnels)
	}

	extEntries := PlanClientEntries(&nodes[1], &inbounds[0], "HK", state, now)
	if len(extEntries) != 1 || extEntries[0].Server != "transit-a.example.net" || extEntries[0].Port != 20001 {
		t.Fatalf("expected external client entry inheriting pool host, got %+v", extEntries)
	}

	// Exhaust pool -> dedicated relay_only inbound must be disabled and client entry omitted
	state.Pools[0].TrafficUsed = 1000
	exhaustedPlan := PlanNodeServer(&nodes[1], state, now)
	if !exhaustedPlan.DisabledInboundIDs[dedicatedInID] {
		t.Fatalf("expected dedicated relay_only inbound to be cut off when pool quota exceeded")
	}
	if entries := PlanClientEntries(&nodes[1], &inbounds[0], "HK", state, now); len(entries) != 0 {
		t.Fatalf("expected no client entries when pool exhausted, got %+v", entries)
	}
}

func TestServiceApplyTrafficDeduplicatesSamePoolAndTripsQuota(t *testing.T) {
	store := newStubStore()
	poolID := int64(1)
	inID := int64(10)
	nodeID := int64(2)
	store.nodes[nodeID] = model.Node{ID: nodeID, Name: "HK", Host: "hk.example.com", Enabled: true}
	store.inbounds[inID] = model.Inbound{ID: inID, NodeID: nodeID, Name: "ss-transit", Listen: "0.0.0.0", Port: 9443, Enabled: true}
	store.pools[poolID] = model.RelayPool{
		ID:                 poolID,
		Name:               "Transit-Pool",
		Enabled:            true,
		TrafficLimit:       1000,
		TrafficUsed:        200,
		TrafficBillingMode: model.TrafficBillingBidirectional,
		TrafficMultiplier:  2.5,
	}
	// Two external routes in the SAME pool targeting the same inbound should NOT block or double count.
	store.routes = []model.RelayRoute{
		{ID: 1, Enabled: true, Mode: model.RelayRouteModeExternal, PoolID: &poolID, EntryHost: "cm.example.net", EntryPort: 10001, TargetInboundID: &inID},
		{ID: 2, Enabled: true, Mode: model.RelayRouteModeExternal, PoolID: &poolID, EntryHost: "cu.example.net", EntryPort: 10002, TargetInboundID: &inID},
	}

	svc := NewService(store)
	inByName := map[string]*model.Inbound{"ss-transit": {ID: inID, NodeID: nodeID, Name: "ss-transit"}}
	overrides, toSync := svc.ApplyTraffic(nodeID, &protocol.TrafficReportPayload{
		Inbounds: []protocol.InboundTrafficDelta{{InboundName: "ss-transit", Upload: 300, Download: 500}},
	}, inByName, time.Now().UTC())

	if overrides["ss-transit"] != 2.5 {
		t.Fatalf("expected multiplier override 2.5, got %v", overrides["ss-transit"])
	}
	if got := store.poolTraffic[poolID]; got != [3]int64{800, 800, 1600} {
		t.Fatalf("expected bidirectional pool traffic delta (800,800,1600) counted once, got %v", got)
	}
	if len(toSync) != 1 || toSync[0] != nodeID {
		t.Fatalf("expected node %d queued for immediate sync on pool quota exhaustion, got %v", nodeID, toSync)
	}
}

func TestServiceTickResetsAndExpiresPools(t *testing.T) {
	store := newStubStore()
	poolID := int64(5)
	inID := int64(50)
	nodeID := int64(9)
	exp := time.Date(2026, time.May, 10, 12, 0, 0, 0, time.UTC)

	store.nodes[nodeID] = model.Node{ID: nodeID, Name: "JP", Host: "jp.example.com", Enabled: true}
	store.inbounds[inID] = model.Inbound{ID: inID, NodeID: nodeID, Name: "ss-relay", Listen: "0.0.0.0", Port: 9443, Enabled: true}
	store.pools[poolID] = model.RelayPool{
		ID:           poolID,
		Name:         "Transit-5",
		Enabled:      true,
		TrafficLimit: 1000,
		TrafficUsed:  1000,
		ResetDay:     10,
		ExpireAt:     &exp,
	}
	store.routes = []model.RelayRoute{
		{ID: 1, Enabled: true, Mode: model.RelayRouteModeExternal, PoolID: &poolID, EntryHost: "a.example.net", EntryPort: 10001, TargetInboundID: &inID},
	}

	svc := NewService(store)
	// First tick before expiry on reset day 10 -> resets traffic and sees exhausted->recovered sync
	nodes := svc.Tick(time.Date(2026, time.May, 10, 11, 0, 0, 0, time.UTC), time.UTC)
	if len(store.resetPools) != 1 || store.resetPools[0] != poolID {
		t.Fatalf("expected pool reset on day 10, got %v", store.resetPools)
	}
	if len(nodes) != 1 || nodes[0] != nodeID {
		t.Fatalf("expected landing node sync after pool reset recovery, got %v", nodes)
	}

	// Second tick after expiry -> active->inactive transition triggers sync
	nodes = svc.Tick(time.Date(2026, time.May, 10, 12, 1, 0, 0, time.UTC), time.UTC)
	if len(nodes) != 1 || nodes[0] != nodeID {
		t.Fatalf("expected landing node sync on pool expiration transition, got %v", nodes)
	}
}

func TestParseMihomoProxiesAndUserinfo(t *testing.T) {
	fullYAML := `
proxies:
  - name: HK-01
    type: ss
    server: hk1.example.net
    port: 443
    cipher: aes-128-gcm
    password: secret
    udp: true
  - name: HK-01
    type: ss
    server: dup.example.net
    port: 443
  - name: JP-01
    type: trojan
    server: jp1.example.net
    port: 8443
    password: pw
`
	proxies, summaries, err := ParseMihomoProxies(fullYAML)
	if err != nil {
		t.Fatalf("ParseMihomoProxies full YAML failed: %v", err)
	}
	if len(proxies) != 2 || len(summaries) != 2 {
		t.Fatalf("expected 2 deduplicated proxies, got %d / %d", len(proxies), len(summaries))
	}
	if summaries[0].Name != "HK-01" || summaries[0].Port != 443 || !summaries[0].UDP {
		t.Fatalf("unexpected summary[0]: %+v", summaries[0])
	}

	listYAML := `
- name: SG-01
  type: vmess
  server: sg.example.net
  port: 10086
`
	if pList, _, err := ParseMihomoProxies(listYAML); err != nil || len(pList) != 1 {
		t.Fatalf("expected list YAML to parse 1 proxy, got len=%d err=%v", len(pList), err)
	}

	singleYAML := `
name: US-01
type: http
server: us.example.net
port: 8080
`
	if pSingle, _, err := ParseMihomoProxies(singleYAML); err != nil || len(pSingle) != 1 {
		t.Fatalf("expected single proxy mapping to parse 1 proxy, got len=%d err=%v", len(pSingle), err)
	}

	for _, bad := range []string{
		"",
		"<html>not yaml</html>",
		"port: 7890\nmode: rule\n",
		"proxies:\n  - type: ss\n    server: a.com\n",
		"proxies:\n  - name: internal\n    type: mihob-node\n",
	} {
		if _, _, err := ParseMihomoProxies(bad); err == nil {
			t.Fatalf("expected error for invalid input %q", bad)
		}
	}

	up, down, total, exp, ok := ParseSubscriptionUserinfo("upload=1024; download=2048; total=1048576; expire=1800000000")
	if !ok || up != 1024 || down != 2048 || total != 1048576 || exp == nil || exp.Unix() != 1800000000 {
		t.Fatalf("unexpected parsed userinfo: up=%d down=%d total=%d exp=%v ok=%v", up, down, total, exp, ok)
	}
}

func TestMatchChainProxiesAndPlanChainEntries(t *testing.T) {
	now := time.Date(2026, time.June, 1, 12, 0, 0, 0, time.UTC)
	rawProxies := `
proxies:
  - name: HK-IEPL-01
    type: ss
    server: hk1.upstream.net
    port: 10001
    cipher: aes-128-gcm
    password: p1
  - name: HK-IEPL-02
    type: ss
    server: hk2.upstream.net
    port: 10002
    cipher: aes-128-gcm
    password: p2
  - name: JP-01
    type: trojan
    server: jp1.upstream.net
    port: 443
    password: p3
`
	parsed, _, err := ParseMihomoProxies(rawProxies)
	if err != nil {
		t.Fatalf("ParseMihomoProxies: %v", err)
	}
	encoded, _ := encodeProxyMapsJSON(parsed)
	provID := int64(3)
	inbID := int64(20)
	nodeID := int64(2)

	prov := model.RelayProvider{
		ID:          provID,
		Name:        "Upstream-A",
		Enabled:     true,
		SourceType:  model.RelayProviderSourceYAML,
		ProxiesJSON: encoded,
		ProxyCount:  len(parsed),
	}

	// MatchChainProxies: filter only, explicit only, union, all
	hkOnly, err := MatchChainProxies(&prov, nil, "^HK-")
	if err != nil || len(hkOnly) != 2 {
		t.Fatalf("expected 2 HK proxies, got %d (err=%v)", len(hkOnly), err)
	}
	union, err := MatchChainProxies(&prov, []string{"JP-01", "HK-IEPL-01"}, "^HK-")
	if err != nil || len(union) != 3 {
		t.Fatalf("expected union of 3 proxies without duplicates, got %d (err=%v)", len(union), err)
	}

	landingNode := model.Node{ID: nodeID, Name: "US-Landing", Host: "us.landing.net", Enabled: true}
	dedicatedInb := model.Inbound{
		ID: inbID, NodeID: nodeID, Name: "vless-dedicated", Listen: "0.0.0.0", Port: 443,
		Enabled: true, Settings: model.InboundSettings{RelayOnly: true},
	}

	singleRoute := model.RelayRoute{
		ID: 1, Name: "Chain-Single", Enabled: true, Mode: model.RelayRouteModeChain,
		ProviderID: &provID, TargetInboundID: &inbID,
		ChainProxies: []string{"JP-01"}, ChainStrategy: model.ChainStrategySingle,
	}
	urlTestRoute := model.RelayRoute{
		ID: 2, Name: "Chain-Auto", Enabled: true, Mode: model.RelayRouteModeChain,
		ProviderID: &provID, TargetInboundID: &inbID,
		ChainFilter: "^HK-", ChainStrategy: model.ChainStrategyURLTest,
		ChainInterval: 180, ChainTolerance: 30,
	}
	selectExposedRoute := model.RelayRoute{
		ID: 3, Name: "Chain-Select", Enabled: true, Mode: model.RelayRouteModeChain,
		ProviderID: &provID, TargetInboundID: &inbID,
		ChainFilter: "^HK-", ChainStrategy: model.ChainStrategySelect, ChainExposeGroup: true,
	}

	state := ClusterState{
		Nodes:     []model.Node{landingNode},
		Inbounds:  []model.Inbound{dedicatedInb},
		Providers: []model.RelayProvider{prov},
		Routes:    []model.RelayRoute{singleRoute, urlTestRoute, selectExposedRoute},
	}

	plan := PlanNodeServer(&landingNode, state, now)
	if plan.DisabledInboundIDs[inbID] {
		t.Fatalf("expected relay_only inbound to stay active when chain route provider is active")
	}

	entries := PlanClientEntries(&landingNode, &dedicatedInb, "US", state, now)
	if len(entries) != 3 {
		t.Fatalf("expected 3 chain client entries, got %d", len(entries))
	}
	if entries[0].DialerProxy != "_mihob_up_3_JP-01" || len(entries[0].HiddenGroups) != 0 || len(entries[0].HiddenProxies) != 1 {
		t.Fatalf("unexpected single chain entry: %+v", entries[0])
	}
	if entries[1].DialerProxy != "_mihob_chain_2" || len(entries[1].HiddenGroups) != 1 || entries[1].HiddenGroups[0]["hidden"] != true {
		t.Fatalf("unexpected url-test hidden group entry: %+v", entries[1])
	}
	if entries[2].DialerProxy != "Chain-Select · Dialer" || len(entries[2].HiddenGroups) != 1 {
		t.Fatalf("unexpected exposed select group entry: %+v", entries[2])
	}
	if _, hasHidden := entries[2].HiddenGroups[0]["hidden"]; hasHidden {
		t.Fatalf("exposed select group should not set hidden=true")
	}

	// Expired provider disables relay_only landing inbound and omits chain client entries
	expiredAt := now.Add(-time.Hour)
	state.Providers[0].ExpireAt = &expiredAt
	expiredPlan := PlanNodeServer(&landingNode, state, now)
	if !expiredPlan.DisabledInboundIDs[inbID] {
		t.Fatalf("expected relay_only inbound disabled when chain provider expired")
	}
	if expiredEntries := PlanClientEntries(&landingNode, &dedicatedInb, "US", state, now); len(expiredEntries) != 0 {
		t.Fatalf("expected 0 entries when provider expired, got %+v", expiredEntries)
	}
}

func TestValidateAndNormalizeChainRoute(t *testing.T) {
	store := newStubStore()
	provID := int64(1)
	pubInbID := int64(10)
	loopInbID := int64(11)
	nodeID := int64(2)

	store.nodes[nodeID] = model.Node{ID: nodeID, Name: "Landing", Host: "landing.example.com", Enabled: true}
	store.inbounds[pubInbID] = model.Inbound{ID: pubInbID, NodeID: nodeID, Name: "pub", Listen: "0.0.0.0", Port: 443, Enabled: true}
	store.inbounds[loopInbID] = model.Inbound{ID: loopInbID, NodeID: nodeID, Name: "loop", Listen: "127.0.0.1", Port: 10443, Enabled: true}
	store.providers[provID] = model.RelayProvider{ID: provID, Name: "Prov", Enabled: true, SourceType: model.RelayProviderSourceYAML}

	svc := NewService(store)

	badLoop := &model.RelayRoute{
		Mode: model.RelayRouteModeChain, ProviderID: &provID, TargetInboundID: &loopInbID,
	}
	if _, err := svc.ValidateAndNormalizeRoute(badLoop, 0); err == nil {
		t.Fatalf("expected loopback inbound rejection for chain route")
	}

	badRegex := &model.RelayRoute{
		Mode: model.RelayRouteModeChain, ProviderID: &provID, TargetInboundID: &pubInbID, ChainFilter: "[unclosed",
	}
	if _, err := svc.ValidateAndNormalizeRoute(badRegex, 0); err == nil {
		t.Fatalf("expected invalid chain_filter regex rejection")
	}

	okRoute := &model.RelayRoute{
		Mode: model.RelayRouteModeChain, Enabled: true, ProviderID: &provID, TargetInboundID: &pubInbID,
		EntryPort: 12345, ChainProxies: []string{" HK-1 ", "HK-1", ""}, ChainFilter: "^HK-",
	}
	affected, err := svc.ValidateAndNormalizeRoute(okRoute, 0)
	if err != nil {
		t.Fatalf("expected valid chain route, got %v", err)
	}
	if len(affected) != 1 || affected[0] != nodeID {
		t.Fatalf("expected affected node [%d], got %v", nodeID, affected)
	}
	if okRoute.EntryPort != 0 || okRoute.ChainStrategy != model.ChainStrategyURLTest || len(okRoute.ChainProxies) != 1 {
		t.Fatalf("unexpected normalized chain route: %+v", okRoute)
	}
}

func TestApplyTrafficRecordsL4RelayRouteTrafficAndSkipsLoopbackExit(t *testing.T) {
	store := newStubStore()
	svc := NewService(store)

	// Verify _mihob_relay_{id} deltas are persisted per route
	svc.ApplyTraffic(1, &protocol.TrafficReportPayload{
		Inbounds: []protocol.InboundTrafficDelta{
			{InboundName: "_mihob_relay_42", Upload: 1200, Download: 3400},
		},
	}, map[string]*model.Inbound{
		"regular-in": {ID: 1, NodeID: 1, Name: "regular-in"},
	}, time.Now().UTC())

	if got := store.routeTraffic[42]; got != [2]int64{1200, 3400} {
		t.Fatalf("expected route 42 traffic [1200, 3400], got %v", got)
	}

	// Verify ResolveExitInbound skips loopback-only inbound during auto-selection
	exitID := int64(2)
	r := &model.RelayRoute{ID: 1, Enabled: true, ExitNodeID: &exitID}
	inbounds := []model.Inbound{
		{ID: 10, NodeID: exitID, Name: "cf-loop", Listen: "127.0.0.1", Port: 10086, Enabled: true},
		{ID: 11, NodeID: exitID, Name: "pub-ss", Listen: "0.0.0.0", Port: 8443, Enabled: true},
	}
	picked := ResolveExitInbound(r, exitID, 0, inbounds)
	if picked == nil || picked.ID != 11 {
		t.Fatalf("expected non-loopback inbound 11, got %+v", picked)
	}
}
