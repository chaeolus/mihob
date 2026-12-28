package mihomogen

import (
	"fmt"
	"math"
	"net"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/mihob/mihob/internal/crypto"
	"github.com/mihob/mihob/internal/model"
	"github.com/mihob/mihob/internal/relay"
)

type NodeWithInbounds struct {
	Node     model.Node
	Inbounds []model.Inbound
}

// RenderUserSubscription generates the final Mihomo client YAML for a user using a template.
func RenderUserSubscription(
	user *model.User,
	nodes []NodeWithInbounds,
	certs map[int64]*model.Certificate,
	templateYAML string,
) (string, error) {
	return RenderUserSubscriptionWithEndpoints(user, nodes, certs, templateYAML, nil)
}

// RenderUserSubscriptionWithEndpoints generates the final Mihomo client YAML for a user,
// expanding any inbounds that have dynamically resolved optimal endpoints (e.g. CF optimal IP APIs).
func RenderUserSubscriptionWithEndpoints(
	user *model.User,
	nodes []NodeWithInbounds,
	certs map[int64]*model.Certificate,
	templateYAML string,
	resolvedEndpoints map[int64][]model.ResolvedEndpoint,
) (string, error) {
	return RenderUserSubscriptionFull(user, nodes, nil, nil, nil, certs, templateYAML, resolvedEndpoints)
}

// RenderUserSubscriptionFull generates the final Mihomo client YAML for a user,
// expanding dynamically resolved optimal endpoints and active relay routes.
func RenderUserSubscriptionFull(
	user *model.User,
	nodes []NodeWithInbounds,
	allNodes []model.Node,
	relayPools []model.RelayPool,
	relayRoutes []model.RelayRoute,
	certs map[int64]*model.Certificate,
	templateYAML string,
	resolvedEndpoints map[int64][]model.ResolvedEndpoint,
) (string, error) {
	return RenderUserSubscriptionComplete(
		user, nodes, allNodes, relayPools, nil, relayRoutes, certs, templateYAML, resolvedEndpoints,
	)
}

// RenderUserSubscriptionComplete generates the final Mihomo client YAML for a user,
// expanding dynamically resolved optimal endpoints, L4 relay routes, and upstream chain routes.
func RenderUserSubscriptionComplete(
	user *model.User,
	nodes []NodeWithInbounds,
	allNodes []model.Node,
	relayPools []model.RelayPool,
	relayProviders []model.RelayProvider,
	relayRoutes []model.RelayRoute,
	certs map[int64]*model.Certificate,
	templateYAML string,
	resolvedEndpoints map[int64][]model.ResolvedEndpoint,
) (string, error) {
	proxies := make([]map[string]any, 0)
	proxyNames := make([]string, 0)
	hiddenProxies := make([]map[string]any, 0)
	hiddenGroups := make([]map[string]any, 0)
	seenHiddenProxy := map[string]bool{}
	seenHiddenGroup := map[string]bool{}
	usedNames := map[string]bool{}
	nameCount := map[string]int{}

	uniqueName := func(base string) string {
		if !usedNames[base] {
			usedNames[base] = true
			nameCount[base] = 1
			return base
		}
		n := max(nameCount[base], 1)
		for {
			n++
			cand := fmt.Sprintf("%s #%d", base, n)
			if !usedNames[cand] {
				nameCount[base] = n
				usedNames[cand] = true
				return cand
			}
		}
	}

	now := time.Now().UTC()
	relayIdx := relay.BuildClusterIndex(relay.ClusterState{
		Nodes:     allNodes,
		Pools:     relayPools,
		Providers: relayProviders,
		Routes:    relayRoutes,
	})
	compiledPolicy := user.AccessPolicy.Compile()

	for _, nw := range nodes {
		if !nw.Node.IsActive(now) {
			continue
		}
		if !compiledPolicy.MatchNode(&nw.Node) {
			continue
		}
		allowedInbounds := make([]model.Inbound, 0, len(nw.Inbounds))
		for _, in := range nw.Inbounds {
			if !in.Enabled {
				continue
			}
			if !compiledPolicy.MatchInbound(&in) {
				continue
			}
			allowedInbounds = append(allowedInbounds, in)
		}
		for _, in := range allowedInbounds {
			baseName := strings.TrimSpace(in.Settings.ProxyName)
			if baseName == "" {
				baseName = nw.Node.Name
				if in.Tag != "" {
					baseName = fmt.Sprintf("%s · %s", nw.Node.Name, in.Tag)
				} else if len(allowedInbounds) > 1 {
					baseName = fmt.Sprintf("%s · %s", nw.Node.Name, strings.ToUpper(in.Protocol))
				}
			}

			hasClientEndpointOverride := strings.TrimSpace(in.Settings.ClientServer) != "" || len(in.Settings.ClientEndpointAPIs) > 0
			if !in.Settings.RelayOnly && (!IsLoopbackListen(in.Listen) || hasClientEndpointOverride) {
				if eps := resolvedEndpoints[in.ID]; len(eps) > 0 {
					for idx, ep := range eps {
						inCopy := in
						inCopy.Settings.ClientServer = ep.Host
						if ep.Port > 0 {
							inCopy.Settings.ClientPort = ep.Port
						}
						candidate := baseName
						if strings.TrimSpace(ep.Label) != "" {
							candidate = fmt.Sprintf("%s · %s", baseName, strings.TrimSpace(ep.Label))
						} else if len(eps) > 1 {
							candidate = fmt.Sprintf("%s · %d", baseName, idx+1)
						}
						finalName := uniqueName(candidate)
						p := buildClientProxy(finalName, &nw.Node, &inCopy, user, certs)
						if p != nil {
							proxies = append(proxies, p)
							proxyNames = append(proxyNames, finalName)
						}
					}
				} else {
					displayName := uniqueName(baseName)
					p := buildClientProxy(displayName, &nw.Node, &in, user, certs)
					if p != nil {
						proxies = append(proxies, p)
						proxyNames = append(proxyNames, displayName)
					}
				}
			}

			for _, entry := range relay.PlanClientEntriesWithIndex(&nw.Node, &in, baseName, relayIdx, now) {
				if !compiledPolicy.MatchRouteTags(entry.RouteTags) {
					continue
				}
				finalName := uniqueName(entry.Name)

				if entry.DialerProxy != "" {
					inClean := in
					inClean.Settings.ClientEndpointAPIs = nil

					p := buildClientProxy(finalName, &nw.Node, &inClean, user, certs)
					if p != nil {
						p["dialer-proxy"] = entry.DialerProxy
						proxies = append(proxies, p)
						proxyNames = append(proxyNames, finalName)

						for _, hp := range entry.HiddenProxies {
							hName, _ := hp["name"].(string)
							if hName != "" && !seenHiddenProxy[hName] {
								seenHiddenProxy[hName] = true
								hiddenProxies = append(hiddenProxies, hp)
							}
						}
						for _, hg := range entry.HiddenGroups {
							gName, _ := hg["name"].(string)
							if gName != "" && !seenHiddenGroup[gName] {
								seenHiddenGroup[gName] = true
								hiddenGroups = append(hiddenGroups, hg)
							}
						}
					}
					continue
				}

				// Clear CDN/endpoint overrides and multi-port ranges so landing node TLS/cert
				// fingerprint and Reality parameters stay intact over the relay path.
				inClean := in
				inClean.Settings.ClientServer = ""
				inClean.Settings.ClientPort = 0
				inClean.Settings.ClientTLS = false
				inClean.Settings.ClientEndpointAPIs = nil
				inClean.Settings.HopPorts = ""
				inClean.Settings.PortRange = ""
				inClean.Settings.MieruPortRange = ""

				p := buildClientProxy(finalName, &nw.Node, &inClean, user, certs)
				if p != nil {
					p["server"] = entry.Server
					p["port"] = entry.Port
					delete(p, "ports")
					delete(p, "port-range")
					proxies = append(proxies, p)
					proxyNames = append(proxyNames, finalName)
				}
			}
		}
	}

	allProxies := make([]map[string]any, 0, len(proxies)+len(hiddenProxies))
	allProxies = append(allProxies, proxies...)
	allProxies = append(allProxies, hiddenProxies...)

	hasProxiesPlaceholder := strings.Contains(templateYAML, "{{PROXIES}}")
	hasNamesPlaceholder := strings.Contains(templateYAML, "{{PROXY_NAMES}}")
	hasExtraGroupsPlaceholder := strings.Contains(templateYAML, "{{EXTRA_PROXY_GROUPS}}")

	if hasProxiesPlaceholder || hasNamesPlaceholder || hasExtraGroupsPlaceholder {
		return renderWithPlaceholders(templateYAML, allProxies, proxyNames, hiddenGroups)
	}

	// Fallback: parse YAML and inject `proxies` directly
	var doc map[string]any
	if err := yaml.Unmarshal([]byte(templateYAML), &doc); err != nil {
		return "", fmt.Errorf("parse template yaml: %w", err)
	}
	if doc == nil {
		doc = map[string]any{}
	}
	doc["proxies"] = allProxies
	if len(hiddenGroups) > 0 {
		var existingGroups []any
		if raw, ok := doc["proxy-groups"].([]any); ok {
			existingGroups = append(existingGroups, raw...)
		}
		for _, hg := range hiddenGroups {
			existingGroups = append(existingGroups, hg)
		}
		doc["proxy-groups"] = existingGroups
	}
	out, err := yaml.Marshal(doc)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

func renderWithPlaceholders(tmpl string, proxies []map[string]any, names []string, extraGroups []map[string]any) (string, error) {
	var proxiesYAML string
	if len(proxies) > 0 {
		b, err := yaml.Marshal(proxies)
		if err != nil {
			return "", err
		}
		proxiesYAML = strings.TrimRight(string(b), "\n")
	}

	var extraGroupsYAML string
	if len(extraGroups) > 0 {
		b, err := yaml.Marshal(extraGroups)
		if err != nil {
			return "", err
		}
		extraGroupsYAML = strings.TrimRight(string(b), "\n")
	}

	hasExtraPlaceholder := false
	lines := strings.Split(tmpl, "\n")
	out := make([]string, 0, len(lines)+len(proxies)*8+len(extraGroups)*8)
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "{{PROXIES}}" {
			indent := leadingWhitespace(line)
			if indent == "" {
				indent = "  "
			}
			if proxiesYAML == "" {
				continue
			}
			for pl := range strings.SplitSeq(proxiesYAML, "\n") {
				out = append(out, indent+pl)
			}
			continue
		}
		if trimmed == "{{PROXY_NAMES}}" {
			indent := leadingWhitespace(line)
			if indent == "" {
				indent = "      "
			}
			if len(names) == 0 {
				out = append(out, indent+"- DIRECT")
				continue
			}
			for _, n := range names {
				quoted, _ := yaml.Marshal(n)
				out = append(out, indent+"- "+strings.TrimSpace(string(quoted)))
			}
			continue
		}
		if trimmed == "{{EXTRA_PROXY_GROUPS}}" {
			hasExtraPlaceholder = true
			if extraGroupsYAML == "" {
				continue
			}
			indent := leadingWhitespace(line)
			if indent == "" {
				indent = "  "
			}
			for gl := range strings.SplitSeq(extraGroupsYAML, "\n") {
				out = append(out, indent+gl)
			}
			continue
		}
		out = append(out, line)
	}

	if extraGroupsYAML != "" && !hasExtraPlaceholder {
		out = injectExtraProxyGroups(out, extraGroupsYAML)
	}

	return strings.Join(out, "\n"), nil
}

func injectExtraProxyGroups(lines []string, extraGroupsYAML string) []string {
	groupHeaderIdx := -1
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if leadingWhitespace(line) == "" && (trimmed == "proxy-groups:" || strings.HasPrefix(trimmed, "proxy-groups:")) {
			groupHeaderIdx = i
			break
		}
	}

	extraLines := strings.Split(extraGroupsYAML, "\n")

	if groupHeaderIdx == -1 {
		res := make([]string, 0, len(lines)+len(extraLines)+2)
		res = append(res, lines...)
		if len(res) > 0 && strings.TrimSpace(res[len(res)-1]) != "" {
			res = append(res, "")
		}
		res = append(res, "proxy-groups:")
		for _, gl := range extraLines {
			res = append(res, "  "+gl)
		}
		return res
	}

	indent := "  "
	foundItemIndent := false
	insertAt := len(lines)
	for i := groupHeaderIdx + 1; i < len(lines); i++ {
		trimmed := strings.TrimSpace(lines[i])
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		ws := leadingWhitespace(lines[i])
		if ws == "" {
			insertAt = i
			break
		}
		if !foundItemIndent && strings.HasPrefix(trimmed, "-") {
			indent = ws
			foundItemIndent = true
		}
	}

	// Step back over blank lines before the next top-level key so extra groups sit inside proxy-groups
	for insertAt > groupHeaderIdx+1 && strings.TrimSpace(lines[insertAt-1]) == "" {
		insertAt--
	}

	res := make([]string, 0, len(lines)+len(extraLines)+1)
	res = append(res, lines[:insertAt]...)
	for _, gl := range extraLines {
		res = append(res, indent+gl)
	}
	res = append(res, lines[insertAt:]...)
	return res
}

func leadingWhitespace(s string) string {
	i := 0
	for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
		i++
	}
	return s[:i]
}

func buildClientProxy(
	name string,
	node *model.Node,
	in *model.Inbound,
	user *model.User,
	certs map[int64]*model.Certificate,
) map[string]any {
	p := buildClientProxyBase(name, node, in, user, certs)
	if p == nil {
		return nil
	}
	if in.Settings.ECHEnable || strings.TrimSpace(in.Settings.ECHConfig) != "" {
		if in.Protocol != model.ProtoNaive || p["protocol"] != "http" {
			echOpts := map[string]any{"enable": true}
			if cfg := strings.TrimSpace(in.Settings.ECHConfig); cfg != "" {
				echOpts["config"] = cfg
			}
			p["ech-opts"] = echOpts
		}
	}
	_ = MergeExtraYAML(p, in.Settings.ExtraClientYAML, clientProtectedKeys)
	return p
}

func buildClientProxyBase(
	name string,
	node *model.Node,
	in *model.Inbound,
	user *model.User,
	certs map[int64]*model.Certificate,
) map[string]any {
	var boundCert *model.Certificate
	sni := in.Settings.SNI
	skipVerify := in.Settings.SkipCertVerify
	if in.CertID != nil {
		if c, ok := certs[*in.CertID]; ok {
			boundCert = c
			if sni == "" && c.Domain != "" {
				sni = strings.TrimPrefix(c.Domain, "*.")
			}
		}
	}
	if sni == "" {
		sni = node.Host
	}

	hasEndpointOverride := strings.TrimSpace(in.Settings.ClientServer) != "" || len(in.Settings.ClientEndpointAPIs) > 0
	isDirectBoundCert := boundCert != nil &&
		in.Settings.Security != "reality" &&
		(in.Settings.Security != "none" || !in.Settings.ClientTLS) &&
		!hasEndpointOverride

	certFP := resolveClientCertFingerprint(in, boundCert, isDirectBoundCert)
	if boundCert != nil && boundCert.Source == "self_signed" && isDirectBoundCert && certFP == "" {
		skipVerify = true
	}

	clientServer := nonEmpty(in.Settings.ClientServer, node.Host)
	clientPort := in.Port
	if in.Settings.ClientPort > 0 {
		clientPort = in.Settings.ClientPort
	}

	fp := in.Settings.ClientFingerprint
	if fp == "" {
		fp = "chrome"
	}

	addTransport := func(p map[string]any) {
		switch in.Settings.Network {
		case "ws":
			p["network"] = "ws"
			wsOpts := map[string]any{
				"path": nonEmpty(in.Settings.WSPath, "/"),
			}
			wsHost := strings.TrimSpace(in.Settings.WSHost)
			if wsHost == "" && (in.Settings.ClientTLS || in.Settings.Security == "tls") && sni != "" {
				wsHost = sni
			}
			if wsHost != "" {
				wsOpts["headers"] = map[string]string{"Host": wsHost}
			}
			p["ws-opts"] = wsOpts
		case "grpc":
			p["network"] = "grpc"
			p["grpc-opts"] = map[string]any{
				"grpc-service-name": nonEmpty(in.Settings.GRPCServiceName, "GunService"),
			}
		case "xhttp":
			p["network"] = "xhttp"
			xOpts := map[string]any{
				"path": nonEmpty(in.Settings.XHTTPPath, "/"),
				"mode": nonEmpty(in.Settings.XHTTPMode, "auto"),
			}
			xHost := strings.TrimSpace(in.Settings.XHTTPHost)
			if xHost == "" && (in.Settings.ClientTLS || in.Settings.Security == "tls") && sni != "" {
				xHost = sni
			}
			if xHost != "" {
				xOpts["host"] = xHost
			}
			if pad := strings.TrimSpace(in.Settings.XHTTPPaddingBytes); pad != "" {
				xOpts["x-padding-bytes"] = pad
			}
			if w := in.Settings.XHTTPMaxReceiveBufferPerStream; w > 0 && int64(w) <= math.MaxInt32 {
				xOpts["max-receive-buffer-per-stream"] = w
			}
			p["xhttp-opts"] = xOpts
		default:
			p["network"] = "tcp"
		}
	}

	addReality := func(p map[string]any) {
		rOpts := map[string]any{
			"public-key": in.Settings.RealityPublicKey,
		}
		if len(in.Settings.RealityShortIDs) > 0 && in.Settings.RealityShortIDs[0] != "" {
			rOpts["short-id"] = in.Settings.RealityShortIDs[0]
		}
		p["reality-opts"] = rOpts
		p["client-fingerprint"] = fp
	}

	realitySNI := sni
	if len(in.Settings.RealityServerNames) > 0 && in.Settings.RealityServerNames[0] != "" {
		realitySNI = in.Settings.RealityServerNames[0]
	} else if in.Settings.RealityDest != "" {
		if h, _, err := net.SplitHostPort(in.Settings.RealityDest); err == nil {
			realitySNI = h
		} else {
			realitySNI = strings.Trim(in.Settings.RealityDest, "[]")
		}
	}

	switch in.Protocol {
	case model.ProtoVLESS:
		p := map[string]any{
			"name":            name,
			"type":            "vless",
			"server":          clientServer,
			"port":            clientPort,
			"uuid":            user.UUID,
			"udp":             true,
			"packet-encoding": "xudp",
		}
		if in.Settings.Flow != "" && (in.Settings.Network == "" || in.Settings.Network == "tcp") {
			p["flow"] = in.Settings.Flow
		}
		if strings.TrimSpace(in.Settings.VLESSEncryption) != "" {
			p["encryption"] = strings.TrimSpace(in.Settings.VLESSEncryption)
		}
		addTransport(p)
		switch {
		case in.Settings.Security == "reality":
			p["tls"] = true
			p["servername"] = realitySNI
			addReality(p)
		case in.Settings.Security == "tls" || in.Settings.ClientTLS:
			p["tls"] = true
			p["servername"] = sni
			p["client-fingerprint"] = fp
			p["skip-cert-verify"] = skipVerify
			if certFP != "" {
				p["fingerprint"] = certFP
			}
			if len(in.Settings.ALPN) > 0 {
				p["alpn"] = in.Settings.ALPN
			}
		default:
			p["tls"] = false
		}
		return p

	case model.ProtoVMess:
		p := map[string]any{
			"name":    name,
			"type":    "vmess",
			"server":  clientServer,
			"port":    clientPort,
			"uuid":    user.UUID,
			"alterId": in.Settings.AlterID,
			"cipher":  nonEmpty(in.Settings.Cipher, "auto"),
			"udp":     true,
		}
		addTransport(p)
		switch {
		case in.Settings.Security == "reality":
			p["tls"] = true
			p["servername"] = realitySNI
			addReality(p)
		case in.Settings.Security == "tls" || in.Settings.ClientTLS:
			p["tls"] = true
			p["servername"] = sni
			p["client-fingerprint"] = fp
			p["skip-cert-verify"] = skipVerify
			if certFP != "" {
				p["fingerprint"] = certFP
			}
			if len(in.Settings.ALPN) > 0 {
				p["alpn"] = in.Settings.ALPN
			}
		default:
			p["tls"] = false
		}
		return p

	case model.ProtoTrojan:
		p := map[string]any{
			"name":     name,
			"type":     "trojan",
			"server":   clientServer,
			"port":     clientPort,
			"password": user.Password,
			"udp":      true,
		}
		addTransport(p)
		if in.Settings.Security == "reality" {
			p["sni"] = realitySNI
			addReality(p)
		} else {
			p["sni"] = sni
			p["client-fingerprint"] = fp
			p["skip-cert-verify"] = skipVerify
			if certFP != "" {
				p["fingerprint"] = certFP
			}
			if len(in.Settings.ALPN) > 0 {
				p["alpn"] = in.Settings.ALPN
			}
		}
		return p

	case model.ProtoHysteria2:
		p := map[string]any{
			"name":             name,
			"type":             "hysteria2",
			"server":           node.Host,
			"port":             in.Port,
			"password":         user.Password,
			"sni":              sni,
			"skip-cert-verify": skipVerify,
			"alpn":             nonEmptySlice(in.Settings.ALPN, []string{"h3"}),
		}
		if certFP != "" {
			p["fingerprint"] = certFP
		}
		if in.Settings.HopPorts != "" {
			p["ports"] = in.Settings.HopPorts
		}
		if in.Settings.Obfs != "" {
			p["obfs"] = in.Settings.Obfs
			p["obfs-password"] = in.Settings.ObfsPassword
		}
		if in.Settings.UpMbps > 0 {
			p["up"] = fmt.Sprintf("%d Mbps", in.Settings.UpMbps)
		}
		if in.Settings.DownMbps > 0 {
			p["down"] = fmt.Sprintf("%d Mbps", in.Settings.DownMbps)
		}
		return p

	case model.ProtoTUIC:
		p := map[string]any{
			"name":                  name,
			"type":                  "tuic",
			"server":                node.Host,
			"port":                  in.Port,
			"uuid":                  user.UUID,
			"password":              user.Password,
			"sni":                   sni,
			"skip-cert-verify":      skipVerify,
			"alpn":                  nonEmptySlice(in.Settings.ALPN, []string{"h3"}),
			"congestion-controller": nonEmpty(in.Settings.CongestionController, "bbr"),
			"udp-relay-mode":        nonEmpty(in.Settings.UDPRelayMode, "native"),
			"reduce-rtt":            true,
		}
		if certFP != "" {
			p["fingerprint"] = certFP
		}
		return p

	case model.ProtoAnyTLS:
		p := map[string]any{
			"name":               name,
			"type":               "anytls",
			"server":             clientServer,
			"port":               clientPort,
			"password":           user.Password,
			"sni":                sni,
			"client-fingerprint": fp,
			"skip-cert-verify":   skipVerify,
			"udp":                true,
		}
		if certFP != "" {
			p["fingerprint"] = certFP
		}
		if len(in.Settings.ALPN) > 0 {
			p["alpn"] = in.Settings.ALPN
		}
		return p

	case model.ProtoShadowsocks:
		cipher := nonEmpty(in.Settings.SSCipher, "2022-blake3-aes-128-gcm")
		pw := user.Password
		if strings.HasPrefix(cipher, "2022-blake3-aes-128") {
			pw = in.Settings.SSServerPassword + ":" + user.SSKey16
		} else if strings.HasPrefix(cipher, "2022-blake3-aes-256") {
			pw = in.Settings.SSServerPassword + ":" + user.SSKey32
		}
		return map[string]any{
			"name":     name,
			"type":     "ss",
			"server":   node.Host,
			"port":     in.Port,
			"cipher":   cipher,
			"password": pw,
			"udp":      true,
		}

	case model.ProtoMieru:
		transport := strings.ToUpper(strings.TrimSpace(in.Settings.MieruTransport))
		if transport != "TCP" && transport != "UDP" {
			transport = "TCP"
		}
		p := map[string]any{
			"name":      name,
			"type":      "mieru",
			"server":    node.Host,
			"transport": transport,
			"udp":       true,
			"username":  user.Username,
			"password":  user.Password,
		}
		if pr := strings.TrimSpace(in.Settings.MieruPortRange); pr != "" {
			p["port-range"] = pr
		} else {
			p["port"] = in.Port
		}
		if mux := strings.TrimSpace(in.Settings.MieruMultiplexing); mux != "" {
			p["multiplexing"] = mux
		}
		if hm := strings.TrimSpace(in.Settings.MieruHandshakeMode); hm != "" {
			p["handshake-mode"] = hm
		}
		if tp := strings.TrimSpace(in.Settings.MieruTrafficPattern); tp != "" {
			p["traffic-pattern"] = tp
		}
		return p

	case model.ProtoTrustTunnel:
		netMode := strings.ToLower(strings.TrimSpace(in.Settings.TrustTunnelNetwork))
		useQuic := netMode == "udp" || netMode == "quic" || netMode == "both" || netMode == ""
		p := map[string]any{
			"name":               name,
			"type":               "trusttunnel",
			"server":             node.Host,
			"port":               in.Port,
			"username":           user.Username,
			"password":           user.Password,
			"sni":                sni,
			"client-fingerprint": fp,
			"skip-cert-verify":   skipVerify,
			"udp":                true,
		}
		if certFP != "" {
			p["fingerprint"] = certFP
		}
		if len(in.Settings.ALPN) > 0 {
			p["alpn"] = in.Settings.ALPN
		}
		if ncv := strings.TrimSpace(in.Settings.NameCertVerify); ncv != "" {
			p["name-cert-verify"] = ncv
		}
		if in.Settings.TrustTunnelMaxConnections > 0 {
			p["max-connections"] = in.Settings.TrustTunnelMaxConnections
		}
		if in.Settings.TrustTunnelMinStreams > 0 {
			p["min-streams"] = in.Settings.TrustTunnelMinStreams
		}
		if in.Settings.TrustTunnelMaxStreams > 0 {
			p["max-streams"] = in.Settings.TrustTunnelMaxStreams
		}
		if useQuic {
			p["quic"] = true
			p["congestion-controller"] = nonEmpty(in.Settings.CongestionController, "bbr")
			if in.Settings.BBRProfile != "" {
				p["bbr-profile"] = in.Settings.BBRProfile
			}
		}
		return p

	case model.ProtoNaive:
		var proto string
		if in.Settings.Security == "none" && !in.Settings.ClientTLS {
			proto = "http"
		} else {
			netMode := strings.ToLower(strings.TrimSpace(in.Settings.NaiveNetwork))
			switch netMode {
			case "tcp":
				proto = "https"
			case "udp", "quic":
				proto = "quic"
			default:
				if strings.EqualFold(strings.TrimSpace(in.Settings.NaiveProtocol), "quic") {
					proto = "quic"
				} else {
					proto = "https"
				}
			}
		}
		p := map[string]any{
			"name":     name,
			"type":     "naive",
			"server":   clientServer,
			"port":     clientPort,
			"username": user.Username,
			"password": user.Password,
			"protocol": proto,
		}
		if proto != "http" {
			if sni != "" {
				p["sni"] = sni
			}
			if caPEM := strings.TrimSpace(in.Settings.NaiveCA); caPEM != "" {
				p["ca"] = caPEM
			} else if boundCert != nil && boundCert.Source == "self_signed" && isDirectBoundCert && strings.TrimSpace(boundCert.CertPEM) != "" {
				p["ca"] = strings.TrimSpace(boundCert.CertPEM)
			}
		}
		if in.Settings.NaiveUDPOverTCP != nil && *in.Settings.NaiveUDPOverTCP {
			p["udp"] = true
			p["udp-over-tcp"] = true
			if in.Settings.NaiveUDPOverTCPVersion == 1 || in.Settings.NaiveUDPOverTCPVersion == 2 {
				p["udp-over-tcp-version"] = in.Settings.NaiveUDPOverTCPVersion
			}
		}
		if in.Settings.NaiveInsecureConcurrency > 0 && int64(in.Settings.NaiveInsecureConcurrency) <= math.MaxInt32 {
			p["insecure-concurrency"] = in.Settings.NaiveInsecureConcurrency
		}
		if in.Settings.NaiveIdleTimeout > 0 && int64(in.Settings.NaiveIdleTimeout) <= math.MaxInt32 {
			p["idle-timeout"] = in.Settings.NaiveIdleTimeout
		}
		if in.Settings.NaiveTunnelTimeout > 0 && int64(in.Settings.NaiveTunnelTimeout) <= math.MaxInt32 {
			p["tunnel-timeout"] = in.Settings.NaiveTunnelTimeout
		}
		if rawHeaders := strings.TrimSpace(in.Settings.NaiveExtraHeaders); rawHeaders != "" {
			normalized := strings.ReplaceAll(strings.ReplaceAll(rawHeaders, "\r\n", "\n"), "\n", "\r\n")
			p["extra-headers"] = normalized
		}
		return p

	case model.ProtoShadowQuic:
		sqSNI := strings.TrimSpace(in.Settings.ShadowQuicJLSSNI)
		if sqSNI == "" && strings.TrimSpace(in.Settings.ShadowQuicJLSAddr) != "" {
			raw := strings.TrimSpace(in.Settings.ShadowQuicJLSAddr)
			if h, _, err := net.SplitHostPort(raw); err == nil {
				sqSNI = h
			} else {
				sqSNI = strings.Trim(raw, "[]")
			}
		}
		if sqSNI == "" {
			sqSNI = sni
		}
		p := map[string]any{
			"name":                  name,
			"type":                  "shadowquic",
			"server":                node.Host,
			"port":                  in.Port,
			"username":              user.Username,
			"password":              user.Password,
			"sni":                   sqSNI,
			"alpn":                  nonEmptySlice(in.Settings.ALPN, []string{"h3"}),
			"zero-rtt":              in.Settings.ShadowQuicZeroRTT,
			"congestion-controller": nonEmpty(in.Settings.CongestionController, "bbr"),
		}
		if in.Settings.UpMbps > 0 {
			p["up"] = fmt.Sprintf("%d Mbps", in.Settings.UpMbps)
		}
		if in.Settings.DownMbps > 0 {
			p["down"] = fmt.Sprintf("%d Mbps", in.Settings.DownMbps)
		}
		if in.Settings.BBRProfile != "" {
			p["bbr-profile"] = in.Settings.BBRProfile
		}
		return p

	case model.ProtoSnell:
		ver := in.Settings.SnellVersion
		if ver < 1 || ver > 6 {
			ver = 4
		}
		p := map[string]any{
			"name":    name,
			"type":    "snell",
			"server":  node.Host,
			"port":    in.Port,
			"psk":     in.Settings.SnellPSK,
			"version": ver,
		}
		if ver >= 3 {
			p["udp"] = true
		}
		if ver == 6 {
			if mode := strings.TrimSpace(in.Settings.SnellMode); mode != "" {
				p["mode"] = mode
			}
			if in.Settings.SnellV6UserKey && user != nil {
				userKey := strings.TrimSpace(user.UUID)
				if user.Username == model.RelayUsername || userKey == "" {
					userKey = strings.TrimSpace(user.Username)
				}
				if userKey != "" {
					p["userkey"] = userKey
				}
			}
		} else if obfsMode := strings.TrimSpace(in.Settings.SnellObfsMode); obfsMode != "" {
			obfsOpts := map[string]any{
				"mode": obfsMode,
			}
			if obfsHost := strings.TrimSpace(in.Settings.SnellObfsHost); obfsHost != "" {
				obfsOpts["host"] = obfsHost
			}
			p["obfs-opts"] = obfsOpts
		}
		return p

	case model.ProtoSudoku:
		ver := in.Settings.SudokuVersion
		if ver != 1 {
			ver = 2
		}
		if ver == 2 {
			serverPub := strings.TrimSpace(in.Settings.SudokuServerPublicKey)
			if serverPub == "" {
				serverPub, _ = crypto.SudokuV2PublicKey(strings.TrimSpace(in.Settings.SudokuKey))
			}
			p := map[string]any{
				"name":       name,
				"type":       "sudoku",
				"server":     node.Host,
				"port":       in.Port,
				"server-key": serverPub,
				"key":        user.SudokuV2Key,
			}
			if in.Settings.SudokuPaddingRate != nil {
				p["padding-rate"] = *in.Settings.SudokuPaddingRate
			}
			if tt := strings.TrimSpace(in.Settings.SudokuTableType); tt == "prefer_ascii" || tt == "prefer_entropy" {
				p["table-type"] = tt
			}
			udpMode := strings.ToLower(strings.TrimSpace(in.Settings.SudokuUDPMode))
			if udpMode == "on" || udpMode == "off" || udpMode == "force" {
				p["udp-mode"] = udpMode
			}
			if in.Settings.SudokuConns > 0 {
				p["conns"] = in.Settings.SudokuConns
			}
			if udpMode != "force" && !in.Settings.SudokuDisableHTTPMask {
				httpMask := map[string]any{
					"disable": false,
				}
				if in.Settings.SudokuHTTPMaskTLS {
					httpMask["tls"] = true
				}
				if host := strings.TrimSpace(in.Settings.SudokuHTTPMaskHost); host != "" {
					httpMask["host"] = host
				}
				p["httpmask"] = httpMask
			}
			return p
		}
		p := map[string]any{
			"name":   name,
			"type":   "sudoku",
			"server": node.Host,
			"port":   in.Port,
			"key":    in.Settings.SudokuKey,
		}
		if aead := strings.TrimSpace(in.Settings.SudokuAEADMethod); aead != "" {
			p["aead-method"] = aead
		}
		if tt := strings.TrimSpace(in.Settings.SudokuTableType); tt != "" {
			p["table-type"] = tt
		}
		if ct := strings.TrimSpace(in.Settings.SudokuCustomTable); ct != "" {
			p["custom-table"] = ct
		}
		if mux := strings.TrimSpace(in.Settings.SudokuMultiplex); mux != "" {
			p["multiplex"] = mux
		}
		if in.Settings.SudokuPaddingRate != nil {
			p["padding-rate"] = *in.Settings.SudokuPaddingRate
		}
		if in.Settings.SudokuEnablePureDownlink != nil {
			p["enable-pure-downlink"] = *in.Settings.SudokuEnablePureDownlink
		}
		httpMask := map[string]any{
			"disable": in.Settings.SudokuDisableHTTPMask,
		}
		if !in.Settings.SudokuDisableHTTPMask {
			if mode := strings.TrimSpace(in.Settings.SudokuHTTPMaskMode); mode != "" {
				httpMask["mode"] = mode
			}
			if in.Settings.SudokuHTTPMaskTLS {
				httpMask["tls"] = true
			}
			if host := strings.TrimSpace(in.Settings.SudokuHTTPMaskHost); host != "" {
				httpMask["host"] = host
			}
			if pr := strings.TrimSpace(in.Settings.SudokuPathRoot); pr != "" {
				httpMask["path-root"] = pr
			}
		}
		p["httpmask"] = httpMask
		return p

	case model.ProtoHTTP:
		p := map[string]any{
			"name":     name,
			"type":     "http",
			"server":   node.Host,
			"port":     in.Port,
			"username": user.Username,
			"password": user.Password,
		}
		if in.Settings.Security == "tls" {
			p["tls"] = true
			p["sni"] = sni
			p["skip-cert-verify"] = skipVerify
			if certFP != "" {
				p["fingerprint"] = certFP
			}
		}
		return p

	case model.ProtoSocks, model.ProtoMixed:
		p := map[string]any{
			"name":     name,
			"type":     "socks5",
			"server":   node.Host,
			"port":     in.Port,
			"username": user.Username,
			"password": user.Password,
			"udp":      true,
		}
		if in.Settings.Security == "tls" {
			p["tls"] = true
			p["skip-cert-verify"] = skipVerify
			if certFP != "" {
				p["fingerprint"] = certFP
			}
		}
		return p
	}
	return nil
}

func resolveClientCertFingerprint(in *model.Inbound, boundCert *model.Certificate, isDirectBoundCert bool) string {
	mode := strings.ToLower(strings.TrimSpace(in.Settings.CertFingerprintMode))
	switch mode {
	case "off":
		return ""
	case "custom":
		return crypto.NormalizeCertFingerprint(in.Settings.CertFingerprint)
	case "pin":
		if boundCert != nil {
			return crypto.CertFingerprintSHA256(boundCert.CertPEM)
		}
		return ""
	default: // "" or "auto"
		if isDirectBoundCert && boundCert != nil && boundCert.Source == "self_signed" {
			return crypto.CertFingerprintSHA256(boundCert.CertPEM)
		}
		if boundCert == nil && (in.Settings.ClientTLS || in.Protocol == model.ProtoAnyTLS || in.Protocol == model.ProtoTrojan) {
			return crypto.NormalizeCertFingerprint(in.Settings.CertFingerprint)
		}
		return ""
	}
}

func nonEmpty(v, fallback string) string {
	if strings.TrimSpace(v) != "" {
		return v
	}
	return fallback
}

func nonEmptySlice(v, fallback []string) []string {
	if len(v) > 0 {
		return v
	}
	return fallback
}
