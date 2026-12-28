package hub

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/mihob/mihob/internal/crypto"
	"github.com/mihob/mihob/internal/db"
	"github.com/mihob/mihob/internal/model"
	"github.com/mihob/mihob/internal/safenet"
)

// handleFetchThemeURL proxies a public theme JSON/CSS URL (e.g. tweakcn/shadcn registry JSON)
// through the Hub to avoid browser CORS restrictions while enforcing SSRF protection.
func (s *Server) handleFetchThemeURL(w http.ResponseWriter, r *http.Request) {
	var req struct {
		URL string `json:"url"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	u, err := safenet.ValidateHTTPURL(req.URL, false)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	client := safenet.NewHTTPClient(15*time.Second, 5)
	httpReq, err := http.NewRequestWithContext(r.Context(), http.MethodGet, u.String(), nil)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	httpReq.Header.Set("User-Agent", "mihob-theme-fetcher")
	httpReq.Header.Set("Accept", "application/json, text/css, text/plain, */*")

	resp, err := client.Do(httpReq)
	if err != nil {
		writeError(w, http.StatusBadGateway, "fetch theme failed: "+err.Error())
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		writeError(w, http.StatusBadGateway, fmt.Sprintf("remote server returned HTTP %d", resp.StatusCode))
		return
	}
	const maxThemeBytes = 512 * 1024
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxThemeBytes+1))
	if err != nil {
		writeError(w, http.StatusBadGateway, "read response failed: "+err.Error())
		return
	}
	if len(data) > maxThemeBytes {
		writeError(w, http.StatusBadRequest, "theme payload exceeds 512 KiB limit")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{
		"content":      string(data),
		"content_type": resp.Header.Get("Content-Type"),
		"final_url":    resp.Request.URL.String(),
	})
}

// --- Settings ---

func maskSecretToken(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if len(raw) <= 6 {
		return "****"
	}
	return raw[:4] + "****" + raw[len(raw)-4:]
}

func (s *Server) maskSettingsForAPI(st *model.SystemSettings) *model.SystemSettings {
	if st == nil {
		return nil
	}
	out := *st
	if strings.TrimSpace(out.GitHubToken) != "" {
		out.HasGitHubToken = true
		out.GitHubTokenMasked = maskSecretToken(out.GitHubToken)
	}
	out.GitHubToken = ""
	out.ClearGitHubToken = false

	if strings.TrimSpace(out.CFAPIToken) != "" {
		out.HasCFAPIToken = true
		if plain, err := crypto.DecryptSecret(s.secretKey, out.CFAPIToken); err == nil && plain != "" {
			out.CFAPITokenMasked = maskSecretToken(plain)
		} else {
			out.CFAPITokenMasked = "****"
		}
	}
	out.CFAPIToken = ""
	out.ClearCFAPIToken = false
	return &out
}

func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	st, err := s.store.GetSystemSettings()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.maskSettingsForAPI(st))
}

func sanitizeSingleLine(v string, maxRunes int) string {
	v = strings.ReplaceAll(v, "\r", " ")
	v = strings.ReplaceAll(v, "\n", " ")
	v = strings.TrimSpace(v)
	runes := []rune(v)
	if len(runes) > maxRunes {
		return strings.TrimSpace(string(runes[:maxRunes]))
	}
	return v
}

func (s *Server) handleUpdateSettings(w http.ResponseWriter, r *http.Request) {
	var raw struct {
		HubPublicURL             *string         `json:"hub_public_url"`
		SiteTitle                *string         `json:"site_title"`
		SiteDescription          *string         `json:"site_description"`
		Timezone                 *string         `json:"timezone"`
		SubPath                  *string         `json:"sub_path"`
		ACMEEmail                *string         `json:"acme_email"`
		AgentImage               *string         `json:"agent_image"`
		WatchtowerImage          *string         `json:"watchtower_image"`
		CFAPIToken               *string         `json:"cf_api_token"`
		ClearCFAPIToken          bool            `json:"clear_cf_api_token"`
		GitHubToken              *string         `json:"github_token"`
		ClearGitHubToken         bool            `json:"clear_github_token"`
		GeoXURLs                 *model.GeoXURLs `json:"geox_url"`
		NodeExpireDeleteDays     *int            `json:"node_expire_delete_days"`
		DomainStatsEnabled       *bool           `json:"domain_stats_enabled"`
		DomainStatsRetentionDays *int            `json:"domain_stats_retention_days"`
	}
	if err := decodeJSON(r, &raw); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	req := model.SystemSettings{
		AgentImage:               "ghcr.io/tom2almighty/mihob-agent:latest",
		WatchtowerImage:          "nickfedor/watchtower:latest",
		SubPath:                  "sub",
		GeoXURLs:                 model.DefaultGeoXURLs(),
		NodeExpireDeleteDays:     0,
		DomainStatsEnabled:       false,
		DomainStatsRetentionDays: 30,
	}
	prevDomainStatsEnabled := false
	if existing, err := s.store.GetSystemSettings(); err == nil && existing != nil {
		req = *existing
		prevDomainStatsEnabled = existing.DomainStatsEnabled
	}

	if raw.HubPublicURL != nil {
		req.HubPublicURL = strings.TrimRight(strings.TrimSpace(*raw.HubPublicURL), "/")
		if err := validateHubPublicURL(req.HubPublicURL); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	} else {
		req.HubPublicURL = strings.TrimRight(strings.TrimSpace(req.HubPublicURL), "/")
	}
	if raw.SiteTitle != nil {
		req.SiteTitle = sanitizeSingleLine(*raw.SiteTitle, 80)
	}
	if raw.SiteDescription != nil {
		req.SiteDescription = sanitizeSingleLine(*raw.SiteDescription, 200)
	}
	if raw.Timezone != nil {
		tz := strings.TrimSpace(*raw.Timezone)
		if tz != "" {
			if _, err := time.LoadLocation(tz); err != nil {
				writeError(w, http.StatusBadRequest, "invalid timezone: "+tz)
				return
			}
		}
		req.Timezone = tz
	}
	if raw.ACMEEmail != nil {
		req.ACMEEmail = strings.TrimSpace(*raw.ACMEEmail)
	}
	if raw.AgentImage != nil {
		req.AgentImage = strings.TrimSpace(*raw.AgentImage)
		if err := validateAgentImage(req.AgentImage); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	if raw.WatchtowerImage != nil {
		req.WatchtowerImage = strings.TrimSpace(*raw.WatchtowerImage)
		if req.WatchtowerImage == "" {
			req.WatchtowerImage = "nickfedor/watchtower:latest"
		}
		if err := validateAgentImage(req.WatchtowerImage); err != nil {
			writeError(w, http.StatusBadRequest, "invalid watchtower_image reference")
			return
		}
	}
	if raw.ClearCFAPIToken {
		req.CFAPIToken = ""
	} else if raw.CFAPIToken != nil && strings.TrimSpace(*raw.CFAPIToken) != "" {
		enc, err := crypto.EncryptSecret(s.secretKey, strings.TrimSpace(*raw.CFAPIToken))
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to encrypt cf_api_token")
			return
		}
		req.CFAPIToken = enc
	}
	if raw.ClearGitHubToken {
		req.GitHubToken = ""
	} else if raw.GitHubToken != nil && strings.TrimSpace(*raw.GitHubToken) != "" {
		req.GitHubToken = strings.TrimSpace(*raw.GitHubToken)
	}
	if raw.GeoXURLs != nil {
		def := model.DefaultGeoXURLs()
		geo := *raw.GeoXURLs
		geo.GeoSite = strings.TrimSpace(geo.GeoSite)
		geo.GeoIP = strings.TrimSpace(geo.GeoIP)
		geo.MMDB = strings.TrimSpace(geo.MMDB)
		geo.ASN = strings.TrimSpace(geo.ASN)
		if geo.GeoSite == "" {
			geo.GeoSite = def.GeoSite
		}
		if geo.GeoIP == "" {
			geo.GeoIP = def.GeoIP
		}
		if geo.MMDB == "" {
			geo.MMDB = def.MMDB
		}
		if geo.ASN == "" {
			geo.ASN = def.ASN
		}
		for _, u := range []string{geo.GeoSite, geo.GeoIP, geo.MMDB, geo.ASN} {
			if _, err := validateExternalHTTPURL(u); err != nil {
				writeError(w, http.StatusBadRequest, "invalid geox_url: "+err.Error())
				return
			}
		}
		req.GeoXURLs = geo
	}
	if raw.SubPath != nil {
		normSubPath, err := normalizeSubPath(*raw.SubPath)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		req.SubPath = normSubPath
	}
	if raw.NodeExpireDeleteDays != nil {
		if *raw.NodeExpireDeleteDays < 0 || *raw.NodeExpireDeleteDays > 3650 {
			writeError(w, http.StatusBadRequest, "node_expire_delete_days must be between 0 and 3650")
			return
		}
		req.NodeExpireDeleteDays = *raw.NodeExpireDeleteDays
	}
	if raw.DomainStatsEnabled != nil {
		req.DomainStatsEnabled = *raw.DomainStatsEnabled
	}
	if raw.DomainStatsRetentionDays != nil {
		if *raw.DomainStatsRetentionDays < 1 || *raw.DomainStatsRetentionDays > 365 {
			writeError(w, http.StatusBadRequest, "domain_stats_retention_days must be between 1 and 365")
			return
		}
		req.DomainStatsRetentionDays = *raw.DomainStatsRetentionDays
	}

	if err := s.store.SaveSystemSettings(&req); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if req.DomainStatsEnabled != prevDomainStatsEnabled && s.ws != nil {
		if nodes, err := s.store.ListNodes(); err == nil {
			ids := make([]int64, 0, len(nodes))
			for _, n := range nodes {
				if s.ws.IsNodeOnline(n.ID) {
					ids = append(ids, n.ID)
				}
			}
			s.ws.PushConfigToNodes(ids)
		}
	}
	effTZ, _ := db.ResolveTimezone(req.Timezone)
	req.EffectiveTimezone = effTZ
	writeJSON(w, http.StatusOK, s.maskSettingsForAPI(&req))
}

func (s *Server) handleBackupDatabase(w http.ResponseWriter, r *http.Request) {
	if !s.maintMu.TryLock() {
		writeError(w, http.StatusConflict, "another database maintenance operation is in progress")
		return
	}
	defer s.maintMu.Unlock()
	tmpDir, err := os.MkdirTemp("", "mihob-backup-*")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to prepare backup directory")
		return
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	dstPath := filepath.Join(tmpDir, "mihob-backup.db")
	if err := s.store.BackupTo(dstPath); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create database backup: "+err.Error())
		return
	}

	f, err := os.Open(dstPath)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to open backup snapshot")
		return
	}
	defer f.Close()

	filename := fmt.Sprintf("mihob-backup-%s.db", time.Now().UTC().Format("20060102-150405"))
	w.Header().Set("Content-Type", "application/x-sqlite3")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	w.Header().Set("Cache-Control", "no-store")
	if info, err := f.Stat(); err == nil {
		w.Header().Set("Content-Length", fmt.Sprintf("%d", info.Size()))
	}
	_, _ = io.Copy(w, f)
}
