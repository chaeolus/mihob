package mihomogen

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/mihob/mihob/internal/model"
)

var outboundRulePresetDomains = map[string][]string{
	"ai": {
		"openai.com",
		"chatgpt.com",
		"oaistatic.com",
		"oaiusercontent.com",
		"claude.ai",
		"anthropic.com",
		"gemini.google.com",
		"generativelanguage.googleapis.com",
		"aistudio.google.com",
		"perplexity.ai",
		"grok.com",
		"x.ai",
	},
	"netflix": {
		"netflix.com",
		"netflix.net",
		"nflximg.com",
		"nflximg.net",
		"nflxvideo.net",
		"nflxext.com",
		"nflxso.net",
	},
	"disney": {
		"disneyplus.com",
		"disney-plus.net",
		"bamgrid.com",
		"dssott.com",
		"disneystreaming.com",
	},
	"youtube": {
		"youtube.com",
		"youtu.be",
		"googlevideo.com",
		"ytimg.com",
	},
	"tiktok": {
		"tiktok.com",
		"tiktokv.com",
		"tiktokcdn.com",
		"byteoversea.com",
		"musical.ly",
	},
	"spotify": {
		"spotify.com",
		"scdn.co",
		"spotifycdn.com",
	},
	"google": {
		"google.com",
		"googleapis.com",
		"gstatic.com",
	},
}

func defaultSnifferConfig() map[string]any {
	return map[string]any{
		"enable":        true,
		"parse-pure-ip": true,
		"sniff": map[string]any{
			"HTTP": map[string]any{"ports": []any{80, "8080-8880"}},
			"TLS":  map[string]any{"ports": []any{443, 8443}},
			"QUIC": map[string]any{"ports": []any{443, 8443}},
		},
	}
}

func stripCIDR(addr string) string {
	addr = strings.TrimSpace(addr)
	if host, _, ok := strings.Cut(addr, "/"); ok {
		return strings.TrimSpace(host)
	}
	return addr
}

func boolOrDefault(v *bool, fallback bool) bool {
	if v != nil {
		return *v
	}
	return fallback
}

func attachOutboundDNS(p map[string]any, remoteDNS bool, dnsList []string) {
	if remoteDNS {
		p["remote-dns-resolve"] = true
		if len(dnsList) > 0 {
			p["dns"] = dnsList
		} else {
			p["dns"] = []string{"1.1.1.1", "1.0.0.1"}
		}
	} else if len(dnsList) > 0 {
		p["dns"] = dnsList
	}
}

// buildNodeOutboundProxy converts a structured NodeOutbound into a Mihomo proxy map.
// For `mihob-node`, it emits a directive map expanded later by ExpandServerProxyRefs.
func buildNodeOutboundProxy(o model.NodeOutbound) (map[string]any, error) {
	attachCommon := func(p map[string]any) map[string]any {
		if o.IPVersion != "" && o.IPVersion != "dual" {
			p["ip-version"] = o.IPVersion
		}
		if o.DialerProxy != "" {
			p["dialer-proxy"] = o.DialerProxy
		}
		return p
	}

	switch o.Type {
	case model.OutboundTypeWireGuard:
		p := map[string]any{
			"name":        o.Name,
			"type":        "wireguard",
			"server":      o.Server,
			"port":        o.Port,
			"private-key": o.PrivateKey,
			"public-key":  o.PublicKey,
		}
		if ip := stripCIDR(o.IP); ip != "" {
			p["ip"] = ip
		}
		if ipv6 := stripCIDR(o.IPv6); ipv6 != "" {
			p["ipv6"] = ipv6
		}
		if o.PreSharedKey != "" {
			p["pre-shared-key"] = o.PreSharedKey
		}
		if o.Reserved != "" {
			resBytes, err := model.ParseWireGuardReserved(o.Reserved)
			if err != nil {
				return nil, fmt.Errorf("outbound %q: %w", o.Name, err)
			}
			if len(resBytes) == 3 {
				p["reserved"] = resBytes
			}
		}
		if o.MTU > 0 {
			p["mtu"] = o.MTU
		}
		p["udp"] = boolOrDefault(o.UDP, true)
		attachOutboundDNS(p, o.RemoteDNSResolve, o.DNS)
		return attachCommon(p), nil

	case model.OutboundTypeMASQUE:
		port := o.Port
		if port <= 0 {
			port = model.DefaultWARPMASQUEPort
		}
		p := map[string]any{
			"name":        o.Name,
			"type":        "masque",
			"server":      o.Server,
			"port":        port,
			"private-key": o.PrivateKey,
			"public-key":  o.PublicKey,
		}
		if o.Network != "" && o.Network != "quic" {
			p["network"] = o.Network
		}
		if o.Network != "h3-l4proxy" {
			if ip := model.EnsureCIDR(o.IP, "/32"); ip != "" {
				p["ip"] = ip
			}
			if ipv6 := model.EnsureCIDR(o.IPv6, "/128"); ipv6 != "" {
				p["ipv6"] = ipv6
			}
		}
		if o.SNI != "" {
			p["sni"] = o.SNI
		}
		if o.MTU > 0 {
			p["mtu"] = o.MTU
		}
		if o.Network == "h3-l4proxy" {
			p["udp"] = false
		} else {
			p["udp"] = boolOrDefault(o.UDP, true)
		}
		if o.SkipCertVerify {
			p["skip-cert-verify"] = true
		}
		if o.CongestionController != "" {
			p["congestion-controller"] = o.CongestionController
		}
		attachOutboundDNS(p, o.RemoteDNSResolve, o.DNS)
		return attachCommon(p), nil

	case model.OutboundTypeSocks5:
		p := map[string]any{
			"name":   o.Name,
			"type":   "socks5",
			"server": o.Server,
			"port":   o.Port,
			"udp":    boolOrDefault(o.UDP, true),
		}
		if o.Username != "" {
			p["username"] = o.Username
		}
		if o.Password != "" {
			p["password"] = o.Password
		}
		if o.TLS {
			p["tls"] = true
			if o.SkipCertVerify {
				p["skip-cert-verify"] = true
			}
		}
		return attachCommon(p), nil

	case model.OutboundTypeHTTP:
		p := map[string]any{
			"name":   o.Name,
			"type":   "http",
			"server": o.Server,
			"port":   o.Port,
		}
		if o.Username != "" {
			p["username"] = o.Username
		}
		if o.Password != "" {
			p["password"] = o.Password
		}
		if o.TLS {
			p["tls"] = true
			if o.SkipCertVerify {
				p["skip-cert-verify"] = true
			}
		}
		return attachCommon(p), nil

	case model.OutboundTypeNode:
		p := map[string]any{
			"name": o.Name,
			"type": ProxyTypeMihobNode,
			"node": o.NodeRef,
		}
		if o.InboundRef != "" {
			p["inbound"] = o.InboundRef
		}
		return attachCommon(p), nil

	case model.OutboundTypeProvider:
		if o.ProviderID == nil || *o.ProviderID <= 0 {
			return nil, fmt.Errorf("outbound %q: relay provider is required", o.Name)
		}
		p := map[string]any{
			"name":        o.Name,
			"type":        ProxyTypeMihobProvider,
			"provider_id": *o.ProviderID,
			"strategy":    model.NormalizeChainStrategy(o.ProviderStrategy),
		}
		if len(o.ProviderProxies) > 0 {
			p["proxies"] = o.ProviderProxies
		}
		if o.ProviderFilter != "" {
			p["filter"] = o.ProviderFilter
		}
		if o.ProviderTestURL != "" {
			p["test_url"] = o.ProviderTestURL
		}
		if o.ProviderInterval > 0 {
			p["interval"] = o.ProviderInterval
		}
		if o.ProviderTolerance > 0 {
			p["tolerance"] = o.ProviderTolerance
		}
		return attachCommon(p), nil

	case model.OutboundTypeCustom:
		p, err := model.ParseCustomOutboundYAML(o.CustomYAML)
		if err != nil {
			return nil, fmt.Errorf("outbound %q: %w", o.Name, err)
		}
		p["name"] = o.Name
		return attachCommon(p), nil

	default:
		return nil, fmt.Errorf("outbound %q: unsupported type %q", o.Name, o.Type)
	}
}

// mergeProxiesByName merges incoming proxy maps into cfg["proxies"], replacing existing entries
// with the same `name` in place and appending new entries in order.
func mergeProxiesByName(cfg map[string]any, incoming []any) {
	if len(incoming) == 0 {
		return
	}
	var existing []any
	if cur, ok := cfg["proxies"].([]any); ok {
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
	for _, item := range incoming {
		m, ok := item.(map[string]any)
		if !ok {
			existing = append(existing, item)
			continue
		}
		name := strings.TrimSpace(asString(m["name"]))
		if name != "" {
			if idx, exists := indexByName[name]; exists {
				existing[idx] = m
				continue
			}
			indexByName[name] = len(existing)
		}
		existing = append(existing, m)
	}
	cfg["proxies"] = existing
}

func formatCustomOutboundRule(entry, target string) string {
	entry = strings.TrimSpace(entry)
	if entry == "" {
		return ""
	}
	if !strings.Contains(entry, ",") {
		return fmt.Sprintf("DOMAIN-SUFFIX,%s,%s", entry, target)
	}
	parts := strings.Split(entry, ",")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	if len(parts) == 2 {
		return fmt.Sprintf("%s,%s,%s", parts[0], parts[1], target)
	}
	if len(parts) == 3 && strings.EqualFold(parts[2], "no-resolve") {
		return fmt.Sprintf("%s,%s,%s,no-resolve", parts[0], parts[1], target)
	}
	// Already includes an explicit action/target
	return strings.Join(parts, ",")
}

func isMatchRule(rule any) bool {
	s, ok := rule.(string)
	if !ok {
		return false
	}
	return strings.HasPrefix(strings.ToUpper(strings.TrimSpace(s)), "MATCH,")
}

// ApplyNodeOutboundConfig merges structured node outbounds and optional routing rules into cfg.
func ApplyNodeOutboundConfig(cfg map[string]any, oc *model.NodeOutboundConfig) error {
	return ApplyNodeOutboundConfigWithOptions(cfg, oc, nil)
}

// ApplyNodeOutboundConfigWithOptions merges structured node outbounds and routing rules into cfg,
// optionally wiring Hub-hosted MRS rule-providers from opts.
func ApplyNodeOutboundConfigWithOptions(cfg map[string]any, oc *model.NodeOutboundConfig, opts *ServerGenOptions) error {
	if oc == nil {
		return nil
	}
	copyCfg := *oc
	copyCfg.Normalize()

	if len(copyCfg.Outbounds) > 0 {
		proxies := make([]any, 0, len(copyCfg.Outbounds))
		for _, o := range copyCfg.Outbounds {
			if !o.Enabled {
				continue
			}
			p, err := buildNodeOutboundProxy(o)
			if err != nil {
				return err
			}
			proxies = append(proxies, p)
		}
		if len(proxies) > 0 {
			mergeProxiesByName(cfg, proxies)
		}
	}

	mode := copyCfg.Routing.Mode
	if mode != model.OutboundRouteSplit && mode != model.OutboundRouteGlobal {
		return nil
	}

	var existingRules []any
	if rawRules, ok := cfg["rules"].([]any); ok {
		existingRules = make([]any, 0, len(rawRules))
		existingRules = append(existingRules, rawRules...)
	}

	switch mode {
	case model.OutboundRouteGlobal:
		target := copyCfg.Routing.Target
		if target == "" {
			return nil
		}
		cfg["mode"] = "rule"
		filtered := make([]any, 0, len(existingRules)+1)
		for _, r := range existingRules {
			if !isMatchRule(r) {
				filtered = append(filtered, r)
			}
		}
		filtered = append(filtered, "MATCH,"+target)
		cfg["rules"] = filtered

	case model.OutboundRouteSplit:
		groups := copyCfg.Routing.EffectiveRuleGroups()
		fallbackTarget := strings.TrimSpace(copyCfg.Routing.FallbackTarget)

		ruleSetByName := make(map[string]model.RuleSet)
		var hubBaseURL string
		if opts != nil {
			hubBaseURL = strings.TrimRight(strings.TrimSpace(opts.HubPublicURL), "/")
			for _, rs := range opts.RuleSets {
				ruleSetByName[rs.Name] = rs
			}
		}

		seenRules := make(map[string]bool)
		var splitRules []any
		neededRuleProviders := make(map[string]map[string]any)
		addRule := func(r string) {
			if r == "" || seenRules[r] {
				return
			}
			seenRules[r] = true
			splitRules = append(splitRules, r)
		}

		for _, g := range groups {
			target := strings.TrimSpace(g.Target)
			if target == "" {
				continue
			}
			for _, preset := range g.RulePresets {
				for _, domain := range outboundRulePresetDomains[preset] {
					addRule(fmt.Sprintf("DOMAIN-SUFFIX,%s,%s", domain, target))
				}
			}
			for _, rsName := range g.RuleSets {
				rsName = strings.TrimSpace(rsName)
				if rsName == "" {
					continue
				}
				behavior := "domain"
				if rs, ok := ruleSetByName[rsName]; ok && rs.Behavior != "" {
					behavior = rs.Behavior
				}
				if behavior == "ipcidr" {
					addRule(fmt.Sprintf("RULE-SET,%s,%s,no-resolve", rsName, target))
				} else {
					addRule(fmt.Sprintf("RULE-SET,%s,%s", rsName, target))
				}
				if hubBaseURL != "" {
					neededRuleProviders[rsName] = map[string]any{
						"type":     "http",
						"behavior": behavior,
						"format":   "mrs",
						"url":      fmt.Sprintf("%s/api/public/rules/%s.mrs", hubBaseURL, url.PathEscape(rsName)),
						"path":     fmt.Sprintf("./ruleset/%s.mrs", rsName),
						"interval": 86400,
					}
				}
			}
			for _, gs := range g.GeoSites {
				gs = strings.TrimSpace(gs)
				if gs != "" {
					addRule(fmt.Sprintf("GEOSITE,%s,%s", gs, target))
				}
			}
			for _, custom := range g.CustomDomains {
				addRule(formatCustomOutboundRule(custom, target))
			}
		}

		if len(splitRules) == 0 && fallbackTarget == "" {
			return nil
		}

		cfg["mode"] = "rule"
		if len(splitRules) > 0 {
			if _, hasSniffer := cfg["sniffer"]; !hasSniffer {
				cfg["sniffer"] = defaultSnifferConfig()
			}
		}
		if len(neededRuleProviders) > 0 {
			rpMap, ok := cfg["rule-providers"].(map[string]any)
			if !ok || rpMap == nil {
				rpMap = make(map[string]any, len(neededRuleProviders))
			}
			for name, spec := range neededRuleProviders {
				if _, exists := rpMap[name]; !exists {
					rpMap[name] = spec
				}
			}
			cfg["rule-providers"] = rpMap
		}

		// Preserve non-MATCH rules from template (e.g. anti-abuse REJECT rules), insert split rules before MATCH
		nonMatch := make([]any, 0, len(existingRules))
		var matchRules []any
		for _, r := range existingRules {
			if isMatchRule(r) {
				matchRules = append(matchRules, r)
			} else {
				nonMatch = append(nonMatch, r)
			}
		}
		merged := make([]any, 0, len(nonMatch)+len(splitRules)+max(len(matchRules), 1))
		merged = append(merged, nonMatch...)
		merged = append(merged, splitRules...)
		if fallbackTarget != "" {
			merged = append(merged, "MATCH,"+fallbackTarget)
		} else if len(matchRules) > 0 {
			merged = append(merged, matchRules...)
		} else {
			merged = append(merged, "MATCH,DIRECT")
		}
		cfg["rules"] = merged
	}

	return nil
}
