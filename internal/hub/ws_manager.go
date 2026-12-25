package hub

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"math"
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
	"github.com/mihob/mihob/internal/warp"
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
	done              chan struct{}
	closeOnce         sync.Once
	runtime           NodeRuntime
	lastSeenPersisted time.Time
	lastPersistedVer  string
}

func newAgentConn(nodeID int64, conn *websocket.Conn) *AgentConn {
	ac := &AgentConn{
		NodeID: nodeID,
		Conn:   conn,
		sendCh: make(chan *protocol.Envelope, 64),
		done:   make(chan struct{}),
		runtime: NodeRuntime{
			Online:      true,
			ConnectedAt: time.Now().UTC(),
		},
	}
	go ac.writeLoop()
	return ac
}

func (a *AgentConn) Close() {
	a.closeOnce.Do(func() {
		close(a.done)
		_ = a.Conn.Close()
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

type logSession struct {
	nodeID int64
	ch     chan protocol.LogEventPayload
	closed bool
}

type WSManager struct {
	store         *db.Store
	notify        *notify.Service
	relay         *relay.Service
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
	agentReadTimeout = 30 * time.Second
	hubWSReadLimit   = 2 * 1024 * 1024 // 2 MiB max frame from agent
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
}

func (m *WSManager) HandleAgentWS(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimSpace(r.Header.Get("X-Node-Token"))
	if token == "" {
		if auth := r.Header.Get("Authorization"); strings.HasPrefix(auth, "Bearer ") {
			token = strings.TrimSpace(strings.TrimPrefix(auth, "Bearer "))
		}
	}
	if token == "" {
		http.Error(w, "missing node token", http.StatusUnauthorized)
		return
	}
	node, err := m.store.GetNodeByToken(token)
	if err != nil {
		http.Error(w, "invalid node token", http.StatusUnauthorized)
		return
	}

	conn, err := m.upgrader.Upgrade(w, r, nil)
	if err != nil {
		log.Printf("[ws] upgrade error for node %d: %v", node.ID, err)
		return
	}

	conn.SetReadLimit(hubWSReadLimit)
	ac := newAgentConn(node.ID, conn)

	m.mu.Lock()
	if old, exists := m.conns[node.ID]; exists {
		old.Close()
	}
	m.conns[node.ID] = ac
	m.mu.Unlock()

	log.Printf("[ws] node #%d (%s) connected from %s", node.ID, node.Name, r.RemoteAddr)
	if err := m.store.TouchNodeSeen(node.ID, ""); err != nil {
		log.Printf("[ws] touch node #%d seen on connect failed: %v", node.ID, err)
	} else {
		m.mu.Lock()
		ac.lastSeenPersisted = time.Now()
		m.mu.Unlock()
	}
	if m.notify != nil {
		m.notify.OnNodeConnected(node)
	}

	// Immediately push latest config upon connect
	go func() {
		if err := m.PushConfigToNode(node.ID); err != nil {
			log.Printf("[ws] initial push config to node %d failed: %v", node.ID, err)
		}
	}()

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
		_ = m.store.TouchNodeSeen(node.ID, lastVer)
		log.Printf("[ws] node #%d (%s) disconnected", node.ID, node.Name)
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
			_ = ac.Send(pong)
		}

	case protocol.MsgHello:
		var p protocol.HelloPayload
		if err := json.Unmarshal(env.Payload, &p); err == nil {
			m.mu.Lock()
			ac.runtime.MihomoVersion = p.MihomoVersion
			ac.runtime.OS = p.OS
			ac.runtime.Arch = p.Arch
			m.mu.Unlock()
			_ = m.store.UpdateNodeAgentInfo(ac.NodeID, p.AgentVersion, p.MihomoVersion)
		}

	case protocol.MsgHeartbeat:
		var p protocol.HeartbeatPayload
		if err := json.Unmarshal(env.Payload, &p); err == nil {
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
					log.Printf("[ws] touch node #%d seen failed: %v", ac.NodeID, err)
				}
			}
		}

	case protocol.MsgConfigAck:
		var p protocol.ConfigAckPayload
		if err := json.Unmarshal(env.Payload, &p); err == nil {
			if p.Success {
				_ = m.store.UpdateNodeConfigStatus(ac.NodeID, p.ConfigHash, "synced", "")
			} else {
				_ = m.store.UpdateNodeConfigStatus(ac.NodeID, p.ConfigHash, "error", p.Error)
				if m.notify != nil {
					if n, err := m.store.GetNode(ac.NodeID); err == nil {
						m.notify.NotifyNodeConfigError(n, p.Error)
					}
				}
			}
		}

	case protocol.MsgTrafficReport:
		var p protocol.TrafficReportPayload
		if err := json.Unmarshal(env.Payload, &p); err == nil {
			m.processTrafficReport(ac.NodeID, &p)
		}

	case protocol.MsgWARPRegisterAck:
		var p protocol.WARPRegisterAckPayload
		if err := json.Unmarshal(env.Payload, &p); err == nil && env.RequestID != "" {
			m.mu.Lock()
			ch, ok := m.pendingWARP[env.RequestID]
			if ok {
				delete(m.pendingWARP, env.RequestID)
			}
			m.mu.Unlock()
			if ok {
				select {
				case ch <- p:
				default:
				}
			}
		}

	case protocol.MsgProxyDelayAck:
		var p protocol.ProxyDelayAckPayload
		if err := json.Unmarshal(env.Payload, &p); err == nil && env.RequestID != "" {
			m.mu.Lock()
			ch, ok := m.pendingDelay[env.RequestID]
			if ok {
				delete(m.pendingDelay, env.RequestID)
			}
			m.mu.Unlock()
			if ok {
				select {
				case ch <- p:
				default:
				}
			}
		}

	case protocol.MsgGetConnectionsAck:
		var p protocol.ConnectionsSnapshotPayload
		if err := json.Unmarshal(env.Payload, &p); err == nil && env.RequestID != "" {
			m.mu.Lock()
			ch, ok := m.pendingConns[env.RequestID]
			if ok {
				delete(m.pendingConns, env.RequestID)
			}
			m.mu.Unlock()
			if ok {
				select {
				case ch <- p:
				default:
				}
			}
		}

	case protocol.MsgCloseConnectionAck:
		var p protocol.CommandAckPayload
		if err := json.Unmarshal(env.Payload, &p); err == nil && env.RequestID != "" {
			m.mu.Lock()
			ch, ok := m.pendingClose[env.RequestID]
			if ok {
				delete(m.pendingClose, env.RequestID)
			}
			m.mu.Unlock()
			if ok {
				select {
				case ch <- p:
				default:
				}
			}
		}

	case protocol.MsgGetKernelInfoAck:
		var p protocol.KernelInfoPayload
		if err := json.Unmarshal(env.Payload, &p); err == nil && env.RequestID != "" {
			m.mu.Lock()
			ch, ok := m.pendingKernel[env.RequestID]
			if ok {
				delete(m.pendingKernel, env.RequestID)
			}
			m.mu.Unlock()
			if ok {
				select {
				case ch <- p:
				default:
				}
			}
		}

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

func (m *WSManager) processTrafficReport(nodeID int64, report *protocol.TrafficReportPayload) {
	node, err := m.store.GetNode(nodeID)
	if err != nil {
		return
	}
	wasNodeExceeded := node.IsQuotaExceeded()

	nodeUp, nodeDown, nodeUsedDelta := computeNodeTrafficDelta(node, report)
	now := time.Now().UTC()
	batch := db.TrafficReportBatch{
		NodeID:        nodeID,
		NodeUpload:    nodeUp,
		NodeDownload:  nodeDown,
		NodeUsedDelta: nodeUsedDelta,
		Now:           now,
	}

	mult := node.TrafficMultiplier
	if mult <= 0 {
		mult = 1.0
	}

	var kickIdentifiers []string
	affectedNodes := map[int64]struct{}{}

	inboundByName := map[string]*model.Inbound{}
	if ins, err := m.store.ListInboundsByNode(nodeID); err == nil {
		for i := range ins {
			inboundByName[ins[i].Name] = &ins[i]
		}
	}

	var inboundMultiplierOverride map[string]float64
	if m.relay != nil {
		var relayNodesToSync []int64
		inboundMultiplierOverride, relayNodesToSync = m.relay.ApplyTraffic(nodeID, report, inboundByName, now)
		for _, nid := range relayNodesToSync {
			affectedNodes[nid] = struct{}{}
		}
	}

	var exhaustedUsers []*model.User
	for _, uDelta := range report.Users {
		if uDelta.InboundUser == "" || (uDelta.Upload <= 0 && uDelta.Download <= 0) {
			continue
		}
		if uDelta.InboundUser == model.RelayUsername {
			continue
		}
		if inb := inboundByName[uDelta.InboundName]; inb != nil && inb.Protocol != "" {
			batch.Protocols = append(batch.Protocols, db.ProtocolTrafficDelta{
				Protocol: inb.Protocol,
				Upload:   uDelta.Upload,
				Download: uDelta.Download,
			})
		}
		user, err := m.store.GetUserByIdentifier(uDelta.InboundUser)
		if err != nil {
			continue
		}
		effectiveMult := mult
		if override, ok := inboundMultiplierOverride[uDelta.InboundName]; ok && override > 0 {
			effectiveMult = override
		}
		wasActive := user.IsActive(now)
		scaledUp := int64(math.Round(float64(uDelta.Upload) * effectiveMult))
		scaledDown := int64(math.Round(float64(uDelta.Download) * effectiveMult))
		batch.Users = append(batch.Users, db.UserTrafficDelta{
			UserID:   user.ID,
			Upload:   scaledUp,
			Download: scaledDown,
		})

		// Re-check quota immediately
		user.TrafficUsed += scaledUp + scaledDown
		if wasActive && !user.IsActive(now) {
			kickIdentifiers = append(kickIdentifiers, user.Username, user.UUID)
			if user.TrafficLimit > 0 && user.TrafficUsed >= user.TrafficLimit {
				exhaustedUsers = append(exhaustedUsers, user)
			}
			fullUser, err := m.store.GetUser(user.ID)
			if err == nil {
				for _, nid := range fullUser.NodeIDs {
					affectedNodes[nid] = struct{}{}
				}
			} else {
				affectedNodes[nodeID] = struct{}{}
			}
		}
	}

	// Record root-domain traffic when globally enabled
	if len(report.Domains) > 0 {
		if st, stErr := m.store.GetSystemSettings(); stErr == nil && st != nil && st.DomainStatsEnabled {
			userIDCache := make(map[string]int64)
			type aggKey struct {
				userID int64
				domain string
			}
			agg := make(map[aggKey][2]int64, len(report.Domains))
			for _, d := range report.Domains {
				if d.Domain == "" || (d.Upload <= 0 && d.Download <= 0) {
					continue
				}
				if d.InboundUser == model.RelayUsername {
					continue
				}
				var uid int64
				if d.InboundUser != "" {
					if cached, ok := userIDCache[d.InboundUser]; ok {
						uid = cached
					} else if u, uErr := m.store.GetUserByIdentifier(d.InboundUser); uErr == nil && u != nil {
						uid = u.ID
						userIDCache[d.InboundUser] = uid
					} else {
						userIDCache[d.InboundUser] = 0
					}
				}
				k := aggKey{userID: uid, domain: d.Domain}
				cur := agg[k]
				cur[0] += d.Upload
				cur[1] += d.Download
				agg[k] = cur
			}
			if len(agg) > 0 {
				entries := make([]db.DomainTrafficEntry, 0, len(agg))
				for k, v := range agg {
					entries = append(entries, db.DomainTrafficEntry{
						UserID:   k.userID,
						Domain:   k.domain,
						Upload:   v[0],
						Download: v[1],
					})
				}
				batch.Domains = entries
			}
		}
	}

	if err := m.store.ApplyTrafficReportBatch(&batch); err != nil {
		log.Printf("[ws] apply traffic batch for node #%d failed: %v", nodeID, err)
	}

	if m.notify != nil {
		for _, u := range exhaustedUsers {
			m.notify.NotifyUserExhausted(u)
		}
	}

	// Re-check node quota
	prevNodeUsed := node.TrafficUsed
	node.TrafficUsed += nodeUsedDelta
	if m.notify != nil && nodeUsedDelta > 0 {
		m.notify.NotifyNodeTrafficThreshold(node, prevNodeUsed, node.TrafficUsed)
	}
	if !wasNodeExceeded && node.IsQuotaExceeded() {
		log.Printf("[quota] node #%d (%s) reached traffic limit, disabling listeners", node.ID, node.Name)
		affectedNodes[nodeID] = struct{}{}
	}

	if len(affectedNodes) > 0 {
		ids := make([]int64, 0, len(affectedNodes))
		for nid := range affectedNodes {
			ids = append(ids, nid)
		}
		m.PushConfigToNodes(ids)
		if len(kickIdentifiers) > 0 {
			for _, nid := range ids {
				_ = m.KickUsersOnNode(nid, kickIdentifiers)
			}
		}
	}
}

func (m *WSManager) BuildServerGenOptions() (*mihomogen.ServerGenOptions, *mihomogen.ClusterRelayGraph, error) {
	allNodes, err := m.store.ListNodes()
	if err != nil {
		return nil, nil, err
	}
	allInbounds, err := m.store.ListAllInbounds()
	if err != nil {
		return nil, nil, err
	}
	allPools, err := m.store.ListRelayPools()
	if err != nil {
		return nil, nil, err
	}
	allProviders, err := m.store.ListRelayProvidersRaw()
	if err != nil {
		return nil, nil, err
	}
	allRoutes, err := m.store.ListRelayRoutes()
	if err != nil {
		return nil, nil, err
	}
	relayUser, err := m.store.GetOrCreateRelayUser()
	if err != nil {
		return nil, nil, err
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
	if st, stErr := m.store.GetSystemSettings(); stErr == nil && st != nil {
		hubPublicURL = strings.TrimRight(strings.TrimSpace(st.HubPublicURL), "/")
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
	return opts, graph, nil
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
	certsMap           map[int64]*model.Certificate
	tmplByID           map[int64]string
	defaultServerYAML  string
	domainStatsEnabled bool
}

func (m *WSManager) buildPushSnapshot() (*pushBatchSnapshot, error) {
	opts, graph, err := m.BuildServerGenOptions()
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
	domainStatsEnabled := false
	if st, stErr := m.store.GetSystemSettings(); stErr == nil && st != nil {
		domainStatsEnabled = st.DomainStatsEnabled
	}
	return &pushBatchSnapshot{
		opts:               opts,
		graph:              graph,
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

	node, err := m.store.GetNode(nodeID)
	if err != nil {
		return err
	}
	inbounds, err := m.store.ListInboundsByNode(nodeID)
	if err != nil {
		return err
	}
	users, err := m.store.ListUsersByNode(nodeID)
	if err != nil {
		return err
	}

	serverTemplateYAML := snap.templateFor(node.ServerTemplateID)
	bundle, err := mihomogen.GenerateServerConfig(node, inbounds, users, snap.certsMap, serverTemplateYAML, snap.opts, time.Now().UTC())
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
		log.Printf("[ws] build push snapshot failed: %v", err)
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
	for _, nid := range expanded {
		if _, ok := seen[nid]; ok {
			continue
		}
		seen[nid] = struct{}{}
		go func(id int64) {
			if err := m.pushConfigToNodeWithSnapshot(id, snap); err != nil {
				log.Printf("[ws] push config to node %d failed: %v", id, err)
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

func computeNodeTrafficDelta(node *model.Node, report *protocol.TrafficReportPayload) (up, down, usedDelta int64) {
	if node == nil || report == nil {
		return 0, 0, 0
	}
	if model.NormalizeTrafficSource(node.TrafficSource) == model.TrafficSourceInterface && report.NicAvailable {
		return node.ComputeNICDelta(report.NicUpload, report.NicDownload)
	}
	return node.ComputeMihomoDelta(report.NodeUpload, report.NodeDownload)
}

func (m *WSManager) RegisterWARPOnNode(ctx context.Context, nodeID int64, protocolName, license, jwt string) (*warp.Result, error) {
	if m == nil {
		return nil, fmt.Errorf("agent websocket manager unavailable")
	}
	reqID := crypto.RandomHex(8)
	ch := make(chan protocol.WARPRegisterAckPayload, 1)

	m.mu.Lock()
	ac, online := m.conns[nodeID]
	if !online {
		m.mu.Unlock()
		return nil, fmt.Errorf("node is offline")
	}
	m.pendingWARP[reqID] = ch
	m.mu.Unlock()

	defer func() {
		m.mu.Lock()
		delete(m.pendingWARP, reqID)
		m.mu.Unlock()
	}()

	env, err := protocol.NewEnvelope(protocol.MsgWARPRegister, reqID, protocol.WARPRegisterPayload{
		Protocol: protocolName,
		License:  license,
		JWT:      jwt,
	})
	if err != nil {
		return nil, err
	}
	if err := ac.Send(env); err != nil {
		return nil, fmt.Errorf("send warp_register to agent: %w", err)
	}

	select {
	case ack := <-ch:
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
	case <-ctx.Done():
		return nil, fmt.Errorf("timed out waiting for agent WARP registration (upgrade agent to v1.5+ if unsupported)")
	}
}

func (m *WSManager) ProbeNodeOutbounds(ctx context.Context, nodeID int64, proxyNames []string, testURL string, timeoutMs int) (map[string]protocol.ProxyDelayResult, error) {
	if m == nil {
		return nil, fmt.Errorf("agent websocket manager unavailable")
	}
	if len(proxyNames) == 0 {
		return map[string]protocol.ProxyDelayResult{}, nil
	}
	reqID := crypto.RandomHex(8)
	ch := make(chan protocol.ProxyDelayAckPayload, 1)

	m.mu.Lock()
	ac, online := m.conns[nodeID]
	if !online {
		m.mu.Unlock()
		return nil, fmt.Errorf("node is offline")
	}
	m.pendingDelay[reqID] = ch
	m.mu.Unlock()

	defer func() {
		m.mu.Lock()
		delete(m.pendingDelay, reqID)
		m.mu.Unlock()
	}()

	env, err := protocol.NewEnvelope(protocol.MsgProxyDelay, reqID, protocol.ProxyDelayPayload{
		ProxyNames: proxyNames,
		TestURL:    testURL,
		TimeoutMs:  timeoutMs,
	})
	if err != nil {
		return nil, err
	}
	if err := ac.Send(env); err != nil {
		return nil, fmt.Errorf("send proxy_delay to agent: %w", err)
	}

	select {
	case ack := <-ch:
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
	case <-ctx.Done():
		return nil, fmt.Errorf("timed out waiting for agent outbound probe (upgrade agent if unsupported)")
	}
}

func (m *WSManager) GetNodeConnections(ctx context.Context, nodeID int64, limit int) (*protocol.ConnectionsSnapshotPayload, error) {
	if m == nil {
		return nil, fmt.Errorf("agent websocket manager unavailable")
	}
	reqID := crypto.RandomHex(8)
	ch := make(chan protocol.ConnectionsSnapshotPayload, 1)

	m.mu.Lock()
	ac, online := m.conns[nodeID]
	if !online {
		m.mu.Unlock()
		return nil, fmt.Errorf("node is offline")
	}
	m.pendingConns[reqID] = ch
	m.mu.Unlock()

	defer func() {
		m.mu.Lock()
		delete(m.pendingConns, reqID)
		m.mu.Unlock()
	}()

	env, err := protocol.NewEnvelope(protocol.MsgGetConnections, reqID, protocol.GetConnectionsPayload{Limit: limit})
	if err != nil {
		return nil, err
	}
	if err := ac.Send(env); err != nil {
		return nil, fmt.Errorf("send get_connections to agent: %w", err)
	}

	select {
	case ack := <-ch:
		if !ack.Success {
			if ack.Error != "" {
				return nil, fmt.Errorf("%s", ack.Error)
			}
			return nil, fmt.Errorf("agent connections snapshot failed")
		}
		if ack.Connections == nil {
			ack.Connections = []protocol.ConnectionItem{}
		}
		// Enrich inbound_user with Hub display name
		if m.store != nil && len(ack.Connections) > 0 {
			userDisplay := map[string]string{
				model.RelayUsername: "Relay",
			}
			if users, err := m.store.ListUsers(); err == nil {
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
	case <-ctx.Done():
		return nil, fmt.Errorf("timed out waiting for agent connections (upgrade agent if unsupported)")
	}
}

func (m *WSManager) CloseNodeConnection(ctx context.Context, nodeID int64, connID string, all bool) error {
	if m == nil {
		return fmt.Errorf("agent websocket manager unavailable")
	}
	reqID := crypto.RandomHex(8)
	ch := make(chan protocol.CommandAckPayload, 1)

	m.mu.Lock()
	ac, online := m.conns[nodeID]
	if !online {
		m.mu.Unlock()
		return fmt.Errorf("node is offline")
	}
	m.pendingClose[reqID] = ch
	m.mu.Unlock()

	defer func() {
		m.mu.Lock()
		delete(m.pendingClose, reqID)
		m.mu.Unlock()
	}()

	env, err := protocol.NewEnvelope(protocol.MsgCloseConnection, reqID, protocol.CloseConnectionPayload{
		ConnectionID: connID,
		All:          all,
	})
	if err != nil {
		return err
	}
	if err := ac.Send(env); err != nil {
		return fmt.Errorf("send close_connection to agent: %w", err)
	}

	select {
	case ack := <-ch:
		if !ack.Success {
			if ack.Error != "" {
				return fmt.Errorf("%s", ack.Error)
			}
			return fmt.Errorf("failed to close connection")
		}
		return nil
	case <-ctx.Done():
		return fmt.Errorf("timed out waiting for agent close connection")
	}
}

func (m *WSManager) GetNodeKernelInfo(ctx context.Context, nodeID int64, ruleLimit int) (*protocol.KernelInfoPayload, error) {
	if m == nil {
		return nil, fmt.Errorf("agent websocket manager unavailable")
	}
	reqID := crypto.RandomHex(8)
	ch := make(chan protocol.KernelInfoPayload, 1)

	m.mu.Lock()
	ac, online := m.conns[nodeID]
	if !online {
		m.mu.Unlock()
		return nil, fmt.Errorf("node is offline")
	}
	m.pendingKernel[reqID] = ch
	m.mu.Unlock()

	defer func() {
		m.mu.Lock()
		delete(m.pendingKernel, reqID)
		m.mu.Unlock()
	}()

	env, err := protocol.NewEnvelope(protocol.MsgGetKernelInfo, reqID, protocol.GetKernelInfoPayload{RuleLimit: ruleLimit})
	if err != nil {
		return nil, err
	}
	if err := ac.Send(env); err != nil {
		return nil, fmt.Errorf("send get_kernel_info to agent: %w", err)
	}

	select {
	case ack := <-ch:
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
	case <-ctx.Done():
		return nil, fmt.Errorf("timed out waiting for agent kernel info (upgrade agent if unsupported)")
	}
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
