package mihomogen

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/mihob/mihob/internal/model"
	"github.com/mihob/mihob/internal/relay"
)

const (
	ProxyTypeMihobNode     = "mihob-node"
	ProxyTypeMihobProvider = "mihob-provider"
)

// ServerGenOptions supplies cluster context needed to resolve dynamic `type: mihob-node` /
// `type: mihob-provider` proxy references, L4 tunnel relays, Hub MRS rule-sets, and inject `_mihob_relay`.
type ServerGenOptions struct {
	AllNodes          []model.Node
	AllInbounds       []model.Inbound
	AllRelayPools     []model.RelayPool
	AllRelayProviders []model.RelayProvider
	AllRelayRoutes    []model.RelayRoute
	RuleSets          []model.RuleSet
	HubPublicURL      string
	RelayUser         *model.User
	RelayInboundIDs   map[int64]bool
}

// ClusterRelayGraph summarizes all active node-to-node relay references across enabled nodes.
type ClusterRelayGraph struct {
	RelayInboundIDs map[int64]bool
	ReferrersByNode map[int64][]int64
	TargetsByNode   map[int64][]int64
}

// ValidateServerTemplateDirectives validates that raw YAML is a mapping and that any
// `type: mihob-node` proxy references specify both `name` and `node`.
func ValidateServerTemplateDirectives(raw string) error {
	if err := ValidateExtraYAML(raw); err != nil {
		return err
	}
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil
	}
	var doc map[string]any
	if err := yaml.Unmarshal([]byte(trimmed), &doc); err != nil {
		return fmt.Errorf("invalid YAML: %w", err)
	}
	proxies, ok := doc["proxies"].([]any)
	if !ok {
		return nil
	}
	for i, item := range proxies {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if !isMihobNodeProxy(m) {
			continue
		}
		name := strings.TrimSpace(asString(m["name"]))
		if name == "" {
			return fmt.Errorf("proxies[%d]: mihob-node proxy requires a non-empty name", i)
		}
		nodeRef := strings.TrimSpace(asString(m["node"]))
		if nodeRef == "" {
			return fmt.Errorf("proxies[%d] (%s): mihob-node proxy requires a non-empty node reference", i, name)
		}
	}
	return nil
}

func isMihobNodeProxy(m map[string]any) bool {
	return strings.EqualFold(strings.TrimSpace(asString(m["type"])), ProxyTypeMihobNode)
}

func isMihobProviderProxy(m map[string]any) bool {
	return strings.EqualFold(strings.TrimSpace(asString(m["type"])), ProxyTypeMihobProvider)
}

func asString(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case int:
		return strconv.Itoa(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case uint64:
		return strconv.FormatUint(x, 10)
	case float64:
		if x == float64(int64(x)) {
			return strconv.FormatInt(int64(x), 10)
		}
		return strconv.FormatFloat(x, 'f', -1, 64)
	default:
		return fmt.Sprintf("%v", x)
	}
}

func normalizeProtoAlias(p string) string {
	p = strings.ToLower(strings.TrimSpace(p))
	switch p {
	case "ss":
		return model.ProtoShadowsocks
	case "hy2":
		return model.ProtoHysteria2
	case "socks5":
		return model.ProtoSocks
	case "naiveproxy":
		return model.ProtoNaive
	default:
		return p
	}
}

func findTargetNode(ref string, allNodes []model.Node) *model.Node {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return nil
	}
	// 1. Numeric ID match
	if id, err := strconv.ParseInt(ref, 10, 64); err == nil {
		for i := range allNodes {
			if allNodes[i].ID == id {
				return &allNodes[i]
			}
		}
	}
	// 2. Exact name match
	for i := range allNodes {
		if strings.TrimSpace(allNodes[i].Name) == ref {
			return &allNodes[i]
		}
	}
	// 3. Case-insensitive name match
	for i := range allNodes {
		if strings.EqualFold(strings.TrimSpace(allNodes[i].Name), ref) {
			return &allNodes[i]
		}
	}
	return nil
}

func findTargetInbound(nodeID int64, inboundRef, protoRef string, allInbounds []model.Inbound) *model.Inbound {
	inboundRef = strings.TrimSpace(inboundRef)
	protoRef = normalizeProtoAlias(protoRef)

	candidates := make([]*model.Inbound, 0, 4)
	for i := range allInbounds {
		in := &allInbounds[i]
		if in.NodeID == nodeID && in.Enabled {
			if IsLoopbackListen(in.Listen) && strings.TrimSpace(in.Settings.ClientServer) == "" {
				continue
			}
			candidates = append(candidates, in)
		}
	}
	if len(candidates) == 0 {
		return nil
	}

	if inboundRef != "" {
		if id, err := strconv.ParseInt(inboundRef, 10, 64); err == nil {
			for _, c := range candidates {
				if c.ID == id {
					return c
				}
			}
		}
		for _, c := range candidates {
			if strings.TrimSpace(c.Name) == inboundRef || strings.TrimSpace(c.Tag) == inboundRef {
				return c
			}
		}
		for _, c := range candidates {
			if strings.EqualFold(strings.TrimSpace(c.Name), inboundRef) || strings.EqualFold(strings.TrimSpace(c.Tag), inboundRef) {
				return c
			}
		}
		return nil
	}

	if protoRef != "" {
		for _, c := range candidates {
			if strings.EqualFold(c.Protocol, protoRef) {
				return c
			}
		}
		return nil
	}

	return candidates[0]
}

// cleanServerPeerInbound strips client-only multi-port/endpoint overrides before building
// a server-side outbound proxy to another managed node.
func cleanServerPeerInbound(in *model.Inbound) model.Inbound {
	inClean := *in
	inClean.Settings.ClientEndpointAPIs = nil
	inClean.Settings.HopPorts = ""
	inClean.Settings.PortRange = ""
	inClean.Settings.MieruPortRange = ""
	if !IsLoopbackListen(inClean.Listen) {
		inClean.Settings.ClientServer = ""
		inClean.Settings.ClientPort = 0
		inClean.Settings.ClientTLS = false
	}
	return inClean
}

// resolveNodeProxyRef resolves a single `type: mihob-node` proxy directive into a full Mihomo proxy map.
// When the referenced node or inbound is temporarily unavailable (disabled, expired, quota exceeded, or removed),
// it gracefully degrades to Mihomo's built-in `reject` proxy so the rest of the node's config stays healthy.
func resolveNodeProxyRef(
	currentNode *model.Node,
	entry map[string]any,
	certs map[int64]*model.Certificate,
	opts *ServerGenOptions,
	now time.Time,
) (map[string]any, int64, int64, error) {
	name := strings.TrimSpace(asString(entry["name"]))
	if name == "" {
		return nil, 0, 0, fmt.Errorf("mihob-node proxy requires a non-empty name")
	}
	nodeRef := strings.TrimSpace(asString(entry["node"]))
	if nodeRef == "" {
		return nil, 0, 0, fmt.Errorf("proxy %q: mihob-node requires a non-empty node reference", name)
	}
	if opts == nil || opts.RelayUser == nil {
		return nil, 0, 0, fmt.Errorf("proxy %q: cluster relay context unavailable", name)
	}

	degraded := func() (map[string]any, int64, int64, error) {
		return map[string]any{
			"name": name,
			"type": "reject",
		}, 0, 0, nil
	}

	targetNode := findTargetNode(nodeRef, opts.AllNodes)
	if targetNode == nil {
		return degraded()
	}

	// Self-reference guard: resolve to Mihomo's built-in `direct` outbound to prevent routing loops
	if currentNode != nil && currentNode.ID > 0 && targetNode.ID == currentNode.ID {
		return map[string]any{
			"name": name,
			"type": "direct",
		}, 0, 0, nil
	}

	if !targetNode.IsActive(now) {
		return degraded()
	}

	inboundRef := strings.TrimSpace(asString(entry["inbound"]))
	protoRef := strings.TrimSpace(asString(entry["protocol"]))
	targetInbound := findTargetInbound(targetNode.ID, inboundRef, protoRef, opts.AllInbounds)
	if targetInbound == nil {
		return degraded()
	}

	cleanInb := cleanServerPeerInbound(targetInbound)
	proxy := buildClientProxy(name, targetNode, &cleanInb, opts.RelayUser, certs)
	if proxy == nil {
		return degraded()
	}

	// Preserve any additional Mihomo proxy options (e.g. dialer-proxy, smux, tfo, mptcp, interface-name, udp)
	extra := make(map[string]any)
	for k, v := range entry {
		switch k {
		case "name", "type", "node", "inbound", "protocol":
			continue
		default:
			extra[k] = v
		}
	}
	if len(extra) > 0 {
		deepMergeMap(proxy, extra, clientProtectedKeys, true)
	}

	return proxy, targetNode.ID, targetInbound.ID, nil
}

func asInt64(v any) int64 {
	switch x := v.(type) {
	case int:
		return int64(x)
	case int64:
		return x
	case float64:
		return int64(x)
	case string:
		n, _ := strconv.ParseInt(strings.TrimSpace(x), 10, 64)
		return n
	default:
		return 0
	}
}

func asStringSlice(v any) []string {
	switch x := v.(type) {
	case []string:
		return x
	case []any:
		out := make([]string, 0, len(x))
		for _, item := range x {
			if s := strings.TrimSpace(asString(item)); s != "" {
				out = append(out, s)
			}
		}
		return out
	default:
		return nil
	}
}

func resolveProviderProxyRef(
	entry map[string]any,
	opts *ServerGenOptions,
	now time.Time,
) (proxies []any, group map[string]any) {
	name := strings.TrimSpace(asString(entry["name"]))
	degraded := func() ([]any, map[string]any) {
		return []any{map[string]any{"name": name, "type": "reject"}}, nil
	}
	if name == "" || opts == nil {
		return degraded()
	}
	providerID := asInt64(entry["provider_id"])
	if providerID <= 0 {
		return degraded()
	}
	var prov *model.RelayProvider
	for i := range opts.AllRelayProviders {
		if opts.AllRelayProviders[i].ID == providerID {
			prov = &opts.AllRelayProviders[i]
			break
		}
	}
	if prov == nil || !prov.IsActive(now) {
		return degraded()
	}

	selectedNames := asStringSlice(entry["proxies"])
	filterPattern := strings.TrimSpace(asString(entry["filter"]))
	matched, err := relay.MatchChainProxies(prov, selectedNames, filterPattern)
	if err != nil || len(matched) == 0 {
		return degraded()
	}

	ipVersion := strings.TrimSpace(asString(entry["ip-version"]))
	dialerProxy := strings.TrimSpace(asString(entry["dialer-proxy"]))
	attachOpts := func(p map[string]any) {
		if ipVersion != "" && ipVersion != "dual" {
			p["ip-version"] = ipVersion
		}
		if dialerProxy != "" {
			p["dialer-proxy"] = dialerProxy
		}
	}

	strategy := model.NormalizeChainStrategy(asString(entry["strategy"]))
	if strategy == model.ChainStrategySingle || (len(matched) == 1 && strategy != model.ChainStrategySelect) {
		p := matched[0]
		p["name"] = name
		attachOpts(p)
		return []any{p}, nil
	}

	isolated := make([]any, 0, len(matched))
	proxyNames := make([]string, 0, len(matched))
	for _, p := range matched {
		origName := strings.TrimSpace(asString(p["name"]))
		if origName == "" {
			continue
		}
		isolatedName := fmt.Sprintf("_mihob_ob_%s_%d_%s", name, prov.ID, origName)
		p["name"] = isolatedName
		attachOpts(p)
		isolated = append(isolated, p)
		proxyNames = append(proxyNames, isolatedName)
	}
	if len(isolated) == 0 {
		return degraded()
	}

	grp := map[string]any{
		"name":    name,
		"type":    strategy,
		"proxies": proxyNames,
	}
	if strategy == model.ChainStrategyURLTest || strategy == model.ChainStrategyFallback {
		testURL := strings.TrimSpace(asString(entry["test_url"]))
		if testURL == "" {
			testURL = "https://www.gstatic.com/generate_204"
		}
		interval := int(asInt64(entry["interval"]))
		if interval <= 0 {
			interval = 300
		}
		grp["url"] = testURL
		grp["interval"] = interval
		if strategy == model.ChainStrategyURLTest {
			tol := int(asInt64(entry["tolerance"]))
			if tol <= 0 {
				tol = 50
			}
			grp["tolerance"] = tol
		}
	}
	return isolated, grp
}

func mergeProxyGroupsByName(cfg map[string]any, incoming []map[string]any) {
	if len(incoming) == 0 {
		return
	}
	var existing []any
	if cur, ok := cfg["proxy-groups"].([]any); ok {
		existing = make([]any, len(cur))
		copy(existing, cur)
	}
	indexByName := make(map[string]int, len(existing))
	for i, item := range existing {
		if m, ok := item.(map[string]any); ok {
			if name := strings.TrimSpace(asString(m["name"])); name != "" {
				indexByName[name] = i
			}
		}
	}
	for _, grp := range incoming {
		name := strings.TrimSpace(asString(grp["name"]))
		if name != "" {
			if idx, exists := indexByName[name]; exists {
				existing[idx] = grp
				continue
			}
			indexByName[name] = len(existing)
		}
		existing = append(existing, grp)
	}
	cfg["proxy-groups"] = existing
}

// ExpandServerProxyRefs replaces any `type: mihob-node` and `type: mihob-provider` entries
// inside cfg["proxies"] with full Mihomo proxy definitions (and proxy-groups when needed).
func ExpandServerProxyRefs(
	currentNode *model.Node,
	cfg map[string]any,
	certs map[int64]*model.Certificate,
	opts *ServerGenOptions,
	now time.Time,
) error {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	rawProxies, exists := cfg["proxies"]
	if !exists || rawProxies == nil {
		return nil
	}
	list, ok := rawProxies.([]any)
	if !ok || len(list) == 0 {
		return nil
	}

	out := make([]any, 0, len(list))
	seenProxyName := make(map[string]bool, len(list))
	appendUniqueProxy := func(item any) {
		if m, ok := item.(map[string]any); ok {
			if n := strings.TrimSpace(asString(m["name"])); n != "" {
				if seenProxyName[n] {
					return
				}
				seenProxyName[n] = true
			}
		}
		out = append(out, item)
	}

	var extraGroups []map[string]any
	for _, item := range list {
		m, ok := item.(map[string]any)
		if !ok {
			out = append(out, item)
			continue
		}
		if isMihobNodeProxy(m) {
			expanded, _, _, err := resolveNodeProxyRef(currentNode, m, certs, opts, now)
			if err != nil {
				return err
			}
			appendUniqueProxy(expanded)
			continue
		}
		if isMihobProviderProxy(m) {
			expandedProxies, grp := resolveProviderProxyRef(m, opts, now)
			for _, ep := range expandedProxies {
				appendUniqueProxy(ep)
			}
			if grp != nil {
				extraGroups = append(extraGroups, grp)
			}
			continue
		}
		appendUniqueProxy(item)
	}
	cfg["proxies"] = out
	if len(extraGroups) > 0 {
		mergeProxyGroupsByName(cfg, extraGroups)
	}
	return nil
}

// IsLoopbackListen reports whether listen binds strictly to loopback.
func IsLoopbackListen(listen string) bool {
	return relay.IsLoopbackListen(listen)
}

func RelayListenerName(id int64) string {
	return relay.ListenerName(id)
}

func RelayProxyName(id int64) string {
	return relay.ProxyName(id)
}

// BuildClusterRelayGraph inspects all enabled nodes' effective server configs and active L4 relay routes
// to compute which inbounds are targeted as relay destinations and which nodes reference which targets.
func BuildClusterRelayGraph(
	allNodes []model.Node,
	allInbounds []model.Inbound,
	allPools []model.RelayPool,
	allRoutes []model.RelayRoute,
	resolveTemplate func(node *model.Node) string,
) *ClusterRelayGraph {
	graph := &ClusterRelayGraph{
		RelayInboundIDs: make(map[int64]bool),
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
			graph.ReferrersByNode[toNodeID] = append(graph.ReferrersByNode[toNodeID], fromNodeID)
		}
		if tgtSeen[fromNodeID] == nil {
			tgtSeen[fromNodeID] = make(map[int64]bool)
		}
		if !tgtSeen[fromNodeID][toNodeID] {
			tgtSeen[fromNodeID][toNodeID] = true
			graph.TargetsByNode[fromNodeID] = append(graph.TargetsByNode[fromNodeID], toNodeID)
		}
	}

	now := time.Now().UTC()
	for i := range allNodes {
		n := &allNodes[i]
		if !n.IsActive(now) {
			continue
		}

		cfg := map[string]any{}
		if tmpl := resolveTemplate(n); strings.TrimSpace(tmpl) != "" {
			_ = MergeServerYAML(cfg, tmpl, serverTopProtectedKeys)
		}
		_ = ApplyNodeOutboundConfig(cfg, &n.OutboundConfig)
		if strings.TrimSpace(n.ExtraServerYAML) != "" {
			_ = MergeServerYAML(cfg, n.ExtraServerYAML, serverTopProtectedKeys)
		}

		list, ok := cfg["proxies"].([]any)
		if !ok || len(list) == 0 {
			continue
		}
		for _, item := range list {
			m, ok := item.(map[string]any)
			if !ok || !isMihobNodeProxy(m) {
				continue
			}
			targetNode := findTargetNode(asString(m["node"]), allNodes)
			if targetNode == nil || targetNode.ID == n.ID || !targetNode.IsActive(now) {
				continue
			}
			targetInbound := findTargetInbound(targetNode.ID, asString(m["inbound"]), asString(m["protocol"]), allInbounds)
			if targetInbound == nil {
				continue
			}

			graph.RelayInboundIDs[targetInbound.ID] = true
			addEdge(n.ID, targetNode.ID)
		}
	}

	edges := relay.BuildTopologyEdges(relay.ClusterState{
		Nodes:    allNodes,
		Inbounds: allInbounds,
		Pools:    allPools,
		Routes:   allRoutes,
	})
	for inID := range edges.ExitInboundIDs {
		graph.RelayInboundIDs[inID] = true
	}
	for fromNodeID, targets := range edges.TargetsByNode {
		for _, toNodeID := range targets {
			addEdge(fromNodeID, toNodeID)
		}
	}

	return graph
}
