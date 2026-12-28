package db

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"

	"github.com/mihob/mihob/internal/crypto"
	"github.com/mihob/mihob/internal/model"
)

type Store struct {
	db            *sql.DB
	readDB        *sql.DB
	path          string
	secretKeyMu   sync.RWMutex
	secretKey     []byte
	settingsMu    sync.RWMutex
	settingsCache *model.SystemSettings
}

func (s *Store) SetSecretKey(key []byte) {
	s.secretKeyMu.Lock()
	if len(key) == 32 {
		cp := make([]byte, 32)
		copy(cp, key)
		s.secretKey = cp
	} else {
		s.secretKey = nil
	}
	s.secretKeyMu.Unlock()
	s.invalidateSettingsCache()
}

func (s *Store) getSecretKey() []byte {
	s.secretKeyMu.RLock()
	defer s.secretKeyMu.RUnlock()
	return s.secretKey
}

func (s *Store) encryptField(plaintext string) (string, error) {
	return crypto.EncryptSecretIfNeeded(s.getSecretKey(), plaintext)
}

func (s *Store) decryptField(value string) string {
	plain, err := crypto.DecryptSecretOrPlaintext(s.getSecretKey(), value)
	if err != nil {
		return value
	}
	return plain
}

func (s *Store) reorderTable(table string, ids []int64) error {
	var query string
	switch table {
	case "nodes":
		query = `UPDATE nodes SET sort_order = ? WHERE id = ?`
	case "users":
		query = `UPDATE users SET sort_order = ? WHERE id = ?`
	case "certificates":
		query = `UPDATE certificates SET sort_order = ? WHERE id = ?`
	case "relay_providers":
		query = `UPDATE relay_providers SET sort_order = ? WHERE id = ?`
	case "relay_pools":
		query = `UPDATE relay_pools SET sort_order = ? WHERE id = ?`
	case "relay_routes":
		query = `UPDATE relay_routes SET sort_order = ? WHERE id = ?`
	default:
		return fmt.Errorf("unsupported reorder table: %s", table)
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	stmt, err := tx.Prepare(query)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for i, id := range ids {
		if _, err := stmt.Exec(i+1, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) rdb() *sql.DB {
	if s.readDB != nil {
		return s.readDB
	}
	return s.db
}

func (s *Store) invalidateSettingsCache() {
	s.settingsMu.Lock()
	s.settingsCache = nil
	s.settingsMu.Unlock()
}

func Open(dbPath string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		return nil, fmt.Errorf("create db dir: %w", err)
	}
	dsn := fmt.Sprintf("file:%s?_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(ON)", dbPath)
	sqlDB, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	sqlDB.SetMaxOpenConns(1)
	if err := sqlDB.Ping(); err != nil {
		_ = sqlDB.Close()
		return nil, err
	}

	s := &Store{db: sqlDB, readDB: sqlDB, path: dbPath}
	if err := s.migrate(); err != nil {
		_ = sqlDB.Close()
		return nil, err
	}

	// Open a separate read-only connection pool for file-backed WAL databases so heavy
	// read queries run concurrently without blocking writes.
	if dbPath != ":memory:" && !strings.HasPrefix(dbPath, "file::memory:") {
		readDSN := fmt.Sprintf("file:%s?_pragma=query_only(ON)&_pragma=busy_timeout(5000)", dbPath)
		if rDB, rErr := sql.Open("sqlite", readDSN); rErr == nil {
			rDB.SetMaxOpenConns(4)
			rDB.SetMaxIdleConns(4)
			if rDB.Ping() == nil {
				s.readDB = rDB
			} else {
				_ = rDB.Close()
			}
		}
	}
	return s, nil
}

func (s *Store) Ping() error {
	return s.db.Ping()
}

func (s *Store) Close() error {
	var err error
	if s.readDB != nil && s.readDB != s.db {
		err = s.readDB.Close()
	}
	if cErr := s.db.Close(); cErr != nil && err == nil {
		err = cErr
	}
	return err
}

// BackupTo writes a consistent single-file SQLite snapshot (WAL-safe) to dstPath.
func (s *Store) BackupTo(dstPath string) error {
	if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
		return err
	}
	_ = os.Remove(dstPath)
	_, err := s.db.Exec(`VACUUM INTO ?`, dstPath)
	return err
}

func (s *Store) migrate() error {
	schema := `
CREATE TABLE IF NOT EXISTS admins (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	username TEXT NOT NULL UNIQUE,
	password_hash TEXT NOT NULL,
	created_at DATETIME NOT NULL,
	updated_at DATETIME NOT NULL
);

CREATE TABLE IF NOT EXISTS settings (
	key TEXT PRIMARY KEY,
	value TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS certificates (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT NOT NULL,
	domain TEXT NOT NULL,
	sans TEXT NOT NULL DEFAULT '[]',
	source TEXT NOT NULL DEFAULT 'manual',
	acme_provider TEXT NOT NULL DEFAULT '',
	acme_email TEXT NOT NULL DEFAULT '',
	acme_credentials TEXT NOT NULL DEFAULT '{}',
	cert_pem TEXT NOT NULL DEFAULT '',
	key_pem TEXT NOT NULL DEFAULT '',
	issuer TEXT NOT NULL DEFAULT '',
	not_before DATETIME,
	not_after DATETIME,
	auto_renew INTEGER NOT NULL DEFAULT 0,
	last_error TEXT NOT NULL DEFAULT '',
	created_at DATETIME NOT NULL,
	updated_at DATETIME NOT NULL
);

CREATE TABLE IF NOT EXISTS nodes (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT NOT NULL,
	host TEXT NOT NULL,
	region TEXT NOT NULL DEFAULT '',
	tags TEXT NOT NULL DEFAULT '[]',
	token TEXT NOT NULL UNIQUE,
	enabled INTEGER NOT NULL DEFAULT 1,
	traffic_limit INTEGER NOT NULL DEFAULT 0,
	traffic_used INTEGER NOT NULL DEFAULT 0,
	upload_used INTEGER NOT NULL DEFAULT 0,
	download_used INTEGER NOT NULL DEFAULT 0,
	traffic_source TEXT NOT NULL DEFAULT 'mihomo',
	traffic_billing_mode TEXT NOT NULL DEFAULT 'bidirectional',
	traffic_interface TEXT NOT NULL DEFAULT '',
	traffic_multiplier REAL NOT NULL DEFAULT 1.0,
	reset_day INTEGER NOT NULL DEFAULT 1,
	last_reset_at DATETIME,
	expire_at DATETIME,
	billing_cycle TEXT NOT NULL DEFAULT '',
	auto_renew INTEGER NOT NULL DEFAULT 0,
	remark TEXT NOT NULL DEFAULT '',
	server_template_id INTEGER,
	server_log_level TEXT NOT NULL DEFAULT '',
	server_ipv6 INTEGER,
	outbound_config TEXT NOT NULL DEFAULT '{}',
	extra_server_yaml TEXT NOT NULL DEFAULT '',
	mihomo_version TEXT NOT NULL DEFAULT '',
	agent_version TEXT NOT NULL DEFAULT '',
	config_hash TEXT NOT NULL DEFAULT '',
	config_status TEXT NOT NULL DEFAULT 'pending',
	config_error TEXT NOT NULL DEFAULT '',
	last_seen_at DATETIME,
	sort_order INTEGER NOT NULL DEFAULT 0,
	created_at DATETIME NOT NULL,
	updated_at DATETIME NOT NULL
);

CREATE TABLE IF NOT EXISTS inbounds (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	node_id INTEGER NOT NULL,
	name TEXT NOT NULL,
	tag TEXT NOT NULL DEFAULT '',
	tags TEXT NOT NULL DEFAULT '[]',
	protocol TEXT NOT NULL,
	listen TEXT NOT NULL DEFAULT '0.0.0.0',
	port INTEGER NOT NULL,
	cert_id INTEGER,
	enabled INTEGER NOT NULL DEFAULT 1,
	traffic_used INTEGER NOT NULL DEFAULT 0,
	upload_used INTEGER NOT NULL DEFAULT 0,
	download_used INTEGER NOT NULL DEFAULT 0,
	settings TEXT NOT NULL DEFAULT '{}',
	sort_order INTEGER NOT NULL DEFAULT 0,
	created_at DATETIME NOT NULL,
	updated_at DATETIME NOT NULL,
	FOREIGN KEY(node_id) REFERENCES nodes(id) ON DELETE CASCADE,
	FOREIGN KEY(cert_id) REFERENCES certificates(id) ON DELETE SET NULL
);

CREATE TABLE IF NOT EXISTS templates (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	kind TEXT NOT NULL DEFAULT 'client',
	name TEXT NOT NULL,
	description TEXT NOT NULL DEFAULT '',
	content TEXT NOT NULL,
	is_default INTEGER NOT NULL DEFAULT 0,
	created_at DATETIME NOT NULL,
	updated_at DATETIME NOT NULL
);

CREATE TABLE IF NOT EXISTS users (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	username TEXT NOT NULL UNIQUE,
	email TEXT NOT NULL DEFAULT '',
	uuid TEXT NOT NULL UNIQUE,
	password TEXT NOT NULL,
	ss_key_16 TEXT NOT NULL,
	ss_key_32 TEXT NOT NULL,
	sudoku_v2_key TEXT NOT NULL DEFAULT '',
	sub_token TEXT NOT NULL UNIQUE,
	enabled INTEGER NOT NULL DEFAULT 1,
	access_policy TEXT NOT NULL DEFAULT '{}',
	traffic_limit INTEGER NOT NULL DEFAULT 0,
	traffic_used INTEGER NOT NULL DEFAULT 0,
	upload_used INTEGER NOT NULL DEFAULT 0,
	download_used INTEGER NOT NULL DEFAULT 0,
	traffic_reset_cycle TEXT NOT NULL DEFAULT '',
	traffic_reset_day INTEGER NOT NULL DEFAULT 1,
	last_reset_at DATETIME,
	expire_at DATETIME,
	template_id INTEGER,
	remark TEXT NOT NULL DEFAULT '',
	sort_order INTEGER NOT NULL DEFAULT 0,
	created_at DATETIME NOT NULL,
	updated_at DATETIME NOT NULL,
	FOREIGN KEY(template_id) REFERENCES templates(id) ON DELETE SET NULL
);

CREATE TABLE IF NOT EXISTS traffic_hourly (
	bucket TEXT NOT NULL,
	node_id INTEGER NOT NULL DEFAULT 0,
	upload INTEGER NOT NULL DEFAULT 0,
	download INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY(bucket, node_id)
);

CREATE TABLE IF NOT EXISTS traffic_user_hourly (
	bucket TEXT NOT NULL,
	user_id INTEGER NOT NULL DEFAULT 0,
	upload INTEGER NOT NULL DEFAULT 0,
	download INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY(bucket, user_id)
);

CREATE TABLE IF NOT EXISTS traffic_user_node_hourly (
	bucket TEXT NOT NULL,
	user_id INTEGER NOT NULL DEFAULT 0,
	node_id INTEGER NOT NULL DEFAULT 0,
	upload INTEGER NOT NULL DEFAULT 0,
	download INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY(bucket, user_id, node_id)
);

CREATE TABLE IF NOT EXISTS traffic_protocol_hourly (
	bucket TEXT NOT NULL,
	protocol TEXT NOT NULL,
	upload INTEGER NOT NULL DEFAULT 0,
	download INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY(bucket, protocol)
);

CREATE TABLE IF NOT EXISTS traffic_domain_daily (
	bucket_day TEXT NOT NULL,
	node_id INTEGER NOT NULL DEFAULT 0,
	user_id INTEGER NOT NULL DEFAULT 0,
	domain TEXT NOT NULL,
	upload INTEGER NOT NULL DEFAULT 0,
	download INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY(bucket_day, node_id, user_id, domain)
);

CREATE TABLE IF NOT EXISTS notification_channels (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT NOT NULL,
	provider TEXT NOT NULL DEFAULT 'custom',
	url TEXT NOT NULL,
	enabled INTEGER NOT NULL DEFAULT 1,
	events TEXT NOT NULL DEFAULT '[]',
	remark TEXT NOT NULL DEFAULT '',
	created_at DATETIME NOT NULL,
	updated_at DATETIME NOT NULL
);

CREATE TABLE IF NOT EXISTS notification_schedules (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT NOT NULL,
	enabled INTEGER NOT NULL DEFAULT 1,
	frequency TEXT NOT NULL DEFAULT 'daily',
	time_of_day TEXT NOT NULL DEFAULT '09:00',
	weekday INTEGER NOT NULL DEFAULT 1,
	day_of_month INTEGER NOT NULL DEFAULT 1,
	timezone TEXT NOT NULL DEFAULT 'Asia/Shanghai',
	traffic_display_mode TEXT NOT NULL DEFAULT 'used',
	include_summary INTEGER NOT NULL DEFAULT 1,
	include_node_traffic INTEGER NOT NULL DEFAULT 1,
	node_limit INTEGER NOT NULL DEFAULT 0,
	include_expiring INTEGER NOT NULL DEFAULT 1,
	include_top_users INTEGER NOT NULL DEFAULT 0,
	channel_ids TEXT NOT NULL DEFAULT '[]',
	last_run_at DATETIME,
	created_at DATETIME NOT NULL,
	updated_at DATETIME NOT NULL
);

CREATE TABLE IF NOT EXISTS notification_logs (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	event_type TEXT NOT NULL,
	channel_id INTEGER,
	channel_name TEXT NOT NULL DEFAULT '',
	title TEXT NOT NULL DEFAULT '',
	message TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT 'success',
	error TEXT NOT NULL DEFAULT '',
	created_at DATETIME NOT NULL
);

CREATE TABLE IF NOT EXISTS rule_sets (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT NOT NULL UNIQUE,
	behavior TEXT NOT NULL DEFAULT 'domain',
	description TEXT NOT NULL DEFAULT '',
	rules_text TEXT NOT NULL DEFAULT '',
	rule_count INTEGER NOT NULL DEFAULT 0,
	mrs_size INTEGER NOT NULL DEFAULT 0,
	compiled_at DATETIME,
	last_error TEXT NOT NULL DEFAULT '',
	created_at DATETIME NOT NULL,
	updated_at DATETIME NOT NULL
);

CREATE TABLE IF NOT EXISTS deleted_nodes (
	id INTEGER PRIMARY KEY,
	name TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS relay_pools (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT NOT NULL,
	enabled INTEGER NOT NULL DEFAULT 1,
	default_host TEXT NOT NULL DEFAULT '',
	traffic_limit INTEGER NOT NULL DEFAULT 0,
	traffic_used INTEGER NOT NULL DEFAULT 0,
	upload_used INTEGER NOT NULL DEFAULT 0,
	download_used INTEGER NOT NULL DEFAULT 0,
	traffic_billing_mode TEXT NOT NULL DEFAULT 'bidirectional',
	traffic_multiplier REAL NOT NULL DEFAULT 0,
	reset_day INTEGER NOT NULL DEFAULT 1,
	last_reset_at DATETIME,
	expire_at DATETIME,
	billing_cycle TEXT NOT NULL DEFAULT '',
	auto_renew INTEGER NOT NULL DEFAULT 0,
	remark TEXT NOT NULL DEFAULT '',
	sort_order INTEGER NOT NULL DEFAULT 0,
	created_at DATETIME NOT NULL,
	updated_at DATETIME NOT NULL
);

CREATE TABLE IF NOT EXISTS relay_providers (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT NOT NULL,
	enabled INTEGER NOT NULL DEFAULT 1,
	source_type TEXT NOT NULL DEFAULT 'subscription',
	sub_url TEXT NOT NULL DEFAULT '',
	user_agent TEXT NOT NULL DEFAULT '',
	update_interval INTEGER NOT NULL DEFAULT 12,
	raw_yaml TEXT NOT NULL DEFAULT '',
	proxies_json TEXT NOT NULL DEFAULT '[]',
	proxy_count INTEGER NOT NULL DEFAULT 0,
	traffic_upload INTEGER NOT NULL DEFAULT 0,
	traffic_download INTEGER NOT NULL DEFAULT 0,
	traffic_total INTEGER NOT NULL DEFAULT 0,
	expire_at DATETIME,
	last_sync_at DATETIME,
	last_error TEXT NOT NULL DEFAULT '',
	remark TEXT NOT NULL DEFAULT '',
	sort_order INTEGER NOT NULL DEFAULT 0,
	created_at DATETIME NOT NULL,
	updated_at DATETIME NOT NULL
);

CREATE TABLE IF NOT EXISTS relay_routes (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT NOT NULL DEFAULT '',
	tags TEXT NOT NULL DEFAULT '[]',
	enabled INTEGER NOT NULL DEFAULT 1,
	mode TEXT NOT NULL DEFAULT 'node',
	pool_id INTEGER,
	provider_id INTEGER,
	entry_node_id INTEGER,
	entry_host TEXT NOT NULL DEFAULT '',
	entry_listen TEXT NOT NULL DEFAULT '0.0.0.0',
	entry_port INTEGER NOT NULL,
	share_host TEXT NOT NULL DEFAULT '',
	network TEXT NOT NULL DEFAULT 'tcp,udp',
	target_inbound_id INTEGER,
	target_addr TEXT NOT NULL DEFAULT '',
	exit_node_id INTEGER,
	exit_inbound_id INTEGER,
	chain_proxies TEXT NOT NULL DEFAULT '[]',
	chain_filter TEXT NOT NULL DEFAULT '',
	chain_strategy TEXT NOT NULL DEFAULT '',
	chain_test_url TEXT NOT NULL DEFAULT '',
	chain_interval INTEGER NOT NULL DEFAULT 0,
	chain_tolerance INTEGER NOT NULL DEFAULT 0,
	chain_expose_group INTEGER NOT NULL DEFAULT 0,
	traffic_used INTEGER NOT NULL DEFAULT 0,
	upload_used INTEGER NOT NULL DEFAULT 0,
	download_used INTEGER NOT NULL DEFAULT 0,
	sort_order INTEGER NOT NULL DEFAULT 0,
	created_at DATETIME NOT NULL,
	updated_at DATETIME NOT NULL,
	FOREIGN KEY(pool_id) REFERENCES relay_pools(id) ON DELETE SET NULL,
	FOREIGN KEY(provider_id) REFERENCES relay_providers(id) ON DELETE SET NULL,
	FOREIGN KEY(entry_node_id) REFERENCES nodes(id) ON DELETE CASCADE,
	FOREIGN KEY(target_inbound_id) REFERENCES inbounds(id) ON DELETE CASCADE,
	FOREIGN KEY(exit_node_id) REFERENCES nodes(id) ON DELETE CASCADE,
	FOREIGN KEY(exit_inbound_id) REFERENCES inbounds(id) ON DELETE SET NULL
);

CREATE INDEX IF NOT EXISTS idx_inbounds_node ON inbounds(node_id);
CREATE INDEX IF NOT EXISTS idx_inbounds_cert ON inbounds(cert_id);
CREATE INDEX IF NOT EXISTS idx_nodes_server_template ON nodes(server_template_id);
CREATE INDEX IF NOT EXISTS idx_relay_routes_pool ON relay_routes(pool_id);
CREATE INDEX IF NOT EXISTS idx_relay_routes_entry_node ON relay_routes(entry_node_id);
CREATE INDEX IF NOT EXISTS idx_relay_routes_target_inbound ON relay_routes(target_inbound_id);
CREATE INDEX IF NOT EXISTS idx_relay_routes_exit_node ON relay_routes(exit_node_id);
CREATE INDEX IF NOT EXISTS idx_relay_routes_exit_inbound ON relay_routes(exit_inbound_id);
CREATE UNIQUE INDEX IF NOT EXISTS idx_relay_routes_node_entry_port ON relay_routes(entry_node_id, entry_port) WHERE mode = 'node' AND entry_node_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_traffic_hourly_node ON traffic_hourly(node_id, bucket);
CREATE INDEX IF NOT EXISTS idx_traffic_user_hourly_user ON traffic_user_hourly(user_id, bucket);
CREATE INDEX IF NOT EXISTS idx_traffic_user_node_hourly_user ON traffic_user_node_hourly(user_id, bucket);
CREATE INDEX IF NOT EXISTS idx_traffic_user_node_hourly_node ON traffic_user_node_hourly(node_id, bucket);
CREATE INDEX IF NOT EXISTS idx_traffic_domain_daily_node ON traffic_domain_daily(node_id, bucket_day);
CREATE INDEX IF NOT EXISTS idx_traffic_domain_daily_user ON traffic_domain_daily(user_id, bucket_day);
CREATE INDEX IF NOT EXISTS idx_users_template ON users(template_id);
DROP INDEX IF EXISTS idx_notification_logs_created;

DROP INDEX IF EXISTS idx_traffic_hourly_bucket;
DROP INDEX IF EXISTS idx_traffic_user_hourly_bucket;
DROP INDEX IF EXISTS idx_traffic_user_node_hourly_bucket;
DROP INDEX IF EXISTS idx_traffic_protocol_hourly_bucket;
DROP INDEX IF EXISTS idx_traffic_domain_daily_day;
`
	if _, err := s.db.Exec(schema); err != nil {
		return fmt.Errorf("migrate schema: %w", err)
	}
	if err := s.ensureColumn("nodes", "expire_at", "DATETIME"); err != nil {
		return err
	}
	if err := s.ensureColumn("nodes", "billing_cycle", "TEXT NOT NULL DEFAULT ''"); err != nil {
		return err
	}
	if err := s.ensureColumn("nodes", "auto_renew", "INTEGER NOT NULL DEFAULT 0"); err != nil {
		return err
	}
	if err := s.ensureColumn("relay_pools", "auto_renew", "INTEGER NOT NULL DEFAULT 0"); err != nil {
		return err
	}
	if err := s.ensureColumn("nodes", "tags", "TEXT NOT NULL DEFAULT '[]'"); err != nil {
		return err
	}
	if err := s.ensureColumn("inbounds", "tags", "TEXT NOT NULL DEFAULT '[]'"); err != nil {
		return err
	}
	if err := s.ensureColumn("users", "access_policy", "TEXT NOT NULL DEFAULT '{}'"); err != nil {
		return err
	}
	if err := s.ensureColumn("nodes", "sort_order", "INTEGER NOT NULL DEFAULT 0"); err != nil {
		return err
	}
	if err := s.ensureColumn("inbounds", "sort_order", "INTEGER NOT NULL DEFAULT 0"); err != nil {
		return err
	}
	if err := s.ensureColumn("users", "sort_order", "INTEGER NOT NULL DEFAULT 0"); err != nil {
		return err
	}
	if err := s.ensureColumn("certificates", "sort_order", "INTEGER NOT NULL DEFAULT 0"); err != nil {
		return err
	}
	if err := s.ensureColumn("templates", "kind", "TEXT NOT NULL DEFAULT 'client'"); err != nil {
		return err
	}
	if err := s.ensureColumn("nodes", "server_template_id", "INTEGER"); err != nil {
		return err
	}
	if err := s.ensureColumn("nodes", "server_log_level", "TEXT NOT NULL DEFAULT ''"); err != nil {
		return err
	}
	if err := s.ensureColumn("nodes", "server_ipv6", "INTEGER"); err != nil {
		return err
	}
	if err := s.ensureColumn("nodes", "outbound_config", "TEXT NOT NULL DEFAULT '{}'"); err != nil {
		return err
	}
	if err := s.ensureColumn("nodes", "extra_server_yaml", "TEXT NOT NULL DEFAULT ''"); err != nil {
		return err
	}
	if err := s.ensureColumn("nodes", "traffic_source", "TEXT NOT NULL DEFAULT 'mihomo'"); err != nil {
		return err
	}
	if err := s.ensureColumn("nodes", "traffic_billing_mode", "TEXT NOT NULL DEFAULT 'bidirectional'"); err != nil {
		return err
	}
	if err := s.ensureColumn("nodes", "traffic_interface", "TEXT NOT NULL DEFAULT ''"); err != nil {
		return err
	}
	if err := s.ensureColumn("inbounds", "traffic_used", "INTEGER NOT NULL DEFAULT 0"); err != nil {
		return err
	}
	if err := s.ensureColumn("inbounds", "upload_used", "INTEGER NOT NULL DEFAULT 0"); err != nil {
		return err
	}
	if err := s.ensureColumn("inbounds", "download_used", "INTEGER NOT NULL DEFAULT 0"); err != nil {
		return err
	}
	if err := s.ensureColumn("relay_routes", "provider_id", "INTEGER"); err != nil {
		return err
	}
	if err := s.ensureColumn("relay_routes", "chain_proxies", "TEXT NOT NULL DEFAULT '[]'"); err != nil {
		return err
	}
	if err := s.ensureColumn("relay_routes", "chain_filter", "TEXT NOT NULL DEFAULT ''"); err != nil {
		return err
	}
	if err := s.ensureColumn("relay_routes", "chain_strategy", "TEXT NOT NULL DEFAULT ''"); err != nil {
		return err
	}
	if err := s.ensureColumn("relay_routes", "chain_test_url", "TEXT NOT NULL DEFAULT ''"); err != nil {
		return err
	}
	if err := s.ensureColumn("relay_routes", "chain_interval", "INTEGER NOT NULL DEFAULT 0"); err != nil {
		return err
	}
	if err := s.ensureColumn("relay_routes", "chain_tolerance", "INTEGER NOT NULL DEFAULT 0"); err != nil {
		return err
	}
	if err := s.ensureColumn("relay_routes", "chain_expose_group", "INTEGER NOT NULL DEFAULT 0"); err != nil {
		return err
	}
	if err := s.ensureColumn("relay_routes", "tags", "TEXT NOT NULL DEFAULT '[]'"); err != nil {
		return err
	}
	if err := s.ensureColumn("relay_routes", "traffic_used", "INTEGER NOT NULL DEFAULT 0"); err != nil {
		return err
	}
	if err := s.ensureColumn("relay_routes", "upload_used", "INTEGER NOT NULL DEFAULT 0"); err != nil {
		return err
	}
	if err := s.ensureColumn("relay_routes", "download_used", "INTEGER NOT NULL DEFAULT 0"); err != nil {
		return err
	}
	if err := s.ensureColumn("users", "traffic_reset_cycle", "TEXT NOT NULL DEFAULT ''"); err != nil {
		return err
	}
	if err := s.ensureColumn("users", "traffic_reset_day", "INTEGER NOT NULL DEFAULT 1"); err != nil {
		return err
	}
	if err := s.ensureColumn("users", "last_reset_at", "DATETIME"); err != nil {
		return err
	}
	if err := s.ensureColumn("users", "sudoku_v2_key", "TEXT NOT NULL DEFAULT ''"); err != nil {
		return err
	}
	if err := s.backfillSudokuV2Keys(); err != nil {
		return err
	}
	if _, err := s.db.Exec(`CREATE INDEX IF NOT EXISTS idx_relay_routes_provider ON relay_routes(provider_id)`); err != nil {
		return fmt.Errorf("create idx_relay_routes_provider: %w", err)
	}
	_, _ = s.db.Exec(`DROP TABLE IF EXISTS relays`)
	_, _ = s.db.Exec(`DROP TABLE IF EXISTS user_nodes`)
	return s.seedDefaults()
}

func (s *Store) backfillSudokuV2Keys() error {
	rows, err := s.db.Query(`SELECT id FROM users WHERE sudoku_v2_key = ''`)
	if err != nil {
		return err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if scanErr := rows.Scan(&id); scanErr != nil {
			return scanErr
		}
		ids = append(ids, id)
	}
	if rowsErr := rows.Err(); rowsErr != nil {
		return rowsErr
	}
	for _, id := range ids {
		priv, _, err := crypto.GenerateSudokuV2KeyPair()
		if err != nil {
			return err
		}
		if _, err := s.db.Exec(`UPDATE users SET sudoku_v2_key = ? WHERE id = ?`, priv, id); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) ensureColumn(table, column, definition string) error {
	rows, err := s.db.Query(fmt.Sprintf(`PRAGMA table_info(%s)`, table))
	if err != nil {
		return fmt.Errorf("pragma table_info(%s): %w", table, err)
	}
	defer rows.Close()
	for rows.Next() {
		var cid int
		var name, colType string
		var notNull int
		var dfltValue sql.NullString
		var pk int
		if err := rows.Scan(&cid, &name, &colType, &notNull, &dfltValue, &pk); err != nil {
			return err
		}
		if name == column {
			return nil
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if _, err := s.db.Exec(fmt.Sprintf(`ALTER TABLE %s ADD COLUMN %s %s`, table, column, definition)); err != nil {
		return fmt.Errorf("alter table %s add column %s: %w", table, column, err)
	}
	return nil
}

const DefaultMihomoTemplate = `mixed-port: 7890
allow-lan: false
mode: rule
log-level: info
ipv6: true
unified-delay: true
tcp-concurrent: true

dns:
  enable: true
  enhanced-mode: fake-ip
  fake-ip-range: 198.18.0.1/16
  default-nameserver:
    - 223.5.5.5
    - 119.29.29.29
  nameserver:
    - https://doh.pub/dns-query
    - https://dns.alidns.com/dns-query

proxies:
{{PROXIES}}

proxy-groups:
  - name: "Proxy"
    type: select
    proxies:
      - "Auto"
      - "Fallback"
{{PROXY_NAMES}}
      - DIRECT

  - name: "Auto"
    type: url-test
    url: http://www.gstatic.com/generate_204
    interval: 300
    tolerance: 50
    proxies:
{{PROXY_NAMES}}

  - name: "Fallback"
    type: fallback
    url: http://www.gstatic.com/generate_204
    interval: 300
    proxies:
{{PROXY_NAMES}}

rules:
  - GEOIP,LAN,DIRECT,no-resolve
  - GEOIP,CN,DIRECT,no-resolve
  - MATCH,Proxy
`

const DefaultServerMihomoTemplate = `mode: direct
log-level: info
ipv6: true
allow-lan: false
`

func (s *Store) seedDefaults() error {
	now := time.Now().UTC()

	// Seed JWT secret if missing
	if _, err := s.GetSetting("jwt_secret"); errors.Is(err, sql.ErrNoRows) {
		if err := s.SetSetting("jwt_secret", crypto.RandomToken(32)); err != nil {
			return err
		}
	}
	if _, err := s.GetSetting("agent_image"); errors.Is(err, sql.ErrNoRows) {
		_ = s.SetSetting("agent_image", "ghcr.io/tom2almighty/mihob-agent:latest")
	}
	if _, err := s.GetSetting("watchtower_image"); errors.Is(err, sql.ErrNoRows) {
		_ = s.SetSetting("watchtower_image", "nickfedor/watchtower:latest")
	}
	if _, err := s.GetSetting("sub_path"); errors.Is(err, sql.ErrNoRows) {
		_ = s.SetSetting("sub_path", "sub")
	}
	if _, err := s.GetOrCreateRelayUser(); err != nil {
		return err
	}

	// Seed default client template if none exists
	var clientTmplCount int
	if err := s.db.QueryRow(`SELECT COUNT(1) FROM templates WHERE kind = 'client'`).Scan(&clientTmplCount); err != nil {
		return err
	}
	if clientTmplCount == 0 {
		_, err := s.db.Exec(
			`INSERT INTO templates(kind, name, description, content, is_default, created_at, updated_at) VALUES('client', ?, ?, ?, 1, ?, ?)`,
			"Default Client",
			"",
			DefaultMihomoTemplate,
			now, now,
		)
		if err != nil {
			return err
		}
	}

	// Seed default server template if none exists
	var serverTmplCount int
	if err := s.db.QueryRow(`SELECT COUNT(1) FROM templates WHERE kind = 'server'`).Scan(&serverTmplCount); err != nil {
		return err
	}
	if serverTmplCount == 0 {
		_, err := s.db.Exec(
			`INSERT INTO templates(kind, name, description, content, is_default, created_at, updated_at) VALUES('server', ?, ?, ?, 1, ?, ?)`,
			"Default Server",
			"",
			DefaultServerMihomoTemplate,
			now, now,
		)
		if err != nil {
			return err
		}
	}
	return nil
}

// EnsureAdmin creates an initial admin account if none exists and returns (created, initialPassword, err).
func (s *Store) EnsureAdmin(username, envPassword string) (bool, string, error) {
	var count int
	if err := s.db.QueryRow(`SELECT COUNT(1) FROM admins`).Scan(&count); err != nil {
		return false, "", err
	}
	if count > 0 {
		return false, "", nil
	}
	if username == "" {
		username = "admin"
	}
	pw := envPassword
	if pw == "" {
		pw = crypto.RandomToken(12)
	}
	hash, err := crypto.HashPassword(pw)
	if err != nil {
		return false, "", err
	}
	now := time.Now().UTC()
	_, err = s.db.Exec(
		`INSERT INTO admins(username, password_hash, created_at, updated_at) VALUES(?, ?, ?, ?)`,
		username, hash, now, now,
	)
	if err != nil {
		return false, "", err
	}
	return true, pw, nil
}

func (s *Store) GetAdminByUsername(username string) (*model.Admin, error) {
	var a model.Admin
	err := s.rdb().QueryRow(
		`SELECT id, username, password_hash, created_at, updated_at FROM admins WHERE username = ?`,
		username,
	).Scan(&a.ID, &a.Username, &a.PasswordHash, &a.CreatedAt, &a.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &a, nil
}

func (s *Store) GetAdminByID(id int64) (*model.Admin, error) {
	var a model.Admin
	err := s.rdb().QueryRow(
		`SELECT id, username, password_hash, created_at, updated_at FROM admins WHERE id = ?`,
		id,
	).Scan(&a.ID, &a.Username, &a.PasswordHash, &a.CreatedAt, &a.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &a, nil
}

func (s *Store) UpdateAdminPassword(id int64, newPassword string) error {
	hash, err := crypto.HashPassword(newPassword)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(
		`UPDATE admins SET password_hash = ?, updated_at = ? WHERE id = ?`,
		hash, time.Now().UTC(), id,
	)
	return err
}

func (s *Store) UpdateAdminUsername(id int64, newUsername string) error {
	_, err := s.db.Exec(
		`UPDATE admins SET username = ?, updated_at = ? WHERE id = ?`,
		newUsername, time.Now().UTC(), id,
	)
	return err
}

func isEncryptedSettingKey(key string) bool {
	return key == "jwt_secret" || key == "github_token"
}

func (s *Store) GetSetting(key string) (string, error) {
	var val string
	err := s.rdb().QueryRow(`SELECT value FROM settings WHERE key = ?`, key).Scan(&val)
	if err != nil {
		return "", err
	}
	if isEncryptedSettingKey(key) {
		plain, decErr := crypto.DecryptSecretOrPlaintext(s.getSecretKey(), val)
		if decErr != nil {
			return "", decErr
		}
		return plain, nil
	}
	return val, nil
}

func (s *Store) SetSetting(key, value string) error {
	stored := value
	if isEncryptedSettingKey(key) {
		enc, encErr := s.encryptField(value)
		if encErr != nil {
			return encErr
		}
		stored = enc
	}
	_, err := s.db.Exec(
		`INSERT INTO settings(key, value) VALUES(?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
		key, stored,
	)
	if err == nil {
		s.invalidateSettingsCache()
	}
	return err
}

func ResolveTimezone(configured string) (string, *time.Location) {
	if tz := strings.TrimSpace(configured); tz != "" {
		if loc, err := time.LoadLocation(tz); err == nil {
			return tz, loc
		}
	}
	if tz := strings.TrimSpace(os.Getenv("TZ")); tz != "" {
		if loc, err := time.LoadLocation(tz); err == nil {
			return tz, loc
		}
	}
	if localName := time.Local.String(); localName != "" && localName != "Local" {
		if loc, err := time.LoadLocation(localName); err == nil {
			return localName, loc
		}
	}
	return "UTC", time.UTC
}

func (s *Store) GetEffectiveLocation() (string, *time.Location) {
	if st, err := s.GetSystemSettings(); err == nil && st != nil {
		return ResolveTimezone(st.Timezone)
	}
	return ResolveTimezone("")
}

func (s *Store) GetSystemSettings() (*model.SystemSettings, error) {
	s.settingsMu.RLock()
	if s.settingsCache != nil {
		out := *s.settingsCache
		s.settingsMu.RUnlock()
		return &out, nil
	}
	s.settingsMu.RUnlock()

	rows, err := s.rdb().Query(`SELECT key, value FROM settings`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	kv := make(map[string]string, 16)
	for rows.Next() {
		var k, v string
		if scanErr := rows.Scan(&k, &v); scanErr == nil {
			kv[k] = v
		}
	}
	if rowsErr := rows.Err(); rowsErr != nil {
		return nil, rowsErr
	}

	out := model.SystemSettings{
		AgentImage:               "ghcr.io/tom2almighty/mihob-agent:latest",
		WatchtowerImage:          "nickfedor/watchtower:latest",
		SubPath:                  "sub",
		GeoXURLs:                 model.DefaultGeoXURLs(),
		NodeExpireDeleteDays:     0,
		DomainStatsEnabled:       false,
		DomainStatsRetentionDays: 30,
	}
	if v, ok := kv["hub_public_url"]; ok {
		out.HubPublicURL = v
	}
	if v, ok := kv["site_title"]; ok {
		out.SiteTitle = v
	}
	if v, ok := kv["site_description"]; ok {
		out.SiteDescription = v
	}
	if v, ok := kv["timezone"]; ok {
		out.Timezone = strings.TrimSpace(v)
	}
	effTZ, _ := ResolveTimezone(out.Timezone)
	out.EffectiveTimezone = effTZ
	if v, ok := kv["acme_email"]; ok {
		out.ACMEEmail = v
	}
	if v, ok := kv["agent_image"]; ok && v != "" {
		out.AgentImage = v
	}
	if v, ok := kv["watchtower_image"]; ok && v != "" {
		out.WatchtowerImage = v
	}
	if v, ok := kv["sub_path"]; ok && v != "" {
		out.SubPath = v
	}
	if v, ok := kv["cf_api_token"]; ok {
		out.CFAPIToken = v
	}
	if v, ok := kv["github_token"]; ok {
		out.GitHubToken = s.decryptField(v)
	}
	if raw, ok := kv["geox_urls"]; ok && raw != "" {
		var parsed model.GeoXURLs
		if json.Unmarshal([]byte(raw), &parsed) == nil {
			def := model.DefaultGeoXURLs()
			if strings.TrimSpace(parsed.GeoSite) != "" {
				out.GeoXURLs.GeoSite = strings.TrimSpace(parsed.GeoSite)
			} else {
				out.GeoXURLs.GeoSite = def.GeoSite
			}
			if strings.TrimSpace(parsed.GeoIP) != "" {
				out.GeoXURLs.GeoIP = strings.TrimSpace(parsed.GeoIP)
			} else {
				out.GeoXURLs.GeoIP = def.GeoIP
			}
			if strings.TrimSpace(parsed.MMDB) != "" {
				out.GeoXURLs.MMDB = strings.TrimSpace(parsed.MMDB)
			} else {
				out.GeoXURLs.MMDB = def.MMDB
			}
			if strings.TrimSpace(parsed.ASN) != "" {
				out.GeoXURLs.ASN = strings.TrimSpace(parsed.ASN)
			} else {
				out.GeoXURLs.ASN = def.ASN
			}
		}
	}
	if v, ok := kv["node_expire_delete_days"]; ok {
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n >= 0 {
			out.NodeExpireDeleteDays = n
		}
	}
	if v, ok := kv["domain_stats_enabled"]; ok {
		v = strings.TrimSpace(v)
		out.DomainStatsEnabled = v == "1" || strings.EqualFold(v, "true")
	}
	if v, ok := kv["domain_stats_retention_days"]; ok {
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n >= 1 {
			out.DomainStatsRetentionDays = n
		}
	}

	cached := out
	s.settingsMu.Lock()
	s.settingsCache = &cached
	s.settingsMu.Unlock()
	return &out, nil
}

func (s *Store) SaveSystemSettings(st *model.SystemSettings) error {
	subPath := st.SubPath
	if subPath == "" {
		subPath = "sub"
	}
	def := model.DefaultGeoXURLs()
	geo := st.GeoXURLs
	if strings.TrimSpace(geo.GeoSite) == "" {
		geo.GeoSite = def.GeoSite
	}
	if strings.TrimSpace(geo.GeoIP) == "" {
		geo.GeoIP = def.GeoIP
	}
	if strings.TrimSpace(geo.MMDB) == "" {
		geo.MMDB = def.MMDB
	}
	if strings.TrimSpace(geo.ASN) == "" {
		geo.ASN = def.ASN
	}
	deleteDays := max(st.NodeExpireDeleteDays, 0)
	retDays := st.DomainStatsRetentionDays
	if retDays < 1 {
		retDays = 30
	}

	ghToken, err := s.encryptField(st.GitHubToken)
	if err != nil {
		return err
	}
	pairs := [][2]string{
		{"hub_public_url", st.HubPublicURL},
		{"site_title", st.SiteTitle},
		{"site_description", st.SiteDescription},
		{"timezone", strings.TrimSpace(st.Timezone)},
		{"acme_email", st.ACMEEmail},
		{"sub_path", subPath},
		{"cf_api_token", st.CFAPIToken},
		{"github_token", ghToken},
		{"node_expire_delete_days", strconv.Itoa(deleteDays)},
		{"domain_stats_enabled", strconv.Itoa(boolToInt(st.DomainStatsEnabled))},
		{"domain_stats_retention_days", strconv.Itoa(retDays)},
	}
	if st.AgentImage != "" {
		pairs = append(pairs, [2]string{"agent_image", st.AgentImage})
	}
	if st.WatchtowerImage != "" {
		pairs = append(pairs, [2]string{"watchtower_image", st.WatchtowerImage})
	}
	if raw, err := json.Marshal(geo); err == nil {
		pairs = append(pairs, [2]string{"geox_urls", string(raw)})
	}

	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	stmt, err := tx.Prepare(`INSERT INTO settings(key, value) VALUES(?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	for _, kv := range pairs {
		if _, err := stmt.Exec(kv[0], kv[1]); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.invalidateSettingsCache()
	return nil
}

func (s *Store) GetOrCreateRelayUser() (*model.User, error) {
	if raw, err := s.GetSetting("relay_credential"); err == nil && raw != "" {
		var u model.User
		if json.Unmarshal([]byte(raw), &u) == nil && u.Username != "" && u.UUID != "" && u.Password != "" {
			u.Enabled = true
			if u.SudokuV2Key == "" {
				if priv, _, kErr := crypto.GenerateSudokuV2KeyPair(); kErr == nil {
					u.SudokuV2Key = priv
					if b, mErr := json.Marshal(&u); mErr == nil {
						_ = s.SetSetting("relay_credential", string(b))
					}
				}
			}
			return &u, nil
		}
	}
	sudokuPriv, _, err := crypto.GenerateSudokuV2KeyPair()
	if err != nil {
		return nil, err
	}
	u := model.User{
		Username:    model.RelayUsername,
		UUID:        crypto.NewUUID(),
		Password:    crypto.RandomToken(32),
		SSKey16:     crypto.RandomBase64(16),
		SSKey32:     crypto.RandomBase64(32),
		SudokuV2Key: sudokuPriv,
		Enabled:     true,
	}
	b, err := json.Marshal(&u)
	if err != nil {
		return nil, err
	}
	if err := s.SetSetting("relay_credential", string(b)); err != nil {
		return nil, err
	}
	return &u, nil
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
