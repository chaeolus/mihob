package hub

import (
	"net/http"
	"strings"
	"time"

	"github.com/mihob/mihob/internal/model"
)

// --- Relay Pools ---

type relayPoolUpsertRequest struct {
	Name               string     `json:"name"`
	Enabled            *bool      `json:"enabled"`
	DefaultHost        string     `json:"default_host"`
	TrafficLimit       int64      `json:"traffic_limit"`
	TrafficUsed        *int64     `json:"traffic_used"`
	TrafficBillingMode string     `json:"traffic_billing_mode"`
	TrafficMultiplier  float64    `json:"traffic_multiplier"`
	ResetDay           int        `json:"reset_day"`
	ExpireAt           *time.Time `json:"expire_at"`
	BillingCycle       string     `json:"billing_cycle"`
	Remark             string     `json:"remark"`
}

func (s *Server) handleListRelayPools(w http.ResponseWriter, r *http.Request) {
	pools, err := s.store.ListRelayPools()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, pools)
}

func (s *Server) handleReorderRelayPools(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IDs []int64 `json:"ids"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if err := s.store.ReorderRelayPools(req.IDs); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleCreateRelayPool(w http.ResponseWriter, r *http.Request) {
	var req relayPoolUpsertRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	pool := &model.RelayPool{
		Name:        req.Name,
		Enabled:     enabled,
		DefaultHost: req.DefaultHost,
		TrafficQuota: model.TrafficQuota{
			TrafficLimit:       req.TrafficLimit,
			TrafficBillingMode: model.NormalizeTrafficBillingMode(req.TrafficBillingMode),
			TrafficMultiplier:  req.TrafficMultiplier,
			ResetDay:           req.ResetDay,
			ExpireAt:           req.ExpireAt,
			BillingCycle:       req.BillingCycle,
		},
		Remark: req.Remark,
	}
	if err := s.relay.ValidateAndNormalizePool(pool); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.store.CreateRelayPool(pool); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if req.TrafficUsed != nil && *req.TrafficUsed > 0 {
		_ = s.store.SetRelayPoolTraffic(pool.ID, *req.TrafficUsed)
		if reloaded, err := s.store.GetRelayPool(pool.ID); err == nil {
			pool = reloaded
		}
	}
	writeJSON(w, http.StatusCreated, pool)
}

func (s *Server) handleUpdateRelayPool(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid relay pool id")
		return
	}
	existing, err := s.store.GetRelayPool(id)
	if err != nil {
		writeError(w, http.StatusNotFound, "relay pool not found")
		return
	}

	var req relayPoolUpsertRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	existing.Name = req.Name
	if req.Enabled != nil {
		existing.Enabled = *req.Enabled
	}
	existing.DefaultHost = req.DefaultHost
	existing.TrafficLimit = req.TrafficLimit
	if strings.TrimSpace(req.TrafficBillingMode) != "" {
		existing.TrafficBillingMode = model.NormalizeTrafficBillingMode(req.TrafficBillingMode)
	}
	existing.TrafficMultiplier = req.TrafficMultiplier
	existing.ResetDay = req.ResetDay
	existing.ExpireAt = req.ExpireAt
	existing.BillingCycle = req.BillingCycle
	existing.Remark = req.Remark

	if err := s.relay.ValidateAndNormalizePool(existing); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.store.UpdateRelayPool(existing); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if req.TrafficUsed != nil {
		if err := s.store.SetRelayPoolTraffic(existing.ID, *req.TrafficUsed); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if reloaded, err := s.store.GetRelayPool(existing.ID); err == nil {
			existing = reloaded
		}
	}
	s.ws.PushConfigToNodes(s.relay.AffectedNodesForPool(existing.ID))
	writeJSON(w, http.StatusOK, existing)
}

func (s *Server) handleSetRelayPoolEnabled(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid relay pool id")
		return
	}
	var req struct {
		Enabled *bool `json:"enabled"`
	}
	if err := decodeJSON(r, &req); err != nil || req.Enabled == nil {
		writeError(w, http.StatusBadRequest, "invalid request body: enabled is required")
		return
	}
	existing, err := s.store.GetRelayPool(id)
	if err != nil {
		writeError(w, http.StatusNotFound, "relay pool not found")
		return
	}
	if err := s.store.SetRelayPoolEnabled(id, *req.Enabled); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	existing.Enabled = *req.Enabled
	s.ws.PushConfigToNodes(s.relay.AffectedNodesForPool(id))
	writeJSON(w, http.StatusOK, existing)
}

func (s *Server) handleResetRelayPoolTraffic(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid relay pool id")
		return
	}
	if _, err := s.store.GetRelayPool(id); err != nil {
		writeError(w, http.StatusNotFound, "relay pool not found")
		return
	}
	if err := s.store.ResetRelayPoolTraffic(id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.ws.PushConfigToNodes(s.relay.AffectedNodesForPool(id))
	if reloaded, err := s.store.GetRelayPool(id); err == nil {
		writeJSON(w, http.StatusOK, reloaded)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleDeleteRelayPool(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid relay pool id")
		return
	}
	if _, err := s.store.GetRelayPool(id); err != nil {
		writeError(w, http.StatusNotFound, "relay pool not found")
		return
	}
	affected := s.relay.AffectedNodesForPool(id)
	if err := s.store.DeleteRelayPool(id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.ws.PushConfigToNodes(affected)
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

// --- Relay Routes ---

type relayRouteUpsertRequest struct {
	Name            string `json:"name"`
	Enabled         *bool  `json:"enabled"`
	Mode            string `json:"mode"`
	PoolID          *int64 `json:"pool_id"`
	EntryNodeID     *int64 `json:"entry_node_id"`
	EntryHost       string `json:"entry_host"`
	EntryListen     string `json:"entry_listen"`
	EntryPort       int    `json:"entry_port"`
	ShareHost       string `json:"share_host"`
	Network         string `json:"network"`
	TargetInboundID *int64 `json:"target_inbound_id"`
	TargetAddr      string `json:"target_addr"`
	ExitNodeID      *int64 `json:"exit_node_id"`
	ExitInboundID   *int64 `json:"exit_inbound_id"`
}

func (s *Server) handleListRelayRoutes(w http.ResponseWriter, r *http.Request) {
	routes, err := s.store.ListRelayRoutes()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, routes)
}

func (s *Server) handleReorderRelayRoutes(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IDs []int64 `json:"ids"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if err := s.store.ReorderRelayRoutes(req.IDs); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleCreateRelayRoute(w http.ResponseWriter, r *http.Request) {
	var req relayRouteUpsertRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	route := &model.RelayRoute{
		Name:            req.Name,
		Enabled:         enabled,
		Mode:            model.NormalizeRelayRouteMode(req.Mode),
		PoolID:          req.PoolID,
		EntryNodeID:     req.EntryNodeID,
		EntryHost:       req.EntryHost,
		EntryListen:     req.EntryListen,
		EntryPort:       req.EntryPort,
		ShareHost:       req.ShareHost,
		Network:         req.Network,
		TargetInboundID: req.TargetInboundID,
		TargetAddr:      req.TargetAddr,
		ExitNodeID:      req.ExitNodeID,
		ExitInboundID:   req.ExitInboundID,
	}
	affected, err := s.relay.ValidateAndNormalizeRoute(route, 0)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.store.CreateRelayRoute(route); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.ws.PushConfigToNodes(affected)
	writeJSON(w, http.StatusCreated, route)
}

func (s *Server) handleUpdateRelayRoute(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid relay route id")
		return
	}
	existing, err := s.store.GetRelayRoute(id)
	if err != nil {
		writeError(w, http.StatusNotFound, "relay route not found")
		return
	}
	prevAffected := s.relay.AffectedNodesForRoute(existing)

	var req relayRouteUpsertRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	existing.Name = req.Name
	if req.Enabled != nil {
		existing.Enabled = *req.Enabled
	}
	if strings.TrimSpace(req.Mode) != "" {
		existing.Mode = model.NormalizeRelayRouteMode(req.Mode)
	}
	existing.PoolID = req.PoolID
	existing.EntryNodeID = req.EntryNodeID
	existing.EntryHost = req.EntryHost
	existing.EntryListen = req.EntryListen
	existing.EntryPort = req.EntryPort
	existing.ShareHost = req.ShareHost
	existing.Network = req.Network
	existing.TargetInboundID = req.TargetInboundID
	existing.TargetAddr = req.TargetAddr
	existing.ExitNodeID = req.ExitNodeID
	existing.ExitInboundID = req.ExitInboundID

	nextAffected, err := s.relay.ValidateAndNormalizeRoute(existing, id)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.store.UpdateRelayRoute(existing); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.ws.PushConfigToNodes(append(prevAffected, nextAffected...))
	writeJSON(w, http.StatusOK, existing)
}

func (s *Server) handleSetRelayRouteEnabled(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid relay route id")
		return
	}
	var req struct {
		Enabled *bool `json:"enabled"`
	}
	if err := decodeJSON(r, &req); err != nil || req.Enabled == nil {
		writeError(w, http.StatusBadRequest, "invalid request body: enabled is required")
		return
	}
	existing, err := s.store.GetRelayRoute(id)
	if err != nil {
		writeError(w, http.StatusNotFound, "relay route not found")
		return
	}
	if err := s.store.SetRelayRouteEnabled(id, *req.Enabled); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	existing.Enabled = *req.Enabled
	s.ws.PushConfigToNodes(s.relay.AffectedNodesForRoute(existing))
	writeJSON(w, http.StatusOK, existing)
}

func (s *Server) handleDeleteRelayRoute(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid relay route id")
		return
	}
	existing, err := s.store.GetRelayRoute(id)
	if err != nil {
		writeError(w, http.StatusNotFound, "relay route not found")
		return
	}
	affected := s.relay.AffectedNodesForRoute(existing)
	if err := s.store.DeleteRelayRoute(id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.ws.PushConfigToNodes(affected)
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}
