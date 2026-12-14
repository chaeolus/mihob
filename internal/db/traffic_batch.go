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
		len(b.Protocols) > 0 || len(b.Users) > 0 || len(b.Domains) > 0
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
		for _, p := range b.Protocols {
			if p.Protocol == "" || (p.Upload <= 0 && p.Download <= 0) {
				continue
			}
			if _, err := stmt.Exec(hourBucket, p.Protocol, p.Upload, p.Download); err != nil {
				_ = stmt.Close()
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
		uhStmt, err := tx.Prepare(
			`INSERT INTO traffic_user_hourly(bucket, user_id, upload, download) VALUES(?, ?, ?, ?)
			 ON CONFLICT(bucket, user_id) DO UPDATE SET upload = upload + excluded.upload, download = download + excluded.download`,
		)
		if err != nil {
			_ = uStmt.Close()
			return err
		}
		unhStmt, err := tx.Prepare(
			`INSERT INTO traffic_user_node_hourly(bucket, user_id, node_id, upload, download) VALUES(?, ?, ?, ?, ?)
			 ON CONFLICT(bucket, user_id, node_id) DO UPDATE SET upload = upload + excluded.upload, download = download + excluded.download`,
		)
		if err != nil {
			_ = uStmt.Close()
			_ = uhStmt.Close()
			return err
		}
		for _, u := range b.Users {
			if u.UserID <= 0 || (u.Upload <= 0 && u.Download <= 0) {
				continue
			}
			if _, err := uStmt.Exec(u.Upload, u.Download, u.Upload+u.Download, now, u.UserID); err != nil {
				_ = uStmt.Close()
				_ = uhStmt.Close()
				_ = unhStmt.Close()
				return err
			}
			if _, err := uhStmt.Exec(hourBucket, u.UserID, u.Upload, u.Download); err != nil {
				_ = uStmt.Close()
				_ = uhStmt.Close()
				_ = unhStmt.Close()
				return err
			}
			if _, err := unhStmt.Exec(hourBucket, u.UserID, b.NodeID, u.Upload, u.Download); err != nil {
				_ = uStmt.Close()
				_ = uhStmt.Close()
				_ = unhStmt.Close()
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
		for _, e := range b.Domains {
			domain := strings.ToLower(strings.TrimSpace(e.Domain))
			if domain == "" || (e.Upload <= 0 && e.Download <= 0) {
				continue
			}
			uid := max(e.UserID, int64(0))
			if _, err := dStmt.Exec(dayBucket, b.NodeID, uid, domain, max(e.Upload, int64(0)), max(e.Download, int64(0))); err != nil {
				_ = dStmt.Close()
				return err
			}
		}
		_ = dStmt.Close()
	}

	return tx.Commit()
}
