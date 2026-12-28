package hub

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"sync"

	"github.com/mihob/mihob/internal/crypto"
	"github.com/mihob/mihob/internal/model"
	"github.com/mihob/mihob/internal/protocol"
	"github.com/mihob/mihob/internal/warp"
)

func deliverRPCAck[Resp any](m *WSManager, pending map[string]chan Resp, env *protocol.Envelope, nodeID int64) {
	if env.RequestID == "" {
		return
	}
	var p Resp
	if err := json.Unmarshal(env.Payload, &p); err != nil {
		slog.Warn("unmarshal rpc ack failed", "node_id", nodeID, "type", env.Type, "err", err)
		return
	}
	m.mu.Lock()
	ch, ok := pending[env.RequestID]
	if ok {
		delete(pending, env.RequestID)
	}
	m.mu.Unlock()
	if ok {
		select {
		case ch <- p:
		default:
		}
	}
}

func callAgentRPC[Resp any](
	ctx context.Context,
	m *WSManager,
	nodeID int64,
	pending map[string]chan Resp,
	msgType string,
	payload any,
	timeoutMsg string,
) (Resp, error) {
	var zero Resp
	if m == nil {
		return zero, fmt.Errorf("agent websocket manager unavailable")
	}
	reqID := crypto.RandomHex(8)
	ch := make(chan Resp, 1)

	m.mu.Lock()
	ac, online := m.conns[nodeID]
	if !online {
		m.mu.Unlock()
		return zero, fmt.Errorf("node is offline")
	}
	pending[reqID] = ch
	m.mu.Unlock()

	defer func() {
		m.mu.Lock()
		delete(pending, reqID)
		m.mu.Unlock()
	}()

	env, err := protocol.NewEnvelope(msgType, reqID, payload)
	if err != nil {
		return zero, err
	}
	if err := ac.Send(env); err != nil {
		return zero, fmt.Errorf("send %s to agent: %w", msgType, err)
	}

	select {
	case ack := <-ch:
		return ack, nil
	case <-ac.done:
		return zero, fmt.Errorf("agent disconnected while waiting for %s", msgType)
	case <-ctx.Done():
		return zero, fmt.Errorf("%s", timeoutMsg)
	}
}

func (m *WSManager) RegisterWARPOnNode(ctx context.Context, nodeID int64, protocolName, license, jwt string) (*warp.Result, error) {
	ack, err := callAgentRPC(
		ctx, m, nodeID, m.pendingWARP, protocol.MsgWARPRegister,
		protocol.WARPRegisterPayload{Protocol: protocolName, License: license, JWT: jwt},
		"timed out waiting for agent WARP registration (upgrade agent to v1.5+ if unsupported)",
	)
	if err != nil {
		return nil, err
	}
	if !ack.Success {
		if ack.Error != "" {
			return nil, fmt.Errorf("%s", ack.Error)
		}
		return nil, fmt.Errorf("agent WARP registration failed")
	}
	if ack.Result == nil {
		return nil, fmt.Errorf("agent returned empty WARP registration result")
	}
	ack.Result.RegisteredBy = "agent"
	return ack.Result, nil
}

func (m *WSManager) ProbeNodeOutbounds(ctx context.Context, nodeID int64, proxyNames []string, testURL string, timeoutMs int) (map[string]protocol.ProxyDelayResult, error) {
	if len(proxyNames) == 0 {
		return map[string]protocol.ProxyDelayResult{}, nil
	}
	ack, err := callAgentRPC(
		ctx, m, nodeID, m.pendingDelay, protocol.MsgProxyDelay,
		protocol.ProxyDelayPayload{ProxyNames: proxyNames, TestURL: testURL, TimeoutMs: timeoutMs},
		"timed out waiting for agent outbound probe (upgrade agent if unsupported)",
	)
	if err != nil {
		return nil, err
	}
	if !ack.Success {
		if ack.Error != "" {
			return nil, fmt.Errorf("%s", ack.Error)
		}
		return nil, fmt.Errorf("agent outbound probe failed")
	}
	if ack.Results == nil {
		return map[string]protocol.ProxyDelayResult{}, nil
	}
	return ack.Results, nil
}

func (m *WSManager) GetNodeConnections(ctx context.Context, nodeID int64, limit int) (*protocol.ConnectionsSnapshotPayload, error) {
	ack, err := callAgentRPC(
		ctx, m, nodeID, m.pendingConns, protocol.MsgGetConnections,
		protocol.GetConnectionsPayload{Limit: limit},
		"timed out waiting for agent connections (upgrade agent if unsupported)",
	)
	if err != nil {
		return nil, err
	}
	if !ack.Success {
		if ack.Error != "" {
			return nil, fmt.Errorf("%s", ack.Error)
		}
		return nil, fmt.Errorf("agent connections snapshot failed")
	}
	if ack.Connections == nil {
		ack.Connections = []protocol.ConnectionItem{}
	}
	// Enrich inbound_user with Hub display name using lightweight Raw query.
	if m.store != nil && len(ack.Connections) > 0 {
		userDisplay := map[string]string{
			model.RelayUsername: "Relay",
		}
		if users, err := m.store.ListUsersRaw(); err == nil {
			for i := range users {
				dn := users[i].DisplayName()
				userDisplay[users[i].Username] = dn
				if users[i].UUID != "" {
					userDisplay[users[i].UUID] = dn
				}
			}
		}
		for i := range ack.Connections {
			iu := ack.Connections[i].InboundUser
			if iu == "" {
				continue
			}
			if dn, ok := userDisplay[iu]; ok {
				ack.Connections[i].Username = dn
			} else {
				ack.Connections[i].Username = iu
			}
		}
	}
	return &ack, nil
}

func (m *WSManager) CloseNodeConnection(ctx context.Context, nodeID int64, connID string, all bool) error {
	ack, err := callAgentRPC(
		ctx, m, nodeID, m.pendingClose, protocol.MsgCloseConnection,
		protocol.CloseConnectionPayload{ConnectionID: connID, All: all},
		"timed out waiting for agent close connection",
	)
	if err != nil {
		return err
	}
	if !ack.Success {
		if ack.Error != "" {
			return fmt.Errorf("%s", ack.Error)
		}
		return fmt.Errorf("failed to close connection")
	}
	return nil
}

func (m *WSManager) GetNodeKernelInfo(ctx context.Context, nodeID int64, ruleLimit int) (*protocol.KernelInfoPayload, error) {
	ack, err := callAgentRPC(
		ctx, m, nodeID, m.pendingKernel, protocol.MsgGetKernelInfo,
		protocol.GetKernelInfoPayload{RuleLimit: ruleLimit},
		"timed out waiting for agent kernel info (upgrade agent if unsupported)",
	)
	if err != nil {
		return nil, err
	}
	if !ack.Success {
		if ack.Error != "" {
			return nil, fmt.Errorf("%s", ack.Error)
		}
		return nil, fmt.Errorf("agent kernel info query failed")
	}
	if ack.Proxies == nil {
		ack.Proxies = []protocol.KernelProxyInfo{}
	}
	if ack.Rules == nil {
		ack.Rules = []protocol.KernelRuleInfo{}
	}
	if ack.RuleProviders == nil {
		ack.RuleProviders = []protocol.KernelRuleProviderInfo{}
	}
	return &ack, nil
}

func (m *WSManager) SubscribeNodeLogs(nodeID int64, level string) (<-chan protocol.LogEventPayload, func(), error) {
	if m == nil {
		return nil, nil, fmt.Errorf("agent websocket manager unavailable")
	}
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "debug", "info", "warning", "error":
		level = strings.ToLower(strings.TrimSpace(level))
	default:
		level = "info"
	}
	sessionID := crypto.RandomHex(8)
	ls := &logSession{
		nodeID: nodeID,
		ch:     make(chan protocol.LogEventPayload, 256),
	}

	m.mu.Lock()
	ac, online := m.conns[nodeID]
	if !online {
		m.mu.Unlock()
		return nil, nil, fmt.Errorf("node is offline")
	}
	activeForNode := 0
	for _, existing := range m.logSessions {
		if existing.nodeID == nodeID && !existing.closed {
			activeForNode++
		}
	}
	if activeForNode >= maxHubLogSessionsPerNode {
		m.mu.Unlock()
		return nil, nil, fmt.Errorf("too many concurrent log streams for this node")
	}
	m.logSessions[sessionID] = ls
	m.mu.Unlock()

	var once sync.Once
	unsubscribe := func() {
		once.Do(func() {
			m.mu.Lock()
			if cur, ok := m.logSessions[sessionID]; ok && cur == ls {
				delete(m.logSessions, sessionID)
			}
			if !ls.closed {
				ls.closed = true
				close(ls.ch)
			}
			curAC := m.conns[nodeID]
			m.mu.Unlock()
			if curAC != nil {
				if env, err := protocol.NewEnvelope(protocol.MsgLogUnsubscribe, "", protocol.LogUnsubscribePayload{SessionID: sessionID}); err == nil {
					_ = curAC.Send(env)
				}
			}
		})
	}

	env, err := protocol.NewEnvelope(protocol.MsgLogSubscribe, "", protocol.LogSubscribePayload{
		SessionID: sessionID,
		Level:     level,
	})
	if err != nil {
		unsubscribe()
		return nil, nil, err
	}
	if err := ac.Send(env); err != nil {
		unsubscribe()
		return nil, nil, fmt.Errorf("send log_subscribe to agent: %w", err)
	}
	return ls.ch, unsubscribe, nil
}
