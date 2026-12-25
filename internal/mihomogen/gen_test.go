package mihomogen

import (
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/mihob/mihob/internal/crypto"
	"github.com/mihob/mihob/internal/db"
	"github.com/mihob/mihob/internal/model"
)

func TestGenerateAllSixteenProtocols(t *testing.T) {
	priv, pub, err := crypto.GenerateRealityKeyPair()
	if err != nil {
		t.Fatalf("reality keypair: %v", err)
	}
	cPEM, kPEM, nb, na, err := crypto.GenerateSelfSignedCert("node.example.com", nil, 365)
	if err != nil {
		t.Fatalf("self signed cert: %v", err)
	}
	certID := int64(1)
	certs := map[int64]*model.Certificate{
		1: {
			ID: 1, Name: "test-cert", Domain: "node.example.com", Source: "self_signed",
			CertPEM: cPEM, KeyPEM: kPEM, NotBefore: &nb, NotAfter: &na,
		},
	}

	node := &model.Node{
		ID: 1, Name: "JP-Tokyo", Host: "jp.example.com", Enabled: true,
		TrafficMultiplier: 1.0,
	}
	padRate := 0.25
	uotTrue := true
	sudokuV2Priv, sudokuV2Pub, err := crypto.GenerateSudokuV2KeyPair()
	if err != nil {
		t.Fatalf("sudoku v2 keypair: %v", err)
	}
	userSudokuPriv, _, err := crypto.GenerateSudokuV2KeyPair()
	if err != nil {
		t.Fatalf("user sudoku v2 keypair: %v", err)
	}
	inbounds := []model.Inbound{
		{
			ID: 1, NodeID: 1, Name: "vless-reality", Tag: "VLESS", Protocol: model.ProtoVLESS,
			Port: 443, Enabled: true,
			Settings: model.InboundSettings{
				Security: "reality", Network: "tcp", Flow: "xtls-rprx-vision",
				RealityDest: "www.microsoft.com:443", RealityServerNames: []string{"www.microsoft.com"},
				RealityPrivateKey: priv, RealityPublicKey: pub, RealityShortIDs: []string{"a1b2c3d4"},
			},
		},
		{
			ID: 2, NodeID: 1, Name: "vmess-ws", Tag: "VMess", Protocol: model.ProtoVMess,
			Port: 8443, CertID: &certID, Enabled: true,
			Settings: model.InboundSettings{Security: "tls", Network: "ws", WSPath: "/vmess", AlterID: 0},
		},
		{
			ID: 3, NodeID: 1, Name: "trojan-tls", Tag: "Trojan", Protocol: model.ProtoTrojan,
			Port: 2053, CertID: &certID, Enabled: true,
			Settings: model.InboundSettings{Security: "tls", Network: "tcp"},
		},
		{
			ID: 4, NodeID: 1, Name: "hy2-in", Tag: "HY2", Protocol: model.ProtoHysteria2,
			Port: 3443, CertID: &certID, Enabled: true,
			Settings: model.InboundSettings{
				UpMbps: 100, DownMbps: 500, Obfs: "salamander", ObfsPassword: "obfspass",
				Masquerade: "https://example.com", BBRProfile: "conservative",
			},
		},
		{
			ID: 5, NodeID: 1, Name: "tuic-in", Tag: "TUIC", Protocol: model.ProtoTUIC,
			Port: 4443, CertID: &certID, Enabled: true,
			Settings: model.InboundSettings{CongestionController: "bbr", UDPRelayMode: "native"},
		},
		{
			ID: 6, NodeID: 1, Name: "anytls-in", Tag: "AnyTLS", Protocol: model.ProtoAnyTLS,
			Port: 5443, CertID: &certID, Enabled: true,
			Settings: model.InboundSettings{PaddingScheme: "stop=8"},
		},
		{
			ID: 7, NodeID: 1, Name: "ss-2022", Tag: "SS2022", Protocol: model.ProtoShadowsocks,
			Port: 6443, Enabled: true,
			Settings: model.InboundSettings{
				SSCipher: "2022-blake3-aes-128-gcm", SSServerPassword: crypto.RandomBase64(16), UDP: true,
			},
		},
		{
			ID: 8, NodeID: 1, Name: "mieru-in", Tag: "Mieru", Protocol: model.ProtoMieru,
			Port: 7443, Enabled: true,
			Settings: model.InboundSettings{
				MieruTransport: "TCP", MieruPortRange: "20000-20010", MieruMultiplexing: "MULTIPLEXING_LOW",
				MieruTCPIdleTimeout: 120,
			},
		},
		{
			ID: 9, NodeID: 1, Name: "trusttunnel-in", Tag: "TrustTunnel", Protocol: model.ProtoTrustTunnel,
			Port: 8444, CertID: &certID, Enabled: true,
			Settings: model.InboundSettings{
				Security: "tls", TrustTunnelNetwork: "both", CongestionController: "bbr",
			},
		},
		{
			ID: 10, NodeID: 1, Name: "shadowquic-in", Tag: "ShadowQUIC", Protocol: model.ProtoShadowQuic,
			Port: 9443, Enabled: true,
			Settings: model.InboundSettings{
				ShadowQuicJLSAddr: "www.microsoft.com:443", ShadowQuicJLSSNI: "www.microsoft.com",
				ShadowQuicZeroRTT: true, CongestionController: "bbr", UpMbps: 100, DownMbps: 500,
			},
		},
		{
			ID: 11, NodeID: 1, Name: "snell-in", Tag: "Snell", Protocol: model.ProtoSnell,
			Port: 10443, Enabled: true,
			Settings: model.InboundSettings{
				SnellPSK: crypto.RandomToken(24), SnellVersion: 4, SnellObfsMode: "http", SnellObfsHost: "bing.com",
			},
		},
		{
			ID: 12, NodeID: 1, Name: "sudoku-in", Tag: "Sudoku", Protocol: model.ProtoSudoku,
			Port: 11443, Enabled: true,
			Settings: model.InboundSettings{
				SudokuVersion: 2, SudokuKey: sudokuV2Priv, SudokuServerPublicKey: sudokuV2Pub,
				SudokuTableType: "prefer_ascii", SudokuPaddingRate: &padRate,
				SudokuUDPMode: "on", SudokuConns: 4, SudokuDisableHTTPMask: true,
			},
		},
		{
			ID: 13, NodeID: 1, Name: "https-in", Tag: "HTTPS", Protocol: model.ProtoHTTP,
			Port: 12443, CertID: &certID, Enabled: true,
			Settings: model.InboundSettings{Security: "tls"},
		},
		{
			ID: 14, NodeID: 1, Name: "socks-in", Tag: "SOCKS5", Protocol: model.ProtoSocks,
			Port: 13443, CertID: &certID, Enabled: true,
			Settings: model.InboundSettings{Security: "tls"},
		},
		{
			ID: 15, NodeID: 1, Name: "mixed-in", Tag: "Mixed", Protocol: model.ProtoMixed,
			Port: 14443, Enabled: true,
			Settings: model.InboundSettings{Security: "none"},
		},
		{
			ID: 16, NodeID: 1, Name: "naive-in", Tag: "Naive", Protocol: model.ProtoNaive,
			Port: 15443, CertID: &certID, Enabled: true,
			Settings: model.InboundSettings{
				Security: "tls", NaiveNetwork: "both", NaiveProtocol: "https",
				NaiveUDPOverTCP: &uotTrue, NaiveUDPOverTCPVersion: 2,
				CongestionController: "bbr", BBRProfile: "standard", CWND: 32,
			},
		},
	}

	activeUser := model.User{
		ID: 1, Username: "alice", UUID: crypto.NewUUID(), Password: "alice-password",
		SSKey16: crypto.RandomBase64(16), SSKey32: crypto.RandomBase64(32),
		SudokuV2Key: userSudokuPriv, Enabled: true,
	}
	expiredTime := time.Now().Add(-time.Hour)
	expiredUser := model.User{
		ID: 2, Username: "bob", UUID: crypto.NewUUID(), Password: "bob-password",
		SSKey16: crypto.RandomBase64(16), SSKey32: crypto.RandomBase64(32), Enabled: true, ExpireAt: &expiredTime,
	}

	bundle, err := GenerateServerConfig(node, inbounds, []model.User{activeUser, expiredUser}, certs, "", nil, time.Now())
	if err != nil {
		t.Fatalf("GenerateServerConfig failed: %v", err)
	}

	var parsedServer map[string]any
	if err := yaml.Unmarshal([]byte(bundle.ConfigYAML), &parsedServer); err != nil {
		t.Fatalf("server yaml unmarshal failed: %v\n%s", err, bundle.ConfigYAML)
	}
	listeners, ok := parsedServer["listeners"].([]any)
	if !ok || len(listeners) != 16 {
		t.Fatalf("expected 16 listeners, got %d", len(listeners))
	}
	if len(bundle.Certs) != 1 {
		t.Fatalf("expected 1 cert file bundled, got %d", len(bundle.Certs))
	}

	// Render client subscription using default template
	subYAML, err := RenderUserSubscription(&activeUser, []NodeWithInbounds{{Node: *node, Inbounds: inbounds}}, certs, db.DefaultMihomoTemplate)
	if err != nil {
		t.Fatalf("RenderUserSubscription failed: %v", err)
	}
	var parsedClient map[string]any
	if err := yaml.Unmarshal([]byte(subYAML), &parsedClient); err != nil {
		t.Fatalf("client yaml unmarshal failed: %v\n%s", err, subYAML)
	}
	proxies, ok := parsedClient["proxies"].([]any)
	if !ok || len(proxies) != 16 {
		t.Fatalf("expected 16 client proxies, got %d\n%s", len(proxies), subYAML)
	}

	// Verify Mieru client proxy uses port-range exclusively (not both port and port-range)
	for _, raw := range proxies {
		m, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if m["type"] == "mieru" {
			if _, hasPort := m["port"]; hasPort {
				t.Fatalf("mieru client proxy must not set both port and port-range: %v", m)
			}
			if m["port-range"] != "20000-20010" {
				t.Fatalf("expected mieru port-range 20000-20010, got %v", m["port-range"])
			}
		}
	}
}

func TestCustomInboundProxyName(t *testing.T) {
	node := &model.Node{ID: 1, Name: "JP-Tokyo", Host: "jp.example.com", Enabled: true}
	user := model.User{
		ID: 1, Username: "alice", UUID: crypto.NewUUID(), Password: "pw",
		SSKey16: crypto.RandomBase64(16), SSKey32: crypto.RandomBase64(32), Enabled: true,
	}
	inbounds := []model.Inbound{
		{
			ID: 1, NodeID: 1, Name: "ss-1", Tag: "SS", Protocol: model.ProtoShadowsocks,
			Port: 6443, Enabled: true,
			Settings: model.InboundSettings{
				ProxyName:        "🇯🇵 东京专线 Custom",
				SSCipher:         "2022-blake3-aes-128-gcm",
				SSServerPassword: crypto.RandomBase64(16),
			},
		},
		{
			ID: 2, NodeID: 1, Name: "ss-2", Tag: "SS2", Protocol: model.ProtoShadowsocks,
			Port: 6444, Enabled: true,
			Settings: model.InboundSettings{
				SSCipher:         "2022-blake3-aes-128-gcm",
				SSServerPassword: crypto.RandomBase64(16),
			},
		},
	}
	subYAML, err := RenderUserSubscription(&user, []NodeWithInbounds{{Node: *node, Inbounds: inbounds}}, map[int64]*model.Certificate{}, db.DefaultMihomoTemplate)
	if err != nil {
		t.Fatalf("RenderUserSubscription failed: %v", err)
	}
	var parsed map[string]any
	if err := yaml.Unmarshal([]byte(subYAML), &parsed); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	proxies := parsed["proxies"].([]any)
	if len(proxies) != 2 {
		t.Fatalf("expected 2 proxies, got %d", len(proxies))
	}
	p0 := proxies[0].(map[string]any)
	p1 := proxies[1].(map[string]any)
	if p0["name"] != "🇯🇵 东京专线 Custom" {
		t.Fatalf("expected custom proxy name, got %v", p0["name"])
	}
	if p1["name"] != "JP-Tokyo · SS2" {
		t.Fatalf("expected default proxy name, got %v", p1["name"])
	}
}

func TestCloudflareTunnelClientOverride(t *testing.T) {
	node := &model.Node{ID: 1, Name: "CF-Node", Host: "origin.example.com", Enabled: true}
	user := model.User{
		ID: 1, Username: "alice", UUID: crypto.NewUUID(), Password: "pw",
		SSKey16: crypto.RandomBase64(16), SSKey32: crypto.RandomBase64(32), Enabled: true,
	}
	inbounds := []model.Inbound{
		{
			ID: 1, NodeID: 1, Name: "vless-cf", Tag: "CF-WS", Protocol: model.ProtoVLESS,
			Listen: "127.0.0.1", Port: 10086, Enabled: true,
			Settings: model.InboundSettings{
				Security:     "none",
				Network:      "ws",
				WSPath:       "/cf-ws",
				SNI:          "tunnel.example.com",
				ClientServer: "104.16.1.1",
				ClientPort:   443,
				ClientTLS:    true,
			},
		},
	}
	subYAML, err := RenderUserSubscription(&user, []NodeWithInbounds{{Node: *node, Inbounds: inbounds}}, map[int64]*model.Certificate{}, db.DefaultMihomoTemplate)
	if err != nil {
		t.Fatalf("RenderUserSubscription failed: %v", err)
	}
	var parsed map[string]any
	if err := yaml.Unmarshal([]byte(subYAML), &parsed); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	proxies := parsed["proxies"].([]any)
	p := proxies[0].(map[string]any)
	if p["server"] != "104.16.1.1" || p["port"] != 443 || p["tls"] != true || p["servername"] != "tunnel.example.com" {
		t.Fatalf("unexpected cf tunnel client proxy: %+v", p)
	}
	wsOpts := p["ws-opts"].(map[string]any)
	headers := wsOpts["headers"].(map[string]any)
	if headers["Host"] != "tunnel.example.com" {
		t.Fatalf("expected ws Host header tunnel.example.com, got %v", headers["Host"])
	}
}

func TestWSTLSCDNClientOverride(t *testing.T) {
	node := &model.Node{ID: 1, Name: "CDN-Node", Host: "origin.example.com", Enabled: true}
	user := model.User{
		ID: 1, Username: "alice", UUID: crypto.NewUUID(), Password: "pw",
		SSKey16: crypto.RandomBase64(16), SSKey32: crypto.RandomBase64(32), Enabled: true,
	}
	inbounds := []model.Inbound{
		{
			ID: 1, NodeID: 1, Name: "vless-ws-tls", Tag: "WS-TLS", Protocol: model.ProtoVLESS,
			Listen: "0.0.0.0", Port: 2053, Enabled: true,
			Settings: model.InboundSettings{
				Security:     "tls",
				Network:      "ws",
				WSPath:       "/ws",
				SNI:          "cdn.example.com",
				ClientServer: "104.16.1.1",
				ClientPort:   443,
			},
		},
	}
	subYAML, err := RenderUserSubscription(&user, []NodeWithInbounds{{Node: *node, Inbounds: inbounds}}, map[int64]*model.Certificate{}, db.DefaultMihomoTemplate)
	if err != nil {
		t.Fatalf("RenderUserSubscription failed: %v", err)
	}
	var parsed map[string]any
	if err := yaml.Unmarshal([]byte(subYAML), &parsed); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	proxies := parsed["proxies"].([]any)
	p := proxies[0].(map[string]any)
	if p["server"] != "104.16.1.1" || p["port"] != 443 || p["tls"] != true || p["servername"] != "cdn.example.com" {
		t.Fatalf("unexpected ws+tls cdn client proxy: %+v", p)
	}
	wsOpts := p["ws-opts"].(map[string]any)
	headers := wsOpts["headers"].(map[string]any)
	if headers["Host"] != "cdn.example.com" {
		t.Fatalf("expected ws Host header auto-filled from SNI cdn.example.com, got %v", headers["Host"])
	}
}

func TestPerInboundUserAccessFiltering(t *testing.T) {
	priv, pub, err := crypto.GenerateRealityKeyPair()
	if err != nil {
		t.Fatalf("reality keypair: %v", err)
	}
	node := &model.Node{
		ID: 1, Name: "HK-IEPL-01", Host: "hk.example.com",
		Tags: []string{"IEPL", "VIP"}, Enabled: true,
	}
	inbounds := []model.Inbound{
		{
			ID: 10, NodeID: 1, Name: "vless-in", Tag: "VLESS", Tags: []string{"direct"},
			Protocol: model.ProtoVLESS, Port: 443, Enabled: true,
			Settings: model.InboundSettings{
				Security: "reality", Network: "tcp",
				RealityDest: "www.microsoft.com:443", RealityPrivateKey: priv, RealityPublicKey: pub,
			},
		},
		{
			ID: 11, NodeID: 1, Name: "ss-in", Tag: "SS", Tags: []string{"backup"},
			Protocol: model.ProtoShadowsocks, Port: 8443, Enabled: true,
			Settings: model.InboundSettings{
				SSCipher: "2022-blake3-aes-128-gcm", SSServerPassword: crypto.RandomBase64(16),
			},
		},
		{
			ID: 12, NodeID: 1, Name: "mixed-in", Tag: "Mixed", Tags: []string{"internal"},
			Protocol: model.ProtoMixed, Port: 1080, Enabled: true,
			Settings: model.InboundSettings{Security: "none"},
		},
	}

	userVLESS := model.User{
		ID: 1, Username: "alice", UUID: crypto.NewUUID(), Password: "pw1",
		SSKey16: crypto.RandomBase64(16), SSKey32: crypto.RandomBase64(32), Enabled: true,
		AccessPolicy: model.AccessPolicy{
			NodeMode:         model.AccessModeRule,
			NodeTags:         []string{"IEPL"},
			InboundMode:      model.AccessModeRule,
			InboundProtocols: []string{model.ProtoVLESS},
		},
	}
	userSS := model.User{
		ID: 2, Username: "bob", UUID: crypto.NewUUID(), Password: "pw2",
		SSKey16: crypto.RandomBase64(16), SSKey32: crypto.RandomBase64(32), Enabled: true,
		AccessPolicy: model.AccessPolicy{
			NodeMode:    model.AccessModeRule,
			NodeTags:    []string{"VIP"},
			InboundMode: model.AccessModeManual,
			InboundIDs:  []int64{11},
		},
	}

	bundle, err := GenerateServerConfig(node, inbounds, []model.User{userVLESS, userSS}, map[int64]*model.Certificate{}, "", nil, time.Now())
	if err != nil {
		t.Fatalf("GenerateServerConfig failed: %v", err)
	}
	var parsed map[string]any
	if err := yaml.Unmarshal([]byte(bundle.ConfigYAML), &parsed); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	listeners := parsed["listeners"].([]any)
	// mixed-in has 0 authorized users, so only 2 listeners should be emitted
	if len(listeners) != 2 {
		t.Fatalf("expected 2 listeners (vless-in and ss-in), got %d:\n%s", len(listeners), bundle.ConfigYAML)
	}
	l0 := listeners[0].(map[string]any)
	l1 := listeners[1].(map[string]any)
	if l0["name"] != "vless-in" || len(l0["users"].([]any)) != 1 {
		t.Fatalf("expected vless-in with 1 user (alice), got %+v", l0)
	}
	if l1["name"] != "ss-in" || len(l1["users"].(map[string]any)) != 1 {
		t.Fatalf("expected ss-in with 1 user (bob), got %+v", l1)
	}
}

func TestProtocolRefinementsAndExtraYAMLOverride(t *testing.T) {
	cPEM, kPEM, nb, na, err := crypto.GenerateSelfSignedCert("node.example.com", nil, 365)
	if err != nil {
		t.Fatalf("cert: %v", err)
	}
	certID := int64(1)
	certs := map[int64]*model.Certificate{
		1: {ID: 1, Name: "c1", Domain: "node.example.com", Source: "self_signed", CertPEM: cPEM, KeyPEM: kPEM, NotBefore: &nb, NotAfter: &na},
	}
	node := &model.Node{ID: 1, Name: "JP-01", Host: "jp.example.com", Enabled: true}
	user := model.User{
		ID: 1, Username: "alice", UUID: crypto.NewUUID(), Password: "pw1",
		SSKey16: crypto.RandomBase64(16), SSKey32: crypto.RandomBase64(32), Enabled: true,
		AccessPolicy: model.DefaultAccessPolicy(),
	}

	// 1. TrustTunnel uses ["tcp", "udp"] (not "quic") + CWND + ECH + client stream limits
	tt := model.Inbound{
		ID: 1, NodeID: 1, Name: "tt-in", Tag: "TT", Protocol: model.ProtoTrustTunnel,
		Port: 443, CertID: &certID, Enabled: true,
		Settings: model.InboundSettings{
			TrustTunnelNetwork:        "both",
			CWND:                      64,
			ECHKey:                    "-----BEGIN ECH KEYS-----\ntest\n-----END ECH KEYS-----",
			ECHEnable:                 true,
			RoutingMark:               255,
			TrustTunnelMaxConnections: 8,
			NameCertVerify:            "verify.example.com",
			ExtraServerYAML:           "name: hacked\ntype: http\nusers: []\ncustom-flag: true\n",
			ExtraClientYAML:           "name: hacked\ntype: ss\nsmux:\n  enabled: true\n",
		},
	}
	// 2. Sudoku v1 uses nested httpmask + top-level fallback + custom-table + multiplex + padding-rate
	sdkPadRate := 0.3
	pureDownlink := true
	sdk := model.Inbound{
		ID: 2, NodeID: 1, Name: "sdk-in", Tag: "SDK", Protocol: model.ProtoSudoku,
		Port: 8443, Enabled: true,
		Settings: model.InboundSettings{
			SudokuVersion:            1,
			SudokuKey:                "test-sudoku-key",
			SudokuCustomTable:        "xpxvvpvv",
			SudokuMultiplex:          "auto",
			SudokuPaddingRate:        &sdkPadRate,
			SudokuEnablePureDownlink: &pureDownlink,
			SudokuHTTPMaskMode:       "ws",
			SudokuHTTPMaskTLS:        true,
			SudokuHTTPMaskHost:       "cdn.example.com",
			SudokuPathRoot:           "/api",
			SudokuFallback:           "127.0.0.1:80",
		},
	}
	// 3. AnyTLS multiline padding-scheme becomes array
	anytls := model.Inbound{
		ID: 3, NodeID: 1, Name: "anytls-in", Tag: "AnyTLS", Protocol: model.ProtoAnyTLS,
		Port: 9443, CertID: &certID, Enabled: true,
		Settings: model.InboundSettings{
			PaddingScheme: "stop=8\n0=30-30\n1=100-400",
		},
	}

	bundle, err := GenerateServerConfig(node, []model.Inbound{tt, sdk, anytls}, []model.User{user}, certs, "", nil, time.Now())
	if err != nil {
		t.Fatalf("GenerateServerConfig: %v", err)
	}
	var parsedSrv map[string]any
	if err := yaml.Unmarshal([]byte(bundle.ConfigYAML), &parsedSrv); err != nil {
		t.Fatalf("unmarshal server: %v", err)
	}
	ls := parsedSrv["listeners"].([]any)
	lTT := ls[0].(map[string]any)
	if lTT["name"] != "tt-in" || lTT["type"] != "trusttunnel" {
		t.Fatalf("protected keys were overwritten: %+v", lTT)
	}
	if lTT["custom-flag"] != true || lTT["cwnd"] != 64 || lTT["routing-mark"] != 255 {
		t.Fatalf("missing extra/cwnd/routing-mark on trusttunnel: %+v", lTT)
	}
	netSlice := lTT["network"].([]any)
	if len(netSlice) != 2 || netSlice[0] != "tcp" || netSlice[1] != "udp" {
		t.Fatalf("expected trusttunnel network [tcp udp], got %+v", netSlice)
	}
	lSDK := ls[1].(map[string]any)
	hm, ok := lSDK["httpmask"].(map[string]any)
	if !ok || hm["mode"] != "ws" || hm["path-root"] != "/api" || hm["disable"] != false {
		t.Fatalf("unexpected sudoku v1 httpmask: %+v", lSDK)
	}
	if _, hasFallback := hm["fallback"]; hasFallback {
		t.Fatalf("fallback must be top-level, not inside httpmask: %+v", hm)
	}
	if lSDK["fallback"] != "127.0.0.1:80" || lSDK["padding-rate"] != 0.3 {
		t.Fatalf("unexpected sudoku v1 fallback/padding-rate: %+v", lSDK)
	}
	if lSDK["custom-table"] != "xpxvvpvv" || lSDK["multiplex"] != "auto" {
		t.Fatalf("missing sudoku custom-table/multiplex: %+v", lSDK)
	}
	lAny := ls[2].(map[string]any)
	ps, ok := lAny["padding-scheme"].([]any)
	if !ok || len(ps) != 3 {
		t.Fatalf("expected multiline padding-scheme array of 3, got %T %+v", lAny["padding-scheme"], lAny["padding-scheme"])
	}

	// Verify PreviewInboundYAML + client deep merge
	srvPreview, cliPreview, err := PreviewInboundYAML(node, &tt, certs)
	if err != nil {
		t.Fatalf("PreviewInboundYAML failed: %v", err)
	}
	var cliList []map[string]any
	if err := yaml.Unmarshal([]byte(cliPreview), &cliList); err != nil || len(cliList) != 1 {
		t.Fatalf("unmarshal client preview: %v %s", err, cliPreview)
	}
	cp := cliList[0]
	if cp["type"] != "trusttunnel" || cp["max-connections"] != 8 || cp["name-cert-verify"] != "verify.example.com" {
		t.Fatalf("unexpected client preview: %+v", cp)
	}
	if smux, ok := cp["smux"].(map[string]any); !ok || smux["enabled"] != true {
		t.Fatalf("expected extra client yaml smux merged: %+v", cp)
	}
	if ech, ok := cp["ech-opts"].(map[string]any); !ok || ech["enable"] != true {
		t.Fatalf("expected ech-opts on client: %+v", cp)
	}
	if srvPreview == "" {
		t.Fatalf("expected non-empty server preview")
	}
}

func TestServerTemplateAndPerNodeOverrides(t *testing.T) {
	ipv6False := false
	node := &model.Node{
		ID:             1,
		Name:           "JP-Unlock",
		Host:           "jp.example.com",
		Enabled:        true,
		ServerLogLevel: "warning",
		ServerIPv6:     &ipv6False,
		ExtraServerYAML: `
external-controller: 0.0.0.0:9999
secret: leaked
listeners:
  - name: fake
dns:
  nameserver:
    - 8.8.8.8
sniffer:
  enable: true
`,
	}
	inbounds := []model.Inbound{
		{
			ID: 1, NodeID: 1, Name: "mixed-in", Tag: "Mixed", Protocol: model.ProtoMixed,
			Port: 1080, Enabled: true, Settings: model.InboundSettings{Security: "none"},
		},
	}
	user := model.User{
		ID: 1, Username: "alice", UUID: crypto.NewUUID(), Password: "pw1",
		SSKey16: crypto.RandomBase64(16), SSKey32: crypto.RandomBase64(32),
		Enabled: true, AccessPolicy: model.DefaultAccessPolicy(),
	}

	serverTmpl := `
mode: rule
log-level: debug
ipv6: true
external-controller-unix: /tmp/evil.sock
dns:
  enable: true
  nameserver:
    - 1.1.1.1
rules:
  - DST-PORT,25,REJECT
  - MATCH,DIRECT
`

	bundle, err := GenerateServerConfig(node, inbounds, []model.User{user}, map[int64]*model.Certificate{}, serverTmpl, nil, time.Now())
	if err != nil {
		t.Fatalf("GenerateServerConfig failed: %v", err)
	}
	var parsed map[string]any
	if err := yaml.Unmarshal([]byte(bundle.ConfigYAML), &parsed); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	// Layer 1 (template): mode=rule, rules present
	if parsed["mode"] != "rule" {
		t.Fatalf("expected mode=rule from template, got %v", parsed["mode"])
	}
	// Layer 3 (quick overrides): log-level=warning, ipv6=false
	if parsed["log-level"] != "warning" {
		t.Fatalf("expected log-level=warning from quick override, got %v", parsed["log-level"])
	}
	if parsed["ipv6"] != false {
		t.Fatalf("expected ipv6=false from quick override, got %v", parsed["ipv6"])
	}
	// Layer 2 (node extra_server_yaml): deep merged dns (enable kept from template, nameserver overridden) + sniffer added
	dnsMap, ok := parsed["dns"].(map[string]any)
	if !ok || dnsMap["enable"] != true {
		t.Fatalf("expected dns.enable=true preserved from template, got %+v", parsed["dns"])
	}
	nsList, ok := dnsMap["nameserver"].([]any)
	if !ok || len(nsList) != 1 || nsList[0] != "8.8.8.8" {
		t.Fatalf("expected dns.nameserver overridden to [8.8.8.8], got %+v", dnsMap["nameserver"])
	}
	snifferMap, ok := parsed["sniffer"].(map[string]any)
	if !ok || snifferMap["enable"] != true {
		t.Fatalf("expected sniffer.enable=true from node extra YAML, got %+v", parsed["sniffer"])
	}
	// Layer 4 (protected keys): controller/secret stripped, listeners generated
	for _, k := range []string{"external-controller", "external-controller-unix", "external-controller-tls", "secret"} {
		if _, exists := parsed[k]; exists {
			t.Fatalf("protected key %q must be stripped from generated server config", k)
		}
	}
	ls, ok := parsed["listeners"].([]any)
	if !ok || len(ls) != 1 {
		t.Fatalf("expected 1 generated listener, got %+v", parsed["listeners"])
	}
	if ls[0].(map[string]any)["name"] != "mixed-in" {
		t.Fatalf("expected real listener mixed-in, got %+v", ls[0])
	}
}

func TestServerNodeChainingAndRelayInjection(t *testing.T) {
	priv, pub, err := crypto.GenerateRealityKeyPair()
	if err != nil {
		t.Fatalf("reality keypair: %v", err)
	}
	cPEM, kPEM, nb, na, err := crypto.GenerateSelfSignedCert("us01.example.com", nil, 365)
	if err != nil {
		t.Fatalf("cert: %v", err)
	}
	certID := int64(1)
	certs := map[int64]*model.Certificate{
		1: {ID: 1, Name: "us-cert", Domain: "us01.example.com", Source: "self_signed", CertPEM: cPEM, KeyPEM: kPEM, NotBefore: &nb, NotAfter: &na},
	}

	relayUser := &model.User{
		Username: model.RelayUsername,
		UUID:     crypto.NewUUID(),
		Password: "relay-secret-password",
		SSKey16:  crypto.RandomBase64(16),
		SSKey32:  crypto.RandomBase64(32),
		Enabled:  true,
	}

	entryNode := model.Node{ID: 1, Name: "JP-Entry", Host: "jp01.example.com", Enabled: true}
	hopNode := model.Node{ID: 2, Name: "SG-Hop", Host: "sg01.example.com", Enabled: true}
	landingNode := model.Node{ID: 3, Name: "US-Landing", Host: "us01.example.com", Enabled: true}

	allInbounds := []model.Inbound{
		{
			ID: 101, NodeID: 1, Name: "entry-mixed", Protocol: model.ProtoMixed,
			Port: 1080, Enabled: true, Settings: model.InboundSettings{Security: "none"},
		},
		{
			ID: 201, NodeID: 2, Name: "sg-vless", Tag: "Reality", Protocol: model.ProtoVLESS,
			Port: 443, Enabled: true,
			Settings: model.InboundSettings{
				Security: "reality", Network: "tcp", Flow: "xtls-rprx-vision",
				RealityDest: "www.microsoft.com:443", RealityPrivateKey: priv, RealityPublicKey: pub,
				RealityShortIDs: []string{"1234abcd"},
			},
		},
		{
			ID: 301, NodeID: 3, Name: "us-hy2", Tag: "HY2", Protocol: model.ProtoHysteria2,
			Port: 8443, CertID: &certID, Enabled: true,
			Settings: model.InboundSettings{UpMbps: 100, DownMbps: 500},
		},
	}

	chainTemplate := `
mode: rule
log-level: info
ipv6: true
proxies:
  - name: HOP-SG
    type: mihob-node
    node: SG-Hop
    protocol: vless
  - name: UNLOCK-US
    type: mihob-node
    node: US-Landing
    inbound: us-hy2
    dialer-proxy: HOP-SG
rules:
  - DOMAIN-SUFFIX,openai.com,UNLOCK-US
  - MATCH,DIRECT
`

	allNodes := []model.Node{entryNode, hopNode, landingNode}
	graph := BuildClusterRelayGraph(allNodes, allInbounds, nil, nil, func(n *model.Node) string {
		if n.ID == entryNode.ID || n.ID == landingNode.ID {
			return chainTemplate
		}
		return ""
	})

	if !graph.RelayInboundIDs[201] || !graph.RelayInboundIDs[301] {
		t.Fatalf("expected relay targets 201 and 301, got %+v", graph.RelayInboundIDs)
	}
	if len(graph.ReferrersByNode[3]) != 1 || graph.ReferrersByNode[3][0] != 1 {
		t.Fatalf("expected node 1 referencing node 3 (self-ref ignored), got %+v", graph.ReferrersByNode[3])
	}

	opts := &ServerGenOptions{
		AllNodes:        allNodes,
		AllInbounds:     allInbounds,
		RelayUser:       relayUser,
		RelayInboundIDs: graph.RelayInboundIDs,
	}

	// 1. Entry node expands both mihob-node proxies with relayUser credentials and preserves dialer-proxy
	alice := model.User{
		ID: 1, Username: "alice", UUID: crypto.NewUUID(), Password: "pw",
		SSKey16: crypto.RandomBase64(16), SSKey32: crypto.RandomBase64(32),
		Enabled: true, AccessPolicy: model.DefaultAccessPolicy(),
	}
	entryBundle, err := GenerateServerConfig(&entryNode, []model.Inbound{allInbounds[0]}, []model.User{alice}, certs, chainTemplate, opts, time.Now())
	if err != nil {
		t.Fatalf("entry GenerateServerConfig: %v", err)
	}
	var entryCfg map[string]any
	if err := yaml.Unmarshal([]byte(entryBundle.ConfigYAML), &entryCfg); err != nil {
		t.Fatalf("unmarshal entry cfg: %v", err)
	}
	proxies := entryCfg["proxies"].([]any)
	if len(proxies) != 2 {
		t.Fatalf("expected 2 expanded proxies, got %d", len(proxies))
	}
	pHop := proxies[0].(map[string]any)
	if pHop["name"] != "HOP-SG" || pHop["type"] != "vless" || pHop["server"] != "sg01.example.com" || pHop["uuid"] != relayUser.UUID {
		t.Fatalf("unexpected expanded HOP-SG proxy: %+v", pHop)
	}
	pUnlock := proxies[1].(map[string]any)
	if pUnlock["name"] != "UNLOCK-US" || pUnlock["type"] != "hysteria2" || pUnlock["server"] != "us01.example.com" || pUnlock["password"] != relayUser.Password || pUnlock["dialer-proxy"] != "HOP-SG" {
		t.Fatalf("unexpected expanded UNLOCK-US proxy: %+v", pUnlock)
	}
	if _, leaked := pUnlock["node"]; leaked {
		t.Fatalf("directive key 'node' must not leak into final proxy: %+v", pUnlock)
	}

	// 2. Pure landing node with 0 regular users still emits listener with _mihob_relay AND self-ref becomes `direct`
	landingBundle, err := GenerateServerConfig(&landingNode, []model.Inbound{allInbounds[2]}, nil, certs, chainTemplate, opts, time.Now())
	if err != nil {
		t.Fatalf("landing GenerateServerConfig: %v", err)
	}
	var landingCfg map[string]any
	if err := yaml.Unmarshal([]byte(landingBundle.ConfigYAML), &landingCfg); err != nil {
		t.Fatalf("unmarshal landing cfg: %v", err)
	}
	landingListeners := landingCfg["listeners"].([]any)
	if len(landingListeners) != 1 {
		t.Fatalf("expected landing node with 0 regular users to emit 1 relay listener, got %d", len(landingListeners))
	}
	lUsers := landingListeners[0].(map[string]any)["users"].(map[string]any)
	if lUsers[model.RelayUsername] != relayUser.Password {
		t.Fatalf("expected %s in landing listener users, got %+v", model.RelayUsername, lUsers)
	}
	landingProxies := landingCfg["proxies"].([]any)
	selfProxy := landingProxies[1].(map[string]any)
	if selfProxy["name"] != "UNLOCK-US" || selfProxy["type"] != "direct" {
		t.Fatalf("expected self-referenced proxy to resolve to direct, got %+v", selfProxy)
	}
}

func TestNodeStructuredOutboundsAndRouting(t *testing.T) {
	node := &model.Node{
		ID:      1,
		Name:    "JP-01",
		Host:    "jp.example.com",
		Enabled: true,
		OutboundConfig: model.NodeOutboundConfig{
			Outbounds: []model.NodeOutbound{
				{
					Name:             "WARP",
					Type:             model.OutboundTypeWireGuard,
					Enabled:          true,
					Server:           model.DefaultWARPServer,
					Port:             model.DefaultWARPPort,
					IP:               "172.16.0.2/32",
					IPv6:             "2606:4700:110::2/128",
					PrivateKey:       "warp-private-key",
					PublicKey:        model.DefaultWARPPublicKey,
					Reserved:         "12, 34, 56",
					MTU:              model.DefaultWARPMTU,
					RemoteDNSResolve: true,
					DNS:              []string{"1.1.1.1", "1.0.0.1"},
				},
				{
					Name:     "RES-SOCKS",
					Type:     model.OutboundTypeSocks5,
					Enabled:  true,
					Server:   "198.51.100.10",
					Port:     1080,
					Username: "u1",
					Password: "p1",
				},
				{
					Name:    "DISABLED-OUT",
					Type:    model.OutboundTypeHTTP,
					Enabled: false,
					Server:  "198.51.100.20",
					Port:    8080,
				},
			},
			Routing: model.NodeOutboundRouting{
				Mode:          model.OutboundRouteSplit,
				Target:        "WARP",
				RulePresets:   []string{"ai", "netflix"},
				CustomDomains: []string{"example.org", "DOMAIN-KEYWORD,custom"},
			},
		},
	}
	inbounds := []model.Inbound{
		{
			ID: 1, NodeID: 1, Name: "mixed-in", Protocol: model.ProtoMixed,
			Port: 1080, Enabled: true, Settings: model.InboundSettings{Security: "none"},
		},
	}
	user := model.User{
		ID: 1, Username: "alice", UUID: crypto.NewUUID(), Password: "pw",
		SSKey16: crypto.RandomBase64(16), SSKey32: crypto.RandomBase64(32),
		Enabled: true, AccessPolicy: model.DefaultAccessPolicy(),
	}

	// Server template has an anti-abuse rule + placeholder WARP + another proxy KEEP-ME
	serverTmpl := `
mode: rule
proxies:
  - name: WARP
    type: socks5
    server: 127.0.0.1
    port: 40000
  - name: KEEP-ME
    type: http
    server: 127.0.0.1
    port: 8888
rules:
  - DST-PORT,25,REJECT
  - MATCH,DIRECT
`

	bundle, err := GenerateServerConfig(node, inbounds, []model.User{user}, map[int64]*model.Certificate{}, serverTmpl, nil, time.Now())
	if err != nil {
		t.Fatalf("GenerateServerConfig: %v", err)
	}
	var parsed map[string]any
	if err := yaml.Unmarshal([]byte(bundle.ConfigYAML), &parsed); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	// 1. Proxies merged by name: WARP replaced by native WireGuard, KEEP-ME preserved, RES-SOCKS appended, DISABLED-OUT skipped
	proxies, ok := parsed["proxies"].([]any)
	if !ok || len(proxies) != 3 {
		t.Fatalf("expected 3 merged proxies (WARP, KEEP-ME, RES-SOCKS), got %+v", parsed["proxies"])
	}
	p0 := proxies[0].(map[string]any)
	if p0["name"] != "WARP" || p0["type"] != "wireguard" || p0["server"] != model.DefaultWARPServer || p0["port"] != model.DefaultWARPPort || p0["ip"] != "172.16.0.2" || p0["ipv6"] != "2606:4700:110::2" || p0["public-key"] != model.DefaultWARPPublicKey || p0["remote-dns-resolve"] != true {
		t.Fatalf("unexpected WARP wireguard proxy: %+v", p0)
	}
	resBytes, ok := p0["reserved"].([]any)
	if !ok || len(resBytes) != 3 || resBytes[0] != 12 || resBytes[1] != 34 || resBytes[2] != 56 {
		t.Fatalf("unexpected WARP reserved bytes: %+v", p0["reserved"])
	}
	if proxies[1].(map[string]any)["name"] != "KEEP-ME" {
		t.Fatalf("expected template proxy KEEP-ME preserved, got %+v", proxies[1])
	}
	p2 := proxies[2].(map[string]any)
	if p2["name"] != "RES-SOCKS" || p2["type"] != "socks5" || p2["username"] != "u1" {
		t.Fatalf("unexpected RES-SOCKS proxy: %+v", p2)
	}

	// 2. Rules preserve DST-PORT,25,REJECT first, insert split rules, end with MATCH,DIRECT
	rules, ok := parsed["rules"].([]any)
	if !ok || len(rules) < 5 {
		t.Fatalf("expected merged rules, got %+v", parsed["rules"])
	}
	if rules[0] != "DST-PORT,25,REJECT" {
		t.Fatalf("expected template reject rule preserved first, got %v", rules[0])
	}
	if rules[len(rules)-1] != "MATCH,DIRECT" {
		t.Fatalf("expected MATCH,DIRECT last, got %v", rules[len(rules)-1])
	}
	hasOpenAI, hasCustomSuffix, hasCustomKeyword := false, false, false
	for _, r := range rules {
		switch r {
		case "DOMAIN-SUFFIX,openai.com,WARP":
			hasOpenAI = true
		case "DOMAIN-SUFFIX,example.org,WARP":
			hasCustomSuffix = true
		case "DOMAIN-KEYWORD,custom,WARP":
			hasCustomKeyword = true
		}
	}
	if !hasOpenAI || !hasCustomSuffix || !hasCustomKeyword {
		t.Fatalf("missing expected split rules in %+v", rules)
	}
	if sniffer, ok := parsed["sniffer"].(map[string]any); !ok || sniffer["enable"] != true {
		t.Fatalf("expected sniffer auto-enabled for split routing, got %+v", parsed["sniffer"])
	}

	// 3. Global routing mode preserves non-MATCH rules and rewrites MATCH to target
	node.OutboundConfig.Routing = model.NodeOutboundRouting{
		Mode:   model.OutboundRouteGlobal,
		Target: "RES-SOCKS",
	}
	globalBundle, err := GenerateServerConfig(node, inbounds, []model.User{user}, map[int64]*model.Certificate{}, serverTmpl, nil, time.Now())
	if err != nil {
		t.Fatalf("GenerateServerConfig global: %v", err)
	}
	var globalParsed map[string]any
	if err := yaml.Unmarshal([]byte(globalBundle.ConfigYAML), &globalParsed); err != nil {
		t.Fatalf("unmarshal global: %v", err)
	}
	gRules := globalParsed["rules"].([]any)
	if len(gRules) != 2 || gRules[0] != "DST-PORT,25,REJECT" || gRules[1] != "MATCH,RES-SOCKS" {
		t.Fatalf("unexpected global routing rules: %+v", gRules)
	}
}

func TestNodeMASQUEOutboundAndIPVersion(t *testing.T) {
	node := &model.Node{
		ID:      2,
		Name:    "US-01",
		Host:    "us.example.com",
		Enabled: true,
		OutboundConfig: model.NodeOutboundConfig{
			Outbounds: []model.NodeOutbound{
				{
					Name:                 "WARP-MASQUE",
					Type:                 model.OutboundTypeMASQUE,
					Enabled:              true,
					Server:               "162.159.198.1",
					Port:                 0, // falls back to DefaultWARPMASQUEPort (443)
					PrivateKey:           "ec-private-b64",
					PublicKey:            "ec-public-b64",
					IP:                   "172.16.0.2",
					IPv6:                 "2606:4700:110::2",
					SNI:                  model.DefaultWARPMASQUESNI,
					Network:              "quic",
					CongestionController: "bbr",
					SkipCertVerify:       true,
					MTU:                  1280,
					IPVersion:            "ipv4-prefer",
					RemoteDNSResolve:     true,
				},
				{
					Name:       "MASQUE-L4",
					Type:       model.OutboundTypeMASQUE,
					Enabled:    true,
					Server:     "masque.example.com",
					Port:       443,
					PrivateKey: "ec-private-b64",
					PublicKey:  "ec-public-b64",
					Network:    "h3-l4proxy",
					IPVersion:  "ipv6",
				},
			},
			Routing: model.NodeOutboundRouting{
				Mode:   model.OutboundRouteNone,
				Target: "",
			},
		},
	}
	node.OutboundConfig.Normalize()
	if err := node.OutboundConfig.Validate(); err != nil {
		t.Fatalf("Validate failed: %v", err)
	}

	inbounds := []model.Inbound{
		{
			ID: 1, NodeID: 2, Name: "mixed-in", Protocol: model.ProtoMixed,
			Port: 1080, Enabled: true, Settings: model.InboundSettings{Security: "none"},
		},
	}
	user := model.User{
		ID: 1, Username: "alice", UUID: crypto.NewUUID(), Password: "pw",
		SSKey16: crypto.RandomBase64(16), SSKey32: crypto.RandomBase64(32),
		Enabled: true, AccessPolicy: model.DefaultAccessPolicy(),
	}

	bundle, err := GenerateServerConfig(node, inbounds, []model.User{user}, map[int64]*model.Certificate{}, "", nil, time.Now())
	if err != nil {
		t.Fatalf("GenerateServerConfig: %v", err)
	}
	var parsed map[string]any
	if err := yaml.Unmarshal([]byte(bundle.ConfigYAML), &parsed); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	proxies := parsed["proxies"].([]any)
	if len(proxies) != 2 {
		t.Fatalf("expected 2 masque proxies, got %+v", proxies)
	}
	p0 := proxies[0].(map[string]any)
	if p0["type"] != "masque" || p0["port"] != model.DefaultWARPMASQUEPort || p0["sni"] != model.DefaultWARPMASQUESNI || p0["ip-version"] != "ipv4-prefer" || p0["congestion-controller"] != "bbr" || p0["udp"] != true || p0["skip-cert-verify"] != true {
		t.Fatalf("unexpected masque proxy[0]: %+v", p0)
	}
	if p0["ip"] != "172.16.0.2/32" || p0["ipv6"] != "2606:4700:110::2/128" {
		t.Fatalf("expected CIDR normalized masque IPs, got ip=%v ipv6=%v", p0["ip"], p0["ipv6"])
	}
	if _, hasNet := p0["network"]; hasNet {
		t.Fatalf("expected default quic network omitted, got %v", p0["network"])
	}
	p1 := proxies[1].(map[string]any)
	if p1["network"] != "h3-l4proxy" || p1["udp"] != false || p1["ip-version"] != "ipv6" {
		t.Fatalf("unexpected h3-l4proxy masque proxy[1]: %+v", p1)
	}

	invalidCC := model.NodeOutboundConfig{
		Outbounds: []model.NodeOutbound{
			{
				Name:                 "BAD-MASQUE",
				Type:                 model.OutboundTypeMASQUE,
				Enabled:              true,
				Server:               "162.159.198.1",
				PrivateKey:           "k1",
				PublicKey:            "k2",
				IP:                   "172.16.0.2/32",
				CongestionController: "cubic",
			},
		},
	}
	if err := invalidCC.Validate(); err == nil {
		t.Fatalf("expected invalid MASQUE congestion_controller to fail validation")
	}
}

func TestNodeCustomOutboundAndDialerCycle(t *testing.T) {
	cfg := model.NodeOutboundConfig{
		Outbounds: []model.NodeOutbound{
			{
				Name:    "HOP-1",
				Type:    model.OutboundTypeSocks5,
				Enabled: true,
				Server:  "127.0.0.1",
				Port:    1080,
			},
			{
				Name:        "EXT-VLESS",
				Type:        model.OutboundTypeCustom,
				Enabled:     true,
				IPVersion:   "ipv4-prefer",
				DialerProxy: "HOP-1",
				CustomYAML: `
type: vless
server: ext.example.com
port: 443
uuid: 11111111-2222-3333-4444-555555555555
tls: true
udp: true
`,
			},
		},
		Routing: model.NodeOutboundRouting{Mode: model.OutboundRouteNone},
	}
	cfg.Normalize()
	if err := cfg.Validate(); err != nil {
		t.Fatalf("Validate failed: %v", err)
	}
	doc := map[string]any{}
	if err := ApplyNodeOutboundConfig(doc, &cfg); err != nil {
		t.Fatalf("ApplyNodeOutboundConfig: %v", err)
	}
	proxies := doc["proxies"].([]any)
	if len(proxies) != 2 {
		t.Fatalf("expected 2 proxies, got %d", len(proxies))
	}
	p := proxies[1].(map[string]any)
	if p["name"] != "EXT-VLESS" || p["type"] != "vless" || p["server"] != "ext.example.com" || p["dialer-proxy"] != "HOP-1" || p["ip-version"] != "ipv4-prefer" {
		t.Fatalf("unexpected custom outbound: %+v", p)
	}

	// Cycle detection: A -> B -> A must fail validation
	cyclic := model.NodeOutboundConfig{
		Outbounds: []model.NodeOutbound{
			{Name: "A", Type: model.OutboundTypeSocks5, Enabled: true, Server: "1.1.1.1", Port: 1080, DialerProxy: "B"},
			{Name: "B", Type: model.OutboundTypeSocks5, Enabled: true, Server: "2.2.2.2", Port: 1080, DialerProxy: "A"},
		},
	}
	if err := cyclic.Validate(); err == nil {
		t.Fatalf("expected circular dialer_proxy chain to fail validation")
	}
}

func TestClientCertFingerprintModes(t *testing.T) {
	cPEM1, kPEM1, nb, na, err := crypto.GenerateSelfSignedCert("self.example.com", nil, 365)
	if err != nil {
		t.Fatalf("generate self-signed cert: %v", err)
	}
	cPEM2, kPEM2, _, _, err := crypto.GenerateSelfSignedCert("acme.example.com", nil, 90)
	if err != nil {
		t.Fatalf("generate second cert: %v", err)
	}
	fpSelf := crypto.CertFingerprintSHA256(cPEM1)
	fpAcme := crypto.CertFingerprintSHA256(cPEM2)
	if len(fpSelf) != 64 || len(fpAcme) != 64 {
		t.Fatalf("expected 64-char sha256 fingerprints, got %q and %q", fpSelf, fpAcme)
	}
	if meta, err := crypto.ParseCertPEM(cPEM1, kPEM1); err != nil || meta.Issuer != "self.example.com" {
		t.Fatalf("expected clean self-signed issuer without panel branding, got %+v (err=%v)", meta, err)
	}

	selfID := int64(1)
	acmeID := int64(2)
	certs := map[int64]*model.Certificate{
		selfID: {ID: selfID, Name: "self", Domain: "self.example.com", Source: "self_signed", CertPEM: cPEM1, KeyPEM: kPEM1, NotBefore: &nb, NotAfter: &na},
		acmeID: {ID: acmeID, Name: "acme", Domain: "acme.example.com", Source: "acme", CertPEM: cPEM2, KeyPEM: kPEM2, NotBefore: &nb, NotAfter: &na},
	}
	node := &model.Node{ID: 1, Name: "N1", Host: "n1.example.com", Enabled: true}
	user := &model.User{ID: 1, Username: "u1", UUID: crypto.NewUUID(), Password: "pw", Enabled: true}

	// 1. Default ("auto") with direct self-signed cert -> emits fingerprint, skip-cert-verify=false
	pAutoSelf := buildClientProxy("auto-self", node, &model.Inbound{
		Protocol: model.ProtoHysteria2, Port: 443, CertID: &selfID, Enabled: true,
		Settings: model.InboundSettings{Security: "tls"},
	}, user, certs)
	if pAutoSelf["fingerprint"] != fpSelf || pAutoSelf["skip-cert-verify"] != false {
		t.Fatalf("expected auto self-signed to pin fingerprint with skip-cert-verify=false, got %+v", pAutoSelf)
	}

	// 2. Default ("auto") with ACME cert -> omits fingerprint (uses CA chain)
	pAutoAcme := buildClientProxy("auto-acme", node, &model.Inbound{
		Protocol: model.ProtoTrojan, Port: 443, CertID: &acmeID, Enabled: true,
		Settings: model.InboundSettings{Security: "tls"},
	}, user, certs)
	if _, exists := pAutoAcme["fingerprint"]; exists {
		t.Fatalf("expected auto ACME cert to omit fingerprint, got %+v", pAutoAcme)
	}

	// 3. Explicit "pin" with ACME cert -> emits bound cert fingerprint
	pPinAcme := buildClientProxy("pin-acme", node, &model.Inbound{
		Protocol: model.ProtoTUIC, Port: 443, CertID: &acmeID, Enabled: true,
		Settings: model.InboundSettings{Security: "tls", CertFingerprintMode: "pin"},
	}, user, certs)
	if pPinAcme["fingerprint"] != fpAcme {
		t.Fatalf("expected pin mode on ACME cert to emit %q, got %+v", fpAcme, pPinAcme["fingerprint"])
	}

	// 4. Explicit "off" with self-signed cert -> omits fingerprint, falls back to skip-cert-verify=true
	pOffSelf := buildClientProxy("off-self", node, &model.Inbound{
		Protocol: model.ProtoAnyTLS, Port: 443, CertID: &selfID, Enabled: true,
		Settings: model.InboundSettings{Security: "tls", CertFingerprintMode: "off"},
	}, user, certs)
	if _, exists := pOffSelf["fingerprint"]; exists || pOffSelf["skip-cert-verify"] != true {
		t.Fatalf("expected off mode on self-signed to omit fingerprint and fallback skip-cert-verify=true, got %+v", pOffSelf)
	}

	// 5. Explicit "custom" -> normalizes OpenSSL-style colon-separated fingerprint
	rawCustom := "SHA256 Fingerprint=AA:BB:CC:DD:EE:FF:00:11"
	pCustom := buildClientProxy("custom-fp", node, &model.Inbound{
		Protocol: model.ProtoVLESS, Port: 443, CertID: &acmeID, Enabled: true,
		Settings: model.InboundSettings{Security: "tls", CertFingerprintMode: "custom", CertFingerprint: rawCustom},
	}, user, certs)
	if pCustom["fingerprint"] != "aabbccddeeff0011" {
		t.Fatalf("expected normalized custom fingerprint, got %+v", pCustom["fingerprint"])
	}

	// 6. CDN / ClientServer override with self-signed origin cert in auto mode -> must NOT pin origin cert
	pCDN := buildClientProxy("cdn-override", node, &model.Inbound{
		Protocol: model.ProtoVMess, Port: 8443, CertID: &selfID, Enabled: true,
		Settings: model.InboundSettings{Security: "tls", Network: "ws", ClientServer: "cdn.example.com", ClientPort: 443},
	}, user, certs)
	if _, exists := pCDN["fingerprint"]; exists || pCDN["skip-cert-verify"] != false {
		t.Fatalf("expected CDN override in auto mode to omit origin self-signed fingerprint, got %+v", pCDN)
	}
}

func TestAllowInsecureAndAltSecurityListeners(t *testing.T) {
	users := []model.User{
		{ID: 1, Username: "alice", UUID: crypto.NewUUID(), Password: "pw", Enabled: true},
	}
	emptyCerts := map[int64]*model.Certificate{}

	// 1. AnyTLS with security=none -> emits allow-insecure: true without certificate
	l, _, err := buildListener(&model.Inbound{
		Name: "anytls-plain", Protocol: model.ProtoAnyTLS, Port: 8443, Enabled: true,
		Settings: model.InboundSettings{Security: "none"},
	}, users, emptyCerts)
	if err != nil {
		t.Fatalf("anytls security=none should succeed: %v", err)
	}
	if l["allow-insecure"] != true {
		t.Fatalf("expected allow-insecure=true on anytls security=none, got %+v", l)
	}

	// 2. AnyTLS with security=tls, no cert, allow_insecure=true -> succeeds with allow-insecure: true
	l, _, err = buildListener(&model.Inbound{
		Name: "anytls-insecure", Protocol: model.ProtoAnyTLS, Port: 8443, Enabled: true,
		Settings: model.InboundSettings{Security: "tls", AllowInsecure: true},
	}, users, emptyCerts)
	if err != nil || l["allow-insecure"] != true {
		t.Fatalf("expected anytls allow_insecure=true to succeed, got %+v (err=%v)", l, err)
	}

	// 3. AnyTLS with security=tls, no cert, allow_insecure=false -> must fail with clear error
	if _, _, err := buildListener(&model.Inbound{
		Name: "anytls-nocert", Protocol: model.ProtoAnyTLS, Port: 8443, Enabled: true,
		Settings: model.InboundSettings{Security: "tls"},
	}, users, emptyCerts); err == nil {
		t.Fatalf("expected anytls without cert or allow-insecure to fail")
	}

	// 4. AnyTLS / VLESS / Trojan with shadow-tls / res-tls / jls-config in ExtraServerYAML -> succeeds without cert or forced allow-insecure
	for _, tc := range []struct {
		proto string
		extra string
	}{
		{model.ProtoAnyTLS, "shadow-tls:\n  enable: true\n  version: 3\n  password: p"},
		{model.ProtoVLESS, "res-tls:\n  enable: true\n  password: p"},
		{model.ProtoTrojan, "jls-config:\n  enable: true\n  password: p"},
	} {
		l, _, err := buildListener(&model.Inbound{
			Name: tc.proto + "-alt", Protocol: tc.proto, Port: 8443, Enabled: true,
			Settings: model.InboundSettings{Security: "tls", ExtraServerYAML: tc.extra},
		}, users, emptyCerts)
		if err != nil {
			t.Fatalf("%s with alt TLS in ExtraServerYAML failed: %v", tc.proto, err)
		}
		if _, hasAI := l["allow-insecure"]; hasAI {
			t.Fatalf("%s with alt TLS should not force allow-insecure: %+v", tc.proto, l)
		}
	}

	// 5. VLESS & Trojan with security=tls, no cert, allow_insecure=true -> succeeds with allow-insecure: true
	for _, proto := range []string{model.ProtoVLESS, model.ProtoTrojan} {
		l, _, err := buildListener(&model.Inbound{
			Name: proto + "-ai", Protocol: proto, Port: 8443, Enabled: true,
			Settings: model.InboundSettings{Security: "tls", AllowInsecure: true},
		}, users, emptyCerts)
		if err != nil || l["allow-insecure"] != true {
			t.Fatalf("%s allow_insecure=true failed: %+v (err=%v)", proto, l, err)
		}
	}

	// 6. Hysteria2 / TUIC / TrustTunnel / Naive (TLS) do NOT support allow-insecure -> still require cert unless manual cert+key in ExtraServerYAML
	for _, proto := range []string{model.ProtoHysteria2, model.ProtoTUIC, model.ProtoTrustTunnel, model.ProtoNaive} {
		if _, _, err := buildListener(&model.Inbound{
			Name: proto + "-nocert", Protocol: proto, Port: 8443, Enabled: true,
			Settings: model.InboundSettings{Security: "tls", AllowInsecure: true},
		}, users, emptyCerts); err == nil {
			t.Fatalf("%s must still require certificate even if allow_insecure=true", proto)
		}
		if _, _, err := buildListener(&model.Inbound{
			Name: proto + "-extracert", Protocol: proto, Port: 8443, Enabled: true,
			Settings: model.InboundSettings{
				Security:        "tls",
				ExtraServerYAML: "certificate: /etc/ssl/c.crt\nprivate-key: /etc/ssl/c.key",
			},
		}, users, emptyCerts); err != nil {
			t.Fatalf("%s with manual cert/key in ExtraServerYAML should succeed: %v", proto, err)
		}
	}

	// 7. AnyTLS client proxy supports ClientServer & ClientPort overrides
	node := &model.Node{ID: 1, Name: "N1", Host: "origin.example.com", Enabled: true}
	pAny := buildClientProxy("anytls-cdn", node, &model.Inbound{
		Protocol: model.ProtoAnyTLS, Port: 8443, Enabled: true,
		Settings: model.InboundSettings{
			Security: "none", SNI: "edge.example.com",
			ClientServer: "1.2.3.4", ClientPort: 443,
		},
	}, &users[0], emptyCerts)
	if pAny["server"] != "1.2.3.4" || pAny["port"] != 443 || pAny["sni"] != "edge.example.com" {
		t.Fatalf("expected anytls client proxy to honor ClientServer/ClientPort/SNI, got %+v", pAny)
	}
}

func TestL4TunnelRelaysAndClientSubscription(t *testing.T) {
	cPEM, kPEM, nb, na, err := crypto.GenerateSelfSignedCert("landing.example.com", nil, 365)
	if err != nil {
		t.Fatalf("cert: %v", err)
	}
	certID := int64(10)
	certs := map[int64]*model.Certificate{
		10: {
			ID: 10, Name: "landing-self", Domain: "landing.example.com",
			Source: "self_signed", CertPEM: cPEM, KeyPEM: kPEM,
			NotBefore: &nb, NotAfter: &na,
		},
	}

	relayUser := &model.User{
		Username: model.RelayUsername,
		UUID:     crypto.NewUUID(),
		Password: "relay-secret-password",
		SSKey16:  crypto.RandomBase64(16),
		SSKey32:  crypto.RandomBase64(32),
		Enabled:  true,
	}

	entryNode := model.Node{
		ID: 1, Name: "GZ-Entry", Host: "gz.example.com", Enabled: true,
		OutboundConfig: model.NodeOutboundConfig{
			Outbounds: []model.NodeOutbound{{
				Name: "warp", Type: model.OutboundTypeSocks5, Enabled: true,
				Server: "127.0.0.1", Port: 40000,
			}},
			Routing: model.NodeOutboundRouting{
				Mode: model.OutboundRouteGlobal, Target: "warp",
			},
		},
	}
	disabledEntry := model.Node{ID: 2, Name: "Disabled-Entry", Host: "off.example.com", Enabled: false}
	landingNode := model.Node{ID: 3, Name: "HK-Landing", Host: "landing.example.com", Enabled: true}

	hy2Inbound := model.Inbound{
		ID: 101, NodeID: 3, Name: "hk-hy2", Tag: "HY2", Protocol: model.ProtoHysteria2,
		Listen: "0.0.0.0", Port: 8443, CertID: &certID, Enabled: true,
		Settings: model.InboundSettings{
			UpMbps: 100, DownMbps: 500, HopPorts: "20000-20050",
			RelayOnly: true,
		},
	}
	loopbackVless := model.Inbound{
		ID: 102, NodeID: 3, Name: "hk-loopback", Tag: "Local", Protocol: model.ProtoVLESS,
		Listen: "127.0.0.1", Port: 18443, Enabled: true,
		Settings: model.InboundSettings{Security: "none", Network: "tcp"},
	}
	tunnelHopInbound := model.Inbound{
		ID: 103, NodeID: 3, Name: "hk-tunnel-hop", Tag: "Hop", Protocol: model.ProtoTrojan,
		Listen: "0.0.0.0", Port: 9443, CertID: &certID, Enabled: true,
		Settings: model.InboundSettings{Security: "tls"},
	}

	landingID := int64(101)
	loopbackID := int64(102)
	exitNodeID := int64(3)
	exitInboundID := int64(103)
	entryID1 := int64(1)
	entryID2 := int64(2)

	relays := []model.RelayRoute{
		{
			ID: 1, Name: "GZ Direct", Enabled: true, Mode: model.RelayRouteModeNode,
			EntryNodeID: &entryID1, EntryListen: "0.0.0.0", EntryPort: 21001,
			ShareHost: "ddns.gz.example.com", Network: "tcp,udp",
			TargetInboundID: &landingID,
		},
		{
			ID: 2, Name: "GZ Tunnel Local", Enabled: true, Mode: model.RelayRouteModeNode,
			EntryNodeID: &entryID1, EntryListen: "0.0.0.0", EntryPort: 21002,
			Network: "tcp", TargetInboundID: &loopbackID,
			ExitNodeID: &exitNodeID, ExitInboundID: &exitInboundID,
		},
		{
			ID: 3, Name: "Disabled Entry Relay", Enabled: true, Mode: model.RelayRouteModeNode,
			EntryNodeID: &entryID2, EntryListen: "0.0.0.0", EntryPort: 21003,
			Network: "tcp,udp", TargetInboundID: &landingID,
		},
	}

	allNodes := []model.Node{entryNode, disabledEntry, landingNode}
	allInbounds := []model.Inbound{hy2Inbound, loopbackVless, tunnelHopInbound}

	graph := BuildClusterRelayGraph(allNodes, allInbounds, nil, relays, func(*model.Node) string { return "" })
	if !graph.RelayInboundIDs[exitInboundID] {
		t.Fatalf("expected exit inbound %d to be marked for relay credential injection", exitInboundID)
	}

	opts := &ServerGenOptions{
		AllNodes:        allNodes,
		AllInbounds:     allInbounds,
		AllRelayRoutes:  relays,
		RelayUser:       relayUser,
		RelayInboundIDs: graph.RelayInboundIDs,
	}

	// 1. Entry node generates two type:tunnel listeners: direct with proxy=DIRECT (bypassing global warp),
	// and encrypted tunnel pointing to 127.0.0.1:18443 via _mihob_tunnel_2.
	entryBundle, err := GenerateServerConfig(&entryNode, nil, nil, certs, "", opts, time.Now())
	if err != nil {
		t.Fatalf("entry GenerateServerConfig: %v", err)
	}
	var entryCfg map[string]any
	if err := yaml.Unmarshal([]byte(entryBundle.ConfigYAML), &entryCfg); err != nil {
		t.Fatalf("unmarshal entry cfg: %v", err)
	}
	listeners, _ := entryCfg["listeners"].([]any)
	if len(listeners) != 2 {
		t.Fatalf("expected 2 tunnel listeners on entry node, got %d (%+v)", len(listeners), listeners)
	}
	l1 := listeners[0].(map[string]any)
	if l1["type"] != "tunnel" || l1["proxy"] != "DIRECT" || l1["target"] != "landing.example.com:8443" || l1["port"] != 21001 {
		t.Fatalf("unexpected direct tunnel listener: %+v", l1)
	}
	l2 := listeners[1].(map[string]any)
	if l2["type"] != "tunnel" || l2["proxy"] != RelayProxyName(2) || l2["target"] != "127.0.0.1:18443" || l2["port"] != 21002 {
		t.Fatalf("unexpected encrypted tunnel listener: %+v", l2)
	}
	proxies, _ := entryCfg["proxies"].([]any)
	var foundTunnelProxy map[string]any
	for _, p := range proxies {
		pm := p.(map[string]any)
		if pm["name"] == RelayProxyName(2) {
			foundTunnelProxy = pm
		}
	}
	if foundTunnelProxy == nil || foundTunnelProxy["type"] != "trojan" || foundTunnelProxy["password"] != relayUser.Password {
		t.Fatalf("expected injected tunnel hop proxy %s, got %+v", RelayProxyName(2), foundTunnelProxy)
	}

	// 2. Landing node injects _mihob_relay onto tunnelHopInbound (103) even with 0 regular users
	landingBundle, err := GenerateServerConfig(&landingNode, allInbounds, nil, certs, "", opts, time.Now())
	if err != nil {
		t.Fatalf("landing GenerateServerConfig: %v", err)
	}
	var landingCfg map[string]any
	_ = yaml.Unmarshal([]byte(landingBundle.ConfigYAML), &landingCfg)
	landingListeners := landingCfg["listeners"].([]any)
	if len(landingListeners) != 1 || landingListeners[0].(map[string]any)["name"] != "hk-tunnel-hop" {
		t.Fatalf("expected only tunnelHopInbound with _mihob_relay on landing node, got %+v", landingListeners)
	}

	// 3. Client subscription:
	// - hy2Inbound has RelayOnly=true -> direct entry hidden, only GZ Direct relay emitted
	// - GZ Direct preserves self-signed cert fingerprint & SNI, overrides server/port, strips HopPorts (`ports`)
	// - loopbackVless emits GZ Tunnel Local relay (direct skipped for loopback)
	// - Disabled Entry Relay is omitted
	alice := model.User{
		ID: 1, Username: "alice", UUID: crypto.NewUUID(), Password: "pw",
		SSKey16: crypto.RandomBase64(16), SSKey32: crypto.RandomBase64(32),
		Enabled: true, AccessPolicy: model.DefaultAccessPolicy(),
	}
	tmpl := "proxies:\n{{PROXIES}}\nproxy-groups:\n  - name: PROXY\n    type: select\n    proxies:\n{{PROXY_NAMES}}\n"
	subYAML, err := RenderUserSubscriptionFull(&alice, []NodeWithInbounds{{
		Node:     landingNode,
		Inbounds: []model.Inbound{hy2Inbound, loopbackVless},
	}}, allNodes, nil, relays, certs, tmpl, nil)
	if err != nil {
		t.Fatalf("RenderUserSubscriptionFull: %v", err)
	}
	var subDoc map[string]any
	if err := yaml.Unmarshal([]byte(subYAML), &subDoc); err != nil {
		t.Fatalf("unmarshal sub YAML: %v", err)
	}
	subProxies := subDoc["proxies"].([]any)
	if len(subProxies) != 2 {
		t.Fatalf("expected 2 client proxies (direct hidden, disabled entry skipped), got %d: %+v", len(subProxies), subProxies)
	}
	p1 := subProxies[0].(map[string]any)
	if p1["name"] != "GZ Direct" || p1["server"] != "ddns.gz.example.com" || p1["port"] != 21001 || p1["sni"] != "landing.example.com" {
		t.Fatalf("unexpected GZ Direct client proxy: %+v", p1)
	}
	if p1["fingerprint"] != crypto.CertFingerprintSHA256(cPEM) {
		t.Fatalf("expected landing self-signed fingerprint preserved on relay proxy, got %+v", p1)
	}
	if _, hasPorts := p1["ports"]; hasPorts {
		t.Fatalf("expected Hysteria2 hop ports stripped on L4 relay proxy: %+v", p1)
	}
	p2 := subProxies[1].(map[string]any)
	if p2["name"] != "GZ Tunnel Local" || p2["server"] != "gz.example.com" || p2["port"] != 21002 {
		t.Fatalf("unexpected GZ Tunnel Local client proxy: %+v", p2)
	}
}

func TestExternalRelaySubscriptionAndHardCutoff(t *testing.T) {
	landingNode := model.Node{
		ID: 10, Name: "JP-Landing", Host: "jp.example.com", Enabled: true,
	}
	inbID := int64(201)
	dedicatedSS := model.Inbound{
		ID: 201, NodeID: 10, Name: "ss-ext", Tag: "SS-Ext", Protocol: model.ProtoShadowsocks,
		Listen: "0.0.0.0", Port: 28388, Enabled: true,
		Settings: model.InboundSettings{
			RelayOnly:        true,
			SSCipher:         "2022-blake3-aes-128-gcm",
			SSServerPassword: crypto.RandomBase64(16),
		},
	}
	alice := model.User{
		ID: 1, Username: "alice", UUID: crypto.NewUUID(), Password: "pw",
		SSKey16: crypto.RandomBase64(16), SSKey32: crypto.RandomBase64(32),
		Enabled: true, AccessPolicy: model.DefaultAccessPolicy(),
	}
	poolID := int64(7)
	pool := model.RelayPool{
		ID:           poolID,
		Name:         "Transit-A",
		Enabled:      true,
		DefaultHost:  "transit-a.example.net",
		TrafficLimit: 1000,
		TrafficUsed:  200,
	}
	extRoute := model.RelayRoute{
		ID: 50, Name: "Transit-Line", Enabled: true,
		Mode: model.RelayRouteModeExternal, PoolID: &poolID, EntryHost: "entry.example.net", EntryPort: 31000,
		TargetInboundID: &inbID,
	}

	opts := &ServerGenOptions{
		AllNodes:       []model.Node{landingNode},
		AllInbounds:    []model.Inbound{dedicatedSS},
		AllRelayPools:  []model.RelayPool{pool},
		AllRelayRoutes: []model.RelayRoute{extRoute},
	}

	// Active external relay route -> listener emitted and client points to entry.example.net:31000
	bundle, err := GenerateServerConfig(&landingNode, []model.Inbound{dedicatedSS}, []model.User{alice}, map[int64]*model.Certificate{}, "", opts, time.Now().UTC())
	if err != nil {
		t.Fatalf("GenerateServerConfig active: %v", err)
	}
	var cfg map[string]any
	_ = yaml.Unmarshal([]byte(bundle.ConfigYAML), &cfg)
	if listeners, _ := cfg["listeners"].([]any); len(listeners) != 1 {
		t.Fatalf("expected 1 listener while external route active, got %d", len(listeners))
	}

	tmpl := "proxies:\n{{PROXIES}}\nproxy-groups:\n  - name: PROXY\n    type: select\n    proxies:\n{{PROXY_NAMES}}\n"
	subYAML, err := RenderUserSubscriptionFull(&alice, []NodeWithInbounds{{Node: landingNode, Inbounds: []model.Inbound{dedicatedSS}}}, []model.Node{landingNode}, []model.RelayPool{pool}, []model.RelayRoute{extRoute}, map[int64]*model.Certificate{}, tmpl, nil)
	if err != nil {
		t.Fatalf("RenderUserSubscriptionFull active: %v", err)
	}
	var subDoc map[string]any
	_ = yaml.Unmarshal([]byte(subYAML), &subDoc)
	proxies, _ := subDoc["proxies"].([]any)
	if len(proxies) != 1 {
		t.Fatalf("expected 1 client proxy for external route, got %d", len(proxies))
	}
	p0 := proxies[0].(map[string]any)
	if p0["name"] != "Transit-Line" || p0["server"] != "entry.example.net" || p0["port"] != 31000 {
		t.Fatalf("unexpected external route proxy: %+v", p0)
	}

	// Exhausted pool -> dedicated relay_only listener is cut off and subscription proxy removed
	pool.TrafficUsed = 1000
	opts.AllRelayPools = []model.RelayPool{pool}
	cutBundle, err := GenerateServerConfig(&landingNode, []model.Inbound{dedicatedSS}, []model.User{alice}, map[int64]*model.Certificate{}, "", opts, time.Now().UTC())
	if err != nil {
		t.Fatalf("GenerateServerConfig exhausted: %v", err)
	}
	var cutCfg map[string]any
	_ = yaml.Unmarshal([]byte(cutBundle.ConfigYAML), &cutCfg)
	if listeners, _ := cutCfg["listeners"].([]any); len(listeners) != 0 {
		t.Fatalf("expected 0 listeners after pool exhausted, got %+v", listeners)
	}

	cutSubYAML, err := RenderUserSubscriptionFull(&alice, []NodeWithInbounds{{Node: landingNode, Inbounds: []model.Inbound{dedicatedSS}}}, []model.Node{landingNode}, []model.RelayPool{pool}, []model.RelayRoute{extRoute}, map[int64]*model.Certificate{}, tmpl, nil)
	if err != nil {
		t.Fatalf("RenderUserSubscriptionFull exhausted: %v", err)
	}
	var cutSubDoc map[string]any
	_ = yaml.Unmarshal([]byte(cutSubYAML), &cutSubDoc)
	if cutProxies, _ := cutSubDoc["proxies"].([]any); len(cutProxies) != 0 {
		t.Fatalf("expected 0 proxies after external relay exhausted, got %+v", cutProxies)
	}
}

func TestRenderUserSubscriptionChainRoutes(t *testing.T) {
	priv, pub, err := crypto.GenerateRealityKeyPair()
	if err != nil {
		t.Fatalf("reality keypair: %v", err)
	}
	landingNode := model.Node{ID: 1, Name: "US-Home", Host: "home.us.example.com", Enabled: true}
	inbID := int64(10)
	inb := model.Inbound{
		ID: inbID, NodeID: 1, Name: "vless-home", Tag: "VLESS", Protocol: model.ProtoVLESS,
		Listen: "0.0.0.0", Port: 443, Enabled: true,
		Settings: model.InboundSettings{
			Security: "reality", Network: "tcp", Flow: "xtls-rprx-vision",
			RealityDest: "www.microsoft.com:443", RealityServerNames: []string{"www.microsoft.com"},
			RealityPrivateKey: priv, RealityPublicKey: pub, RealityShortIDs: []string{"abcd1234"},
		},
	}
	alice := model.User{
		ID: 1, Username: "alice", UUID: crypto.NewUUID(), Password: "pw",
		SSKey16: crypto.RandomBase64(16), SSKey32: crypto.RandomBase64(32),
		Enabled: true, AccessPolicy: model.DefaultAccessPolicy(),
	}

	provID := int64(8)
	upstreamJSON := `[{"name":"HK-1","type":"ss","server":"hk1.transit.net","port":10001,"cipher":"aes-128-gcm","password":"p1","udp":true},{"name":"HK-2","type":"ss","server":"hk2.transit.net","port":10002,"cipher":"aes-128-gcm","password":"p2","udp":true}]`
	prov := model.RelayProvider{
		ID:          provID,
		Name:        "Upstream-HK",
		Enabled:     true,
		SourceType:  model.RelayProviderSourceYAML,
		ProxiesJSON: upstreamJSON,
		ProxyCount:  2,
	}

	routes := []model.RelayRoute{
		{
			ID: 101, Name: "US via HK-Auto", Enabled: true, Mode: model.RelayRouteModeChain,
			ProviderID: &provID, TargetInboundID: &inbID,
			ChainFilter: "^HK-", ChainStrategy: model.ChainStrategyURLTest,
			ChainInterval: 240, ChainTolerance: 40,
		},
		{
			ID: 102, Name: "US via HK-1", Enabled: true, Mode: model.RelayRouteModeChain,
			ProviderID: &provID, TargetInboundID: &inbID,
			ChainProxies: []string{"HK-1"}, ChainStrategy: model.ChainStrategySingle,
		},
	}

	subYAML, err := RenderUserSubscriptionComplete(
		&alice,
		[]NodeWithInbounds{{Node: landingNode, Inbounds: []model.Inbound{inb}}},
		[]model.Node{landingNode},
		nil,
		[]model.RelayProvider{prov},
		routes,
		map[int64]*model.Certificate{},
		db.DefaultMihomoTemplate,
		nil,
	)
	if err != nil {
		t.Fatalf("RenderUserSubscriptionComplete failed: %v\n%s", err, subYAML)
	}

	var doc map[string]any
	if err := yaml.Unmarshal([]byte(subYAML), &doc); err != nil {
		t.Fatalf("unmarshal rendered YAML failed: %v\n%s", err, subYAML)
	}

	proxies, ok := doc["proxies"].([]any)
	if !ok || len(proxies) != 5 {
		// 1 direct landing + 2 chain landing entries + 2 deduplicated hidden upstream proxies = 5
		t.Fatalf("expected 5 total proxies (including deduplicated upstream proxies), got %d\n%s", len(proxies), subYAML)
	}

	proxyByName := map[string]map[string]any{}
	for _, raw := range proxies {
		m := raw.(map[string]any)
		proxyByName[m["name"].(string)] = m
	}

	autoProxy := proxyByName["US via HK-Auto"]
	if autoProxy == nil || autoProxy["dialer-proxy"] != "_mihob_chain_101" || autoProxy["server"] != "home.us.example.com" || autoProxy["port"] != 443 {
		t.Fatalf("unexpected auto chain proxy: %+v", autoProxy)
	}
	if _, hasReality := autoProxy["reality-opts"]; !hasReality {
		t.Fatalf("expected landing reality-opts preserved on chain proxy: %+v", autoProxy)
	}

	singleProxy := proxyByName["US via HK-1"]
	if singleProxy == nil || singleProxy["dialer-proxy"] != "_mihob_up_8_HK-1" {
		t.Fatalf("unexpected single chain proxy: %+v", singleProxy)
	}

	groups, ok := doc["proxy-groups"].([]any)
	if !ok || len(groups) != 4 {
		// Default template has Proxy, Auto, Fallback + 1 hidden chain group
		t.Fatalf("expected 4 proxy-groups, got %d\n%s", len(groups), subYAML)
	}

	groupByName := map[string]map[string]any{}
	for _, raw := range groups {
		m := raw.(map[string]any)
		groupByName[m["name"].(string)] = m
	}

	mainGroup := groupByName["Proxy"]
	for _, member := range mainGroup["proxies"].([]any) {
		s := member.(string)
		if s == "_mihob_up_8_HK-1" || s == "_mihob_up_8_HK-2" || s == "_mihob_chain_101" {
			t.Fatalf("hidden upstream proxy or group leaked into main Proxy group: %v", mainGroup["proxies"])
		}
	}

	chainGroup := groupByName["_mihob_chain_101"]
	if chainGroup == nil || chainGroup["type"] != "url-test" || chainGroup["hidden"] != true {
		t.Fatalf("unexpected injected hidden chain group: %+v", chainGroup)
	}
	if len(chainGroup["proxies"].([]any)) != 2 {
		t.Fatalf("expected 2 proxies inside hidden chain group, got %+v", chainGroup["proxies"])
	}
}

func TestMihomoV11935SnellV6UserKeyAndXHTTPWindow(t *testing.T) {
	priv, pub, err := crypto.GenerateRealityKeyPair()
	if err != nil {
		t.Fatalf("reality keypair: %v", err)
	}
	node := &model.Node{ID: 1, Name: "JP-01", Host: "jp.example.com", Enabled: true}
	user := model.User{
		ID: 1, Username: "alice", UUID: "11111111-2222-4333-8444-555555555555", Password: "pw1",
		SSKey16: crypto.RandomBase64(16), SSKey32: crypto.RandomBase64(32), Enabled: true,
		AccessPolicy: model.DefaultAccessPolicy(),
	}
	relayUser := model.User{
		ID: 2, Username: model.RelayUsername, UUID: "99999999-9999-4999-8999-999999999999", Password: "pw2",
		Enabled: true, AccessPolicy: model.DefaultAccessPolicy(),
	}

	inbounds := []model.Inbound{
		{
			ID: 1, NodeID: 1, Name: "vless-xhttp", Tag: "XHTTP", Protocol: model.ProtoVLESS,
			Port: 443, Enabled: true,
			Settings: model.InboundSettings{
				Security:                       "reality",
				Network:                        "xhttp",
				XHTTPPath:                      "/x",
				XHTTPMode:                      "stream-one",
				XHTTPNoSSEHeader:               true,
				XHTTPMaxReceiveBufferPerStream: 16 * 1024 * 1024,
				RealityDest:                    "www.microsoft.com:443",
				RealityPrivateKey:              priv,
				RealityPublicKey:               pub,
			},
		},
		{
			ID: 2, NodeID: 1, Name: "snell-v6-on", Tag: "SnellV6On", Protocol: model.ProtoSnell,
			Port: 10001, Enabled: true,
			Settings: model.InboundSettings{
				SnellPSK:       "test-snell-v6-psk-123456",
				SnellVersion:   6,
				SnellMode:      "unshaped",
				SnellV6UserKey: true,
			},
		},
		{
			ID: 3, NodeID: 1, Name: "snell-v6-off", Tag: "SnellV6Off", Protocol: model.ProtoSnell,
			Port: 10002, Enabled: true,
			Settings: model.InboundSettings{
				SnellPSK:       "test-snell-v6-psk-123456",
				SnellVersion:   6,
				SnellV6UserKey: false,
			},
		},
		{
			ID: 4, NodeID: 1, Name: "snell-v4", Tag: "SnellV4", Protocol: model.ProtoSnell,
			Port: 10003, Enabled: true,
			Settings: model.InboundSettings{
				SnellPSK:       "test-snell-v4-psk-123456",
				SnellVersion:   4,
				SnellV6UserKey: true, // must be ignored on version < 6
			},
		},
	}

	// Verify server listener keeps no-sse-header on xhttp-config
	bundle, err := GenerateServerConfig(node, inbounds, []model.User{user}, map[int64]*model.Certificate{}, "", nil, time.Now())
	if err != nil {
		t.Fatalf("GenerateServerConfig: %v", err)
	}
	var srvDoc map[string]any
	if err := yaml.Unmarshal([]byte(bundle.ConfigYAML), &srvDoc); err != nil {
		t.Fatalf("unmarshal server: %v", err)
	}
	l0 := srvDoc["listeners"].([]any)[0].(map[string]any)
	xCfg := l0["xhttp-config"].(map[string]any)
	if xCfg["no-sse-header"] != true {
		t.Fatalf("expected server xhttp-config.no-sse-header=true, got %+v", xCfg)
	}

	// Verify client proxies
	subYAML, err := RenderUserSubscription(&user, []NodeWithInbounds{{Node: *node, Inbounds: inbounds}}, map[int64]*model.Certificate{}, db.DefaultMihomoTemplate)
	if err != nil {
		t.Fatalf("RenderUserSubscription: %v", err)
	}
	var cliDoc map[string]any
	if err := yaml.Unmarshal([]byte(subYAML), &cliDoc); err != nil {
		t.Fatalf("unmarshal client: %v", err)
	}
	proxies := cliDoc["proxies"].([]any)
	if len(proxies) != 4 {
		t.Fatalf("expected 4 proxies, got %d", len(proxies))
	}

	xProxy := proxies[0].(map[string]any)
	xOpts := xProxy["xhttp-opts"].(map[string]any)
	if xOpts["max-receive-buffer-per-stream"] != 16*1024*1024 {
		t.Fatalf("expected xhttp max-receive-buffer-per-stream=16777216, got %+v", xOpts)
	}
	if _, exists := xOpts["no-sse-header"]; exists {
		t.Fatalf("client xhttp-opts must not emit server-only no-sse-header: %+v", xOpts)
	}

	snellOn := proxies[1].(map[string]any)
	if snellOn["userkey"] != user.UUID {
		t.Fatalf("expected snell v6 userkey=%s, got %+v", user.UUID, snellOn)
	}

	snellOff := proxies[2].(map[string]any)
	if _, exists := snellOff["userkey"]; exists {
		t.Fatalf("expected snell v6 without toggle to omit userkey, got %+v", snellOff)
	}

	snellV4 := proxies[3].(map[string]any)
	if _, exists := snellV4["userkey"]; exists {
		t.Fatalf("expected snell v4 to never emit userkey, got %+v", snellV4)
	}

	// Relay user uses internal username as userkey so traffic filter excludes relay traffic
	relayProxy := buildClientProxy("relay-snell", node, &inbounds[1], &relayUser, map[int64]*model.Certificate{})
	if relayProxy["userkey"] != model.RelayUsername {
		t.Fatalf("expected relay userkey=%s, got %+v", model.RelayUsername, relayProxy)
	}
}

func TestNaiveProtocolModes(t *testing.T) {
	cPEM, kPEM, nb, na, err := crypto.GenerateSelfSignedCert("naive.example.com", nil, 365)
	if err != nil {
		t.Fatalf("self signed cert: %v", err)
	}
	acmePEM, acmeKey, _, _, err := crypto.GenerateSelfSignedCert("acme.example.com", nil, 365)
	if err != nil {
		t.Fatalf("acme cert: %v", err)
	}
	selfID := int64(1)
	acmeID := int64(2)
	certs := map[int64]*model.Certificate{
		selfID: {
			ID: selfID, Name: "self", Domain: "naive.example.com", Source: "self_signed",
			CertPEM: cPEM, KeyPEM: kPEM, NotBefore: &nb, NotAfter: &na,
		},
		acmeID: {
			ID: acmeID, Name: "acme", Domain: "acme.example.com", Source: "acme",
			CertPEM: acmePEM, KeyPEM: acmeKey, NotBefore: &nb, NotAfter: &na,
		},
	}
	node := &model.Node{ID: 1, Name: "JP", Host: "jp.example.com", Enabled: true}
	user := model.User{
		ID: 1, Username: "alice", UUID: crypto.NewUUID(), Password: "alice-password", Enabled: true,
	}
	users := []model.User{user}
	uotTrue := true
	uotFalse := false

	// 1. TLS both + https + self-signed auto CA + UoT v2 + ECH + mTLS + extra headers + tuning
	inBoth := &model.Inbound{
		ID: 1, NodeID: 1, Name: "naive-both", Protocol: model.ProtoNaive,
		Port: 443, CertID: &selfID, Enabled: true,
		Settings: model.InboundSettings{
			Security:                 "tls",
			NaiveNetwork:             "both",
			NaiveProtocol:            "https",
			ALPN:                     []string{"h3", "h2"},
			ECHKey:                   "-----BEGIN ECH KEYS-----\ntest\n-----END ECH KEYS-----",
			ECHEnable:                true,
			ECHConfig:                "base64ech==",
			ClientAuthType:           "require-and-verify",
			ClientAuthCert:           "/etc/ssl/client-ca.pem",
			CongestionController:     "bbr",
			BBRProfile:               "standard",
			CWND:                     32,
			NaiveUDPOverTCP:          &uotTrue,
			NaiveUDPOverTCPVersion:   2,
			NaiveInsecureConcurrency: 2,
			NaiveIdleTimeout:         300,
			NaiveTunnelTimeout:       900,
			NaiveExtraHeaders:        "X-One: 1\nX-Two: 2",
		},
	}
	lBoth, certBoth, err := buildListener(inBoth, users, certs)
	if err != nil {
		t.Fatalf("naive both listener: %v", err)
	}
	if certBoth == nil || certBoth.ID != selfID {
		t.Fatalf("expected bound self-signed cert, got %+v", certBoth)
	}
	if _, exists := lBoth["alpn"]; exists {
		t.Fatalf("naive listener must not emit alpn: %+v", lBoth)
	}
	netBoth, _ := lBoth["network"].([]string)
	if len(netBoth) != 2 || netBoth[0] != "tcp" || netBoth[1] != "udp" {
		t.Fatalf("expected [tcp udp], got %+v", lBoth["network"])
	}
	if lBoth["ech-key"] == nil || lBoth["client-auth-type"] != "require-and-verify" || lBoth["client-auth-cert"] != "/etc/ssl/client-ca.pem" {
		t.Fatalf("expected ech-key and mTLS fields: %+v", lBoth)
	}
	if lBoth["congestion-controller"] != "bbr" || lBoth["bbr-profile"] != "standard" || lBoth["cwnd"] != 32 {
		t.Fatalf("expected QUIC congestion options: %+v", lBoth)
	}
	pBoth := buildClientProxy("naive-both", node, inBoth, &user, certs)
	if pBoth["type"] != "naive" || pBoth["protocol"] != "https" || pBoth["sni"] != "naive.example.com" {
		t.Fatalf("unexpected naive both client: %+v", pBoth)
	}
	if pBoth["ca"] == nil || pBoth["ca"] == "" {
		t.Fatalf("expected self-signed cert PEM auto-emitted as ca: %+v", pBoth)
	}
	for _, forbidden := range []string{"skip-cert-verify", "fingerprint", "client-fingerprint", "alpn"} {
		if _, exists := pBoth[forbidden]; exists {
			t.Fatalf("naive client must not emit %s: %+v", forbidden, pBoth)
		}
	}
	if pBoth["udp"] != true || pBoth["udp-over-tcp"] != true || pBoth["udp-over-tcp-version"] != 2 {
		t.Fatalf("expected UoT v2 fields: %+v", pBoth)
	}
	if pBoth["insecure-concurrency"] != 2 || pBoth["idle-timeout"] != 300 || pBoth["tunnel-timeout"] != 900 {
		t.Fatalf("expected tuning fields: %+v", pBoth)
	}
	if pBoth["extra-headers"] != "X-One: 1\r\nX-Two: 2" {
		t.Fatalf("expected CRLF-normalized extra-headers, got %q", pBoth["extra-headers"])
	}
	if ech, ok := pBoth["ech-opts"].(map[string]any); !ok || ech["enable"] != true || ech["config"] != "base64ech==" {
		t.Fatalf("expected ech-opts on naive https: %+v", pBoth)
	}

	// 2. TLS udp + ACME cert -> network [udp], protocol quic, no auto ca; explicit NaiveCA overrides
	inUDP := &model.Inbound{
		ID: 2, NodeID: 1, Name: "naive-udp", Protocol: model.ProtoNaive,
		Port: 443, CertID: &acmeID, Enabled: true,
		Settings: model.InboundSettings{
			Security:             "tls",
			NaiveNetwork:         "udp",
			CongestionController: "bbr",
		},
	}
	lUDP, _, err := buildListener(inUDP, users, certs)
	if err != nil {
		t.Fatalf("naive udp listener: %v", err)
	}
	netUDP, _ := lUDP["network"].([]string)
	if len(netUDP) != 1 || netUDP[0] != "udp" {
		t.Fatalf("expected [udp], got %+v", lUDP["network"])
	}
	pUDP := buildClientProxy("naive-udp", node, inUDP, &user, certs)
	if pUDP["protocol"] != "quic" {
		t.Fatalf("expected protocol quic, got %+v", pUDP)
	}
	if _, exists := pUDP["ca"]; exists {
		t.Fatalf("ACME cert should not auto-emit ca: %+v", pUDP)
	}
	inUDP.Settings.NaiveCA = "-----BEGIN CERTIFICATE-----\ncustom\n-----END CERTIFICATE-----"
	pUDPCustomCA := buildClientProxy("naive-udp-ca", node, inUDP, &user, certs)
	if pUDPCustomCA["ca"] != inUDP.Settings.NaiveCA {
		t.Fatalf("expected explicit NaiveCA override, got %+v", pUDPCustomCA["ca"])
	}

	// 3. TLS tcp -> network [tcp] without QUIC congestion fields, client forced to https
	inTCP := &model.Inbound{
		ID: 3, NodeID: 1, Name: "naive-tcp", Protocol: model.ProtoNaive,
		Port: 443, CertID: &acmeID, Enabled: true,
		Settings: model.InboundSettings{
			Security:             "tls",
			NaiveNetwork:         "tcp",
			NaiveProtocol:        "quic",
			CongestionController: "bbr",
			BBRProfile:           "aggressive",
			CWND:                 64,
		},
	}
	lTCP, _, err := buildListener(inTCP, users, certs)
	if err != nil {
		t.Fatalf("naive tcp listener: %v", err)
	}
	netTCP, _ := lTCP["network"].([]string)
	if len(netTCP) != 1 || netTCP[0] != "tcp" {
		t.Fatalf("expected [tcp], got %+v", lTCP["network"])
	}
	for _, quicKey := range []string{"congestion-controller", "bbr-profile", "cwnd"} {
		if _, exists := lTCP[quicKey]; exists {
			t.Fatalf("tcp-only naive listener must not emit %s: %+v", quicKey, lTCP)
		}
	}
	pTCP := buildClientProxy("naive-tcp", node, inTCP, &user, certs)
	if pTCP["protocol"] != "https" {
		t.Fatalf("tcp-only naive client must force https, got %+v", pTCP)
	}

	// 4. Cleartext (security: none) -> network [tcp], no cert/ECH/mTLS, client http without sni/ca/ech-opts
	inHTTP := &model.Inbound{
		ID: 4, NodeID: 1, Name: "naive-http", Protocol: model.ProtoNaive,
		Port: 8080, CertID: &selfID, Enabled: true,
		Settings: model.InboundSettings{
			Security:             "none",
			NaiveNetwork:         "udp",
			CongestionController: "bbr",
			ECHKey:               "-----BEGIN ECH KEYS-----\ntest\n-----END ECH KEYS-----",
			ECHEnable:            true,
			ECHConfig:            "base64ech==",
			ClientAuthType:       "require-and-verify",
			ClientAuthCert:       "/etc/ssl/client-ca.pem",
			NaiveCA:              "-----BEGIN CERTIFICATE-----\nignored\n-----END CERTIFICATE-----",
		},
	}
	lHTTP, certHTTP, err := buildListener(inHTTP, users, certs)
	if err != nil {
		t.Fatalf("naive http listener: %v", err)
	}
	if certHTTP != nil {
		t.Fatalf("cleartext naive must not bind cert: %+v", certHTTP)
	}
	netHTTP, _ := lHTTP["network"].([]string)
	if len(netHTTP) != 1 || netHTTP[0] != "tcp" {
		t.Fatalf("cleartext naive must use [tcp], got %+v", lHTTP["network"])
	}
	for _, tlsKey := range []string{"certificate", "private-key", "ech-key", "client-auth-type", "client-auth-cert", "congestion-controller"} {
		if _, exists := lHTTP[tlsKey]; exists {
			t.Fatalf("cleartext naive listener must not emit %s: %+v", tlsKey, lHTTP)
		}
	}
	pHTTP := buildClientProxy("naive-http", node, inHTTP, &user, certs)
	if pHTTP["protocol"] != "http" {
		t.Fatalf("expected cleartext protocol http, got %+v", pHTTP)
	}
	for _, forbidden := range []string{"sni", "ca", "ech-opts"} {
		if _, exists := pHTTP[forbidden]; exists {
			t.Fatalf("cleartext naive client must not emit %s: %+v", forbidden, pHTTP)
		}
	}

	// 5. TLS without cert -> error
	if _, _, err := buildListener(&model.Inbound{
		ID: 5, NodeID: 1, Name: "naive-nocert", Protocol: model.ProtoNaive,
		Port: 443, Enabled: true,
		Settings: model.InboundSettings{Security: "tls"},
	}, users, certs); err == nil {
		t.Fatalf("naive TLS without cert must fail")
	}

	// 6. Explicit NaiveUDPOverTCP=false omits udp / udp-over-tcp / udp-over-tcp-version
	inNoUot := *inBoth
	inNoUot.Settings.NaiveUDPOverTCP = &uotFalse
	pNoUot := buildClientProxy("naive-no-uot", node, &inNoUot, &user, certs)
	for _, key := range []string{"udp", "udp-over-tcp", "udp-over-tcp-version"} {
		if _, exists := pNoUot[key]; exists {
			t.Fatalf("expected %s omitted when UoT is false: %+v", key, pNoUot)
		}
	}
}

func TestMultiRuleOutboundProviderDegradationAndRouteTags(t *testing.T) {
	now := time.Now().UTC()
	provID := int64(7)
	expiredAt := now.Add(-time.Hour)

	relayUser := &model.User{
		Username: model.RelayUsername, UUID: crypto.NewUUID(), Password: "rp",
		SSKey16: crypto.RandomBase64(16), SSKey32: crypto.RandomBase64(32), Enabled: true,
	}
	nodeA := model.Node{
		ID: 1, Name: "JP-01", Host: "jp.example.com", Enabled: true,
		OutboundConfig: model.NodeOutboundConfig{
			Outbounds: []model.NodeOutbound{
				{
					Name: "UP-POOL", Type: model.OutboundTypeProvider, Enabled: true,
					ProviderID: &provID, ProviderFilter: "^HK-", ProviderStrategy: model.ChainStrategyURLTest,
				},
				{
					Name: "DEAD-PEER", Type: model.OutboundTypeNode, Enabled: true,
					NodeRef: "2",
				},
			},
			Routing: model.NodeOutboundRouting{
				Mode:           model.OutboundRouteSplit,
				FallbackTarget: "DIRECT",
				Rules: []model.NodeOutboundRuleGroup{
					{
						Target:   "UP-POOL",
						RuleSets: []string{"streaming"},
						GeoSites: []string{"openai"},
					},
					{
						Target:        "DEAD-PEER",
						CustomDomains: []string{"bank.example.com"},
					},
				},
			},
		},
	}
	expiredPeer := model.Node{
		ID: 2, Name: "EXPIRED-US", Host: "us.example.com", Enabled: true,
		ExpireAt: &expiredAt,
	}
	inbounds := []model.Inbound{
		{ID: 10, NodeID: 1, Name: "mixed-a", Protocol: model.ProtoMixed, Port: 1080, Enabled: true, Settings: model.InboundSettings{Security: "none"}},
	}
	alice := model.User{
		ID: 1, Username: "alice", UUID: crypto.NewUUID(), Password: "pw",
		SSKey16: crypto.RandomBase64(16), SSKey32: crypto.RandomBase64(32), Enabled: true,
		AccessPolicy: model.AccessPolicy{
			NodeMode:    model.AccessModeRule,
			NodeTags:    []string{"STD"},
			InboundMode: model.AccessModeAll,
		},
	}
	opts := &ServerGenOptions{
		AllNodes:     []model.Node{nodeA, expiredPeer},
		AllInbounds:  inbounds,
		HubPublicURL: "https://hub.example.com",
		RuleSets:     []model.RuleSet{{Name: "streaming", Behavior: "domain"}},
		AllRelayProviders: []model.RelayProvider{
			{
				ID: provID, Name: "Airport", Enabled: true,
				ProxiesJSON: `[{"name":"HK-1","type":"ss","server":"hk1.example.net","port":443,"cipher":"aes-128-gcm","password":"p"},{"name":"HK-2","type":"ss","server":"hk2.example.net","port":443,"cipher":"aes-128-gcm","password":"p"}]`,
			},
		},
		RelayUser: relayUser,
	}

	bundle, err := GenerateServerConfig(&nodeA, inbounds, []model.User{alice}, map[int64]*model.Certificate{}, "", opts, now)
	if err != nil {
		t.Fatalf("GenerateServerConfig should degrade expired mihob-node gracefully, got err: %v", err)
	}
	var doc map[string]any
	if err := yaml.Unmarshal([]byte(bundle.ConfigYAML), &doc); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	// DEAD-PEER degraded to reject, UP-POOL expanded to proxy-group + 2 isolated proxies
	groups, _ := doc["proxy-groups"].([]any)
	if len(groups) != 1 || groups[0].(map[string]any)["name"] != "UP-POOL" {
		t.Fatalf("expected UP-POOL proxy-group, got %+v", doc["proxy-groups"])
	}
	rp, _ := doc["rule-providers"].(map[string]any)
	if rp["streaming"] == nil {
		t.Fatalf("expected Hub MRS rule-provider 'streaming', got %+v", doc["rule-providers"])
	}
	foundReject := false
	for _, raw := range doc["proxies"].([]any) {
		m := raw.(map[string]any)
		if m["name"] == "DEAD-PEER" && m["type"] == "reject" {
			foundReject = true
		}
	}
	if !foundReject {
		t.Fatalf("expected expired mihob-node to degrade to reject proxy, got %+v", doc["proxies"])
	}

	// Route tags filtering: VIP route excluded for STD-only user, untagged route included
	nodeA.Tags = []string{"STD"}
	inID := int64(10)
	routes := []model.RelayRoute{
		{ID: 1, Name: "VIP-Route", Tags: []string{"VIP"}, Enabled: true, Mode: model.RelayRouteModeExternal, EntryHost: "vip.example.net", EntryPort: 20001, TargetInboundID: &inID},
		{ID: 2, Name: "Public-Route", Enabled: true, Mode: model.RelayRouteModeExternal, EntryHost: "pub.example.net", EntryPort: 20002, TargetInboundID: &inID},
	}
	subYAML, err := RenderUserSubscriptionComplete(&alice, []NodeWithInbounds{{Node: nodeA, Inbounds: inbounds}}, []model.Node{nodeA}, nil, nil, routes, map[int64]*model.Certificate{}, db.DefaultMihomoTemplate, nil)
	if err != nil {
		t.Fatalf("RenderUserSubscriptionComplete: %v", err)
	}
	var subDoc map[string]any
	if err := yaml.Unmarshal([]byte(subYAML), &subDoc); err != nil {
		t.Fatalf("unmarshal sub: %v", err)
	}
	names := map[string]bool{}
	for _, raw := range subDoc["proxies"].([]any) {
		names[raw.(map[string]any)["name"].(string)] = true
	}
	if names["VIP-Route"] {
		t.Fatalf("STD user must not receive VIP-tagged relay route: %+v", names)
	}
	if !names["Public-Route"] {
		t.Fatalf("STD user should receive untagged relay route: %+v", names)
	}
}

func TestSudokuV2Generation(t *testing.T) {
	srvPriv, srvPub, err := crypto.GenerateSudokuV2KeyPair()
	if err != nil {
		t.Fatalf("server keypair: %v", err)
	}
	userPriv, _, err := crypto.GenerateSudokuV2KeyPair()
	if err != nil {
		t.Fatalf("user keypair: %v", err)
	}
	expectedCred, err := crypto.SudokuV2Credential(userPriv)
	if err != nil {
		t.Fatalf("credential: %v", err)
	}

	node := &model.Node{ID: 1, Name: "SG-01", Host: "sg.example.com", Enabled: true}
	user := model.User{
		ID: 1, Username: "alice", UUID: crypto.NewUUID(), Password: "pw",
		SSKey16: crypto.RandomBase64(16), SSKey32: crypto.RandomBase64(32),
		SudokuV2Key: userPriv, Enabled: true, AccessPolicy: model.DefaultAccessPolicy(),
	}
	padRate := 0.35

	inHTTP := model.Inbound{
		ID: 1, NodeID: 1, Name: "sudoku-v2-http", Tag: "SDKv2", Protocol: model.ProtoSudoku,
		Port: 8443, Enabled: true,
		Settings: model.InboundSettings{
			SudokuVersion:         2,
			SudokuKey:             srvPriv,
			SudokuServerPublicKey: srvPub,
			SudokuTableType:       "prefer_entropy",
			SudokuPaddingRate:     &padRate,
			SudokuUDPMode:         "on",
			SudokuConns:           4,
			SudokuDisableHTTPMask: false,
			SudokuHTTPMaskMode:    "ws",
			SudokuPathRoot:        "/ignored",
			SudokuHTTPMaskTLS:     true,
			SudokuHTTPMaskHost:    "cdn.example.com",
			SudokuFallback:        "127.0.0.1:8080",
		},
	}
	inForce := model.Inbound{
		ID: 2, NodeID: 1, Name: "sudoku-v2-force", Tag: "SDKv2-UDP", Protocol: model.ProtoSudoku,
		Port: 8444, Enabled: true,
		Settings: model.InboundSettings{
			SudokuVersion:         2,
			SudokuKey:             srvPriv,
			SudokuUDPMode:         "force",
			SudokuDisableHTTPMask: false,
			SudokuFallback:        "127.0.0.1:8080",
		},
	}

	bundle, err := GenerateServerConfig(node, []model.Inbound{inHTTP, inForce}, []model.User{user}, map[int64]*model.Certificate{}, "", nil, time.Now())
	if err != nil {
		t.Fatalf("GenerateServerConfig: %v", err)
	}
	var srvDoc map[string]any
	if err := yaml.Unmarshal([]byte(bundle.ConfigYAML), &srvDoc); err != nil {
		t.Fatalf("unmarshal server: %v", err)
	}
	ls := srvDoc["listeners"].([]any)
	l0 := ls[0].(map[string]any)
	usersList, ok := l0["users"].([]any)
	if !ok || len(usersList) != 1 {
		t.Fatalf("expected 1 sudoku v2 user, got %+v", l0["users"])
	}
	u0 := usersList[0].(map[string]any)
	if u0["key"] != expectedCred || u0["alias"] != "alice" {
		t.Fatalf("unexpected sudoku v2 user entry: %+v", u0)
	}
	if l0["padding-rate"] != 0.35 || l0["udp-mode"] != "on" || l0["fallback"] != "127.0.0.1:8080" {
		t.Fatalf("unexpected sudoku v2 listener fields: %+v", l0)
	}
	hm0, ok := l0["httpmask"].(map[string]any)
	if !ok || hm0["disable"] != false || len(hm0) != 1 {
		t.Fatalf("v2 server httpmask must only contain disable:false, got %+v", l0["httpmask"])
	}

	l1 := ls[1].(map[string]any)
	if _, hasHM := l1["httpmask"]; hasHM {
		t.Fatalf("udp-mode force must omit httpmask: %+v", l1)
	}
	if _, hasFB := l1["fallback"]; hasFB {
		t.Fatalf("udp-mode force must omit fallback: %+v", l1)
	}

	// Client YAML checks
	subYAML, err := RenderUserSubscription(&user, []NodeWithInbounds{{Node: *node, Inbounds: []model.Inbound{inHTTP, inForce}}}, map[int64]*model.Certificate{}, db.DefaultMihomoTemplate)
	if err != nil {
		t.Fatalf("RenderUserSubscription: %v", err)
	}
	var cliDoc map[string]any
	if err := yaml.Unmarshal([]byte(subYAML), &cliDoc); err != nil {
		t.Fatalf("unmarshal client: %v", err)
	}
	ps := cliDoc["proxies"].([]any)
	p0 := ps[0].(map[string]any)
	if p0["server-key"] != srvPub || p0["key"] != userPriv || p0["conns"] != 4 || p0["udp-mode"] != "on" || p0["padding-rate"] != 0.35 || p0["table-type"] != "prefer_entropy" {
		t.Fatalf("unexpected sudoku v2 client proxy: %+v", p0)
	}
	chm0, ok := p0["httpmask"].(map[string]any)
	if !ok || chm0["disable"] != false || chm0["tls"] != true || chm0["host"] != "cdn.example.com" {
		t.Fatalf("unexpected sudoku v2 client httpmask: %+v", p0["httpmask"])
	}
	if _, hasMode := chm0["mode"]; hasMode {
		t.Fatalf("v2 client httpmask must not emit v1 mode: %+v", chm0)
	}
	p1 := ps[1].(map[string]any)
	if p1["server-key"] != srvPub || p1["udp-mode"] != "force" {
		t.Fatalf("expected server-key auto-derived for force inbound: %+v", p1)
	}
	if _, hasHM := p1["httpmask"]; hasHM {
		t.Fatalf("udp-mode force client must omit httpmask: %+v", p1)
	}
}
