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
		Name:         "JP-Normal",
		Host:         "jp.example.com",
		Enabled:      true,
		ExpireAt:     &future,
		BillingCycle: "monthly",
		AutoRenew:    true,
	}
	if err := store.CreateNode(normalNode); err != nil {
		t.Fatalf("CreateNode normal: %v", err)
	}

	expiredNode := &model.Node{
		Name:     "US-Expired",
		Host:     "us.example.com",
		Enabled:  true,
		ExpireAt: &past,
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

func TestUserRemarkDisplayAndResetPersistence(t *testing.T) {
	store, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer store.Close()

	node := &model.Node{Name: "HK-01", Host: "hk.example.com", Enabled: true}
	if err := store.CreateNode(node); err != nil {
		t.Fatalf("CreateNode: %v", err)
	}

	u := &model.User{
		Username:          "u_deadbeef",
		Remark:            "测试用户",
		Enabled:           true,
		TrafficLimit:      1024,
		TrafficResetCycle: model.UserResetCycleQuarterly,
		TrafficResetDay:   15,
		AccessPolicy:      model.DefaultAccessPolicy(),
	}
	if err := store.CreateUser(u); err != nil {
		t.Fatalf("CreateUser: %v", err)
	}

	reloaded, err := store.GetUser(u.ID)
	if err != nil {
		t.Fatalf("GetUser: %v", err)
	}
	if reloaded.TrafficResetCycle != model.UserResetCycleQuarterly || reloaded.TrafficResetDay != 15 {
		t.Fatalf("unexpected reset fields: cycle=%q day=%d", reloaded.TrafficResetCycle, reloaded.TrafficResetDay)
	}

	if err := store.ResetUserTraffic(u.ID); err != nil {
		t.Fatalf("ResetUserTraffic: %v", err)
	}
	reloaded, err = store.GetUser(u.ID)
	if err != nil {
		t.Fatalf("GetUser after reset: %v", err)
	}
	if reloaded.LastResetAt == nil {
		t.Fatalf("expected LastResetAt to be set after ResetUserTraffic")
	}

	now := time.Now().UTC()
	if err := store.RecordDomainTrafficBatch(node.ID, []DomainTrafficEntry{
		{UserID: u.ID, Domain: "149.154.167.91", Upload: 50, Download: 150},
	}, now); err != nil {
		t.Fatalf("RecordDomainTrafficBatch: %v", err)
	}

	win, err := ResolveTrafficWindow("7d", "", "", time.UTC, now)
	if err != nil {
		t.Fatalf("ResolveTrafficWindow: %v", err)
	}
	rep, err := store.QueryDomainTraffic(win, "all", 0, 0, "", 50)
	if err != nil {
		t.Fatalf("QueryDomainTraffic: %v", err)
	}
	if len(rep.Details) != 1 || rep.Details[0].Username != "测试用户" || rep.Details[0].Domain != "149.154.167.91" {
		t.Fatalf("expected remark display name and concrete IPv4, got %+v", rep.Details)
	}
}
