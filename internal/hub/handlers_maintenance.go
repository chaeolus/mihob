package hub

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/mihob/mihob/internal/model"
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
	if !s.maintMu.TryLock() {
		writeError(w, http.StatusConflict, "another database maintenance operation is in progress")
		return
	}
	defer s.maintMu.Unlock()
	beforeBytes, afterBytes, err := s.store.VacuumAndCheckpoint()
	if err != nil {
		writeInternalError(w, "database.vacuum", err)
		return
	}
	stats, err := s.store.GetDatabaseStats()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	reclaimed := max(beforeBytes-afterBytes, 0)
	writeJSON(w, http.StatusOK, map[string]any{
		"before_bytes":    beforeBytes,
		"after_bytes":     afterBytes,
		"reclaimed_bytes": reclaimed,
		"stats":           stats,
	})
}

type parsedCleanupDateRange struct {
	active       bool
	startStr     string
	endStr       string
	startLoc     time.Time
	endExclusive time.Time
	sinceUTCBkt  string
	untilUTCBkt  string
}

func parseCleanupDateRange(startRaw, endRaw string, loc *time.Location) (parsedCleanupDateRange, error) {
	startStr := strings.TrimSpace(startRaw)
	endStr := strings.TrimSpace(endRaw)
	if startStr == "" && endStr == "" {
		return parsedCleanupDateRange{}, nil
	}
	if startStr == "" || endStr == "" {
		return parsedCleanupDateRange{}, fmt.Errorf("start and end dates are both required (YYYY-MM-DD)")
	}
	if loc == nil {
		loc = time.UTC
	}
	startDay, err1 := time.ParseInLocation("2006-01-02", startStr, loc)
	endDay, err2 := time.ParseInLocation("2006-01-02", endStr, loc)
	if err1 != nil || err2 != nil {
		return parsedCleanupDateRange{}, fmt.Errorf("invalid date format, expected YYYY-MM-DD")
	}
	if endDay.Before(startDay) {
		return parsedCleanupDateRange{}, fmt.Errorf("end date cannot be before start date")
	}
	endHourLoc := time.Date(endDay.Year(), endDay.Month(), endDay.Day(), 23, 0, 0, 0, loc)
	return parsedCleanupDateRange{
		active:       true,
		startStr:     startStr,
		endStr:       endStr,
		startLoc:     startDay,
		endExclusive: endDay.AddDate(0, 0, 1),
		sinceUTCBkt:  startDay.UTC().Format("2006-01-02 15:00"),
		untilUTCBkt:  endHourLoc.UTC().Format("2006-01-02 15:00"),
	}, nil
}

func (s *Server) handleCleanupDatabase(w http.ResponseWriter, r *http.Request) {
	var req struct {
		TrafficOlderThanDays          int    `json:"traffic_older_than_days"`
		TrafficClearAll               bool   `json:"traffic_clear_all"`
		TrafficStart                  string `json:"traffic_start"`
		TrafficEnd                    string `json:"traffic_end"`
		DomainTrafficOlderThanDays    int    `json:"domain_traffic_older_than_days"`
		DomainTrafficClearAll         bool   `json:"domain_traffic_clear_all"`
		DomainTrafficStart            string `json:"domain_traffic_start"`
		DomainTrafficEnd              string `json:"domain_traffic_end"`
		ClearNotificationLogs         bool   `json:"clear_notification_logs"`
		ClearDeletedNodeTraffic       bool   `json:"clear_deleted_node_traffic"`
		DeleteExpiredOfflineNodesDays int    `json:"delete_expired_offline_nodes_days"`
		DeleteAllExpiredOfflineNodes  bool   `json:"delete_all_expired_offline_nodes"`
		ExpiredNodesStart             string `json:"expired_nodes_start"`
		ExpiredNodesEnd               string `json:"expired_nodes_end"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.TrafficOlderThanDays < 0 || req.DomainTrafficOlderThanDays < 0 || req.DeleteExpiredOfflineNodesDays < 0 {
		writeError(w, http.StatusBadRequest, "days parameters must be >= 0")
		return
	}

	_, loc := s.store.GetEffectiveLocation()
	trafficRange, err := parseCleanupDateRange(req.TrafficStart, req.TrafficEnd, loc)
	if err != nil {
		writeError(w, http.StatusBadRequest, "traffic range: "+err.Error())
		return
	}
	domainRange, err := parseCleanupDateRange(req.DomainTrafficStart, req.DomainTrafficEnd, loc)
	if err != nil {
		writeError(w, http.StatusBadRequest, "domain traffic range: "+err.Error())
		return
	}
	expiredRange, err := parseCleanupDateRange(req.ExpiredNodesStart, req.ExpiredNodesEnd, loc)
	if err != nil {
		writeError(w, http.StatusBadRequest, "expired nodes range: "+err.Error())
		return
	}

	hasTrafficAction := req.TrafficClearAll || trafficRange.active || req.TrafficOlderThanDays > 0
	hasDomainAction := req.DomainTrafficClearAll || domainRange.active || req.DomainTrafficOlderThanDays > 0
	hasExpiredAction := req.DeleteAllExpiredOfflineNodes || expiredRange.active || req.DeleteExpiredOfflineNodesDays > 0

	if !hasTrafficAction &&
		!hasDomainAction &&
		!req.ClearNotificationLogs &&
		!req.ClearDeletedNodeTraffic &&
		!hasExpiredAction {
		writeError(w, http.StatusBadRequest, "select at least one cleanup action")
		return
	}

	var trafficDeleted, logsDeleted int64
	if req.TrafficClearAll {
		n, err := s.store.ClearAllTrafficHistory()
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		trafficDeleted = n
		if req.ClearNotificationLogs {
			_, lDel, err := s.store.CleanupMaintenanceData(0, true)
			if err != nil {
				writeError(w, http.StatusInternalServerError, err.Error())
				return
			}
			logsDeleted = lDel
		}
	} else if trafficRange.active {
		n, err := s.store.PruneTrafficHistoryRange(trafficRange.sinceUTCBkt, trafficRange.untilUTCBkt)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		trafficDeleted = n
		if req.ClearNotificationLogs {
			_, lDel, err := s.store.CleanupMaintenanceData(0, true)
			if err != nil {
				writeError(w, http.StatusInternalServerError, err.Error())
				return
			}
			logsDeleted = lDel
		}
	} else {
		tDel, lDel, err := s.store.CleanupMaintenanceData(req.TrafficOlderThanDays, req.ClearNotificationLogs)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		trafficDeleted = tDel
		logsDeleted = lDel
	}

	var domainTrafficDeleted int64
	if req.DomainTrafficClearAll {
		n, err := s.store.ClearAllDomainTraffic()
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		domainTrafficDeleted = n
	} else if domainRange.active {
		n, err := s.store.PruneDomainTrafficRange(domainRange.startStr, domainRange.endStr)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		domainTrafficDeleted = n
	} else if req.DomainTrafficOlderThanDays > 0 {
		n, err := s.store.PruneOldDomainTraffic(req.DomainTrafficOlderThanDays)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		domainTrafficDeleted = n
	}

	var expiredNodesDeleted int64
	if hasExpiredAction {
		now := time.Now().UTC()
		grace := time.Duration(req.DeleteExpiredOfflineNodesDays) * 24 * time.Hour
		startUTC := expiredRange.startLoc.UTC()
		endExclUTC := expiredRange.endExclusive.UTC()

		matchesExpiredTarget := func(n model.Node) bool {
			if n.ExpireAt == nil || n.CanAutoRenew() || !n.IsExpired(now) {
				return false
			}
			if s.ws != nil && s.ws.IsNodeOnline(n.ID) {
				return false
			}
			if req.DeleteAllExpiredOfflineNodes {
				return true
			}
			if expiredRange.active {
				return !n.ExpireAt.Before(startUTC) && n.ExpireAt.Before(endExclUTC)
			}
			return now.Sub(*n.ExpireAt) >= grace
		}

		nodes, err := s.store.ListNodes()
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		var affectedNodes []int64
		if s.ws != nil {
			if g, gErr := s.ws.BuildTopologyEdgesOnly(); gErr == nil && g != nil {
				for _, n := range nodes {
					if matchesExpiredTarget(n) {
						affectedNodes = append(affectedNodes, g.TargetsByNode[n.ID]...)
						affectedNodes = append(affectedNodes, g.ReferrersByNode[n.ID]...)
					}
				}
			}
		}
		for _, n := range nodes {
			if !matchesExpiredTarget(n) {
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
