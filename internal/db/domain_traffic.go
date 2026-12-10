package db

import (
	"database/sql"
	"sort"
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

	rows, err := s.db.Query(
		`SELECT t.domain, t.node_id, COALESCE(n.name, dn.name, '#' || t.node_id),
		        CASE WHEN n.id IS NOT NULL THEN 1 ELSE 0 END AS node_exists,
		        COALESCE(n.enabled, 0), n.expire_at,
		        t.user_id, COALESCE(u.username, CASE WHEN t.user_id > 0 THEN '#' || t.user_id ELSE '' END),
		        SUM(t.upload) AS up_sum, SUM(t.download) AS down_sum
		 FROM traffic_domain_daily t
		 LEFT JOIN nodes n ON n.id = t.node_id
		 LEFT JOIN deleted_nodes dn ON dn.id = t.node_id
		 LEFT JOIN users u ON u.id = t.user_id
		 WHERE `+strings.Join(conds, " AND ")+`
		 GROUP BY t.domain, t.node_id, t.user_id
		 HAVING (up_sum + down_sum) > 0
		 ORDER BY (up_sum + down_sum) DESC`,
		args...,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	now := time.Now().UTC()
	type domAcc struct {
		stat  model.DomainTrafficStat
		nodes map[int64]bool
		users map[int64]bool
	}
	byDomain := map[string]*domAcc{}
	allDetails := make([]model.DomainTrafficDetail, 0)

	for rows.Next() {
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
		if err := rows.Scan(&domain, &nid, &nodeName, &nodeExists, &nodeEn, &nodeExp, &uid, &username, &up, &down); err != nil {
			return nil, err
		}
		status := computeNodeStatus(nodeExists == 1, nodeEn, nodeExp, now)
		if !matchNodeStatusFilter(status, normFilter) {
			continue
		}
		total := up + down
		out.Summary.Upload += up
		out.Summary.Download += down
		out.Summary.Total += total

		acc, ok := byDomain[domain]
		if !ok {
			acc = &domAcc{
				stat:  model.DomainTrafficStat{Domain: domain},
				nodes: map[int64]bool{},
				users: map[int64]bool{},
			}
			byDomain[domain] = acc
		}
		acc.stat.Upload += up
		acc.stat.Download += down
		acc.stat.Total += total
		acc.nodes[nid] = true
		if uid > 0 {
			acc.users[uid] = true
		}

		allDetails = append(allDetails, model.DomainTrafficDetail{
			Domain:     domain,
			NodeID:     nid,
			NodeName:   nodeName,
			NodeStatus: status,
			UserID:     uid,
			Username:   username,
			Upload:     up,
			Download:   down,
			Total:      total,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	domains := make([]model.DomainTrafficStat, 0, len(byDomain))
	for _, acc := range byDomain {
		acc.stat.NodeCount = len(acc.nodes)
		acc.stat.UserCount = len(acc.users)
		domains = append(domains, acc.stat)
	}
	sort.Slice(domains, func(i, j int) bool {
		if domains[i].Total != domains[j].Total {
			return domains[i].Total > domains[j].Total
		}
		return domains[i].Domain < domains[j].Domain
	})
	if len(domains) > limit {
		domains = domains[:limit]
	}

	// Keep details matching returned top domains (capped cleanly for payload hygiene)
	keptDomains := make(map[string]bool, len(domains))
	for _, d := range domains {
		keptDomains[d.Domain] = true
	}
	filteredDetails := make([]model.DomainTrafficDetail, 0, min(len(allDetails), limit*4))
	for _, item := range allDetails {
		if !keptDomains[item.Domain] {
			continue
		}
		filteredDetails = append(filteredDetails, item)
	}
	sort.Slice(filteredDetails, func(i, j int) bool {
		if filteredDetails[i].Total != filteredDetails[j].Total {
			return filteredDetails[i].Total > filteredDetails[j].Total
		}
		if filteredDetails[i].Domain != filteredDetails[j].Domain {
			return filteredDetails[i].Domain < filteredDetails[j].Domain
		}
		return filteredDetails[i].NodeID < filteredDetails[j].NodeID
	})
	if len(filteredDetails) > 2000 {
		filteredDetails = filteredDetails[:2000]
	}

	out.Domains = domains
	out.Details = filteredDetails
	return out, nil
}
