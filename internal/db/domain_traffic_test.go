package db

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/mihob/mihob/internal/model"
)

func TestDomainTrafficNodeFilterAndDeletedNodeCleanup(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer store.Close()

	now := time.Now().UTC()
	future := now.Add(30 * 24 * time.Hour)
	past := now.Add(-48 * time.Hour)

	normalNode := &model.Node{
		Name:    "JP-Normal",
		Host:    "jp.example.com",
		Enabled: true,
		TrafficQuota: model.TrafficQuota{
			ExpireAt:     &future,
			BillingCycle: "monthly",
			AutoRenew:    true,
		},
	}
	if err := store.CreateNode(normalNode); err != nil {
		t.Fatalf("CreateNode normal: %v", err)
	}

	expiredNode := &model.Node{
		Name:    "US-Expired",
		Host:    "us.example.com",
		Enabled: true,
		TrafficQuota: model.TrafficQuota{
			ExpireAt: &past,
		},
	}
	if err := store.CreateNode(expiredNode); err != nil {
		t.Fatalf("CreateNode expired: %v", err)
	}

	user := &model.User{
		Username: "alice",
		Enabled:  true,
		AccessPolicy: model.AccessPolicy{
			NodeMode:    model.AccessModeManual,
			NodeIDs:     []int64{normalNode.ID, expiredNode.ID},
			InboundMode: model.AccessModeAll,
		},
	}
	if err := store.CreateUser(user); err != nil {
		t.Fatalf("CreateUser: %v", err)
	}

	if err := store.RecordTrafficHourly(normalNode.ID, 100, 200); err != nil {
		t.Fatalf("RecordTrafficHourly normal: %v", err)
	}
	if err := store.RecordTrafficHourly(expiredNode.ID, 300, 400); err != nil {
		t.Fatalf("RecordTrafficHourly expired: %v", err)
	}
	if err := store.RecordDomainTrafficBatch(normalNode.ID, []DomainTrafficEntry{
		{UserID: user.ID, Domain: "github.com", Upload: 100, Download: 500},
	}, now); err != nil {
		t.Fatalf("RecordDomainTrafficBatch normal: %v", err)
	}
	if err := store.RecordDomainTrafficBatch(expiredNode.ID, []DomainTrafficEntry{
		{UserID: user.ID, Domain: "youtube.com", Upload: 200, Download: 800},
	}, now); err != nil {
		t.Fatalf("RecordDomainTrafficBatch expired: %v", err)
	}

	win, err := ResolveTrafficWindow("7d", "", "", time.UTC, now)
	if err != nil {
		t.Fatalf("ResolveTrafficWindow: %v", err)
	}

	// Normal node filter should only include normalNode
	bdNormal, err := store.QueryTrafficBreakdownWithFilter(win, "normal")
	if err != nil {
		t.Fatalf("QueryTrafficBreakdownWithFilter normal: %v", err)
	}
	if len(bdNormal.Nodes) != 1 || bdNormal.Nodes[0].NodeID != normalNode.ID || bdNormal.Nodes[0].NodeStatus != model.NodeStatusNormal {
		t.Fatalf("unexpected normal breakdown nodes: %+v", bdNormal.Nodes)
	}

	// Abnormal node filter should only include expiredNode
	bdAbn, err := store.QueryTrafficBreakdownWithFilter(win, "abnormal")
	if err != nil {
		t.Fatalf("QueryTrafficBreakdownWithFilter abnormal: %v", err)
	}
	if len(bdAbn.Nodes) != 1 || bdAbn.Nodes[0].NodeID != expiredNode.ID || bdAbn.Nodes[0].NodeStatus != model.NodeStatusExpired {
		t.Fatalf("unexpected abnormal breakdown nodes: %+v", bdAbn.Nodes)
	}

	// Domain traffic query with normal vs abnormal filter
	domNormal, err := store.QueryDomainTraffic(win, "normal", 0, user.ID, "", 50)
	if err != nil {
		t.Fatalf("QueryDomainTraffic normal: %v", err)
	}
	if len(domNormal.Domains) != 1 || domNormal.Domains[0].Domain != "github.com" {
		t.Fatalf("unexpected normal domains: %+v", domNormal.Domains)
	}

	// Deleting expiredNode should prune stale ID from user.AccessPolicy and preserve deleted_nodes
	if err := store.DeleteNode(expiredNode.ID); err != nil {
		t.Fatalf("DeleteNode: %v", err)
	}
	reloadedUser, err := store.GetUser(user.ID)
	if err != nil {
		t.Fatalf("GetUser: %v", err)
	}
	if len(reloadedUser.AccessPolicy.NodeIDs) != 1 || reloadedUser.AccessPolicy.NodeIDs[0] != normalNode.ID {
		t.Fatalf("expected deleted node ID pruned from user access_policy, got %+v", reloadedUser.AccessPolicy.NodeIDs)
	}

	// CleanupDeletedNodeTraffic removes deleted node traffic & deleted_nodes mapping
	tDel, dnDel, err := store.CleanupDeletedNodeTraffic()
	if err != nil {
		t.Fatalf("CleanupDeletedNodeTraffic: %v", err)
	}
	if tDel < 2 || dnDel != 1 {
		t.Fatalf("expected deleted node traffic and mapping removed, got tDel=%d dnDel=%d", tDel, dnDel)
	}
}
