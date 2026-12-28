package hub

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"github.com/mihob/mihob/internal/crypto"
	"github.com/mihob/mihob/internal/db"
	"github.com/mihob/mihob/internal/mihomogen"
	"github.com/mihob/mihob/internal/model"
	"github.com/mihob/mihob/internal/notify"
	"github.com/mihob/mihob/internal/protocol"
	"github.com/mihob/mihob/internal/relay"
)

type NodeRuntime struct {
	Online              bool
	MihomoRunning       bool
	MihomoVersion       string
	OS                  string
	Arch                string
	CPUPercent          float64
	MemUsed             uint64
	MemTotal            uint64
	MihomoMemUsed       uint64
	ActiveConnections   int
	UpRate              int64
	DownRate            int64
	NicUpRate           int64
	NicDownRate         int64
	UptimeSec           int64
	DetectedInterface   string
	AvailableInterfaces []string
	ConfigHash          string
	ConnectedAt         time.Time
}

type AgentConn struct {
	NodeID            int64
	Conn              *websocket.Conn
	sendCh            chan *protocol.Envelope
	trafficCh         chan protocol.TrafficReportPayload
	done              chan struct{}
	closeOnce         sync.Once
	runtime           NodeRuntime
	lastSeenPersisted time.Time
	lastPersistedVer  string
}

func newAgentConn(nodeID int64, conn *websocket.Conn, onTraffic func(int64, *protocol.TrafficReportPayload)) *AgentConn {
	ac := &AgentConn{
		NodeID:    nodeID,
		Conn:      conn,
		sendCh:    make(chan *protocol.Envelope, 64),
		trafficCh: make(chan protocol.TrafficReportPayload, 16),
		done:      make(chan struct{}),
		runtime: NodeRuntime{
			Online:      true,
			ConnectedAt: time.Now().UTC(),
		},
	}
	go ac.writeLoop()
	if onTraffic != nil {
		go ac.trafficLoop(onTraffic)
	}
	return ac
}

func (a *AgentConn) Close() {
	a.closeOnce.Do(func() {
		close(a.done)
		if a.Conn != nil {
			_ = a.Conn.Close()
		}
	})
}

func (a *AgentConn) writeLoop() {
	for {
		select {
		case <-a.done:
			return
		case env := <-a.sendCh:
			_ = a.Conn.SetWriteDeadline(time.Now().Add(15 * time.Second))
			if err := a.Conn.WriteJSON(env); err != nil {
				a.Close()
				return
			}
		}
	}
}

func (a *AgentConn) trafficLoop(onTraffic func(int64, *protocol.TrafficReportPayload)) {
	for {
		select {
		case <-a.done:
			return
		case rep := <-a.trafficCh:
			onTraffic(a.NodeID, &rep)
		}
	}
}

func (a *AgentConn) Send(env *protocol.Envelope) error {
	select {
	case <-a.done:
		return fmt.Errorf("agent connection closed")
	default:
	}
	select {
	case <-a.done:
		return fmt.Errorf("agent connection closed")
	case a.sendCh <- env:
		return nil
	default:
		return fmt.Errorf("agent send queue full")
	}
}

func (a *AgentConn) EnqueueTraffic(rep protocol.TrafficReportPayload) bool {
	select {
	case <-a.done:
		return false
	default:
	}
	select {
	case <-a.done:
		return false
	case a.trafficCh <- rep:
		return true
	default:
		slog.Warn("agent traffic queue full, dropping report", "node_id", a.NodeID)
		return false
	}
}

type logSession struct {
	nodeID int64
	ch     chan protocol.LogEventPayload
	closed bool
}

type WSManager struct {
	store         *db.Store
	notify        *notify.Service
	relay         *relay.Service
	failLimiter   *ipRateLimiter
	mu            sync.RWMutex
	conns         map[int64]*AgentConn
	pendingWARP   map[string]chan protocol.WARPRegisterAckPayload
	pendingDelay  map[string]chan protocol.ProxyDelayAckPayload
	pendingConns  map[string]chan protocol.ConnectionsSnapshotPayload
	pendingClose  map[string]chan protocol.CommandAckPayload
	pendingKernel map[string]chan protocol.KernelInfoPayload
	logSessions   map[string]*logSession
	pushLocksMu   sync.Mutex
	nodePushLocks map[int64]*sync.Mutex
	pushWg        sync.WaitGroup

	upgrader websocket.Upgrader
}

func NewWSManager(store *db.Store, notifySvc *notify.Service, relaySvc *relay.Service) *WSManager {
	if relaySvc == nil && store != nil {
		relaySvc = relay.NewService(store)
	}
	return &WSManager{
		store:         store,
		notify:        notifySvc,
		relay:         relaySvc,
		conns:         make(map[int64]*AgentConn),
		pendingWARP:   make(map[string]chan protocol.WARPRegisterAckPayload),
		pendingDelay:  make(map[string]chan protocol.ProxyDelayAckPayload),
		pendingConns:  make(map[string]chan protocol.ConnectionsSnapshotPayload),
		pendingClose:  make(map[string]chan protocol.CommandAckPayload),
		pendingKernel: make(map[string]chan protocol.KernelInfoPayload),
		logSessions:   make(map[string]*logSession),
		nodePushLocks: make(map[int64]*sync.Mutex),
		upgrader: websocket.Upgrader{
			ReadBufferSize:  16 * 1024,
			WriteBufferSize: 16 * 1024,
			CheckOrigin:     func(r *http.Request) bool { return true },
		},
	}
}

func (m *WSManager) nodePushLock(nodeID int64) *sync.Mutex {
	m.pushLocksMu.Lock()
	defer m.pushLocksMu.Unlock()
	lk, ok := m.nodePushLocks[nodeID]
	if !ok {
		lk = &sync.Mutex{}
		m.nodePushLocks[nodeID] = lk
	}
	return lk
}

func (m *WSManager) DeleteNodePushLock(nodeID int64) {
	m.pushLocksMu.Lock()
	delete(m.nodePushLocks, nodeID)
	m.pushLocksMu.Unlock()
}

func (m *WSManager) GetRuntime(nodeID int64) NodeRuntime {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if ac, ok := m.conns[nodeID]; ok {
		return ac.runtime
	}
	return NodeRuntime{}
}

func (m *WSManager) EnrichNode(n *model.Node) {
	rt := m.GetRuntime(n.ID)
	n.Online = rt.Online
	n.MihomoRunning = rt.MihomoRunning
	n.OS = rt.OS
	n.Arch = rt.Arch
	n.CPUPercent = rt.CPUPercent
	n.MemUsed = rt.MemUsed
	n.MemTotal = rt.MemTotal
	n.MihomoMemUsed = rt.MihomoMemUsed
	n.ActiveConnections = rt.ActiveConnections
	n.NicUpRate = rt.NicUpRate
	n.NicDownRate = rt.NicDownRate
	n.UptimeSec = rt.UptimeSec
	n.DetectedInterface = rt.DetectedInterface
	n.AvailableInterfaces = rt.AvailableInterfaces

	src := model.NormalizeTrafficSource(n.TrafficSource)
	billing := model.NormalizeTrafficBillingMode(n.TrafficBillingMode)
	if src == model.TrafficSourceInterface && rt.DetectedInterface != "" {
		n.UpRate = rt.NicUpRate
		n.DownRate = rt.NicDownRate
	} else if billing == model.TrafficBillingBidirectional {
		leg := rt.UpRate + rt.DownRate
		n.UpRate = leg
		n.DownRate = leg
	} else {
		n.UpRate = rt.UpRate
		n.DownRate = rt.DownRate
	}
	if rt.MihomoVersion != "" {
		n.MihomoVersion = rt.MihomoVersion
	}
}

const (
	agentReadTimeout         = 30 * time.Second
	hubWSReadLimit           = protocol.MaxHubWSReadBytes
	maxHubLogSessionsPerNode = 8
	maxConcurrentConfigPush  = 12
)

func (m *WSManager) DisconnectNode(nodeID int64) {
	m.mu.Lock()
	ac, ok := m.conns[nodeID]
	if ok {
		delete(m.conns, nodeID)
	}
	m.mu.Unlock()
	if ok && ac != nil {
		ac.Close()
	}
}

func (m *WSManager) CloseAll() {
	m.mu.Lock()
	conns := make([]*AgentConn, 0, len(m.conns))
	for id, ac := range m.conns {
		conns = append(conns, ac)
		delete(m.conns, id)
	}
	m.mu.Unlock()
	for _, ac := range conns {
		ac.Close()
	}
	done := make(chan struct{})
	go func() {
		m.pushWg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
	}
}

func (m *WSManager) HandleAgentWS(w http.ResponseWriter, r *http.Request) {
	ip := clientIPKey(r)
	if m.failLimiter != nil && m.failLimiter.IsLimited(ip, time.Now()) {
		http.Error(w, "too many failed auth attempts", http.StatusTooManyRequests)
		return
	}

	token := strings.TrimSpace(r.Header.Get("X-Node-Token"))
	if token == "" {
		if auth := r.Header.Get("Authorization"); strings.HasPrefix(auth, "Bearer ") {
			token = strings.TrimSpace(strings.TrimPrefix(auth, "Bearer "))
		}
	}
	if token == "" {
		if m.failLimiter != nil {
			m.failLimiter.Record(ip, time.Now())
		}
		http.Error(w, "missing node token", http.StatusUnauthorized)
		return
	}
	node, err := m.store.GetNodeByToken(token)
	if err != nil {
		if m.failLimiter != nil {
			m.failLimiter.Record(ip, time.Now())
		}
		http.Error(w, "invalid node token", http.StatusUnauthorized)
		return
	}

	conn, err := m.upgrader.Upgrade(w, r, nil)
	if err != nil {
		slog.Warn("ws upgrade error", "node_id", node.ID, "err", err)
		return
	}

	conn.SetReadLimit(hubWSReadLimit)
	ac := newAgentConn(node.ID, conn, m.processTrafficReport)

	m.mu.Lock()
	if old, exists := m.conns[node.ID]; exists {
		old.Close()
	}
	m.conns[node.ID] = ac
	m.mu.Unlock()

	slog.Info("agent connected", "node_id", node.ID, "node_name", node.Name, "remote", r.RemoteAddr)
	if err := m.store.TouchNodeSeen(node.ID, ""); err != nil {
		slog.Warn("touch node seen on connect failed", "node_id", node.ID, "err", err)
	} else {
		m.mu.Lock()
		ac.lastSeenPersisted = time.Now()
		m.mu.Unlock()
	}
	if m.notify != nil {
		m.notify.OnNodeConnected(node)
	}

	// Immediately push latest config upon connect
	m.pushWg.Go(func() {
		if err := m.PushConfigToNode(node.ID); err != nil {
			slog.Warn("initial push config failed", "node_id", node.ID, "err", err)
		}
	})

	defer func() {
		wasActive := false
		var lastVer string
		m.mu.Lock()
		if cur, ok := m.conns[node.ID]; ok && cur == ac {
			delete(m.conns, node.ID)
			wasActive = true
		}
		for sid, ls := range m.logSessions {
			if ls.nodeID == node.ID {
				delete(m.logSessions, sid)
				if !ls.closed {
					ls.closed = true
					close(ls.ch)
				}
			}
		}
		lastVer = ac.runtime.MihomoVersion
		m.mu.Unlock()
		ac.Close()
		if err := m.store.TouchNodeSeen(node.ID, lastVer); err != nil {
			slog.Warn("touch node seen on disconnect failed", "node_id", node.ID, "err", err)
		}
		slog.Info("agent disconnected", "node_id", node.ID, "node_name", node.Name)
		if wasActive && m.notify != nil {
			m.notify.OnNodeDisconnected(node)
		}
	}()

	conn.SetPongHandler(func(string) error {
		return conn.SetReadDeadline(time.Now().Add(agentReadTimeout))
	})

	for {
		_ = conn.SetReadDeadline(time.Now().Add(agentReadTimeout))
		var env protocol.Envelope
		if err := conn.ReadJSON(&env); err != nil {
			return
		}
		m.handleMessage(ac, &env)
	}
}

func (m *WSManager) handleMessage(ac *AgentConn, env *protocol.Envelope) {
	switch env.Type {
	case protocol.MsgPing:
		if pong, err := protocol.NewEnvelope(protocol.MsgPong, env.RequestID, nil); err == nil {
			if sendErr := ac.Send(pong); sendErr != nil {
				slog.Warn("send pong failed", "node_id", ac.NodeID, "err", sendErr)
			}
		}

	case protocol.MsgHello:
		var p protocol.HelloPayload
		if err := json.Unmarshal(env.Payload, &p); err != nil {
			slog.Warn("unmarshal hello failed", "node_id", ac.NodeID, "err", err)
			return
		}
		m.mu.Lock()
		ac.runtime.MihomoVersion = p.MihomoVersion
		ac.runtime.OS = p.OS
		ac.runtime.Arch = p.Arch
		m.mu.Unlock()
		if err := m.store.UpdateNodeAgentInfo(ac.NodeID, p.AgentVersion, p.MihomoVersion); err != nil {
			slog.Warn("update node agent info failed", "node_id", ac.NodeID, "err", err)
		}

	case protocol.MsgHeartbeat:
		var p protocol.HeartbeatPayload
		if err := json.Unmarshal(env.Payload, &p); err != nil {
			slog.Warn("unmarshal heartbeat failed", "node_id", ac.NodeID, "err", err)
			return
		}
		m.mu.Lock()
		ac.runtime.MihomoRunning = p.MihomoRunning
		ac.runtime.MihomoVersion = p.MihomoVersion
		ac.runtime.CPUPercent = p.CPUPercent
		ac.runtime.MemUsed = p.MemUsed
		ac.runtime.MemTotal = p.MemTotal
		ac.runtime.MihomoMemUsed = p.MihomoMemUsed
		ac.runtime.ActiveConnections = p.ActiveConnections
		ac.runtime.UpRate = p.UpRate
		ac.runtime.DownRate = p.DownRate
		ac.runtime.NicUpRate = p.NicUpRate
		ac.runtime.NicDownRate = p.NicDownRate
		ac.runtime.UptimeSec = p.UptimeSec
		ac.runtime.DetectedInterface = p.NicName
		ac.runtime.AvailableInterfaces = p.AvailableInterfaces
		ac.runtime.ConfigHash = p.ConfigHash
		shouldPersist := time.Since(ac.lastSeenPersisted) >= 60*time.Second ||
			(p.MihomoVersion != "" && p.MihomoVersion != ac.lastPersistedVer)
		if shouldPersist {
			ac.lastSeenPersisted = time.Now()
			if p.MihomoVersion != "" {
				ac.lastPersistedVer = p.MihomoVersion
			}
		}
		m.mu.Unlock()
		if shouldPersist {
			if err := m.store.TouchNodeSeen(ac.NodeID, p.MihomoVersion); err != nil {
				slog.Warn("touch node seen failed", "node_id", ac.NodeID, "err", err)
			}
		}

	case protocol.MsgConfigAck:
		var p protocol.ConfigAckPayload
		if err := json.Unmarshal(env.Payload, &p); err != nil {
			slog.Warn("unmarshal config_ack failed", "node_id", ac.NodeID, "err", err)
			return
		}
		if p.Success {
			if err := m.store.UpdateNodeConfigStatus(ac.NodeID, p.ConfigHash, "synced", ""); err != nil {
				slog.Warn("update node config synced failed", "node_id", ac.NodeID, "err", err)
			}
		} else {
			if err := m.store.UpdateNodeConfigStatus(ac.NodeID, p.ConfigHash, "error", p.Error); err != nil {
				slog.Warn("update node config error failed", "node_id", ac.NodeID, "err", err)
			}
			if m.notify != nil {
				if n, err := m.store.GetNode(ac.NodeID); err == nil {
					m.notify.NotifyNodeConfigError(n, p.Error)
				}
			}
		}

	case protocol.MsgTrafficReport:
		var p protocol.TrafficReportPayload
		if err := json.Unmarshal(env.Payload, &p); err != nil {
			slog.Warn("unmarshal traffic_report failed", "node_id", ac.NodeID, "err", err)
			return
		}
		ac.EnqueueTraffic(p)

	case protocol.MsgWARPRegisterAck:
		deliverRPCAck(m, m.pendingWARP, env, ac.NodeID)
	case protocol.MsgProxyDelayAck:
		deliverRPCAck(m, m.pendingDelay, env, ac.NodeID)
	case protocol.MsgGetConnectionsAck:
		deliverRPCAck(m, m.pendingConns, env, ac.NodeID)
	case protocol.MsgCloseConnectionAck:
		deliverRPCAck(m, m.pendingClose, env, ac.NodeID)
	case protocol.MsgGetKernelInfoAck:
		deliverRPCAck(m, m.pendingKernel, env, ac.NodeID)

	case protocol.MsgLogEvent:
		var p protocol.LogEventPayload
		if err := json.Unmarshal(env.Payload, &p); err == nil && p.SessionID != "" {
			m.mu.RLock()
			ls, ok := m.logSessions[p.SessionID]
			if ok && !ls.closed && ls.nodeID == ac.NodeID {
				select {
				case ls.ch <- p:
				default:
				}
			}
			m.mu.RUnlock()
		}
	}
}

func (m *WSManager) BuildTopologyEdgesOnly() (*mihomogen.ClusterRelayGraph, error) {
	allNodes, err := m.store.ListNodes()
	if err != nil {
		return nil, err
	}
	allInbounds, err := m.store.ListAllInbounds()
	if err != nil {
		return nil, err
	}
	allPools, err := m.store.ListRelayPools()
	if err != nil {
		return nil, err
	}
	allRoutes, err := m.store.ListRelayRoutes()
	if err != nil {
		return nil, err
	}
	serverTemplates, _ := m.store.ListTemplatesByKind(model.TemplateKindServer)
	tmplByID := make(map[int64]string, len(serverTemplates))
	defaultServerYAML := db.DefaultServerMihomoTemplate
	for i := range serverTemplates {
		tmplByID[serverTemplates[i].ID] = serverTemplates[i].Content
		if serverTemplates[i].IsDefault {
			defaultServerYAML = serverTemplates[i].Content
		}
	}
	if len(serverTemplates) > 0 && defaultServerYAML == db.DefaultServerMihomoTemplate {
		defaultServerYAML = serverTemplates[0].Content
	}
	resolveTmpl := func(n *model.Node) string {
		if n.ServerTemplateID != nil {
			if c, ok := tmplByID[*n.ServerTemplateID]; ok {
				return c
			}
		}
		return defaultServerYAML
	}
	graph := mihomogen.BuildClusterRelayGraph(allNodes, allInbounds, allPools, allRoutes, resolveTmpl)
	return graph, nil
}

func (m *WSManager) buildServerGenOptionsAndExtras() (
	*mihomogen.ServerGenOptions,
	*mihomogen.ClusterRelayGraph,
	map[int64]string,
	string,
	bool,
	error,
) {
	allNodes, err := m.store.ListNodes()
	if err != nil {
		return nil, nil, nil, "", false, err
	}
	allInbounds, err := m.store.ListAllInbounds()
	if err != nil {
		return nil, nil, nil, "", false, err
	}
	allPools, err := m.store.ListRelayPools()
	if err != nil {
		return nil, nil, nil, "", false, err
	}
	allProviders, err := m.store.ListRelayProvidersRaw()
	if err != nil {
		return nil, nil, nil, "", false, err
	}
	allRoutes, err := m.store.ListRelayRoutes()
	if err != nil {
		return nil, nil, nil, "", false, err
	}
	relayUser, err := m.store.GetOrCreateRelayUser()
	if err != nil {
		return nil, nil, nil, "", false, err
	}
	serverTemplates, _ := m.store.ListTemplatesByKind(model.TemplateKindServer)
	tmplByID := make(map[int64]string, len(serverTemplates))
	defaultServerYAML := db.DefaultServerMihomoTemplate
	for i := range serverTemplates {
		tmplByID[serverTemplates[i].ID] = serverTemplates[i].Content
		if serverTemplates[i].IsDefault {
			defaultServerYAML = serverTemplates[i].Content
		}
	}
	if len(serverTemplates) > 0 && defaultServerYAML == db.DefaultServerMihomoTemplate {
		defaultServerYAML = serverTemplates[0].Content
	}

	resolveTmpl := func(n *model.Node) string {
		if n.ServerTemplateID != nil {
			if c, ok := tmplByID[*n.ServerTemplateID]; ok {
				return c
			}
		}
		return defaultServerYAML
	}

	ruleSets, _ := m.store.ListRuleSets()
	var hubPublicURL string
	domainStatsEnabled := false
	if st, stErr := m.store.GetSystemSettings(); stErr == nil && st != nil {
		hubPublicURL = strings.TrimRight(strings.TrimSpace(st.HubPublicURL), "/")
		domainStatsEnabled = st.DomainStatsEnabled
	}

	graph := mihomogen.BuildClusterRelayGraph(allNodes, allInbounds, allPools, allRoutes, resolveTmpl)
	opts := &mihomogen.ServerGenOptions{
		AllNodes:          allNodes,
		AllInbounds:       allInbounds,
		AllRelayPools:     allPools,
		AllRelayProviders: allProviders,
		AllRelayRoutes:    allRoutes,
		RuleSets:          ruleSets,
		HubPublicURL:      hubPublicURL,
		RelayUser:         relayUser,
		RelayInboundIDs:   graph.RelayInboundIDs,
	}
	return opts, graph, tmplByID, defaultServerYAML, domainStatsEnabled, nil
}

func (m *WSManager) BuildServerGenOptions() (*mihomogen.ServerGenOptions, *mihomogen.ClusterRelayGraph, error) {
	opts, graph, _, _, _, err := m.buildServerGenOptionsAndExtras()
	return opts, graph, err
}

func resolveServerTemplateYAML(store *db.Store, templateID *int64) string {
	if templateID != nil {
		if t, err := store.GetTemplate(*templateID); err == nil && t.Kind == model.TemplateKindServer {
			return t.Content
		}
	}
	if t, err := store.GetDefaultServerTemplate(); err == nil {
		return t.Content
	}
	return db.DefaultServerMihomoTemplate
}

type pushBatchSnapshot struct {
	opts               *mihomogen.ServerGenOptions
	graph              *mihomogen.ClusterRelayGraph
	nodeByID           map[int64]*model.Node
	inboundsByNode     map[int64][]model.Inbound
	users              []model.User
	certsMap           map[int64]*model.Certificate
	tmplByID           map[int64]string
	defaultServerYAML  string
	domainStatsEnabled bool
}

func (m *WSManager) buildPushSnapshot() (*pushBatchSnapshot, error) {
	opts, graph, tmplByID, defaultServerYAML, domainStatsEnabled, err := m.buildServerGenOptionsAndExtras()
	if err != nil {
		return nil, err
	}
	certsList, err := m.store.ListCertificates()
	if err != nil {
		return nil, err
	}
	certsMap := make(map[int64]*model.Certificate, len(certsList))
	for i := range certsList {
		certsMap[certsList[i].ID] = &certsList[i]
	}
	users, err := m.store.ListUsersRaw()
	if err != nil {
		return nil, err
	}
	nodeByID := make(map[int64]*model.Node, len(opts.AllNodes))
	for i := range opts.AllNodes {
		nodeByID[opts.AllNodes[i].ID] = &opts.AllNodes[i]
	}
	inboundsByNode := make(map[int64][]model.Inbound, len(opts.AllNodes))
	for i := range opts.AllInbounds {
		inb := opts.AllInbounds[i]
		inboundsByNode[inb.NodeID] = append(inboundsByNode[inb.NodeID], inb)
	}
	return &pushBatchSnapshot{
		opts:               opts,
		graph:              graph,
		nodeByID:           nodeByID,
		inboundsByNode:     inboundsByNode,
		users:              users,
		certsMap:           certsMap,
		tmplByID:           tmplByID,
		defaultServerYAML:  defaultServerYAML,
		domainStatsEnabled: domainStatsEnabled,
	}, nil
}

func (s *pushBatchSnapshot) templateFor(templateID *int64) string {
	if templateID != nil {
		if c, ok := s.tmplByID[*templateID]; ok {
			return c
		}
	}
	return s.defaultServerYAML
}

func (m *WSManager) pushConfigToNodeWithSnapshot(nodeID int64, snap *pushBatchSnapshot) error {
	lk := m.nodePushLock(nodeID)
	lk.Lock()
	defer lk.Unlock()

	node := snap.nodeByID[nodeID]
	if node == nil {
		return fmt.Errorf("node %d not found", nodeID)
	}
	inbounds := snap.inboundsByNode[nodeID]
	serverTemplateYAML := snap.templateFor(node.ServerTemplateID)
	bundle, err := mihomogen.GenerateServerConfig(node, inbounds, snap.users, snap.certsMap, serverTemplateYAML, snap.opts, time.Now().UTC())
	if err != nil {
		_ = m.store.UpdateNodeConfigStatus(nodeID, "", "error", err.Error())
		return err
	}

	m.mu.RLock()
	ac, online := m.conns[nodeID]
	m.mu.RUnlock()
	if !online {
		_ = m.store.UpdateNodeConfigStatus(nodeID, bundle.ConfigHash, "pending", "")
		return nil
	}

	env, err := protocol.NewEnvelope(protocol.MsgPushConfig, crypto.RandomHex(6), protocol.PushConfigPayload{
		ConfigYAML:         bundle.ConfigYAML,
		ConfigHash:         bundle.ConfigHash,
		Certs:              bundle.Certs,
		TrafficInterface:   node.TrafficInterface,
		DomainStatsEnabled: snap.domainStatsEnabled,
	})
	if err != nil {
		return err
	}
	if err := ac.Send(env); err != nil {
		return fmt.Errorf("send push_config: %w", err)
	}
	return nil
}

func (m *WSManager) PushConfigToNode(nodeID int64) error {
	snap, err := m.buildPushSnapshot()
	if err != nil {
		return err
	}
	return m.pushConfigToNodeWithSnapshot(nodeID, snap)
}

func (m *WSManager) PushConfigToNodes(nodeIDs []int64) {
	if len(nodeIDs) == 0 {
		return
	}
	snap, err := m.buildPushSnapshot()
	if err != nil {
		slog.Warn("build push snapshot failed", "err", err)
		return
	}
	expanded := make([]int64, 0, len(nodeIDs)*2)
	expanded = append(expanded, nodeIDs...)
	if snap.graph != nil {
		for _, nid := range nodeIDs {
			expanded = append(expanded, snap.graph.ReferrersByNode[nid]...)
			expanded = append(expanded, snap.graph.TargetsByNode[nid]...)
		}
	}

	seen := map[int64]struct{}{}
	unique := make([]int64, 0, len(expanded))
	for _, nid := range expanded {
		if _, ok := seen[nid]; ok {
			continue
		}
		if snap.nodeByID[nid] == nil {
			continue
		}
		seen[nid] = struct{}{}
		unique = append(unique, nid)
	}
	if len(unique) == 0 {
		return
	}

	sem := make(chan struct{}, maxConcurrentConfigPush)
	for _, nid := range unique {
		m.pushWg.Add(1)
		go func(id int64) {
			defer m.pushWg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			if err := m.pushConfigToNodeWithSnapshot(id, snap); err != nil {
				slog.Warn("push config to node failed", "node_id", id, "err", err)
			}
		}(nid)
	}
}

func (m *WSManager) KickUsersOnNode(nodeID int64, identifiers []string) error {
	if len(identifiers) == 0 {
		return nil
	}
	m.mu.RLock()
	ac, online := m.conns[nodeID]
	m.mu.RUnlock()
	if !online {
		return nil
	}
	env, err := protocol.NewEnvelope(protocol.MsgKickUser, crypto.RandomHex(6), protocol.KickUserPayload{
		Identifiers: identifiers,
	})
	if err != nil {
		return err
	}
	return ac.Send(env)
}

func (m *WSManager) RestartNodeMihomo(nodeID int64) error {
	m.mu.RLock()
	ac, online := m.conns[nodeID]
	m.mu.RUnlock()
	if !online {
		return fmt.Errorf("node is offline")
	}
	env, err := protocol.NewEnvelope(protocol.MsgRestartMihomo, crypto.RandomHex(6), nil)
	if err != nil {
		return err
	}
	return ac.Send(env)
}

func (m *WSManager) IsNodeOnline(nodeID int64) bool {
	if m == nil {
		return false
	}
	m.mu.RLock()
	_, ok := m.conns[nodeID]
	m.mu.RUnlock()
	return ok
}
