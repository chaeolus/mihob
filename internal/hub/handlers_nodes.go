package hub

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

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
	if g, err := s.ws.BuildTopologyEdgesOnly(); err == nil && g != nil {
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
	if g, err := s.ws.BuildTopologyEdgesOnly(); err == nil && g != nil {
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
	if g, err := s.ws.BuildTopologyEdgesOnly(); err == nil && g != nil {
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
	s.ws.DeleteNodePushLock(id)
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
