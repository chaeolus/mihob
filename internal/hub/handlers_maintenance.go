package hub

import (
	"net/http"
	"time"
)

type runtimeConfigInfo struct {
	ConfigPath           string   `json:"config_path"`
	DataDir              string   `json:"data_dir"`
	Version              string   `json:"version"`
	TrafficRetentionDays int      `json:"traffic_retention_days"`
	TrustProxy           bool     `json:"trust_proxy"`
	AllowPrivateWebhook  bool     `json:"allow_private_webhook"`
	CORSOrigins          []string `json:"cors_origins"`
}

func (s *Server) runtimeInfo() runtimeConfigInfo {
	origins := s.effectiveCORSOrigins()
	if origins == nil {
		origins = []string{}
	}
	return runtimeConfigInfo{
		ConfigPath:           s.configPath,
		DataDir:              s.dataDir,
		Version:              s.version,
		TrafficRetentionDays: s.effectiveTrafficRetentionDays(),
		TrustProxy:           s.effectiveTrustProxy(),
		AllowPrivateWebhook:  s.effectiveAllowPrivateWebhook(),
		CORSOrigins:          origins,
	}
}

func (s *Server) handleGetDatabaseStats(w http.ResponseWriter, r *http.Request) {
	stats, err := s.store.GetDatabaseStats()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"stats":   stats,
		"runtime": s.runtimeInfo(),
	})
}

func (s *Server) handleVacuumDatabase(w http.ResponseWriter, r *http.Request) {
	beforeBytes, afterBytes, err := s.store.VacuumAndCheckpoint()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	stats, err := s.store.GetDatabaseStats()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	reclaimed := beforeBytes - afterBytes
	if reclaimed < 0 {
		reclaimed = 0
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"before_bytes":    beforeBytes,
		"after_bytes":     afterBytes,
		"reclaimed_bytes": reclaimed,
		"stats":           stats,
	})
}

func (s *Server) handleCleanupDatabase(w http.ResponseWriter, r *http.Request) {
	var req struct {
		TrafficOlderThanDays          int  `json:"traffic_older_than_days"`
		DomainTrafficOlderThanDays    int  `json:"domain_traffic_older_than_days"`
		ClearNotificationLogs         bool `json:"clear_notification_logs"`
		ClearDeletedNodeTraffic       bool `json:"clear_deleted_node_traffic"`
		DeleteExpiredOfflineNodesDays int  `json:"delete_expired_offline_nodes_days"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.TrafficOlderThanDays < 0 || req.DomainTrafficOlderThanDays < 0 || req.DeleteExpiredOfflineNodesDays < 0 {
		writeError(w, http.StatusBadRequest, "days parameters must be >= 0")
		return
	}
	if req.TrafficOlderThanDays == 0 &&
		req.DomainTrafficOlderThanDays == 0 &&
		!req.ClearNotificationLogs &&
		!req.ClearDeletedNodeTraffic &&
		req.DeleteExpiredOfflineNodesDays == 0 {
		writeError(w, http.StatusBadRequest, "select at least one cleanup action")
		return
	}

	trafficDeleted, logsDeleted, err := s.store.CleanupMaintenanceData(req.TrafficOlderThanDays, req.ClearNotificationLogs)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	var domainTrafficDeleted int64
	if req.DomainTrafficOlderThanDays > 0 {
		n, err := s.store.PruneOldDomainTraffic(req.DomainTrafficOlderThanDays)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		domainTrafficDeleted = n
	}

	var expiredNodesDeleted int64
	if req.DeleteExpiredOfflineNodesDays > 0 {
		now := time.Now().UTC()
		grace := time.Duration(req.DeleteExpiredOfflineNodesDays) * 24 * time.Hour
		nodes, err := s.store.ListNodes()
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		var affectedNodes []int64
		if s.ws != nil {
			if _, g, gErr := s.ws.BuildServerGenOptions(); gErr == nil && g != nil {
				for _, n := range nodes {
					if n.ExpireAt != nil && !n.CanAutoRenew() && n.IsExpired(now) && now.Sub(*n.ExpireAt) >= grace && !s.ws.IsNodeOnline(n.ID) {
						affectedNodes = append(affectedNodes, g.TargetsByNode[n.ID]...)
						affectedNodes = append(affectedNodes, g.ReferrersByNode[n.ID]...)
					}
				}
			}
		}
		for _, n := range nodes {
			if n.ExpireAt == nil || n.CanAutoRenew() || !n.IsExpired(now) {
				continue
			}
			if now.Sub(*n.ExpireAt) < grace {
				continue
			}
			if s.ws != nil && s.ws.IsNodeOnline(n.ID) {
				continue
			}
			if err := s.store.DeleteNode(n.ID); err != nil {
				writeError(w, http.StatusInternalServerError, err.Error())
				return
			}
			if s.notify != nil {
				s.notify.OnNodeDeleted(n.ID)
			}
			if s.ws != nil {
				s.ws.DisconnectNode(n.ID)
			}
			expiredNodesDeleted++
		}
		if len(affectedNodes) > 0 && s.ws != nil {
			s.ws.PushConfigToNodes(affectedNodes)
		}
	}

	var deletedNodeTrafficRemoved, deletedNodesRemoved int64
	if req.ClearDeletedNodeTraffic {
		tDel, dDel, err := s.store.CleanupDeletedNodeTraffic()
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		deletedNodeTrafficRemoved = tDel
		deletedNodesRemoved = dDel
	}

	stats, err := s.store.GetDatabaseStats()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"traffic_deleted":              trafficDeleted,
		"domain_traffic_deleted":       domainTrafficDeleted,
		"logs_deleted":                 logsDeleted,
		"deleted_node_traffic_removed": deletedNodeTrafficRemoved,
		"deleted_nodes_removed":        deletedNodesRemoved,
		"expired_nodes_deleted":        expiredNodesDeleted,
		"stats":                        stats,
	})
}
