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
	AutoRenew          bool       `json:"auto_renew"`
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
		Name:               req.Name,
		Enabled:            enabled,
		DefaultHost:        req.DefaultHost,
		TrafficLimit:       req.TrafficLimit,
		TrafficBillingMode: model.NormalizeTrafficBillingMode(req.TrafficBillingMode),
		TrafficMultiplier:  req.TrafficMultiplier,
		ResetDay:           req.ResetDay,
		ExpireAt:           req.ExpireAt,
		BillingCycle:       req.BillingCycle,
		AutoRenew:          req.AutoRenew,
		Remark:             req.Remark,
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
	existing.AutoRenew = req.AutoRenew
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

// --- Relay Providers ---

type relayProviderUpsertRequest struct {
	Name           string `json:"name"`
	Enabled        *bool  `json:"enabled"`
	SourceType     string `json:"source_type"`
	SubURL         string `json:"sub_url"`
	UserAgent      string `json:"user_agent"`
	UpdateInterval *int   `json:"update_interval"`
	RawYAML        string `json:"raw_yaml"`
	Remark         string `json:"remark"`
}

func (s *Server) handleListRelayProviders(w http.ResponseWriter, r *http.Request) {
	providers, err := s.store.ListRelayProviders()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, providers)
}

func (s *Server) handleReorderRelayProviders(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IDs []int64 `json:"ids"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if err := s.store.ReorderRelayProviders(req.IDs); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleCreateRelayProvider(w http.ResponseWriter, r *http.Request) {
	var req relayProviderUpsertRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	sourceType := model.NormalizeRelayProviderSource(req.SourceType)
	updateInterval := 12
	if req.UpdateInterval != nil {
		updateInterval = *req.UpdateInterval
	} else if sourceType == model.RelayProviderSourceYAML {
		updateInterval = 0
	}

	provider := &model.RelayProvider{
		Name:           req.Name,
		Enabled:        enabled,
		SourceType:     sourceType,
		SubURL:         req.SubURL,
		UserAgent:      req.UserAgent,
		UpdateInterval: updateInterval,
		RawYAML:        req.RawYAML,
		Remark:         req.Remark,
	}
	if err := s.relay.ValidateAndNormalizeProvider(provider); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.store.CreateRelayProvider(provider); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if provider.SourceType == model.RelayProviderSourceSubscription {
		if synced, syncErr := s.relay.SyncProvider(r.Context(), provider.ID); synced != nil {
			provider = synced
		} else if syncErr == nil {
			if reloaded, err := s.store.GetRelayProvider(provider.ID); err == nil {
				provider = reloaded
			}
		}
	}
	writeJSON(w, http.StatusCreated, provider)
}

func (s *Server) affectedNodesForProviderAll(providerID int64) []int64 {
	ids := s.relay.AffectedNodesForProvider(providerID)
	seen := make(map[int64]bool, len(ids))
	for _, id := range ids {
		seen[id] = true
	}
	if nodes, err := s.store.ListNodes(); err == nil {
		for _, n := range nodes {
			for _, ob := range n.OutboundConfig.Outbounds {
				if ob.Enabled && ob.Type == model.OutboundTypeProvider && ob.ProviderID != nil && *ob.ProviderID == providerID {
					if !seen[n.ID] {
						seen[n.ID] = true
						ids = append(ids, n.ID)
					}
					break
				}
			}
		}
	}
	return ids
}

func (s *Server) handleUpdateRelayProvider(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid relay provider id")
		return
	}
	existing, err := s.store.GetRelayProvider(id)
	if err != nil {
		writeError(w, http.StatusNotFound, "relay provider not found")
		return
	}

	var req relayProviderUpsertRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	prevSource := existing.SourceType
	prevSubURL := existing.SubURL
	prevUA := existing.UserAgent

	existing.Name = req.Name
	if req.Enabled != nil {
		existing.Enabled = *req.Enabled
	}
	if strings.TrimSpace(req.SourceType) != "" {
		existing.SourceType = model.NormalizeRelayProviderSource(req.SourceType)
	}
	existing.SubURL = req.SubURL
	existing.UserAgent = req.UserAgent
	if req.UpdateInterval != nil {
		existing.UpdateInterval = *req.UpdateInterval
	}
	existing.RawYAML = req.RawYAML
	existing.Remark = req.Remark

	if err := s.relay.ValidateAndNormalizeProvider(existing); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.store.UpdateRelayProvider(existing); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	shouldSync := existing.SourceType == model.RelayProviderSourceSubscription &&
		(prevSource != existing.SourceType || prevSubURL != existing.SubURL || prevUA != existing.UserAgent || existing.LastSyncAt == nil)
	if shouldSync {
		if synced, _ := s.relay.SyncProvider(r.Context(), existing.ID); synced != nil {
			existing = synced
		}
	}

	s.ws.PushConfigToNodes(s.affectedNodesForProviderAll(existing.ID))
	writeJSON(w, http.StatusOK, existing)
}

func (s *Server) handleSetRelayProviderEnabled(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid relay provider id")
		return
	}
	var req struct {
		Enabled *bool `json:"enabled"`
	}
	if err := decodeJSON(r, &req); err != nil || req.Enabled == nil {
		writeError(w, http.StatusBadRequest, "invalid request body: enabled is required")
		return
	}
	existing, err := s.store.GetRelayProvider(id)
	if err != nil {
		writeError(w, http.StatusNotFound, "relay provider not found")
		return
	}
	if err := s.store.SetRelayProviderEnabled(id, *req.Enabled); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	existing.Enabled = *req.Enabled
	s.ws.PushConfigToNodes(s.affectedNodesForProviderAll(id))
	writeJSON(w, http.StatusOK, existing)
}

func (s *Server) handleSyncRelayProvider(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid relay provider id")
		return
	}
	if _, err := s.store.GetRelayProvider(id); err != nil {
		writeError(w, http.StatusNotFound, "relay provider not found")
		return
	}
	synced, syncErr := s.relay.SyncProvider(r.Context(), id)
	if syncErr != nil {
		writeError(w, http.StatusBadGateway, syncErr.Error())
		return
	}
	s.ws.PushConfigToNodes(s.affectedNodesForProviderAll(id))
	writeJSON(w, http.StatusOK, synced)
}

func (s *Server) handleDeleteRelayProvider(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid relay provider id")
		return
	}
	if _, err := s.store.GetRelayProvider(id); err != nil {
		writeError(w, http.StatusNotFound, "relay provider not found")
		return
	}
	affected := s.affectedNodesForProviderAll(id)
	if err := s.store.DeleteRelayProvider(id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.ws.PushConfigToNodes(affected)
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

// --- Relay Routes ---

type relayRouteUpsertRequest struct {
	Name             string   `json:"name"`
	Tags             []string `json:"tags"`
	Enabled          *bool    `json:"enabled"`
	Mode             string   `json:"mode"`
	PoolID           *int64   `json:"pool_id"`
	ProviderID       *int64   `json:"provider_id"`
	EntryNodeID      *int64   `json:"entry_node_id"`
	EntryHost        string   `json:"entry_host"`
	EntryListen      string   `json:"entry_listen"`
	EntryPort        int      `json:"entry_port"`
	ShareHost        string   `json:"share_host"`
	Network          string   `json:"network"`
	TargetInboundID  *int64   `json:"target_inbound_id"`
	TargetAddr       string   `json:"target_addr"`
	ExitNodeID       *int64   `json:"exit_node_id"`
	ExitInboundID    *int64   `json:"exit_inbound_id"`
	ChainProxies     []string `json:"chain_proxies"`
	ChainFilter      string   `json:"chain_filter"`
	ChainStrategy    string   `json:"chain_strategy"`
	ChainTestURL     string   `json:"chain_test_url"`
	ChainInterval    int      `json:"chain_interval"`
	ChainTolerance   int      `json:"chain_tolerance"`
	ChainExposeGroup bool     `json:"chain_expose_group"`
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
		Name:             req.Name,
		Tags:             model.NormalizeTags(req.Tags),
		Enabled:          enabled,
		Mode:             model.NormalizeRelayRouteMode(req.Mode),
		PoolID:           req.PoolID,
		ProviderID:       req.ProviderID,
		EntryNodeID:      req.EntryNodeID,
		EntryHost:        req.EntryHost,
		EntryListen:      req.EntryListen,
		EntryPort:        req.EntryPort,
		ShareHost:        req.ShareHost,
		Network:          req.Network,
		TargetInboundID:  req.TargetInboundID,
		TargetAddr:       req.TargetAddr,
		ExitNodeID:       req.ExitNodeID,
		ExitInboundID:    req.ExitInboundID,
		ChainProxies:     req.ChainProxies,
		ChainFilter:      req.ChainFilter,
		ChainStrategy:    req.ChainStrategy,
		ChainTestURL:     req.ChainTestURL,
		ChainInterval:    req.ChainInterval,
		ChainTolerance:   req.ChainTolerance,
		ChainExposeGroup: req.ChainExposeGroup,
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
	if req.Tags != nil {
		existing.Tags = model.NormalizeTags(req.Tags)
	}
	if req.Enabled != nil {
		existing.Enabled = *req.Enabled
	}
	if strings.TrimSpace(req.Mode) != "" {
		existing.Mode = model.NormalizeRelayRouteMode(req.Mode)
	}
	existing.PoolID = req.PoolID
	existing.ProviderID = req.ProviderID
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
	existing.ChainProxies = req.ChainProxies
	existing.ChainFilter = req.ChainFilter
	existing.ChainStrategy = req.ChainStrategy
	existing.ChainTestURL = req.ChainTestURL
	existing.ChainInterval = req.ChainInterval
	existing.ChainTolerance = req.ChainTolerance
	existing.ChainExposeGroup = req.ChainExposeGroup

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

func (s *Server) handleResetRelayRouteTraffic(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid relay route id")
		return
	}
	if _, err := s.store.GetRelayRoute(id); err != nil {
		writeError(w, http.StatusNotFound, "relay route not found")
		return
	}
	if err := s.store.ResetRelayRouteTraffic(id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if reloaded, err := s.store.GetRelayRoute(id); err == nil {
		writeJSON(w, http.StatusOK, reloaded)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}
