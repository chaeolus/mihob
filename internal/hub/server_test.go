package hub

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/mihob/mihob/internal/db"
	"github.com/mihob/mihob/internal/model"
	"github.com/mihob/mihob/internal/protocol"
)

func TestHubEndToEndAPIAndSubscription(t *testing.T) {
	tmpDir := t.TempDir()
	store, err := db.Open(filepath.Join(tmpDir, "test.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer store.Close()

	if _, _, err := store.EnsureAdmin("admin", "secret123"); err != nil {
		t.Fatalf("ensure admin: %v", err)
	}

	mockWebFS := fstest.MapFS{
		"index.html": &fstest.MapFile{Data: []byte("<!doctype html><html><body>mihob-spa</body></html>")},
	}

	srv, err := NewServer(Config{
		Store:   store,
		DataDir: tmpDir,
		WebFS:   mockWebFS,
		Version: "test",
	})
	if err != nil {
		t.Fatalf("new server: %v", err)
	}

	ts := httptest.NewServer(srv.Router())
	defer ts.Close()

	doJSON := func(method, path, token string, body any) (*http.Response, []byte) {
		var r io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			r = bytes.NewReader(b)
		}
		req, _ := http.NewRequest(method, ts.URL+path, r)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s failed: %v", method, path, err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		return resp, raw
	}

	// 1. Login
	resp, raw := doJSON(http.MethodPost, "/api/auth/login", "", map[string]string{
		"username": "admin",
		"password": "secret123",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("login failed: %d %s", resp.StatusCode, string(raw))
	}
	var loginRes struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(raw, &loginRes)
	tok := loginRes.Token
	if tok == "" {
		t.Fatalf("expected non-empty jwt token")
	}

	// 2. Create self-signed cert
	resp, raw = doJSON(http.MethodPost, "/api/certificates", tok, map[string]any{
		"name":   "JP TLS Cert",
		"source": "self_signed",
		"domain": "jp.example.com",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create cert failed: %d %s", resp.StatusCode, string(raw))
	}
	var cert model.Certificate
	_ = json.Unmarshal(raw, &cert)

	// 3. Create node with tags
	resp, raw = doJSON(http.MethodPost, "/api/nodes", tok, map[string]any{
		"name":               "Japan-01",
		"host":               "jp.example.com",
		"tags":               []string{"IEPL", "VIP"},
		"traffic_limit":      100 * 1024 * 1024 * 1024,
		"traffic_multiplier": 1.0,
		"reset_day":          1,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create node failed: %d %s", resp.StatusCode, string(raw))
	}
	var node model.Node
	_ = json.Unmarshal(raw, &node)
	if len(node.Tags) != 2 {
		t.Fatalf("expected 2 node tags, got %v", node.Tags)
	}

	// 4. Add VLESS Reality + Hysteria2 + Shadowsocks 2022 inbounds with tags
	inbounds := []map[string]any{
		{
			"name":     "vless-443",
			"tag":      "Reality",
			"tags":     []string{"direct", "fast"},
			"protocol": "vless",
			"port":     443,
			"settings": map[string]any{
				"security":     "reality",
				"network":      "tcp",
				"flow":         "xtls-rprx-vision",
				"reality_dest": "www.microsoft.com:443",
			},
		},
		{
			"name":     "hy2-8443",
			"tag":      "HY2",
			"tags":     []string{"udp", "fast"},
			"protocol": "hysteria2",
			"port":     8443,
			"cert_id":  cert.ID,
			"settings": map[string]any{
				"up_mbps":   100,
				"down_mbps": 500,
			},
		},
		{
			"name":     "ss-9443",
			"tag":      "SS2022",
			"tags":     []string{"legacy"},
			"protocol": "shadowsocks",
			"port":     9443,
			"settings": map[string]any{
				"ss_cipher": "2022-blake3-aes-128-gcm",
				"udp":       true,
			},
		},
	}
	for _, inb := range inbounds {
		r, b := doJSON(http.MethodPost, fmt.Sprintf("/api/nodes/%d/inbounds", node.ID), tok, inb)
		if r.StatusCode != http.StatusCreated {
			t.Fatalf("create inbound failed: %d %s", r.StatusCode, string(b))
		}
	}

	// 4b. Verify list all inbounds endpoint
	resp, raw = doJSON(http.MethodGet, "/api/inbounds", tok, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list all inbounds failed: %d %s", resp.StatusCode, string(raw))
	}
	var allIns []model.Inbound
	_ = json.Unmarshal(raw, &allIns)
	if len(allIns) != 3 {
		t.Fatalf("expected 3 inbounds, got %d", len(allIns))
	}

	// 5. Verify install commands endpoint
	resp, raw = doJSON(http.MethodGet, fmt.Sprintf("/api/nodes/%d/install", node.ID), tok, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), "docker_compose") {
		t.Fatalf("install commands failed: %d %s", resp.StatusCode, string(raw))
	}

	// 6. Create user authorized via tag + regex + protocol rule (matches VLESS + HY2 only)
	resp, raw = doJSON(http.MethodPost, "/api/users", tok, map[string]any{
		"username":      "alice",
		"traffic_limit": 50 * 1024 * 1024 * 1024,
		"access_policy": map[string]any{
			"node_mode":         "rule",
			"node_match":        "all",
			"node_tags":         []string{"VIP"},
			"node_name_regex":   "^Japan-\\d+$",
			"inbound_mode":      "rule",
			"inbound_match":     "all",
			"inbound_protocols": []string{"vless", "hysteria2"},
			"inbound_tags":      []string{"fast"},
		},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create user failed: %d %s", resp.StatusCode, string(raw))
	}
	var user model.User
	_ = json.Unmarshal(raw, &user)
	if len(user.NodeIDs) != 1 || user.InboundCount != 2 {
		t.Fatalf("expected 1 matched node & 2 inbounds, got nodes=%v inbounds=%d", user.NodeIDs, user.InboundCount)
	}

	// 7. Fetch public Mihomo subscription as client (YAML) - should only contain 2 matched proxies
	subResp, err := http.Get(ts.URL + "/sub/" + user.SubToken)
	if err != nil {
		t.Fatalf("get sub failed: %v", err)
	}
	defer subResp.Body.Close()
	subRaw, _ := io.ReadAll(subResp.Body)
	if subResp.StatusCode != http.StatusOK {
		t.Fatalf("sub status %d: %s", subResp.StatusCode, string(subRaw))
	}
	if !strings.Contains(subResp.Header.Get("Subscription-Userinfo"), "total=") {
		t.Fatalf("missing Subscription-Userinfo header: %q", subResp.Header.Get("Subscription-Userinfo"))
	}

	var parsed map[string]any
	if err := yaml.Unmarshal(subRaw, &parsed); err != nil {
		t.Fatalf("invalid subscription YAML: %v\n%s", err, string(subRaw))
	}
	proxies, ok := parsed["proxies"].([]any)
	if !ok || len(proxies) != 2 {
		t.Fatalf("expected 2 proxies in subscription, got %d\n%s", len(proxies), string(subRaw))
	}

	// 8. Browser visit to /sub/{token} should return SPA HTML (subscription info page)
	browserReq, _ := http.NewRequest(http.MethodGet, ts.URL+"/sub/"+user.SubToken, nil)
	browserReq.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) Chrome/130.0.0.0")
	browserReq.Header.Set("Accept", "text/html,application/xhtml+xml")
	browserResp, err := http.DefaultClient.Do(browserReq)
	if err != nil {
		t.Fatalf("browser get sub failed: %v", err)
	}
	browserRaw, _ := io.ReadAll(browserResp.Body)
	_ = browserResp.Body.Close()
	if !strings.Contains(browserResp.Header.Get("Content-Type"), "text/html") || !strings.Contains(string(browserRaw), "mihob-spa") {
		t.Fatalf("expected SPA HTML for browser visit, got ct=%q body=%q", browserResp.Header.Get("Content-Type"), string(browserRaw))
	}

	// 9. Update custom sub_path & verify custom path + public sub info API
	resp, raw = doJSON(http.MethodPut, "/api/settings", tok, map[string]any{
		"agent_image": "ghcr.io/tom2almighty/mihob-agent:latest",
		"sub_path":    "/custom/s/",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("update settings failed: %d %s", resp.StatusCode, string(raw))
	}
	var updatedSt model.SystemSettings
	_ = json.Unmarshal(raw, &updatedSt)
	if updatedSt.SubPath != "custom/s" {
		t.Fatalf("expected normalized sub_path custom/s, got %q", updatedSt.SubPath)
	}

	// Public sub info endpoint on new custom path
	resp, raw = doJSON(http.MethodGet, "/api/public/sub?path=/custom/s/"+user.SubToken, "", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("public sub info failed: %d %s", resp.StatusCode, string(raw))
	}
	var pubInfo model.PublicSubInfo
	if err := json.Unmarshal(raw, &pubInfo); err != nil {
		t.Fatalf("decode public sub info: %v", err)
	}
	if pubInfo.Username != "alice" || len(pubInfo.Nodes) != 1 || len(pubInfo.Nodes[0].Protocols) != 2 || pubInfo.YAML == "" {
		t.Fatalf("unexpected public sub info: %+v", pubInfo)
	}

	// Client YAML download on new custom path
	customResp, err := http.Get(ts.URL + "/custom/s/" + user.SubToken + "?download=1")
	if err != nil {
		t.Fatalf("custom path download failed: %v", err)
	}
	customRaw, _ := io.ReadAll(customResp.Body)
	_ = customResp.Body.Close()
	if customResp.StatusCode != http.StatusOK || !strings.Contains(string(customRaw), "proxies:") {
		t.Fatalf("expected YAML on custom path, got %d %s", customResp.StatusCode, string(customRaw))
	}

	// Reserved path should be rejected
	resp, _ = doJSON(http.MethodPut, "/api/settings", tok, map[string]any{
		"agent_image": "ghcr.io/tom2almighty/mihob-agent:latest",
		"sub_path":    "api/sub",
	})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for reserved sub_path, got %d", resp.StatusCode)
	}

	// 10. Check dashboard endpoint with hourly traffic stats across ranges
	_ = store.RecordTrafficHourly(node.ID, 1024, 4096)
	_ = store.RecordUserTrafficHourly(user.ID, 1024, 4096)
	_ = store.RecordProtocolTrafficHourly(model.ProtoVLESS, 1024, 4096)
	for _, rng := range []string{"24h", "7d", "30d", "all"} {
		resp, raw = doJSON(http.MethodGet, "/api/dashboard?range="+rng, tok, nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("dashboard (%s) failed: %d %s", rng, resp.StatusCode, string(raw))
		}
		if !strings.Contains(string(raw), `"traffic_series"`) || !strings.Contains(string(raw), `"node_traffic"`) || !strings.Contains(string(raw), `"user_traffic"`) || !strings.Contains(string(raw), `"protocol_traffic"`) {
			t.Fatalf("dashboard (%s) missing new traffic fields: %s", rng, string(raw))
		}
	}
	todayStr := time.Now().UTC().Format("2006-01-02")
	resp, raw = doJSON(http.MethodGet, "/api/dashboard?range=custom&start="+todayStr+"&end="+todayStr, tok, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("dashboard custom range failed: %d %s", resp.StatusCode, string(raw))
	}
	if !strings.Contains(string(raw), `"granularity":"hour"`) {
		t.Fatalf("expected hourly granularity for 1-day custom range: %s", string(raw))
	}

	_ = store.RecordUserNodeTrafficHourly(user.ID, node.ID, 256, 512)
	resp, raw = doJSON(http.MethodGet, "/api/dashboard/traffic-breakdown?range=24h", tok, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("dashboard breakdown failed: %d %s", resp.StatusCode, string(raw))
	}
	if !strings.Contains(string(raw), `"user_nodes"`) || !strings.Contains(string(raw), `"summary"`) || !strings.Contains(string(raw), `"records"`) {
		t.Fatalf("dashboard breakdown missing expected fields: %s", string(raw))
	}

	// 11. Check theme settings persistence, public theme endpoint, CSS sanitization, and SSRF protection
	resp, raw = doJSON(http.MethodGet, "/api/public/theme", "", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"default"`) {
		t.Fatalf("public theme default failed: %d %s", resp.StatusCode, string(raw))
	}

	resp, raw = doJSON(http.MethodPut, "/api/themes", tok, map[string]any{
		"active_theme_id": "my-custom",
		"custom_themes": []map[string]any{
			{
				"id":   "my-custom",
				"name": "My Custom",
				"light": map[string]string{
					"primary":    "oklch(0.62 0.14 40)",
					"background": "oklch(0.98 0.01 95)",
					"evil-var":   "url(https://evil.test/x)",
					"accent":     "red; } body { display: none; }",
				},
				"dark": map[string]string{
					"primary": "oklch(0.67 0.13 38)",
				},
			},
		},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("update themes failed: %d %s", resp.StatusCode, string(raw))
	}
	var savedThemes model.ThemeConfig
	if err := json.Unmarshal(raw, &savedThemes); err != nil {
		t.Fatalf("decode saved themes: %v", err)
	}
	if savedThemes.ActiveThemeID != "my-custom" || len(savedThemes.CustomThemes) != 1 {
		t.Fatalf("unexpected saved themes: %+v", savedThemes)
	}
	if _, ok := savedThemes.CustomThemes[0].Light["evil-var"]; ok {
		t.Fatalf("disallowed var key should be stripped")
	}
	if _, ok := savedThemes.CustomThemes[0].Light["accent"]; ok {
		t.Fatalf("unsafe css value should be stripped")
	}

	resp, raw = doJSON(http.MethodGet, "/api/public/theme", "", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"my-custom"`) || !strings.Contains(string(raw), `oklch(0.62 0.14 40)`) {
		t.Fatalf("public custom theme failed: %d %s", resp.StatusCode, string(raw))
	}

	// SSRF protection on theme URL fetch
	resp, _ = doJSON(http.MethodPost, "/api/themes/fetch", tok, map[string]string{
		"url": "http://127.0.0.1:8080/secret.json",
	})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for loopback theme fetch, got %d", resp.StatusCode)
	}

	// 12. Verify server config templates CRUD, node assignment, and live server config preview
	resp, raw = doJSON(http.MethodGet, "/api/templates?kind=server", tok, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list server templates failed: %d %s", resp.StatusCode, string(raw))
	}
	var srvTemplates []model.Template
	if err := json.Unmarshal(raw, &srvTemplates); err != nil || len(srvTemplates) != 1 || !srvTemplates[0].IsDefault {
		t.Fatalf("expected 1 default server template seeded, got %+v (err=%v)", srvTemplates, err)
	}

	// Create custom server template
	resp, raw = doJSON(http.MethodPost, "/api/templates", tok, map[string]any{
		"kind":        "server",
		"name":        "Anti-Abuse Server",
		"description": "Block SMTP",
		"content":     "mode: rule\nlog-level: info\nipv6: true\nrules:\n  - DST-PORT,25,REJECT\n  - MATCH,DIRECT\n",
		"is_default":  false,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create server template failed: %d %s", resp.StatusCode, string(raw))
	}
	var customSrvTmpl model.Template
	_ = json.Unmarshal(raw, &customSrvTmpl)
	if customSrvTmpl.Kind != model.TemplateKindServer {
		t.Fatalf("expected server kind, got %q", customSrvTmpl.Kind)
	}

	// Reject invalid server YAML
	resp, _ = doJSON(http.MethodPost, "/api/templates", tok, map[string]any{
		"kind":    "server",
		"name":    "Bad YAML",
		"content": "- just-a-list",
	})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for non-mapping server template, got %d", resp.StatusCode)
	}

	// Assign server template + quick overrides + extra YAML to node
	ipv6Off := false
	resp, raw = doJSON(http.MethodPut, fmt.Sprintf("/api/nodes/%d", node.ID), tok, map[string]any{
		"name":               node.Name,
		"host":               node.Host,
		"tags":               node.Tags,
		"enabled":            true,
		"traffic_limit":      node.TrafficLimit,
		"traffic_multiplier": 1.0,
		"reset_day":          1,
		"server_template_id": customSrvTmpl.ID,
		"server_log_level":   "warning",
		"server_ipv6":        ipv6Off,
		"extra_server_yaml":  "sniffer:\n  enable: true\n",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("update node server config failed: %d %s", resp.StatusCode, string(raw))
	}
	var updatedNode model.Node
	_ = json.Unmarshal(raw, &updatedNode)
	if updatedNode.ServerTemplateID == nil || *updatedNode.ServerTemplateID != customSrvTmpl.ID || updatedNode.ServerLogLevel != "warning" || updatedNode.ServerIPv6 == nil || *updatedNode.ServerIPv6 {
		t.Fatalf("unexpected updated node server config: %+v", updatedNode)
	}

	// Preview merged server config for this node
	resp, raw = doJSON(http.MethodPost, "/api/templates/preview-server", tok, map[string]any{
		"node_id": node.ID,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("preview server config failed: %d %s", resp.StatusCode, string(raw))
	}
	var previewRes struct {
		YAML string `json:"yaml"`
	}
	_ = json.Unmarshal(raw, &previewRes)
	var previewParsed map[string]any
	if err := yaml.Unmarshal([]byte(previewRes.YAML), &previewParsed); err != nil {
		t.Fatalf("invalid preview server yaml: %v\n%s", err, previewRes.YAML)
	}
	if previewParsed["mode"] != "rule" || previewParsed["log-level"] != "warning" || previewParsed["ipv6"] != false {
		t.Fatalf("unexpected preview server config: %+v", previewParsed)
	}
	if ls, ok := previewParsed["listeners"].([]any); !ok || len(ls) != 2 {
		t.Fatalf("expected 2 active listeners in preview, got %+v", previewParsed["listeners"])
	}

	// Delete custom server template should reset node.server_template_id to nil
	resp, _ = doJSON(http.MethodDelete, fmt.Sprintf("/api/templates/%d", customSrvTmpl.ID), tok, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("delete custom server template failed: %d", resp.StatusCode)
	}
	resp, raw = doJSON(http.MethodGet, fmt.Sprintf("/api/nodes/%d", node.ID), tok, nil)
	var afterDeleteNode model.Node
	_ = json.Unmarshal(raw, &afterDeleteNode)
	if afterDeleteNode.ServerTemplateID != nil {
		t.Fatalf("expected node.server_template_id reset to nil after template deletion, got %v", *afterDeleteNode.ServerTemplateID)
	}

	// 13. Verify dynamic server-side node chaining (`type: mihob-node`) via preview API
	resp, raw = doJSON(http.MethodPost, "/api/nodes", tok, map[string]any{
		"name":               "US-Unlock",
		"host":               "us-unlock.example.com",
		"traffic_multiplier": 1.0,
		"reset_day":          1,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create second node failed: %d %s", resp.StatusCode, string(raw))
	}
	var usNode model.Node
	_ = json.Unmarshal(raw, &usNode)

	resp, raw = doJSON(http.MethodPost, fmt.Sprintf("/api/nodes/%d/inbounds", usNode.ID), tok, map[string]any{
		"name":     "us-vless",
		"tag":      "Reality",
		"protocol": "vless",
		"port":     443,
		"settings": map[string]any{
			"security":     "reality",
			"network":      "tcp",
			"flow":         "xtls-rprx-vision",
			"reality_dest": "www.microsoft.com:443",
		},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create us inbound failed: %d %s", resp.StatusCode, string(raw))
	}

	chainYAML := "mode: rule\nproxies:\n  - name: UNLOCK-US\n    type: mihob-node\n    node: US-Unlock\n    inbound: us-vless\nrules:\n  - DOMAIN-SUFFIX,openai.com,UNLOCK-US\n  - MATCH,DIRECT\n"
	resp, raw = doJSON(http.MethodPost, "/api/templates/preview-server", tok, map[string]any{
		"node_id": node.ID,
		"content": chainYAML,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("preview chained server config failed: %d %s", resp.StatusCode, string(raw))
	}
	var chainPreview struct {
		YAML string `json:"yaml"`
	}
	_ = json.Unmarshal(raw, &chainPreview)
	var chainParsed map[string]any
	if err := yaml.Unmarshal([]byte(chainPreview.YAML), &chainParsed); err != nil {
		t.Fatalf("unmarshal chain preview: %v\n%s", err, chainPreview.YAML)
	}
	chainProxies, ok := chainParsed["proxies"].([]any)
	if !ok || len(chainProxies) != 1 {
		t.Fatalf("expected 1 expanded proxy in chain preview, got %+v", chainParsed["proxies"])
	}
	cp0 := chainProxies[0].(map[string]any)
	if cp0["name"] != "UNLOCK-US" || cp0["type"] != "vless" || cp0["server"] != "us-unlock.example.com" {
		t.Fatalf("unexpected expanded chain proxy: %+v", cp0)
	}

	// 14. Verify Notifications API (channels, rules, schedules, logs, reserved sub_path)
	resp, _ = doJSON(http.MethodPut, "/api/settings", tok, map[string]any{
		"agent_image": "ghcr.io/tom2almighty/mihob-agent:latest",
		"sub_path":    "notifications",
	})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for reserved notifications sub_path, got %d", resp.StatusCode)
	}

	// Reject invalid Shoutrrr URL
	resp, _ = doJSON(http.MethodPost, "/api/notifications/channels", tok, map[string]any{
		"name": "Bad Channel",
		"url":  "invalid-scheme://nope",
	})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid shoutrrr url, got %d", resp.StatusCode)
	}

	// Create valid Bark channel & verify URL is masked in response
	resp, raw = doJSON(http.MethodPost, "/api/notifications/channels", tok, map[string]any{
		"name":     "Ops Bark",
		"provider": "bark",
		"url":      "bark://:superSecretDeviceKey123@api.day.app?group=mihob",
		"enabled":  true,
		"events":   []string{"node_offline", "node_traffic"},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create notification channel failed: %d %s", resp.StatusCode, string(raw))
	}
	var ch model.NotificationChannel
	_ = json.Unmarshal(raw, &ch)
	if ch.ID == 0 || ch.URL != "" || strings.Contains(ch.MaskedURL, "superSecretDeviceKey123") {
		t.Fatalf("unexpected channel response (secret should be masked): %+v", ch)
	}

	// Update channel without passing URL should preserve stored URL
	resp, raw = doJSON(http.MethodPut, fmt.Sprintf("/api/notifications/channels/%d", ch.ID), tok, map[string]any{
		"name":    "Ops Bark Renamed",
		"enabled": false,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("update notification channel failed: %d %s", resp.StatusCode, string(raw))
	}
	storedCh, err := store.GetNotificationChannel(ch.ID)
	if err != nil || storedCh.URL != "bark://:superSecretDeviceKey123@api.day.app?group=mihob" || storedCh.Enabled {
		t.Fatalf("expected stored URL preserved and enabled=false, got %+v (err=%v)", storedCh, err)
	}

	// Rules GET & PUT
	resp, raw = doJSON(http.MethodGet, "/api/notifications/rules", tok, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get notification rules failed: %d %s", resp.StatusCode, string(raw))
	}
	var rules model.NotificationRules
	_ = json.Unmarshal(raw, &rules)
	rules.NodeOfflineDelaySec = 90
	rules.NodeTrafficThresholds = []int{95, 80, 100}
	resp, raw = doJSON(http.MethodPut, "/api/notifications/rules", tok, rules)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("update notification rules failed: %d %s", resp.StatusCode, string(raw))
	}
	_ = json.Unmarshal(raw, &rules)
	if rules.NodeOfflineDelaySec != 90 || len(rules.NodeTrafficThresholds) != 3 || rules.NodeTrafficThresholds[0] != 80 {
		t.Fatalf("unexpected saved rules: %+v", rules)
	}

	// Schedules CRUD
	resp, raw = doJSON(http.MethodPost, "/api/notifications/schedules", tok, map[string]any{
		"name":                 "Daily Node Report",
		"enabled":              true,
		"frequency":            "daily",
		"time_of_day":          "09:00",
		"timezone":             "Asia/Shanghai",
		"traffic_display_mode": "remaining",
		"include_summary":      true,
		"include_node_traffic": true,
		"include_expiring":     true,
		"channel_ids":          []int64{ch.ID},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create schedule failed: %d %s", resp.StatusCode, string(raw))
	}
	var sc model.NotificationSchedule
	_ = json.Unmarshal(raw, &sc)
	if sc.ID == 0 || sc.TrafficDisplayMode != "remaining" {
		t.Fatalf("unexpected created schedule: %+v", sc)
	}

	// Logs list & clear
	resp, _ = doJSON(http.MethodGet, "/api/notifications/logs", tok, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list notification logs failed: %d", resp.StatusCode)
	}
	resp, _ = doJSON(http.MethodDelete, "/api/notifications/logs", tok, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("clear notification logs failed: %d", resp.StatusCode)
	}

	// Cleanup schedule & channel
	resp, _ = doJSON(http.MethodDelete, fmt.Sprintf("/api/notifications/schedules/%d", sc.ID), tok, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("delete schedule failed: %d", resp.StatusCode)
	}
	resp, _ = doJSON(http.MethodDelete, fmt.Sprintf("/api/notifications/channels/%d", ch.ID), tok, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("delete channel failed: %d", resp.StatusCode)
	}

	// 15. Verify customizable site_title & site_description in settings + /api/public/theme + cert fingerprint
	resp, raw = doJSON(http.MethodPut, "/api/settings", tok, map[string]any{
		"hub_public_url":   "https://hub.example.com",
		"site_title":       "Status Portal",
		"site_description": "Internal service portal",
		"sub_path":         "sub",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("update site branding failed: %d %s", resp.StatusCode, string(raw))
	}
	resp, raw = doJSON(http.MethodGet, "/api/public/theme", "", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get public theme after branding update failed: %d", resp.StatusCode)
	}
	var pubTheme model.PublicThemeResponse
	_ = json.Unmarshal(raw, &pubTheme)
	if pubTheme.SiteTitle != "Status Portal" || pubTheme.SiteDescription != "Internal service portal" {
		t.Fatalf("unexpected public site meta: %+v", pubTheme)
	}
	// Partial update omitting site_title/site_description must preserve them
	resp, raw = doJSON(http.MethodPut, "/api/settings", tok, map[string]any{
		"hub_public_url": "https://hub.example.com",
		"sub_path":       "sub",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("partial settings update failed: %d %s", resp.StatusCode, string(raw))
	}
	var preservedSt model.SystemSettings
	_ = json.Unmarshal(raw, &preservedSt)
	if preservedSt.SiteTitle != "Status Portal" || preservedSt.SiteDescription != "Internal service portal" {
		t.Fatalf("expected omitted site_title/site_description to be preserved, got %+v", preservedSt)
	}
	// Verify certificates API exposes SHA-256 fingerprint
	resp, raw = doJSON(http.MethodGet, "/api/certificates", tok, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list certificates failed: %d", resp.StatusCode)
	}
	var certList []model.Certificate
	_ = json.Unmarshal(raw, &certList)
	if len(certList) == 0 || len(certList[0].Fingerprint) != 64 {
		t.Fatalf("expected certificate SHA-256 fingerprint in API response, got %+v", certList)
	}

	// 16. Relay Pools & Routes CRUD, validation, attribution, and subscription integration
	resp, raw = doJSON(http.MethodPost, "/api/nodes", tok, map[string]any{
		"name": "Entry-SH",
		"host": "sh.example.com",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create entry node failed: %d %s", resp.StatusCode, string(raw))
	}
	var entryNode model.Node
	_ = json.Unmarshal(raw, &entryNode)

	// Add a loopback inbound on landing node (node.ID)
	resp, raw = doJSON(http.MethodPost, fmt.Sprintf("/api/nodes/%d/inbounds", node.ID), tok, map[string]any{
		"name":     "local-vless",
		"tag":      "Local",
		"tags":     []string{"fast"},
		"protocol": model.ProtoVLESS,
		"listen":   "127.0.0.1",
		"port":     19443,
		"settings": map[string]any{
			"security": "none",
			"network":  "tcp",
		},
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create loopback inbound failed: %d %s", resp.StatusCode, string(raw))
	}
	var localInbound model.Inbound
	_ = json.Unmarshal(raw, &localInbound)

	// Self-loop route (entry == target node) must be rejected
	resp, _ = doJSON(http.MethodPost, "/api/relay-routes", tok, map[string]any{
		"name":              "Self Loop",
		"mode":              "node",
		"entry_node_id":     node.ID,
		"entry_port":        25001,
		"target_inbound_id": allIns[0].ID,
	})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for self-loop relay route, got %d", resp.StatusCode)
	}

	// Loopback target without exit tunnel to landing node must be rejected
	resp, _ = doJSON(http.MethodPost, "/api/relay-routes", tok, map[string]any{
		"name":              "Loopback Direct",
		"mode":              "node",
		"entry_node_id":     entryNode.ID,
		"entry_port":        25001,
		"target_inbound_id": localInbound.ID,
	})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for direct relay route to loopback inbound, got %d", resp.StatusCode)
	}

	// Create valid direct route targeting allIns[0].ID
	resp, raw = doJSON(http.MethodPost, "/api/relay-routes", tok, map[string]any{
		"name":              "SH-Direct",
		"mode":              "node",
		"entry_node_id":     entryNode.ID,
		"entry_port":        25001,
		"share_host":        "edge.sh.example.com",
		"network":           "tcp,udp",
		"target_inbound_id": allIns[0].ID,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create relay route failed: %d %s", resp.StatusCode, string(raw))
	}
	var route1 model.RelayRoute
	_ = json.Unmarshal(raw, &route1)

	// Port conflict on same entry node must fail (both route-vs-route and inbound-vs-route)
	resp, _ = doJSON(http.MethodPost, "/api/relay-routes", tok, map[string]any{
		"name":          "Conflict",
		"mode":          "node",
		"entry_node_id": entryNode.ID,
		"entry_port":    25001,
		"target_addr":   "1.1.1.1:443",
	})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for relay port conflict, got %d", resp.StatusCode)
	}
	resp, _ = doJSON(http.MethodPost, fmt.Sprintf("/api/nodes/%d/inbounds", entryNode.ID), tok, map[string]any{
		"name":     "conflict-inb",
		"protocol": model.ProtoMixed,
		"port":     25001,
	})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for inbound conflicting with relay port, got %d", resp.StatusCode)
	}

	// Create valid tunnel route to loopback inbound via exit_node_id = node.ID
	resp, raw = doJSON(http.MethodPost, "/api/relay-routes", tok, map[string]any{
		"name":              "SH-Tunnel",
		"mode":              "node",
		"entry_node_id":     entryNode.ID,
		"entry_port":        25002,
		"network":           "tcp",
		"target_inbound_id": localInbound.ID,
		"exit_node_id":      node.ID,
		"exit_inbound_id":   allIns[0].ID,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create tunnel route failed: %d %s", resp.StatusCode, string(raw))
	}
	var route2 model.RelayRoute
	_ = json.Unmarshal(raw, &route2)

	// List, Reorder, Toggle, Update, and Delete routes
	resp, raw = doJSON(http.MethodGet, "/api/relay-routes", tok, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list relay routes failed: %d", resp.StatusCode)
	}
	var routeList []model.RelayRoute
	_ = json.Unmarshal(raw, &routeList)
	if len(routeList) != 2 {
		t.Fatalf("expected 2 relay routes, got %d", len(routeList))
	}

	resp, _ = doJSON(http.MethodPut, "/api/relay-routes/reorder", tok, map[string]any{"ids": []int64{route2.ID, route1.ID}})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("reorder relay routes failed: %d", resp.StatusCode)
	}

	// Subscription YAML should contain SH-Direct and SH-Tunnel
	resp, raw = doJSON(http.MethodGet, fmt.Sprintf("/sub/%s?raw=1", user.SubToken), "", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), "SH-Direct") || !strings.Contains(string(raw), "edge.sh.example.com") || !strings.Contains(string(raw), "SH-Tunnel") {
		t.Fatalf("expected subscription YAML to contain relay routes, got %d: %s", resp.StatusCode, string(raw))
	}

	// Toggle, Update, and Delete route2
	resp, raw = doJSON(http.MethodPatch, fmt.Sprintf("/api/relay-routes/%d/enabled", route2.ID), tok, map[string]any{"enabled": false})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("toggle relay route failed: %d %s", resp.StatusCode, string(raw))
	}
	resp, _ = doJSON(http.MethodPut, fmt.Sprintf("/api/relay-routes/%d", route2.ID), tok, map[string]any{
		"name":          "SH-Ext",
		"mode":          "node",
		"enabled":       true,
		"entry_node_id": entryNode.ID,
		"entry_port":    25003,
		"target_addr":   "8.8.8.8:443",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("update relay route failed: %d", resp.StatusCode)
	}
	resp, _ = doJSON(http.MethodDelete, fmt.Sprintf("/api/relay-routes/%d", route2.ID), tok, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("delete relay route failed: %d", resp.StatusCode)
	}

	// RelayPool + External Route CRUD, inbound attribution, multiplier override, and pool traffic reset
	resp, raw = doJSON(http.MethodPost, "/api/relay-pools", tok, map[string]any{
		"name":                 "Transit-Pool",
		"default_host":         "entry.transit.net",
		"traffic_limit":        10000,
		"traffic_billing_mode": "bidirectional",
		"traffic_multiplier":   2.0,
		"reset_day":            1,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create relay pool failed: %d %s", resp.StatusCode, string(raw))
	}
	var pool model.RelayPool
	_ = json.Unmarshal(raw, &pool)
	if pool.ID == 0 || pool.DefaultHost != "entry.transit.net" {
		t.Fatalf("unexpected relay pool payload: %+v", pool)
	}

	resp, raw = doJSON(http.MethodPost, "/api/relay-routes", tok, map[string]any{
		"name":              "Transit-Line-1",
		"mode":              "external",
		"pool_id":           pool.ID,
		"entry_port":        32001,
		"target_inbound_id": allIns[0].ID,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create external relay route failed: %d %s", resp.StatusCode, string(raw))
	}
	var extRoute model.RelayRoute
	_ = json.Unmarshal(raw, &extRoute)
	if !extRoute.IsExternal() || extRoute.EntryNodeID != nil || extRoute.PoolID == nil || *extRoute.PoolID != pool.ID {
		t.Fatalf("unexpected external relay route payload: %+v", extRoute)
	}

	userBefore, _ := store.GetUser(user.ID)
	srv.ws.processTrafficReport(node.ID, &protocol.TrafficReportPayload{
		NodeUpload:   100,
		NodeDownload: 400,
		Users: []protocol.UserTrafficDelta{
			{InboundName: allIns[0].Name, InboundUser: user.Username, Upload: 100, Download: 400},
		},
		Inbounds: []protocol.InboundTrafficDelta{
			{InboundName: allIns[0].Name, Upload: 100, Download: 400},
		},
	})

	poolAfter, _ := store.GetRelayPool(pool.ID)
	if poolAfter.TrafficUsed != 1000 || poolAfter.UploadUsed != 500 || poolAfter.DownloadUsed != 500 {
		t.Fatalf("expected bidirectional pool traffic 1000 (500/500), got %+v", poolAfter)
	}
	inbAfter, _ := store.GetInbound(allIns[0].ID)
	if inbAfter.TrafficUsed != 500 {
		t.Fatalf("expected inbound traffic_used=500, got %d", inbAfter.TrafficUsed)
	}
	userAfter, _ := store.GetUser(user.ID)
	if userAfter.TrafficUsed-userBefore.TrafficUsed != 1000 {
		t.Fatalf("expected user traffic delta 1000 (2x pool multiplier), got %d", userAfter.TrafficUsed-userBefore.TrafficUsed)
	}

	resp, raw = doJSON(http.MethodPost, fmt.Sprintf("/api/relay-pools/%d/reset-traffic", pool.ID), tok, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("reset relay pool traffic failed: %d %s", resp.StatusCode, string(raw))
	}
	var poolReset model.RelayPool
	_ = json.Unmarshal(raw, &poolReset)
	if poolReset.TrafficUsed != 0 || poolReset.UploadUsed != 0 || poolReset.DownloadUsed != 0 {
		t.Fatalf("expected pool traffic reset to 0, got %+v", poolReset)
	}

	// Partial PUT /api/settings preserves sibling fields across tabs
	resp, raw = doJSON(http.MethodPut, "/api/settings", tok, map[string]any{
		"agent_image": "ghcr.io/custom/agent:2.0",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("partial settings update failed: %d %s", resp.StatusCode, string(raw))
	}
	var partialSt model.SystemSettings
	_ = json.Unmarshal(raw, &partialSt)
	if partialSt.AgentImage != "ghcr.io/custom/agent:2.0" || partialSt.SiteTitle != "Status Portal" || partialSt.HubPublicURL != "https://hub.example.com" {
		t.Fatalf("expected partial settings update to preserve sibling fields, got %+v", partialSt)
	}

	// Upstream RelayProvider subscription sync + Chain RelayRoute CRUD + User subscription output
	subPayload := `
proxies:
  - name: Upstream-HK-1
    type: ss
    server: hk1.upstream.example
    port: 10001
    cipher: aes-128-gcm
    password: secret
    udp: true
  - name: Upstream-HK-2
    type: ss
    server: hk2.upstream.example
    port: 10002
    cipher: aes-128-gcm
    password: secret
    udp: true
`
	mockSubSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Subscription-Userinfo", "upload=100; download=200; total=10000; expire=1900000000")
		_, _ = w.Write([]byte(subPayload))
	}))
	defer mockSubSrv.Close()

	// By default loopback subscription URLs are blocked against SSRF.
	respBlocked, _ := doJSON(http.MethodPost, "/api/relay-providers", tok, map[string]any{
		"name":            "Blocked-Local",
		"source_type":     "subscription",
		"sub_url":         mockSubSrv.URL + "/sub",
		"update_interval": 12,
	})
	if respBlocked.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for loopback subscription URL by default, got %d", respBlocked.StatusCode)
	}
	t.Setenv("MIHOB_ALLOW_PRIVATE_SUBSCRIPTION", "true")

	resp, raw = doJSON(http.MethodPost, "/api/relay-providers", tok, map[string]any{
		"name":            "Mock-Upstream",
		"source_type":     "subscription",
		"sub_url":         mockSubSrv.URL + "/sub",
		"update_interval": 12,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create relay provider failed: %d %s", resp.StatusCode, string(raw))
	}
	var prov model.RelayProvider
	_ = json.Unmarshal(raw, &prov)
	if prov.ID == 0 || prov.ProxyCount != 2 || prov.TrafficTotal != 10000 || prov.TrafficUpload != 100 || prov.TrafficDownload != 200 {
		t.Fatalf("unexpected created relay provider: %+v", prov)
	}

	resp, raw = doJSON(http.MethodPost, fmt.Sprintf("/api/relay-providers/%d/sync", prov.ID), tok, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("sync relay provider failed: %d %s", resp.StatusCode, string(raw))
	}

	resp, raw = doJSON(http.MethodPost, "/api/relay-routes", tok, map[string]any{
		"name":              "Home-Chain",
		"mode":              "chain",
		"provider_id":       prov.ID,
		"target_inbound_id": allIns[0].ID,
		"chain_filter":      "^Upstream-HK",
		"chain_strategy":    "url-test",
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create chain relay route failed: %d %s", resp.StatusCode, string(raw))
	}
	var chainRoute model.RelayRoute
	_ = json.Unmarshal(raw, &chainRoute)
	if !chainRoute.IsChain() || chainRoute.EntryPort != 0 || chainRoute.ProviderID == nil || *chainRoute.ProviderID != prov.ID {
		t.Fatalf("unexpected created chain route: %+v", chainRoute)
	}

	resp, raw = doJSON(http.MethodGet, fmt.Sprintf("/sub/%s?raw=1", user.SubToken), "", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("fetch user subscription failed: %d %s", resp.StatusCode, string(raw))
	}
	var renderedSub map[string]any
	if err := yaml.Unmarshal(raw, &renderedSub); err != nil {
		t.Fatalf("unmarshal subscription YAML failed: %v\n%s", err, string(raw))
	}
	subStr := string(raw)
	if !strings.Contains(subStr, "Home-Chain") || !strings.Contains(subStr, "dialer-proxy") || !strings.Contains(subStr, fmt.Sprintf("_mihob_chain_%d", chainRoute.ID)) {
		t.Fatalf("expected chain route dialer-proxy and hidden group in subscription:\n%s", subStr)
	}

	resp, _ = doJSON(http.MethodDelete, fmt.Sprintf("/api/relay-routes/%d", chainRoute.ID), tok, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("delete chain route failed: %d", resp.StatusCode)
	}
	resp, _ = doJSON(http.MethodDelete, fmt.Sprintf("/api/relay-providers/%d", prov.ID), tok, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("delete relay provider failed: %d", resp.StatusCode)
	}
}
