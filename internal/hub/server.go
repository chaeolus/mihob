package hub

import (
	"context"
	"encoding/json"
	"errors"
	"html"
	"io/fs"
	"log"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/mihob/mihob/internal/acme"
	"github.com/mihob/mihob/internal/config"
	"github.com/mihob/mihob/internal/crypto"
	"github.com/mihob/mihob/internal/db"
	"github.com/mihob/mihob/internal/model"
	"github.com/mihob/mihob/internal/notify"
	"github.com/mihob/mihob/internal/relay"
	"github.com/mihob/mihob/internal/safenet"
)

type Server struct {
	store           *db.Store
	relay           *relay.Service
	ws              *WSManager
	acme            *acme.Manager
	mihomo          *MihomoReleaseManager
	notify          *notify.Service
	scheduler       *Scheduler
	endpoints       *EndpointResolver
	geodata         *GeoDataManager
	rulesets        *RuleSetManager
	loginLimiter    *loginRateLimiter
	passwordLimiter *loginRateLimiter
	publicLimiter   *ipRateLimiter
	wsFailLimiter   *ipRateLimiter
	maintMu         sync.Mutex
	jwtMu           sync.RWMutex
	jwtSecret       string
	secretKey       []byte
	bgWg            sync.WaitGroup
	webFS           fs.FS
	fileServer      http.Handler
	version         string
	dataDir         string
	configPath      string
	runtimeCfg      *config.HubConfig
}

type Config struct {
	Store         *db.Store
	DataDir       string
	ConfigPath    string
	RuntimeConfig *config.HubConfig
	WebFS         fs.FS
	Version       string
}

func NewServer(cfg Config) (*Server, error) {
	secretKeyPath := ""
	if strings.TrimSpace(cfg.DataDir) != "" {
		secretKeyPath = filepath.Join(cfg.DataDir, "secret.key")
	}
	secretKey, err := crypto.LoadOrCreateSecretKey(secretKeyPath)
	if err != nil {
		return nil, err
	}
	cfg.Store.SetSecretKey(secretKey)
	jwtSecret, err := cfg.Store.GetSetting("jwt_secret")
	if err != nil {
		return nil, err
	}
	acmeMgr := acme.NewManager(cfg.DataDir)
	mihomoMgr := NewMihomoReleaseManager(cfg.Store, cfg.DataDir)
	notifySvc := notify.NewService(cfg.Store)
	if cfg.RuntimeConfig != nil && cfg.RuntimeConfig.Security.AllowPrivateWebhook {
		notifySvc.SetAllowPrivateWebhook(true)
	}
	relaySvc := relay.NewService(cfg.Store)
	wsFailLimiter := newIPRateLimiter(time.Minute, 20)
	wsMgr := NewWSManager(cfg.Store, notifySvc, relaySvc)
	wsMgr.failLimiter = wsFailLimiter
	sched := NewScheduler(cfg.Store, wsMgr, acmeMgr, notifySvc, relaySvc)

	var fileServer http.Handler
	if cfg.WebFS != nil {
		fileServer = http.FileServer(http.FS(cfg.WebFS))
	}

	srv := &Server{
		store:           cfg.Store,
		relay:           relaySvc,
		ws:              wsMgr,
		acme:            acmeMgr,
		mihomo:          mihomoMgr,
		notify:          notifySvc,
		scheduler:       sched,
		endpoints:       NewEndpointResolver(),
		geodata:         NewGeoDataManager(cfg.Store, cfg.DataDir),
		rulesets:        NewRuleSetManager(cfg.Store, mihomoMgr, cfg.DataDir),
		loginLimiter:    newLoginRateLimiter(),
		passwordLimiter: newLoginRateLimiter(),
		publicLimiter:   newIPRateLimiter(time.Minute, 60),
		wsFailLimiter:   wsFailLimiter,
		jwtSecret:       jwtSecret,
		secretKey:       secretKey,
		webFS:           cfg.WebFS,
		fileServer:      fileServer,
		version:         cfg.Version,
		dataDir:         cfg.DataDir,
		configPath:      cfg.ConfigPath,
		runtimeCfg:      cfg.RuntimeConfig,
	}
	sched.SetRetentionDaysProvider(srv.effectiveTrafficRetentionDays)
	return srv, nil
}

func parseEnvBoolTrue(v string) bool {
	return strings.EqualFold(v, "true") || v == "1" || strings.EqualFold(v, "yes")
}

func (s *Server) effectiveTrustProxy() bool {
	if v := strings.TrimSpace(os.Getenv("MIHOB_TRUST_PROXY")); v != "" {
		return parseEnvBoolTrue(v)
	}
	return s.runtimeCfg != nil && s.runtimeCfg.Security.TrustProxy
}

func (s *Server) effectiveAllowPrivateWebhook() bool {
	if v := strings.TrimSpace(os.Getenv("MIHOB_ALLOW_PRIVATE_WEBHOOK")); v != "" {
		return parseEnvBoolTrue(v)
	}
	return s.runtimeCfg != nil && s.runtimeCfg.Security.AllowPrivateWebhook
}

func (s *Server) effectiveTrafficRetentionDays() int {
	if strings.TrimSpace(os.Getenv("MIHOB_TRAFFIC_RETENTION_DAYS")) != "" {
		return trafficRetentionDays()
	}
	if s.runtimeCfg != nil {
		return s.runtimeCfg.Storage.TrafficRetentionDays
	}
	return defaultTrafficRetentionDays
}

func (s *Server) effectiveCORSOrigins() []string {
	if rawEnv := strings.TrimSpace(os.Getenv("MIHOB_CORS_ORIGINS")); rawEnv != "" {
		out := make([]string, 0)
		for item := range strings.SplitSeq(rawEnv, ",") {
			if trimmed := strings.TrimRight(strings.TrimSpace(item), "/"); trimmed != "" {
				out = append(out, trimmed)
			}
		}
		return out
	}
	if s.runtimeCfg != nil && len(s.runtimeCfg.Security.CORSOrigins) > 0 {
		out := make([]string, len(s.runtimeCfg.Security.CORSOrigins))
		copy(out, s.runtimeCfg.Security.CORSOrigins)
		return out
	}
	return []string{}
}

func (s *Server) getJWTSecret() string {
	s.jwtMu.RLock()
	defer s.jwtMu.RUnlock()
	return s.jwtSecret
}

func (s *Server) rotateJWTSecret() (string, error) {
	next := crypto.RandomToken(32)
	if err := s.store.SetSetting("jwt_secret", next); err != nil {
		return "", err
	}
	s.jwtMu.Lock()
	s.jwtSecret = next
	s.jwtMu.Unlock()
	return next, nil
}

func (s *Server) StartBackground(ctx context.Context) {
	s.bgWg.Add(2)
	go func() {
		defer s.bgWg.Done()
		s.notify.Start(ctx)
	}()
	go func() {
		defer s.bgWg.Done()
		s.scheduler.Start(ctx)
	}()
	s.notify.NotifyHubStarted(s.version)
}

func (s *Server) Shutdown() {
	if s.ws != nil {
		s.ws.CloseAll()
	}
	done := make(chan struct{})
	go func() {
		s.bgWg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
	}
}

func gzipSkipStreamMiddleware(next http.Handler) http.Handler {
	compressor := middleware.Compress(5)(next)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		if strings.HasPrefix(p, "/ws/") || strings.HasSuffix(p, "/logs/stream") || strings.Contains(r.Header.Get("Accept"), "text/event-stream") {
			next.ServeHTTP(w, r)
			return
		}
		compressor.ServeHTTP(w, r)
	})
}

func (s *Server) Router() http.Handler {
	r := chi.NewRouter()
	r.Use(trustedRealIPMiddlewareWithFlag(s.effectiveTrustProxy()))
	r.Use(middleware.Recoverer)
	r.Use(securityHeadersMiddleware)
	r.Use(s.corsMiddleware)
	r.Use(gzipSkipStreamMiddleware)

	// ACME HTTP-01 challenge endpoint
	r.Get("/.well-known/acme-challenge/*", s.acme.ServeHTTPChallenge)

	// Public health, Agent WS, Install script
	r.Get("/healthz", func(w http.ResponseWriter, r *http.Request) {
		if s.store != nil {
			if err := s.store.Ping(); err != nil {
				writeJSON(w, http.StatusServiceUnavailable, map[string]any{"status": "error"})
				return
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{"status": "ok"})
	})
	r.Get("/ws/agent", s.ws.HandleAgentWS)
	r.Get("/install/agent.sh", s.handleInstallAgentScript)

	// API routes
	r.Route("/api", func(api chi.Router) {
		api.Use(maxBodyBytesMiddleware(maxAPIRequestBodyBytes))
		api.Post("/auth/login", s.handleLogin)
		// Public subscription info endpoint for the browser subscription page
		api.Get("/public/sub", s.handlePublicSubInfo)
		// Public site branding metadata for login / subscription / initial render
		api.Get("/public/meta", s.handlePublicSiteMeta)
		// Public compiled MRS rule-set hosting for Mihomo clients & nodes
		api.Get("/public/rules/{filename}", s.handleServePublicRuleSetMRS)

		// Protected Admin routes
		api.Group(func(pr chi.Router) {
			pr.Use(s.authMiddleware)

			pr.Get("/auth/me", s.handleMe)
			pr.Post("/auth/password", s.handleChangePassword)
			pr.Post("/auth/username", s.handleChangeUsername)

			pr.Get("/dashboard", s.handleDashboard)
			pr.Get("/dashboard/traffic-series", s.handleDashboardTrafficSeries)
			pr.Get("/dashboard/traffic-breakdown", s.handleDashboardTrafficBreakdown)
			pr.Get("/dashboard/traffic-domains", s.handleDashboardTrafficDomains)

			// Nodes
			pr.Get("/nodes", s.handleListNodes)
			pr.Post("/nodes", s.handleCreateNode)
			pr.Put("/nodes/reorder", s.handleReorderNodes)
			pr.Get("/nodes/{id}", s.handleGetNode)
			pr.Put("/nodes/{id}", s.handleUpdateNode)
			pr.Patch("/nodes/{id}/enabled", s.handleSetNodeEnabled)
			pr.Delete("/nodes/{id}", s.handleDeleteNode)
			pr.Post("/nodes/{id}/reset-traffic", s.handleResetNodeTraffic)
			pr.Post("/nodes/{id}/regenerate-token", s.handleRegenerateNodeToken)
			pr.Post("/nodes/{id}/push-config", s.handlePushNodeConfig)
			pr.Post("/nodes/{id}/restart", s.handleRestartNode)
			pr.Post("/nodes/{id}/outbounds/test", s.handleTestNodeOutbounds)
			pr.Get("/nodes/{id}/connections", s.handleGetNodeConnections)
			pr.Delete("/nodes/{id}/connections", s.handleCloseNodeConnection)
			pr.Delete("/nodes/{id}/connections/{connID}", s.handleCloseNodeConnection)
			pr.Get("/nodes/{id}/kernel", s.handleGetNodeKernelInfo)
			pr.Get("/nodes/{id}/logs/stream", s.handleStreamNodeLogs)
			pr.Get("/nodes/{id}/install", s.handleNodeInstallCommands)
			pr.Get("/mihomo/latest", s.handleLatestMihomo)

			// Inbounds
			pr.Get("/inbounds", s.handleListAllInbounds)
			pr.Get("/nodes/{id}/inbounds", s.handleListInbounds)
			pr.Post("/nodes/{id}/inbounds", s.handleCreateInbound)
			pr.Post("/nodes/{id}/inbounds/preview", s.handlePreviewInbound)
			pr.Put("/nodes/{id}/inbounds/reorder", s.handleReorderInbounds)
			pr.Put("/inbounds/{id}", s.handleUpdateInbound)
			pr.Patch("/inbounds/{id}/enabled", s.handleSetInboundEnabled)
			pr.Delete("/inbounds/{id}", s.handleDeleteInbound)
			pr.Post("/tools/keygen", s.handleKeygen)
			pr.Post("/tools/warp-register", s.handleWARPRegister)
			pr.Post("/tools/cf-endpoints/test", s.handleTestClientEndpointAPI)
			pr.Post("/tools/fetch-theme", s.handleFetchThemeURL)
			pr.Post("/cloudflare/inspect", s.handleCloudflareInspect)
			pr.Post("/cloudflare/tunnels/provision", s.handleCloudflareProvisionTunnel)

			// Relay Pools & Routes
			pr.Get("/relay-pools", s.handleListRelayPools)
			pr.Post("/relay-pools", s.handleCreateRelayPool)
			pr.Put("/relay-pools/reorder", s.handleReorderRelayPools)
			pr.Put("/relay-pools/{id}", s.handleUpdateRelayPool)
			pr.Patch("/relay-pools/{id}/enabled", s.handleSetRelayPoolEnabled)
			pr.Post("/relay-pools/{id}/reset-traffic", s.handleResetRelayPoolTraffic)
			pr.Delete("/relay-pools/{id}", s.handleDeleteRelayPool)

			pr.Get("/relay-providers", s.handleListRelayProviders)
			pr.Post("/relay-providers", s.handleCreateRelayProvider)
			pr.Put("/relay-providers/reorder", s.handleReorderRelayProviders)
			pr.Put("/relay-providers/{id}", s.handleUpdateRelayProvider)
			pr.Patch("/relay-providers/{id}/enabled", s.handleSetRelayProviderEnabled)
			pr.Post("/relay-providers/{id}/sync", s.handleSyncRelayProvider)
			pr.Delete("/relay-providers/{id}", s.handleDeleteRelayProvider)

			pr.Get("/relay-routes", s.handleListRelayRoutes)
			pr.Post("/relay-routes", s.handleCreateRelayRoute)
			pr.Put("/relay-routes/reorder", s.handleReorderRelayRoutes)
			pr.Put("/relay-routes/{id}", s.handleUpdateRelayRoute)
			pr.Patch("/relay-routes/{id}/enabled", s.handleSetRelayRouteEnabled)
			pr.Post("/relay-routes/{id}/reset-traffic", s.handleResetRelayRouteTraffic)
			pr.Delete("/relay-routes/{id}", s.handleDeleteRelayRoute)

			// Certificates
			pr.Get("/certificates", s.handleListCertificates)
			pr.Post("/certificates", s.handleCreateCertificate)
			pr.Put("/certificates/reorder", s.handleReorderCertificates)
			pr.Post("/certificates/{id}/renew", s.handleRenewCertificate)
			pr.Delete("/certificates/{id}", s.handleDeleteCertificate)

			// Users
			pr.Get("/users", s.handleListUsers)
			pr.Post("/users", s.handleCreateUser)
			pr.Put("/users/reorder", s.handleReorderUsers)
			pr.Put("/users/{id}", s.handleUpdateUser)
			pr.Patch("/users/{id}/enabled", s.handleSetUserEnabled)
			pr.Delete("/users/{id}", s.handleDeleteUser)
			pr.Post("/users/{id}/reset-traffic", s.handleResetUserTraffic)
			pr.Post("/users/{id}/rotate-token", s.handleRotateUserToken)

			// Templates
			pr.Get("/templates", s.handleListTemplates)
			pr.Post("/templates", s.handleCreateTemplate)
			pr.Put("/templates/{id}", s.handleUpdateTemplate)
			pr.Delete("/templates/{id}", s.handleDeleteTemplate)
			pr.Post("/templates/preview", s.handlePreviewTemplate)
			pr.Post("/templates/preview-server", s.handlePreviewServerConfig)

			// GeoData & Custom MRS Rule Sets
			pr.Get("/geodata/status", s.handleGetGeoDataStatus)
			pr.Post("/geodata/update", s.handleUpdateGeoData)
			pr.Get("/geodata/tags", s.handleSearchGeoDataTags)
			pr.Get("/rulesets", s.handleListRuleSets)
			pr.Post("/rulesets", s.handleCreateRuleSet)
			pr.Put("/rulesets/{id}", s.handleUpdateRuleSet)
			pr.Post("/rulesets/{id}/compile", s.handleCompileRuleSet)
			pr.Delete("/rulesets/{id}", s.handleDeleteRuleSet)

			// Settings
			pr.Get("/settings", s.handleGetSettings)
			pr.Put("/settings", s.handleUpdateSettings)
			pr.Get("/settings/backup", s.handleBackupDatabase)
			pr.Get("/settings/database/stats", s.handleGetDatabaseStats)
			pr.Post("/settings/database/vacuum", s.handleVacuumDatabase)
			pr.Post("/settings/database/cleanup", s.handleCleanupDatabase)

			// Notifications
			pr.Get("/notifications/channels", s.handleListNotificationChannels)
			pr.Post("/notifications/channels", s.handleCreateNotificationChannel)
			pr.Put("/notifications/channels/{id}", s.handleUpdateNotificationChannel)
			pr.Delete("/notifications/channels/{id}", s.handleDeleteNotificationChannel)
			pr.Post("/notifications/channels/{id}/test", s.handleTestNotificationChannel)
			pr.Post("/notifications/test-url", s.handleTestNotificationURL)

			pr.Get("/notifications/rules", s.handleGetNotificationRules)
			pr.Put("/notifications/rules", s.handleUpdateNotificationRules)

			pr.Get("/notifications/schedules", s.handleListNotificationSchedules)
			pr.Post("/notifications/schedules", s.handleCreateNotificationSchedule)
			pr.Put("/notifications/schedules/{id}", s.handleUpdateNotificationSchedule)
			pr.Delete("/notifications/schedules/{id}", s.handleDeleteNotificationSchedule)
			pr.Post("/notifications/schedules/{id}/run", s.handleRunNotificationSchedule)

			pr.Get("/notifications/logs", s.handleListNotificationLogs)
			pr.Delete("/notifications/logs", s.handleClearNotificationLogs)
		})
	})

	// Dynamic subscription path handler + Embedded React SPA fallback
	r.NotFound(s.handleFallback)
	return r
}

func (s *Server) handleFallback(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/") {
		writeError(w, http.StatusNotFound, "endpoint not found")
		return
	}

	// Fast-path static assets without hitting subscription path lookup.
	if strings.HasPrefix(r.URL.Path, "/assets/") {
		if s.webFS != nil {
			s.serveSPA(w, r)
			return
		}
		http.NotFound(w, r)
		return
	}

	// Check dynamic subscription route: /{sub_path}/{token}
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		if token, ok := s.matchSubscriptionPath(r.URL.Path); ok {
			if isBrowserHTMLRequest(r) && s.webFS != nil {
				s.serveSPAIndex(w, r)
				return
			}
			if !s.publicLimiter.Allow(clientIPKey(r), time.Now()) {
				writeError(w, http.StatusTooManyRequests, "too many requests")
				return
			}
			s.serveSubscriptionYAML(w, r, token)
			return
		}
	}

	if s.webFS != nil {
		s.serveSPA(w, r)
		return
	}
	http.NotFound(w, r)
}

func (s *Server) serveSPA(w http.ResponseWriter, r *http.Request) {
	clean := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	if clean == "" || clean == "." || clean == "index.html" {
		s.serveSPAIndex(w, r)
		return
	}
	if f, err := s.webFS.Open(clean); err == nil {
		stat, _ := f.Stat()
		_ = f.Close()
		if stat != nil && !stat.IsDir() {
			if strings.HasPrefix(clean, "assets/") {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			}
			if s.fileServer != nil {
				s.fileServer.ServeHTTP(w, r)
			} else {
				http.FileServer(http.FS(s.webFS)).ServeHTTP(w, r)
			}
			return
		}
	}
	s.serveSPAIndex(w, r)
}

func (s *Server) serveSPAIndex(w http.ResponseWriter, r *http.Request) {
	b, err := fs.ReadFile(s.webFS, "index.html")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	doc := string(b)
	siteTitle := "Console"
	siteDesc := ""
	if st, err := s.store.GetSystemSettings(); err == nil && st != nil {
		if t := strings.TrimSpace(st.SiteTitle); t != "" {
			siteTitle = t
		}
		siteDesc = strings.TrimSpace(st.SiteDescription)
	}
	if start := strings.Index(doc, "<title>"); start >= 0 {
		if end := strings.Index(doc[start:], "</title>"); end >= 0 {
			doc = doc[:start] + "<title>" + html.EscapeString(siteTitle) + "</title>" + doc[start+end+len("</title>"):]
		}
	}
	for _, descPlaceholder := range []string{
		`<meta name="description" content="" />`,
		`<meta name="description" content="">`,
	} {
		if strings.Contains(doc, descPlaceholder) {
			if siteDesc != "" {
				doc = strings.Replace(doc, descPlaceholder, `<meta name="description" content="`+html.EscapeString(siteDesc)+`" />`, 1)
			} else {
				doc = strings.Replace(doc, descPlaceholder, "", 1)
			}
			break
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write([]byte(doc))
}

type ctxKey string

const adminClaimsKey ctxKey = "admin_claims"

func (s *Server) authMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authHeader := r.Header.Get("Authorization")
		if !strings.HasPrefix(authHeader, "Bearer ") {
			writeError(w, http.StatusUnauthorized, "missing authorization token")
			return
		}
		tok := strings.TrimPrefix(authHeader, "Bearer ")
		claims, err := crypto.VerifyAdminJWT(s.getJWTSecret(), tok)
		if err != nil {
			writeError(w, http.StatusUnauthorized, "invalid or expired token")
			return
		}
		ctx := context.WithValue(r.Context(), adminClaimsKey, claims)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func getAdminClaims(r *http.Request) *crypto.AdminClaims {
	if v := r.Context().Value(adminClaimsKey); v != nil {
		if c, ok := v.(*crypto.AdminClaims); ok {
			return c
		}
	}
	return nil
}

func (s *Server) isAllowedCORSOrigin(origin string, r *http.Request) bool {
	origin = strings.TrimRight(strings.TrimSpace(origin), "/")
	if origin == "" {
		return false
	}
	// Check explicit env / config.yaml allowlist first (supports "*" if explicitly opted in)
	for _, item := range s.effectiveCORSOrigins() {
		if item == "*" || strings.EqualFold(item, origin) {
			return true
		}
	}
	// Allow same-origin requests matching request Host
	if u, err := url.Parse(origin); err == nil && (u.Scheme == "http" || u.Scheme == "https") {
		if strings.EqualFold(u.Host, r.Host) {
			return true
		}
	}
	// Allow configured hub_public_url origin
	if st, err := s.store.GetSystemSettings(); err == nil && strings.TrimSpace(st.HubPublicURL) != "" {
		if pub, err := url.Parse(strings.TrimSpace(st.HubPublicURL)); err == nil && pub.Host != "" {
			pubOrigin := strings.ToLower(pub.Scheme + "://" + pub.Host)
			if strings.EqualFold(pubOrigin, origin) {
				return true
			}
		}
	}
	return false
}

func (s *Server) corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin != "" && s.isAllowedCORSOrigin(origin, r) {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Add("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, X-Node-Token")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(data); err != nil {
		log.Printf("[http] encode json error: %v", err)
	}
}

func httpErrorCode(status int) string {
	switch status {
	case http.StatusBadRequest:
		return "bad_request"
	case http.StatusUnauthorized:
		return "unauthorized"
	case http.StatusForbidden:
		return "forbidden"
	case http.StatusNotFound:
		return "not_found"
	case http.StatusConflict:
		return "conflict"
	case http.StatusTooManyRequests:
		return "rate_limited"
	case http.StatusServiceUnavailable:
		return "service_unavailable"
	default:
		if status >= 500 {
			return "internal_error"
		}
		return "error"
	}
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{
		"code":  httpErrorCode(status),
		"error": msg,
	})
}

func writeInternalError(w http.ResponseWriter, op string, err error) {
	slog.Error("internal api error", "op", op, "err", err)
	writeError(w, http.StatusInternalServerError, "internal server error")
}

func decodeJSON(r *http.Request, dst any) error {
	dec := json.NewDecoder(r.Body)
	return dec.Decode(dst)
}

func validateHubPublicURL(raw string) error {
	if raw == "" {
		return nil
	}
	if strings.ContainsAny(raw, " \t\r\n'\"`$\\;") {
		return errors.New("invalid hub_public_url: contains forbidden characters")
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil {
		return errors.New("invalid hub_public_url: must be a valid http/https URL")
	}
	return nil
}

func validateAgentImage(raw string) error {
	if raw == "" {
		return nil
	}
	if len(raw) > 256 || strings.Contains(raw, "..") || strings.ContainsAny(raw, " \t\r\n'\"`$\\;|&()<>") {
		return errors.New("invalid agent_image reference")
	}
	for _, r := range raw {
		if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') &&
			r != '.' && r != '_' && r != '/' && r != ':' && r != '@' && r != '-' {
			return errors.New("invalid agent_image reference")
		}
	}
	return nil
}

func sanitizeRequestHost(host string) string {
	h := strings.TrimSpace(host)
	if h == "" || strings.ContainsAny(h, " \t\r\n'\"`$\\;/") {
		return "localhost"
	}
	return h
}

func (s *Server) resolvePublicURL(r *http.Request) string {
	if st, err := s.store.GetSystemSettings(); err == nil && strings.TrimSpace(st.HubPublicURL) != "" {
		return strings.TrimRight(strings.TrimSpace(st.HubPublicURL), "/")
	}
	scheme := "http"
	if r.TLS != nil || (s.effectiveTrustProxy() && strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")) {
		scheme = "https"
	}
	return scheme + "://" + sanitizeRequestHost(r.Host)
}

func validateExternalHTTPURL(rawURL string) (*url.URL, error) {
	return safenet.ValidateHTTPURL(rawURL, false)
}

func newSafeOutboundHTTPClient() *http.Client {
	return safenet.NewHTTPClient(10*time.Second, 5)
}

func (s *Server) handlePublicSiteMeta(w http.ResponseWriter, r *http.Request) {
	resp := model.PublicSiteMeta{}
	if st, err := s.store.GetSystemSettings(); err == nil && st != nil {
		resp.SiteTitle = st.SiteTitle
		resp.SiteDescription = st.SiteDescription
	}
	writeJSON(w, http.StatusOK, resp)
}
