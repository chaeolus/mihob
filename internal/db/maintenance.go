package db

import (
	"fmt"
	"os"
	"time"
)

type DatabaseStats struct {
	DBPath           string           `json:"db_path"`
	DBSizeBytes      int64            `json:"db_size_bytes"`
	WALSizeBytes     int64            `json:"wal_size_bytes"`
	SHMSizeBytes     int64            `json:"shm_size_bytes"`
	TotalSizeBytes   int64            `json:"total_size_bytes"`
	PageSize         int64            `json:"page_size"`
	PageCount        int64            `json:"page_count"`
	FreelistCount    int64            `json:"freelist_count"`
	ReclaimableBytes int64            `json:"reclaimable_bytes"`
	JournalMode      string           `json:"journal_mode"`
	TableCounts      map[string]int64 `json:"table_counts"`
}

func fileSizeOrZero(path string) int64 {
	if path == "" {
		return 0
	}
	if info, err := os.Stat(path); err == nil {
		return info.Size()
	}
	return 0
}

func (s *Store) totalDiskSize() (dbSize, walSize, shmSize int64) {
	dbSize = fileSizeOrZero(s.path)
	walSize = fileSizeOrZero(s.path + "-wal")
	shmSize = fileSizeOrZero(s.path + "-shm")
	return dbSize, walSize, shmSize
}

func (s *Store) GetDatabaseStats() (*DatabaseStats, error) {
	dbSize, walSize, shmSize := s.totalDiskSize()
	stats := &DatabaseStats{
		DBPath:         s.path,
		DBSizeBytes:    dbSize,
		WALSizeBytes:   walSize,
		SHMSizeBytes:   shmSize,
		TotalSizeBytes: dbSize + walSize + shmSize,
		TableCounts:    make(map[string]int64),
	}

	rdb := s.rdb()
	_ = rdb.QueryRow(`PRAGMA page_size`).Scan(&stats.PageSize)
	_ = rdb.QueryRow(`PRAGMA page_count`).Scan(&stats.PageCount)
	_ = rdb.QueryRow(`PRAGMA freelist_count`).Scan(&stats.FreelistCount)
	_ = rdb.QueryRow(`PRAGMA journal_mode`).Scan(&stats.JournalMode)
	stats.ReclaimableBytes = stats.FreelistCount * stats.PageSize

	tables := []string{
		"nodes",
		"inbounds",
		"users",
		"certificates",
		"templates",
		"relay_pools",
		"relay_providers",
		"relay_routes",
		"traffic_hourly",
		"traffic_user_hourly",
		"traffic_user_node_hourly",
		"traffic_protocol_hourly",
		"traffic_domain_daily",
		"deleted_nodes",
		"notification_logs",
	}
	for _, tbl := range tables {
		var cnt int64
		if err := rdb.QueryRow(fmt.Sprintf(`SELECT COUNT(*) FROM %s`, tbl)).Scan(&cnt); err == nil {
			stats.TableCounts[tbl] = cnt
		}
	}
	return stats, nil
}

// VacuumAndCheckpoint flushes WAL, runs VACUUM to compact free pages, and optimizes SQLite statistics.
func (s *Store) VacuumAndCheckpoint() (beforeBytes, afterBytes int64, err error) {
	dbB, walB, shmB := s.totalDiskSize()
	beforeBytes = dbB + walB + shmB

	if _, err := s.db.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`); err != nil {
		return beforeBytes, beforeBytes, fmt.Errorf("wal checkpoint: %w", err)
	}
	if _, err := s.db.Exec(`VACUUM`); err != nil {
		return beforeBytes, beforeBytes, fmt.Errorf("vacuum: %w", err)
	}
	_, _ = s.db.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`)
	_, _ = s.db.Exec(`PRAGMA optimize`)

	dbA, walA, shmA := s.totalDiskSize()
	afterBytes = dbA + walA + shmA
	return beforeBytes, afterBytes, nil
}

// PruneOrphanDeletedNodes removes deleted_nodes entries no longer referenced by any traffic table.
func (s *Store) PruneOrphanDeletedNodes() (int64, error) {
	res, err := s.db.Exec(`
		DELETE FROM deleted_nodes
		WHERE id NOT IN (SELECT DISTINCT node_id FROM traffic_hourly WHERE node_id > 0)
		  AND id NOT IN (SELECT DISTINCT node_id FROM traffic_user_node_hourly WHERE node_id > 0)
		  AND id NOT IN (SELECT DISTINCT node_id FROM traffic_domain_daily WHERE node_id > 0)
	`)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// PruneOldDomainTraffic deletes daily domain traffic older than keepDays UTC days.
func (s *Store) PruneOldDomainTraffic(keepDays int) (int64, error) {
	if keepDays <= 0 {
		return 0, nil
	}
	cutoff := time.Now().UTC().AddDate(0, 0, -keepDays).Format("2006-01-02")
	res, err := s.db.Exec(`DELETE FROM traffic_domain_daily WHERE bucket_day < ?`, cutoff)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	_, _ = s.PruneOrphanDeletedNodes()
	return n, nil
}

// ClearAllDomainTraffic deletes all daily domain traffic records.
func (s *Store) ClearAllDomainTraffic() (int64, error) {
	res, err := s.db.Exec(`DELETE FROM traffic_domain_daily`)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	_, _ = s.PruneOrphanDeletedNodes()
	return n, nil
}

// PruneDomainTrafficRange deletes daily domain traffic within [startDay, endDay] inclusive (YYYY-MM-DD).
func (s *Store) PruneDomainTrafficRange(startDay, endDay string) (int64, error) {
	if startDay == "" || endDay == "" || endDay < startDay {
		return 0, nil
	}
	res, err := s.db.Exec(`DELETE FROM traffic_domain_daily WHERE bucket_day >= ? AND bucket_day <= ?`, startDay, endDay)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	_, _ = s.PruneOrphanDeletedNodes()
	return n, nil
}

// CleanupDeletedNodeTraffic deletes historical traffic rows belonging to nodes that no longer exist
// and removes all deleted_nodes name mappings.
func (s *Store) CleanupDeletedNodeTraffic() (trafficDeleted, deletedNodesRemoved int64, err error) {
	tx, err := s.db.Begin()
	if err != nil {
		return 0, 0, err
	}
	defer func() { _ = tx.Rollback() }()

	for _, tbl := range []string{"traffic_hourly", "traffic_user_node_hourly", "traffic_domain_daily"} {
		res, execErr := tx.Exec(`DELETE FROM ` + tbl + ` WHERE node_id > 0 AND node_id NOT IN (SELECT id FROM nodes)`)
		if execErr != nil {
			return 0, 0, fmt.Errorf("prune deleted nodes from %s: %w", tbl, execErr)
		}
		if n, _ := res.RowsAffected(); n > 0 {
			trafficDeleted += n
		}
	}
	res, err := tx.Exec(`DELETE FROM deleted_nodes`)
	if err != nil {
		return 0, 0, fmt.Errorf("clear deleted_nodes: %w", err)
	}
	if n, _ := res.RowsAffected(); n > 0 {
		deletedNodesRemoved = n
	}
	if err := tx.Commit(); err != nil {
		return 0, 0, err
	}
	return trafficDeleted, deletedNodesRemoved, nil
}

var hourlyTrafficTables = []string{
	"traffic_hourly",
	"traffic_user_hourly",
	"traffic_user_node_hourly",
	"traffic_protocol_hourly",
}

// ClearAllTrafficHistory deletes all hourly traffic history records across all traffic tables.
func (s *Store) ClearAllTrafficHistory() (int64, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	var total int64
	for _, tbl := range hourlyTrafficTables {
		res, execErr := tx.Exec(`DELETE FROM ` + tbl)
		if execErr != nil {
			return 0, fmt.Errorf("clear %s: %w", tbl, execErr)
		}
		if n, _ := res.RowsAffected(); n > 0 {
			total += n
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	_, _ = s.PruneOrphanDeletedNodes()
	return total, nil
}

// PruneTrafficHistoryRange deletes hourly traffic records whose UTC bucket falls within [sinceUTCBkt, untilUTCBkt] inclusive.
func (s *Store) PruneTrafficHistoryRange(sinceUTCBkt, untilUTCBkt string) (int64, error) {
	if sinceUTCBkt == "" || untilUTCBkt == "" || untilUTCBkt < sinceUTCBkt {
		return 0, nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	var total int64
	for _, tbl := range hourlyTrafficTables {
		res, execErr := tx.Exec(`DELETE FROM `+tbl+` WHERE bucket >= ? AND bucket <= ?`, sinceUTCBkt, untilUTCBkt)
		if execErr != nil {
			return 0, fmt.Errorf("prune %s range: %w", tbl, execErr)
		}
		if n, _ := res.RowsAffected(); n > 0 {
			total += n
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	_, _ = s.PruneOrphanDeletedNodes()
	return total, nil
}

// CleanupMaintenanceData prunes old hourly traffic records and/or clears notification logs.
func (s *Store) CleanupMaintenanceData(trafficOlderThanDays int, clearNotificationLogs bool) (trafficDeleted, logsDeleted int64, err error) {
	if trafficOlderThanDays <= 0 && !clearNotificationLogs {
		return 0, 0, nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return 0, 0, err
	}
	defer func() { _ = tx.Rollback() }()
	if trafficOlderThanDays > 0 {
		cutoff := time.Now().UTC().AddDate(0, 0, -trafficOlderThanDays).Truncate(time.Hour).Format("2006-01-02 15:00")
		for _, tbl := range hourlyTrafficTables {
			res, execErr := tx.Exec(`DELETE FROM `+tbl+` WHERE bucket < ?`, cutoff)
			if execErr != nil {
				return 0, 0, fmt.Errorf("prune %s: %w", tbl, execErr)
			}
			if n, _ := res.RowsAffected(); n > 0 {
				trafficDeleted += n
			}
		}
	}
	if clearNotificationLogs {
		res, execErr := tx.Exec(`DELETE FROM notification_logs`)
		if execErr != nil {
			return 0, 0, fmt.Errorf("clear notification_logs: %w", execErr)
		}
		if n, _ := res.RowsAffected(); n > 0 {
			logsDeleted = n
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, 0, err
	}
	if trafficOlderThanDays > 0 {
		_, _ = s.PruneOrphanDeletedNodes()
	}
	return trafficDeleted, logsDeleted, nil
}
