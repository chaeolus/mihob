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
	routes         []model.RelayRoute
	inboundTraffic map[int64][2]int64
	poolTraffic    map[int64][3]int64
	resetPools     []int64
}

func newStubStore() *stubStore {
	return &stubStore{
		nodes:          make(map[int64]model.Node),
		inbounds:       make(map[int64]model.Inbound),
		pools:          make(map[int64]model.RelayPool),
		inboundTraffic: make(map[int64][2]int64),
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

func (s *stubStore) ListRelayRoutes() ([]model.RelayRoute, error) {
	out := make([]model.RelayRoute, len(s.routes))
	copy(out, s.routes)
	return out, nil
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
		ID:          poolID,
		Name:        "Transit-A",
		Enabled:     true,
		DefaultHost: "transit-a.example.net",
		TrafficQuota: model.TrafficQuota{
			TrafficLimit: 1000,
			TrafficUsed:  200,
		},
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
		ID:      poolID,
		Name:    "Transit-Pool",
		Enabled: true,
		TrafficQuota: model.TrafficQuota{
			TrafficLimit:       1000,
			TrafficUsed:        200,
			TrafficBillingMode: model.TrafficBillingBidirectional,
			TrafficMultiplier:  2.5,
		},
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
		ID:      poolID,
		Name:    "Transit-5",
		Enabled: true,
		TrafficQuota: model.TrafficQuota{
			TrafficLimit: 1000,
			TrafficUsed:  1000,
			ResetDay:     10,
			ExpireAt:     &exp,
		},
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
