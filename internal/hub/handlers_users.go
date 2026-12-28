package hub

import (
	"net/http"
	"strings"
	"time"

	"github.com/mihob/mihob/internal/crypto"
	"github.com/mihob/mihob/internal/model"
)

func (s *Server) handleListUsers(w http.ResponseWriter, r *http.Request) {
	users, err := s.store.ListUsers()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, users)
}

func (s *Server) handleReorderUsers(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IDs []int64 `json:"ids"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if err := s.store.ReorderUsers(req.IDs); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleCreateUser(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username          string              `json:"username"`
		Email             string              `json:"email"`
		Enabled           *bool               `json:"enabled"`
		AccessPolicy      *model.AccessPolicy `json:"access_policy"`
		TrafficLimit      int64               `json:"traffic_limit"`
		TrafficResetCycle string              `json:"traffic_reset_cycle"`
		TrafficResetDay   *int                `json:"traffic_reset_day"`
		ExpireAt          *time.Time          `json:"expire_at"`
		TemplateID        *int64              `json:"template_id"`
		Remark            string              `json:"remark"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	req.Username = strings.TrimSpace(req.Username)
	if req.Username == "" {
		req.Username = "u_" + crypto.RandomHex(4)
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	resetDay := 1
	if req.TrafficResetDay != nil && *req.TrafficResetDay >= 1 && *req.TrafficResetDay <= 31 {
		resetDay = *req.TrafficResetDay
	}
	policy := model.DefaultAccessPolicy()
	if req.AccessPolicy != nil {
		policy = *req.AccessPolicy
	}
	policy.Normalize()
	if err := policy.Validate(); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.TemplateID != nil {
		tmpl, err := s.store.GetTemplate(*req.TemplateID)
		if err != nil || tmpl.Kind != model.TemplateKindClient {
			writeError(w, http.StatusBadRequest, "invalid client template")
			return
		}
	}
	u := &model.User{
		Username:          req.Username,
		Email:             strings.TrimSpace(req.Email),
		Enabled:           enabled,
		AccessPolicy:      policy,
		TrafficLimit:      req.TrafficLimit,
		TrafficResetCycle: model.NormalizeUserResetCycle(req.TrafficResetCycle),
		TrafficResetDay:   resetDay,
		ExpireAt:          req.ExpireAt,
		TemplateID:        req.TemplateID,
		Remark:            strings.TrimSpace(req.Remark),
	}
	if err := s.store.CreateUser(u); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.ws.PushConfigToNodes(u.NodeIDs)
	writeJSON(w, http.StatusCreated, u)
}

func (s *Server) handleUpdateUser(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid user id")
		return
	}
	existing, err := s.store.GetUser(id)
	if err != nil {
		writeError(w, http.StatusNotFound, "user not found")
		return
	}
	wasActive := existing.IsActive(time.Now().UTC())
	oldPolicy := existing.AccessPolicy

	var req struct {
		Username          string              `json:"username"`
		Email             string              `json:"email"`
		Enabled           *bool               `json:"enabled"`
		AccessPolicy      *model.AccessPolicy `json:"access_policy"`
		TrafficLimit      int64               `json:"traffic_limit"`
		TrafficResetCycle *string             `json:"traffic_reset_cycle"`
		TrafficResetDay   *int                `json:"traffic_reset_day"`
		ExpireAt          *time.Time          `json:"expire_at"`
		TemplateID        *int64              `json:"template_id"`
		Remark            string              `json:"remark"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if strings.TrimSpace(req.Username) != "" {
		existing.Username = strings.TrimSpace(req.Username)
	}
	existing.Email = strings.TrimSpace(req.Email)
	if req.Enabled != nil {
		existing.Enabled = *req.Enabled
	}
	if req.AccessPolicy != nil {
		policy := *req.AccessPolicy
		policy.Normalize()
		if err := policy.Validate(); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		existing.AccessPolicy = policy
	}
	existing.TrafficLimit = req.TrafficLimit
	if req.TrafficResetCycle != nil {
		existing.TrafficResetCycle = model.NormalizeUserResetCycle(*req.TrafficResetCycle)
	}
	if req.TrafficResetDay != nil && *req.TrafficResetDay >= 1 && *req.TrafficResetDay <= 31 {
		existing.TrafficResetDay = *req.TrafficResetDay
	}
	existing.ExpireAt = req.ExpireAt
	if req.TemplateID != nil {
		tmpl, err := s.store.GetTemplate(*req.TemplateID)
		if err != nil || tmpl.Kind != model.TemplateKindClient {
			writeError(w, http.StatusBadRequest, "invalid client template")
			return
		}
	}
	existing.TemplateID = req.TemplateID
	existing.Remark = strings.TrimSpace(req.Remark)

	affected, err := s.store.UpdateUser(existing)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.ws.PushConfigToNodes(affected)

	// Kick user on any node where access was revoked or narrowed, or on all affected nodes if deactivated
	nowActive := existing.IsActive(time.Now().UTC())
	if len(affected) > 0 {
		nodeByID := make(map[int64]*model.Node)
		inboundsByNode := make(map[int64][]model.Inbound)
		if !wasActive || nowActive {
			if allNodes, nErr := s.store.ListNodes(); nErr == nil {
				for i := range allNodes {
					nodeByID[allNodes[i].ID] = &allNodes[i]
				}
			}
			if allInbounds, iErr := s.store.ListAllInbounds(); iErr == nil {
				for i := range allInbounds {
					inboundsByNode[allInbounds[i].NodeID] = append(inboundsByNode[allInbounds[i].NodeID], allInbounds[i])
				}
			}
		}
		oldCompiled := oldPolicy.Compile()
		newCompiled := existing.AccessPolicy.Compile()
		for _, nid := range affected {
			if wasActive && !nowActive {
				_ = s.ws.KickUsersOnNode(nid, []string{existing.Username, existing.UUID})
				continue
			}
			n := nodeByID[nid]
			if n == nil {
				continue
			}
			if oldCompiled.MatchNode(n) && !newCompiled.MatchNode(n) {
				_ = s.ws.KickUsersOnNode(nid, []string{existing.Username, existing.UUID})
				continue
			}
			// Also kick if any previously allowed inbound on this node was revoked
			ins := inboundsByNode[nid]
			for i := range ins {
				if oldCompiled.Allows(n, &ins[i]) && !newCompiled.Allows(n, &ins[i]) {
					_ = s.ws.KickUsersOnNode(nid, []string{existing.Username, existing.UUID})
					break
				}
			}
		}
	}

	writeJSON(w, http.StatusOK, existing)
}

func (s *Server) handleSetUserEnabled(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid user id")
		return
	}
	var req struct {
		Enabled *bool `json:"enabled"`
	}
	if err := decodeJSON(r, &req); err != nil || req.Enabled == nil {
		writeError(w, http.StatusBadRequest, "invalid request body: enabled is required")
		return
	}
	existing, err := s.store.GetUser(id)
	if err != nil {
		writeError(w, http.StatusNotFound, "user not found")
		return
	}
	wasActive := existing.IsActive(time.Now().UTC())
	existing.Enabled = *req.Enabled
	affected, err := s.store.UpdateUser(existing)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.ws.PushConfigToNodes(affected)

	nowActive := existing.IsActive(time.Now().UTC())
	if wasActive && !nowActive {
		for _, nid := range affected {
			_ = s.ws.KickUsersOnNode(nid, []string{existing.Username, existing.UUID})
		}
	}
	writeJSON(w, http.StatusOK, existing)
}

func (s *Server) handleDeleteUser(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid user id")
		return
	}
	existing, err := s.store.GetUser(id)
	if err != nil {
		writeError(w, http.StatusNotFound, "user not found")
		return
	}
	affected, err := s.store.DeleteUser(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.ws.PushConfigToNodes(affected)
	for _, nid := range affected {
		_ = s.ws.KickUsersOnNode(nid, []string{existing.Username, existing.UUID})
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (s *Server) handleResetUserTraffic(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid user id")
		return
	}
	u, err := s.store.GetUser(id)
	if err != nil {
		writeError(w, http.StatusNotFound, "user not found")
		return
	}
	if err := s.store.ResetUserTraffic(id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.ws.PushConfigToNodes(u.NodeIDs)
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleRotateUserToken(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid user id")
		return
	}
	tok, err := s.store.RotateUserToken(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"sub_token": tok})
}

// --- Templates ---
