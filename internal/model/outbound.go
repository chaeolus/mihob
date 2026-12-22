package model

import (
	"encoding/base64"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

const (
	OutboundTypeWireGuard = "wireguard"
	OutboundTypeMASQUE    = "masque"
	OutboundTypeSocks5    = "socks5"
	OutboundTypeHTTP      = "http"
	OutboundTypeNode      = "mihob-node"
	OutboundTypeProvider  = "relay-provider"
	OutboundTypeCustom    = "custom"
)

const (
	OutboundRouteNone   = "none"
	OutboundRouteSplit  = "split"
	OutboundRouteGlobal = "global"
)

const (
	DefaultWARPServer             = "engage.cloudflareclient.com"
	DefaultWARPPort               = 2408
	DefaultWARPPublicKey          = "bmXOC+F1FxEMF9dyiK2H5/1SUtzH0JuVo51h2wPfgyo="
	DefaultWARPMTU                = 1280
	DefaultWARPMASQUEServer       = "162.159.198.1"
	DefaultWARPMASQUEPort         = 443
	DefaultWARPMASQUESNI          = "consumer-masque.cloudflareclient.com"
	DefaultWARPZeroTrustMASQUESNI = "zt-masque.cloudflareclient.com"
	DefaultWARPMASQUEMTU          = 1280
)

type NodeOutboundConfig struct {
	Outbounds []NodeOutbound      `json:"outbounds,omitempty"`
	Routing   NodeOutboundRouting `json:"routing"`
}

type NodeOutbound struct {
	Name    string `json:"name"`
	Type    string `json:"type"` // "wireguard" | "masque" | "socks5" | "http" | "mihob-node" | "custom"
	Enabled bool   `json:"enabled"`

	// Shared proxy server fields (wireguard / masque / socks5 / http)
	Server string `json:"server,omitempty"`
	Port   int    `json:"port,omitempty"`

	// SOCKS5 / HTTP auth & TLS (skip_cert_verify also applies to MASQUE)
	Username       string `json:"username,omitempty"`
	Password       string `json:"password,omitempty"`
	TLS            bool   `json:"tls,omitempty"`
	SkipCertVerify bool   `json:"skip_cert_verify,omitempty"`
	UDP            *bool  `json:"udp,omitempty"`

	// WireGuard / MASQUE fields
	IP               string   `json:"ip,omitempty"`
	IPv6             string   `json:"ipv6,omitempty"`
	PrivateKey       string   `json:"private_key,omitempty"`
	PublicKey        string   `json:"public_key,omitempty"`
	PreSharedKey     string   `json:"pre_shared_key,omitempty"`
	Reserved         string   `json:"reserved,omitempty"`
	MTU              int      `json:"mtu,omitempty"`
	RemoteDNSResolve bool     `json:"remote_dns_resolve,omitempty"`
	DNS              []string `json:"dns,omitempty"`

	// MASQUE specific fields
	SNI                  string `json:"sni,omitempty"`
	Network              string `json:"network,omitempty"`               // "" | "quic" | "h2" | "h3-l4proxy"
	CongestionController string `json:"congestion_controller,omitempty"` // "" | "bbr"

	// Cluster node reference (type: "mihob-node")
	NodeRef    string `json:"node_ref,omitempty"`
	InboundRef string `json:"inbound_ref,omitempty"`

	// Upstream relay provider reference (type: "relay-provider")
	ProviderID        *int64   `json:"provider_id,omitempty"`
	ProviderProxies   []string `json:"provider_proxies,omitempty"`
	ProviderFilter    string   `json:"provider_filter,omitempty"`
	ProviderStrategy  string   `json:"provider_strategy,omitempty"` // "single" | "url-test" | "fallback" | "select"
	ProviderTestURL   string   `json:"provider_test_url,omitempty"`
	ProviderInterval  int      `json:"provider_interval,omitempty"`
	ProviderTolerance int      `json:"provider_tolerance,omitempty"`

	// Custom Mihomo proxy YAML snippet (type: "custom")
	CustomYAML string `json:"custom_yaml,omitempty"`

	// Common proxy options
	IPVersion   string `json:"ip_version,omitempty"` // "" | "dual" | "ipv4" | "ipv6" | "ipv4-prefer" | "ipv6-prefer"
	DialerProxy string `json:"dialer_proxy,omitempty"`
}

type NodeOutboundRuleGroup struct {
	Target        string   `json:"target"`
	RulePresets   []string `json:"rule_presets,omitempty"`
	RuleSets      []string `json:"rule_sets,omitempty"`      // Hub managed MRS rule-set names
	GeoSites      []string `json:"geo_sites,omitempty"`      // GEOSITE tags (e.g. "openai", "netflix")
	CustomDomains []string `json:"custom_domains,omitempty"` // Domain suffixes or raw Mihomo rule lines
}

type NodeOutboundRouting struct {
	Mode           string                  `json:"mode,omitempty"`            // "" | "none" | "split" | "global"
	Target         string                  `json:"target,omitempty"`          // Target outbound name (global mode or legacy single split group)
	RulePresets    []string                `json:"rule_presets,omitempty"`    // Legacy single split group presets
	CustomDomains  []string                `json:"custom_domains,omitempty"`  // Legacy single split group custom domains
	Rules          []NodeOutboundRuleGroup `json:"rules,omitempty"`           // Multi-target split rule groups
	FallbackTarget string                  `json:"fallback_target,omitempty"` // Default MATCH target in split mode (empty => DIRECT)
}

// EffectiveRuleGroups returns structured split rule groups, falling back to legacy single-target
// routing fields when Rules is empty.
func (r NodeOutboundRouting) EffectiveRuleGroups() []NodeOutboundRuleGroup {
	if len(r.Rules) > 0 {
		return r.Rules
	}
	if r.Target != "" && (len(r.RulePresets) > 0 || len(r.CustomDomains) > 0) {
		return []NodeOutboundRuleGroup{
			{
				Target:        r.Target,
				RulePresets:   r.RulePresets,
				CustomDomains: r.CustomDomains,
			},
		}
	}
	return nil
}

var reservedOutboundNames = map[string]bool{
	"DIRECT":      true,
	"REJECT":      true,
	"REJECT-DROP": true,
	"PASS":        true,
	"COMPATIBLE":  true,
}

func IsValidOutboundType(t string) bool {
	switch t {
	case OutboundTypeWireGuard, OutboundTypeMASQUE, OutboundTypeSocks5, OutboundTypeHTTP, OutboundTypeNode, OutboundTypeProvider, OutboundTypeCustom:
		return true
	default:
		return false
	}
}

// ParseCustomOutboundYAML parses a single Mihomo proxy YAML snippet (either a mapping
// or a single-element sequence containing a mapping) and validates that `type` is present.
func ParseCustomOutboundYAML(raw string) (map[string]any, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, fmt.Errorf("custom proxy YAML is required")
	}
	var doc any
	if err := yaml.Unmarshal([]byte(trimmed), &doc); err != nil {
		return nil, fmt.Errorf("invalid custom proxy YAML: %w", err)
	}
	var m map[string]any
	switch v := doc.(type) {
	case map[string]any:
		m = v
	case []any:
		if len(v) != 1 {
			return nil, fmt.Errorf("custom proxy YAML must define a single proxy object")
		}
		item, ok := v[0].(map[string]any)
		if !ok {
			return nil, fmt.Errorf("custom proxy YAML item must be a YAML mapping")
		}
		m = item
	default:
		return nil, fmt.Errorf("custom proxy YAML must be a YAML mapping")
	}
	tp, ok := m["type"].(string)
	if !ok || strings.TrimSpace(tp) == "" {
		return nil, fmt.Errorf("custom proxy YAML must include a non-empty \"type\" field")
	}
	return m, nil
}

func IsValidOutboundIPVersion(v string) bool {
	switch v {
	case "", "dual", "ipv4", "ipv6", "ipv4-prefer", "ipv6-prefer":
		return true
	default:
		return false
	}
}

func IsValidMASQUENetwork(n string) bool {
	switch n {
	case "", "quic", "h2", "h3-l4proxy":
		return true
	default:
		return false
	}
}

func IsValidMASQUECongestionController(cc string) bool {
	switch cc {
	case "", "bbr":
		return true
	default:
		return false
	}
}

// EnsureCIDR appends suffix (e.g. "/32" or "/128") when addr is non-empty and lacks a prefix length.
func EnsureCIDR(addr, suffix string) string {
	addr = strings.TrimSpace(addr)
	if addr == "" || strings.Contains(addr, "/") {
		return addr
	}
	return addr + suffix
}

func IsValidOutboundRouteMode(m string) bool {
	switch m {
	case "", OutboundRouteNone, OutboundRouteSplit, OutboundRouteGlobal:
		return true
	default:
		return false
	}
}

// ParseWireGuardReserved parses either comma-separated 3 bytes (e.g. "12,34,56" or "[12, 34, 56]")
// or a base64-encoded 3-byte client_id into a 3-element int slice.
func ParseWireGuardReserved(raw string) ([]int, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil, nil
	}
	trimmed := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(s, "["), "]"))
	if strings.Contains(trimmed, ",") {
		parts := strings.Split(trimmed, ",")
		if len(parts) != 3 {
			return nil, fmt.Errorf("reserved must contain exactly 3 bytes")
		}
		out := make([]int, 3)
		for i, p := range parts {
			v, err := strconv.Atoi(strings.TrimSpace(p))
			if err != nil || v < 0 || v > 255 {
				return nil, fmt.Errorf("reserved byte %d must be an integer between 0 and 255", i+1)
			}
			out[i] = v
		}
		return out, nil
	}
	decoded, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		decoded, err = base64.RawStdEncoding.DecodeString(s)
	}
	if err != nil || len(decoded) != 3 {
		return nil, fmt.Errorf("reserved must be 3 comma-separated integers (0-255) or a 3-byte base64 string")
	}
	return []int{int(decoded[0]), int(decoded[1]), int(decoded[2])}, nil
}

func (c *NodeOutboundConfig) Normalize() {
	if c == nil {
		return
	}
	if c.Outbounds == nil {
		c.Outbounds = []NodeOutbound{}
	}
	for i := range c.Outbounds {
		o := &c.Outbounds[i]
		o.Name = strings.TrimSpace(o.Name)
		o.Type = strings.ToLower(strings.TrimSpace(o.Type))
		o.Server = strings.TrimSpace(o.Server)
		o.Username = strings.TrimSpace(o.Username)
		o.IP = strings.TrimSpace(o.IP)
		o.IPv6 = strings.TrimSpace(o.IPv6)
		o.PrivateKey = strings.TrimSpace(o.PrivateKey)
		o.PublicKey = strings.TrimSpace(o.PublicKey)
		o.PreSharedKey = strings.TrimSpace(o.PreSharedKey)
		o.Reserved = strings.TrimSpace(o.Reserved)
		o.SNI = strings.TrimSpace(o.SNI)
		o.Network = strings.ToLower(strings.TrimSpace(o.Network))
		o.CongestionController = strings.ToLower(strings.TrimSpace(o.CongestionController))
		o.NodeRef = strings.TrimSpace(o.NodeRef)
		o.InboundRef = strings.TrimSpace(o.InboundRef)
		o.ProviderFilter = strings.TrimSpace(o.ProviderFilter)
		o.ProviderTestURL = strings.TrimSpace(o.ProviderTestURL)
		if o.Type == OutboundTypeProvider {
			o.ProviderStrategy = NormalizeChainStrategy(o.ProviderStrategy)
		} else {
			o.ProviderStrategy = strings.TrimSpace(o.ProviderStrategy)
		}
		if o.ProviderInterval < 0 {
			o.ProviderInterval = 0
		}
		if o.ProviderTolerance < 0 {
			o.ProviderTolerance = 0
		}
		if len(o.ProviderProxies) > 0 {
			seen := map[string]bool{}
			cleaned := make([]string, 0, len(o.ProviderProxies))
			for _, p := range o.ProviderProxies {
				p = strings.TrimSpace(p)
				if p != "" && !seen[p] {
					seen[p] = true
					cleaned = append(cleaned, p)
				}
			}
			o.ProviderProxies = cleaned
		}
		o.CustomYAML = strings.TrimSpace(o.CustomYAML)
		o.IPVersion = strings.ToLower(strings.TrimSpace(o.IPVersion))
		o.DialerProxy = strings.TrimSpace(o.DialerProxy)
		if len(o.DNS) > 0 {
			cleaned := make([]string, 0, len(o.DNS))
			for _, d := range o.DNS {
				if td := strings.TrimSpace(d); td != "" {
					cleaned = append(cleaned, td)
				}
			}
			o.DNS = cleaned
		}
	}

	c.Routing.Mode = strings.ToLower(strings.TrimSpace(c.Routing.Mode))
	if c.Routing.Mode == "" {
		c.Routing.Mode = OutboundRouteNone
	}
	c.Routing.Target = strings.TrimSpace(c.Routing.Target)
	c.Routing.FallbackTarget = strings.TrimSpace(c.Routing.FallbackTarget)
	c.Routing.RulePresets = dedupCleanStrings(c.Routing.RulePresets, true)
	c.Routing.CustomDomains = dedupCleanStrings(c.Routing.CustomDomains, false)

	if len(c.Routing.Rules) > 0 {
		cleanedRules := make([]NodeOutboundRuleGroup, 0, len(c.Routing.Rules))
		for _, g := range c.Routing.Rules {
			g.Target = strings.TrimSpace(g.Target)
			g.RulePresets = dedupCleanStrings(g.RulePresets, true)
			g.RuleSets = dedupCleanStrings(g.RuleSets, false)
			g.GeoSites = dedupCleanStrings(g.GeoSites, true)
			g.CustomDomains = dedupCleanStrings(g.CustomDomains, false)
			if g.Target == "" && len(g.RulePresets) == 0 && len(g.RuleSets) == 0 && len(g.GeoSites) == 0 && len(g.CustomDomains) == 0 {
				continue
			}
			cleanedRules = append(cleanedRules, g)
		}
		c.Routing.Rules = cleanedRules
		if c.Routing.Mode == OutboundRouteSplit && c.Routing.Target == "" && len(c.Routing.Rules) > 0 {
			c.Routing.Target = c.Routing.Rules[0].Target
		}
	}
}

func dedupCleanStrings(items []string, lower bool) []string {
	if len(items) == 0 {
		return nil
	}
	seen := map[string]bool{}
	cleaned := make([]string, 0, len(items))
	for _, s := range items {
		s = strings.TrimSpace(s)
		if lower {
			s = strings.ToLower(s)
		}
		if s != "" && !seen[s] {
			seen[s] = true
			cleaned = append(cleaned, s)
		}
	}
	return cleaned
}

func (c *NodeOutboundConfig) Validate() error {
	if c == nil {
		return nil
	}
	seenNames := map[string]bool{}
	for i, o := range c.Outbounds {
		if o.Name == "" {
			return fmt.Errorf("outbound[%d]: name is required", i)
		}
		if reservedOutboundNames[strings.ToUpper(o.Name)] {
			return fmt.Errorf("outbound %q: name is reserved by Mihomo", o.Name)
		}
		key := strings.ToLower(o.Name)
		if seenNames[key] {
			return fmt.Errorf("outbound %q: duplicate outbound name", o.Name)
		}
		seenNames[key] = true

		if !IsValidOutboundType(o.Type) {
			return fmt.Errorf("outbound %q: unsupported type %q", o.Name, o.Type)
		}
		if !IsValidOutboundIPVersion(o.IPVersion) {
			return fmt.Errorf("outbound %q: unsupported ip_version %q", o.Name, o.IPVersion)
		}
		if !o.Enabled {
			continue
		}

		switch o.Type {
		case OutboundTypeWireGuard:
			if o.Server == "" {
				return fmt.Errorf("outbound %q: WireGuard server is required", o.Name)
			}
			if o.Port < 1 || o.Port > 65535 {
				return fmt.Errorf("outbound %q: WireGuard port must be between 1 and 65535", o.Name)
			}
			if o.PrivateKey == "" || o.PublicKey == "" {
				return fmt.Errorf("outbound %q: WireGuard private key and public key are required", o.Name)
			}
			if o.IP == "" && o.IPv6 == "" {
				return fmt.Errorf("outbound %q: WireGuard IPv4 or IPv6 address is required", o.Name)
			}
			if o.Reserved != "" {
				if _, err := ParseWireGuardReserved(o.Reserved); err != nil {
					return fmt.Errorf("outbound %q: %w", o.Name, err)
				}
			}
		case OutboundTypeMASQUE:
			if o.Server == "" {
				return fmt.Errorf("outbound %q: MASQUE server is required", o.Name)
			}
			if o.Port != 0 && (o.Port < 1 || o.Port > 65535) {
				return fmt.Errorf("outbound %q: MASQUE port must be between 1 and 65535", o.Name)
			}
			if o.PrivateKey == "" || o.PublicKey == "" {
				return fmt.Errorf("outbound %q: MASQUE private key and public key are required", o.Name)
			}
			if !IsValidMASQUENetwork(o.Network) {
				return fmt.Errorf("outbound %q: unsupported MASQUE network %q", o.Name, o.Network)
			}
			if !IsValidMASQUECongestionController(o.CongestionController) {
				return fmt.Errorf("outbound %q: unsupported MASQUE congestion controller %q", o.Name, o.CongestionController)
			}
			if o.Network != "h3-l4proxy" && o.IP == "" && o.IPv6 == "" {
				return fmt.Errorf("outbound %q: MASQUE IPv4 or IPv6 address is required", o.Name)
			}
		case OutboundTypeSocks5, OutboundTypeHTTP:
			if o.Server == "" {
				return fmt.Errorf("outbound %q: server address is required", o.Name)
			}
			if o.Port < 1 || o.Port > 65535 {
				return fmt.Errorf("outbound %q: port must be between 1 and 65535", o.Name)
			}
		case OutboundTypeNode:
			if o.NodeRef == "" {
				return fmt.Errorf("outbound %q: target node reference is required", o.Name)
			}
		case OutboundTypeProvider:
			if o.ProviderID == nil || *o.ProviderID <= 0 {
				return fmt.Errorf("outbound %q: relay provider is required", o.Name)
			}
			if o.ProviderFilter != "" {
				if _, err := regexp.Compile("(?i)" + o.ProviderFilter); err != nil {
					return fmt.Errorf("outbound %q: invalid provider filter regex: %w", o.Name, err)
				}
			}
		case OutboundTypeCustom:
			if _, err := ParseCustomOutboundYAML(o.CustomYAML); err != nil {
				return fmt.Errorf("outbound %q: %w", o.Name, err)
			}
		}
	}

	// Track enabled/disabled state for defined outbounds to prevent dangling disabled references
	definedEnabled := make(map[string]bool, len(c.Outbounds))
	for _, o := range c.Outbounds {
		definedEnabled[strings.ToLower(o.Name)] = o.Enabled
	}

	// Validate dialer_proxy references: prevent self-reference, disabled target, and circular chains
	dialerByKey := make(map[string]string, len(c.Outbounds))
	for _, o := range c.Outbounds {
		if o.DialerProxy != "" {
			if strings.EqualFold(o.Name, o.DialerProxy) {
				return fmt.Errorf("outbound %q: dialer_proxy cannot reference itself", o.Name)
			}
			if o.Enabled {
				if en, exists := definedEnabled[strings.ToLower(o.DialerProxy)]; exists && !en {
					return fmt.Errorf("outbound %q: dialer_proxy %q is disabled", o.Name, o.DialerProxy)
				}
			}
			dialerByKey[strings.ToLower(o.Name)] = strings.ToLower(o.DialerProxy)
		}
	}
	for _, o := range c.Outbounds {
		if o.DialerProxy == "" {
			continue
		}
		visited := map[string]bool{strings.ToLower(o.Name): true}
		cur := strings.ToLower(o.DialerProxy)
		for cur != "" {
			if visited[cur] {
				return fmt.Errorf("outbound %q: circular dialer_proxy chain detected", o.Name)
			}
			visited[cur] = true
			cur = dialerByKey[cur]
		}
	}

	if !IsValidOutboundRouteMode(c.Routing.Mode) {
		return fmt.Errorf("invalid outbound routing mode %q", c.Routing.Mode)
	}
	checkTargetEnabled := func(target, ctxLabel string) error {
		if target == "" {
			return nil
		}
		if en, exists := definedEnabled[strings.ToLower(target)]; exists && !en {
			return fmt.Errorf("%s target %q is disabled", ctxLabel, target)
		}
		return nil
	}
	switch c.Routing.Mode {
	case OutboundRouteGlobal:
		if c.Routing.Target == "" {
			return fmt.Errorf("outbound routing target is required for mode %q", c.Routing.Mode)
		}
		if err := checkTargetEnabled(c.Routing.Target, "outbound routing"); err != nil {
			return err
		}
	case OutboundRouteSplit:
		if len(c.Routing.Rules) > 0 {
			for i, g := range c.Routing.Rules {
				if g.Target == "" {
					return fmt.Errorf("outbound routing rule group[%d]: target is required", i)
				}
				if err := checkTargetEnabled(g.Target, fmt.Sprintf("outbound routing rule group[%d]", i)); err != nil {
					return err
				}
			}
		} else if c.Routing.Target == "" {
			return fmt.Errorf("outbound routing target is required for mode %q", c.Routing.Mode)
		} else if err := checkTargetEnabled(c.Routing.Target, "outbound routing"); err != nil {
			return err
		}
		if err := checkTargetEnabled(c.Routing.FallbackTarget, "outbound routing fallback"); err != nil {
			return err
		}
	}
	return nil
}
