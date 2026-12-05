package db

import (
	"database/sql"
	"strings"
	"time"

	"github.com/mihob/mihob/internal/model"
)

func scanRelay(row interface{ Scan(...any) error }) (*model.Relay, error) {
	var r model.Relay
	var enabled int
	var entryNodeID, targetInboundID, exitNodeID, exitInboundID sql.NullInt64
	var lastReset, expireAt sql.NullTime
	err := row.Scan(
		&r.ID, &r.Name, &enabled, &r.EntryType, &entryNodeID, &r.EntryHost, &r.EntryListen, &r.EntryPort,
		&r.ShareHost, &r.Network, &targetInboundID, &r.TargetAddr,
		&exitNodeID, &exitInboundID,
		&r.TrafficLimit, &r.TrafficUsed, &r.UploadUsed, &r.DownloadUsed,
		&r.TrafficBillingMode, &r.TrafficMultiplier, &r.ResetDay, &lastReset, &expireAt, &r.BillingCycle, &r.Remark,
		&r.SortOrder, &r.CreatedAt, &r.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	r.Enabled = enabled == 1
	r.EntryType = model.NormalizeRelayEntryType(r.EntryType)
	r.Network = model.NormalizeRelayNetwork(r.Network)
	r.TrafficBillingMode = model.NormalizeTrafficBillingMode(r.TrafficBillingMode)
	if entryNodeID.Valid {
		v := entryNodeID.Int64
		r.EntryNodeID = &v
	}
	if targetInboundID.Valid {
		v := targetInboundID.Int64
		r.TargetInboundID = &v
	}
	if exitNodeID.Valid {
		v := exitNodeID.Int64
		r.ExitNodeID = &v
	}
	if exitInboundID.Valid {
		v := exitInboundID.Int64
		r.ExitInboundID = &v
	}
	if lastReset.Valid {
		t := lastReset.Time
		r.LastResetAt = &t
	}
	if expireAt.Valid {
		t := expireAt.Time
		r.ExpireAt = &t
	}
	return &r, nil
}

const relaySelectCols = `id, name, enabled, entry_type, entry_node_id, entry_host, entry_listen, entry_port, share_host, network, target_inbound_id, target_addr, exit_node_id, exit_inbound_id, traffic_limit, traffic_used, upload_used, download_used, traffic_billing_mode, traffic_multiplier, reset_day, last_reset_at, expire_at, billing_cycle, remark, sort_order, created_at, updated_at`

func (s *Store) ListRelays() ([]model.Relay, error) {
	rows, err := s.db.Query(
		`SELECT ` + relaySelectCols + ` FROM relays ORDER BY sort_order ASC, id ASC`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.Relay{}
	for rows.Next() {
		r, err := scanRelay(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *r)
	}
	return out, rows.Err()
}

func (s *Store) GetRelay(id int64) (*model.Relay, error) {
	return scanRelay(s.db.QueryRow(
		`SELECT `+relaySelectCols+` FROM relays WHERE id = ?`, id,
	))
}

func normalizeRelayFields(r *model.Relay) {
	r.EntryType = model.NormalizeRelayEntryType(r.EntryType)
	r.EntryHost = strings.TrimSpace(r.EntryHost)
	if strings.TrimSpace(r.EntryListen) == "" {
		r.EntryListen = "0.0.0.0"
	} else {
		r.EntryListen = strings.TrimSpace(r.EntryListen)
	}
	r.Network = model.NormalizeRelayNetwork(r.Network)
	r.Name = strings.TrimSpace(r.Name)
	r.ShareHost = strings.TrimSpace(r.ShareHost)
	r.TargetAddr = strings.TrimSpace(r.TargetAddr)
	r.TrafficBillingMode = model.NormalizeTrafficBillingMode(r.TrafficBillingMode)
	if r.TrafficMultiplier < 0 {
		r.TrafficMultiplier = 0
	}
	if r.ResetDay < 1 || r.ResetDay > 31 {
		r.ResetDay = 1
	}
	r.BillingCycle = strings.TrimSpace(r.BillingCycle)
	r.Remark = strings.TrimSpace(r.Remark)
}

func (s *Store) CreateRelay(r *model.Relay) error {
	now := time.Now().UTC()
	normalizeRelayFields(r)

	var maxSort int
	_ = s.db.QueryRow(`SELECT COALESCE(MAX(sort_order), 0) FROM relays`).Scan(&maxSort)
	r.SortOrder = maxSort + 1

	res, err := s.db.Exec(
		`INSERT INTO relays(name, enabled, entry_type, entry_node_id, entry_host, entry_listen, entry_port, share_host, network, target_inbound_id, target_addr, exit_node_id, exit_inbound_id, traffic_limit, traffic_billing_mode, traffic_multiplier, reset_day, expire_at, billing_cycle, remark, sort_order, created_at, updated_at)
		 VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		r.Name, boolToInt(r.Enabled), r.EntryType, r.EntryNodeID, r.EntryHost, r.EntryListen, r.EntryPort,
		r.ShareHost, r.Network, r.TargetInboundID, r.TargetAddr, r.ExitNodeID, r.ExitInboundID,
		r.TrafficLimit, r.TrafficBillingMode, r.TrafficMultiplier, r.ResetDay, r.ExpireAt, r.BillingCycle, r.Remark,
		r.SortOrder, now, now,
	)
	if err != nil {
		return err
	}
	r.ID, _ = res.LastInsertId()
	r.CreatedAt = now
	r.UpdatedAt = now
	return nil
}

func (s *Store) UpdateRelay(r *model.Relay) error {
	now := time.Now().UTC()
	normalizeRelayFields(r)

	_, err := s.db.Exec(
		`UPDATE relays SET name=?, enabled=?, entry_type=?, entry_node_id=?, entry_host=?, entry_listen=?, entry_port=?, share_host=?, network=?, target_inbound_id=?, target_addr=?, exit_node_id=?, exit_inbound_id=?, traffic_limit=?, traffic_billing_mode=?, traffic_multiplier=?, reset_day=?, expire_at=?, billing_cycle=?, remark=?, updated_at=? WHERE id=?`,
		r.Name, boolToInt(r.Enabled), r.EntryType, r.EntryNodeID, r.EntryHost, r.EntryListen, r.EntryPort,
		r.ShareHost, r.Network, r.TargetInboundID, r.TargetAddr, r.ExitNodeID, r.ExitInboundID,
		r.TrafficLimit, r.TrafficBillingMode, r.TrafficMultiplier, r.ResetDay, r.ExpireAt, r.BillingCycle, r.Remark,
		now, r.ID,
	)
	if err == nil {
		r.UpdatedAt = now
	}
	return err
}

func (s *Store) SetRelayEnabled(id int64, enabled bool) error {
	_, err := s.db.Exec(
		`UPDATE relays SET enabled=?, updated_at=? WHERE id=?`,
		boolToInt(enabled), time.Now().UTC(), id,
	)
	return err
}

func (s *Store) AddRelayTraffic(id, up, down, usedDelta int64) error {
	if id <= 0 || (up <= 0 && down <= 0 && usedDelta <= 0) {
		return nil
	}
	_, err := s.db.Exec(
		`UPDATE relays SET upload_used = upload_used + ?, download_used = download_used + ?, traffic_used = traffic_used + ?, updated_at = ? WHERE id = ?`,
		up, down, usedDelta, time.Now().UTC(), id,
	)
	return err
}

func (s *Store) SetRelayTraffic(id, trafficUsed int64) error {
	if trafficUsed < 0 {
		trafficUsed = 0
	}
	var oldUp, oldDown int64
	_ = s.db.QueryRow(`SELECT upload_used, download_used FROM relays WHERE id = ?`, id).Scan(&oldUp, &oldDown)

	var newUp, newDown int64
	if oldSum := oldUp + oldDown; oldSum > 0 && trafficUsed > 0 {
		newUp = int64(float64(trafficUsed) * (float64(oldUp) / float64(oldSum)))
		newDown = trafficUsed - newUp
	} else {
		newUp = trafficUsed / 2
		newDown = trafficUsed - newUp
	}

	_, err := s.db.Exec(
		`UPDATE relays SET traffic_used=?, upload_used=?, download_used=?, updated_at=? WHERE id=?`,
		trafficUsed, newUp, newDown, time.Now().UTC(), id,
	)
	return err
}

func (s *Store) ResetRelayTraffic(id int64) error {
	now := time.Now().UTC()
	_, err := s.db.Exec(
		`UPDATE relays SET traffic_used=0, upload_used=0, download_used=0, last_reset_at=?, updated_at=? WHERE id=?`,
		now, now, id,
	)
	return err
}

func (s *Store) DeleteRelay(id int64) error {
	_, err := s.db.Exec(`DELETE FROM relays WHERE id = ?`, id)
	return err
}

func (s *Store) ReorderRelays(ids []int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for i, id := range ids {
		if _, err := tx.Exec(`UPDATE relays SET sort_order = ? WHERE id = ?`, i+1, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) HasRelayPortConflict(nodeID int64, port int, excludeRelayID int64) (bool, error) {
	var count int
	err := s.db.QueryRow(
		`SELECT COUNT(1) FROM relays WHERE entry_type = 'managed' AND entry_node_id = ? AND entry_port = ? AND id != ?`,
		nodeID, port, excludeRelayID,
	).Scan(&count)
	return count > 0, err
}

func (s *Store) HasInboundPortConflict(nodeID int64, port int, excludeInboundID int64) (bool, error) {
	var count int
	err := s.db.QueryRow(
		`SELECT COUNT(1) FROM inbounds WHERE node_id = ? AND port = ? AND id != ?`,
		nodeID, port, excludeInboundID,
	).Scan(&count)
	return count > 0, err
}
