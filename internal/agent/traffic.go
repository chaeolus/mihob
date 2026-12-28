package agent

import (
	"context"
	"encoding/json"
	"log"
	"net"
	"net/netip"
	"os"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/net/publicsuffix"

	"github.com/mihob/mihob/internal/protocol"
)

const (
	maxDomainDeltasPerReport = 300
	maxPendingDomains        = 1500
	maxPendingTrafficFileB   = 4 * 1024 * 1024
	relayListenerPrefix      = "_mihob_relay_"
	relayInternalUsername    = "_mihob_relay"
)

type connPrev struct {
	upload      int64
	download    int64
	inboundName string
	inboundUser string
	sniffHost   string
	host        string
	destIP      string
	rootDomain  string
}

type connRawItem struct {
	tracker  connTracker
	upRate   int64
	downRate int64
}

type userKey struct {
	inboundName string
	inboundUser string
}

type domainKey struct {
	inboundName string
	inboundUser string
	domain      string
}

type TrafficCollector struct {
	sup                *MihomoSupervisor
	domainStatsEnabled atomic.Bool

	mu                sync.Mutex
	pendingNodeUp     int64
	pendingNodeDown   int64
	pendingUsers      map[userKey][2]int64   // [up, down]
	pendingInbounds   map[string][2]int64    // [up, down]
	pendingDomains    map[domainKey][2]int64 // [up, down]
	activeConnections int
	upRate            int64
	downRate          int64
	memUsed           uint64
	lastUploadTotal   int64
	lastDownloadTotal int64
	hasTotals         bool
	latestRawConns    []connRawItem
	doneCh            chan struct{}
	started           bool
}

func NewTrafficCollector(sup *MihomoSupervisor) *TrafficCollector {
	return &TrafficCollector{
		sup:             sup,
		pendingUsers:    make(map[userKey][2]int64),
		pendingInbounds: make(map[string][2]int64),
		pendingDomains:  make(map[domainKey][2]int64),
		doneCh:          make(chan struct{}),
	}
}

func (t *TrafficCollector) Wait() {
	t.mu.Lock()
	started := t.started
	t.mu.Unlock()
	if started {
		<-t.doneCh
	}
}

func (t *TrafficCollector) SetDomainStatsEnabled(enabled bool) {
	t.domainStatsEnabled.Store(enabled)
	if !enabled {
		t.mu.Lock()
		if len(t.pendingDomains) > 0 {
			t.pendingDomains = make(map[domainKey][2]int64)
		}
		t.mu.Unlock()
	}
}

func formatIPTarget(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", false
	}
	if h, _, err := net.SplitHostPort(raw); err == nil && h != "" {
		raw = h
	}
	raw = strings.Trim(raw, "[]")
	if idx := strings.IndexByte(raw, '%'); idx >= 0 {
		raw = raw[:idx]
	}
	addr, err := netip.ParseAddr(raw)
	if err != nil {
		return "", false
	}
	addr = addr.Unmap()
	if addr.Is4() {
		return addr.String(), true
	}
	return netip.PrefixFrom(addr, 64).Masked().String(), true
}

func extractRootDomain(sniffHost, host, destIP string) string {
	raw := strings.TrimSpace(sniffHost)
	if raw == "" {
		raw = strings.TrimSpace(host)
	}
	if raw != "" {
		if ipTarget, ok := formatIPTarget(raw); ok {
			return ipTarget
		}
		if h, _, err := net.SplitHostPort(raw); err == nil && h != "" {
			raw = h
		}
		raw = strings.Trim(raw, "[]")
		raw = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(raw)), ".")
		if raw != "" {
			if ipTarget, ok := formatIPTarget(raw); ok {
				return ipTarget
			}
			if len(raw) <= 253 && !strings.ContainsAny(raw, " \t\r\n/\\") {
				if root, err := publicsuffix.EffectiveTLDPlusOne(raw); err == nil && root != "" {
					return root
				}
				return raw
			}
		}
	}
	if ipTarget, ok := formatIPTarget(destIP); ok {
		return ipTarget
	}
	if strings.TrimSpace(destIP) != "" {
		return "_ip_"
	}
	return ""
}

func (t *TrafficCollector) Start(ctx context.Context) {
	t.mu.Lock()
	t.started = true
	t.mu.Unlock()
	go t.runLoop(ctx)
}

func (t *TrafficCollector) runLoop(ctx context.Context) {
	defer close(t.doneCh)
	t.mu.Lock()
	prevTotalUp := t.lastUploadTotal
	prevTotalDown := t.lastDownloadTotal
	hasTotals := t.hasTotals
	t.mu.Unlock()

	for {
		select {
		case <-ctx.Done():
			return
		default:
		}

		conn, err := t.sup.DialConnectionsWS(ctx, 500)
		if err != nil {
			select {
			case <-ctx.Done():
				return
			case <-time.After(2 * time.Second):
				continue
			}
		}

		connDone := make(chan struct{})
		go func() {
			select {
			case <-ctx.Done():
				_ = conn.Close()
			case <-connDone:
			}
		}()

		prevConns := make(map[string]connPrev)
		nextConns := make(map[string]connPrev)
		userDeltas := make(map[userKey][2]int64)
		inboundDeltas := make(map[string][2]int64)
		domainDeltas := make(map[domainKey][2]int64)
		var prevTime time.Time
		initialized := false

		for {
			_ = conn.SetReadDeadline(time.Now().Add(15 * time.Second))
			var snap connSnapshot
			if err := conn.ReadJSON(&snap); err != nil {
				_ = conn.Close()
				close(connDone)
				t.mu.Lock()
				t.activeConnections = 0
				t.upRate = 0
				t.downRate = 0
				t.memUsed = 0
				t.latestRawConns = nil
				t.mu.Unlock()
				if ctx.Err() != nil {
					return
				}
				log.Printf("[traffic] mihomo /connections ws disconnected: %v", err)
				break
			}

			now := time.Now()
			var nodeUpDelta, nodeDownDelta int64
			if hasTotals {
				if snap.UploadTotal >= prevTotalUp {
					nodeUpDelta = snap.UploadTotal - prevTotalUp
				} else {
					// mihomo restarted
					nodeUpDelta = snap.UploadTotal
					clear(prevConns)
				}
				if snap.DownloadTotal >= prevTotalDown {
					nodeDownDelta = snap.DownloadTotal - prevTotalDown
				} else {
					nodeDownDelta = snap.DownloadTotal
				}
			}
			prevTotalUp = snap.UploadTotal
			prevTotalDown = snap.DownloadTotal
			hasTotals = true

			var elapsed float64
			if initialized {
				elapsed = now.Sub(prevTime).Seconds()
			}

			// Track per-connection user, inbound, optional root-domain deltas, and raw snapshot.
			collectDomains := t.domainStatsEnabled.Load()
			clear(nextConns)
			clear(userDeltas)
			clear(inboundDeltas)
			clear(domainDeltas)
			rawItems := make([]connRawItem, 0, len(snap.Connections))
			for _, c := range snap.Connections {
				prev, existed := prevConns[c.ID]
				var dUp, dDown int64
				if existed {
					if c.Upload > prev.upload {
						dUp = c.Upload - prev.upload
					}
					if c.Download > prev.download {
						dDown = c.Download - prev.download
					}
				} else if initialized {
					// Newly observed connection since previous tick
					dUp = c.Upload
					dDown = c.Download
				}

				var cUpRate, cDownRate int64
				if elapsed > 0.05 {
					if dUp > 0 {
						cUpRate = int64(float64(dUp) / elapsed)
					}
					if dDown > 0 {
						cDownRate = int64(float64(dDown) / elapsed)
					}
				}

				cachedDomain := prev.rootDomain
				if !existed || prev.sniffHost != c.Metadata.SniffHost || prev.host != c.Metadata.Host || prev.destIP != c.Metadata.DestinationIP {
					cachedDomain = ""
				}

				if dUp > 0 || dDown > 0 {
					if c.Metadata.InboundName != "" {
						inCur := inboundDeltas[c.Metadata.InboundName]
						inCur[0] += dUp
						inCur[1] += dDown
						inboundDeltas[c.Metadata.InboundName] = inCur
					}
					if c.Metadata.InboundUser != "" {
						k := userKey{
							inboundName: c.Metadata.InboundName,
							inboundUser: c.Metadata.InboundUser,
						}
						cur := userDeltas[k]
						cur[0] += dUp
						cur[1] += dDown
						userDeltas[k] = cur
					}
					if collectDomains &&
						c.Metadata.InboundUser != relayInternalUsername &&
						!strings.HasPrefix(c.Metadata.InboundName, relayListenerPrefix) {
						if cachedDomain == "" {
							cachedDomain = extractRootDomain(c.Metadata.SniffHost, c.Metadata.Host, c.Metadata.DestinationIP)
						}
						if cachedDomain != "" {
							dk := domainKey{
								inboundName: c.Metadata.InboundName,
								inboundUser: c.Metadata.InboundUser,
								domain:      cachedDomain,
							}
							dCur := domainDeltas[dk]
							dCur[0] += dUp
							dCur[1] += dDown
							domainDeltas[dk] = dCur
						}
					}
				}

				nextConns[c.ID] = connPrev{
					upload:      c.Upload,
					download:    c.Download,
					inboundName: c.Metadata.InboundName,
					inboundUser: c.Metadata.InboundUser,
					sniffHost:   c.Metadata.SniffHost,
					host:        c.Metadata.Host,
					destIP:      c.Metadata.DestinationIP,
					rootDomain:  cachedDomain,
				}
				rawItems = append(rawItems, connRawItem{
					tracker:  c,
					upRate:   cUpRate,
					downRate: cDownRate,
				})
			}
			prevConns, nextConns = nextConns, prevConns

			var upRate, downRate int64
			if initialized && elapsed > 0.05 {
				upRate = int64(float64(nodeUpDelta) / elapsed)
				downRate = int64(float64(nodeDownDelta) / elapsed)
			}
			prevTime = now
			initialized = true

			t.mu.Lock()
			t.pendingNodeUp += nodeUpDelta
			t.pendingNodeDown += nodeDownDelta
			for k, v := range userDeltas {
				cur := t.pendingUsers[k]
				cur[0] += v[0]
				cur[1] += v[1]
				t.pendingUsers[k] = cur
			}
			for name, v := range inboundDeltas {
				cur := t.pendingInbounds[name]
				cur[0] += v[0]
				cur[1] += v[1]
				t.pendingInbounds[name] = cur
			}
			if collectDomains && t.domainStatsEnabled.Load() {
				for dk, v := range domainDeltas {
					t.addPendingDomainLocked(dk, v[0], v[1])
				}
			}
			t.activeConnections = len(snap.Connections)
			t.upRate = upRate
			t.downRate = downRate
			t.memUsed = snap.Memory
			t.lastUploadTotal = snap.UploadTotal
			t.lastDownloadTotal = snap.DownloadTotal
			t.hasTotals = true
			t.latestRawConns = rawItems
			t.mu.Unlock()
		}

		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
	}
}

func (t *TrafficCollector) SnapshotLive() (activeConns int, upRate, downRate int64, memUsed uint64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.activeConnections, t.upRate, t.downRate, t.memUsed
}

// SnapshotConnections returns a sorted, bounded snapshot of the latest active connections.
func (t *TrafficCollector) SnapshotConnections(limit int) protocol.ConnectionsSnapshotPayload {
	if limit <= 0 {
		limit = 500
	}
	if limit > 2000 {
		limit = 2000
	}
	t.mu.Lock()
	raw := make([]connRawItem, len(t.latestRawConns))
	copy(raw, t.latestRawConns)
	upTotal := t.lastUploadTotal
	downTotal := t.lastDownloadTotal
	mem := t.memUsed
	t.mu.Unlock()

	items := make([]protocol.ConnectionItem, len(raw))
	for i, ri := range raw {
		c := ri.tracker
		items[i] = protocol.ConnectionItem{
			ID:            c.ID,
			Network:       c.Metadata.Network,
			Type:          c.Metadata.Type,
			SourceIP:      c.Metadata.SourceIP,
			SourcePort:    c.Metadata.SourcePort,
			Host:          c.Metadata.Host,
			SniffHost:     c.Metadata.SniffHost,
			DestinationIP: c.Metadata.DestinationIP,
			DestPort:      c.Metadata.DestinationPort,
			InboundName:   c.Metadata.InboundName,
			InboundUser:   c.Metadata.InboundUser,
			Rule:          c.Rule,
			RulePayload:   c.RulePayload,
			Chains:        c.Chains,
			Upload:        c.Upload,
			Download:      c.Download,
			UpRate:        ri.upRate,
			DownRate:      ri.downRate,
			Start:         c.Start,
		}
	}

	total := len(items)
	sort.Slice(items, func(i, j int) bool {
		ri := items[i].UpRate + items[i].DownRate
		rj := items[j].UpRate + items[j].DownRate
		if ri != rj {
			return ri > rj
		}
		ti := items[i].Upload + items[i].Download
		tj := items[j].Upload + items[j].Download
		if ti != tj {
			return ti > tj
		}
		return items[i].Start > items[j].Start
	})
	truncated := false
	if len(items) > limit {
		items = items[:limit]
		truncated = true
	}
	snap := protocol.ConnectionsSnapshotPayload{
		Success:       true,
		TotalCount:    total,
		Truncated:     truncated,
		UploadTotal:   upTotal,
		DownloadTotal: downTotal,
		Memory:        mem,
		Connections:   items,
	}
	// Keep serialized payload well under Hub's WebSocket read limit.
	const maxPayload = protocol.MaxHubWSReadBytes - 64*1024
	for len(snap.Connections) > 0 {
		b, err := json.Marshal(snap)
		if err != nil || len(b) <= maxPayload {
			break
		}
		snap.Connections = snap.Connections[:len(snap.Connections)/2]
		snap.Truncated = true
	}
	return snap
}

func (t *TrafficCollector) DrainReport() *protocol.TrafficReportPayload {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.pendingNodeUp == 0 && t.pendingNodeDown == 0 && len(t.pendingUsers) == 0 && len(t.pendingInbounds) == 0 && len(t.pendingDomains) == 0 {
		return nil
	}
	users := make([]protocol.UserTrafficDelta, 0, len(t.pendingUsers))
	for k, v := range t.pendingUsers {
		users = append(users, protocol.UserTrafficDelta{
			InboundName: k.inboundName,
			InboundUser: k.inboundUser,
			Upload:      v[0],
			Download:    v[1],
		})
	}
	inbounds := make([]protocol.InboundTrafficDelta, 0, len(t.pendingInbounds))
	for name, v := range t.pendingInbounds {
		inbounds = append(inbounds, protocol.InboundTrafficDelta{
			InboundName: name,
			Upload:      v[0],
			Download:    v[1],
		})
	}
	var domains []protocol.DomainTrafficDelta
	if len(t.pendingDomains) > 0 {
		domains = make([]protocol.DomainTrafficDelta, 0, len(t.pendingDomains))
		for dk, v := range t.pendingDomains {
			domains = append(domains, protocol.DomainTrafficDelta{
				InboundName: dk.inboundName,
				InboundUser: dk.inboundUser,
				Domain:      dk.domain,
				Upload:      v[0],
				Download:    v[1],
			})
		}
		if len(domains) > maxDomainDeltasPerReport {
			sort.Slice(domains, func(i, j int) bool {
				return (domains[i].Upload + domains[i].Download) > (domains[j].Upload + domains[j].Download)
			})
			kept := domains[:maxDomainDeltasPerReport-1]
			var otherUp, otherDown int64
			for _, d := range domains[maxDomainDeltasPerReport-1:] {
				otherUp += d.Upload
				otherDown += d.Download
			}
			domains = append(kept, protocol.DomainTrafficDelta{
				Domain:   "_other_",
				Upload:   otherUp,
				Download: otherDown,
			})
		}
	}
	rep := &protocol.TrafficReportPayload{
		NodeUpload:   t.pendingNodeUp,
		NodeDownload: t.pendingNodeDown,
		Users:        users,
		Inbounds:     inbounds,
		Domains:      domains,
	}
	t.pendingNodeUp = 0
	t.pendingNodeDown = 0
	t.pendingUsers = make(map[userKey][2]int64)
	t.pendingInbounds = make(map[string][2]int64)
	t.pendingDomains = make(map[domainKey][2]int64)
	return rep
}

// RestoreReport puts an unsent traffic report back into pending counters so transient disconnects don't drop data.
func (t *TrafficCollector) RestoreReport(rep *protocol.TrafficReportPayload) {
	t.restoreReportInternal(rep, false)
}

func (t *TrafficCollector) restoreReportInternal(rep *protocol.TrafficReportPayload, forceDomains bool) {
	if rep == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.pendingNodeUp += rep.NodeUpload
	t.pendingNodeDown += rep.NodeDownload
	for _, u := range rep.Users {
		k := userKey{inboundName: u.InboundName, inboundUser: u.InboundUser}
		cur := t.pendingUsers[k]
		cur[0] += u.Upload
		cur[1] += u.Download
		t.pendingUsers[k] = cur
	}
	for _, inb := range rep.Inbounds {
		if inb.InboundName == "" {
			continue
		}
		cur := t.pendingInbounds[inb.InboundName]
		cur[0] += inb.Upload
		cur[1] += inb.Download
		t.pendingInbounds[inb.InboundName] = cur
	}
	if forceDomains || t.domainStatsEnabled.Load() {
		for _, d := range rep.Domains {
			if d.Domain == "" {
				continue
			}
			dk := domainKey{inboundName: d.InboundName, inboundUser: d.InboundUser, domain: d.Domain}
			t.addPendingDomainLocked(dk, d.Upload, d.Download)
		}
	}
}

func (t *TrafficCollector) addPendingDomainLocked(dk domainKey, up, down int64) {
	if _, exists := t.pendingDomains[dk]; !exists && len(t.pendingDomains) >= maxPendingDomains {
		dk = domainKey{domain: "_other_"}
	}
	cur := t.pendingDomains[dk]
	cur[0] += up
	cur[1] += down
	t.pendingDomains[dk] = cur
}

// SavePending persists any unsent traffic deltas (including NIC counters) to disk atomically so restarts don't drop counters.
func (t *TrafficCollector) SavePending(path string, nicPending ...int64) error {
	rep := t.DrainReport()
	var nicUp, nicDown int64
	if len(nicPending) >= 2 {
		nicUp, nicDown = nicPending[0], nicPending[1]
	}
	if rep == nil {
		if nicUp <= 0 && nicDown <= 0 {
			return nil
		}
		rep = &protocol.TrafficReportPayload{}
	}
	if nicUp > 0 || nicDown > 0 {
		rep.NicUpload = nicUp
		rep.NicDownload = nicDown
		rep.NicAvailable = true
	}
	data, err := json.Marshal(rep)
	if err != nil {
		t.restoreReportInternal(rep, true)
		return err
	}
	if err := writeFileAtomic(path, data, 0o600); err != nil {
		t.restoreReportInternal(rep, true)
		return err
	}
	return nil
}

// LoadPending restores previously persisted unsent traffic deltas on agent startup.
// Returns any persisted NIC (up, down) pending counters.
func (t *TrafficCollector) LoadPending(path string) (int64, int64) {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() || info.Size() == 0 || info.Size() > maxPendingTrafficFileB {
		return 0, 0
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return 0, 0
	}
	_ = os.Remove(path)
	var rep protocol.TrafficReportPayload
	if err := json.Unmarshal(raw, &rep); err != nil {
		log.Printf("[traffic] ignored corrupt pending traffic file: %v", err)
		return 0, 0
	}
	// Restore persisted domains unconditionally because Hub hasn't pushed domainStatsEnabled yet at startup.
	t.restoreReportInternal(&rep, true)
	return rep.NicUpload, rep.NicDownload
}
