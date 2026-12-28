package hub

import (
	"fmt"
	"math"
	"net/http"
	"strings"

	"github.com/mihob/mihob/internal/crypto"
	"github.com/mihob/mihob/internal/mihomogen"
	"github.com/mihob/mihob/internal/model"
)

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

type inboundUpsertRequest struct {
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

func (s *Server) validateAndFillInboundDefaults(nodeID int64, effectiveProtocol string, req *inboundUpsertRequest) (int, string) {
	if req.Port < 1 || req.Port > 65535 {
		return http.StatusBadRequest, "端口必须在 1-65535 之间"
	}
	if conflict, err := s.store.HasRelayRoutePortConflict(nodeID, req.Port, 0); err == nil && conflict {
		return http.StatusBadRequest, fmt.Sprintf("port %d is already used by a relay route on this node", req.Port)
	}
	if err := mihomogen.ValidateExtraYAML(req.Settings.ExtraServerYAML); err != nil {
		return http.StatusBadRequest, "服务端高级 YAML 无效: " + err.Error()
	}
	if err := mihomogen.ValidateExtraYAML(req.Settings.ExtraClientYAML); err != nil {
		return http.StatusBadRequest, "客户端高级 YAML 无效: " + err.Error()
	}
	if req.Settings.XHTTPMaxReceiveBufferPerStream < 0 || int64(req.Settings.XHTTPMaxReceiveBufferPerStream) > math.MaxInt32 {
		return http.StatusBadRequest, "XHTTP 单流接收窗口必须在 0 到 2147483647 字节之间"
	}
	if err := validateNaiveSettings(&req.Settings); err != nil {
		return http.StatusBadRequest, err.Error()
	}
	if effectiveProtocol == model.ProtoSudoku {
		if err := validateSudokuSettings(&req.Settings); err != nil {
			return http.StatusBadRequest, err.Error()
		}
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
	if effectiveProtocol == model.ProtoShadowsocks && req.Settings.SSServerPassword == "" {
		if strings.Contains(req.Settings.SSCipher, "256") {
			req.Settings.SSServerPassword = crypto.RandomBase64(32)
		} else {
			req.Settings.SSServerPassword = crypto.RandomBase64(16)
		}
	}
	if effectiveProtocol == model.ProtoSnell && strings.TrimSpace(req.Settings.SnellPSK) == "" {
		req.Settings.SnellPSK = crypto.RandomToken(24)
	}
	if effectiveProtocol == model.ProtoSudoku && strings.TrimSpace(req.Settings.SudokuKey) == "" {
		if req.Settings.SudokuVersion == 1 {
			req.Settings.SudokuKey = crypto.RandomToken(24)
		} else {
			priv, pub, err := crypto.GenerateSudokuV2KeyPair()
			if err != nil {
				return http.StatusInternalServerError, err.Error()
			}
			req.Settings.SudokuKey = priv
			req.Settings.SudokuServerPublicKey = pub
		}
	}
	return 0, ""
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
	var req inboundUpsertRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if !model.IsValidProtocol(req.Protocol) {
		writeError(w, http.StatusBadRequest, "不支持的协议类型")
		return
	}
	if status, msg := s.validateAndFillInboundDefaults(nodeID, req.Protocol, &req); status != 0 {
		writeError(w, status, msg)
		return
	}
	if strings.TrimSpace(req.Name) == "" {
		req.Name = fmt.Sprintf("%s-%d", req.Protocol, req.Port)
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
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
		writeInternalError(w, "inbound.create", err)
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
	var req inboundUpsertRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Protocol != "" && !model.IsValidProtocol(req.Protocol) {
		writeError(w, http.StatusBadRequest, "不支持的协议类型")
		return
	}
	effectiveProtocol := existing.Protocol
	if req.Protocol != "" {
		effectiveProtocol = req.Protocol
	}
	if status, msg := s.validateAndFillInboundDefaults(existing.NodeID, effectiveProtocol, &req); status != 0 {
		writeError(w, status, msg)
		return
	}
	if strings.TrimSpace(req.Name) != "" {
		existing.Name = strings.TrimSpace(req.Name)
	}
	existing.Tag = strings.TrimSpace(req.Tag)
	if req.Tags != nil {
		existing.Tags = model.NormalizeTags(req.Tags)
	}
	existing.Protocol = effectiveProtocol
	existing.Listen = strings.TrimSpace(req.Listen)
	existing.Port = req.Port
	existing.CertID = req.CertID
	if req.Enabled != nil {
		existing.Enabled = *req.Enabled
	}
	existing.Settings = req.Settings

	var prevReferrers []int64
	if g, err := s.ws.BuildTopologyEdgesOnly(); err == nil && g != nil {
		prevReferrers = append(prevReferrers, g.ReferrersByNode[existing.NodeID]...)
	}
	if err := s.store.UpdateInbound(existing); err != nil {
		writeInternalError(w, "inbound.update", err)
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
	if g, err := s.ws.BuildTopologyEdgesOnly(); err == nil && g != nil {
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
	if g, err := s.ws.BuildTopologyEdgesOnly(); err == nil && g != nil {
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
