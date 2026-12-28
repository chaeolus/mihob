package hub

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mihob/mihob/internal/db"
	"github.com/mihob/mihob/internal/model"
	"github.com/mihob/mihob/internal/protocol"
	"github.com/mihob/mihob/internal/relay"
)

func TestWSManagerProcessTrafficReportMultiInboundQuotaAndBatch(t *testing.T) {
	store, err := db.Open(filepath.Join(t.TempDir(), "ws.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer store.Close()

	node := &model.Node{
		Name:               "HK",
		Host:               "hk.example.com",
		Enabled:            true,
		TrafficBillingMode: model.TrafficBillingUnidirectional,
		TrafficMultiplier:  1.0,
	}
	if err := store.CreateNode(node); err != nil {
		t.Fatalf("create node: %v", err)
	}
	inA := &model.Inbound{NodeID: node.ID, Name: "in-a", Protocol: model.ProtoVLESS, Port: 443, Enabled: true}
	inB := &model.Inbound{NodeID: node.ID, Name: "in-b", Protocol: model.ProtoTrojan, Port: 8443, Enabled: true}
	if err := store.CreateInbound(inA); err != nil {
		t.Fatalf("create inA: %v", err)
	}
	if err := store.CreateInbound(inB); err != nil {
		t.Fatalf("create inB: %v", err)
	}
	user := &model.User{
		Username:     "alice",
		Enabled:      true,
		AccessPolicy: model.DefaultAccessPolicy(),
		TrafficLimit: 1000,
	}
	if err := store.CreateUser(user); err != nil {
		t.Fatalf("create user: %v", err)
	}

	wsMgr := NewWSManager(store, nil, relay.NewService(store))
	// Attach a fake AgentConn with no websocket so KickUsersOnNode captures the queued envelope.
	ac := &AgentConn{
		NodeID: node.ID,
		sendCh: make(chan *protocol.Envelope, 16),
		done:   make(chan struct{}),
	}
	wsMgr.mu.Lock()
	wsMgr.conns[node.ID] = ac
	wsMgr.mu.Unlock()

	// Each inbound uses 600 bytes (< 1000 limit alone), combined 1200 (>= 1000 limit).
	report := &protocol.TrafficReportPayload{
		NodeUpload:   400,
		NodeDownload: 800,
		Users: []protocol.UserTrafficDelta{
			{InboundName: "in-a", InboundUser: user.Username, Upload: 200, Download: 400},
			{InboundName: "in-b", InboundUser: user.Username, Upload: 200, Download: 400},
		},
		Inbounds: []protocol.InboundTrafficDelta{
			{InboundName: "in-a", Upload: 200, Download: 400},
			{InboundName: "in-b", Upload: 200, Download: 400},
		},
	}
	wsMgr.processTrafficReport(node.ID, report)

	// Wait briefly for async PushConfigToNodes goroutine to enqueue push_config + kick_user
	var gotKick, gotPush bool
	deadline := time.After(2 * time.Second)
	for !gotKick || !gotPush {
		select {
		case env := <-ac.sendCh:
			if env.Type == protocol.MsgKickUser {
				gotKick = true
			}
			if env.Type == protocol.MsgPushConfig {
				gotPush = true
			}
		case <-deadline:
			t.Fatalf("timed out waiting for kick+push on multi-inbound quota crossing (gotKick=%v gotPush=%v)", gotKick, gotPush)
		}
	}

	// Verify user and inbound totals committed in the batch tx
	updatedUser, err := store.GetUserRaw(user.ID)
	if err != nil || updatedUser.TrafficUsed != 1200 {
		t.Fatalf("expected user traffic_used=1200, got %+v err=%v", updatedUser, err)
	}
	updatedInA, _ := store.GetInbound(inA.ID)
	updatedInB, _ := store.GetInbound(inB.ID)
	if updatedInA.TrafficUsed != 600 || updatedInB.TrafficUsed != 600 {
		t.Fatalf("expected inbound traffic 600/600, got %d/%d", updatedInA.TrafficUsed, updatedInB.TrafficUsed)
	}
	wsMgr.CloseAll()
}

func TestCallAgentRPCFastFailOnDisconnect(t *testing.T) {
	wsMgr := NewWSManager(nil, nil, nil)
	ac := &AgentConn{
		NodeID: 42,
		sendCh: make(chan *protocol.Envelope, 4),
		done:   make(chan struct{}),
	}
	wsMgr.mu.Lock()
	wsMgr.conns[42] = ac
	wsMgr.mu.Unlock()

	go func() {
		time.Sleep(50 * time.Millisecond)
		close(ac.done)
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	start := time.Now()
	_, err := wsMgr.GetNodeKernelInfo(ctx, 42, 100)
	if err == nil || !strings.Contains(err.Error(), "disconnected") {
		t.Fatalf("expected disconnect error, got %v", err)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("expected fast fail on disconnect, took %s", elapsed)
	}
}
