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
	var targetInboundID, exitNodeID, exitInboundID sql.NullInt64
	err := row.Scan(
		&r.ID, &r.Name, &enabled, &r.EntryNodeID, &r.EntryListen, &r.EntryPort,
		&r.ShareHost, &r.Network, &targetInboundID, &r.TargetAddr,
		&exitNodeID, &exitInboundID, &r.SortOrder, &r.CreatedAt, &r.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	r.Enabled = enabled == 1
	r.Network = model.NormalizeRelayNetwork(r.Network)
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

const relaySelectCols = `id, name, enabled, entry_node_id, entry_listen, entry_port, share_host, network, target_inbound_id, target_addr, exit_node_id, exit_inbound_id, sort_order, created_at, updated_at`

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

func (s *Store) CreateRelay(r *model.Relay) error {
	now := time.Now().UTC()
	if strings.TrimSpace(r.EntryListen) == "" {
		r.EntryListen = "0.0.0.0"
	} else {
		r.EntryListen = strings.TrimSpace(r.EntryListen)
	}
	r.Network = model.NormalizeRelayNetwork(r.Network)
	r.Name = strings.TrimSpace(r.Name)
	r.ShareHost = strings.TrimSpace(r.ShareHost)
	r.TargetAddr = strings.TrimSpace(r.TargetAddr)

	var maxSort int
	_ = s.db.QueryRow(`SELECT COALESCE(MAX(sort_order), 0) FROM relays`).Scan(&maxSort)
	r.SortOrder = maxSort + 1

	res, err := s.db.Exec(
		`INSERT INTO relays(name, enabled, entry_node_id, entry_listen, entry_port, share_host, network, target_inbound_id, target_addr, exit_node_id, exit_inbound_id, sort_order, created_at, updated_at)
		 VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		r.Name, boolToInt(r.Enabled), r.EntryNodeID, r.EntryListen, r.EntryPort,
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

func (s *Store) UpdateRelay(r *model.Relay) error {
	now := time.Now().UTC()
	if strings.TrimSpace(r.EntryListen) == "" {
		r.EntryListen = "0.0.0.0"
	} else {
		r.EntryListen = strings.TrimSpace(r.EntryListen)
	}
	r.Network = model.NormalizeRelayNetwork(r.Network)
	r.Name = strings.TrimSpace(r.Name)
	r.ShareHost = strings.TrimSpace(r.ShareHost)
	r.TargetAddr = strings.TrimSpace(r.TargetAddr)

	_, err := s.db.Exec(
		`UPDATE relays SET name=?, enabled=?, entry_node_id=?, entry_listen=?, entry_port=?, share_host=?, network=?, target_inbound_id=?, target_addr=?, exit_node_id=?, exit_inbound_id=?, updated_at=? WHERE id=?`,
		r.Name, boolToInt(r.Enabled), r.EntryNodeID, r.EntryListen, r.EntryPort,
		r.ShareHost, r.Network, r.TargetInboundID, r.TargetAddr, r.ExitNodeID, r.ExitInboundID,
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
		`SELECT COUNT(1) FROM relays WHERE entry_node_id = ? AND entry_port = ? AND id != ?`,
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
