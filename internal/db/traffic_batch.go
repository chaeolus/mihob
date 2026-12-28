package db

import (
	"strings"
	"time"
)

type ProtocolTrafficDelta struct {
	Protocol string
	Upload   int64
	Download int64
}

type UserTrafficDelta struct {
	UserID   int64
	Upload   int64
	Download int64
}

type InboundTrafficDelta struct {
	InboundID int64
	Upload    int64
	Download  int64
}

type RelayRouteTrafficDelta struct {
	RouteID  int64
	Upload   int64
	Download int64
}

type RelayPoolTrafficDelta struct {
	PoolID    int64
	Upload    int64
	Download  int64
	UsedDelta int64
}

// TrafficReportBatch groups all SQLite mutations produced by a single agent traffic report
// so they commit in one WAL transaction instead of dozens of auto-commit fsyncs.
type TrafficReportBatch struct {
	NodeID        int64
	NodeUpload    int64
	NodeDownload  int64
	NodeUsedDelta int64
	Protocols     []ProtocolTrafficDelta
	Users         []UserTrafficDelta
	Domains       []DomainTrafficEntry
	Inbounds      []InboundTrafficDelta
	RelayRoutes   []RelayRouteTrafficDelta
	RelayPools    []RelayPoolTrafficDelta
	Now           time.Time
}

func (s *Store) ApplyTrafficReportBatch(b *TrafficReportBatch) error {
	if b == nil || b.NodeID <= 0 {
		return nil
	}
	now := b.Now
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}
	hasWork := b.NodeUpload > 0 || b.NodeDownload > 0 || b.NodeUsedDelta > 0 ||
		len(b.Protocols) > 0 || len(b.Users) > 0 || len(b.Domains) > 0 ||
		len(b.Inbounds) > 0 || len(b.RelayRoutes) > 0 || len(b.RelayPools) > 0
	if !hasWork {
		return nil
	}

	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	hourBucket := now.Format("2006-01-02 15:00")
	dayBucket := now.Format("2006-01-02")

	if b.NodeUpload > 0 || b.NodeDownload > 0 || b.NodeUsedDelta > 0 {
		if _, err := tx.Exec(
			`UPDATE nodes SET upload_used = upload_used + ?, download_used = download_used + ?, traffic_used = traffic_used + ?, updated_at = ? WHERE id = ?`,
			b.NodeUpload, b.NodeDownload, b.NodeUsedDelta, now, b.NodeID,
		); err != nil {
			return err
		}
		if b.NodeUpload > 0 || b.NodeDownload > 0 {
			if _, err := tx.Exec(
				`INSERT INTO traffic_hourly(bucket, node_id, upload, download) VALUES(?, ?, ?, ?)
				 ON CONFLICT(bucket, node_id) DO UPDATE SET upload = upload + excluded.upload, download = download + excluded.download`,
				hourBucket, b.NodeID, b.NodeUpload, b.NodeDownload,
			); err != nil {
				return err
			}
		}
	}

	if len(b.Protocols) > 0 {
		stmt, err := tx.Prepare(
			`INSERT INTO traffic_protocol_hourly(bucket, protocol, upload, download) VALUES(?, ?, ?, ?)
			 ON CONFLICT(bucket, protocol) DO UPDATE SET upload = upload + excluded.upload, download = download + excluded.download`,
		)
		if err != nil {
			return err
		}
		defer stmt.Close()
		for _, p := range b.Protocols {
			if p.Protocol == "" || (p.Upload <= 0 && p.Download <= 0) {
				continue
			}
			if _, err := stmt.Exec(hourBucket, p.Protocol, p.Upload, p.Download); err != nil {
				return err
			}
		}
		_ = stmt.Close()
	}

	if len(b.Users) > 0 {
		uStmt, err := tx.Prepare(
			`UPDATE users SET upload_used = upload_used + ?, download_used = download_used + ?, traffic_used = traffic_used + ?, updated_at = ? WHERE id = ?`,
		)
		if err != nil {
			return err
		}
		defer uStmt.Close()
		uhStmt, err := tx.Prepare(
			`INSERT INTO traffic_user_hourly(bucket, user_id, upload, download) VALUES(?, ?, ?, ?)
			 ON CONFLICT(bucket, user_id) DO UPDATE SET upload = upload + excluded.upload, download = download + excluded.download`,
		)
		if err != nil {
			return err
		}
		defer uhStmt.Close()
		unhStmt, err := tx.Prepare(
			`INSERT INTO traffic_user_node_hourly(bucket, user_id, node_id, upload, download) VALUES(?, ?, ?, ?, ?)
			 ON CONFLICT(bucket, user_id, node_id) DO UPDATE SET upload = upload + excluded.upload, download = download + excluded.download`,
		)
		if err != nil {
			return err
		}
		defer unhStmt.Close()
		for _, u := range b.Users {
			if u.UserID <= 0 || (u.Upload <= 0 && u.Download <= 0) {
				continue
			}
			if _, err := uStmt.Exec(u.Upload, u.Download, u.Upload+u.Download, now, u.UserID); err != nil {
				return err
			}
			if _, err := uhStmt.Exec(hourBucket, u.UserID, u.Upload, u.Download); err != nil {
				return err
			}
			if _, err := unhStmt.Exec(hourBucket, u.UserID, b.NodeID, u.Upload, u.Download); err != nil {
				return err
			}
		}
		_ = uStmt.Close()
		_ = uhStmt.Close()
		_ = unhStmt.Close()
	}

	if len(b.Domains) > 0 {
		dStmt, err := tx.Prepare(
			`INSERT INTO traffic_domain_daily(bucket_day, node_id, user_id, domain, upload, download)
			 VALUES(?, ?, ?, ?, ?, ?)
			 ON CONFLICT(bucket_day, node_id, user_id, domain)
			 DO UPDATE SET upload = upload + excluded.upload, download = download + excluded.download`,
		)
		if err != nil {
			return err
		}
		defer dStmt.Close()
		for _, e := range b.Domains {
			domain := strings.ToLower(strings.TrimSpace(e.Domain))
			if domain == "" || (e.Upload <= 0 && e.Download <= 0) {
				continue
			}
			uid := max(e.UserID, int64(0))
			if _, err := dStmt.Exec(dayBucket, b.NodeID, uid, domain, max(e.Upload, int64(0)), max(e.Download, int64(0))); err != nil {
				return err
			}
		}
		_ = dStmt.Close()
	}

	if len(b.Inbounds) > 0 {
		inStmt, err := tx.Prepare(
			`UPDATE inbounds SET upload_used = upload_used + ?, download_used = download_used + ?, traffic_used = traffic_used + ?, updated_at = ? WHERE id = ?`,
		)
		if err != nil {
			return err
		}
		defer inStmt.Close()
		for _, in := range b.Inbounds {
			if in.InboundID <= 0 || (in.Upload <= 0 && in.Download <= 0) {
				continue
			}
			if _, err := inStmt.Exec(in.Upload, in.Download, in.Upload+in.Download, now, in.InboundID); err != nil {
				return err
			}
		}
		_ = inStmt.Close()
	}

	if len(b.RelayRoutes) > 0 {
		rtStmt, err := tx.Prepare(
			`UPDATE relay_routes SET upload_used = upload_used + ?, download_used = download_used + ?, traffic_used = traffic_used + ?, updated_at = ? WHERE id = ?`,
		)
		if err != nil {
			return err
		}
		defer rtStmt.Close()
		for _, rt := range b.RelayRoutes {
			if rt.RouteID <= 0 || (rt.Upload <= 0 && rt.Download <= 0) {
				continue
			}
			up := max(rt.Upload, int64(0))
			down := max(rt.Download, int64(0))
			if _, err := rtStmt.Exec(up, down, up+down, now, rt.RouteID); err != nil {
				return err
			}
		}
		_ = rtStmt.Close()
	}

	if len(b.RelayPools) > 0 {
		plStmt, err := tx.Prepare(
			`UPDATE relay_pools SET upload_used = upload_used + ?, download_used = download_used + ?, traffic_used = traffic_used + ?, updated_at = ? WHERE id = ?`,
		)
		if err != nil {
			return err
		}
		defer plStmt.Close()
		for _, pl := range b.RelayPools {
			if pl.PoolID <= 0 || (pl.Upload <= 0 && pl.Download <= 0 && pl.UsedDelta <= 0) {
				continue
			}
			if _, err := plStmt.Exec(pl.Upload, pl.Download, pl.UsedDelta, now, pl.PoolID); err != nil {
				return err
			}
		}
		_ = plStmt.Close()
	}

	return tx.Commit()
}
