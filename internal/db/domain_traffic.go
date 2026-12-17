package db

import (
	"database/sql"
	"strings"
	"time"

	"github.com/mihob/mihob/internal/model"
)

// DomainTrafficEntry represents a single aggregated (user, domain) traffic delta for a node.
type DomainTrafficEntry struct {
	UserID   int64
	Domain   string
	Upload   int64
	Download int64
}

func NormalizeNodeFilter(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "normal":
		return "normal"
	case "abnormal":
		return "abnormal"
	default:
		return "all"
	}
}

func computeNodeStatus(exists bool, enabled int, expireAt sql.NullTime, now time.Time) string {
	if !exists {
		return model.NodeStatusDeleted
	}
	if enabled != 1 {
		return model.NodeStatusDisabled
	}
	if expireAt.Valid && now.After(expireAt.Time) {
		return model.NodeStatusExpired
	}
	return model.NodeStatusNormal
}

func matchNodeStatusFilter(status, filter string) bool {
	switch NormalizeNodeFilter(filter) {
	case "normal":
		return status == model.NodeStatusNormal
	case "abnormal":
		return status != model.NodeStatusNormal
	default:
		return true
	}
}

// RecordDomainTrafficBatch upserts daily domain traffic entries in a single transaction.
func (s *Store) RecordDomainTrafficBatch(nodeID int64, entries []DomainTrafficEntry, now time.Time) error {
	if nodeID <= 0 || len(entries) == 0 {
		return nil
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	bucketDay := now.UTC().Format("2006-01-02")

	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	stmt, err := tx.Prepare(
		`INSERT INTO traffic_domain_daily(bucket_day, node_id, user_id, domain, upload, download)
		 VALUES(?, ?, ?, ?, ?, ?)
		 ON CONFLICT(bucket_day, node_id, user_id, domain)
		 DO UPDATE SET upload = upload + excluded.upload, download = download + excluded.download`,
	)
	if err != nil {
		return err
	}
	defer stmt.Close()

	for _, e := range entries {
		domain := strings.ToLower(strings.TrimSpace(e.Domain))
		if domain == "" || (e.Upload <= 0 && e.Download <= 0) {
			continue
		}
		uid := max(e.UserID, int64(0))
		if _, err := stmt.Exec(bucketDay, nodeID, uid, domain, max(e.Upload, int64(0)), max(e.Download, int64(0))); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func windowDayBounds(w TrafficWindow) (sinceDay, untilDay string) {
	if len(w.SinceUTCBkt) >= 10 {
		sinceDay = w.SinceUTCBkt[:10]
	}
	if len(w.UntilUTCBkt) >= 10 {
		untilDay = w.UntilUTCBkt[:10]
	}
	return sinceDay, untilDay
}

// QueryDomainTraffic returns aggregated root-domain traffic and (node x user x domain) breakdown.
func (s *Store) QueryDomainTraffic(
	w TrafficWindow,
	nodeFilter string,
	nodeID int64,
	userID int64,
	search string,
	limit int,
) (*model.DomainTrafficReport, error) {
	normFilter := NormalizeNodeFilter(nodeFilter)
	if limit <= 0 || limit > 500 {
		limit = 200
	}

	st, _ := s.GetSystemSettings()
	enabled := false
	retDays := 30
	if st != nil {
		enabled = st.DomainStatsEnabled
		if st.DomainStatsRetentionDays > 0 {
			retDays = st.DomainStatsRetentionDays
		}
	}

	out := &model.DomainTrafficReport{
		Enabled:       enabled,
		RetentionDays: retDays,
		Range:         w.RangeKey,
		Start:         w.StartDate,
		End:           w.EndDate,
		Timezone:      w.TimezoneName,
		NodeFilter:    normFilter,
		NodeID:        nodeID,
		UserID:        userID,
		Domains:       []model.DomainTrafficStat{},
		Details:       []model.DomainTrafficDetail{},
	}

	conds := []string{"t.node_id > 0", "t.domain != ''"}
	var args []any
	sinceDay, untilDay := windowDayBounds(w)
	if sinceDay != "" {
		conds = append(conds, "t.bucket_day >= ?")
		args = append(args, sinceDay)
	}
	if untilDay != "" {
		conds = append(conds, "t.bucket_day <= ?")
		args = append(args, untilDay)
	}
	if nodeID > 0 {
		conds = append(conds, "t.node_id = ?")
		args = append(args, nodeID)
	}
	if userID > 0 {
		conds = append(conds, "t.user_id = ?")
		args = append(args, userID)
	}
	if q := strings.ToLower(strings.TrimSpace(search)); q != "" {
		conds = append(conds, "t.domain LIKE ?")
		args = append(args, "%"+q+"%")
	}

	now := time.Now().UTC()
	rdb := s.rdb()

	// Push nodeStatusFilter into SQL using exact Go-evaluated node status IDs
	// (avoids SQLite datetime format comparison pitfalls while enabling SQL LIMIT).
	if normFilter == "normal" || normFilter == "abnormal" {
		normalIDs := make([]int64, 0, 32)
		nRows, nErr := rdb.Query(`SELECT id, enabled, expire_at FROM nodes`)
		if nErr != nil {
			return nil, nErr
		}
		for nRows.Next() {
			var nid int64
			var en int
			var exp sql.NullTime
			if nRows.Scan(&nid, &en, &exp) == nil {
				if computeNodeStatus(true, en, exp, now) == model.NodeStatusNormal {
					normalIDs = append(normalIDs, nid)
				}
			}
		}
		nRowsErr := nRows.Err()
		_ = nRows.Close()
		if nRowsErr != nil {
			return nil, nRowsErr
		}

		if normFilter == "normal" {
			if len(normalIDs) == 0 {
				return out, nil
			}
			placeholders := strings.Repeat("?,", len(normalIDs))
			conds = append(conds, "t.node_id IN ("+placeholders[:len(placeholders)-1]+")")
			for _, id := range normalIDs {
				args = append(args, id)
			}
		} else if len(normalIDs) > 0 {
			placeholders := strings.Repeat("?,", len(normalIDs))
			conds = append(conds, "t.node_id NOT IN ("+placeholders[:len(placeholders)-1]+")")
			for _, id := range normalIDs {
				args = append(args, id)
			}
		}
	}

	whereClause := strings.Join(conds, " AND ")

	// 1. Total summary across all matching rows (single aggregate query).
	var sumUp, sumDown sql.NullInt64
	if err := rdb.QueryRow(
		`SELECT COALESCE(SUM(t.upload), 0), COALESCE(SUM(t.download), 0)
		 FROM traffic_domain_daily t
		 WHERE `+whereClause,
		args...,
	).Scan(&sumUp, &sumDown); err != nil {
		return nil, err
	}
	out.Summary.Upload = sumUp.Int64
	out.Summary.Download = sumDown.Int64
	out.Summary.Total = sumUp.Int64 + sumDown.Int64
	if out.Summary.Total == 0 {
		return out, nil
	}

	// 2. Top-N domains bounded directly in SQL.
	domArgs := append(append([]any{}, args...), limit)
	domRows, err := rdb.Query(
		`SELECT t.domain,
		        SUM(t.upload) AS up_sum,
		        SUM(t.download) AS down_sum,
		        COUNT(DISTINCT t.node_id) AS node_cnt,
		        COUNT(DISTINCT CASE WHEN t.user_id > 0 THEN t.user_id END) AS user_cnt
		 FROM traffic_domain_daily t
		 WHERE `+whereClause+`
		 GROUP BY t.domain
		 HAVING (up_sum + down_sum) > 0
		 ORDER BY (up_sum + down_sum) DESC, t.domain ASC
		 LIMIT ?`,
		domArgs...,
	)
	if err != nil {
		return nil, err
	}
	domains := make([]model.DomainTrafficStat, 0, min(limit, 64))
	topNames := make([]any, 0, min(limit, 64))
	for domRows.Next() {
		var st model.DomainTrafficStat
		if err := domRows.Scan(&st.Domain, &st.Upload, &st.Download, &st.NodeCount, &st.UserCount); err != nil {
			_ = domRows.Close()
			return nil, err
		}
		st.Total = st.Upload + st.Download
		domains = append(domains, st)
		topNames = append(topNames, st.Domain)
	}
	if err := domRows.Err(); err != nil {
		_ = domRows.Close()
		return nil, err
	}
	_ = domRows.Close()

	if len(domains) == 0 {
		return out, nil
	}

	// 3. Top-2000 breakdown details restricted strictly to returned top domains.
	domPlaceholders := strings.Repeat("?,", len(topNames))
	detWhere := whereClause + " AND t.domain IN (" + domPlaceholders[:len(domPlaceholders)-1] + ")"
	detArgs := make([]any, 0, len(args)+len(topNames)+1)
	detArgs = append(detArgs, args...)
	detArgs = append(detArgs, topNames...)
	detArgs = append(detArgs, 2000)

	detRows, err := rdb.Query(
		`SELECT t.domain, t.node_id, COALESCE(n.name, dn.name, '#' || t.node_id),
		        CASE WHEN n.id IS NOT NULL THEN 1 ELSE 0 END AS node_exists,
		        COALESCE(n.enabled, 0), n.expire_at,
		        t.user_id, COALESCE(NULLIF(TRIM(u.remark), ''), u.username, CASE WHEN t.user_id > 0 THEN '#' || t.user_id ELSE '' END),
		        SUM(t.upload) AS up_sum, SUM(t.download) AS down_sum
		 FROM traffic_domain_daily t
		 LEFT JOIN nodes n ON n.id = t.node_id
		 LEFT JOIN deleted_nodes dn ON dn.id = t.node_id
		 LEFT JOIN users u ON u.id = t.user_id
		 WHERE `+detWhere+`
		 GROUP BY t.domain, t.node_id, t.user_id
		 HAVING (up_sum + down_sum) > 0
		 ORDER BY (up_sum + down_sum) DESC, t.domain ASC, t.node_id ASC
		 LIMIT ?`,
		detArgs...,
	)
	if err != nil {
		return nil, err
	}
	defer detRows.Close()

	details := make([]model.DomainTrafficDetail, 0, min(len(domains)*4, 256))
	for detRows.Next() {
		var (
			domain     string
			nid        int64
			nodeName   string
			nodeExists int
			nodeEn     int
			nodeExp    sql.NullTime
			uid        int64
			username   string
			up         int64
			down       int64
		)
		if err := detRows.Scan(&domain, &nid, &nodeName, &nodeExists, &nodeEn, &nodeExp, &uid, &username, &up, &down); err != nil {
			return nil, err
		}
		details = append(details, model.DomainTrafficDetail{
			Domain:     domain,
			NodeID:     nid,
			NodeName:   nodeName,
			NodeStatus: computeNodeStatus(nodeExists == 1, nodeEn, nodeExp, now),
			UserID:     uid,
			Username:   username,
			Upload:     up,
			Download:   down,
			Total:      up + down,
		})
	}
	if err := detRows.Err(); err != nil {
		return nil, err
	}

	out.Domains = domains
	out.Details = details
	return out, nil
}
