package db

import (
	"database/sql"
	"strings"
	"time"

	"github.com/mihob/mihob/internal/model"
)

// --- Relay Pools ---

const relayPoolSelectCols = `id, name, enabled, default_host, traffic_limit, traffic_used, upload_used, download_used, traffic_billing_mode, traffic_multiplier, reset_day, last_reset_at, expire_at, billing_cycle, remark, sort_order, created_at, updated_at`

func scanRelayPool(row interface{ Scan(...any) error }) (*model.RelayPool, error) {
	var p model.RelayPool
	var enabled int
	var lastReset, expireAt sql.NullTime
	err := row.Scan(
		&p.ID, &p.Name, &enabled, &p.DefaultHost,
		&p.TrafficLimit, &p.TrafficUsed, &p.UploadUsed, &p.DownloadUsed,
		&p.TrafficBillingMode, &p.TrafficMultiplier, &p.ResetDay, &lastReset, &expireAt, &p.BillingCycle,
		&p.Remark, &p.SortOrder, &p.CreatedAt, &p.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	p.Enabled = enabled == 1
	p.TrafficBillingMode = model.NormalizeTrafficBillingMode(p.TrafficBillingMode)
	if lastReset.Valid {
		t := lastReset.Time
		p.LastResetAt = &t
	}
	if expireAt.Valid {
		t := expireAt.Time
		p.ExpireAt = &t
	}
	return &p, nil
}

func normalizeRelayPoolFields(p *model.RelayPool) {
	p.Name = strings.TrimSpace(p.Name)
	p.DefaultHost = strings.TrimSpace(p.DefaultHost)
	p.TrafficBillingMode = model.NormalizeTrafficBillingMode(p.TrafficBillingMode)
	if p.TrafficLimit < 0 {
		p.TrafficLimit = 0
	}
	if p.TrafficMultiplier < 0 {
		p.TrafficMultiplier = 0
	}
	if p.ResetDay < 1 || p.ResetDay > 31 {
		p.ResetDay = 1
	}
	p.BillingCycle = strings.TrimSpace(p.BillingCycle)
	p.Remark = strings.TrimSpace(p.Remark)
}

func (s *Store) ListRelayPools() ([]model.RelayPool, error) {
	rows, err := s.db.Query(`SELECT ` + relayPoolSelectCols + ` FROM relay_pools ORDER BY sort_order ASC, id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.RelayPool{}
	for rows.Next() {
		p, err := scanRelayPool(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	return out, rows.Err()
}

func (s *Store) GetRelayPool(id int64) (*model.RelayPool, error) {
	return scanRelayPool(s.db.QueryRow(`SELECT `+relayPoolSelectCols+` FROM relay_pools WHERE id = ?`, id))
}

func (s *Store) CreateRelayPool(p *model.RelayPool) error {
	now := time.Now().UTC()
	normalizeRelayPoolFields(p)

	var maxSort int
	_ = s.db.QueryRow(`SELECT COALESCE(MAX(sort_order), 0) FROM relay_pools`).Scan(&maxSort)
	p.SortOrder = maxSort + 1

	res, err := s.db.Exec(
		`INSERT INTO relay_pools(name, enabled, default_host, traffic_limit, traffic_billing_mode, traffic_multiplier, reset_day, expire_at, billing_cycle, remark, sort_order, created_at, updated_at)
		 VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		p.Name, boolToInt(p.Enabled), p.DefaultHost,
		p.TrafficLimit, p.TrafficBillingMode, p.TrafficMultiplier, p.ResetDay, p.ExpireAt, p.BillingCycle,
		p.Remark, p.SortOrder, now, now,
	)
	if err != nil {
		return err
	}
	p.ID, _ = res.LastInsertId()
	p.CreatedAt = now
	p.UpdatedAt = now
	return nil
}

func (s *Store) UpdateRelayPool(p *model.RelayPool) error {
	now := time.Now().UTC()
	normalizeRelayPoolFields(p)

	_, err := s.db.Exec(
		`UPDATE relay_pools SET name=?, enabled=?, default_host=?, traffic_limit=?, traffic_billing_mode=?, traffic_multiplier=?, reset_day=?, expire_at=?, billing_cycle=?, remark=?, updated_at=? WHERE id=?`,
		p.Name, boolToInt(p.Enabled), p.DefaultHost,
		p.TrafficLimit, p.TrafficBillingMode, p.TrafficMultiplier, p.ResetDay, p.ExpireAt, p.BillingCycle,
		p.Remark, now, p.ID,
	)
	if err == nil {
		p.UpdatedAt = now
	}
	return err
}

func (s *Store) SetRelayPoolEnabled(id int64, enabled bool) error {
	_, err := s.db.Exec(`UPDATE relay_pools SET enabled=?, updated_at=? WHERE id=?`, boolToInt(enabled), time.Now().UTC(), id)
	return err
}

func (s *Store) AddRelayPoolTraffic(id, up, down, usedDelta int64) error {
	if id <= 0 || (up <= 0 && down <= 0 && usedDelta <= 0) {
		return nil
	}
	_, err := s.db.Exec(
		`UPDATE relay_pools SET upload_used = upload_used + ?, download_used = download_used + ?, traffic_used = traffic_used + ?, updated_at = ? WHERE id = ?`,
		up, down, usedDelta, time.Now().UTC(), id,
	)
	return err
}

func (s *Store) SetRelayPoolTraffic(id, trafficUsed int64) error {
	if trafficUsed < 0 {
		trafficUsed = 0
	}
	var oldUp, oldDown int64
	_ = s.db.QueryRow(`SELECT upload_used, download_used FROM relay_pools WHERE id = ?`, id).Scan(&oldUp, &oldDown)

	var newUp, newDown int64
	if oldSum := oldUp + oldDown; oldSum > 0 && trafficUsed > 0 {
		newUp = int64(float64(trafficUsed) * (float64(oldUp) / float64(oldSum)))
		newDown = trafficUsed - newUp
	} else {
		newUp = trafficUsed / 2
		newDown = trafficUsed - newUp
	}

	_, err := s.db.Exec(
		`UPDATE relay_pools SET traffic_used=?, upload_used=?, download_used=?, updated_at=? WHERE id=?`,
		trafficUsed, newUp, newDown, time.Now().UTC(), id,
	)
	return err
}

func (s *Store) ResetRelayPoolTraffic(id int64) error {
	now := time.Now().UTC()
	_, err := s.db.Exec(
		`UPDATE relay_pools SET traffic_used=0, upload_used=0, download_used=0, last_reset_at=?, updated_at=? WHERE id=?`,
		now, now, id,
	)
	return err
}

func (s *Store) DeleteRelayPool(id int64) error {
	_, err := s.db.Exec(`DELETE FROM relay_pools WHERE id = ?`, id)
	return err
}

func (s *Store) ReorderRelayPools(ids []int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for i, id := range ids {
		if _, err := tx.Exec(`UPDATE relay_pools SET sort_order = ? WHERE id = ?`, i+1, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// --- Relay Routes ---

const relayRouteSelectCols = `id, name, enabled, mode, pool_id, entry_node_id, entry_host, entry_listen, entry_port, share_host, network, target_inbound_id, target_addr, exit_node_id, exit_inbound_id, sort_order, created_at, updated_at`

func scanRelayRoute(row interface{ Scan(...any) error }) (*model.RelayRoute, error) {
	var r model.RelayRoute
	var enabled int
	var poolID, entryNodeID, targetInboundID, exitNodeID, exitInboundID sql.NullInt64
	err := row.Scan(
		&r.ID, &r.Name, &enabled, &r.Mode, &poolID, &entryNodeID, &r.EntryHost, &r.EntryListen, &r.EntryPort,
		&r.ShareHost, &r.Network, &targetInboundID, &r.TargetAddr,
		&exitNodeID, &exitInboundID, &r.SortOrder, &r.CreatedAt, &r.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	r.Enabled = enabled == 1
	r.Mode = model.NormalizeRelayRouteMode(r.Mode)
	r.Network = model.NormalizeRelayNetwork(r.Network)
	if poolID.Valid {
		v := poolID.Int64
		r.PoolID = &v
	}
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
	return &r, nil
}

func normalizeRelayRouteFields(r *model.RelayRoute) {
	r.Name = strings.TrimSpace(r.Name)
	r.Mode = model.NormalizeRelayRouteMode(r.Mode)
	r.EntryHost = strings.TrimSpace(r.EntryHost)
	if strings.TrimSpace(r.EntryListen) == "" {
		r.EntryListen = "0.0.0.0"
	} else {
		r.EntryListen = strings.TrimSpace(r.EntryListen)
	}
	r.ShareHost = strings.TrimSpace(r.ShareHost)
	r.Network = model.NormalizeRelayNetwork(r.Network)
	r.TargetAddr = strings.TrimSpace(r.TargetAddr)
}

func (s *Store) ListRelayRoutes() ([]model.RelayRoute, error) {
	rows, err := s.db.Query(`SELECT ` + relayRouteSelectCols + ` FROM relay_routes ORDER BY sort_order ASC, id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.RelayRoute{}
	for rows.Next() {
		r, err := scanRelayRoute(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *r)
	}
	return out, rows.Err()
}

func (s *Store) GetRelayRoute(id int64) (*model.RelayRoute, error) {
	return scanRelayRoute(s.db.QueryRow(`SELECT `+relayRouteSelectCols+` FROM relay_routes WHERE id = ?`, id))
}

func (s *Store) CreateRelayRoute(r *model.RelayRoute) error {
	now := time.Now().UTC()
	normalizeRelayRouteFields(r)

	var maxSort int
	_ = s.db.QueryRow(`SELECT COALESCE(MAX(sort_order), 0) FROM relay_routes`).Scan(&maxSort)
	r.SortOrder = maxSort + 1

	res, err := s.db.Exec(
		`INSERT INTO relay_routes(name, enabled, mode, pool_id, entry_node_id, entry_host, entry_listen, entry_port, share_host, network, target_inbound_id, target_addr, exit_node_id, exit_inbound_id, sort_order, created_at, updated_at)
		 VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		r.Name, boolToInt(r.Enabled), r.Mode, r.PoolID, r.EntryNodeID, r.EntryHost, r.EntryListen, r.EntryPort,
		r.ShareHost, r.Network, r.TargetInboundID, r.TargetAddr, r.ExitNodeID, r.ExitInboundID,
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

func (s *Store) UpdateRelayRoute(r *model.RelayRoute) error {
	now := time.Now().UTC()
	normalizeRelayRouteFields(r)

	_, err := s.db.Exec(
		`UPDATE relay_routes SET name=?, enabled=?, mode=?, pool_id=?, entry_node_id=?, entry_host=?, entry_listen=?, entry_port=?, share_host=?, network=?, target_inbound_id=?, target_addr=?, exit_node_id=?, exit_inbound_id=?, updated_at=? WHERE id=?`,
		r.Name, boolToInt(r.Enabled), r.Mode, r.PoolID, r.EntryNodeID, r.EntryHost, r.EntryListen, r.EntryPort,
		r.ShareHost, r.Network, r.TargetInboundID, r.TargetAddr, r.ExitNodeID, r.ExitInboundID,
		now, r.ID,
	)
	if err == nil {
		r.UpdatedAt = now
	}
	return err
}

func (s *Store) SetRelayRouteEnabled(id int64, enabled bool) error {
	_, err := s.db.Exec(`UPDATE relay_routes SET enabled=?, updated_at=? WHERE id=?`, boolToInt(enabled), time.Now().UTC(), id)
	return err
}

func (s *Store) DeleteRelayRoute(id int64) error {
	_, err := s.db.Exec(`DELETE FROM relay_routes WHERE id = ?`, id)
	return err
}

func (s *Store) ReorderRelayRoutes(ids []int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for i, id := range ids {
		if _, err := tx.Exec(`UPDATE relay_routes SET sort_order = ? WHERE id = ?`, i+1, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) HasRelayRoutePortConflict(nodeID int64, port int, excludeRouteID int64) (bool, error) {
	var count int
	err := s.db.QueryRow(
		`SELECT COUNT(1) FROM relay_routes WHERE mode = 'node' AND entry_node_id = ? AND entry_port = ? AND id != ?`,
		nodeID, port, excludeRouteID,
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
