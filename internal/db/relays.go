package db

import (
	"database/sql"
	"encoding/json"
	"strings"
	"time"

	"github.com/mihob/mihob/internal/model"
)

// --- Relay Providers ---

const relayProviderSelectCols = `id, name, enabled, source_type, sub_url, user_agent, update_interval, raw_yaml, proxies_json, proxy_count, traffic_upload, traffic_download, traffic_total, expire_at, last_sync_at, last_error, remark, sort_order, created_at, updated_at`

func summarizeProviderProxies(proxiesJSON string) []model.RelayProxySummary {
	if strings.TrimSpace(proxiesJSON) == "" {
		return []model.RelayProxySummary{}
	}
	var raw []map[string]any
	if err := json.Unmarshal([]byte(proxiesJSON), &raw); err != nil {
		return []model.RelayProxySummary{}
	}
	out := make([]model.RelayProxySummary, 0, len(raw))
	for _, m := range raw {
		name, _ := m["name"].(string)
		tp, _ := m["type"].(string)
		if strings.TrimSpace(name) == "" || strings.TrimSpace(tp) == "" {
			continue
		}
		server, _ := m["server"].(string)
		var port int
		switch pv := m["port"].(type) {
		case float64:
			port = int(pv)
		case int:
			port = pv
		}
		udp, _ := m["udp"].(bool)
		out = append(out, model.RelayProxySummary{
			Name:   name,
			Type:   tp,
			Server: server,
			Port:   port,
			UDP:    udp,
		})
	}
	return out
}

func scanRelayProvider(row interface{ Scan(...any) error }, parseSummaries bool) (*model.RelayProvider, error) {
	var p model.RelayProvider
	var enabled int
	var expireAt, lastSyncAt sql.NullTime
	err := row.Scan(
		&p.ID, &p.Name, &enabled, &p.SourceType, &p.SubURL, &p.UserAgent, &p.UpdateInterval,
		&p.RawYAML, &p.ProxiesJSON, &p.ProxyCount, &p.TrafficUpload, &p.TrafficDownload, &p.TrafficTotal,
		&expireAt, &lastSyncAt, &p.LastError, &p.Remark, &p.SortOrder, &p.CreatedAt, &p.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	p.Enabled = enabled == 1
	p.SourceType = model.NormalizeRelayProviderSource(p.SourceType)
	if expireAt.Valid {
		t := expireAt.Time
		p.ExpireAt = &t
	}
	if lastSyncAt.Valid {
		t := lastSyncAt.Time
		p.LastSyncAt = &t
	}
	if parseSummaries {
		p.Proxies = summarizeProviderProxies(p.ProxiesJSON)
	} else {
		p.Proxies = []model.RelayProxySummary{}
	}
	return &p, nil
}

func normalizeRelayProviderFields(p *model.RelayProvider) {
	p.Name = strings.TrimSpace(p.Name)
	p.SourceType = model.NormalizeRelayProviderSource(p.SourceType)
	p.SubURL = strings.TrimSpace(p.SubURL)
	p.UserAgent = strings.TrimSpace(p.UserAgent)
	if p.UpdateInterval < 0 {
		p.UpdateInterval = 0
	}
	if strings.TrimSpace(p.ProxiesJSON) == "" {
		p.ProxiesJSON = "[]"
	}
	p.Remark = strings.TrimSpace(p.Remark)
}

func (s *Store) ListRelayProviders() ([]model.RelayProvider, error) {
	rows, err := s.db.Query(`SELECT ` + relayProviderSelectCols + ` FROM relay_providers ORDER BY sort_order ASC, id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.RelayProvider{}
	for rows.Next() {
		p, err := scanRelayProvider(rows, true)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	return out, rows.Err()
}

// ListRelayProvidersRaw loads relay providers for config generation without unmarshaling
// UI proxy summary arrays on every scan.
func (s *Store) ListRelayProvidersRaw() ([]model.RelayProvider, error) {
	rows, err := s.rdb().Query(`SELECT ` + relayProviderSelectCols + ` FROM relay_providers ORDER BY sort_order ASC, id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.RelayProvider{}
	for rows.Next() {
		p, err := scanRelayProvider(rows, false)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	return out, rows.Err()
}

func (s *Store) GetRelayProvider(id int64) (*model.RelayProvider, error) {
	return scanRelayProvider(s.db.QueryRow(`SELECT `+relayProviderSelectCols+` FROM relay_providers WHERE id = ?`, id), true)
}

func (s *Store) CreateRelayProvider(p *model.RelayProvider) error {
	now := time.Now().UTC()
	normalizeRelayProviderFields(p)

	var maxSort int
	_ = s.db.QueryRow(`SELECT COALESCE(MAX(sort_order), 0) FROM relay_providers`).Scan(&maxSort)
	p.SortOrder = maxSort + 1

	res, err := s.db.Exec(
		`INSERT INTO relay_providers(name, enabled, source_type, sub_url, user_agent, update_interval, raw_yaml, proxies_json, proxy_count, traffic_upload, traffic_download, traffic_total, expire_at, last_sync_at, last_error, remark, sort_order, created_at, updated_at)
		 VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		p.Name, boolToInt(p.Enabled), p.SourceType, p.SubURL, p.UserAgent, p.UpdateInterval,
		p.RawYAML, p.ProxiesJSON, p.ProxyCount, p.TrafficUpload, p.TrafficDownload, p.TrafficTotal,
		p.ExpireAt, p.LastSyncAt, p.LastError, p.Remark, p.SortOrder, now, now,
	)
	if err != nil {
		return err
	}
	p.ID, _ = res.LastInsertId()
	p.CreatedAt = now
	p.UpdatedAt = now
	p.Proxies = summarizeProviderProxies(p.ProxiesJSON)
	return nil
}

func (s *Store) UpdateRelayProvider(p *model.RelayProvider) error {
	now := time.Now().UTC()
	normalizeRelayProviderFields(p)

	_, err := s.db.Exec(
		`UPDATE relay_providers SET name=?, enabled=?, source_type=?, sub_url=?, user_agent=?, update_interval=?, raw_yaml=?, proxies_json=?, proxy_count=?, traffic_upload=?, traffic_download=?, traffic_total=?, expire_at=?, last_sync_at=?, last_error=?, remark=?, updated_at=? WHERE id=?`,
		p.Name, boolToInt(p.Enabled), p.SourceType, p.SubURL, p.UserAgent, p.UpdateInterval,
		p.RawYAML, p.ProxiesJSON, p.ProxyCount, p.TrafficUpload, p.TrafficDownload, p.TrafficTotal,
		p.ExpireAt, p.LastSyncAt, p.LastError, p.Remark, now, p.ID,
	)
	if err == nil {
		p.UpdatedAt = now
		p.Proxies = summarizeProviderProxies(p.ProxiesJSON)
	}
	return err
}

func (s *Store) SetRelayProviderEnabled(id int64, enabled bool) error {
	_, err := s.db.Exec(`UPDATE relay_providers SET enabled=?, updated_at=? WHERE id=?`, boolToInt(enabled), time.Now().UTC(), id)
	return err
}

func (s *Store) UpdateRelayProviderSync(p *model.RelayProvider) error {
	now := time.Now().UTC()
	normalizeRelayProviderFields(p)
	_, err := s.db.Exec(
		`UPDATE relay_providers SET proxies_json=?, proxy_count=?, traffic_upload=?, traffic_download=?, traffic_total=?, expire_at=?, last_sync_at=?, last_error=?, updated_at=? WHERE id=?`,
		p.ProxiesJSON, p.ProxyCount, p.TrafficUpload, p.TrafficDownload, p.TrafficTotal,
		p.ExpireAt, p.LastSyncAt, p.LastError, now, p.ID,
	)
	if err == nil {
		p.UpdatedAt = now
		p.Proxies = summarizeProviderProxies(p.ProxiesJSON)
	}
	return err
}

func (s *Store) DeleteRelayProvider(id int64) error {
	_, err := s.db.Exec(`DELETE FROM relay_providers WHERE id = ?`, id)
	return err
}

func (s *Store) ReorderRelayProviders(ids []int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for i, id := range ids {
		if _, err := tx.Exec(`UPDATE relay_providers SET sort_order = ? WHERE id = ?`, i+1, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// --- Relay Pools ---

const relayPoolSelectCols = `id, name, enabled, default_host, traffic_limit, traffic_used, upload_used, download_used, traffic_billing_mode, traffic_multiplier, reset_day, last_reset_at, expire_at, billing_cycle, auto_renew, remark, sort_order, created_at, updated_at`

func scanRelayPool(row interface{ Scan(...any) error }) (*model.RelayPool, error) {
	var p model.RelayPool
	var enabled, autoRenew int
	var lastReset, expireAt sql.NullTime
	err := row.Scan(
		&p.ID, &p.Name, &enabled, &p.DefaultHost,
		&p.TrafficLimit, &p.TrafficUsed, &p.UploadUsed, &p.DownloadUsed,
		&p.TrafficBillingMode, &p.TrafficMultiplier, &p.ResetDay, &lastReset, &expireAt, &p.BillingCycle, &autoRenew,
		&p.Remark, &p.SortOrder, &p.CreatedAt, &p.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	p.Enabled = enabled == 1
	p.AutoRenew = autoRenew == 1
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
		`INSERT INTO relay_pools(name, enabled, default_host, traffic_limit, traffic_billing_mode, traffic_multiplier, reset_day, expire_at, billing_cycle, auto_renew, remark, sort_order, created_at, updated_at)
		 VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		p.Name, boolToInt(p.Enabled), p.DefaultHost,
		p.TrafficLimit, p.TrafficBillingMode, p.TrafficMultiplier, p.ResetDay, p.ExpireAt, p.BillingCycle, boolToInt(p.AutoRenew),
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
		`UPDATE relay_pools SET name=?, enabled=?, default_host=?, traffic_limit=?, traffic_billing_mode=?, traffic_multiplier=?, reset_day=?, expire_at=?, billing_cycle=?, auto_renew=?, remark=?, updated_at=? WHERE id=?`,
		p.Name, boolToInt(p.Enabled), p.DefaultHost,
		p.TrafficLimit, p.TrafficBillingMode, p.TrafficMultiplier, p.ResetDay, p.ExpireAt, p.BillingCycle, boolToInt(p.AutoRenew),
		p.Remark, now, p.ID,
	)
	if err == nil {
		p.UpdatedAt = now
	}
	return err
}

func (s *Store) UpdateRelayPoolExpireAt(id int64, expireAt time.Time) error {
	_, err := s.db.Exec(
		`UPDATE relay_pools SET expire_at=?, updated_at=? WHERE id=?`,
		expireAt.UTC(), time.Now().UTC(), id,
	)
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
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	var oldUp, oldDown int64
	_ = tx.QueryRow(`SELECT upload_used, download_used FROM relay_pools WHERE id = ?`, id).Scan(&oldUp, &oldDown)

	var newUp, newDown int64
	if oldSum := oldUp + oldDown; oldSum > 0 && trafficUsed > 0 {
		newUp = int64(float64(trafficUsed) * (float64(oldUp) / float64(oldSum)))
		newDown = trafficUsed - newUp
	} else {
		newUp = trafficUsed / 2
		newDown = trafficUsed - newUp
	}

	if _, err := tx.Exec(
		`UPDATE relay_pools SET traffic_used=?, upload_used=?, download_used=?, updated_at=? WHERE id=?`,
		trafficUsed, newUp, newDown, time.Now().UTC(), id,
	); err != nil {
		return err
	}
	return tx.Commit()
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

const relayRouteSelectCols = `id, name, tags, enabled, mode, pool_id, provider_id, entry_node_id, entry_host, entry_listen, entry_port, share_host, network, target_inbound_id, target_addr, exit_node_id, exit_inbound_id, chain_proxies, chain_filter, chain_strategy, chain_test_url, chain_interval, chain_tolerance, chain_expose_group, traffic_used, upload_used, download_used, sort_order, created_at, updated_at`

func encodeChainProxies(items []string) string {
	if len(items) == 0 {
		return "[]"
	}
	b, err := json.Marshal(items)
	if err != nil {
		return "[]"
	}
	return string(b)
}

func decodeChainProxies(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return []string{}
	}
	var out []string
	if err := json.Unmarshal([]byte(raw), &out); err != nil || out == nil {
		return []string{}
	}
	return out
}

func scanRelayRoute(row interface{ Scan(...any) error }) (*model.RelayRoute, error) {
	var r model.RelayRoute
	var enabled, exposeGroup int
	var tagsRaw, chainProxiesRaw string
	var poolID, providerID, entryNodeID, targetInboundID, exitNodeID, exitInboundID sql.NullInt64
	err := row.Scan(
		&r.ID, &r.Name, &tagsRaw, &enabled, &r.Mode, &poolID, &providerID, &entryNodeID, &r.EntryHost, &r.EntryListen, &r.EntryPort,
		&r.ShareHost, &r.Network, &targetInboundID, &r.TargetAddr,
		&exitNodeID, &exitInboundID, &chainProxiesRaw, &r.ChainFilter, &r.ChainStrategy,
		&r.ChainTestURL, &r.ChainInterval, &r.ChainTolerance, &exposeGroup,
		&r.TrafficUsed, &r.UploadUsed, &r.DownloadUsed, &r.SortOrder, &r.CreatedAt, &r.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	r.Tags = model.NormalizeTags(decodeChainProxies(tagsRaw))
	r.Enabled = enabled == 1
	r.ChainExposeGroup = exposeGroup == 1
	r.Mode = model.NormalizeRelayRouteMode(r.Mode)
	r.Network = model.NormalizeRelayNetwork(r.Network)
	r.ChainProxies = decodeChainProxies(chainProxiesRaw)
	if poolID.Valid {
		v := poolID.Int64
		r.PoolID = &v
	}
	if providerID.Valid {
		v := providerID.Int64
		r.ProviderID = &v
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
	r.Tags = model.NormalizeTags(r.Tags)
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
	r.ChainFilter = strings.TrimSpace(r.ChainFilter)
	r.ChainTestURL = strings.TrimSpace(r.ChainTestURL)
	if r.IsChain() {
		r.ChainStrategy = model.NormalizeChainStrategy(r.ChainStrategy)
		if r.EntryPort < 0 {
			r.EntryPort = 0
		}
	} else {
		r.ChainStrategy = strings.TrimSpace(r.ChainStrategy)
	}
	if r.ChainProxies == nil {
		r.ChainProxies = []string{}
	}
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
		`INSERT INTO relay_routes(name, tags, enabled, mode, pool_id, provider_id, entry_node_id, entry_host, entry_listen, entry_port, share_host, network, target_inbound_id, target_addr, exit_node_id, exit_inbound_id, chain_proxies, chain_filter, chain_strategy, chain_test_url, chain_interval, chain_tolerance, chain_expose_group, sort_order, created_at, updated_at)
		 VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		r.Name, encodeChainProxies(r.Tags), boolToInt(r.Enabled), r.Mode, r.PoolID, r.ProviderID, r.EntryNodeID, r.EntryHost, r.EntryListen, r.EntryPort,
		r.ShareHost, r.Network, r.TargetInboundID, r.TargetAddr, r.ExitNodeID, r.ExitInboundID,
		encodeChainProxies(r.ChainProxies), r.ChainFilter, r.ChainStrategy, r.ChainTestURL, r.ChainInterval, r.ChainTolerance, boolToInt(r.ChainExposeGroup),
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
		`UPDATE relay_routes SET name=?, tags=?, enabled=?, mode=?, pool_id=?, provider_id=?, entry_node_id=?, entry_host=?, entry_listen=?, entry_port=?, share_host=?, network=?, target_inbound_id=?, target_addr=?, exit_node_id=?, exit_inbound_id=?, chain_proxies=?, chain_filter=?, chain_strategy=?, chain_test_url=?, chain_interval=?, chain_tolerance=?, chain_expose_group=?, updated_at=? WHERE id=?`,
		r.Name, encodeChainProxies(r.Tags), boolToInt(r.Enabled), r.Mode, r.PoolID, r.ProviderID, r.EntryNodeID, r.EntryHost, r.EntryListen, r.EntryPort,
		r.ShareHost, r.Network, r.TargetInboundID, r.TargetAddr, r.ExitNodeID, r.ExitInboundID,
		encodeChainProxies(r.ChainProxies), r.ChainFilter, r.ChainStrategy, r.ChainTestURL, r.ChainInterval, r.ChainTolerance, boolToInt(r.ChainExposeGroup),
		now, r.ID,
	)
	if err == nil {
		r.UpdatedAt = now
	}
	return err
}

func (s *Store) AddRelayRouteTraffic(id, up, down int64) error {
	if id <= 0 || (up <= 0 && down <= 0) {
		return nil
	}
	up = max(up, 0)
	down = max(down, 0)
	_, err := s.db.Exec(
		`UPDATE relay_routes SET upload_used = upload_used + ?, download_used = download_used + ?, traffic_used = traffic_used + ?, updated_at = ? WHERE id = ?`,
		up, down, up+down, time.Now().UTC(), id,
	)
	return err
}

func (s *Store) ResetRelayRouteTraffic(id int64) error {
	_, err := s.db.Exec(
		`UPDATE relay_routes SET traffic_used = 0, upload_used = 0, download_used = 0, updated_at = ? WHERE id = ?`,
		time.Now().UTC(), id,
	)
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
