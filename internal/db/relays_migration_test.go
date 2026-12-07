package db

import (
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/mihob/mihob/internal/model"
)

func TestMigrateLegacyRelayRoutesAddsProviderColumn(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "legacy.db")

	rawDB, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	now := time.Now().UTC()
	legacySchema := `
CREATE TABLE relay_pools (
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
	remark TEXT NOT NULL DEFAULT '',
	sort_order INTEGER NOT NULL DEFAULT 0,
	created_at DATETIME NOT NULL,
	updated_at DATETIME NOT NULL
);
CREATE TABLE relay_routes (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT NOT NULL DEFAULT '',
	enabled INTEGER NOT NULL DEFAULT 1,
	mode TEXT NOT NULL DEFAULT 'node',
	pool_id INTEGER,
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
	sort_order INTEGER NOT NULL DEFAULT 0,
	created_at DATETIME NOT NULL,
	updated_at DATETIME NOT NULL
);
`
	if _, err := rawDB.Exec(legacySchema); err != nil {
		rawDB.Close()
		t.Fatalf("exec legacy schema: %v", err)
	}
	if _, err := rawDB.Exec(
		`INSERT INTO relay_routes(name, enabled, mode, entry_host, entry_port, target_addr, sort_order, created_at, updated_at)
		 VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		"Legacy-Route", 1, "external", "edge.example.com", 20001, "", 1, now, now,
	); err != nil {
		rawDB.Close()
		t.Fatalf("insert legacy route: %v", err)
	}
	if err := rawDB.Close(); err != nil {
		t.Fatalf("close legacy db: %v", err)
	}

	store, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open migrated db failed: %v", err)
	}
	defer store.Close()

	routes, err := store.ListRelayRoutes()
	if err != nil {
		t.Fatalf("ListRelayRoutes: %v", err)
	}
	if len(routes) != 1 || routes[0].Name != "Legacy-Route" || routes[0].ProviderID != nil {
		t.Fatalf("unexpected migrated routes: %+v", routes)
	}

	prov := &model.RelayProvider{
		Name:        "Migrated-Provider",
		Enabled:     true,
		SourceType:  model.RelayProviderSourceYAML,
		RawYAML:     "proxies:\n  - name: HK-1\n    type: ss\n    server: hk.example.net\n    port: 443\n",
		ProxiesJSON: `[{"name":"HK-1","type":"ss","server":"hk.example.net","port":443}]`,
		ProxyCount:  1,
	}
	if err := store.CreateRelayProvider(prov); err != nil {
		t.Fatalf("CreateRelayProvider: %v", err)
	}

	chainRoute := &model.RelayRoute{
		Name:          "New-Chain-Route",
		Enabled:       true,
		Mode:          model.RelayRouteModeChain,
		ProviderID:    &prov.ID,
		ChainProxies:  []string{"HK-1"},
		ChainStrategy: model.ChainStrategySingle,
	}
	if err := store.CreateRelayRoute(chainRoute); err != nil {
		t.Fatalf("CreateRelayRoute: %v", err)
	}
}
