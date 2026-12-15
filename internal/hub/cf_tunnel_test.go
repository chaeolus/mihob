package hub

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mihob/mihob/internal/db"
	"github.com/mihob/mihob/internal/model"
)

func TestEncryptedCFTokenWatchtowerAdminUsernameAndTunnelProvision(t *testing.T) {
	// Mock Cloudflare v4 API
	var createdIngress []map[string]any
	var createdDNS map[string]any
	cfMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer cf-secret-token-123456" {
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": false,
				"errors":  []map[string]any{{"code": 10000, "message": "Invalid token"}},
			})
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/zones":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"result": []map[string]any{
					{
						"id":   "zone-1",
						"name": "example.com",
						"account": map[string]any{
							"id":   "acc-1",
							"name": "My Account",
						},
					},
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/accounts/acc-1/cfd_tunnel":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"result": []map[string]any{
					{
						"id":            "existing-tun-1",
						"name":          "existing-tunnel",
						"status":        "healthy",
						"remote_config": true,
					},
				},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/accounts/acc-1/cfd_tunnel":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"result": map[string]any{
					"id":    "new-tun-99",
					"name":  "mihob-tokyo",
					"token": "eyJhIjoiYWNjLTEiLCJ0IjoibmV3LXR1bi05OSJ9",
				},
			})
		case r.Method == http.MethodPut && r.URL.Path == "/accounts/acc-1/cfd_tunnel/new-tun-99/configurations":
			var body struct {
				Config struct {
					Ingress []map[string]any `json:"ingress"`
				} `json:"config"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			createdIngress = body.Config.Ingress
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": map[string]any{}})
		case r.Method == http.MethodGet && r.URL.Path == "/zones/zone-1/dns_records":
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": []any{}})
		case r.Method == http.MethodPost && r.URL.Path == "/zones/zone-1/dns_records":
			_ = json.NewDecoder(r.Body).Decode(&createdDNS)
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": map[string]any{"id": "dns-1"}})
		default:
			t.Errorf("unexpected mock CF request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer cfMock.Close()

	prevBase := cloudflareAPIBaseURL
	cloudflareAPIBaseURL = cfMock.URL
	defer func() { cloudflareAPIBaseURL = prevBase }()

	tmp := t.TempDir()
	store, err := db.Open(filepath.Join(tmp, "mihob.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer store.Close()

	if _, _, err := store.EnsureAdmin("admin", "secret123"); err != nil {
		t.Fatalf("ensure admin: %v", err)
	}

	srv, err := NewServer(Config{Store: store, DataDir: tmp, Version: "test"})
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	ts := httptest.NewServer(srv.Router())
	defer ts.Close()

	doJSON := func(method, path, token string, body any) (*http.Response, []byte) {
		t.Helper()
		var buf bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&buf).Encode(body)
		}
		req, _ := http.NewRequest(method, ts.URL+path, &buf)
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s failed: %v", method, path, err)
		}
		defer resp.Body.Close()
		var out bytes.Buffer
		_, _ = out.ReadFrom(resp.Body)
		return resp, out.Bytes()
	}

	// 1. Login as initial admin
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

	// 2. Change admin username -> rotates JWT and allows login with new username
	resp, raw = doJSON(http.MethodPost, "/api/auth/username", tok, map[string]string{
		"current_password": "secret123",
		"new_username":     "ops_admin",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("change username failed: %d %s", resp.StatusCode, string(raw))
	}
	var userChangeRes struct {
		Token string      `json:"token"`
		Admin model.Admin `json:"admin"`
	}
	_ = json.Unmarshal(raw, &userChangeRes)
	if userChangeRes.Admin.Username != "ops_admin" || userChangeRes.Token == "" || userChangeRes.Token == tok {
		t.Fatalf("unexpected change username response: %+v", userChangeRes)
	}
	// Old token must be invalidated
	if oldResp, _ := doJSON(http.MethodGet, "/api/auth/me", tok, nil); oldResp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected old token to be invalidated, got %d", oldResp.StatusCode)
	}
	tok = userChangeRes.Token

	// Restarting EnsureAdmin must not recreate default admin
	created, _, err := store.EnsureAdmin("admin", "secret123")
	if err != nil || created {
		t.Fatalf("expected EnsureAdmin to be a no-op after rename, created=%v err=%v", created, err)
	}

	// 3. Watchtower image setting persists & returns in node install endpoint
	resp, raw = doJSON(http.MethodPut, "/api/settings", tok, map[string]any{
		"watchtower_image": "mirror.example.com/nickfedor/watchtower:1.12",
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("update watchtower_image failed: %d %s", resp.StatusCode, string(raw))
	}
	resp, raw = doJSON(http.MethodPost, "/api/nodes", tok, map[string]any{
		"name":    "Tokyo",
		"host":    "1.2.3.4",
		"enabled": true,
	})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create node failed: %d %s", resp.StatusCode, string(raw))
	}
	var node model.Node
	_ = json.Unmarshal(raw, &node)

	resp, raw = doJSON(http.MethodGet, "/api/nodes/1/install", tok, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), "mirror.example.com/nickfedor/watchtower:1.12") {
		t.Fatalf("expected custom watchtower_image in install response, got %d %s", resp.StatusCode, string(raw))
	}

	// 4. Provision Cloudflare Tunnel with save_token=true -> token stored encrypted (not plaintext)
	resp, raw = doJSON(http.MethodPost, "/api/cloudflare/inspect", tok, map[string]any{
		"api_token": "cf-secret-token-123456",
	})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), "example.com") || !strings.Contains(string(raw), "existing-tun-1") {
		t.Fatalf("cloudflare inspect failed: %d %s", resp.StatusCode, string(raw))
	}

	resp, raw = doJSON(http.MethodPost, "/api/cloudflare/tunnels/provision", tok, map[string]any{
		"api_token":   "cf-secret-token-123456",
		"save_token":  true,
		"account_id":  "acc-1",
		"tunnel_name": "mihob-tokyo",
		"routes": []map[string]any{
			{
				"hostname":      "jp.example.com",
				"zone_id":       "zone-1",
				"service":       "https://127.0.0.1:443",
				"no_tls_verify": true,
			},
		},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("provision tunnel failed: %d %s", resp.StatusCode, string(raw))
	}
	var provRes struct {
		TunnelID      string             `json:"tunnel_id"`
		TunnelToken   string             `json:"tunnel_token"`
		SavedToken    bool               `json:"saved_token"`
		RoutesApplied int                `json:"routes_applied"`
		DNSResults    []cfDNSRouteResult `json:"dns_results"`
	}
	_ = json.Unmarshal(raw, &provRes)
	if provRes.TunnelID != "new-tun-99" || provRes.TunnelToken != "eyJhIjoiYWNjLTEiLCJ0IjoibmV3LXR1bi05OSJ9" || !provRes.SavedToken || provRes.RoutesApplied != 1 {
		t.Fatalf("unexpected provision result: %+v", provRes)
	}
	if len(provRes.DNSResults) != 1 || provRes.DNSResults[0].Status != "created" {
		t.Fatalf("unexpected dns results: %+v", provRes.DNSResults)
	}
	if len(createdIngress) != 2 || createdIngress[0]["hostname"] != "jp.example.com" || createdIngress[1]["service"] != "http_status:404" {
		t.Fatalf("unexpected ingress rules: %+v", createdIngress)
	}
	if createdDNS["content"] != "new-tun-99.cfargotunnel.com" || createdDNS["proxied"] != true {
		t.Fatalf("unexpected DNS payload: %+v", createdDNS)
	}

	// Verify DB does NOT contain plaintext CF token!
	rawDBVal, err := store.GetSetting("cf_api_token")
	if err != nil {
		t.Fatalf("read raw cf_api_token: %v", err)
	}
	if !strings.HasPrefix(rawDBVal, "enc:v1:") || strings.Contains(rawDBVal, "cf-secret-token-123456") {
		t.Fatalf("cf_api_token must be encrypted in SQLite, got %q", rawDBVal)
	}

	// Verify /api/settings masks the token and does not leak ciphertext or plaintext
	resp, raw = doJSON(http.MethodGet, "/api/settings", tok, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get settings failed: %d", resp.StatusCode)
	}
	var st model.SystemSettings
	_ = json.Unmarshal(raw, &st)
	if !st.HasCFAPIToken || st.CFAPIToken != "" || st.CFAPITokenMasked != "cf-s****3456" {
		t.Fatalf("unexpected masked CF token in settings: has=%v raw=%q masked=%q", st.HasCFAPIToken, st.CFAPIToken, st.CFAPITokenMasked)
	}

	// Verify inspect works with use_saved=true
	resp, raw = doJSON(http.MethodPost, "/api/cloudflare/inspect", tok, map[string]any{
		"use_saved": true,
	})
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), "example.com") {
		t.Fatalf("inspect with saved token failed: %d %s", resp.StatusCode, string(raw))
	}
}
