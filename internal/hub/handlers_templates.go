package hub

import (
	"net/http"
	"strings"
	"time"

	"github.com/mihob/mihob/internal/mihomogen"
	"github.com/mihob/mihob/internal/model"
)

func (s *Server) handleListTemplates(w http.ResponseWriter, r *http.Request) {
	kind := strings.TrimSpace(r.URL.Query().Get("kind"))
	var (
		list []model.Template
		err  error
	)
	if kind != "" {
		if kind != model.TemplateKindClient && kind != model.TemplateKindServer {
			writeError(w, http.StatusBadRequest, "invalid template kind")
			return
		}
		list, err = s.store.ListTemplatesByKind(kind)
	} else {
		list, err = s.store.ListTemplates()
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleCreateTemplate(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Kind        string `json:"kind"`
		Name        string `json:"name"`
		Description string `json:"description"`
		Content     string `json:"content"`
		IsDefault   bool   `json:"is_default"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if strings.TrimSpace(req.Name) == "" || strings.TrimSpace(req.Content) == "" {
		writeError(w, http.StatusBadRequest, "template name and content are required")
		return
	}
	kind := strings.TrimSpace(req.Kind)
	if kind == "" {
		kind = model.TemplateKindClient
	}
	if kind != model.TemplateKindClient && kind != model.TemplateKindServer {
		writeError(w, http.StatusBadRequest, "invalid template kind")
		return
	}
	if kind == model.TemplateKindServer {
		if err := mihomogen.ValidateServerTemplateDirectives(req.Content); err != nil {
			writeError(w, http.StatusBadRequest, "服务端模板 YAML 无效: "+err.Error())
			return
		}
	}
	var prevTargets []int64
	if kind == model.TemplateKindServer && req.IsDefault {
		if g, err := s.ws.BuildTopologyEdgesOnly(); err == nil && g != nil {
			if prevAffected, err := s.store.ListNodeIDsByServerTemplate(0, true); err == nil {
				for _, nid := range prevAffected {
					prevTargets = append(prevTargets, g.TargetsByNode[nid]...)
				}
			}
		}
	}
	t := &model.Template{
		Kind:        kind,
		Name:        strings.TrimSpace(req.Name),
		Description: strings.TrimSpace(req.Description),
		Content:     req.Content,
		IsDefault:   req.IsDefault,
	}
	if err := s.store.CreateTemplate(t); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if t.Kind == model.TemplateKindServer && t.IsDefault {
		if nodeIDs, err := s.store.ListNodeIDsByServerTemplate(t.ID, true); err == nil {
			s.ws.PushConfigToNodes(append(nodeIDs, prevTargets...))
		}
	}
	writeJSON(w, http.StatusCreated, t)
}

func (s *Server) handleUpdateTemplate(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid template id")
		return
	}
	existing, err := s.store.GetTemplate(id)
	if err != nil {
		writeError(w, http.StatusNotFound, "template not found")
		return
	}
	wasDefault := existing.IsDefault
	var req struct {
		Name        string `json:"name"`
		Description string `json:"description"`
		Content     string `json:"content"`
		IsDefault   bool   `json:"is_default"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if strings.TrimSpace(req.Name) != "" {
		existing.Name = strings.TrimSpace(req.Name)
	}
	existing.Description = strings.TrimSpace(req.Description)
	if strings.TrimSpace(req.Content) != "" {
		existing.Content = req.Content
	}
	if existing.Kind == model.TemplateKindServer {
		if err := mihomogen.ValidateServerTemplateDirectives(existing.Content); err != nil {
			writeError(w, http.StatusBadRequest, "服务端模板 YAML 无效: "+err.Error())
			return
		}
	}
	var prevTargets []int64
	if existing.Kind == model.TemplateKindServer {
		if g, err := s.ws.BuildTopologyEdgesOnly(); err == nil && g != nil {
			if prevAffected, err := s.store.ListNodeIDsByServerTemplate(existing.ID, wasDefault || req.IsDefault); err == nil {
				for _, nid := range prevAffected {
					prevTargets = append(prevTargets, g.TargetsByNode[nid]...)
				}
			}
		}
	}
	existing.IsDefault = req.IsDefault
	if err := s.store.UpdateTemplate(existing); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if existing.Kind == model.TemplateKindServer {
		if nodeIDs, err := s.store.ListNodeIDsByServerTemplate(existing.ID, wasDefault || existing.IsDefault); err == nil {
			s.ws.PushConfigToNodes(append(nodeIDs, prevTargets...))
		}
	}
	writeJSON(w, http.StatusOK, existing)
}

func (s *Server) handleDeleteTemplate(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid template id")
		return
	}
	existing, err := s.store.GetTemplate(id)
	if err != nil {
		writeError(w, http.StatusNotFound, "template not found")
		return
	}
	if existing.IsDefault {
		writeError(w, http.StatusBadRequest, "cannot delete default template")
		return
	}
	var affectedNodes []int64
	if existing.Kind == model.TemplateKindServer {
		affectedNodes, _ = s.store.ListNodeIDsByServerTemplate(id, false)
		if g, err := s.ws.BuildTopologyEdgesOnly(); err == nil && g != nil {
			for _, nid := range affectedNodes {
				affectedNodes = append(affectedNodes, g.TargetsByNode[nid]...)
			}
		}
	}
	if err := s.store.DeleteTemplate(id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if len(affectedNodes) > 0 {
		s.ws.PushConfigToNodes(affectedNodes)
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (s *Server) handlePreviewTemplate(w http.ResponseWriter, r *http.Request) {
	var req struct {
		UserID     int64  `json:"user_id"`
		TemplateID *int64 `json:"template_id"`
		Content    string `json:"content"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	u, err := s.store.GetUser(req.UserID)
	if err != nil {
		writeError(w, http.StatusNotFound, "user not found")
		return
	}
	content := req.Content
	if strings.TrimSpace(content) == "" {
		if req.TemplateID != nil {
			t, err := s.store.GetTemplate(*req.TemplateID)
			if err != nil {
				writeError(w, http.StatusNotFound, "template not found")
				return
			}
			content = t.Content
		} else {
			t, err := s.resolveUserTemplate(u)
			if err != nil {
				writeError(w, http.StatusInternalServerError, err.Error())
				return
			}
			content = t.Content
		}
	}
	rendered, err := s.renderSubscriptionForUser(r.Context(), u, content)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"yaml": rendered})
}

func (s *Server) handlePreviewServerConfig(w http.ResponseWriter, r *http.Request) {
	var req struct {
		NodeID           *int64                    `json:"node_id"`
		TemplateID       *int64                    `json:"template_id"`
		Content          string                    `json:"content"`
		UseDraftTemplate bool                      `json:"use_draft_template"`
		ServerLogLevel   *string                   `json:"server_log_level"`
		ServerIPv6       *bool                     `json:"server_ipv6"`
		ClearServerIPv6  bool                      `json:"clear_server_ipv6"`
		OutboundConfig   *model.NodeOutboundConfig `json:"outbound_config"`
		ExtraServerYAML  *string                   `json:"extra_server_yaml"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	var (
		node     *model.Node
		inbounds []model.Inbound
		users    []model.User
	)
	if req.NodeID != nil && *req.NodeID > 0 {
		n, err := s.store.GetNode(*req.NodeID)
		if err != nil {
			writeError(w, http.StatusNotFound, "node not found")
			return
		}
		node = n
		inbounds, _ = s.store.ListInboundsByNode(n.ID)
		users, _ = s.store.ListUsersByNode(n.ID)
	} else {
		node = &model.Node{
			Name:    "preview-node",
			Enabled: true,
		}
	}

	// Apply draft node overrides if provided
	if req.ServerLogLevel != nil {
		lvl := strings.TrimSpace(*req.ServerLogLevel)
		if !model.IsValidServerLogLevel(lvl) {
			writeError(w, http.StatusBadRequest, "invalid server_log_level")
			return
		}
		node.ServerLogLevel = lvl
	}
	if req.ClearServerIPv6 {
		node.ServerIPv6 = nil
	} else if req.ServerIPv6 != nil {
		v := *req.ServerIPv6
		node.ServerIPv6 = &v
	}
	if req.OutboundConfig != nil {
		req.OutboundConfig.Normalize()
		if err := req.OutboundConfig.Validate(); err != nil {
			writeError(w, http.StatusBadRequest, "节点出站配置无效: "+err.Error())
			return
		}
		node.OutboundConfig = *req.OutboundConfig
	}
	if req.ExtraServerYAML != nil {
		if err := mihomogen.ValidateServerTemplateDirectives(*req.ExtraServerYAML); err != nil {
			writeError(w, http.StatusBadRequest, "节点附加 YAML 无效: "+err.Error())
			return
		}
		node.ExtraServerYAML = *req.ExtraServerYAML
	}

	// Resolve server template YAML
	var serverTmplYAML string
	if strings.TrimSpace(req.Content) != "" {
		if err := mihomogen.ValidateServerTemplateDirectives(req.Content); err != nil {
			writeError(w, http.StatusBadRequest, "服务端模板 YAML 无效: "+err.Error())
			return
		}
		serverTmplYAML = req.Content
	} else if req.UseDraftTemplate {
		if req.TemplateID != nil {
			t, err := s.store.GetTemplate(*req.TemplateID)
			if err != nil || t.Kind != model.TemplateKindServer {
				writeError(w, http.StatusNotFound, "server template not found")
				return
			}
			serverTmplYAML = t.Content
		} else {
			serverTmplYAML = resolveServerTemplateYAML(s.store, nil)
		}
	} else if req.TemplateID != nil {
		t, err := s.store.GetTemplate(*req.TemplateID)
		if err != nil || t.Kind != model.TemplateKindServer {
			writeError(w, http.StatusNotFound, "server template not found")
			return
		}
		serverTmplYAML = t.Content
	} else {
		serverTmplYAML = resolveServerTemplateYAML(s.store, node.ServerTemplateID)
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

	opts, _, err := s.ws.BuildServerGenOptions()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	bundle, err := mihomogen.GenerateServerConfig(node, inbounds, users, certsMap, serverTmplYAML, opts, time.Now().UTC())
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"yaml": bundle.ConfigYAML})
}
