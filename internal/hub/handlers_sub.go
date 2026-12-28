package hub

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/mihob/mihob/internal/mihomogen"
	"github.com/mihob/mihob/internal/model"
	"github.com/mihob/mihob/internal/relay"
)

// --- Public Subscription Path Matching & Endpoints ---

var subPathPattern = regexp.MustCompile(`^[a-zA-Z0-9._-]+(?:/[a-zA-Z0-9._-]+)*$`)

var reservedFirstSegments = map[string]bool{
	"api":           true,
	"ws":            true,
	"assets":        true,
	"install":       true,
	"healthz":       true,
	"login":         true,
	"traffic":       true,
	"nodes":         true,
	"relays":        true,
	"certificates":  true,
	"users":         true,
	"templates":     true,
	"notifications": true,
	"settings":      true,
	".well-known":   true,
}

func normalizeSubPath(raw string) (string, error) {
	cleaned := strings.TrimSpace(raw)
	cleaned = strings.Trim(cleaned, "/")
	if cleaned == "" {
		return "sub", nil
	}
	for strings.Contains(cleaned, "//") {
		cleaned = strings.ReplaceAll(cleaned, "//", "/")
	}
	if strings.Contains(cleaned, "..") || !subPathPattern.MatchString(cleaned) {
		return "", errors.New("sub_path may only contain letters, numbers, '.', '_', '-', and '/'")
	}
	first := strings.ToLower(strings.Split(cleaned, "/")[0])
	if reservedFirstSegments[first] {
		return "", fmt.Errorf("sub_path prefix %q conflicts with a reserved Hub route", first)
	}
	return cleaned, nil
}

func (s *Server) currentSubPath() string {
	if st, err := s.store.GetSystemSettings(); err == nil {
		if norm, err := normalizeSubPath(st.SubPath); err == nil {
			return norm
		}
	}
	return "sub"
}

func (s *Server) matchSubscriptionPath(urlPath string) (string, bool) {
	trimmed := strings.Trim(urlPath, "/")
	subPath := s.currentSubPath()
	prefix := subPath + "/"
	if !strings.HasPrefix(trimmed, prefix) {
		return "", false
	}
	token := strings.TrimPrefix(trimmed, prefix)
	if token == "" || strings.Contains(token, "/") {
		return "", false
	}
	return token, true
}

func isBrowserHTMLRequest(r *http.Request) bool {
	q := r.URL.Query()
	if q.Get("raw") != "" || q.Get("download") != "" || q.Get("flag") != "" {
		return false
	}
	ua := strings.ToLower(r.UserAgent())
	clientHints := []string{
		"clash", "mihomo", "stash", "flclash", "shadowrocket",
		"v2ray", "sing-box", "quantumult", "surge", "loon",
		"curl", "wget", "go-http-client", "python", "httpie", "okhttp",
	}
	for _, h := range clientHints {
		if strings.Contains(ua, h) {
			return false
		}
	}
	accept := strings.ToLower(r.Header.Get("Accept"))
	return strings.Contains(accept, "text/html")
}

func computeUserStatus(u *model.User, now time.Time) string {
	if !u.Enabled {
		return "disabled"
	}
	if u.ExpireAt != nil && now.After(*u.ExpireAt) {
		return "expired"
	}
	if u.TrafficLimit > 0 && u.TrafficUsed >= u.TrafficLimit {
		return "exhausted"
	}
	if u.ExpireAt != nil && u.ExpireAt.Sub(now) <= 7*24*time.Hour {
		return "expiring"
	}
	return "active"
}

func (s *Server) handlePublicSubInfo(w http.ResponseWriter, r *http.Request) {
	if !s.publicLimiter.Allow(clientIPKey(r), time.Now()) {
		writeError(w, http.StatusTooManyRequests, "too many requests")
		return
	}
	rawPath := strings.TrimSpace(r.URL.Query().Get("path"))
	token, ok := s.matchSubscriptionPath(rawPath)
	if !ok {
		writeError(w, http.StatusNotFound, "subscription not found")
		return
	}
	u, err := s.store.GetUserBySubTokenRaw(token)
	if err != nil {
		writeError(w, http.StatusNotFound, "subscription not found")
		return
	}

	now := time.Now().UTC()
	status := computeUserStatus(u, now)

	allNodes, _ := s.store.ListNodes()
	allInbounds, _ := s.store.ListAllInbounds()
	inboundsByNode := make(map[int64][]model.Inbound, len(allNodes))
	for i := range allInbounds {
		inboundsByNode[allInbounds[i].NodeID] = append(inboundsByNode[allInbounds[i].NodeID], allInbounds[i])
	}
	allPools, _ := s.store.ListRelayPools()
	allProviders, _ := s.store.ListRelayProvidersRaw()
	allRoutes, _ := s.store.ListRelayRoutes()
	relayIdx := relay.BuildClusterIndex(relay.ClusterState{
		Nodes:     allNodes,
		Pools:     allPools,
		Providers: allProviders,
		Routes:    allRoutes,
	})
	compiledPolicy := u.AccessPolicy.Compile()

	nodesOut := make([]model.PublicSubNode, 0, len(allNodes))
	for i := range allNodes {
		n := &allNodes[i]
		if !n.IsActive(now) || !compiledPolicy.MatchNode(n) {
			continue
		}
		ins := inboundsByNode[n.ID]
		protoSeen := make(map[string]bool)
		protos := make([]string, 0, len(ins))
		for j := range ins {
			inb := &ins[j]
			if !inb.Enabled || !compiledPolicy.MatchInbound(inb) || protoSeen[inb.Protocol] {
				continue
			}
			hasClientEndpointOverride := strings.TrimSpace(inb.Settings.ClientServer) != "" || len(inb.Settings.ClientEndpointAPIs) > 0
			if inb.Settings.RelayOnly || (mihomogen.IsLoopbackListen(inb.Listen) && !hasClientEndpointOverride) {
				hasAccessibleRelay := false
				for _, entry := range relay.PlanClientEntriesWithIndex(n, inb, n.Name, relayIdx, now) {
					if compiledPolicy.MatchRouteTags(entry.RouteTags) {
						hasAccessibleRelay = true
						break
					}
				}
				if !hasAccessibleRelay {
					continue
				}
			}
			protoSeen[inb.Protocol] = true
			protos = append(protos, inb.Protocol)
		}
		if len(protos) == 0 {
			continue
		}
		rt := s.ws.GetRuntime(n.ID)
		nodesOut = append(nodesOut, model.PublicSubNode{
			Name:      n.Name,
			Online:    rt.Online,
			Protocols: protos,
		})
	}

	subURL := fmt.Sprintf("%s/%s/%s", s.resolvePublicURL(r), s.currentSubPath(), u.SubToken)
	info := model.PublicSubInfo{
		Username:          u.Username,
		DisplayName:       u.DisplayName(),
		Enabled:           u.Enabled,
		Status:            status,
		TrafficLimit:      u.TrafficLimit,
		TrafficUsed:       u.TrafficUsed,
		UploadUsed:        u.UploadUsed,
		DownloadUsed:      u.DownloadUsed,
		TrafficResetCycle: u.TrafficResetCycle,
		TrafficResetDay:   u.TrafficResetDay,
		ExpireAt:          u.ExpireAt,
		SubURL:            subURL,
		DownloadURL:       subURL + "?download=1",
		RawURL:            subURL + "?raw=1",
		Nodes:             nodesOut,
	}

	if u.IsActive(now) {
		if tmpl, err := s.resolveUserTemplate(u); err == nil {
			if rendered, err := s.renderSubscriptionForUserWithData(r.Context(), u, tmpl.Content, allNodes, inboundsByNode, allPools, allProviders, allRoutes); err == nil {
				info.YAML = rendered
			}
		}
	}

	writeJSON(w, http.StatusOK, info)
}

func (s *Server) serveSubscriptionYAML(w http.ResponseWriter, r *http.Request, token string) {
	if token == "" {
		http.Error(w, "missing token", http.StatusNotFound)
		return
	}
	u, err := s.store.GetUserBySubTokenRaw(token)
	if err != nil {
		http.Error(w, "subscription not found", http.StatusNotFound)
		return
	}
	if !u.IsActive(time.Now().UTC()) {
		http.Error(w, "subscription expired, disabled, or quota exceeded", http.StatusForbidden)
		return
	}
	tmpl, err := s.resolveUserTemplate(u)
	if err != nil {
		http.Error(w, "template error: "+err.Error(), http.StatusInternalServerError)
		return
	}
	rendered, err := s.renderSubscriptionForUser(r.Context(), u, tmpl.Content)
	if err != nil {
		http.Error(w, "render error: "+err.Error(), http.StatusInternalServerError)
		return
	}

	var expireUnix int64
	if u.ExpireAt != nil {
		expireUnix = u.ExpireAt.Unix()
	}
	userinfo := fmt.Sprintf("upload=%d; download=%d; total=%d; expire=%d",
		u.UploadUsed, u.DownloadUsed, u.TrafficLimit, expireUnix)

	w.Header().Set("Content-Type", "text/yaml; charset=utf-8")
	w.Header().Set("Subscription-Userinfo", userinfo)
	w.Header().Set("Profile-Update-Interval", "12")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="mihob-%s.yaml"`, sanitizeDownloadFilename(u.Username)))
	_, _ = w.Write([]byte(rendered))
}

func sanitizeDownloadFilename(raw string) string {
	var b strings.Builder
	for _, r := range raw {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	res := strings.Trim(b.String(), "._-")
	if res == "" {
		return "user"
	}
	return res
}

func (s *Server) resolveUserTemplate(u *model.User) (*model.Template, error) {
	if u.TemplateID != nil {
		if t, err := s.store.GetTemplate(*u.TemplateID); err == nil && t.Kind == model.TemplateKindClient {
			return t, nil
		}
	}
	return s.store.GetDefaultTemplate()
}

func (s *Server) renderSubscriptionForUser(ctx context.Context, u *model.User, templateYAML string) (string, error) {
	allNodes, err := s.store.ListNodes()
	if err != nil {
		return "", err
	}
	allInbounds, err := s.store.ListAllInbounds()
	if err != nil {
		return "", err
	}
	inboundsByNode := make(map[int64][]model.Inbound, len(allNodes))
	for i := range allInbounds {
		inboundsByNode[allInbounds[i].NodeID] = append(inboundsByNode[allInbounds[i].NodeID], allInbounds[i])
	}
	allPools, _ := s.store.ListRelayPools()
	allProviders, _ := s.store.ListRelayProvidersRaw()
	allRoutes, _ := s.store.ListRelayRoutes()
	return s.renderSubscriptionForUserWithData(ctx, u, templateYAML, allNodes, inboundsByNode, allPools, allProviders, allRoutes)
}

func (s *Server) renderSubscriptionForUserWithData(
	ctx context.Context,
	u *model.User,
	templateYAML string,
	allNodes []model.Node,
	inboundsByNode map[int64][]model.Inbound,
	allPools []model.RelayPool,
	allProviders []model.RelayProvider,
	allRoutes []model.RelayRoute,
) (string, error) {
	certsList, err := s.store.ListCertificates()
	if err != nil {
		return "", err
	}
	certsMap := make(map[int64]*model.Certificate, len(certsList))
	for i := range certsList {
		certsMap[certsList[i].ID] = &certsList[i]
	}

	compiledPolicy := u.AccessPolicy.Compile()
	nodesWithInbounds := make([]mihomogen.NodeWithInbounds, 0, len(allNodes))
	for i := range allNodes {
		n := &allNodes[i]
		if !compiledPolicy.MatchNode(n) {
			continue
		}
		ins := inboundsByNode[n.ID]
		filtered := make([]model.Inbound, 0, len(ins))
		for j := range ins {
			if compiledPolicy.MatchInbound(&ins[j]) {
				filtered = append(filtered, ins[j])
			}
		}
		if len(filtered) == 0 {
			continue
		}
		nodesWithInbounds = append(nodesWithInbounds, mihomogen.NodeWithInbounds{

			Node:     *n,
			Inbounds: filtered,
		})
	}
	resolved := s.endpoints.ResolveForInbounds(ctx, nodesWithInbounds)
	rendered, err := mihomogen.RenderUserSubscriptionComplete(u, nodesWithInbounds, allNodes, allPools, allProviders, allRoutes, certsMap, templateYAML, resolved)
	if err != nil {
		return "", err
	}
	return rendered, nil
}
