package db

import (
	"database/sql"
	"encoding/json"
	"time"

	"github.com/mihob/mihob/internal/crypto"
	"github.com/mihob/mihob/internal/model"
)

func scanNode(row interface{ Scan(...any) error }) (*model.Node, error) {
	var n model.Node
	var enabled, autoRenew int
	var tagsJSON string
	var outboundJSON string
	var serverTmplID, serverIPv6 sql.NullInt64
	var lastReset, expireAt, lastSeen sql.NullTime
	err := row.Scan(
		&n.ID, &n.Name, &n.Host, &tagsJSON, &n.Token, &enabled,
		&n.TrafficLimit, &n.TrafficUsed, &n.UploadUsed, &n.DownloadUsed,
		&n.TrafficSource, &n.TrafficBillingMode, &n.TrafficInterface,
		&n.TrafficMultiplier, &n.ResetDay, &lastReset, &expireAt, &n.BillingCycle, &autoRenew, &n.Remark,
		&serverTmplID, &n.ServerLogLevel, &serverIPv6, &outboundJSON, &n.ExtraServerYAML,
		&n.MihomoVersion, &n.AgentVersion, &n.ConfigHash, &n.ConfigStatus,
		&n.ConfigError, &lastSeen, &n.CreatedAt, &n.UpdatedAt, &n.InboundCount,
	)
	if err != nil {
		return nil, err
	}
	n.TrafficSource = model.NormalizeTrafficSource(n.TrafficSource)
	n.TrafficBillingMode = model.NormalizeTrafficBillingMode(n.TrafficBillingMode)
	n.Enabled = enabled == 1
	n.AutoRenew = autoRenew == 1
	_ = json.Unmarshal([]byte(tagsJSON), &n.Tags)
	n.Tags = model.NormalizeTags(n.Tags)
	if outboundJSON != "" {
		_ = json.Unmarshal([]byte(outboundJSON), &n.OutboundConfig)
	}
	n.OutboundConfig.Normalize()
	if serverTmplID.Valid {
		v := serverTmplID.Int64
		n.ServerTemplateID = &v
	}
	if serverIPv6.Valid {
		v := serverIPv6.Int64 == 1
		n.ServerIPv6 = &v
	}
	if lastReset.Valid {
		t := lastReset.Time
		n.LastResetAt = &t
	}
	if expireAt.Valid {
		t := expireAt.Time
		n.ExpireAt = &t
	}
	if lastSeen.Valid {
		t := lastSeen.Time
		n.LastSeenAt = &t
	}
	return &n, nil
}

func nullBoolToSQL(b *bool) any {
	if b == nil {
		return nil
	}
	return boolToInt(*b)
}

const nodeSelectSQL = `
SELECT n.id, n.name, n.host, n.tags, n.token, n.enabled,
       n.traffic_limit, n.traffic_used, n.upload_used, n.download_used,
       n.traffic_source, n.traffic_billing_mode, n.traffic_interface,
       n.traffic_multiplier, n.reset_day, n.last_reset_at, n.expire_at, n.billing_cycle, n.auto_renew, n.remark,
       n.server_template_id, n.server_log_level, n.server_ipv6, n.outbound_config, n.extra_server_yaml,
       n.mihomo_version, n.agent_version, n.config_hash, n.config_status,
       n.config_error, n.last_seen_at, n.created_at, n.updated_at,
       (SELECT COUNT(1) FROM inbounds i WHERE i.node_id = n.id) AS inbound_count
FROM nodes n
`

func (s *Store) ListNodes() ([]model.Node, error) {
	rows, err := s.db.Query(nodeSelectSQL + ` ORDER BY n.sort_order ASC, n.id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.Node{}
	for rows.Next() {
		n, err := scanNode(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *n)
	}
	return out, rows.Err()
}

func (s *Store) ReorderNodes(ids []int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for i, id := range ids {
		if _, err := tx.Exec(`UPDATE nodes SET sort_order = ? WHERE id = ?`, i+1, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) GetNode(id int64) (*model.Node, error) {
	return scanNode(s.db.QueryRow(nodeSelectSQL+` WHERE n.id = ?`, id))
}

func (s *Store) GetNodeByToken(token string) (*model.Node, error) {
	return scanNode(s.db.QueryRow(nodeSelectSQL+` WHERE n.token = ?`, token))
}

func (s *Store) CreateNode(n *model.Node) error {
	now := time.Now().UTC()
	if n.Token == "" {
		n.Token = crypto.RandomToken(24)
	}
	if n.TrafficMultiplier <= 0 {
		n.TrafficMultiplier = 1.0
	}
	if n.ResetDay < 1 || n.ResetDay > 31 {
		n.ResetDay = 1
	}
	n.TrafficSource = model.NormalizeTrafficSource(n.TrafficSource)
	n.TrafficBillingMode = model.NormalizeTrafficBillingMode(n.TrafficBillingMode)
	n.Tags = model.NormalizeTags(n.Tags)
	tagsJSON, _ := json.Marshal(n.Tags)
	n.OutboundConfig.Normalize()
	outboundJSON, _ := json.Marshal(n.OutboundConfig)
	res, err := s.db.Exec(
		`INSERT INTO nodes(name, host, tags, token, enabled, traffic_limit, traffic_source, traffic_billing_mode, traffic_interface, traffic_multiplier, reset_day, expire_at, billing_cycle, auto_renew, remark, server_template_id, server_log_level, server_ipv6, outbound_config, extra_server_yaml, config_status, created_at, updated_at)
		 VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'pending', ?, ?)`,
		n.Name, n.Host, string(tagsJSON), n.Token, boolToInt(n.Enabled),
		n.TrafficLimit, n.TrafficSource, n.TrafficBillingMode, n.TrafficInterface, n.TrafficMultiplier, n.ResetDay, n.ExpireAt, n.BillingCycle, boolToInt(n.AutoRenew), n.Remark,
		n.ServerTemplateID, n.ServerLogLevel, nullBoolToSQL(n.ServerIPv6), string(outboundJSON), n.ExtraServerYAML, now, now,
	)
	if err != nil {
		return err
	}
	n.ID, _ = res.LastInsertId()
	n.CreatedAt = now
	n.UpdatedAt = now
	n.ConfigStatus = "pending"
	return nil
}

func (s *Store) UpdateNode(n *model.Node) error {
	if n.TrafficMultiplier <= 0 {
		n.TrafficMultiplier = 1.0
	}
	if n.ResetDay < 1 || n.ResetDay > 31 {
		n.ResetDay = 1
	}
	n.TrafficSource = model.NormalizeTrafficSource(n.TrafficSource)
	n.TrafficBillingMode = model.NormalizeTrafficBillingMode(n.TrafficBillingMode)
	n.Tags = model.NormalizeTags(n.Tags)
	tagsJSON, _ := json.Marshal(n.Tags)
	n.OutboundConfig.Normalize()
	outboundJSON, _ := json.Marshal(n.OutboundConfig)
	now := time.Now().UTC()
	_, err := s.db.Exec(
		`UPDATE nodes SET name=?, host=?, tags=?, enabled=?, traffic_limit=?, traffic_source=?, traffic_billing_mode=?, traffic_interface=?, traffic_multiplier=?, reset_day=?, expire_at=?, billing_cycle=?, auto_renew=?, remark=?, server_template_id=?, server_log_level=?, server_ipv6=?, outbound_config=?, extra_server_yaml=?, updated_at=? WHERE id=?`,
		n.Name, n.Host, string(tagsJSON), boolToInt(n.Enabled),
		n.TrafficLimit, n.TrafficSource, n.TrafficBillingMode, n.TrafficInterface, n.TrafficMultiplier, n.ResetDay, n.ExpireAt, n.BillingCycle, boolToInt(n.AutoRenew), n.Remark,
		n.ServerTemplateID, n.ServerLogLevel, nullBoolToSQL(n.ServerIPv6), string(outboundJSON), n.ExtraServerYAML, now, n.ID,
	)
	return err
}

func (s *Store) UpdateNodeExpireAt(id int64, expireAt time.Time) error {
	_, err := s.db.Exec(
		`UPDATE nodes SET expire_at=?, updated_at=? WHERE id=?`,
		expireAt.UTC(), time.Now().UTC(), id,
	)
	return err
}

func (s *Store) ListNodeIDsByServerTemplate(templateID int64, includeDefaultNodes bool) ([]int64, error) {
	var (
		rows *sql.Rows
		err  error
	)
	if includeDefaultNodes {
		rows, err = s.db.Query(`SELECT id FROM nodes WHERE server_template_id = ? OR server_template_id IS NULL`, templateID)
	} else {
		rows, err = s.db.Query(`SELECT id FROM nodes WHERE server_template_id = ?`, templateID)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func (s *Store) SetNodeTraffic(id, trafficUsed int64) error {
	if trafficUsed < 0 {
		trafficUsed = 0
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	var oldUp, oldDown int64
	_ = tx.QueryRow(`SELECT upload_used, download_used FROM nodes WHERE id = ?`, id).Scan(&oldUp, &oldDown)

	var newUp, newDown int64
	if oldSum := oldUp + oldDown; oldSum > 0 && trafficUsed > 0 {
		newUp = int64(float64(trafficUsed) * (float64(oldUp) / float64(oldSum)))
		newDown = trafficUsed - newUp
	} else {
		newUp = trafficUsed / 2
		newDown = trafficUsed - newUp
	}

	now := time.Now().UTC()
	if _, err := tx.Exec(
		`UPDATE nodes SET traffic_used=?, upload_used=?, download_used=?, updated_at=? WHERE id=?`,
		trafficUsed, newUp, newDown, now, id,
	); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) DeleteNode(id int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	// Collect inbound IDs belonging to this node before cascade delete so stale user access_policy refs can be pruned.
	removedInbounds := map[int64]bool{}
	if inRows, qErr := tx.Query(`SELECT id FROM inbounds WHERE node_id = ?`, id); qErr == nil {
		defer inRows.Close()
		for inRows.Next() {
			var inID int64
			if inRows.Scan(&inID) == nil && inID > 0 {
				removedInbounds[inID] = true
			}
		}
		if inErr := inRows.Err(); inErr != nil {
			return inErr
		}
		_ = inRows.Close()
	}

	if _, err := tx.Exec(
		`INSERT OR REPLACE INTO deleted_nodes(id, name) SELECT id, name FROM nodes WHERE id = ?`, id,
	); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM nodes WHERE id = ?`, id); err != nil {
		return err
	}

	// Clean stale node/inbound references in users.access_policy JSON.
	type policyUpdate struct {
		userID int64
		raw    string
	}
	var updates []policyUpdate
	if uRows, qErr := tx.Query(`SELECT id, access_policy FROM users`); qErr == nil {
		defer uRows.Close()
		for uRows.Next() {
			var uid int64
			var raw string
			if uRows.Scan(&uid, &raw) != nil || raw == "" || raw == "{}" {
				continue
			}
			var pol model.AccessPolicy
			if json.Unmarshal([]byte(raw), &pol) != nil {
				continue
			}
			if pol.PruneRemovedRefs(id, removedInbounds) {
				if encoded, mErr := json.Marshal(pol); mErr == nil {
					updates = append(updates, policyUpdate{userID: uid, raw: string(encoded)})
				}
			}
		}
		if uErr := uRows.Err(); uErr != nil {
			return uErr
		}
		_ = uRows.Close()
	}
	now := time.Now().UTC()
	for _, up := range updates {
		if _, err := tx.Exec(`UPDATE users SET access_policy = ?, updated_at = ? WHERE id = ?`, up.raw, now, up.userID); err != nil {
			return err
		}
	}

	return tx.Commit()
}

func (s *Store) ResetNodeTraffic(id int64) error {
	now := time.Now().UTC()
	_, err := s.db.Exec(
		`UPDATE nodes SET traffic_used=0, upload_used=0, download_used=0, last_reset_at=?, updated_at=? WHERE id=?`,
		now, now, id,
	)
	return err
}

func (s *Store) RegenerateNodeToken(id int64) (string, error) {
	tok := crypto.RandomToken(24)
	_, err := s.db.Exec(`UPDATE nodes SET token=?, updated_at=? WHERE id=?`, tok, time.Now().UTC(), id)
	return tok, err
}

func (s *Store) UpdateNodeAgentInfo(id int64, agentVer, mihomoVer string) error {
	now := time.Now().UTC()
	_, err := s.db.Exec(
		`UPDATE nodes SET agent_version=?, mihomo_version=?, last_seen_at=?, updated_at=? WHERE id=?`,
		agentVer, mihomoVer, now, now, id,
	)
	return err
}

func (s *Store) TouchNodeSeen(id int64, mihomoVer string) error {
	now := time.Now().UTC()
	if mihomoVer != "" {
		_, err := s.db.Exec(`UPDATE nodes SET last_seen_at=?, mihomo_version=? WHERE id=?`, now, mihomoVer, id)
		return err
	}
	_, err := s.db.Exec(`UPDATE nodes SET last_seen_at=? WHERE id=?`, now, id)
	return err
}

func (s *Store) UpdateNodeConfigStatus(id int64, hash, status, errMsg string) error {
	_, err := s.db.Exec(
		`UPDATE nodes SET config_hash=?, config_status=?, config_error=?, updated_at=? WHERE id=?`,
		hash, status, errMsg, time.Now().UTC(), id,
	)
	return err
}

func (s *Store) AddNodeTraffic(id, up, down int64) error {
	return s.AddNodeTrafficDetailed(id, up, down, up+down)
}

func (s *Store) AddNodeTrafficDetailed(id, up, down, usedDelta int64) error {
	if up <= 0 && down <= 0 && usedDelta <= 0 {
		return nil
	}
	_, err := s.db.Exec(
		`UPDATE nodes SET upload_used = upload_used + ?, download_used = download_used + ?, traffic_used = traffic_used + ?, updated_at = ? WHERE id = ?`,
		up, down, usedDelta, time.Now().UTC(), id,
	)
	return err
}

// --- Inbounds ---

func scanInbound(row interface{ Scan(...any) error }) (*model.Inbound, error) {
	var in model.Inbound
	var certID sql.NullInt64
	var enabled int
	var tagsJSON string
	var settingsJSON string
	err := row.Scan(
		&in.ID, &in.NodeID, &in.Name, &in.Tag, &tagsJSON, &in.Protocol,
		&in.Listen, &in.Port, &certID, &enabled,
		&in.TrafficUsed, &in.UploadUsed, &in.DownloadUsed,
		&settingsJSON, &in.CreatedAt, &in.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	if certID.Valid {
		v := certID.Int64
		in.CertID = &v
	}
	in.Enabled = enabled == 1
	_ = json.Unmarshal([]byte(tagsJSON), &in.Tags)
	in.Tags = model.NormalizeTags(in.Tags)
	_ = json.Unmarshal([]byte(settingsJSON), &in.Settings)
	return &in, nil
}

const inboundSelectCols = `id, node_id, name, tag, tags, protocol, listen, port, cert_id, enabled, traffic_used, upload_used, download_used, settings, created_at, updated_at`

func (s *Store) ListAllInbounds() ([]model.Inbound, error) {
	rows, err := s.db.Query(
		`SELECT ` + inboundSelectCols + ` FROM inbounds ORDER BY node_id ASC, sort_order ASC, id ASC`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.Inbound{}
	for rows.Next() {
		in, err := scanInbound(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *in)
	}
	return out, rows.Err()
}

func (s *Store) ListInboundsByNode(nodeID int64) ([]model.Inbound, error) {
	rows, err := s.db.Query(
		`SELECT `+inboundSelectCols+` FROM inbounds WHERE node_id = ? ORDER BY sort_order ASC, id ASC`, nodeID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.Inbound{}
	for rows.Next() {
		in, err := scanInbound(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *in)
	}
	return out, rows.Err()
}

func (s *Store) ReorderInbounds(nodeID int64, ids []int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for i, id := range ids {
		if _, err := tx.Exec(`UPDATE inbounds SET sort_order = ? WHERE id = ? AND node_id = ?`, i+1, id, nodeID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) GetInbound(id int64) (*model.Inbound, error) {
	return scanInbound(s.db.QueryRow(
		`SELECT `+inboundSelectCols+` FROM inbounds WHERE id = ?`, id,
	))
}

func (s *Store) CreateInbound(in *model.Inbound) error {
	now := time.Now().UTC()
	if in.Listen == "" {
		in.Listen = "0.0.0.0"
	}
	in.Tags = model.NormalizeTags(in.Tags)
	tagsJSON, _ := json.Marshal(in.Tags)
	b, err := json.Marshal(in.Settings)
	if err != nil {
		return err
	}
	res, err := s.db.Exec(
		`INSERT INTO inbounds(node_id, name, tag, tags, protocol, listen, port, cert_id, enabled, settings, created_at, updated_at)
		 VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		in.NodeID, in.Name, in.Tag, string(tagsJSON), in.Protocol, in.Listen, in.Port,
		in.CertID, boolToInt(in.Enabled), string(b), now, now,
	)
	if err != nil {
		return err
	}
	in.ID, _ = res.LastInsertId()
	in.CreatedAt = now
	in.UpdatedAt = now
	return nil
}

func (s *Store) UpdateInbound(in *model.Inbound) error {
	if in.Listen == "" {
		in.Listen = "0.0.0.0"
	}
	in.Tags = model.NormalizeTags(in.Tags)
	tagsJSON, _ := json.Marshal(in.Tags)
	b, err := json.Marshal(in.Settings)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(
		`UPDATE inbounds SET name=?, tag=?, tags=?, protocol=?, listen=?, port=?, cert_id=?, enabled=?, settings=?, updated_at=? WHERE id=?`,
		in.Name, in.Tag, string(tagsJSON), in.Protocol, in.Listen, in.Port, in.CertID,
		boolToInt(in.Enabled), string(b), time.Now().UTC(), in.ID,
	)
	return err
}

func (s *Store) DeleteInbound(id int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.Exec(`DELETE FROM inbounds WHERE id = ?`, id); err != nil {
		return err
	}

	// Prune stale inbound references from users.access_policy JSON.
	removedInbounds := map[int64]bool{id: true}
	type policyUpdate struct {
		userID int64
		raw    string
	}
	var updates []policyUpdate
	if uRows, qErr := tx.Query(`SELECT id, access_policy FROM users`); qErr == nil {
		defer uRows.Close()
		for uRows.Next() {
			var uid int64
			var raw string
			if uRows.Scan(&uid, &raw) != nil || raw == "" || raw == "{}" {
				continue
			}
			var pol model.AccessPolicy
			if json.Unmarshal([]byte(raw), &pol) != nil {
				continue
			}
			if pol.PruneRemovedRefs(0, removedInbounds) {
				if encoded, mErr := json.Marshal(pol); mErr == nil {
					updates = append(updates, policyUpdate{userID: uid, raw: string(encoded)})
				}
			}
		}
		if uErr := uRows.Err(); uErr != nil {
			_ = uRows.Close()
			return uErr
		}
		_ = uRows.Close()
	}
	now := time.Now().UTC()
	for _, up := range updates {
		if _, err := tx.Exec(`UPDATE users SET access_policy = ?, updated_at = ? WHERE id = ?`, up.raw, now, up.userID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) AddInboundTraffic(id, up, down int64) error {
	if id <= 0 || (up <= 0 && down <= 0) {
		return nil
	}
	_, err := s.db.Exec(
		`UPDATE inbounds SET upload_used = upload_used + ?, download_used = download_used + ?, traffic_used = traffic_used + ?, updated_at = ? WHERE id = ?`,
		up, down, up+down, time.Now().UTC(), id,
	)
	return err
}

func (s *Store) ListNodeIDsByCert(certID int64) ([]int64, error) {
	rows, err := s.db.Query(`SELECT DISTINCT node_id FROM inbounds WHERE cert_id = ?`, certID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}
