package relay

import (
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/mihob/mihob/internal/model"
)

// ClusterState captures the snapshot needed to plan relay server configs,
// client subscriptions, and cluster push dependencies.
type ClusterState struct {
	Nodes     []model.Node
	Inbounds  []model.Inbound
	Pools     []model.RelayPool
	Providers []model.RelayProvider
	Routes    []model.RelayRoute
}

// TunnelSpec describes an active L4 tunnel listener and optional encrypted exit hop
// to emit on a managed entry node.
type TunnelSpec struct {
	RouteID     int64
	Listen      string
	Port        int
	Network     []string
	TargetAddr  string
	ExitNode    *model.Node
	ExitInbound *model.Inbound
}

// ServerPlan contains the relay-derived instructions for generating a node's server config.
type ServerPlan struct {
	DisabledInboundIDs map[int64]bool
	Tunnels            []TunnelSpec
}

// ClientEntry describes a single relay endpoint entry to emit in a user's client subscription.
type ClientEntry struct {
	Name          string
	Server        string
	Port          int
	DialerProxy   string
	RouteTags     []string
	HiddenProxies []map[string]any
	HiddenGroups  []map[string]any
}

// TopologyEdges summarizes enabled node-to-node forwarding dependencies across the cluster.
type TopologyEdges struct {
	ExitInboundIDs  map[int64]bool
	ReferrersByNode map[int64][]int64
	TargetsByNode   map[int64][]int64
}

const ListenerPrefix = "_mihob_relay_"

func ListenerName(routeID int64) string {
	return fmt.Sprintf("%s%d", ListenerPrefix, routeID)
}

func ProxyName(routeID int64) string {
	return fmt.Sprintf("_mihob_tunnel_%d", routeID)
}

// IsLoopbackListen reports whether listen binds strictly to loopback.
func IsLoopbackListen(listen string) bool {
	s := strings.TrimSpace(listen)
	if s == "" {
		return false
	}
	if strings.EqualFold(s, "localhost") {
		return true
	}
	ip := net.ParseIP(strings.Trim(s, "[]"))
	return ip != nil && ip.IsLoopback()
}

func FindNodeByID(id int64, nodes []model.Node) *model.Node {
	for i := range nodes {
		if nodes[i].ID == id {
			return &nodes[i]
		}
	}
	return nil
}

func FindInboundByID(id int64, inbounds []model.Inbound) *model.Inbound {
	for i := range inbounds {
		if inbounds[i].ID == id {
			return &inbounds[i]
		}
	}
	return nil
}

func nonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// ResolveExitInbound picks the enabled inbound on exitNodeID used as the tunnel hop,
// excluding targetInboundID when exitNodeID equals the landing node and skipping loopback-only
// listeners without a ClientServer override during auto-selection.
func ResolveExitInbound(r *model.RelayRoute, exitNodeID, targetInboundID int64, inbounds []model.Inbound) *model.Inbound {
	if r == nil || exitNodeID <= 0 {
		return nil
	}
	isReachable := func(in *model.Inbound) bool {
		return !IsLoopbackListen(in.Listen) || strings.TrimSpace(in.Settings.ClientServer) != ""
	}
	if r.ExitInboundID != nil {
		for i := range inbounds {
			in := &inbounds[i]
			if in.ID == *r.ExitInboundID && in.NodeID == exitNodeID && in.Enabled {
				if targetInboundID > 0 && in.ID == targetInboundID {
					return nil
				}
				if !isReachable(in) {
					return nil
				}
				return in
			}
		}
		return nil
	}
	for i := range inbounds {
		in := &inbounds[i]
		if in.NodeID == exitNodeID && in.Enabled && isReachable(in) {
			if targetInboundID > 0 && in.ID == targetInboundID {
				continue
			}
			return in
		}
	}
	return nil
}

// ResolveRouteRuntime resolves the target host:port and optional encrypted exit hop for a managed node route.
func ResolveRouteRuntime(r *model.RelayRoute, nodes []model.Node, inbounds []model.Inbound) (targetAddr string, exitNode *model.Node, exitInbound *model.Inbound, ok bool) {
	return ResolveRouteRuntimeAt(r, nodes, inbounds, time.Now().UTC())
}

// ResolveRouteRuntimeAt resolves the target host:port and optional encrypted exit hop at time now.
func ResolveRouteRuntimeAt(r *model.RelayRoute, nodes []model.Node, inbounds []model.Inbound, now time.Time) (targetAddr string, exitNode *model.Node, exitInbound *model.Inbound, ok bool) {
	if r == nil || !r.Enabled || r.IsExternal() || r.EntryNodeID == nil || *r.EntryNodeID <= 0 || r.EntryPort < 1 || r.EntryPort > 65535 {
		return "", nil, nil, false
	}
	entryNodeID := *r.EntryNodeID

	var targetInbound *model.Inbound
	var targetNode *model.Node
	var targetInboundID int64
	if r.TargetInboundID != nil {
		targetInboundID = *r.TargetInboundID
		targetInbound = FindInboundByID(targetInboundID, inbounds)
		if targetInbound == nil || !targetInbound.Enabled {
			return "", nil, nil, false
		}
		targetNode = FindNodeByID(targetInbound.NodeID, nodes)
		if targetNode == nil || !targetNode.IsActive(now) {
			return "", nil, nil, false
		}
		if targetNode.ID == entryNodeID {
			return "", nil, nil, false
		}
	}

	if r.ExitNodeID != nil {
		if *r.ExitNodeID == entryNodeID {
			return "", nil, nil, false
		}
		exitNode = FindNodeByID(*r.ExitNodeID, nodes)
		if exitNode == nil || !exitNode.IsActive(now) {
			return "", nil, nil, false
		}
		exitInbound = ResolveExitInbound(r, exitNode.ID, targetInboundID, inbounds)
		if exitInbound == nil {
			return "", nil, nil, false
		}
	}

	if targetInbound != nil && targetNode != nil {
		if exitNode != nil && exitNode.ID == targetNode.ID {
			host := "127.0.0.1"
			if IsLoopbackListen(targetInbound.Listen) && !strings.EqualFold(strings.TrimSpace(targetInbound.Listen), "localhost") {
				host = strings.Trim(strings.TrimSpace(targetInbound.Listen), "[]")
			}
			targetAddr = net.JoinHostPort(host, strconv.Itoa(targetInbound.Port))
		} else {
			if IsLoopbackListen(targetInbound.Listen) {
				return "", nil, nil, false
			}
			host := strings.TrimSpace(targetNode.Host)
			if host == "" {
				return "", nil, nil, false
			}
			targetAddr = net.JoinHostPort(strings.Trim(host, "[]"), strconv.Itoa(targetInbound.Port))
		}
	} else {
		targetAddr = strings.TrimSpace(r.TargetAddr)
		if targetAddr == "" {
			return "", nil, nil, false
		}
	}

	return targetAddr, exitNode, exitInbound, true
}

func indexPools(pools []model.RelayPool) map[int64]*model.RelayPool {
	out := make(map[int64]*model.RelayPool, len(pools))
	for i := range pools {
		out[pools[i].ID] = &pools[i]
	}
	return out
}

func indexProviders(providers []model.RelayProvider) map[int64]*model.RelayProvider {
	out := make(map[int64]*model.RelayProvider, len(providers))
	for i := range providers {
		out[providers[i].ID] = &providers[i]
	}
	return out
}

// ClusterIndex caches ID lookup maps and parsed provider proxy lists across repeated
// PlanClientEntries / PlanNodeServer calls within a single render or push cycle.
type ClusterIndex struct {
	State                 ClusterState
	NodeByID              map[int64]*model.Node
	InboundByID           map[int64]*model.Inbound
	InboundsByNode        map[int64][]*model.Inbound
	PoolByID              map[int64]*model.RelayPool
	ProviderByID          map[int64]*model.RelayProvider
	RoutesByTargetInbound map[int64][]*model.RelayRoute
	providerProxies       map[int64][]map[string]any
}

func BuildClusterIndex(state ClusterState) *ClusterIndex {
	idx := &ClusterIndex{
		State:                 state,
		NodeByID:              make(map[int64]*model.Node, len(state.Nodes)),
		InboundByID:           make(map[int64]*model.Inbound, len(state.Inbounds)),
		InboundsByNode:        make(map[int64][]*model.Inbound, len(state.Nodes)),
		PoolByID:              indexPools(state.Pools),
		ProviderByID:          indexProviders(state.Providers),
		RoutesByTargetInbound: make(map[int64][]*model.RelayRoute),
		providerProxies:       make(map[int64][]map[string]any, len(state.Providers)),
	}
	for i := range state.Nodes {
		n := &state.Nodes[i]
		idx.NodeByID[n.ID] = n
	}
	for i := range state.Inbounds {
		in := &state.Inbounds[i]
		idx.InboundByID[in.ID] = in
		idx.InboundsByNode[in.NodeID] = append(idx.InboundsByNode[in.NodeID], in)
	}
	for i := range state.Routes {
		r := &state.Routes[i]
		if r.TargetInboundID != nil && *r.TargetInboundID > 0 {
			tid := *r.TargetInboundID
			idx.RoutesByTargetInbound[tid] = append(idx.RoutesByTargetInbound[tid], r)
		}
	}
	return idx
}

func (idx *ClusterIndex) ProviderProxyMaps(prov *model.RelayProvider) []map[string]any {
	if prov == nil {
		return nil
	}
	if cached, ok := idx.providerProxies[prov.ID]; ok {
		return cached
	}
	parsed := prov.ParsedProxyMaps()
	idx.providerProxies[prov.ID] = parsed
	return parsed
}

// IsRouteActive reports whether a relay route and its bound pool/provider (if any) are currently active.
func IsRouteActive(
	r *model.RelayRoute,
	poolByID map[int64]*model.RelayPool,
	providerByID map[int64]*model.RelayProvider,
	now time.Time,
) bool {
	return isRouteActiveWithNodes(r, nil, poolByID, providerByID, now)
}

func isRouteActiveWithNodes(
	r *model.RelayRoute,
	nodeByID map[int64]*model.Node,
	poolByID map[int64]*model.RelayPool,
	providerByID map[int64]*model.RelayProvider,
	now time.Time,
) bool {
	if r == nil || !r.Enabled {
		return false
	}
	if !r.IsExternal() && !r.IsChain() && len(nodeByID) > 0 {
		if r.EntryNodeID == nil || *r.EntryNodeID <= 0 {
			return false
		}
		entry := nodeByID[*r.EntryNodeID]
		if entry == nil || !entry.IsActive(now) {
			return false
		}
	}
	if r.IsExternal() && r.PoolID != nil {
		pool := poolByID[*r.PoolID]
		if pool == nil || !pool.IsActive(now) {
			return false
		}
	}
	if r.IsChain() {
		if r.ProviderID == nil {
			return false
		}
		prov := providerByID[*r.ProviderID]
		if prov == nil || !prov.IsActive(now) {
			return false
		}
		if r.PoolID != nil {
			pool := poolByID[*r.PoolID]
			if pool == nil || !pool.IsActive(now) {
				return false
			}
		}
	}
	return true
}

// ResolveExternalEntryHost resolves the client server host for an external route.
func ResolveExternalEntryHost(r *model.RelayRoute, pool *model.RelayPool) string {
	var poolHost string
	if pool != nil {
		poolHost = pool.DefaultHost
	}
	return nonEmpty(r.ShareHost, r.EntryHost, poolHost)
}

// PlanNodeServer computes disabled relay-only landing inbounds and active L4 tunnels for node.
func PlanNodeServer(node *model.Node, state ClusterState, now time.Time) ServerPlan {
	return PlanNodeServerWithIndex(node, BuildClusterIndex(state), now)
}

// PlanNodeServerWithIndex is the indexed counterpart to PlanNodeServer for batch config pushes.
func PlanNodeServerWithIndex(node *model.Node, idx *ClusterIndex, now time.Time) ServerPlan {
	plan := ServerPlan{
		DisabledInboundIDs: make(map[int64]bool),
	}
	if node == nil || idx == nil || len(idx.State.Routes) == 0 {
		return plan
	}

	hasProtectedRoute := make(map[int64]bool)
	hasActiveRoute := make(map[int64]bool)
	for i := range idx.State.Routes {
		r := &idx.State.Routes[i]
		if r.TargetInboundID == nil {
			continue
		}
		tid := *r.TargetInboundID
		if r.IsExternal() || r.IsChain() {
			hasProtectedRoute[tid] = true
		}
		if isRouteActiveWithNodes(r, idx.NodeByID, idx.PoolByID, idx.ProviderByID, now) {
			hasActiveRoute[tid] = true
		}
	}

	for _, in := range idx.InboundsByNode[node.ID] {
		if in.Settings.RelayOnly && hasProtectedRoute[in.ID] && !hasActiveRoute[in.ID] {
			plan.DisabledInboundIDs[in.ID] = true
		}
	}

	for i := range idx.State.Routes {
		r := &idx.State.Routes[i]
		if !r.Enabled || r.IsExternal() || r.IsChain() || r.EntryNodeID == nil || *r.EntryNodeID != node.ID {
			continue
		}
		targetAddr, exitNode, exitInbound, ok := ResolveRouteRuntimeAt(r, idx.State.Nodes, idx.State.Inbounds, now)
		if !ok {
			continue
		}
		listen := strings.TrimSpace(r.EntryListen)
		if listen == "" {
			listen = "0.0.0.0"
		}
		plan.Tunnels = append(plan.Tunnels, TunnelSpec{
			RouteID:     r.ID,
			Listen:      listen,
			Port:        r.EntryPort,
			Network:     model.RelayNetworkSlice(r.Network),
			TargetAddr:  targetAddr,
			ExitNode:    exitNode,
			ExitInbound: exitInbound,
		})
	}

	return plan
}

// PlanClientEntries expands all active relay routes targeting inbound into client subscription endpoints.
func PlanClientEntries(node *model.Node, inbound *model.Inbound, baseName string, state ClusterState, now time.Time) []ClientEntry {
	return PlanClientEntriesWithIndex(node, inbound, baseName, BuildClusterIndex(state), now)
}

// PlanClientEntriesWithIndex avoids rebuilding maps and re-parsing provider JSON across inbounds.
func PlanClientEntriesWithIndex(node *model.Node, inbound *model.Inbound, baseName string, idx *ClusterIndex, now time.Time) []ClientEntry {
	if node == nil || inbound == nil || idx == nil || len(idx.State.Routes) == 0 {
		return nil
	}

	routes := idx.RoutesByTargetInbound[inbound.ID]
	if len(routes) == 0 {
		return nil
	}

	poolByID := idx.PoolByID
	providerByID := idx.ProviderByID
	nodeByID := idx.NodeByID
	usedGroupNames := make(map[string]bool)

	var entries []ClientEntry
	for _, r := range routes {
		if !r.IsChain() && r.EntryPort <= 0 {
			continue
		}
		if !isRouteActiveWithNodes(r, nodeByID, poolByID, providerByID, now) {
			continue
		}

		if r.IsChain() {
			if IsLoopbackListen(inbound.Listen) || r.ProviderID == nil {
				continue
			}
			prov := providerByID[*r.ProviderID]
			if prov == nil {
				continue
			}
			matched, err := matchChainProxiesFromSlice(idx.ProviderProxyMaps(prov), r.ChainProxies, r.ChainFilter)
			if err != nil || len(matched) == 0 {
				continue
			}

			isolated := make([]map[string]any, 0, len(matched))
			proxyNames := make([]string, 0, len(matched))
			for _, p := range matched {
				origName := strings.TrimSpace(asScalarString(p["name"]))
				if origName == "" {
					continue
				}
				isolatedName := fmt.Sprintf("_mihob_up_%d_%s", prov.ID, origName)
				p["name"] = isolatedName
				isolated = append(isolated, p)
				proxyNames = append(proxyNames, isolatedName)
			}
			if len(isolated) == 0 {
				continue
			}

			displayName := nonEmpty(r.Name, fmt.Sprintf("%s → %s", prov.Name, baseName))
			strategy := model.NormalizeChainStrategy(r.ChainStrategy)

			if strategy == model.ChainStrategySingle || (len(isolated) == 1 && strategy != model.ChainStrategySelect) {
				entries = append(entries, ClientEntry{
					Name:          displayName,
					DialerProxy:   proxyNames[0],
					RouteTags:     r.Tags,
					HiddenProxies: []map[string]any{isolated[0]},
				})
				continue
			}

			groupName := fmt.Sprintf("_mihob_chain_%d", r.ID)
			if r.ChainExposeGroup {
				candidate := fmt.Sprintf("%s · Dialer", displayName)
				if usedGroupNames[candidate] {
					candidate = fmt.Sprintf("%s · Dialer #%d", displayName, r.ID)
				}
				usedGroupNames[candidate] = true
				groupName = candidate
			}
			group := map[string]any{
				"name":    groupName,
				"type":    strategy,
				"proxies": proxyNames,
			}
			if !r.ChainExposeGroup {
				group["hidden"] = true
			}
			if strategy == model.ChainStrategyURLTest || strategy == model.ChainStrategyFallback {
				testURL := nonEmpty(r.ChainTestURL, "https://www.gstatic.com/generate_204")
				interval := r.ChainInterval
				if interval <= 0 {
					interval = 300
				}
				group["url"] = testURL
				group["interval"] = interval
				if strategy == model.ChainStrategyURLTest {
					tol := r.ChainTolerance
					if tol <= 0 {
						tol = 50
					}
					group["tolerance"] = tol
				}
			}

			entries = append(entries, ClientEntry{
				Name:          displayName,
				DialerProxy:   groupName,
				RouteTags:     r.Tags,
				HiddenProxies: isolated,
				HiddenGroups:  []map[string]any{group},
			})
			continue
		}

		var serverHost string
		var labelPrefix string

		if r.IsExternal() {
			if IsLoopbackListen(inbound.Listen) {
				continue
			}
			var pool *model.RelayPool
			if r.PoolID != nil {
				pool = poolByID[*r.PoolID]
			}
			serverHost = ResolveExternalEntryHost(r, pool)
			if serverHost == "" {
				continue
			}
			if pool != nil && strings.TrimSpace(pool.Name) != "" {
				labelPrefix = strings.TrimSpace(pool.Name)
			} else {
				labelPrefix = nonEmpty(r.EntryHost, serverHost)
			}
		} else {
			if r.EntryNodeID == nil {
				continue
			}
			entryNode := nodeByID[*r.EntryNodeID]
			if entryNode == nil || !entryNode.IsActive(now) || entryNode.ID == node.ID {
				continue
			}
			if r.ExitNodeID != nil {
				exitNode := nodeByID[*r.ExitNodeID]
				if exitNode == nil || !exitNode.IsActive(now) || exitNode.ID == entryNode.ID {
					continue
				}
			}
			if IsLoopbackListen(inbound.Listen) && (r.ExitNodeID == nil || *r.ExitNodeID != node.ID) {
				continue
			}
			serverHost = nonEmpty(r.ShareHost, entryNode.Host)
			if serverHost == "" {
				continue
			}
			labelPrefix = entryNode.Name
		}

		name := nonEmpty(r.Name, fmt.Sprintf("%s → %s", labelPrefix, baseName))
		entries = append(entries, ClientEntry{
			Name:      name,
			Server:    serverHost,
			Port:      r.EntryPort,
			RouteTags: r.Tags,
		})
	}
	return entries
}

// BuildTopologyEdges computes push-sync dependencies and exit inbound IDs for node routes.
func BuildTopologyEdges(state ClusterState) TopologyEdges {
	edges := TopologyEdges{
		ExitInboundIDs:  make(map[int64]bool),
		ReferrersByNode: make(map[int64][]int64),
		TargetsByNode:   make(map[int64][]int64),
	}
	refSeen := make(map[int64]map[int64]bool)
	tgtSeen := make(map[int64]map[int64]bool)
	addEdge := func(fromNodeID, toNodeID int64) {
		if fromNodeID <= 0 || toNodeID <= 0 || fromNodeID == toNodeID {
			return
		}
		if refSeen[toNodeID] == nil {
			refSeen[toNodeID] = make(map[int64]bool)
		}
		if !refSeen[toNodeID][fromNodeID] {
			refSeen[toNodeID][fromNodeID] = true
			edges.ReferrersByNode[toNodeID] = append(edges.ReferrersByNode[toNodeID], fromNodeID)
		}
		if tgtSeen[fromNodeID] == nil {
			tgtSeen[fromNodeID] = make(map[int64]bool)
		}
		if !tgtSeen[fromNodeID][toNodeID] {
			tgtSeen[fromNodeID][toNodeID] = true
			edges.TargetsByNode[fromNodeID] = append(edges.TargetsByNode[fromNodeID], toNodeID)
		}
	}

	now := time.Now().UTC()
	for i := range state.Routes {
		r := &state.Routes[i]
		if !r.Enabled || r.IsExternal() || r.IsChain() || r.EntryNodeID == nil || *r.EntryNodeID <= 0 {
			continue
		}
		entryNode := FindNodeByID(*r.EntryNodeID, state.Nodes)
		if entryNode == nil || !entryNode.IsActive(now) {
			continue
		}
		var targetInboundID int64
		if r.TargetInboundID != nil {
			targetInboundID = *r.TargetInboundID
			if targetInbound := FindInboundByID(targetInboundID, state.Inbounds); targetInbound != nil {
				addEdge(entryNode.ID, targetInbound.NodeID)
			}
		}
		if r.ExitNodeID != nil {
			exitNode := FindNodeByID(*r.ExitNodeID, state.Nodes)
			if exitNode != nil && exitNode.IsActive(now) {
				addEdge(entryNode.ID, exitNode.ID)
				if exitInbound := ResolveExitInbound(r, exitNode.ID, targetInboundID, state.Inbounds); exitInbound != nil {
					edges.ExitInboundIDs[exitInbound.ID] = true
				}
			}
		}
	}

	return edges
}

// AffectedNodesForRoute returns all node IDs impacted by changes to r.
func AffectedNodesForRoute(r *model.RelayRoute, inbounds []model.Inbound) []int64 {
	if r == nil {
		return nil
	}
	seen := make(map[int64]bool)
	var ids []int64
	add := func(id int64) {
		if id > 0 && !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	if r.EntryNodeID != nil {
		add(*r.EntryNodeID)
	}
	if r.ExitNodeID != nil {
		add(*r.ExitNodeID)
	}
	if r.TargetInboundID != nil {
		if inb := FindInboundByID(*r.TargetInboundID, inbounds); inb != nil {
			add(inb.NodeID)
		}
	}
	return ids
}

// AffectedNodesForPool returns all node IDs carrying routes bound to poolID.
func AffectedNodesForPool(poolID int64, routes []model.RelayRoute, inbounds []model.Inbound) []int64 {
	if poolID <= 0 {
		return nil
	}
	seen := make(map[int64]bool)
	var ids []int64
	for i := range routes {
		r := &routes[i]
		if r.PoolID == nil || *r.PoolID != poolID {
			continue
		}
		for _, nid := range AffectedNodesForRoute(r, inbounds) {
			if !seen[nid] {
				seen[nid] = true
				ids = append(ids, nid)
			}
		}
	}
	return ids
}

// AffectedNodesForProvider returns all node IDs carrying routes or outbound configs bound to providerID.
func AffectedNodesForProvider(providerID int64, routes []model.RelayRoute, inbounds []model.Inbound, nodes ...model.Node) []int64 {
	if providerID <= 0 {
		return nil
	}
	seen := make(map[int64]bool)
	var ids []int64
	for i := range routes {
		r := &routes[i]
		if r.ProviderID == nil || *r.ProviderID != providerID {
			continue
		}
		for _, nid := range AffectedNodesForRoute(r, inbounds) {
			if !seen[nid] {
				seen[nid] = true
				ids = append(ids, nid)
			}
		}
	}
	for i := range nodes {
		n := &nodes[i]
		for _, ob := range n.OutboundConfig.Outbounds {
			if ob.Enabled && ob.Type == model.OutboundTypeProvider && ob.ProviderID != nil && *ob.ProviderID == providerID {
				if !seen[n.ID] {
					seen[n.ID] = true
					ids = append(ids, n.ID)
				}
				break
			}
		}
	}
	return ids
}
