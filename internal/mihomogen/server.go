package mihomogen

import (
	"fmt"
	"net"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/mihob/mihob/internal/crypto"
	"github.com/mihob/mihob/internal/model"
	"github.com/mihob/mihob/internal/protocol"
	"github.com/mihob/mihob/internal/relay"
)

type ServerBundle struct {
	ConfigYAML string
	ConfigHash string
	Certs      []protocol.CertFile
}

// GenerateServerConfig builds a complete mihomo server config for a node by merging:
//  1. Baseline defaults (mode: direct, log-level: info, ipv6: true, allow-lan: false)
//  2. Server template YAML (if provided)
//  3. Node-level extra_server_yaml override (deep-merged)
//  4. Node-level quick overrides (server_log_level, server_ipv6)
//  5. Dynamic `type: mihob-node` proxy references expanded via cluster relay context (opts)
//  6. Control-plane managed fields (listeners always generated; external-controller* / secret stripped for Agent injection)
//
// Note: external-controller / external-controller-unix are injected by the Agent
// right before writing so Hub remains OS-agnostic (Linux Unix socket vs Windows loopback).
func GenerateServerConfig(
	node *model.Node,
	inbounds []model.Inbound,
	users []model.User,
	certs map[int64]*model.Certificate,
	serverTemplateYAML string,
	opts *ServerGenOptions,
	now time.Time,
) (*ServerBundle, error) {
	activeUsers := make([]struct {
		user     *model.User
		compiled *model.CompiledAccessPolicy
	}, 0, len(users))
	for i := range users {
		u := &users[i]
		if !u.IsActive(now) {
			continue
		}
		cp := u.AccessPolicy.Compile()
		if !cp.MatchNode(node) {
			continue
		}
		activeUsers = append(activeUsers, struct {
			user     *model.User
			compiled *model.CompiledAccessPolicy
		}{user: u, compiled: cp})
	}

	listeners := make([]map[string]any, 0, len(inbounds))
	usedCerts := map[int64]*model.Certificate{}
	var relayProxies []any

	if node.IsActive(now) {
		var relayPlan relay.ServerPlan
		if opts != nil {
			relayPlan = relay.PlanNodeServer(node, relay.ClusterState{
				Nodes:     opts.AllNodes,
				Inbounds:  opts.AllInbounds,
				Pools:     opts.AllRelayPools,
				Providers: opts.AllRelayProviders,
				Routes:    opts.AllRelayRoutes,
			}, now)
		}

		for _, in := range inbounds {
			if !in.Enabled {
				continue
			}
			if relayPlan.DisabledInboundIDs[in.ID] && (opts == nil || !opts.RelayInboundIDs[in.ID]) {
				continue
			}
			inboundUsers := make([]model.User, 0, len(activeUsers)+1)
			for _, au := range activeUsers {
				if au.compiled.MatchInbound(&in) {
					inboundUsers = append(inboundUsers, *au.user)
				}
			}
			if opts != nil && opts.RelayUser != nil && opts.RelayInboundIDs[in.ID] {
				inboundUsers = append(inboundUsers, *opts.RelayUser)
			}
			if len(inboundUsers) == 0 {
				continue
			}
			l, cert, err := buildListener(&in, inboundUsers, certs)
			if err != nil {
				return nil, fmt.Errorf("inbound %s (%s): %w", in.Name, in.Protocol, err)
			}
			if l != nil {
				listeners = append(listeners, l)
				if cert != nil {
					usedCerts[cert.ID] = cert
				}
			}
		}

		for _, t := range relayPlan.Tunnels {
			proxyName := "DIRECT"
			if t.ExitNode != nil && t.ExitInbound != nil {
				if opts == nil || opts.RelayUser == nil {
					continue
				}
				cleanExitInb := cleanServerPeerInbound(t.ExitInbound)
				p := buildClientProxy(relay.ProxyName(t.RouteID), t.ExitNode, &cleanExitInb, opts.RelayUser, certs)
				if p == nil {
					continue
				}
				relayProxies = append(relayProxies, p)
				proxyName = relay.ProxyName(t.RouteID)
			}
			listeners = append(listeners, map[string]any{
				"name":    relay.ListenerName(t.RouteID),
				"type":    "tunnel",
				"listen":  t.Listen,
				"port":    t.Port,
				"network": t.Network,
				"target":  t.TargetAddr,
				"proxy":   proxyName,
			})
		}
	}

	cfg := map[string]any{
		"mode":      "direct",
		"log-level": "info",
		"ipv6":      true,
		"allow-lan": false,
	}
	if strings.TrimSpace(serverTemplateYAML) != "" {
		if err := MergeServerYAML(cfg, serverTemplateYAML, serverTopProtectedKeys); err != nil {
			return nil, fmt.Errorf("server template YAML: %w", err)
		}
	}
	if err := ApplyNodeOutboundConfigWithOptions(cfg, &node.OutboundConfig, opts); err != nil {
		return nil, fmt.Errorf("node outbound config: %w", err)
	}
	if strings.TrimSpace(node.ExtraServerYAML) != "" {
		if err := MergeServerYAML(cfg, node.ExtraServerYAML, serverTopProtectedKeys); err != nil {
			return nil, fmt.Errorf("node extra server YAML: %w", err)
		}
	}
	if lvl := strings.TrimSpace(node.ServerLogLevel); lvl != "" {
		cfg["log-level"] = lvl
	}
	if node.ServerIPv6 != nil {
		cfg["ipv6"] = *node.ServerIPv6
	}
	if err := ExpandServerProxyRefs(node, cfg, certs, opts, now); err != nil {
		return nil, err
	}
	if len(relayProxies) > 0 {
		mergeProxiesByName(cfg, relayProxies)
	}
	for k := range serverTopProtectedKeys {
		delete(cfg, k)
	}
	cfg["listeners"] = listeners

	raw, err := yaml.Marshal(cfg)
	if err != nil {
		return nil, err
	}

	certFiles := make([]protocol.CertFile, 0, len(usedCerts))
	for _, c := range usedCerts {
		certFiles = append(certFiles, protocol.CertFile{
			ID:      c.ID,
			CertPEM: c.CertPEM,
			KeyPEM:  c.KeyPEM,
		})
	}
	sort.Slice(certFiles, func(i, j int) bool {
		return certFiles[i].ID < certFiles[j].ID
	})

	yamlStr := string(raw)
	var hashInput strings.Builder
	hashInput.WriteString(yamlStr)
	for _, cf := range certFiles {
		fmt.Fprintf(&hashInput, "\n--cert:%d--\n%s\n--key--\n%s", cf.ID, cf.CertPEM, cf.KeyPEM)
	}

	return &ServerBundle{
		ConfigYAML: yamlStr,
		ConfigHash: crypto.SHA256Hex(hashInput.String()),
		Certs:      certFiles,
	}, nil
}

func buildListener(
	in *model.Inbound,
	users []model.User,
	certs map[int64]*model.Certificate,
) (map[string]any, *model.Certificate, error) {
	listen := in.Listen
	if listen == "" {
		listen = "0.0.0.0"
	}
	l := map[string]any{
		"name":   in.Name,
		"type":   in.Protocol,
		"port":   in.Port,
		"listen": listen,
	}
	if pr := strings.TrimSpace(in.Settings.PortRange); pr != "" {
		l["port"] = pr
	}
	if in.Settings.RoutingMark > 0 {
		l["routing-mark"] = in.Settings.RoutingMark
	}
	if rule := strings.TrimSpace(in.Settings.ListenerRule); rule != "" {
		l["rule"] = rule
	}
	if proxy := strings.TrimSpace(in.Settings.ListenerProxy); proxy != "" {
		l["proxy"] = proxy
	}

	var boundCert *model.Certificate
	extraMap := parseExtraYAMLMap(in.Settings.ExtraServerYAML)
	hasExtraCert := hasNonEmptyString(extraMap, "certificate") && hasNonEmptyString(extraMap, "private-key")
	hasExtraAltTLS := hasNonEmptyMap(extraMap, "shadow-tls") ||
		hasNonEmptyMap(extraMap, "res-tls") ||
		hasNonEmptyMap(extraMap, "jls-config")
	hasExtraReality := hasNonEmptyMap(extraMap, "reality-config")
	hasExtraAllowInsecure := isTrueBool(extraMap, "allow-insecure")
	hasExtraTrojanSS := isNestedTrueBool(extraMap, "ss-option", "enabled")
	hasExtraTLSMirror := hasNonEmptyMap(extraMap, "tlsmirror-config")

	attachTLSExtras := func() {
		if echKey := strings.TrimSpace(in.Settings.ECHKey); echKey != "" {
			l["ech-key"] = echKey
		}
		if authType := strings.TrimSpace(in.Settings.ClientAuthType); authType != "" {
			l["client-auth-type"] = authType
		}
		if authCert := strings.TrimSpace(in.Settings.ClientAuthCert); authCert != "" {
			l["client-auth-cert"] = authCert
		}
		if len(in.Settings.ALPN) > 0 {
			if _, exists := l["alpn"]; !exists {
				l["alpn"] = in.Settings.ALPN
			}
		}
	}
	attachCert := func(required bool) error {
		if in.CertID == nil {
			if required {
				return fmt.Errorf("TLS certificate is required")
			}
			return nil
		}
		c, ok := certs[*in.CertID]
		if !ok || c.CertPEM == "" || c.KeyPEM == "" {
			if required {
				return fmt.Errorf("certificate %d not found or empty", *in.CertID)
			}
			return nil
		}
		l["certificate"] = fmt.Sprintf("./certs/cert-%d.crt", c.ID)
		l["private-key"] = fmt.Sprintf("./certs/cert-%d.key", c.ID)
		boundCert = c
		attachTLSExtras()
		return nil
	}
	attachCertOrAllowInsecure := func(supportsAllowInsecure bool, hasAltSecurity bool) error {
		if in.CertID != nil {
			return attachCert(true)
		}
		if hasExtraCert || hasAltSecurity {
			if hasExtraCert {
				attachTLSExtras()
			}
			return nil
		}
		if supportsAllowInsecure && (in.Settings.AllowInsecure || hasExtraAllowInsecure) {
			if !hasExtraAllowInsecure {
				l["allow-insecure"] = true
			}
			return nil
		}
		if supportsAllowInsecure {
			return fmt.Errorf("TLS certificate is required (or enable allow-insecure / configure shadow-tls, res-tls, or jls-config)")
		}
		return fmt.Errorf("TLS certificate is required")
	}

	attachReality := func() error {
		if hasExtraReality {
			return nil
		}
		if in.Settings.RealityDest == "" || in.Settings.RealityPrivateKey == "" {
			return fmt.Errorf("reality dest and private key are required")
		}
		serverNames := in.Settings.RealityServerNames
		if len(serverNames) == 0 {
			host := in.Settings.RealityDest
			if h, _, err := net.SplitHostPort(in.Settings.RealityDest); err == nil {
				host = h
			} else {
				host = strings.Trim(host, "[]")
			}
			serverNames = []string{host}
		}
		shortIDs := in.Settings.RealityShortIDs
		if len(shortIDs) == 0 {
			shortIDs = []string{""}
		}
		l["reality-config"] = map[string]any{
			"dest":         in.Settings.RealityDest,
			"private-key":  in.Settings.RealityPrivateKey,
			"server-names": serverNames,
			"short-id":     shortIDs,
		}
		return nil
	}

	attachTransport := func() {
		switch in.Settings.Network {
		case "ws":
			p := in.Settings.WSPath
			if p == "" {
				p = "/"
			}
			l["ws-path"] = p
		case "grpc":
			svc := in.Settings.GRPCServiceName
			if svc == "" {
				svc = "GunService"
			}
			l["grpc-service-name"] = svc
		case "xhttp":
			if in.Protocol == model.ProtoVLESS {
				p := in.Settings.XHTTPPath
				if p == "" {
					p = "/"
				}
				mode := in.Settings.XHTTPMode
				if mode == "" {
					mode = "auto"
				}
				xCfg := map[string]any{
					"path": p,
					"mode": mode,
				}
				if in.Settings.XHTTPHost != "" {
					xCfg["host"] = in.Settings.XHTTPHost
				}
				if in.Settings.XHTTPNoSSEHeader {
					xCfg["no-sse-header"] = true
				}
				if pad := strings.TrimSpace(in.Settings.XHTTPPaddingBytes); pad != "" {
					xCfg["x-padding-bytes"] = pad
				}
				l["xhttp-config"] = xCfg
			}
		}
	}

	switch in.Protocol {
	case model.ProtoVLESS:
		uList := make([]map[string]any, 0, len(users))
		for _, u := range users {
			entry := map[string]any{
				"username": u.Username,
				"uuid":     u.UUID,
			}
			if in.Settings.Flow != "" && (in.Settings.Network == "" || in.Settings.Network == "tcp") {
				entry["flow"] = in.Settings.Flow
			}
			uList = append(uList, entry)
		}
		l["users"] = uList
		if strings.TrimSpace(in.Settings.VLESSDecryption) != "" {
			l["decryption"] = strings.TrimSpace(in.Settings.VLESSDecryption)
		}
		attachTransport()
		switch in.Settings.Security {
		case "reality":
			if err := attachReality(); err != nil {
				return nil, nil, err
			}
		case "tls":
			hasAlt := hasExtraAltTLS || hasExtraReality || strings.TrimSpace(in.Settings.VLESSDecryption) != ""
			if err := attachCertOrAllowInsecure(true, hasAlt); err != nil {
				return nil, nil, err
			}
		default:
			if in.Settings.AllowInsecure || (!hasExtraCert && !hasExtraAltTLS && !hasExtraReality && strings.TrimSpace(in.Settings.VLESSDecryption) == "") {
				l["allow-insecure"] = true
			}
		}

	case model.ProtoVMess:
		uList := make([]map[string]any, 0, len(users))
		for _, u := range users {
			uList = append(uList, map[string]any{
				"username": u.Username,
				"uuid":     u.UUID,
				"alterId":  in.Settings.AlterID,
			})
		}
		l["users"] = uList
		attachTransport()
		switch in.Settings.Security {
		case "reality":
			if err := attachReality(); err != nil {
				return nil, nil, err
			}
		case "tls":
			if err := attachCertOrAllowInsecure(false, hasExtraAltTLS || hasExtraReality || hasExtraTLSMirror); err != nil {
				return nil, nil, err
			}
		}

	case model.ProtoTrojan:
		uList := make([]map[string]any, 0, len(users))
		for _, u := range users {
			uList = append(uList, map[string]any{
				"username": u.Username,
				"password": u.Password,
			})
		}
		l["users"] = uList
		attachTransport()
		switch in.Settings.Security {
		case "reality":
			if err := attachReality(); err != nil {
				return nil, nil, err
			}
		case "tls", "":
			hasAlt := hasExtraAltTLS || hasExtraReality || hasExtraTrojanSS
			if err := attachCertOrAllowInsecure(true, hasAlt); err != nil {
				return nil, nil, err
			}
		default:
			if in.Settings.AllowInsecure || (!hasExtraCert && !hasExtraAltTLS && !hasExtraReality && !hasExtraTrojanSS) {
				l["allow-insecure"] = true
			}
		}

	case model.ProtoHysteria2:
		uMap := make(map[string]string, len(users))
		for _, u := range users {
			uMap[u.Username] = u.Password
		}
		l["users"] = uMap
		if in.Settings.UpMbps > 0 {
			l["up"] = in.Settings.UpMbps
		}
		if in.Settings.DownMbps > 0 {
			l["down"] = in.Settings.DownMbps
		}
		l["ignore-client-bandwidth"] = in.Settings.IgnoreClientBandwidth
		if in.Settings.Obfs != "" {
			l["obfs"] = in.Settings.Obfs
			l["obfs-password"] = in.Settings.ObfsPassword
		}
		if in.Settings.Masquerade != "" {
			l["masquerade"] = in.Settings.Masquerade
		}
		if in.Settings.BBRProfile != "" {
			l["bbr-profile"] = in.Settings.BBRProfile
		}
		if in.Settings.CWND > 0 {
			l["cwnd"] = in.Settings.CWND
		}
		alpn := in.Settings.ALPN
		if len(alpn) == 0 {
			alpn = []string{"h3"}
		}
		l["alpn"] = alpn
		if err := attachCertOrAllowInsecure(false, false); err != nil {
			return nil, nil, err
		}

	case model.ProtoTUIC:
		uMap := make(map[string]string, len(users))
		for _, u := range users {
			uMap[u.UUID] = u.Password
		}
		l["users"] = uMap
		cc := in.Settings.CongestionController
		if cc == "" {
			cc = "bbr"
		}
		l["congestion-controller"] = cc
		if in.Settings.CWND > 0 {
			l["cwnd"] = in.Settings.CWND
		}
		idle := in.Settings.MaxIdleTime
		if idle <= 0 {
			idle = 15000
		}
		l["max-idle-time"] = idle
		alpn := in.Settings.ALPN
		if len(alpn) == 0 {
			alpn = []string{"h3"}
		}
		l["alpn"] = alpn
		if err := attachCertOrAllowInsecure(false, false); err != nil {
			return nil, nil, err
		}

	case model.ProtoAnyTLS:
		uMap := make(map[string]string, len(users))
		for _, u := range users {
			uMap[u.Username] = u.Password
		}
		l["users"] = uMap
		if ps := strings.TrimSpace(in.Settings.PaddingScheme); ps != "" {
			if strings.Contains(ps, "\n") {
				lines := strings.Split(ps, "\n")
				arr := make([]string, 0, len(lines))
				for _, line := range lines {
					if trimmed := strings.TrimSpace(line); trimmed != "" {
						arr = append(arr, trimmed)
					}
				}
				if len(arr) > 0 {
					l["padding-scheme"] = arr
				}
			} else {
				l["padding-scheme"] = ps
			}
		}
		switch in.Settings.Security {
		case "none":
			if in.Settings.AllowInsecure || (!hasExtraCert && !hasExtraAltTLS) {
				l["allow-insecure"] = true
			}
		default:
			if err := attachCertOrAllowInsecure(true, hasExtraAltTLS); err != nil {
				return nil, nil, err
			}
		}

	case model.ProtoShadowsocks:
		cipher := in.Settings.SSCipher
		if cipher == "" {
			cipher = "2022-blake3-aes-128-gcm"
		}
		l["cipher"] = cipher
		l["udp"] = true
		uMap := make(map[string]string, len(users))
		if strings.HasPrefix(cipher, "2022-blake3-aes-128") {
			l["password"] = in.Settings.SSServerPassword
			for _, u := range users {
				uMap[u.Username] = u.SSKey16
			}
		} else if strings.HasPrefix(cipher, "2022-blake3-aes-256") {
			l["password"] = in.Settings.SSServerPassword
			for _, u := range users {
				uMap[u.Username] = u.SSKey32
			}
		} else {
			// Standard AEAD multi-user leaves top-level password empty
			l["password"] = ""
			for _, u := range users {
				uMap[u.Username] = u.Password
			}
		}
		l["users"] = uMap

	case model.ProtoMieru:
		transport := strings.ToUpper(strings.TrimSpace(in.Settings.MieruTransport))
		if transport != "TCP" && transport != "UDP" {
			transport = "TCP"
		}
		l["transport"] = transport
		if pr := strings.TrimSpace(in.Settings.MieruPortRange); pr != "" {
			l["port"] = pr
		}
		uMap := make(map[string]string, len(users))
		for _, u := range users {
			uMap[u.Username] = u.Password
		}
		l["users"] = uMap
		if tp := strings.TrimSpace(in.Settings.MieruTrafficPattern); tp != "" {
			l["traffic-pattern"] = tp
		}
		if in.Settings.MieruTCPIdleTimeout >= 60 {
			l["tcp-idle-timeout"] = in.Settings.MieruTCPIdleTimeout
		}
		if in.Settings.MieruUserHintMandatory {
			l["user-hint-is-mandatory"] = true
		}

	case model.ProtoTrustTunnel:
		uList := make([]map[string]any, 0, len(users))
		for _, u := range users {
			uList = append(uList, map[string]any{
				"username": u.Username,
				"password": u.Password,
			})
		}
		l["users"] = uList
		switch strings.ToLower(strings.TrimSpace(in.Settings.TrustTunnelNetwork)) {
		case "tcp":
			l["network"] = []string{"tcp"}
		case "udp", "quic":
			l["network"] = []string{"udp"}
		default:
			l["network"] = []string{"tcp", "udp"}
		}
		if in.Settings.CongestionController != "" {
			l["congestion-controller"] = in.Settings.CongestionController
		}
		if in.Settings.CWND > 0 {
			l["cwnd"] = in.Settings.CWND
		}
		if in.Settings.BBRProfile != "" {
			l["bbr-profile"] = in.Settings.BBRProfile
		}
		if err := attachCertOrAllowInsecure(false, false); err != nil {
			return nil, nil, err
		}

	case model.ProtoNaive:
		uList := make([]map[string]any, 0, len(users))
		for _, u := range users {
			uList = append(uList, map[string]any{
				"username": u.Username,
				"password": u.Password,
			})
		}
		l["users"] = uList
		isCleartext := in.Settings.Security == "none" && !hasExtraCert
		if isCleartext {
			l["network"] = []string{"tcp"}
		} else {
			netMode := strings.ToLower(strings.TrimSpace(in.Settings.NaiveNetwork))
			switch netMode {
			case "tcp":
				l["network"] = []string{"tcp"}
			case "udp", "quic":
				l["network"] = []string{"udp"}
			default:
				l["network"] = []string{"tcp", "udp"}
			}
			if netMode != "tcp" {
				if in.Settings.CongestionController != "" {
					l["congestion-controller"] = in.Settings.CongestionController
				}
				if in.Settings.CWND > 0 {
					l["cwnd"] = in.Settings.CWND
				}
				if in.Settings.BBRProfile != "" {
					l["bbr-profile"] = in.Settings.BBRProfile
				}
			}
			if err := attachCertOrAllowInsecure(false, false); err != nil {
				return nil, nil, err
			}
			delete(l, "alpn")
		}

	case model.ProtoShadowQuic:
		addr := strings.TrimSpace(in.Settings.ShadowQuicJLSAddr)
		if addr == "" {
			return nil, nil, fmt.Errorf("shadowquic jls-upstream addr is required")
		}
		uList := make([]map[string]any, 0, len(users))
		for _, u := range users {
			uList = append(uList, map[string]any{
				"username": u.Username,
				"password": u.Password,
			})
		}
		l["users"] = uList
		jlsUpstream := map[string]any{
			"addr": addr,
		}
		if jlsSNI := strings.TrimSpace(in.Settings.ShadowQuicJLSSNI); jlsSNI != "" {
			jlsUpstream["sni"] = jlsSNI
		}
		if jlsProxy := strings.TrimSpace(in.Settings.ShadowQuicJLSProxy); jlsProxy != "" {
			jlsUpstream["proxy"] = jlsProxy
		}
		l["jls-upstream"] = jlsUpstream
		alpn := in.Settings.ALPN
		if len(alpn) == 0 {
			alpn = []string{"h3"}
		}
		l["alpn"] = alpn
		l["zero-rtt"] = in.Settings.ShadowQuicZeroRTT
		cc := in.Settings.CongestionController
		if cc == "" {
			cc = "bbr"
		}
		l["congestion-controller"] = cc
		if in.Settings.CWND > 0 {
			l["cwnd"] = in.Settings.CWND
		}
		if in.Settings.UpMbps > 0 {
			l["up"] = in.Settings.UpMbps
		}
		if in.Settings.DownMbps > 0 {
			l["down"] = in.Settings.DownMbps
		}
		l["ignore-client-bandwidth"] = in.Settings.IgnoreClientBandwidth
		if in.Settings.BBRProfile != "" {
			l["bbr-profile"] = in.Settings.BBRProfile
		}

	case model.ProtoSnell:
		psk := strings.TrimSpace(in.Settings.SnellPSK)
		if psk == "" {
			return nil, nil, fmt.Errorf("snell psk is required")
		}
		ver := in.Settings.SnellVersion
		if ver < 1 || ver > 6 {
			ver = 4
		}
		l["psk"] = psk
		l["version"] = ver
		if ver >= 3 {
			l["udp"] = true
		}
		if ver == 6 {
			if mode := strings.TrimSpace(in.Settings.SnellMode); mode != "" {
				l["mode"] = mode
			}
		} else if obfsMode := strings.TrimSpace(in.Settings.SnellObfsMode); obfsMode != "" {
			obfsOpts := map[string]any{
				"mode": obfsMode,
			}
			if obfsHost := strings.TrimSpace(in.Settings.SnellObfsHost); obfsHost != "" {
				obfsOpts["host"] = obfsHost
			}
			l["obfs-opts"] = obfsOpts
		}

	case model.ProtoSudoku:
		key := strings.TrimSpace(in.Settings.SudokuKey)
		if key == "" {
			return nil, nil, fmt.Errorf("sudoku key is required")
		}
		ver := in.Settings.SudokuVersion
		if ver != 1 {
			ver = 2
		}
		if ver == 2 {
			if _, err := crypto.SudokuV2PublicKey(key); err != nil {
				return nil, nil, fmt.Errorf("invalid sudoku v2 server private key: %w", err)
			}
			l["key"] = key
			uList := make([]map[string]any, 0, len(users))
			for _, u := range users {
				cred, err := crypto.SudokuV2Credential(u.SudokuV2Key)
				if err != nil {
					return nil, nil, fmt.Errorf("invalid sudoku v2 key for user %q: %w", u.Username, err)
				}
				uList = append(uList, map[string]any{
					"key":   cred,
					"alias": u.Username,
				})
			}
			l["users"] = uList
			if in.Settings.SudokuPaddingRate != nil {
				l["padding-rate"] = *in.Settings.SudokuPaddingRate
			}
			udpMode := strings.ToLower(strings.TrimSpace(in.Settings.SudokuUDPMode))
			if udpMode == "on" || udpMode == "off" || udpMode == "force" {
				l["udp-mode"] = udpMode
			}
			if udpMode != "force" {
				if !in.Settings.SudokuDisableHTTPMask {
					l["httpmask"] = map[string]any{
						"disable": false,
					}
				}
				if fb := strings.TrimSpace(in.Settings.SudokuFallback); fb != "" {
					l["fallback"] = fb
				}
			}
		} else {
			l["key"] = key
			if aead := strings.TrimSpace(in.Settings.SudokuAEADMethod); aead != "" {
				l["aead-method"] = aead
			}
			if tt := strings.TrimSpace(in.Settings.SudokuTableType); tt != "" {
				l["table-type"] = tt
			}
			if ct := strings.TrimSpace(in.Settings.SudokuCustomTable); ct != "" {
				l["custom-table"] = ct
			}
			if mux := strings.TrimSpace(in.Settings.SudokuMultiplex); mux != "" {
				l["multiplex"] = mux
			}
			if in.Settings.SudokuPaddingRate != nil {
				l["padding-rate"] = *in.Settings.SudokuPaddingRate
			}
			if in.Settings.SudokuEnablePureDownlink != nil {
				l["enable-pure-downlink"] = *in.Settings.SudokuEnablePureDownlink
			}
			httpMask := map[string]any{
				"disable": in.Settings.SudokuDisableHTTPMask,
			}
			if !in.Settings.SudokuDisableHTTPMask {
				if mode := strings.TrimSpace(in.Settings.SudokuHTTPMaskMode); mode != "" {
					httpMask["mode"] = mode
				}
				if pr := strings.TrimSpace(in.Settings.SudokuPathRoot); pr != "" {
					httpMask["path-root"] = pr
				}
			}
			l["httpmask"] = httpMask
			if fb := strings.TrimSpace(in.Settings.SudokuFallback); fb != "" {
				l["fallback"] = fb
			}
		}

	case model.ProtoHTTP, model.ProtoSocks, model.ProtoMixed:
		uList := make([]map[string]any, 0, len(users))
		for _, u := range users {
			uList = append(uList, map[string]any{
				"username": u.Username,
				"password": u.Password,
			})
		}
		l["users"] = uList
		if in.Protocol == model.ProtoSocks || in.Protocol == model.ProtoMixed {
			l["udp"] = true
		}
		switch in.Settings.Security {
		case "tls":
			if err := attachCertOrAllowInsecure(false, false); err != nil {
				return nil, nil, err
			}
		case "reality":
			if err := attachReality(); err != nil {
				return nil, nil, err
			}
		}

	default:
		return nil, nil, fmt.Errorf("unsupported protocol: %s", in.Protocol)
	}

	if err := MergeExtraYAML(l, in.Settings.ExtraServerYAML, serverProtectedKeys); err != nil {
		return nil, nil, err
	}

	return l, boundCert, nil
}

func parseExtraYAMLMap(raw string) map[string]any {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil
	}
	var doc map[string]any
	if err := yaml.Unmarshal([]byte(trimmed), &doc); err != nil {
		return nil
	}
	return doc
}

func hasNonEmptyString(m map[string]any, key string) bool {
	if m == nil {
		return false
	}
	s, ok := m[key].(string)
	return ok && strings.TrimSpace(s) != ""
}

func hasNonEmptyMap(m map[string]any, key string) bool {
	if m == nil {
		return false
	}
	sub, ok := m[key].(map[string]any)
	return ok && len(sub) > 0
}

func isTrueBool(m map[string]any, key string) bool {
	if m == nil {
		return false
	}
	b, ok := m[key].(bool)
	return ok && b
}

func isNestedTrueBool(m map[string]any, parent, key string) bool {
	if m == nil {
		return false
	}
	sub, ok := m[parent].(map[string]any)
	if !ok {
		return false
	}
	return isTrueBool(sub, key)
}
