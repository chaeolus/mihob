package db

import (
	"database/sql"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/mihob/mihob/internal/model"
)

func scanTemplate(row interface{ Scan(...any) error }) (*model.Template, error) {
	var t model.Template
	var isDef int
	err := row.Scan(&t.ID, &t.Kind, &t.Name, &t.Description, &t.Content, &isDef, &t.CreatedAt, &t.UpdatedAt)
	if err != nil {
		return nil, err
	}
	t.Kind = model.NormalizeTemplateKind(t.Kind)
	t.IsDefault = isDef == 1
	return &t, nil
}

const templateSelectCols = `id, kind, name, description, content, is_default, created_at, updated_at`

func (s *Store) ListTemplates() ([]model.Template, error) {
	rows, err := s.db.Query(
		`SELECT ` + templateSelectCols + `
		 FROM templates ORDER BY kind ASC, is_default DESC, id DESC`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.Template{}
	for rows.Next() {
		t, err := scanTemplate(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *t)
	}
	return out, rows.Err()
}

func (s *Store) ListTemplatesByKind(kind string) ([]model.Template, error) {
	rows, err := s.db.Query(
		`SELECT `+templateSelectCols+`
		 FROM templates WHERE kind = ? ORDER BY is_default DESC, id DESC`,
		model.NormalizeTemplateKind(kind),
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.Template{}
	for rows.Next() {
		t, err := scanTemplate(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *t)
	}
	return out, rows.Err()
}

func (s *Store) GetTemplate(id int64) (*model.Template, error) {
	return scanTemplate(s.db.QueryRow(
		`SELECT `+templateSelectCols+` FROM templates WHERE id = ?`,
		id,
	))
}

func (s *Store) GetDefaultTemplateByKind(kind string) (*model.Template, error) {
	return scanTemplate(s.db.QueryRow(
		`SELECT `+templateSelectCols+`
		 FROM templates WHERE kind = ? ORDER BY is_default DESC, id ASC LIMIT 1`,
		model.NormalizeTemplateKind(kind),
	))
}

func (s *Store) GetDefaultTemplate() (*model.Template, error) {
	return s.GetDefaultTemplateByKind(model.TemplateKindClient)
}

func (s *Store) GetDefaultServerTemplate() (*model.Template, error) {
	return s.GetDefaultTemplateByKind(model.TemplateKindServer)
}

func (s *Store) CreateTemplate(t *model.Template) error {
	now := time.Now().UTC()
	t.Kind = model.NormalizeTemplateKind(t.Kind)
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if t.IsDefault {
		if _, err := tx.Exec(`UPDATE templates SET is_default = 0 WHERE kind = ?`, t.Kind); err != nil {
			return err
		}
	}
	res, err := tx.Exec(
		`INSERT INTO templates(kind, name, description, content, is_default, created_at, updated_at) VALUES(?, ?, ?, ?, ?, ?, ?)`,
		t.Kind, t.Name, t.Description, t.Content, boolToInt(t.IsDefault), now, now,
	)
	if err != nil {
		return err
	}
	t.ID, _ = res.LastInsertId()
	t.CreatedAt = now
	t.UpdatedAt = now
	return tx.Commit()
}

func (s *Store) UpdateTemplate(t *model.Template) error {
	t.Kind = model.NormalizeTemplateKind(t.Kind)
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if t.IsDefault {
		if _, err := tx.Exec(`UPDATE templates SET is_default = 0 WHERE kind = ?`, t.Kind); err != nil {
			return err
		}
	}
	_, err = tx.Exec(
		`UPDATE templates SET name=?, description=?, content=?, is_default=?, updated_at=? WHERE id=?`,
		t.Name, t.Description, t.Content, boolToInt(t.IsDefault), time.Now().UTC(), t.ID,
	)
	if err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) DeleteTemplate(id int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.Exec(`UPDATE nodes SET server_template_id = NULL WHERE server_template_id = ?`, id); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM templates WHERE id = ?`, id); err != nil {
		return err
	}
	return tx.Commit()
}

// --- Hourly Traffic Aggregation ---

func (s *Store) RecordTrafficHourly(nodeID, up, down int64) error {
	if up <= 0 && down <= 0 {
		return nil
	}
	bucket := time.Now().UTC().Format("2006-01-02 15:00")
	_, err := s.db.Exec(
		`INSERT INTO traffic_hourly(bucket, node_id, upload, download) VALUES(?, ?, ?, ?)
		 ON CONFLICT(bucket, node_id) DO UPDATE SET upload = upload + excluded.upload, download = download + excluded.download`,
		bucket, nodeID, up, down,
	)
	return err
}

func (s *Store) RecordUserTrafficHourly(userID, up, down int64) error {
	if userID <= 0 || (up <= 0 && down <= 0) {
		return nil
	}
	bucket := time.Now().UTC().Format("2006-01-02 15:00")
	_, err := s.db.Exec(
		`INSERT INTO traffic_user_hourly(bucket, user_id, upload, download) VALUES(?, ?, ?, ?)
		 ON CONFLICT(bucket, user_id) DO UPDATE SET upload = upload + excluded.upload, download = download + excluded.download`,
		bucket, userID, up, down,
	)
	return err
}

func (s *Store) RecordUserNodeTrafficHourly(userID, nodeID, up, down int64) error {
	if userID <= 0 || nodeID <= 0 || (up <= 0 && down <= 0) {
		return nil
	}
	bucket := time.Now().UTC().Format("2006-01-02 15:00")
	_, err := s.db.Exec(
		`INSERT INTO traffic_user_node_hourly(bucket, user_id, node_id, upload, download) VALUES(?, ?, ?, ?, ?)
		 ON CONFLICT(bucket, user_id, node_id) DO UPDATE SET upload = upload + excluded.upload, download = download + excluded.download`,
		bucket, userID, nodeID, up, down,
	)
	return err
}

func (s *Store) RecordProtocolTrafficHourly(protocol string, up, down int64) error {
	if protocol == "" || (up <= 0 && down <= 0) {
		return nil
	}
	bucket := time.Now().UTC().Format("2006-01-02 15:00")
	_, err := s.db.Exec(
		`INSERT INTO traffic_protocol_hourly(bucket, protocol, upload, download) VALUES(?, ?, ?, ?)
		 ON CONFLICT(bucket, protocol) DO UPDATE SET upload = upload + excluded.upload, download = download + excluded.download`,
		bucket, protocol, up, down,
	)
	return err
}

func (s *Store) PruneOldTrafficHourly(keepDays int) error {
	if keepDays <= 0 {
		keepDays = 95
	}
	cutoff := time.Now().UTC().AddDate(0, 0, -keepDays).Format("2006-01-02 15:00")
	for _, tbl := range []string{"traffic_hourly", "traffic_user_hourly", "traffic_user_node_hourly", "traffic_protocol_hourly"} {
		if _, err := s.db.Exec(`DELETE FROM `+tbl+` WHERE bucket < ?`, cutoff); err != nil {
			return err
		}
	}
	_, _ = s.PruneOrphanDeletedNodes()
	return nil
}

func NormalizeDashboardRange(r string) string {
	switch r {
	case "7d", "30d", "all", "custom":
		return r
	default:
		return "24h"
	}
}

type TrafficWindow struct {
	RangeKey     string
	StartDate    string
	EndDate      string
	SinceUTCBkt  string
	UntilUTCBkt  string
	ByDay        bool
	Location     *time.Location
	TimezoneName string
	Buckets      []string
}

func ResolveTrafficWindow(rangeKey, startDate, endDate string, loc *time.Location, now time.Time) (TrafficWindow, error) {
	if loc == nil {
		loc = time.UTC
	}
	norm := NormalizeDashboardRange(rangeKey)
	nowLoc := now.In(loc)
	todayLocal := time.Date(nowLoc.Year(), nowLoc.Month(), nowLoc.Day(), 0, 0, 0, 0, loc)

	w := TrafficWindow{
		RangeKey:     norm,
		Location:     loc,
		TimezoneName: loc.String(),
	}

	switch norm {
	case "24h":
		w.ByDay = false
		curHourLoc := nowLoc.Truncate(time.Hour)
		startHourLoc := curHourLoc.Add(-23 * time.Hour)
		w.SinceUTCBkt = startHourLoc.UTC().Format("2006-01-02 15:00")
		w.UntilUTCBkt = curHourLoc.UTC().Format("2006-01-02 15:00")
		w.Buckets = make([]string, 0, 24)
		for i := range 24 {
			w.Buckets = append(w.Buckets, startHourLoc.Add(time.Duration(i)*time.Hour).Format("2006-01-02 15:00"))
		}
		return w, nil

	case "7d":
		w.ByDay = true
		startDayLoc := todayLocal.AddDate(0, 0, -6)
		w.SinceUTCBkt = startDayLoc.UTC().Format("2006-01-02 15:00")
		w.Buckets = make([]string, 0, 7)
		for i := range 7 {
			w.Buckets = append(w.Buckets, startDayLoc.AddDate(0, 0, i).Format("2006-01-02"))
		}
		return w, nil

	case "30d":
		w.ByDay = true
		startDayLoc := todayLocal.AddDate(0, 0, -29)
		w.SinceUTCBkt = startDayLoc.UTC().Format("2006-01-02 15:00")
		w.Buckets = make([]string, 0, 30)
		for i := range 30 {
			w.Buckets = append(w.Buckets, startDayLoc.AddDate(0, 0, i).Format("2006-01-02"))
		}
		return w, nil

	case "all":
		w.ByDay = true
		return w, nil

	case "custom":
		startDate = strings.TrimSpace(startDate)
		endDate = strings.TrimSpace(endDate)
		if startDate == "" || endDate == "" {
			return TrafficWindow{}, fmt.Errorf("custom range requires start and end dates (YYYY-MM-DD)")
		}
		startDayLoc, err1 := time.ParseInLocation("2006-01-02", startDate, loc)
		endDayLoc, err2 := time.ParseInLocation("2006-01-02", endDate, loc)
		if err1 != nil || err2 != nil {
			return TrafficWindow{}, fmt.Errorf("invalid date format, expected YYYY-MM-DD")
		}
		if endDayLoc.Before(startDayLoc) {
			return TrafficWindow{}, fmt.Errorf("end date cannot be before start date")
		}
		spanDays := int(endDayLoc.Sub(startDayLoc)/(24*time.Hour)) + 1
		if spanDays > 731 {
			return TrafficWindow{}, fmt.Errorf("custom date range cannot exceed 731 days")
		}
		w.StartDate = startDate
		w.EndDate = endDate
		endHourLoc := time.Date(endDayLoc.Year(), endDayLoc.Month(), endDayLoc.Day(), 23, 0, 0, 0, loc)
		w.SinceUTCBkt = startDayLoc.UTC().Format("2006-01-02 15:00")
		w.UntilUTCBkt = endHourLoc.UTC().Format("2006-01-02 15:00")

		if spanDays <= 2 {
			w.ByDay = false
			totalHours := spanDays * 24
			w.Buckets = make([]string, 0, totalHours)
			for i := range totalHours {
				w.Buckets = append(w.Buckets, startDayLoc.Add(time.Duration(i)*time.Hour).Format("2006-01-02 15:00"))
			}
		} else {
			w.ByDay = true
			w.Buckets = make([]string, 0, spanDays)
			for i := range spanDays {
				w.Buckets = append(w.Buckets, startDayLoc.AddDate(0, 0, i).Format("2006-01-02"))
			}
		}
		return w, nil
	}

	return w, nil
}

func convertUTCBucket(utcBucket string, loc *time.Location, byDay bool) string {
	t, err := time.ParseInLocation("2006-01-02 15:00", utcBucket, time.UTC)
	if err != nil {
		if byDay && len(utcBucket) >= 10 {
			return utcBucket[:10]
		}
		return utcBucket
	}
	localT := t.In(loc)
	if byDay {
		return localT.Format("2006-01-02")
	}
	return localT.Format("2006-01-02 15:00")
}

func appendWindowBucketConds(conds []string, args []any, col string, w TrafficWindow) ([]string, []any) {
	if w.SinceUTCBkt != "" {
		conds = append(conds, col+" >= ?")
		args = append(args, w.SinceUTCBkt)
	}
	if w.UntilUTCBkt != "" {
		conds = append(conds, col+" <= ?")
		args = append(args, w.UntilUTCBkt)
	}
	return conds, args
}

func (s *Store) QueryTrafficSeries(w TrafficWindow) ([]model.TrafficPoint, error) {
	loc := w.Location
	if loc == nil {
		loc = time.UTC
	}
	conds := []string{"1=1"}
	var args []any
	conds, args = appendWindowBucketConds(conds, args, "bucket", w)

	rows, err := s.db.Query(
		`SELECT bucket, SUM(upload), SUM(download)
		 FROM traffic_hourly
		 WHERE `+strings.Join(conds, " AND ")+`
		 GROUP BY bucket
		 ORDER BY bucket ASC`,
		args...,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	byBucket := map[string]model.TrafficPoint{}
	earliestDay := ""
	for rows.Next() {
		var (
			utcBkt string
			up     int64
			down   int64
		)
		if err := rows.Scan(&utcBkt, &up, &down); err != nil {
			return nil, err
		}
		bkt := convertUTCBucket(utcBkt, loc, w.ByDay)
		if w.RangeKey == "all" && (earliestDay == "" || bkt < earliestDay) {
			earliestDay = bkt
		}
		p := byBucket[bkt]
		p.Bucket = bkt
		p.Upload += up
		p.Download += down
		byBucket[bkt] = p
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	if w.RangeKey == "all" {
		nowLoc := time.Now().In(loc)
		today := time.Date(nowLoc.Year(), nowLoc.Month(), nowLoc.Day(), 0, 0, 0, 0, loc)
		startDay := today.AddDate(0, 0, -6)
		if earliestDay != "" {
			if parsed, parseErr := time.ParseInLocation("2006-01-02", earliestDay, loc); parseErr == nil && parsed.Before(startDay) {
				startDay = parsed
			}
		}
		spanDays := max(int(today.Sub(startDay)/(24*time.Hour))+1, 1)
		out := make([]model.TrafficPoint, 0, spanDays)
		for d := startDay; !d.After(today); d = d.AddDate(0, 0, 1) {
			b := d.Format("2006-01-02")
			if p, ok := byBucket[b]; ok {
				out = append(out, p)
			} else {
				out = append(out, model.TrafficPoint{Bucket: b})
			}
		}
		return out, nil
	}

	out := make([]model.TrafficPoint, 0, len(w.Buckets))
	for _, b := range w.Buckets {
		if p, ok := byBucket[b]; ok {
			out = append(out, p)
		} else {
			out = append(out, model.TrafficPoint{Bucket: b})
		}
	}
	return out, nil
}

func (s *Store) QueryNodeTrafficByRange(w TrafficWindow, limit int) ([]model.NodeTrafficStat, error) {
	if limit <= 0 {
		limit = 8
	}
	conds := []string{"t.node_id > 0"}
	var args []any
	conds, args = appendWindowBucketConds(conds, args, "t.bucket", w)
	args = append(args, limit)
	rows, err := s.db.Query(
		`SELECT t.node_id, COALESCE(n.name, dn.name, '#' || t.node_id),
		        SUM(t.upload) AS up_sum, SUM(t.download) AS down_sum
		 FROM traffic_hourly t
		 LEFT JOIN nodes n ON n.id = t.node_id
		 LEFT JOIN deleted_nodes dn ON dn.id = t.node_id
		 WHERE `+strings.Join(conds, " AND ")+`
		 GROUP BY t.node_id
		 HAVING (up_sum + down_sum) > 0
		 ORDER BY (up_sum + down_sum) DESC
		 LIMIT ?`,
		args...,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []model.NodeTrafficStat{}
	for rows.Next() {
		var item model.NodeTrafficStat
		if err := rows.Scan(&item.NodeID, &item.NodeName, &item.Upload, &item.Download); err != nil {
			return nil, err
		}
		item.Total = item.Upload + item.Download
		out = append(out, item)
	}
	return out, rows.Err()
}

func (s *Store) QueryUserTrafficByRange(w TrafficWindow, limit int) ([]model.UserTrafficStat, error) {
	if limit <= 0 {
		limit = 8
	}
	conds := []string{"t.user_id > 0"}
	var args []any
	conds, args = appendWindowBucketConds(conds, args, "t.bucket", w)
	args = append(args, limit)
	rows, err := s.db.Query(
		`SELECT t.user_id, COALESCE(NULLIF(TRIM(u.remark), ''), u.username, '#' || t.user_id),
		        SUM(t.upload) AS up_sum, SUM(t.download) AS down_sum
		 FROM traffic_user_hourly t
		 LEFT JOIN users u ON u.id = t.user_id
		 WHERE `+strings.Join(conds, " AND ")+`
		 GROUP BY t.user_id
		 HAVING (up_sum + down_sum) > 0
		 ORDER BY (up_sum + down_sum) DESC
		 LIMIT ?`,
		args...,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []model.UserTrafficStat{}
	for rows.Next() {
		var item model.UserTrafficStat
		if err := rows.Scan(&item.UserID, &item.Username, &item.Upload, &item.Download); err != nil {
			return nil, err
		}
		item.Total = item.Upload + item.Download
		out = append(out, item)
	}
	return out, rows.Err()
}

func (s *Store) QueryProtocolTrafficByRange(w TrafficWindow) ([]model.ProtocolTrafficStat, error) {
	conds := []string{"protocol != ''"}
	var args []any
	conds, args = appendWindowBucketConds(conds, args, "bucket", w)
	rows, err := s.db.Query(
		`SELECT protocol, SUM(upload) AS up_sum, SUM(download) AS down_sum
		 FROM traffic_protocol_hourly
		 WHERE `+strings.Join(conds, " AND ")+`
		 GROUP BY protocol
		 HAVING (up_sum + down_sum) > 0
		 ORDER BY (up_sum + down_sum) DESC`,
		args...,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []model.ProtocolTrafficStat{}
	for rows.Next() {
		var item model.ProtocolTrafficStat
		if err := rows.Scan(&item.Protocol, &item.Upload, &item.Download); err != nil {
			return nil, err
		}
		item.Total = item.Upload + item.Download
		out = append(out, item)
	}
	return out, rows.Err()
}

func (s *Store) QueryNodeTrafficSeries(w TrafficWindow, buckets []string, nodeIDs []int64, topN int) ([]model.EntityTrafficSeries, error) {
	return s.queryEntityTrafficSeries("node", w, buckets, nodeIDs, topN)
}

func (s *Store) QueryUserTrafficSeries(w TrafficWindow, buckets []string, userIDs []int64, topN int) ([]model.EntityTrafficSeries, error) {
	return s.queryEntityTrafficSeries("user", w, buckets, userIDs, topN)
}

func (s *Store) queryEntityTrafficSeries(kind string, w TrafficWindow, buckets []string, filterIDs []int64, topN int) ([]model.EntityTrafficSeries, error) {
	if topN <= 0 {
		topN = 5
	}
	loc := w.Location
	if loc == nil {
		loc = time.UTC
	}

	var (
		tableName string
		idCol     string
		joinSQL   string
		nameExpr  string
	)
	if kind == "user" {
		tableName = "traffic_user_hourly"
		idCol = "user_id"
		joinSQL = "LEFT JOIN users u ON u.id = t.user_id"
		nameExpr = "COALESCE(NULLIF(TRIM(u.remark), ''), u.username, '#' || t.user_id)"
	} else {
		tableName = "traffic_hourly"
		idCol = "node_id"
		joinSQL = "LEFT JOIN nodes n ON n.id = t.node_id LEFT JOIN deleted_nodes dn ON dn.id = t.node_id"
		nameExpr = "COALESCE(n.name, dn.name, '#' || t.node_id)"
	}

	conds := []string{fmt.Sprintf("t.%s > 0", idCol)}
	var args []any
	conds, args = appendWindowBucketConds(conds, args, "t.bucket", w)

	cleanIDs := make([]int64, 0, len(filterIDs))
	seenIDs := make(map[int64]bool, len(filterIDs))
	for _, id := range filterIDs {
		if id > 0 && !seenIDs[id] {
			seenIDs[id] = true
			cleanIDs = append(cleanIDs, id)
			if len(cleanIDs) >= 12 {
				break
			}
		}
	}
	if len(cleanIDs) > 0 {
		placeholders := make([]string, len(cleanIDs))
		for i, id := range cleanIDs {
			placeholders[i] = "?"
			args = append(args, id)
		}
		conds = append(conds, fmt.Sprintf("t.%s IN (%s)", idCol, strings.Join(placeholders, ",")))
	}

	query := fmt.Sprintf(
		`SELECT t.%s, %s, t.bucket, t.upload, t.download
		 FROM %s t
		 %s
		 WHERE %s
		 ORDER BY t.bucket ASC`,
		idCol, nameExpr, tableName, joinSQL, strings.Join(conds, " AND "),
	)

	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	bucketSet := make(map[string]bool, len(buckets))
	for _, b := range buckets {
		bucketSet[b] = true
	}

	type entityAcc struct {
		id     int64
		name   string
		total  int64
		points map[string]model.TrafficPoint
	}
	byEntity := map[int64]*entityAcc{}

	for rows.Next() {
		var (
			id     int64
			name   string
			utcBkt string
			up     int64
			down   int64
		)
		if err := rows.Scan(&id, &name, &utcBkt, &up, &down); err != nil {
			return nil, err
		}
		bkt := convertUTCBucket(utcBkt, loc, w.ByDay)
		if len(bucketSet) > 0 && !bucketSet[bkt] {
			continue
		}
		if up <= 0 && down <= 0 {
			continue
		}
		acc, ok := byEntity[id]
		if !ok {
			acc = &entityAcc{
				id:     id,
				name:   name,
				points: map[string]model.TrafficPoint{},
			}
			byEntity[id] = acc
		}
		p := acc.points[bkt]
		p.Bucket = bkt
		p.Upload += up
		p.Download += down
		acc.points[bkt] = p
		acc.total += up + down
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	if len(cleanIDs) > 0 {
		for _, id := range cleanIDs {
			if _, exists := byEntity[id]; exists {
				continue
			}
			var name string
			if kind == "user" {
				_ = s.db.QueryRow(`SELECT COALESCE(NULLIF(TRIM(remark), ''), username) FROM users WHERE id = ?`, id).Scan(&name)
			} else {
				_ = s.db.QueryRow(
					`SELECT COALESCE((SELECT name FROM nodes WHERE id = ?), (SELECT name FROM deleted_nodes WHERE id = ?), '')`,
					id, id,
				).Scan(&name)
			}
			if name == "" {
				continue
			}
			byEntity[id] = &entityAcc{
				id:     id,
				name:   name,
				points: map[string]model.TrafficPoint{},
			}
		}
	}

	list := make([]*entityAcc, 0, len(byEntity))
	for _, acc := range byEntity {
		list = append(list, acc)
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].total != list[j].total {
			return list[i].total > list[j].total
		}
		return list[i].id < list[j].id
	})

	toOrderedPoints := func(pm map[string]model.TrafficPoint) []model.TrafficPoint {
		pts := make([]model.TrafficPoint, 0, len(pm))
		if len(buckets) > 0 {
			for _, b := range buckets {
				if p, ok := pm[b]; ok && (p.Upload > 0 || p.Download > 0) {
					pts = append(pts, p)
				}
			}
			return pts
		}
		for _, p := range pm {
			pts = append(pts, p)
		}
		sort.Slice(pts, func(i, j int) bool { return pts[i].Bucket < pts[j].Bucket })
		return pts
	}

	if len(cleanIDs) > 0 || len(list) <= topN {
		out := make([]model.EntityTrafficSeries, 0, len(list))
		for _, acc := range list {
			out = append(out, model.EntityTrafficSeries{
				ID:     acc.id,
				Name:   acc.name,
				Total:  acc.total,
				Points: toOrderedPoints(acc.points),
			})
		}
		return out, nil
	}

	out := make([]model.EntityTrafficSeries, 0, topN+1)
	for _, acc := range list[:topN] {
		out = append(out, model.EntityTrafficSeries{
			ID:     acc.id,
			Name:   acc.name,
			Total:  acc.total,
			Points: toOrderedPoints(acc.points),
		})
	}
	otherPoints := map[string]model.TrafficPoint{}
	var otherTotal int64
	rest := list[topN:]
	for _, acc := range rest {
		otherTotal += acc.total
		for bkt, pt := range acc.points {
			agg := otherPoints[bkt]
			agg.Bucket = bkt
			agg.Upload += pt.Upload
			agg.Download += pt.Download
			otherPoints[bkt] = agg
		}
	}
	if otherTotal > 0 {
		out = append(out, model.EntityTrafficSeries{
			ID:         0,
			Name:       "__other__",
			Total:      otherTotal,
			IsOther:    true,
			OtherCount: len(rest),
			Points:     toOrderedPoints(otherPoints),
		})
	}
	return out, nil
}

// QueryUserNodeTrafficSeries queries hourly/daily traffic trends from traffic_user_node_hourly.
func (s *Store) QueryUserNodeTrafficSeries(w TrafficWindow, buckets []string, userID, nodeID int64, filterIDs []int64, topN int) ([]model.EntityTrafficSeries, error) {
	if topN <= 0 {
		topN = 5
	}
	loc := w.Location
	if loc == nil {
		loc = time.UTC
	}

	cleanIDs := make([]int64, 0, len(filterIDs))
	seenIDs := make(map[int64]bool, len(filterIDs))
	for _, id := range filterIDs {
		if id > 0 && !seenIDs[id] {
			seenIDs[id] = true
			cleanIDs = append(cleanIDs, id)
			if len(cleanIDs) >= 12 {
				break
			}
		}
	}

	type accItem struct {
		id     int64
		name   string
		total  int64
		points map[string]model.TrafficPoint
	}

	bucketSet := make(map[string]bool, len(buckets))
	for _, b := range buckets {
		bucketSet[b] = true
	}

	byEntity := map[int64]*accItem{}

	if userID > 0 || nodeID > 0 {
		var (
			fixedCol  string
			fixedVal  int64
			splitCol  string
			joinSQL   string
			nameExpr  string
			lookupSQL string
		)
		if userID > 0 {
			fixedCol = "user_id"
			fixedVal = userID
			splitCol = "node_id"
			joinSQL = "LEFT JOIN nodes n ON n.id = t.node_id LEFT JOIN deleted_nodes dn ON dn.id = t.node_id"
			nameExpr = "COALESCE(n.name, dn.name, '#' || t.node_id)"
			lookupSQL = "SELECT COALESCE((SELECT name FROM nodes WHERE id = ?), (SELECT name FROM deleted_nodes WHERE id = ?), '')"
		} else {
			fixedCol = "node_id"
			fixedVal = nodeID
			splitCol = "user_id"
			joinSQL = "LEFT JOIN users u ON u.id = t.user_id"
			nameExpr = "COALESCE(NULLIF(TRIM(u.remark), ''), u.username, '#' || t.user_id)"
			lookupSQL = "SELECT COALESCE(NULLIF(TRIM(remark), ''), username) FROM users WHERE id = ?"
		}

		conds := []string{fmt.Sprintf("t.%s = ?", fixedCol), fmt.Sprintf("t.%s > 0", splitCol)}
		args := []any{fixedVal}
		conds, args = appendWindowBucketConds(conds, args, "t.bucket", w)
		if len(cleanIDs) > 0 {
			placeholders := make([]string, len(cleanIDs))
			for i, id := range cleanIDs {
				placeholders[i] = "?"
				args = append(args, id)
			}
			conds = append(conds, fmt.Sprintf("t.%s IN (%s)", splitCol, strings.Join(placeholders, ",")))
		}

		query := fmt.Sprintf(
			`SELECT t.%s, %s, t.bucket, t.upload, t.download
			 FROM traffic_user_node_hourly t
			 %s
			 WHERE %s
			 ORDER BY t.bucket ASC`,
			splitCol, nameExpr, joinSQL, strings.Join(conds, " AND "),
		)
		rows, err := s.db.Query(query, args...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()

		for rows.Next() {
			var (
				id     int64
				name   string
				utcBkt string
				up     int64
				down   int64
			)
			if err := rows.Scan(&id, &name, &utcBkt, &up, &down); err != nil {
				return nil, err
			}
			bkt := convertUTCBucket(utcBkt, loc, w.ByDay)
			if len(bucketSet) > 0 && !bucketSet[bkt] {
				continue
			}
			if up <= 0 && down <= 0 {
				continue
			}
			acc, ok := byEntity[id]
			if !ok {
				acc = &accItem{id: id, name: name, points: map[string]model.TrafficPoint{}}
				byEntity[id] = acc
			}
			p := acc.points[bkt]
			p.Bucket = bkt
			p.Upload += up
			p.Download += down
			acc.points[bkt] = p
			acc.total += up + down
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}

		if len(cleanIDs) > 0 {
			for _, id := range cleanIDs {
				if _, exists := byEntity[id]; exists {
					continue
				}
				var name string
				if userID > 0 {
					_ = s.db.QueryRow(lookupSQL, id, id).Scan(&name)
				} else {
					_ = s.db.QueryRow(lookupSQL, id).Scan(&name)
				}
				if name == "" {
					continue
				}
				byEntity[id] = &accItem{id: id, name: name, points: map[string]model.TrafficPoint{}}
			}
		}
	} else {
		conds := []string{"t.user_id > 0", "t.node_id > 0"}
		var args []any
		conds, args = appendWindowBucketConds(conds, args, "t.bucket", w)
		query := fmt.Sprintf(
			`SELECT t.user_id, t.node_id,
			        COALESCE(NULLIF(TRIM(u.remark), ''), u.username, '#' || t.user_id),
			        COALESCE(n.name, dn.name, '#' || t.node_id),
			        t.bucket, t.upload, t.download
			 FROM traffic_user_node_hourly t
			 LEFT JOIN users u ON u.id = t.user_id
			 LEFT JOIN nodes n ON n.id = t.node_id
			 LEFT JOIN deleted_nodes dn ON dn.id = t.node_id
			 WHERE %s
			 ORDER BY t.bucket ASC`,
			strings.Join(conds, " AND "),
		)
		rows, err := s.db.Query(query, args...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()

		for rows.Next() {
			var (
				uid      int64
				nid      int64
				username string
				nodeName string
				utcBkt   string
				up       int64
				down     int64
			)
			if err := rows.Scan(&uid, &nid, &username, &nodeName, &utcBkt, &up, &down); err != nil {
				return nil, err
			}
			bkt := convertUTCBucket(utcBkt, loc, w.ByDay)
			if len(bucketSet) > 0 && !bucketSet[bkt] {
				continue
			}
			if up <= 0 && down <= 0 {
				continue
			}
			pairID := uid*1_000_000 + nid
			acc, ok := byEntity[pairID]
			if !ok {
				acc = &accItem{
					id:     pairID,
					name:   fmt.Sprintf("%s · %s", username, nodeName),
					points: map[string]model.TrafficPoint{},
				}
				byEntity[pairID] = acc
			}
			p := acc.points[bkt]
			p.Bucket = bkt
			p.Upload += up
			p.Download += down
			acc.points[bkt] = p
			acc.total += up + down
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
		cleanIDs = nil
	}

	list := make([]*accItem, 0, len(byEntity))
	for _, acc := range byEntity {
		list = append(list, acc)
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].total != list[j].total {
			return list[i].total > list[j].total
		}
		return list[i].id < list[j].id
	})

	toOrderedPoints := func(pm map[string]model.TrafficPoint) []model.TrafficPoint {
		pts := make([]model.TrafficPoint, 0, len(pm))
		if len(buckets) > 0 {
			for _, b := range buckets {
				if p, ok := pm[b]; ok && (p.Upload > 0 || p.Download > 0) {
					pts = append(pts, p)
				}
			}
			return pts
		}
		for _, p := range pm {
			pts = append(pts, p)
		}
		sort.Slice(pts, func(i, j int) bool { return pts[i].Bucket < pts[j].Bucket })
		return pts
	}

	if len(cleanIDs) > 0 || len(list) <= topN {
		out := make([]model.EntityTrafficSeries, 0, len(list))
		for _, acc := range list {
			out = append(out, model.EntityTrafficSeries{
				ID:     acc.id,
				Name:   acc.name,
				Total:  acc.total,
				Points: toOrderedPoints(acc.points),
			})
		}
		return out, nil
	}

	out := make([]model.EntityTrafficSeries, 0, topN+1)
	for _, acc := range list[:topN] {
		out = append(out, model.EntityTrafficSeries{
			ID:     acc.id,
			Name:   acc.name,
			Total:  acc.total,
			Points: toOrderedPoints(acc.points),
		})
	}
	otherPoints := map[string]model.TrafficPoint{}
	var otherTotal int64
	rest := list[topN:]
	for _, acc := range rest {
		otherTotal += acc.total
		for bkt, pt := range acc.points {
			agg := otherPoints[bkt]
			agg.Bucket = bkt
			agg.Upload += pt.Upload
			agg.Download += pt.Download
			otherPoints[bkt] = agg
		}
	}
	if otherTotal > 0 {
		out = append(out, model.EntityTrafficSeries{
			ID:         0,
			Name:       "__other__",
			Total:      otherTotal,
			IsOther:    true,
			OtherCount: len(rest),
			Points:     toOrderedPoints(otherPoints),
		})
	}
	return out, nil
}

func (s *Store) QueryTrafficBreakdown(w TrafficWindow) (*model.TrafficBreakdown, error) {
	return s.QueryTrafficBreakdownFiltered(w, "all", 0, 0)
}

func (s *Store) QueryTrafficBreakdownWithFilter(w TrafficWindow, nodeFilter string) (*model.TrafficBreakdown, error) {
	return s.QueryTrafficBreakdownFiltered(w, nodeFilter, 0, 0)
}

func (s *Store) QueryTrafficBreakdownFiltered(w TrafficWindow, nodeFilter string, nodeID, userID int64) (*model.TrafficBreakdown, error) {
	normFilter := NormalizeNodeFilter(nodeFilter)
	now := time.Now().UTC()
	granularity := "hour"
	if w.ByDay {
		granularity = "day"
	}
	out := &model.TrafficBreakdown{
		Range:       w.RangeKey,
		Start:       w.StartDate,
		End:         w.EndDate,
		Timezone:    w.TimezoneName,
		Granularity: granularity,
		NodeFilter:  normFilter,
		NodeID:      nodeID,
		UserID:      userID,
		BucketCount: len(w.Buckets),
		Records:     []model.TrafficBreakdownRecord{},
		Nodes:       []model.TrafficBreakdownNode{},
		Users:       []model.TrafficBreakdownUser{},
		UserNodes:   []model.TrafficBreakdownUserNode{},
		Protocols:   []model.ProtocolTrafficStat{},
	}

	// 1. User x Node pairs (used both for tab and drill-down counts)
	unConds := []string{"t.user_id > 0", "t.node_id > 0"}
	var unArgs []any
	unConds, unArgs = appendWindowBucketConds(unConds, unArgs, "t.bucket", w)
	unRows, err := s.db.Query(
		`SELECT t.user_id, COALESCE(NULLIF(TRIM(u.remark), ''), u.username, '#' || t.user_id),
		        COALESCE(u.traffic_limit, 0), COALESCE(u.traffic_used, 0),
		        t.node_id, COALESCE(n.name, dn.name, '#' || t.node_id),
		        CASE WHEN n.id IS NOT NULL THEN 1 ELSE 0 END AS node_exists,
		        COALESCE(n.enabled, 0), n.expire_at,
		        SUM(t.upload) AS up_sum, SUM(t.download) AS down_sum
		 FROM traffic_user_node_hourly t
		 LEFT JOIN users u ON u.id = t.user_id
		 LEFT JOIN nodes n ON n.id = t.node_id
		 LEFT JOIN deleted_nodes dn ON dn.id = t.node_id
		 WHERE `+strings.Join(unConds, " AND ")+`
		 GROUP BY t.user_id, t.node_id
		 HAVING (up_sum + down_sum) > 0
		 ORDER BY (up_sum + down_sum) DESC`,
		unArgs...,
	)
	if err != nil {
		return nil, err
	}
	defer unRows.Close()

	nodeUserCounts := map[int64]int{}
	userNodeCounts := map[int64]int{}
	filteredUsersMap := map[int64]*model.TrafficBreakdownUser{}
	for unRows.Next() {
		var (
			item        model.TrafficBreakdownUserNode
			uLimit      int64
			uUsed       int64
			nodeExists  int
			nodeEnabled int
			nodeExpire  sql.NullTime
		)
		if err := unRows.Scan(
			&item.UserID, &item.Username, &uLimit, &uUsed,
			&item.NodeID, &item.NodeName, &nodeExists, &nodeEnabled, &nodeExpire,
			&item.Upload, &item.Download,
		); err != nil {
			return nil, err
		}
		status := computeNodeStatus(nodeExists == 1, nodeEnabled, nodeExpire, now)
		if !matchNodeStatusFilter(status, normFilter) {
			continue
		}
		item.Deleted = status == model.NodeStatusDeleted
		item.NodeStatus = status
		item.Total = item.Upload + item.Download
		out.UserNodes = append(out.UserNodes, item)
		nodeUserCounts[item.NodeID]++
		userNodeCounts[item.UserID]++

		if normFilter != "all" {
			uAcc, ok := filteredUsersMap[item.UserID]
			if !ok {
				uAcc = &model.TrafficBreakdownUser{
					UserID:       item.UserID,
					Username:     item.Username,
					TrafficLimit: uLimit,
					TrafficUsed:  uUsed,
				}
				filteredUsersMap[item.UserID] = uAcc
			}
			uAcc.Upload += item.Upload
			uAcc.Download += item.Download
			uAcc.Total += item.Total
			uAcc.ActiveNodes = userNodeCounts[item.UserID]
		}
	}
	if err := unRows.Err(); err != nil {
		return nil, err
	}

	// 2. Full node aggregation
	nConds := []string{"t.node_id > 0"}
	var nArgs []any
	nConds, nArgs = appendWindowBucketConds(nConds, nArgs, "t.bucket", w)
	nRows, err := s.db.Query(
		`SELECT t.node_id, COALESCE(n.name, dn.name, '#' || t.node_id),
		        CASE WHEN n.id IS NOT NULL THEN 1 ELSE 0 END AS node_exists,
		        COALESCE(n.enabled, 0), n.expire_at,
		        SUM(t.upload) AS up_sum, SUM(t.download) AS down_sum
		 FROM traffic_hourly t
		 LEFT JOIN nodes n ON n.id = t.node_id
		 LEFT JOIN deleted_nodes dn ON dn.id = t.node_id
		 WHERE `+strings.Join(nConds, " AND ")+`
		 GROUP BY t.node_id
		 HAVING (up_sum + down_sum) > 0
		 ORDER BY (up_sum + down_sum) DESC`,
		nArgs...,
	)
	if err != nil {
		return nil, err
	}
	defer nRows.Close()

	for nRows.Next() {
		var (
			item        model.TrafficBreakdownNode
			nodeExists  int
			nodeEnabled int
			nodeExpire  sql.NullTime
		)
		if err := nRows.Scan(&item.NodeID, &item.NodeName, &nodeExists, &nodeEnabled, &nodeExpire, &item.Upload, &item.Download); err != nil {
			return nil, err
		}
		status := computeNodeStatus(nodeExists == 1, nodeEnabled, nodeExpire, now)
		if !matchNodeStatusFilter(status, normFilter) {
			continue
		}
		item.Deleted = status == model.NodeStatusDeleted
		item.NodeStatus = status
		item.Total = item.Upload + item.Download
		item.ActiveUsers = nodeUserCounts[item.NodeID]
		out.Nodes = append(out.Nodes, item)
		out.Summary.Upload += item.Upload
		out.Summary.Download += item.Download
		out.Summary.Total += item.Total
	}
	if err := nRows.Err(); err != nil {
		return nil, err
	}

	// 3. Full user aggregation
	if normFilter != "all" {
		usersList := make([]model.TrafficBreakdownUser, 0, len(filteredUsersMap))
		for _, u := range filteredUsersMap {
			usersList = append(usersList, *u)
		}
		sort.Slice(usersList, func(i, j int) bool {
			if usersList[i].Total != usersList[j].Total {
				return usersList[i].Total > usersList[j].Total
			}
			return usersList[i].UserID < usersList[j].UserID
		})
		out.Users = usersList
	} else {
		uConds := []string{"t.user_id > 0"}
		var uArgs []any
		uConds, uArgs = appendWindowBucketConds(uConds, uArgs, "t.bucket", w)
		uRows, err := s.db.Query(
			`SELECT t.user_id, COALESCE(NULLIF(TRIM(u.remark), ''), u.username, '#' || t.user_id),
			        COALESCE(u.traffic_limit, 0), COALESCE(u.traffic_used, 0),
			        SUM(t.upload) AS up_sum, SUM(t.download) AS down_sum
			 FROM traffic_user_hourly t
			 LEFT JOIN users u ON u.id = t.user_id
			 WHERE `+strings.Join(uConds, " AND ")+`
			 GROUP BY t.user_id
			 HAVING (up_sum + down_sum) > 0
			 ORDER BY (up_sum + down_sum) DESC`,
			uArgs...,
		)
		if err != nil {
			return nil, err
		}
		defer uRows.Close()

		for uRows.Next() {
			var item model.TrafficBreakdownUser
			if err := uRows.Scan(&item.UserID, &item.Username, &item.TrafficLimit, &item.TrafficUsed, &item.Upload, &item.Download); err != nil {
				return nil, err
			}
			item.Total = item.Upload + item.Download
			item.ActiveNodes = userNodeCounts[item.UserID]
			out.Users = append(out.Users, item)
		}
		if err := uRows.Err(); err != nil {
			return nil, err
		}
	}

	// 4. Full protocol aggregation
	protos, err := s.QueryProtocolTrafficByRange(w)
	if err != nil {
		return nil, err
	}
	out.Protocols = protos

	// 5. Daily / hourly log records (newest first) with per-bucket node and user breakdowns
	records, err := s.queryTrafficBreakdownRecords(w, normFilter, nodeID, userID, now)
	if err != nil {
		return nil, err
	}
	out.Records = records
	if nodeID > 0 || userID > 0 {
		out.Summary = model.TrafficBreakdownSummary{}
		for _, rec := range records {
			out.Summary.Upload += rec.Upload
			out.Summary.Download += rec.Download
			out.Summary.Total += rec.Total
		}
	}
	return out, nil
}

func (s *Store) queryTrafficBreakdownRecords(w TrafficWindow, nodeFilter string, filterNodeID, filterUserID int64, now time.Time) ([]model.TrafficBreakdownRecord, error) {
	loc := w.Location
	if loc == nil {
		loc = time.UTC
	}
	bucketSet := make(map[string]bool, len(w.Buckets))
	for _, b := range w.Buckets {
		bucketSet[b] = true
	}

	type recordAcc struct {
		bucket string
		upload int64
		down   int64
		nodes  map[int64]*model.TrafficBreakdownRecordItem
		users  map[int64]*model.TrafficBreakdownRecordItem
	}
	byBucket := map[string]*recordAcc{}
	getAcc := func(bkt string) *recordAcc {
		acc, ok := byBucket[bkt]
		if !ok {
			acc = &recordAcc{
				bucket: bkt,
				nodes:  map[int64]*model.TrafficBreakdownRecordItem{},
				users:  map[int64]*model.TrafficBreakdownRecordItem{},
			}
			byBucket[bkt] = acc
		}
		return acc
	}

	if filterUserID > 0 {
		// Cross-dimensional query: for a specific user (optionally also a specific node),
		// both node breakdown and user totals come strictly from traffic_user_node_hourly.
		conds := []string{"t.user_id = ?", "t.node_id > 0"}
		args := []any{filterUserID}
		if filterNodeID > 0 {
			conds = append(conds, "t.node_id = ?")
			args = append(args, filterNodeID)
		}
		conds, args = appendWindowBucketConds(conds, args, "t.bucket", w)
		rows, err := s.db.Query(
			`SELECT t.bucket,
			        t.node_id, COALESCE(n.name, dn.name, '#' || t.node_id),
			        CASE WHEN n.id IS NOT NULL THEN 1 ELSE 0 END AS node_exists,
			        COALESCE(n.enabled, 0), n.expire_at,
			        t.user_id, COALESCE(NULLIF(TRIM(u.remark), ''), u.username, '#' || t.user_id),
			        t.upload, t.download
			 FROM traffic_user_node_hourly t
			 LEFT JOIN nodes n ON n.id = t.node_id
			 LEFT JOIN deleted_nodes dn ON dn.id = t.node_id
			 LEFT JOIN users u ON u.id = t.user_id
			 WHERE `+strings.Join(conds, " AND "),
			args...,
		)
		if err != nil {
			return nil, err
		}
		defer rows.Close()

		for rows.Next() {
			var (
				utcBkt      string
				nodeID      int64
				nodeName    string
				nodeExists  int
				nodeEnabled int
				nodeExpire  sql.NullTime
				userID      int64
				userName    string
				up          int64
				down        int64
			)
			if err := rows.Scan(&utcBkt, &nodeID, &nodeName, &nodeExists, &nodeEnabled, &nodeExpire, &userID, &userName, &up, &down); err != nil {
				return nil, err
			}
			if up <= 0 && down <= 0 {
				continue
			}
			status := computeNodeStatus(nodeExists == 1, nodeEnabled, nodeExpire, now)
			if !matchNodeStatusFilter(status, nodeFilter) {
				continue
			}
			bkt := convertUTCBucket(utcBkt, loc, w.ByDay)
			if len(bucketSet) > 0 && !bucketSet[bkt] {
				continue
			}
			acc := getAcc(bkt)
			acc.upload += up
			acc.down += down

			nItem, ok := acc.nodes[nodeID]
			if !ok {
				nItem = &model.TrafficBreakdownRecordItem{
					ID:         nodeID,
					Name:       nodeName,
					Deleted:    status == model.NodeStatusDeleted,
					NodeStatus: status,
				}
				acc.nodes[nodeID] = nItem
			}
			nItem.Upload += up
			nItem.Download += down
			nItem.Total += up + down

			uItem, ok := acc.users[userID]
			if !ok {
				uItem = &model.TrafficBreakdownRecordItem{
					ID:   userID,
					Name: userName,
				}
				acc.users[userID] = uItem
			}
			uItem.Upload += up
			uItem.Download += down
			uItem.Total += up + down
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
	} else {
		nodeConds := []string{"t.node_id > 0"}
		var nodeArgs []any
		if filterNodeID > 0 {
			nodeConds = append(nodeConds, "t.node_id = ?")
			nodeArgs = append(nodeArgs, filterNodeID)
		}
		nodeConds, nodeArgs = appendWindowBucketConds(nodeConds, nodeArgs, "t.bucket", w)
		nodeRows, err := s.db.Query(
			`SELECT t.bucket, t.node_id, COALESCE(n.name, dn.name, '#' || t.node_id),
			        CASE WHEN n.id IS NOT NULL THEN 1 ELSE 0 END AS node_exists,
			        COALESCE(n.enabled, 0), n.expire_at,
			        t.upload, t.download
			 FROM traffic_hourly t
			 LEFT JOIN nodes n ON n.id = t.node_id
			 LEFT JOIN deleted_nodes dn ON dn.id = t.node_id
			 WHERE `+strings.Join(nodeConds, " AND "),
			nodeArgs...,
		)
		if err != nil {
			return nil, err
		}
		defer nodeRows.Close()

		for nodeRows.Next() {
			var (
				utcBkt      string
				nodeID      int64
				name        string
				nodeExists  int
				nodeEnabled int
				nodeExpire  sql.NullTime
				up          int64
				down        int64
			)
			if err := nodeRows.Scan(&utcBkt, &nodeID, &name, &nodeExists, &nodeEnabled, &nodeExpire, &up, &down); err != nil {
				return nil, err
			}
			if up <= 0 && down <= 0 {
				continue
			}
			status := computeNodeStatus(nodeExists == 1, nodeEnabled, nodeExpire, now)
			if !matchNodeStatusFilter(status, nodeFilter) {
				continue
			}
			bkt := convertUTCBucket(utcBkt, loc, w.ByDay)
			if len(bucketSet) > 0 && !bucketSet[bkt] {
				continue
			}
			acc := getAcc(bkt)
			acc.upload += up
			acc.down += down
			item, ok := acc.nodes[nodeID]
			if !ok {
				item = &model.TrafficBreakdownRecordItem{
					ID:         nodeID,
					Name:       name,
					Deleted:    status == model.NodeStatusDeleted,
					NodeStatus: status,
				}
				acc.nodes[nodeID] = item
			}
			item.Upload += up
			item.Download += down
			item.Total += up + down
		}
		if err := nodeRows.Err(); err != nil {
			return nil, err
		}

		if nodeFilter != "all" || filterNodeID > 0 {
			userConds := []string{"t.user_id > 0", "t.node_id > 0"}
			var userArgs []any
			if filterNodeID > 0 {
				userConds = append(userConds, "t.node_id = ?")
				userArgs = append(userArgs, filterNodeID)
			}
			userConds, userArgs = appendWindowBucketConds(userConds, userArgs, "t.bucket", w)
			userRows, err := s.db.Query(
				`SELECT t.bucket, t.user_id, COALESCE(NULLIF(TRIM(u.remark), ''), u.username, '#' || t.user_id),
				        CASE WHEN n.id IS NOT NULL THEN 1 ELSE 0 END AS node_exists,
				        COALESCE(n.enabled, 0), n.expire_at,
				        t.upload, t.download
				 FROM traffic_user_node_hourly t
				 LEFT JOIN users u ON u.id = t.user_id
				 LEFT JOIN nodes n ON n.id = t.node_id
				 WHERE `+strings.Join(userConds, " AND "),
				userArgs...,
			)
			if err != nil {
				return nil, err
			}
			defer userRows.Close()

			for userRows.Next() {
				var (
					utcBkt      string
					userID      int64
					name        string
					nodeExists  int
					nodeEnabled int
					nodeExpire  sql.NullTime
					up          int64
					down        int64
				)
				if err := userRows.Scan(&utcBkt, &userID, &name, &nodeExists, &nodeEnabled, &nodeExpire, &up, &down); err != nil {
					return nil, err
				}
				if up <= 0 && down <= 0 {
					continue
				}
				status := computeNodeStatus(nodeExists == 1, nodeEnabled, nodeExpire, now)
				if !matchNodeStatusFilter(status, nodeFilter) {
					continue
				}
				bkt := convertUTCBucket(utcBkt, loc, w.ByDay)
				if len(bucketSet) > 0 && !bucketSet[bkt] {
					continue
				}
				acc := getAcc(bkt)
				item, ok := acc.users[userID]
				if !ok {
					item = &model.TrafficBreakdownRecordItem{
						ID:   userID,
						Name: name,
					}
					acc.users[userID] = item
				}
				item.Upload += up
				item.Download += down
				item.Total += up + down
			}
			if err := userRows.Err(); err != nil {
				return nil, err
			}
		} else {
			userConds := []string{"t.user_id > 0"}
			var userArgs []any
			userConds, userArgs = appendWindowBucketConds(userConds, userArgs, "t.bucket", w)
			userRows, err := s.db.Query(
				`SELECT t.bucket, t.user_id, COALESCE(NULLIF(TRIM(u.remark), ''), u.username, '#' || t.user_id),
				        t.upload, t.download
				 FROM traffic_user_hourly t
				 LEFT JOIN users u ON u.id = t.user_id
				 WHERE `+strings.Join(userConds, " AND "),
				userArgs...,
			)
			if err != nil {
				return nil, err
			}
			defer userRows.Close()

			for userRows.Next() {
				var (
					utcBkt string
					userID int64
					name   string
					up     int64
					down   int64
				)
				if err := userRows.Scan(&utcBkt, &userID, &name, &up, &down); err != nil {
					return nil, err
				}
				if up <= 0 && down <= 0 {
					continue
				}
				bkt := convertUTCBucket(utcBkt, loc, w.ByDay)
				if len(bucketSet) > 0 && !bucketSet[bkt] {
					continue
				}
				acc := getAcc(bkt)
				item, ok := acc.users[userID]
				if !ok {
					item = &model.TrafficBreakdownRecordItem{
						ID:   userID,
						Name: name,
					}
					acc.users[userID] = item
				}
				item.Upload += up
				item.Download += down
				item.Total += up + down
			}
			if err := userRows.Err(); err != nil {
				return nil, err
			}
		}
	}

	sortItems := func(m map[int64]*model.TrafficBreakdownRecordItem) []model.TrafficBreakdownRecordItem {
		items := make([]model.TrafficBreakdownRecordItem, 0, len(m))
		for _, item := range m {
			items = append(items, *item)
		}
		sort.Slice(items, func(i, j int) bool {
			if items[i].Total != items[j].Total {
				return items[i].Total > items[j].Total
			}
			return items[i].ID < items[j].ID
		})
		return items
	}

	records := make([]model.TrafficBreakdownRecord, 0, len(byBucket))
	for _, acc := range byBucket {
		nodes := sortItems(acc.nodes)
		users := sortItems(acc.users)
		up, down := acc.upload, acc.down
		if len(nodes) == 0 && len(users) > 0 {
			for _, u := range users {
				up += u.Upload
				down += u.Download
			}
		}
		records = append(records, model.TrafficBreakdownRecord{
			Bucket:      acc.bucket,
			Upload:      up,
			Download:    down,
			Total:       up + down,
			ActiveNodes: len(nodes),
			ActiveUsers: len(users),
			Nodes:       nodes,
			Users:       users,
		})
	}
	sort.Slice(records, func(i, j int) bool {
		return records[i].Bucket > records[j].Bucket
	})
	return records, nil
}
