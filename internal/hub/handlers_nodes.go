package hub

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/mihob/mihob/internal/crypto"
	"github.com/mihob/mihob/internal/mihomogen"
	"github.com/mihob/mihob/internal/model"
)

//go:embed scripts/install-agent.sh
var agentInstallScript string

func shellSingleQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func yamlDoubleQuote(s string) string {
	cleaned := strings.NewReplacer("\r", "", "\n", "").Replace(s)
	return strconv.Quote(cleaned)
}

func parseIDParam(r *http.Request, key string) (int64, error) {
	return strconv.ParseInt(chi.URLParam(r, key), 10, 64)
}

func (s *Server) handleListNodes(w http.ResponseWriter, r *http.Request) {
	nodes, err := s.store.ListNodes()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	for i := range nodes {
		s.ws.EnrichNode(&nodes[i])
	}
	writeJSON(w, http.StatusOK, nodes)
}

func (s *Server) handleReorderNodes(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IDs []int64 `json:"ids"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if err := s.store.ReorderNodes(req.IDs); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleGetNode(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid node id")
		return
	}
	node, err := s.store.GetNode(id)
	if err != nil {
		writeError(w, http.StatusNotFound, "node not found")
		return
	}
	s.ws.EnrichNode(node)
	writeJSON(w, http.StatusOK, node)
}

func (s *Server) handleCreateNode(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name               string                    `json:"name"`
		Host               string                    `json:"host"`
		Tags               []string                  `json:"tags"`
		Enabled            *bool                     `json:"enabled"`
		TrafficLimit       int64                     `json:"traffic_limit"`
		TrafficSource      string                    `json:"traffic_source"`
		TrafficBillingMode string                    `json:"traffic_billing_mode"`
		TrafficInterface   string                    `json:"traffic_interface"`
		TrafficMultiplier  float64                   `json:"traffic_multiplier"`
		ResetDay           int                       `json:"reset_day"`
		ExpireAt           *time.Time                `json:"expire_at"`
		BillingCycle       string                    `json:"billing_cycle"`
		AutoRenew          bool                      `json:"auto_renew"`
		Remark             string                    `json:"remark"`
		ServerTemplateID   *int64                    `json:"server_template_id"`
		ServerLogLevel     string                    `json:"server_log_level"`
		ServerIPv6         *bool                     `json:"server_ipv6"`
		OutboundConfig     *model.NodeOutboundConfig `json:"outbound_config"`
		ExtraServerYAML    string                    `json:"extra_server_yaml"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if strings.TrimSpace(req.Name) == "" || strings.TrimSpace(req.Host) == "" {
		writeError(w, http.StatusBadRequest, "节点名称与主机地址不能为空")
		return
	}
	req.ServerLogLevel = strings.TrimSpace(req.ServerLogLevel)
	if !model.IsValidServerLogLevel(req.ServerLogLevel) {
		writeError(w, http.StatusBadRequest, "无效的日志级别")
		return
	}
	if req.ServerTemplateID != nil {
		t, err := s.store.GetTemplate(*req.ServerTemplateID)
		if err != nil || t.Kind != model.TemplateKindServer {
			writeError(w, http.StatusBadRequest, "指定的节点服务端模板不存在")
			return
		}
	}
	var outboundCfg model.NodeOutboundConfig
	if req.OutboundConfig != nil {
		outboundCfg = *req.OutboundConfig
	}
	outboundCfg.Normalize()
	if err := outboundCfg.Validate(); err != nil {
		writeError(w, http.StatusBadRequest, "节点出站配置无效: "+err.Error())
		return
	}
	if err := mihomogen.ValidateServerTemplateDirectives(req.ExtraServerYAML); err != nil {
		writeError(w, http.StatusBadRequest, "节点附加 YAML 无效: "+err.Error())
		return
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	node := &model.Node{
		Name:               strings.TrimSpace(req.Name),
		Host:               strings.TrimSpace(req.Host),
		Tags:               model.NormalizeTags(req.Tags),
		Enabled:            enabled,
		TrafficLimit:       req.TrafficLimit,
		TrafficBillingMode: model.NormalizeTrafficBillingMode(req.TrafficBillingMode),
		TrafficMultiplier:  req.TrafficMultiplier,
		ResetDay:           req.ResetDay,
		ExpireAt:           req.ExpireAt,
		BillingCycle:       strings.TrimSpace(req.BillingCycle),
		AutoRenew:          req.AutoRenew,
		TrafficSource:      model.NormalizeTrafficSource(req.TrafficSource),
		TrafficInterface:   strings.TrimSpace(req.TrafficInterface),
		Remark:             strings.TrimSpace(req.Remark),
		ServerTemplateID:   req.ServerTemplateID,
		ServerLogLevel:     req.ServerLogLevel,
		ServerIPv6:         req.ServerIPv6,
		OutboundConfig:     outboundCfg,
		ExtraServerYAML:    req.ExtraServerYAML,
	}
	if err := s.store.CreateNode(node); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.ws.PushConfigToNodes([]int64{node.ID})
	writeJSON(w, http.StatusCreated, node)
}

func (s *Server) handleUpdateNode(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid node id")
		return
	}
	existing, err := s.store.GetNode(id)
	if err != nil {
		writeError(w, http.StatusNotFound, "node not found")
		return
	}
	var req struct {
		Name               string                    `json:"name"`
		Host               string                    `json:"host"`
		Tags               []string                  `json:"tags"`
		Enabled            *bool                     `json:"enabled"`
		TrafficLimit       int64                     `json:"traffic_limit"`
		TrafficUsed        *int64                    `json:"traffic_used"`
		TrafficSource      string                    `json:"traffic_source"`
		TrafficBillingMode string                    `json:"traffic_billing_mode"`
		TrafficInterface   string                    `json:"traffic_interface"`
		TrafficMultiplier  float64                   `json:"traffic_multiplier"`
		ResetDay           int                       `json:"reset_day"`
		ExpireAt           *time.Time                `json:"expire_at"`
		BillingCycle       string                    `json:"billing_cycle"`
		AutoRenew          bool                      `json:"auto_renew"`
		Remark             string                    `json:"remark"`
		ServerTemplateID   *int64                    `json:"server_template_id"`
		ServerLogLevel     string                    `json:"server_log_level"`
		ServerIPv6         *bool                     `json:"server_ipv6"`
		OutboundConfig     *model.NodeOutboundConfig `json:"outbound_config"`
		ExtraServerYAML    string                    `json:"extra_server_yaml"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	req.ServerLogLevel = strings.TrimSpace(req.ServerLogLevel)
	if !model.IsValidServerLogLevel(req.ServerLogLevel) {
		writeError(w, http.StatusBadRequest, "无效的日志级别")
		return
	}
	if req.ServerTemplateID != nil {
		t, err := s.store.GetTemplate(*req.ServerTemplateID)
		if err != nil || t.Kind != model.TemplateKindServer {
			writeError(w, http.StatusBadRequest, "指定的节点服务端模板不存在")
			return
		}
	}
	if req.OutboundConfig != nil {
		req.OutboundConfig.Normalize()
		if err := req.OutboundConfig.Validate(); err != nil {
			writeError(w, http.StatusBadRequest, "节点出站配置无效: "+err.Error())
			return
		}
	}
	if err := mihomogen.ValidateServerTemplateDirectives(req.ExtraServerYAML); err != nil {
		writeError(w, http.StatusBadRequest, "节点附加 YAML 无效: "+err.Error())
		return
	}
	var prevTargets []int64
	if _, g, err := s.ws.BuildServerGenOptions(); err == nil && g != nil {
		prevTargets = append(prevTargets, g.TargetsByNode[existing.ID]...)
		prevTargets = append(prevTargets, g.ReferrersByNode[existing.ID]...)
	}
	if strings.TrimSpace(req.Name) != "" {
		existing.Name = strings.TrimSpace(req.Name)
	}
	if strings.TrimSpace(req.Host) != "" {
		existing.Host = strings.TrimSpace(req.Host)
	}
	if req.Tags != nil {
		existing.Tags = model.NormalizeTags(req.Tags)
	}
	if req.Enabled != nil {
		existing.Enabled = *req.Enabled
	}
	existing.TrafficLimit = req.TrafficLimit
	if strings.TrimSpace(req.TrafficSource) != "" {
		existing.TrafficSource = model.NormalizeTrafficSource(req.TrafficSource)
	}
	if strings.TrimSpace(req.TrafficBillingMode) != "" {
		existing.TrafficBillingMode = model.NormalizeTrafficBillingMode(req.TrafficBillingMode)
	}
	existing.TrafficInterface = strings.TrimSpace(req.TrafficInterface)
	existing.TrafficMultiplier = req.TrafficMultiplier
	existing.ResetDay = req.ResetDay
	existing.ExpireAt = req.ExpireAt
	existing.BillingCycle = strings.TrimSpace(req.BillingCycle)
	existing.AutoRenew = req.AutoRenew
	existing.Remark = strings.TrimSpace(req.Remark)
	existing.ServerTemplateID = req.ServerTemplateID
	existing.ServerLogLevel = req.ServerLogLevel
	existing.ServerIPv6 = req.ServerIPv6
	if req.OutboundConfig != nil {
		existing.OutboundConfig = *req.OutboundConfig
	}
	existing.ExtraServerYAML = req.ExtraServerYAML

	if err := s.store.UpdateNode(existing); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if req.TrafficUsed != nil {
		val := max(*req.TrafficUsed, 0)
		if err := s.store.SetNodeTraffic(existing.ID, val); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if reloaded, err := s.store.GetNode(existing.ID); err == nil {
			existing.TrafficUsed = reloaded.TrafficUsed
			existing.UploadUsed = reloaded.UploadUsed
			existing.DownloadUsed = reloaded.DownloadUsed
		} else {
			existing.TrafficUsed = val
		}
	}
	s.ws.PushConfigToNodes(append([]int64{existing.ID}, prevTargets...))
	s.ws.EnrichNode(existing)
	writeJSON(w, http.StatusOK, existing)
}

func (s *Server) handleSetNodeEnabled(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid node id")
		return
	}
	var req struct {
		Enabled *bool `json:"enabled"`
	}
	if err := decodeJSON(r, &req); err != nil || req.Enabled == nil {
		writeError(w, http.StatusBadRequest, "invalid request body: enabled is required")
		return
	}
	existing, err := s.store.GetNode(id)
	if err != nil {
		writeError(w, http.StatusNotFound, "node not found")
		return
	}
	var affected []int64
	if _, g, err := s.ws.BuildServerGenOptions(); err == nil && g != nil {
		affected = append(affected, g.TargetsByNode[existing.ID]...)
		affected = append(affected, g.ReferrersByNode[existing.ID]...)
	}
	existing.Enabled = *req.Enabled
	if err := s.store.UpdateNode(existing); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.ws.PushConfigToNodes(append([]int64{existing.ID}, affected...))
	s.ws.EnrichNode(existing)
	writeJSON(w, http.StatusOK, existing)
}

func (s *Server) handleDeleteNode(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid node id")
		return
	}
	var affected []int64
	if _, g, err := s.ws.BuildServerGenOptions(); err == nil && g != nil {
		affected = append(affected, g.TargetsByNode[id]...)
		affected = append(affected, g.ReferrersByNode[id]...)
	}
	if err := s.store.DeleteNode(id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if s.notify != nil {
		s.notify.OnNodeDeleted(id)
	}
	s.ws.DisconnectNode(id)
	if len(affected) > 0 {
		s.ws.PushConfigToNodes(affected)
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (s *Server) handleResetNodeTraffic(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid node id")
		return
	}
	if err := s.store.ResetNodeTraffic(id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.ws.PushConfigToNodes([]int64{id})
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleRegenerateNodeToken(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid node id")
		return
	}
	tok, err := s.store.RegenerateNodeToken(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.ws.DisconnectNode(id)
	writeJSON(w, http.StatusOK, map[string]string{"token": tok})
}

func (s *Server) handlePushNodeConfig(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid node id")
		return
	}
	if err := s.ws.PushConfigToNode(id); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "pushed"})
}

func (s *Server) handleRestartNode(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid node id")
		return
	}
	if err := s.ws.RestartNodeMihomo(id); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "restarting"})
}

func (s *Server) handleTestNodeOutbounds(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid node id")
		return
	}
	node, err := s.store.GetNode(id)
	if err != nil {
		writeError(w, http.StatusNotFound, "node not found")
		return
	}
	var req struct {
		Names     []string `json:"names"`
		TestURL   string   `json:"test_url"`
		TimeoutMs int      `json:"timeout_ms"`
	}
	_ = decodeJSON(r, &req)

	names := make([]string, 0, len(req.Names))
	seen := make(map[string]bool)
	for _, n := range req.Names {
		n = strings.TrimSpace(n)
		if n != "" && !seen[n] {
			seen[n] = true
			names = append(names, n)
		}
	}
	if len(names) == 0 {
		for _, ob := range node.OutboundConfig.Outbounds {
			if ob.Enabled && strings.TrimSpace(ob.Name) != "" && !seen[ob.Name] {
				seen[ob.Name] = true
				names = append(names, strings.TrimSpace(ob.Name))
			}
		}
	}
	if len(names) == 0 {
		writeJSON(w, http.StatusOK, map[string]any{"results": map[string]any{}})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 22*time.Second)
	defer cancel()
	results, err := s.ws.ProbeNodeOutbounds(ctx, id, names, req.TestURL, req.TimeoutMs)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"results": results})
}

func (s *Server) handleGetNodeConnections(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid node id")
		return
	}
	limit := 500
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if n, convErr := strconv.Atoi(raw); convErr == nil && n > 0 {
			limit = min(n, 2000)
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	snap, err := s.ws.GetNodeConnections(ctx, id, limit)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, snap)
}

func (s *Server) handleCloseNodeConnection(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid node id")
		return
	}
	connID := strings.TrimSpace(chi.URLParam(r, "connID"))
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	if err := s.ws.CloseNodeConnection(ctx, id, connID, connID == ""); err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleGetNodeKernelInfo(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid node id")
		return
	}
	ruleLimit := 500
	if raw := strings.TrimSpace(r.URL.Query().Get("rule_limit")); raw != "" {
		if n, convErr := strconv.Atoi(raw); convErr == nil && n > 0 {
			ruleLimit = min(n, 2000)
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	info, err := s.ws.GetNodeKernelInfo(ctx, id, ruleLimit)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, info)
}

func (s *Server) handleStreamNodeLogs(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid node id")
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}
	level := r.URL.Query().Get("level")
	ch, unsubscribe, err := s.ws.SubscribeNodeLogs(id, level)
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	defer unsubscribe()

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(": connected\n\n"))
	flusher.Flush()

	keepalive := time.NewTicker(20 * time.Second)
	defer keepalive.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-keepalive.C:
			if _, err := w.Write([]byte(": keepalive\n\n")); err != nil {
				return
			}
			flusher.Flush()
		case ev, ok := <-ch:
			if !ok {
				return
			}
			b, err := json.Marshal(ev)
			if err != nil {
				continue
			}
			if _, err := fmt.Fprintf(w, "data: %s\n\n", b); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

func (s *Server) handleNodeInstallCommands(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid node id")
		return
	}
	node, err := s.store.GetNode(id)
	if err != nil {
		writeError(w, http.StatusNotFound, "node not found")
		return
	}
	st, _ := s.store.GetSystemSettings()
	pubURL := s.resolvePublicURL(r)
	agentImg := "ghcr.io/tom2almighty/mihob-agent:latest"
	watchtowerImg := "nickfedor/watchtower:latest"
	if st != nil && st.AgentImage != "" {
		agentImg = st.AgentImage
	}
	if st != nil && st.WatchtowerImage != "" {
		watchtowerImg = st.WatchtowerImage
	}

	dockerCompose := fmt.Sprintf(`services:
  mihob-agent:
    image: %s
    container_name: mihob-agent
    restart: unless-stopped
    network_mode: host
    environment:
      MIHOB_HUB_URL: %s
      MIHOB_NODE_TOKEN: %s
      MIHOB_DATA_DIR: "/data"
    volumes:
      - ./mihob-agent-data:/data
`, yamlDoubleQuote(agentImg), yamlDoubleQuote(pubURL), yamlDoubleQuote(node.Token))

	dockerRun := fmt.Sprintf(
		`docker run -d --name mihob-agent --restart unless-stopped --network host -e MIHOB_HUB_URL=%s -e MIHOB_NODE_TOKEN=%s -v /opt/mihob-agent:/data %s`,
		shellSingleQuote(pubURL), shellSingleQuote(node.Token), shellSingleQuote(agentImg),
	)

	installScriptURL := pubURL + "/install/agent.sh"
	binaryInstall := fmt.Sprintf(
		`curl -fsSL %s | sudo bash -s -- --hub %s --token %s`,
		shellSingleQuote(installScriptURL), shellSingleQuote(pubURL), shellSingleQuote(node.Token),
	)

	binaryUpdate := fmt.Sprintf(
		`curl -fsSL %s | sudo bash -s -- --update`,
		shellSingleQuote(installScriptURL),
	)

	binaryUpdateMihomo := fmt.Sprintf(
		`curl -fsSL %s | sudo bash -s -- --update-mihomo`,
		shellSingleQuote(installScriptURL),
	)

	binaryUninstall := fmt.Sprintf(
		`curl -fsSL %s | sudo bash -s -- --uninstall`,
		shellSingleQuote(installScriptURL),
	)

	writeJSON(w, http.StatusOK, map[string]string{
		"hub_url":              pubURL,
		"token":                node.Token,
		"agent_image":          agentImg,
		"watchtower_image":     watchtowerImg,
		"docker_compose":       dockerCompose,
		"docker_run":           dockerRun,
		"binary_install":       binaryInstall,
		"binary_update":        binaryUpdate,
		"binary_update_mihomo": binaryUpdateMihomo,
		"binary_uninstall":     binaryUninstall,
	})
}

func (s *Server) handleInstallAgentScript(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/x-shellscript; charset=utf-8")
	_, _ = w.Write([]byte(agentInstallScript))
}

// --- Inbounds ---

func (s *Server) handleListAllInbounds(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.ListAllInbounds()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleListInbounds(w http.ResponseWriter, r *http.Request) {
	nodeID, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid node id")
		return
	}
	list, err := s.store.ListInboundsByNode(nodeID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleReorderInbounds(w http.ResponseWriter, r *http.Request) {
	nodeID, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid node id")
		return
	}
	var req struct {
		IDs []int64 `json:"ids"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if err := s.store.ReorderInbounds(nodeID, req.IDs); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func validateNaiveSettings(s *model.InboundSettings) error {
	if s.NaiveInsecureConcurrency < 0 || int64(s.NaiveInsecureConcurrency) > math.MaxInt32 {
		return fmt.Errorf("NaiveProxy insecure-concurrency 必须在 0 到 2147483647 之间")
	}
	if s.NaiveIdleTimeout < 0 || int64(s.NaiveIdleTimeout) > math.MaxInt32 {
		return fmt.Errorf("NaiveProxy idle-timeout 必须在 0 到 2147483647 秒之间")
	}
	if s.NaiveTunnelTimeout < 0 || int64(s.NaiveTunnelTimeout) > math.MaxInt32 {
		return fmt.Errorf("NaiveProxy tunnel-timeout 必须在 0 到 2147483647 秒之间")
	}
	if s.NaiveUDPOverTCPVersion != 0 && s.NaiveUDPOverTCPVersion != 1 && s.NaiveUDPOverTCPVersion != 2 {
		return fmt.Errorf("NaiveProxy udp-over-tcp-version 仅支持 1 或 2")
	}
	return nil
}

func validateSudokuSettings(s *model.InboundSettings) error {
	if s.SudokuPaddingRate != nil && (*s.SudokuPaddingRate < 0 || *s.SudokuPaddingRate > 1) {
		return fmt.Errorf("sudoku padding-rate 必须在 0 到 1 之间")
	}
	ver := s.SudokuVersion
	if ver != 1 {
		ver = 2
	}
	if ver == 2 {
		udpMode := strings.ToLower(strings.TrimSpace(s.SudokuUDPMode))
		if udpMode != "" && udpMode != "on" && udpMode != "off" && udpMode != "force" {
			return fmt.Errorf("sudoku v2 udp-mode 仅支持 on / off / force")
		}
		s.SudokuUDPMode = udpMode
		if s.SudokuConns < 0 || s.SudokuConns > 64 {
			return fmt.Errorf("sudoku v2 conns 必须在 0 到 64 之间")
		}
		if udpMode == "force" {
			s.SudokuDisableHTTPMask = true
		}
		if strings.TrimSpace(s.SudokuKey) != "" {
			pub, err := crypto.SudokuV2PublicKey(s.SudokuKey)
			if err != nil {
				return fmt.Errorf("sudoku v2 服务端私钥无效")
			}
			s.SudokuServerPublicKey = pub
		}
	}
	return nil
}

func (s *Server) handleCreateInbound(w http.ResponseWriter, r *http.Request) {
	nodeID, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid node id")
		return
	}
	if _, err := s.store.GetNode(nodeID); err != nil {
		writeError(w, http.StatusNotFound, "node not found")
		return
	}
	var req struct {
		Name     string                `json:"name"`
		Tag      string                `json:"tag"`
		Tags     []string              `json:"tags"`
		Protocol string                `json:"protocol"`
		Listen   string                `json:"listen"`
		Port     int                   `json:"port"`
		CertID   *int64                `json:"cert_id"`
		Enabled  *bool                 `json:"enabled"`
		Settings model.InboundSettings `json:"settings"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if !model.IsValidProtocol(req.Protocol) {
		writeError(w, http.StatusBadRequest, "不支持的协议类型")
		return
	}
	if req.Port < 1 || req.Port > 65535 {
		writeError(w, http.StatusBadRequest, "端口必须在 1-65535 之间")
		return
	}
	if conflict, err := s.store.HasRelayRoutePortConflict(nodeID, req.Port, 0); err == nil && conflict {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("port %d is already used by a relay route on this node", req.Port))
		return
	}
	if err := mihomogen.ValidateExtraYAML(req.Settings.ExtraServerYAML); err != nil {
		writeError(w, http.StatusBadRequest, "服务端高级 YAML 无效: "+err.Error())
		return
	}
	if err := mihomogen.ValidateExtraYAML(req.Settings.ExtraClientYAML); err != nil {
		writeError(w, http.StatusBadRequest, "客户端高级 YAML 无效: "+err.Error())
		return
	}
	if req.Settings.XHTTPMaxReceiveBufferPerStream < 0 || int64(req.Settings.XHTTPMaxReceiveBufferPerStream) > math.MaxInt32 {
		writeError(w, http.StatusBadRequest, "XHTTP 单流接收窗口必须在 0 到 2147483647 字节之间")
		return
	}
	if err := validateNaiveSettings(&req.Settings); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.Protocol == model.ProtoSudoku {
		if err := validateSudokuSettings(&req.Settings); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	if strings.TrimSpace(req.Name) == "" {
		req.Name = fmt.Sprintf("%s-%d", req.Protocol, req.Port)
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}

	// Auto-fill keys if missing for convenience
	if req.Settings.Security == "reality" && req.Settings.RealityPrivateKey == "" {
		priv, pub, err := crypto.GenerateRealityKeyPair()
		if err == nil {
			req.Settings.RealityPrivateKey = priv
			req.Settings.RealityPublicKey = pub
		}
		if len(req.Settings.RealityShortIDs) == 0 {
			req.Settings.RealityShortIDs = []string{crypto.GenerateShortID()}
		}
	}
	if req.Protocol == model.ProtoShadowsocks && req.Settings.SSServerPassword == "" {
		if strings.Contains(req.Settings.SSCipher, "256") {
			req.Settings.SSServerPassword = crypto.RandomBase64(32)
		} else {
			req.Settings.SSServerPassword = crypto.RandomBase64(16)
		}
	}
	if req.Protocol == model.ProtoSnell && strings.TrimSpace(req.Settings.SnellPSK) == "" {
		req.Settings.SnellPSK = crypto.RandomToken(24)
	}
	if req.Protocol == model.ProtoSudoku && strings.TrimSpace(req.Settings.SudokuKey) == "" {
		if req.Settings.SudokuVersion == 1 {
			req.Settings.SudokuKey = crypto.RandomToken(24)
		} else {
			priv, pub, err := crypto.GenerateSudokuV2KeyPair()
			if err != nil {
				writeError(w, http.StatusInternalServerError, err.Error())
				return
			}
			req.Settings.SudokuKey = priv
			req.Settings.SudokuServerPublicKey = pub
		}
	}

	in := &model.Inbound{
		NodeID:   nodeID,
		Name:     strings.TrimSpace(req.Name),
		Tag:      strings.TrimSpace(req.Tag),
		Tags:     model.NormalizeTags(req.Tags),
		Protocol: req.Protocol,
		Listen:   strings.TrimSpace(req.Listen),
		Port:     req.Port,
		CertID:   req.CertID,
		Enabled:  enabled,
		Settings: req.Settings,
	}
	if err := s.store.CreateInbound(in); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.ws.PushConfigToNodes([]int64{nodeID})
	writeJSON(w, http.StatusCreated, in)
}

func (s *Server) handleUpdateInbound(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid inbound id")
		return
	}
	existing, err := s.store.GetInbound(id)
	if err != nil {
		writeError(w, http.StatusNotFound, "inbound not found")
		return
	}
	var req struct {
		Name     string                `json:"name"`
		Tag      string                `json:"tag"`
		Tags     []string              `json:"tags"`
		Protocol string                `json:"protocol"`
		Listen   string                `json:"listen"`
		Port     int                   `json:"port"`
		CertID   *int64                `json:"cert_id"`
		Enabled  *bool                 `json:"enabled"`
		Settings model.InboundSettings `json:"settings"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Protocol != "" && !model.IsValidProtocol(req.Protocol) {
		writeError(w, http.StatusBadRequest, "不支持的协议类型")
		return
	}
	if req.Port < 1 || req.Port > 65535 {
		writeError(w, http.StatusBadRequest, "端口必须在 1-65535 之间")
		return
	}
	if conflict, err := s.store.HasRelayRoutePortConflict(existing.NodeID, req.Port, 0); err == nil && conflict {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("port %d is already used by a relay route on this node", req.Port))
		return
	}
	if err := mihomogen.ValidateExtraYAML(req.Settings.ExtraServerYAML); err != nil {
		writeError(w, http.StatusBadRequest, "服务端高级 YAML 无效: "+err.Error())
		return
	}
	if err := mihomogen.ValidateExtraYAML(req.Settings.ExtraClientYAML); err != nil {
		writeError(w, http.StatusBadRequest, "客户端高级 YAML 无效: "+err.Error())
		return
	}
	if req.Settings.XHTTPMaxReceiveBufferPerStream < 0 || int64(req.Settings.XHTTPMaxReceiveBufferPerStream) > math.MaxInt32 {
		writeError(w, http.StatusBadRequest, "XHTTP 单流接收窗口必须在 0 到 2147483647 字节之间")
		return
	}
	if err := validateNaiveSettings(&req.Settings); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if strings.TrimSpace(req.Name) != "" {
		existing.Name = strings.TrimSpace(req.Name)
	}
	existing.Tag = strings.TrimSpace(req.Tag)
	if req.Tags != nil {
		existing.Tags = model.NormalizeTags(req.Tags)
	}
	if req.Protocol != "" {
		existing.Protocol = req.Protocol
	}
	if req.Settings.Security == "reality" && req.Settings.RealityPrivateKey == "" {
		priv, pub, err := crypto.GenerateRealityKeyPair()
		if err == nil {
			req.Settings.RealityPrivateKey = priv
			req.Settings.RealityPublicKey = pub
		}
		if len(req.Settings.RealityShortIDs) == 0 {
			req.Settings.RealityShortIDs = []string{crypto.GenerateShortID()}
		}
	}
	if existing.Protocol == model.ProtoShadowsocks && req.Settings.SSServerPassword == "" {
		if strings.Contains(req.Settings.SSCipher, "256") {
			req.Settings.SSServerPassword = crypto.RandomBase64(32)
		} else {
			req.Settings.SSServerPassword = crypto.RandomBase64(16)
		}
	}
	if existing.Protocol == model.ProtoSnell && strings.TrimSpace(req.Settings.SnellPSK) == "" {
		req.Settings.SnellPSK = crypto.RandomToken(24)
	}
	if existing.Protocol == model.ProtoSudoku && strings.TrimSpace(req.Settings.SudokuKey) == "" {
		if req.Settings.SudokuVersion == 1 {
			req.Settings.SudokuKey = crypto.RandomToken(24)
		} else {
			priv, pub, err := crypto.GenerateSudokuV2KeyPair()
			if err != nil {
				writeError(w, http.StatusInternalServerError, err.Error())
				return
			}
			req.Settings.SudokuKey = priv
			req.Settings.SudokuServerPublicKey = pub
		}
	}
	if existing.Protocol == model.ProtoSudoku {
		if err := validateSudokuSettings(&req.Settings); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	existing.Listen = strings.TrimSpace(req.Listen)
	existing.Port = req.Port
	existing.CertID = req.CertID
	if req.Enabled != nil {
		existing.Enabled = *req.Enabled
	}
	existing.Settings = req.Settings

	var prevReferrers []int64
	if _, g, err := s.ws.BuildServerGenOptions(); err == nil && g != nil {
		prevReferrers = append(prevReferrers, g.ReferrersByNode[existing.NodeID]...)
	}
	if err := s.store.UpdateInbound(existing); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.ws.PushConfigToNodes(append([]int64{existing.NodeID}, prevReferrers...))
	writeJSON(w, http.StatusOK, existing)
}

func (s *Server) handleSetInboundEnabled(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid inbound id")
		return
	}
	var req struct {
		Enabled *bool `json:"enabled"`
	}
	if err := decodeJSON(r, &req); err != nil || req.Enabled == nil {
		writeError(w, http.StatusBadRequest, "invalid request body: enabled is required")
		return
	}
	existing, err := s.store.GetInbound(id)
	if err != nil {
		writeError(w, http.StatusNotFound, "inbound not found")
		return
	}
	var affected []int64
	if _, g, err := s.ws.BuildServerGenOptions(); err == nil && g != nil {
		affected = append(affected, g.ReferrersByNode[existing.NodeID]...)
	}
	existing.Enabled = *req.Enabled
	if err := s.store.UpdateInbound(existing); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.ws.PushConfigToNodes(append([]int64{existing.NodeID}, affected...))
	writeJSON(w, http.StatusOK, existing)
}

func (s *Server) handlePreviewInbound(w http.ResponseWriter, r *http.Request) {
	nodeID, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid node id")
		return
	}
	node, err := s.store.GetNode(nodeID)
	if err != nil {
		writeError(w, http.StatusNotFound, "node not found")
		return
	}
	var req struct {
		Name     string                `json:"name"`
		Tag      string                `json:"tag"`
		Protocol string                `json:"protocol"`
		Listen   string                `json:"listen"`
		Port     int                   `json:"port"`
		CertID   *int64                `json:"cert_id"`
		Enabled  *bool                 `json:"enabled"`
		Settings model.InboundSettings `json:"settings"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if !model.IsValidProtocol(req.Protocol) {
		writeError(w, http.StatusBadRequest, "不支持的协议类型")
		return
	}
	if strings.TrimSpace(req.Name) == "" {
		req.Name = fmt.Sprintf("%s-%d", req.Protocol, req.Port)
	}
	if req.Settings.Security == "reality" && req.Settings.RealityPrivateKey == "" {
		req.Settings.RealityPrivateKey = "<auto-generated-private-key>"
		if req.Settings.RealityPublicKey == "" {
			req.Settings.RealityPublicKey = "<auto-generated-public-key>"
		}
	}
	if req.Protocol == model.ProtoShadowsocks && req.Settings.SSServerPassword == "" {
		req.Settings.SSServerPassword = "<auto-generated-psk>"
	}
	if req.Protocol == model.ProtoSnell && strings.TrimSpace(req.Settings.SnellPSK) == "" {
		req.Settings.SnellPSK = "<auto-generated-psk>"
	}
	if req.Protocol == model.ProtoSudoku && strings.TrimSpace(req.Settings.SudokuKey) == "" {
		if req.Settings.SudokuVersion == 1 {
			req.Settings.SudokuKey = "<auto-generated-key>"
		} else {
			if priv, pub, err := crypto.GenerateSudokuV2KeyPair(); err == nil {
				req.Settings.SudokuKey = priv
				req.Settings.SudokuServerPublicKey = pub
			}
		}
	}

	certsList, err := s.store.ListCertificates()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	certsMap := make(map[int64]*model.Certificate, len(certsList))
	for i := range certsList {
		certsMap[certsList[i].ID] = &certsList[i]
	}

	in := &model.Inbound{
		NodeID:   nodeID,
		Name:     strings.TrimSpace(req.Name),
		Tag:      strings.TrimSpace(req.Tag),
		Protocol: req.Protocol,
		Listen:   strings.TrimSpace(req.Listen),
		Port:     req.Port,
		CertID:   req.CertID,
		Enabled:  true,
		Settings: req.Settings,
	}
	resolved := s.endpoints.ResolveForInbound(r.Context(), in)
	serverYAML, clientYAML, err := mihomogen.PreviewInboundYAMLWithEndpoints(node, in, certsMap, resolved)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{
		"server_yaml": serverYAML,
		"client_yaml": clientYAML,
	})
}

func (s *Server) handleDeleteInbound(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid inbound id")
		return
	}
	existing, err := s.store.GetInbound(id)
	if err != nil {
		writeError(w, http.StatusNotFound, "inbound not found")
		return
	}
	var affected []int64
	if _, g, err := s.ws.BuildServerGenOptions(); err == nil && g != nil {
		affected = append(affected, g.ReferrersByNode[existing.NodeID]...)
	}
	if err := s.store.DeleteInbound(id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.ws.PushConfigToNodes(append([]int64{existing.NodeID}, affected...))
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (s *Server) handleKeygen(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Type string `json:"type"` // "reality" | "wireguard" | "masque" | "ss2022_128" | "ss2022_256" | "short_id" | "snell_psk" | "sudoku_key" | "password"
	}
	_ = decodeJSON(r, &req)
	switch req.Type {
	case "reality":
		priv, pub, err := crypto.GenerateRealityKeyPair()
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{
			"private_key": priv,
			"public_key":  pub,
			"short_id":    crypto.GenerateShortID(),
		})
	case "wireguard":
		priv, pub, err := crypto.GenerateWireGuardKeyPair()
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{
			"private_key": priv,
			"public_key":  pub,
		})
	case "masque":
		priv, pub, err := crypto.GenerateMASQUEKeyPair()
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{
			"private_key": priv,
			"public_key":  pub,
		})
	case "ss2022_128":
		writeJSON(w, http.StatusOK, map[string]string{"password": crypto.RandomBase64(16)})
	case "ss2022_256":
		writeJSON(w, http.StatusOK, map[string]string{"password": crypto.RandomBase64(32)})
	case "short_id":
		writeJSON(w, http.StatusOK, map[string]string{"short_id": crypto.GenerateShortID()})
	case "sudoku_v2":
		priv, pub, err := crypto.GenerateSudokuV2KeyPair()
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{
			"private_key": priv,
			"public_key":  pub,
		})
	case "snell_psk", "sudoku_key":
		writeJSON(w, http.StatusOK, map[string]string{"password": crypto.RandomToken(24)})
	default:
		writeJSON(w, http.StatusOK, map[string]string{"password": crypto.RandomToken(16)})
	}
}
