package hub

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/mihob/mihob/internal/crypto"
)

var cloudflareAPIBaseURL = "https://api.cloudflare.com/client/v4"

type cfAPIErrorItem struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type cfAPIEnvelope struct {
	Success bool             `json:"success"`
	Errors  []cfAPIErrorItem `json:"errors"`
	Result  json.RawMessage  `json:"result"`
}

type cfAccountInfo struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type cfZoneInfo struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	AccountID string `json:"account_id"`
}

type cfTunnelSummary struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Status       string `json:"status"`
	AccountID    string `json:"account_id"`
	RemoteConfig bool   `json:"remote_config"`
}

type cfTunnelRouteInput struct {
	Hostname     string `json:"hostname"`
	ZoneID       string `json:"zone_id"`
	Service      string `json:"service"`
	NoTLSVerify  bool   `json:"no_tls_verify"`
	OverwriteDNS bool   `json:"overwrite_dns"`
}

type cfDNSRouteResult struct {
	Hostname string `json:"hostname"`
	Status   string `json:"status"` // "created" | "updated" | "unchanged" | "conflict" | "error" | "skipped"
	Message  string `json:"message,omitempty"`
}

func (s *Server) resolveCFAPIToken(rawToken string, useSaved bool) (string, error) {
	if tok := strings.TrimSpace(rawToken); tok != "" {
		return tok, nil
	}
	if !useSaved {
		return "", errors.New("Cloudflare API Token is required")
	}
	st, err := s.store.GetSystemSettings()
	if err != nil {
		return "", fmt.Errorf("load settings: %w", err)
	}
	if strings.TrimSpace(st.CFAPIToken) == "" {
		return "", errors.New("no saved Cloudflare API Token configured")
	}
	plain, err := crypto.DecryptSecret(s.secretKey, st.CFAPIToken)
	if err != nil || strings.TrimSpace(plain) == "" {
		return "", errors.New("failed to decrypt saved Cloudflare API Token; please re-enter it in Settings")
	}
	return strings.TrimSpace(plain), nil
}

func (s *Server) saveEncryptedCFAPIToken(plainToken string) error {
	plainToken = strings.TrimSpace(plainToken)
	if plainToken == "" {
		return nil
	}
	enc, err := crypto.EncryptSecret(s.secretKey, plainToken)
	if err != nil {
		return err
	}
	st, err := s.store.GetSystemSettings()
	if err != nil {
		return err
	}
	st.CFAPIToken = enc
	return s.store.SaveSystemSettings(st)
}

func cfHTTPClient() *http.Client {
	return &http.Client{Timeout: 20 * time.Second}
}

func cfAPIRequest(ctx context.Context, token, method, path string, body any, out any) error {
	base := strings.TrimRight(cloudflareAPIBaseURL, "/")
	fullURL := base + path

	var reqBody io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reqBody = bytes.NewReader(b)
	}

	req, err := http.NewRequestWithContext(ctx, method, fullURL, reqBody)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := cfHTTPClient().Do(req)
	if err != nil {
		return fmt.Errorf("request Cloudflare API: %w", err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
	if err != nil {
		return fmt.Errorf("read Cloudflare API response: %w", err)
	}

	var env cfAPIEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return fmt.Errorf("Cloudflare API returned HTTP %d", resp.StatusCode)
		}
		return fmt.Errorf("decode Cloudflare API response: %w", err)
	}
	if !env.Success || resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if len(env.Errors) > 0 {
			msgs := make([]string, 0, len(env.Errors))
			for _, e := range env.Errors {
				if e.Code > 0 {
					msgs = append(msgs, fmt.Sprintf("[%d] %s", e.Code, e.Message))
				} else if e.Message != "" {
					msgs = append(msgs, e.Message)
				}
			}
			if len(msgs) > 0 {
				return fmt.Errorf("Cloudflare API error: %s", strings.Join(msgs, "; "))
			}
		}
		return fmt.Errorf("Cloudflare API returned HTTP %d", resp.StatusCode)
	}

	if out != nil && len(env.Result) > 0 {
		if err := json.Unmarshal(env.Result, out); err != nil {
			return fmt.Errorf("decode Cloudflare API result: %w", err)
		}
	}
	return nil
}

func (s *Server) handleCloudflareInspect(w http.ResponseWriter, r *http.Request) {
	var req struct {
		APIToken string `json:"api_token"`
		UseSaved bool   `json:"use_saved"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	token, err := s.resolveCFAPIToken(req.APIToken, req.UseSaved)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	ctx := r.Context()
	var rawZones []struct {
		ID      string `json:"id"`
		Name    string `json:"name"`
		Account struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"account"`
	}
	zonesErr := cfAPIRequest(ctx, token, http.MethodGet, "/zones?per_page=50&status=active", nil, &rawZones)

	accountMap := make(map[string]cfAccountInfo)
	accounts := make([]cfAccountInfo, 0)
	zones := make([]cfZoneInfo, 0, len(rawZones))
	if zonesErr == nil {
		for _, z := range rawZones {
			if z.ID == "" || z.Name == "" {
				continue
			}
			zones = append(zones, cfZoneInfo{
				ID:        z.ID,
				Name:      z.Name,
				AccountID: z.Account.ID,
			})
			if z.Account.ID != "" {
				if _, ok := accountMap[z.Account.ID]; !ok {
					acc := cfAccountInfo{ID: z.Account.ID, Name: z.Account.Name}
					accountMap[z.Account.ID] = acc
					accounts = append(accounts, acc)
				}
			}
		}
	}

	if len(accounts) == 0 {
		var rawAccounts []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		}
		if accErr := cfAPIRequest(ctx, token, http.MethodGet, "/accounts?per_page=50", nil, &rawAccounts); accErr != nil {
			if zonesErr != nil {
				writeError(w, http.StatusBadGateway, zonesErr.Error())
				return
			}
			writeError(w, http.StatusBadGateway, accErr.Error())
			return
		}
		for _, a := range rawAccounts {
			if a.ID == "" {
				continue
			}
			if _, ok := accountMap[a.ID]; !ok {
				acc := cfAccountInfo{ID: a.ID, Name: a.Name}
				accountMap[a.ID] = acc
				accounts = append(accounts, acc)
			}
		}
	}

	if len(accounts) == 0 {
		writeError(w, http.StatusBadGateway, "no accessible Cloudflare accounts or zones found for this API token")
		return
	}

	tunnels := make([]cfTunnelSummary, 0)
	var tunnelErr error
	for i, acc := range accounts {
		if i >= 5 {
			break
		}
		var rawTunnels []struct {
			ID           string `json:"id"`
			Name         string `json:"name"`
			Status       string `json:"status"`
			RemoteConfig bool   `json:"remote_config"`
		}
		path := fmt.Sprintf("/accounts/%s/cfd_tunnel?is_deleted=false&per_page=100", url.PathEscape(acc.ID))
		if err := cfAPIRequest(ctx, token, http.MethodGet, path, nil, &rawTunnels); err != nil {
			if tunnelErr == nil {
				tunnelErr = err
			}
			continue
		}
		for _, t := range rawTunnels {
			if t.ID == "" {
				continue
			}
			tunnels = append(tunnels, cfTunnelSummary{
				ID:           t.ID,
				Name:         t.Name,
				Status:       t.Status,
				AccountID:    acc.ID,
				RemoteConfig: t.RemoteConfig,
			})
		}
	}
	if len(tunnels) == 0 && tunnelErr != nil {
		writeError(w, http.StatusBadGateway, fmt.Sprintf("cannot access Cloudflare Tunnels (%v); ensure token has Account -> Cloudflare Tunnel -> Edit permission", tunnelErr))
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"accounts": accounts,
		"zones":    zones,
		"tunnels":  tunnels,
	})
}

func isValidTunnelServiceURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	return u.Host != ""
}

func isValidTunnelHostname(raw string) bool {
	h := strings.TrimSpace(raw)
	if h == "" || len(h) > 253 || !strings.Contains(h, ".") || strings.HasPrefix(h, ".") || strings.HasSuffix(h, ".") {
		return false
	}
	for _, r := range h {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '-' {
			continue
		}
		return false
	}
	return true
}

func (s *Server) handleCloudflareProvisionTunnel(w http.ResponseWriter, r *http.Request) {
	var req struct {
		APIToken   string               `json:"api_token"`
		UseSaved   bool                 `json:"use_saved"`
		SaveToken  bool                 `json:"save_token"`
		AccountID  string               `json:"account_id"`
		TunnelID   string               `json:"tunnel_id"`
		TunnelName string               `json:"tunnel_name"`
		Routes     []cfTunnelRouteInput `json:"routes"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	token, err := s.resolveCFAPIToken(req.APIToken, req.UseSaved)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	accountID := strings.TrimSpace(req.AccountID)
	if accountID == "" {
		writeError(w, http.StatusBadRequest, "account_id is required")
		return
	}
	tunnelID := strings.TrimSpace(req.TunnelID)
	tunnelName := strings.TrimSpace(req.TunnelName)
	if tunnelID == "" && tunnelName == "" {
		writeError(w, http.StatusBadRequest, "tunnel_name or tunnel_id is required")
		return
	}
	if len(req.Routes) > 20 {
		writeError(w, http.StatusBadRequest, "too many routes (max 20)")
		return
	}

	cleanRoutes := make([]cfTunnelRouteInput, 0, len(req.Routes))
	seenHosts := make(map[string]bool, len(req.Routes))
	for _, rt := range req.Routes {
		host := strings.ToLower(strings.TrimSpace(rt.Hostname))
		svc := strings.TrimSpace(rt.Service)
		if host == "" && svc == "" {
			continue
		}
		if !isValidTunnelHostname(host) {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("invalid hostname %q", rt.Hostname))
			return
		}
		if !isValidTunnelServiceURL(svc) {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("invalid origin service URL %q", rt.Service))
			return
		}
		if seenHosts[host] {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("duplicate hostname %q", host))
			return
		}
		seenHosts[host] = true
		cleanRoutes = append(cleanRoutes, cfTunnelRouteInput{
			Hostname:     host,
			ZoneID:       strings.TrimSpace(rt.ZoneID),
			Service:      svc,
			NoTLSVerify:  rt.NoTLSVerify,
			OverwriteDNS: rt.OverwriteDNS,
		})
	}

	ctx := r.Context()
	reusedExisting := tunnelID != ""
	var tunnelToken string

	// Step 1: Create remotely managed tunnel or retrieve token for existing tunnel
	if !reusedExisting {
		var created struct {
			ID    string `json:"id"`
			Name  string `json:"name"`
			Token string `json:"token"`
		}
		createPath := fmt.Sprintf("/accounts/%s/cfd_tunnel", url.PathEscape(accountID))
		err := cfAPIRequest(ctx, token, http.MethodPost, createPath, map[string]any{
			"name":       tunnelName,
			"config_src": "cloudflare",
		}, &created)
		if err != nil {
			writeError(w, http.StatusBadGateway, fmt.Sprintf("create tunnel failed: %v", err))
			return
		}
		tunnelID = created.ID
		if created.Name != "" {
			tunnelName = created.Name
		}
		tunnelToken = strings.TrimSpace(created.Token)
	}

	if tunnelToken == "" {
		tokenPath := fmt.Sprintf("/accounts/%s/cfd_tunnel/%s/token", url.PathEscape(accountID), url.PathEscape(tunnelID))
		if err := cfAPIRequest(ctx, token, http.MethodGet, tokenPath, nil, &tunnelToken); err != nil {
			writeError(w, http.StatusBadGateway, fmt.Sprintf("fetch tunnel token failed: %v", err))
			return
		}
		tunnelToken = strings.TrimSpace(tunnelToken)
	}
	if tunnelToken == "" {
		writeError(w, http.StatusBadGateway, "Cloudflare returned an empty tunnel token")
		return
	}

	// Step 2: Save encrypted token if requested (only after verifying it succeeded with CF API)
	savedToken := false
	if req.SaveToken && strings.TrimSpace(req.APIToken) != "" {
		if err := s.saveEncryptedCFAPIToken(req.APIToken); err == nil {
			savedToken = true
		}
	}

	// Step 3: Update ingress configuration if routes were specified
	routesApplied := 0
	if len(cleanRoutes) > 0 {
		var preservedIngress []map[string]any
		if reusedExisting {
			var existingCfg struct {
				Config struct {
					Ingress []map[string]any `json:"ingress"`
				} `json:"config"`
			}
			cfgPath := fmt.Sprintf("/accounts/%s/cfd_tunnel/%s/configurations", url.PathEscape(accountID), url.PathEscape(tunnelID))
			if err := cfAPIRequest(ctx, token, http.MethodGet, cfgPath, nil, &existingCfg); err == nil {
				for _, rule := range existingCfg.Config.Ingress {
					h, _ := rule["hostname"].(string)
					h = strings.ToLower(strings.TrimSpace(h))
					if h == "" {
						// Drop old catch-all rule; we append a fresh catch-all at the end.
						continue
					}
					if seenHosts[h] {
						// Replaced by new route entry
						continue
					}
					preservedIngress = append(preservedIngress, rule)
				}
			}
		}

		ingress := make([]map[string]any, 0, len(preservedIngress)+len(cleanRoutes)+1)
		ingress = append(ingress, preservedIngress...)
		for _, rt := range cleanRoutes {
			rule := map[string]any{
				"hostname": rt.Hostname,
				"service":  rt.Service,
			}
			if rt.NoTLSVerify {
				rule["originRequest"] = map[string]any{
					"noTLSVerify": true,
				}
			}
			ingress = append(ingress, rule)
		}
		ingress = append(ingress, map[string]any{
			"service": "http_status:404",
		})

		cfgPath := fmt.Sprintf("/accounts/%s/cfd_tunnel/%s/configurations", url.PathEscape(accountID), url.PathEscape(tunnelID))
		if err := cfAPIRequest(ctx, token, http.MethodPut, cfgPath, map[string]any{
			"config": map[string]any{
				"ingress": ingress,
			},
		}, nil); err != nil {
			writeError(w, http.StatusBadGateway, fmt.Sprintf("tunnel created (id=%s), but failed to configure ingress routes: %v", tunnelID, err))
			return
		}
		routesApplied = len(cleanRoutes)
	}

	// Step 4: Create/update DNS CNAME records for routes with a zone_id
	targetCNAME := tunnelID + ".cfargotunnel.com"
	dnsResults := make([]cfDNSRouteResult, 0, len(cleanRoutes))
	for _, rt := range cleanRoutes {
		if rt.ZoneID == "" {
			dnsResults = append(dnsResults, cfDNSRouteResult{
				Hostname: rt.Hostname,
				Status:   "skipped",
				Message:  "no zone selected",
			})
			continue
		}
		res := upsertTunnelDNSRecord(ctx, token, rt.ZoneID, rt.Hostname, targetCNAME, rt.OverwriteDNS)
		dnsResults = append(dnsResults, res)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"tunnel_id":      tunnelID,
		"tunnel_name":    tunnelName,
		"tunnel_token":   tunnelToken,
		"saved_token":    savedToken,
		"routes_applied": routesApplied,
		"dns_results":    dnsResults,
	})
}

func upsertTunnelDNSRecord(ctx context.Context, token, zoneID, hostname, targetCNAME string, overwrite bool) cfDNSRouteResult {
	listPath := fmt.Sprintf("/zones/%s/dns_records?name=%s", url.PathEscape(zoneID), url.QueryEscape(hostname))
	var existing []struct {
		ID      string `json:"id"`
		Type    string `json:"type"`
		Name    string `json:"name"`
		Content string `json:"content"`
		Proxied bool   `json:"proxied"`
	}
	if err := cfAPIRequest(ctx, token, http.MethodGet, listPath, nil, &existing); err != nil {
		return cfDNSRouteResult{
			Hostname: hostname,
			Status:   "error",
			Message:  err.Error(),
		}
	}

	payload := map[string]any{
		"type":    "CNAME",
		"name":    hostname,
		"content": targetCNAME,
		"proxied": true,
	}

	for _, rec := range existing {
		if !strings.EqualFold(strings.TrimSpace(rec.Name), hostname) {
			continue
		}
		if strings.EqualFold(rec.Type, "CNAME") && strings.EqualFold(strings.TrimSpace(rec.Content), targetCNAME) && rec.Proxied {
			return cfDNSRouteResult{
				Hostname: hostname,
				Status:   "unchanged",
			}
		}
		if !overwrite {
			return cfDNSRouteResult{
				Hostname: hostname,
				Status:   "conflict",
				Message:  fmt.Sprintf("existing %s record points to %s", rec.Type, rec.Content),
			}
		}
		updatePath := fmt.Sprintf("/zones/%s/dns_records/%s", url.PathEscape(zoneID), url.PathEscape(rec.ID))
		if err := cfAPIRequest(ctx, token, http.MethodPut, updatePath, payload, nil); err != nil {
			return cfDNSRouteResult{
				Hostname: hostname,
				Status:   "error",
				Message:  err.Error(),
			}
		}
		return cfDNSRouteResult{
			Hostname: hostname,
			Status:   "updated",
		}
	}

	createPath := fmt.Sprintf("/zones/%s/dns_records", url.PathEscape(zoneID))
	if err := cfAPIRequest(ctx, token, http.MethodPost, createPath, payload, nil); err != nil {
		return cfDNSRouteResult{
			Hostname: hostname,
			Status:   "error",
			Message:  err.Error(),
		}
	}
	return cfDNSRouteResult{
		Hostname: hostname,
		Status:   "created",
	}
}
