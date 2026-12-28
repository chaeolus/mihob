package relay

import (
	"context"
	"fmt"
	"net"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mihob/mihob/internal/model"
	"github.com/mihob/mihob/internal/protocol"
)

// Store defines the persistence subset required by the relay domain service.
type Store interface {
	GetNode(id int64) (*model.Node, error)
	ListNodes() ([]model.Node, error)
	GetInbound(id int64) (*model.Inbound, error)
	ListInboundsByNode(nodeID int64) ([]model.Inbound, error)
	ListAllInbounds() ([]model.Inbound, error)
	AddInboundTraffic(id, up, down int64) error
	HasInboundPortConflict(nodeID int64, port int, excludeInboundID int64) (bool, error)

	ListRelayPools() ([]model.RelayPool, error)
	GetRelayPool(id int64) (*model.RelayPool, error)
	AddRelayPoolTraffic(id, up, down, usedDelta int64) error
	ResetRelayPoolTraffic(id int64) error
	UpdateRelayPoolExpireAt(id int64, expireAt time.Time) error

	ListRelayProviders() ([]model.RelayProvider, error)
	GetRelayProvider(id int64) (*model.RelayProvider, error)
	UpdateRelayProviderSync(p *model.RelayProvider) error

	ListRelayRoutes() ([]model.RelayRoute, error)
	AddRelayRouteTraffic(id, up, down int64) error
	HasRelayRoutePortConflict(nodeID int64, port int, excludeRouteID int64) (bool, error)
}

// Service encapsulates relay validation, traffic attribution, and lifecycle scheduling.
type Service struct {
	store           Store
	mu              sync.Mutex
	knownPoolActive map[int64]bool
}

func NewService(store Store) *Service {
	return &Service{
		store:           store,
		knownPoolActive: make(map[int64]bool),
	}
}

func (s *Service) ValidateAndNormalizePool(p *model.RelayPool) error {
	if p == nil {
		return fmt.Errorf("relay pool is required")
	}
	p.Name = strings.TrimSpace(p.Name)
	if p.Name == "" {
		return fmt.Errorf("pool name is required")
	}
	p.DefaultHost = strings.TrimSpace(p.DefaultHost)
	p.TrafficBillingMode = model.NormalizeTrafficBillingMode(p.TrafficBillingMode)
	if p.TrafficLimit < 0 {
		p.TrafficLimit = 0
	}
	if p.TrafficMultiplier < 0 {
		p.TrafficMultiplier = 0
	}
	if p.ResetDay < 1 || p.ResetDay > 31 {
		p.ResetDay = 1
	}
	p.BillingCycle = strings.TrimSpace(p.BillingCycle)
	p.Remark = strings.TrimSpace(p.Remark)
	return nil
}

func (s *Service) ValidateAndNormalizeProvider(p *model.RelayProvider) error {
	if p == nil {
		return fmt.Errorf("relay provider is required")
	}
	p.Name = strings.TrimSpace(p.Name)
	if p.Name == "" {
		return fmt.Errorf("provider name is required")
	}
	p.SourceType = model.NormalizeRelayProviderSource(p.SourceType)
	p.SubURL = strings.TrimSpace(p.SubURL)
	p.UserAgent = strings.TrimSpace(p.UserAgent)
	if p.UpdateInterval < 0 {
		p.UpdateInterval = 0
	}
	p.Remark = strings.TrimSpace(p.Remark)

	if p.SourceType == model.RelayProviderSourceSubscription {
		if p.SubURL == "" {
			return fmt.Errorf("subscription URL is required")
		}
		if _, err := ValidateSubscriptionURL(p.SubURL); err != nil {
			return err
		}
		if strings.TrimSpace(p.ProxiesJSON) == "" {
			p.ProxiesJSON = "[]"
		}
		return nil
	}

	if strings.TrimSpace(p.RawYAML) == "" {
		return fmt.Errorf("mihomo YAML content is required")
	}
	proxies, _, err := ParseMihomoProxies(p.RawYAML)
	if err != nil {
		return err
	}
	encoded, err := encodeProxyMapsJSON(proxies)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	p.ProxiesJSON = encoded
	p.ProxyCount = len(proxies)
	p.LastSyncAt = &now
	p.LastError = ""
	return nil
}

// SyncProvider fetches and parses the upstream Mihomo subscription (or re-parses YAML).
// On fetch/parse errors, previously cached ProxiesJSON and ProxyCount are preserved.
func (s *Service) SyncProvider(ctx context.Context, id int64) (*model.RelayProvider, error) {
	p, err := s.store.GetRelayProvider(id)
	if err != nil {
		return nil, err
	}

	if p.SourceType == model.RelayProviderSourceYAML {
		proxies, _, parseErr := ParseMihomoProxies(p.RawYAML)
		if parseErr != nil {
			p.LastError = parseErr.Error()
			_ = s.store.UpdateRelayProviderSync(p)
			return p, parseErr
		}
		encoded, encErr := encodeProxyMapsJSON(proxies)
		if encErr != nil {
			p.LastError = encErr.Error()
			_ = s.store.UpdateRelayProviderSync(p)
			return p, encErr
		}
		now := time.Now().UTC()
		p.ProxiesJSON = encoded
		p.ProxyCount = len(proxies)
		p.LastSyncAt = &now
		p.LastError = ""
		if err := s.store.UpdateRelayProviderSync(p); err != nil {
			return p, err
		}
		return p, nil
	}

	body, userinfo, fetchErr := FetchMihomoSubscription(ctx, p.SubURL, p.UserAgent)
	if fetchErr != nil {
		p.LastError = fetchErr.Error()
		_ = s.store.UpdateRelayProviderSync(p)
		return p, fetchErr
	}
	proxies, _, parseErr := ParseMihomoProxies(body)
	if parseErr != nil {
		p.LastError = parseErr.Error()
		_ = s.store.UpdateRelayProviderSync(p)
		return p, parseErr
	}
	encoded, encErr := encodeProxyMapsJSON(proxies)
	if encErr != nil {
		p.LastError = encErr.Error()
		_ = s.store.UpdateRelayProviderSync(p)
		return p, encErr
	}

	now := time.Now().UTC()
	p.ProxiesJSON = encoded
	p.ProxyCount = len(proxies)
	p.LastSyncAt = &now
	p.LastError = ""
	if up, down, total, exp, ok := ParseSubscriptionUserinfo(userinfo); ok {
		p.TrafficUpload = up
		p.TrafficDownload = down
		p.TrafficTotal = total
		p.ExpireAt = exp
	}
	if err := s.store.UpdateRelayProviderSync(p); err != nil {
		return p, err
	}
	return p, nil
}

func (s *Service) ValidateAndNormalizeRoute(r *model.RelayRoute, excludeID int64) ([]int64, error) {
	if r == nil {
		return nil, fmt.Errorf("relay route is required")
	}
	r.Name = strings.TrimSpace(r.Name)
	r.Tags = model.NormalizeTags(r.Tags)
	r.Mode = model.NormalizeRelayRouteMode(r.Mode)
	r.EntryHost = strings.TrimSpace(r.EntryHost)
	r.ShareHost = strings.TrimSpace(r.ShareHost)
	r.EntryListen = strings.TrimSpace(r.EntryListen)
	if r.EntryListen == "" {
		r.EntryListen = "0.0.0.0"
	}
	r.Network = model.NormalizeRelayNetwork(r.Network)
	r.ChainFilter = strings.TrimSpace(r.ChainFilter)
	r.ChainTestURL = strings.TrimSpace(r.ChainTestURL)

	if r.IsChain() {
		r.EntryNodeID = nil
		r.EntryHost = ""
		r.EntryListen = "0.0.0.0"
		r.EntryPort = 0
		r.ShareHost = ""
		r.TargetAddr = ""
		r.ExitNodeID = nil
		r.ExitInboundID = nil

		if r.ProviderID == nil || *r.ProviderID <= 0 {
			return nil, fmt.Errorf("provider_id is required for chain routes")
		}
		if _, err := s.store.GetRelayProvider(*r.ProviderID); err != nil {
			return nil, fmt.Errorf("relay provider not found")
		}
		if r.TargetInboundID == nil || *r.TargetInboundID <= 0 {
			return nil, fmt.Errorf("target_inbound_id is required for chain routes")
		}
		inb, err := s.store.GetInbound(*r.TargetInboundID)
		if err != nil {
			return nil, fmt.Errorf("target inbound not found")
		}
		if IsLoopbackListen(inb.Listen) {
			return nil, fmt.Errorf("chain routes cannot target a loopback-only inbound")
		}
		if r.PoolID != nil && *r.PoolID > 0 {
			if _, err := s.store.GetRelayPool(*r.PoolID); err != nil {
				return nil, fmt.Errorf("relay pool not found")
			}
		} else {
			r.PoolID = nil
		}
		if r.ChainFilter != "" {
			if _, err := regexp.Compile("(?i)" + r.ChainFilter); err != nil {
				return nil, fmt.Errorf("invalid chain_filter regex: %w", err)
			}
		}
		cleanedProxies := make([]string, 0, len(r.ChainProxies))
		seenProxy := make(map[string]bool, len(r.ChainProxies))
		for _, name := range r.ChainProxies {
			name = strings.TrimSpace(name)
			if name != "" && !seenProxy[name] {
				seenProxy[name] = true
				cleanedProxies = append(cleanedProxies, name)
			}
		}
		r.ChainProxies = cleanedProxies
		r.ChainStrategy = model.NormalizeChainStrategy(r.ChainStrategy)
		if r.ChainInterval < 0 {
			r.ChainInterval = 0
		}
		if r.ChainTolerance < 0 {
			r.ChainTolerance = 0
		}
		return []int64{inb.NodeID}, nil
	}

	if r.EntryPort < 1 || r.EntryPort > 65535 {
		return nil, fmt.Errorf("entry_port must be between 1 and 65535")
	}

	// Non-chain routes do not use provider or chain settings
	r.ProviderID = nil
	r.ChainProxies = []string{}
	r.ChainFilter = ""
	r.ChainStrategy = ""
	r.ChainTestURL = ""
	r.ChainInterval = 0
	r.ChainTolerance = 0
	r.ChainExposeGroup = false

	if r.IsExternal() {
		r.EntryNodeID = nil
		r.TargetAddr = ""
		r.ExitNodeID = nil
		r.ExitInboundID = nil

		if r.PoolID != nil && *r.PoolID > 0 {
			pool, err := s.store.GetRelayPool(*r.PoolID)
			if err != nil {
				return nil, fmt.Errorf("relay pool not found")
			}
			if r.EntryHost == "" && strings.TrimSpace(pool.DefaultHost) == "" {
				return nil, fmt.Errorf("entry_host is required when pool has no default_host")
			}
		} else {
			r.PoolID = nil
			if r.EntryHost == "" {
				return nil, fmt.Errorf("entry_host is required for external routes")
			}
		}

		if r.TargetInboundID == nil || *r.TargetInboundID <= 0 {
			return nil, fmt.Errorf("target_inbound_id is required for external routes")
		}
		inb, err := s.store.GetInbound(*r.TargetInboundID)
		if err != nil {
			return nil, fmt.Errorf("target inbound not found")
		}
		if IsLoopbackListen(inb.Listen) {
			return nil, fmt.Errorf("external routes cannot target a loopback-only inbound")
		}
		return []int64{inb.NodeID}, nil
	}

	// Managed node forward mode
	r.PoolID = nil
	r.EntryHost = ""

	if r.EntryNodeID == nil || *r.EntryNodeID <= 0 {
		return nil, fmt.Errorf("entry_node_id is required")
	}
	entryNodeID := *r.EntryNodeID
	if _, err := s.store.GetNode(entryNodeID); err != nil {
		return nil, fmt.Errorf("entry node not found")
	}

	if conflict, err := s.store.HasRelayRoutePortConflict(entryNodeID, r.EntryPort, excludeID); err != nil {
		return nil, err
	} else if conflict {
		return nil, fmt.Errorf("entry port %d is already used by another relay route on this node", r.EntryPort)
	}
	if conflict, err := s.store.HasInboundPortConflict(entryNodeID, r.EntryPort, 0); err != nil {
		return nil, err
	} else if conflict {
		return nil, fmt.Errorf("entry port %d is already used by an inbound on this node", r.EntryPort)
	}

	affected := []int64{entryNodeID}

	var targetInbound *model.Inbound
	if r.TargetInboundID != nil && *r.TargetInboundID > 0 {
		inb, err := s.store.GetInbound(*r.TargetInboundID)
		if err != nil {
			return nil, fmt.Errorf("target inbound not found")
		}
		targetInbound = inb
		r.TargetAddr = ""
		if targetInbound.NodeID == entryNodeID {
			return nil, fmt.Errorf("entry node and target node cannot be the same")
		}
		if IsLoopbackListen(targetInbound.Listen) && (r.ExitNodeID == nil || *r.ExitNodeID != targetInbound.NodeID) {
			return nil, fmt.Errorf("loopback target inbound requires exit_node_id pointing to the landing node")
		}
		affected = append(affected, targetInbound.NodeID)
	} else {
		r.TargetInboundID = nil
		r.TargetAddr = strings.TrimSpace(r.TargetAddr)
		if r.TargetAddr == "" {
			return nil, fmt.Errorf("target_inbound_id or target_addr is required")
		}
		host, portStr, err := net.SplitHostPort(r.TargetAddr)
		if err != nil || strings.TrimSpace(host) == "" {
			return nil, fmt.Errorf("target_addr must be in host:port format")
		}
		portNum, err := strconv.Atoi(portStr)
		if err != nil || portNum < 1 || portNum > 65535 {
			return nil, fmt.Errorf("target port must be between 1 and 65535")
		}
	}

	if r.ExitNodeID != nil && *r.ExitNodeID > 0 {
		if *r.ExitNodeID == entryNodeID {
			return nil, fmt.Errorf("exit_node_id cannot equal entry_node_id")
		}
		if _, err := s.store.GetNode(*r.ExitNodeID); err != nil {
			return nil, fmt.Errorf("exit node not found")
		}
		affected = append(affected, *r.ExitNodeID)

		exitInbounds, err := s.store.ListInboundsByNode(*r.ExitNodeID)
		if err != nil {
			return nil, err
		}
		if r.ExitInboundID != nil && *r.ExitInboundID > 0 {
			exitInb, err := s.store.GetInbound(*r.ExitInboundID)
			if err != nil || exitInb.NodeID != *r.ExitNodeID {
				return nil, fmt.Errorf("exit_inbound_id not found on exit node")
			}
			if exitInb.ID == 0 || (IsLoopbackListen(exitInb.Listen) && strings.TrimSpace(exitInb.Settings.ClientServer) == "") {
				return nil, fmt.Errorf("exit_inbound_id cannot be a loopback-only inbound")
			}
			if targetInbound != nil && exitInb.ID == targetInbound.ID {
				return nil, fmt.Errorf("exit_inbound_id cannot be the same as target_inbound_id")
			}
		} else {
			r.ExitInboundID = nil
			var targetID int64
			if targetInbound != nil {
				targetID = targetInbound.ID
			}
			if ResolveExitInbound(r, *r.ExitNodeID, targetID, exitInbounds) == nil {
				return nil, fmt.Errorf("no eligible enabled inbound found on exit node")
			}
		}
	} else {
		r.ExitNodeID = nil
		r.ExitInboundID = nil
	}

	return affected, nil
}

func (s *Service) AffectedNodesForRoute(r *model.RelayRoute) []int64 {
	if r == nil {
		return nil
	}
	inbounds, _ := s.store.ListAllInbounds()
	return AffectedNodesForRoute(r, inbounds)
}

func (s *Service) AffectedNodesForPool(poolID int64) []int64 {
	if poolID <= 0 {
		return nil
	}
	routes, _ := s.store.ListRelayRoutes()
	inbounds, _ := s.store.ListAllInbounds()
	return AffectedNodesForPool(poolID, routes, inbounds)
}

func (s *Service) AffectedNodesForProvider(providerID int64) []int64 {
	if providerID <= 0 {
		return nil
	}
	routes, _ := s.store.ListRelayRoutes()
	inbounds, _ := s.store.ListAllInbounds()
	nodes, _ := s.store.ListNodes()
	return AffectedNodesForProvider(providerID, routes, inbounds, nodes...)
}

// TrafficBatchDeltas contains the inbound, relay route, and relay pool traffic deltas
// computed from a single agent traffic report so the caller can commit them in one WAL tx.
type TrafficBatchDeltas struct {
	MultiplierOverrides map[string]float64
	NodesToSync         []int64
	Inbounds            []InboundDelta
	RelayRoutes         []RouteDelta
	RelayPools          []PoolDelta
}

type InboundDelta struct {
	InboundID int64
	Upload    int64
	Download  int64
}

type RouteDelta struct {
	RouteID  int64
	Upload   int64
	Download int64
}

type PoolDelta struct {
	PoolID    int64
	Upload    int64
	Download  int64
	UsedDelta int64
}

// PlanTraffic computes per-inbound, relay-route, and relay-pool traffic deltas without
// issuing individual SQLite writes. Callers commit the returned deltas inside one batch tx.
func (s *Service) PlanTraffic(
	nodeID int64,
	report *protocol.TrafficReportPayload,
	inboundByName map[string]*model.Inbound,
	now time.Time,
) TrafficBatchDeltas {
	res := TrafficBatchDeltas{
		MultiplierOverrides: make(map[string]float64),
	}
	if s == nil || report == nil || len(inboundByName) == 0 {
		return res
	}

	inboundTraffic := report.Inbounds
	if len(inboundTraffic) == 0 && len(report.Users) > 0 {
		byName := make(map[string][2]int64)
		for _, uDelta := range report.Users {
			if uDelta.InboundName == "" || uDelta.InboundUser == model.RelayUsername {
				continue
			}
			cur := byName[uDelta.InboundName]
			cur[0] += uDelta.Upload
			cur[1] += uDelta.Download
			byName[uDelta.InboundName] = cur
		}
		inboundTraffic = make([]protocol.InboundTrafficDelta, 0, len(byName))
		for name, v := range byName {
			inboundTraffic = append(inboundTraffic, protocol.InboundTrafficDelta{
				InboundName: name,
				Upload:      v[0],
				Download:    v[1],
			})
		}
	}
	if len(inboundTraffic) == 0 {
		return res
	}

	pools, _ := s.store.ListRelayPools()
	poolByID := make(map[int64]*model.RelayPool, len(pools))
	for i := range pools {
		poolByID[pools[i].ID] = &pools[i]
	}

	// Only load routes when at least one relay pool exists (and reuse them on quota cutoff).
	var routes []model.RelayRoute
	poolsByInbound := make(map[int64][]*model.RelayPool)
	if len(pools) > 0 {
		routes, _ = s.store.ListRelayRoutes()
		seenPoolOnInbound := make(map[int64]map[int64]bool)
		for i := range routes {
			r := &routes[i]
			if !r.Enabled || (!r.IsExternal() && !r.IsChain()) || r.TargetInboundID == nil || r.PoolID == nil {
				continue
			}
			pool := poolByID[*r.PoolID]
			if pool == nil || !pool.IsActive(now) {
				continue
			}
			tid := *r.TargetInboundID
			if seenPoolOnInbound[tid] == nil {
				seenPoolOnInbound[tid] = make(map[int64]bool)
			}
			if !seenPoolOnInbound[tid][pool.ID] {
				seenPoolOnInbound[tid][pool.ID] = true
				poolsByInbound[tid] = append(poolsByInbound[tid], pool)
			}
		}
	}

	syncSeen := make(map[int64]bool)
	markSync := func(nid int64) {
		if nid > 0 && !syncSeen[nid] {
			syncSeen[nid] = true
			res.NodesToSync = append(res.NodesToSync, nid)
		}
	}

	var allInbounds []model.Inbound
	inboundsLoaded := false

	for _, inDelta := range inboundTraffic {
		if inDelta.InboundName == "" || (inDelta.Upload <= 0 && inDelta.Download <= 0) {
			continue
		}
		if idStr, ok := strings.CutPrefix(inDelta.InboundName, ListenerPrefix); ok {
			if routeID, err := strconv.ParseInt(idStr, 10, 64); err == nil && routeID > 0 {
				res.RelayRoutes = append(res.RelayRoutes, RouteDelta{
					RouteID:  routeID,
					Upload:   inDelta.Upload,
					Download: inDelta.Download,
				})
			}
			continue
		}
		inb := inboundByName[inDelta.InboundName]
		if inb == nil {
			continue
		}
		res.Inbounds = append(res.Inbounds, InboundDelta{
			InboundID: inb.ID,
			Upload:    inDelta.Upload,
			Download:  inDelta.Download,
		})

		boundPools := poolsByInbound[inb.ID]
		if len(boundPools) != 1 {
			continue
		}
		pool := boundPools[0]
		if pool.TrafficMultiplier > 0 {
			res.MultiplierOverrides[inDelta.InboundName] = pool.TrafficMultiplier
		}
		pUp, pDown, pUsedDelta := pool.ComputeMihomoDelta(inDelta.Upload, inDelta.Download)
		if pUp > 0 || pDown > 0 || pUsedDelta > 0 {
			wasExceeded := pool.IsQuotaExceeded()
			res.RelayPools = append(res.RelayPools, PoolDelta{
				PoolID:    pool.ID,
				Upload:    pUp,
				Download:  pDown,
				UsedDelta: pUsedDelta,
			})
			pool.TrafficUsed += pUsedDelta
			if !wasExceeded && pool.IsQuotaExceeded() {
				markSync(nodeID)
				if !inboundsLoaded {
					allInbounds, _ = s.store.ListAllInbounds()
					inboundsLoaded = true
				}
				for _, nid := range AffectedNodesForPool(pool.ID, routes, allInbounds) {
					markSync(nid)
				}
			}
		}
	}

	return res
}

// ApplyTraffic records per-inbound traffic deltas on nodeID, credits uniquely bound active
// relay pools (deduplicating multiple routes belonging to the same pool), and returns:
//   - multiplierOverrides: inbound name -> pool multiplier override (> 0)
//   - nodesToSync: nodes that must immediately reload (e.g., dedicated landing listener cutoff)
func (s *Service) ApplyTraffic(
	nodeID int64,
	report *protocol.TrafficReportPayload,
	inboundByName map[string]*model.Inbound,
	now time.Time,
) (multiplierOverrides map[string]float64, nodesToSync []int64) {
	planned := s.PlanTraffic(nodeID, report, inboundByName, now)
	for _, rt := range planned.RelayRoutes {
		_ = s.store.AddRelayRouteTraffic(rt.RouteID, rt.Upload, rt.Download)
	}
	for _, in := range planned.Inbounds {
		_ = s.store.AddInboundTraffic(in.InboundID, in.Upload, in.Download)
	}
	for _, pl := range planned.RelayPools {
		_ = s.store.AddRelayPoolTraffic(pl.PoolID, pl.Upload, pl.Download, pl.UsedDelta)
	}
	return planned.MultiplierOverrides, planned.NodesToSync
}

// Tick evaluates relay pool monthly resets and expiration transitions, returning node IDs to resync.
func (s *Service) Tick(now time.Time, loc *time.Location) []int64 {
	if s == nil {
		return nil
	}
	pools, err := s.store.ListRelayPools()
	if err != nil {
		return nil
	}
	routes, _ := s.store.ListRelayRoutes()
	inbounds, _ := s.store.ListAllInbounds()

	syncSeen := make(map[int64]bool)
	var nodesToSync []int64
	markPoolNodes := func(poolID int64) {
		for _, nid := range AffectedNodesForPool(poolID, routes, inbounds) {
			if !syncSeen[nid] {
				syncSeen[nid] = true
				nodesToSync = append(nodesToSync, nid)
			}
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	liveIDs := make(map[int64]bool, len(pools))
	for i := range pools {
		p := pools[i]
		liveIDs[p.ID] = true

		wasExpired := p.IsExpired(now)
		if nextExp, ok := p.AdvanceExpireAt(now, loc); ok {
			if err := s.store.UpdateRelayPoolExpireAt(p.ID, nextExp); err == nil {
				p.ExpireAt = &nextExp
				if wasExpired {
					markPoolNodes(p.ID)
				}
			}
		}

		if p.ShouldReset(now, loc) {
			wasExceeded := p.IsQuotaExceeded()
			if err := s.store.ResetRelayPoolTraffic(p.ID); err == nil {
				p.TrafficUsed = 0
				if wasExceeded {
					markPoolNodes(p.ID)
				}
			}
		}

		active := p.IsActive(now)
		if prev, exists := s.knownPoolActive[p.ID]; exists && prev != active {
			markPoolNodes(p.ID)
		}
		s.knownPoolActive[p.ID] = active
	}

	for id := range s.knownPoolActive {
		if !liveIDs[id] {
			delete(s.knownPoolActive, id)
		}
	}

	return nodesToSync
}

// TickProviders runs scheduled refreshes for enabled subscription providers whose update interval has elapsed.
// Providers are refreshed with bounded concurrency and independent per-provider timeouts so one slow
// upstream subscription cannot starve the remaining providers.
func (s *Service) TickProviders(ctx context.Context, now time.Time) []int64 {
	if s == nil {
		return nil
	}
	providers, err := s.store.ListRelayProviders()
	if err != nil {
		return nil
	}
	var dueProviders []int64
	for i := range providers {
		p := &providers[i]
		if !p.Enabled || p.SourceType != model.RelayProviderSourceSubscription || p.UpdateInterval <= 0 {
			continue
		}
		if p.LastSyncAt == nil || now.Sub(*p.LastSyncAt) >= time.Duration(p.UpdateInterval)*time.Hour {
			dueProviders = append(dueProviders, p.ID)
		}
	}
	if len(dueProviders) == 0 {
		return nil
	}

	routes, _ := s.store.ListRelayRoutes()
	inbounds, _ := s.store.ListAllInbounds()
	nodes, _ := s.store.ListNodes()

	const maxConcurrent = 4
	sem := make(chan struct{}, maxConcurrent)
	var (
		wg          sync.WaitGroup
		mu          sync.Mutex
		syncSeen    = make(map[int64]bool)
		nodesToSync []int64
	)

	for _, pid := range dueProviders {
		if ctx.Err() != nil {
			break
		}
		sem <- struct{}{}
		wg.Add(1)
		go func(providerID int64) {
			defer wg.Done()
			defer func() { <-sem }()

			pCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
			defer cancel()
			if _, syncErr := s.SyncProvider(pCtx, providerID); syncErr != nil {
				return
			}
			affected := AffectedNodesForProvider(providerID, routes, inbounds, nodes...)
			if len(affected) == 0 {
				return
			}
			mu.Lock()
			for _, nid := range affected {
				if !syncSeen[nid] {
					syncSeen[nid] = true
					nodesToSync = append(nodesToSync, nid)
				}
			}
			mu.Unlock()
		}(pid)
	}
	wg.Wait()
	return nodesToSync
}
