package db

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/mihob/mihob/internal/model"
)

func TestUserNodeTrafficSeriesAndPrune(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer store.Close()

	n1 := &model.Node{Name: "JP-01", Host: "jp1.example.com", Token: "tok1", Enabled: true}
	n2 := &model.Node{Name: "HK-01", Host: "hk1.example.com", Token: "tok2", Enabled: true}
	if err := store.CreateNode(n1); err != nil {
		t.Fatalf("create n1: %v", err)
	}
	if err := store.CreateNode(n2); err != nil {
		t.Fatalf("create n2: %v", err)
	}

	u1 := &model.User{Username: "alice", UUID: "u-1", Password: "p1", SubToken: "s1", Enabled: true}
	u2 := &model.User{Username: "bob", UUID: "u-2", Password: "p2", SubToken: "s2", Enabled: true}
	if err := store.CreateUser(u1); err != nil {
		t.Fatalf("create u1: %v", err)
	}
	if err := store.CreateUser(u2); err != nil {
		t.Fatalf("create u2: %v", err)
	}

	if err := store.RecordUserNodeTrafficHourly(u1.ID, n1.ID, 100, 400); err != nil {
		t.Fatalf("record u1 n1: %v", err)
	}
	if err := store.RecordUserNodeTrafficHourly(u1.ID, n2.ID, 50, 150); err != nil {
		t.Fatalf("record u1 n2: %v", err)
	}
	if err := store.RecordUserNodeTrafficHourly(u2.ID, n1.ID, 200, 800); err != nil {
		t.Fatalf("record u2 n1: %v", err)
	}

	win, err := ResolveTrafficWindow("24h", "", "", time.UTC, time.Now().UTC())
	if err != nil {
		t.Fatalf("resolve window: %v", err)
	}
	base, err := store.QueryTrafficSeries(win)
	if err != nil {
		t.Fatalf("query base: %v", err)
	}
	buckets := make([]string, len(base))
	for i, pt := range base {
		buckets[i] = pt.Bucket
	}

	// Mode 1: Fixed user u1 -> split by node
	byNode, err := store.QueryUserNodeTrafficSeries(win, buckets, u1.ID, 0, nil, 5)
	if err != nil {
		t.Fatalf("query by user: %v", err)
	}
	if len(byNode) != 2 || byNode[0].Name != "JP-01" || byNode[0].Total != 500 || byNode[1].Name != "HK-01" || byNode[1].Total != 200 {
		t.Fatalf("unexpected user->node series: %+v", byNode)
	}

	// Mode 2: Fixed node n1 -> split by user
	byUser, err := store.QueryUserNodeTrafficSeries(win, buckets, 0, n1.ID, nil, 5)
	if err != nil {
		t.Fatalf("query by node: %v", err)
	}
	if len(byUser) != 2 || byUser[0].Name != "bob" || byUser[0].Total != 1000 || byUser[1].Name != "alice" || byUser[1].Total != 500 {
		t.Fatalf("unexpected node->user series: %+v", byUser)
	}

	// Mode 3: All pairs -> top 2 + other
	allPairs, err := store.QueryUserNodeTrafficSeries(win, buckets, 0, 0, nil, 2)
	if err != nil {
		t.Fatalf("query all pairs: %v", err)
	}
	if len(allPairs) != 3 || allPairs[0].Name != "bob · JP-01" || !allPairs[2].IsOther || allPairs[2].Total != 200 {
		t.Fatalf("unexpected all pairs series: %+v", allPairs)
	}

	// Verify old bucket pruning includes traffic_user_node_hourly
	oldBucket := time.Now().UTC().AddDate(0, 0, -120).Format("2006-01-02 15:00")
	if _, err := store.db.Exec(
		`INSERT INTO traffic_user_node_hourly(bucket, user_id, node_id, upload, download) VALUES(?, ?, ?, 10, 20)`,
		oldBucket, u1.ID, n1.ID,
	); err != nil {
		t.Fatalf("insert old bucket: %v", err)
	}
	deleted, _, err := store.CleanupMaintenanceData(90, false)
	if err != nil {
		t.Fatalf("cleanup maintenance: %v", err)
	}
	if deleted != 1 {
		t.Fatalf("expected 1 deleted row from traffic_user_node_hourly, got %d", deleted)
	}

	// Verify deleted node preserves its original name across historical traffic queries
	if err := store.RecordTrafficHourly(n1.ID, 300, 700); err != nil {
		t.Fatalf("record node hourly: %v", err)
	}
	if err := store.DeleteNode(n1.ID); err != nil {
		t.Fatalf("delete n1: %v", err)
	}

	nodeStats, err := store.QueryNodeTrafficByRange(win, 10)
	if err != nil {
		t.Fatalf("query node traffic by range: %v", err)
	}
	if len(nodeStats) != 1 || nodeStats[0].NodeName != "JP-01" || nodeStats[0].Total != 1000 {
		t.Fatalf("expected deleted node name JP-01 in nodeStats, got %+v", nodeStats)
	}

	nodeSeries, err := store.QueryNodeTrafficSeries(win, buckets, []int64{n1.ID}, 5)
	if err != nil {
		t.Fatalf("query node series after delete: %v", err)
	}
	if len(nodeSeries) != 1 || nodeSeries[0].Name != "JP-01" {
		t.Fatalf("expected deleted node name JP-01 in nodeSeries, got %+v", nodeSeries)
	}

	byNodeAfterDelete, err := store.QueryUserNodeTrafficSeries(win, buckets, u1.ID, 0, nil, 5)
	if err != nil {
		t.Fatalf("query user->node series after delete: %v", err)
	}
	if len(byNodeAfterDelete) != 2 || byNodeAfterDelete[0].Name != "JP-01" {
		t.Fatalf("expected deleted node name JP-01 in user->node series, got %+v", byNodeAfterDelete)
	}

	allPairsAfterDelete, err := store.QueryUserNodeTrafficSeries(win, buckets, 0, 0, nil, 2)
	if err != nil {
		t.Fatalf("query all pairs after delete: %v", err)
	}
	if len(allPairsAfterDelete) != 3 || allPairsAfterDelete[0].Name != "bob · JP-01" {
		t.Fatalf("expected deleted node name preserved in allPairs, got %+v", allPairsAfterDelete)
	}
}

func TestTrafficBreakdownFilteredByUserAndNode(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer store.Close()

	n1 := &model.Node{Name: "JP-01", Host: "jp1.example.com", Token: "tok1", Enabled: true}
	n2 := &model.Node{Name: "HK-01", Host: "hk1.example.com", Token: "tok2", Enabled: true}
	if err := store.CreateNode(n1); err != nil {
		t.Fatalf("create n1: %v", err)
	}
	if err := store.CreateNode(n2); err != nil {
		t.Fatalf("create n2: %v", err)
	}

	u1 := &model.User{Username: "alice", UUID: "u-1", Password: "p1", SubToken: "s1", Enabled: true}
	u2 := &model.User{Username: "bob", UUID: "u-2", Password: "p2", SubToken: "s2", Enabled: true}
	if err := store.CreateUser(u1); err != nil {
		t.Fatalf("create u1: %v", err)
	}
	if err := store.CreateUser(u2); err != nil {
		t.Fatalf("create u2: %v", err)
	}

	// alice only uses n1 (100+400=500); bob uses n1 (200+800=1000) and n2 (50+150=200)
	if err := store.RecordTrafficHourly(n1.ID, 300, 1200); err != nil {
		t.Fatalf("record n1 hourly: %v", err)
	}
	if err := store.RecordTrafficHourly(n2.ID, 50, 150); err != nil {
		t.Fatalf("record n2 hourly: %v", err)
	}
	if err := store.RecordUserTrafficHourly(u1.ID, 100, 400); err != nil {
		t.Fatalf("record u1 hourly: %v", err)
	}
	if err := store.RecordUserTrafficHourly(u2.ID, 250, 950); err != nil {
		t.Fatalf("record u2 hourly: %v", err)
	}
	if err := store.RecordUserNodeTrafficHourly(u1.ID, n1.ID, 100, 400); err != nil {
		t.Fatalf("record u1 n1: %v", err)
	}
	if err := store.RecordUserNodeTrafficHourly(u2.ID, n1.ID, 200, 800); err != nil {
		t.Fatalf("record u2 n1: %v", err)
	}
	if err := store.RecordUserNodeTrafficHourly(u2.ID, n2.ID, 50, 150); err != nil {
		t.Fatalf("record u2 n2: %v", err)
	}

	win, err := ResolveTrafficWindow("7d", "", "", time.UTC, time.Now().UTC())
	if err != nil {
		t.Fatalf("resolve window: %v", err)
	}

	// Filter by u1 (alice): per-day record must only include n1 (500), NOT n2 or bob's traffic on n1
	byUser, err := store.QueryTrafficBreakdownFiltered(win, "all", 0, u1.ID)
	if err != nil {
		t.Fatalf("QueryTrafficBreakdownFiltered by user: %v", err)
	}
	if byUser.Summary.Total != 500 || len(byUser.Records) != 1 {
		t.Fatalf("expected user summary 500 and 1 record, got summary=%+v records=%+v", byUser.Summary, byUser.Records)
	}
	rec := byUser.Records[0]
	if rec.Total != 500 || rec.ActiveNodes != 1 || len(rec.Nodes) != 1 || rec.Nodes[0].ID != n1.ID || rec.Nodes[0].Total != 500 {
		t.Fatalf("unexpected user-filtered record nodes: %+v", rec)
	}
	if rec.ActiveUsers != 1 || len(rec.Users) != 1 || rec.Users[0].ID != u1.ID {
		t.Fatalf("unexpected user-filtered record users: %+v", rec)
	}
	// Full dropdown options should still list all nodes & users in the window
	if len(byUser.Nodes) != 2 || len(byUser.Users) != 2 {
		t.Fatalf("expected full dropdown options (2 nodes, 2 users), got nodes=%d users=%d", len(byUser.Nodes), len(byUser.Users))
	}

	// Filter by n2 (HK-01): per-day record must only include bob (200), NOT alice
	byNode, err := store.QueryTrafficBreakdownFiltered(win, "all", n2.ID, 0)
	if err != nil {
		t.Fatalf("QueryTrafficBreakdownFiltered by node: %v", err)
	}
	if byNode.Summary.Total != 200 || len(byNode.Records) != 1 {
		t.Fatalf("expected node summary 200 and 1 record, got summary=%+v records=%+v", byNode.Summary, byNode.Records)
	}
	nRec := byNode.Records[0]
	if nRec.ActiveUsers != 1 || len(nRec.Users) != 1 || nRec.Users[0].ID != u2.ID || nRec.Users[0].Total != 200 {
		t.Fatalf("unexpected node-filtered record users: %+v", nRec)
	}

	// Filter by both u2 and n1: only bob on JP-01 (1000)
	byBoth, err := store.QueryTrafficBreakdownFiltered(win, "all", n1.ID, u2.ID)
	if err != nil {
		t.Fatalf("QueryTrafficBreakdownFiltered by both: %v", err)
	}
	if byBoth.Summary.Total != 1000 || len(byBoth.Records) != 1 || byBoth.Records[0].Total != 1000 {
		t.Fatalf("unexpected combined filter result: summary=%+v records=%+v", byBoth.Summary, byBoth.Records)
	}
}
