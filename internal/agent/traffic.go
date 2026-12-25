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
	latestConns       []protocol.ConnectionItem
}

func NewTrafficCollector(sup *MihomoSupervisor) *TrafficCollector {
	return &TrafficCollector{
		sup:             sup,
		pendingUsers:    make(map[userKey][2]int64),
		pendingInbounds: make(map[string][2]int64),
		pendingDomains:  make(map[domainKey][2]int64),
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
	go t.runLoop(ctx)
}

func (t *TrafficCollector) runLoop(ctx context.Context) {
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

		prevConns := make(map[string]connPrev)
		var prevTotalUp, prevTotalDown int64
		var prevTime time.Time
		initialized := false

		for {
			var snap connSnapshot
			if err := conn.ReadJSON(&snap); err != nil {
				_ = conn.Close()
				t.mu.Lock()
				t.activeConnections = 0
				t.upRate = 0
				t.downRate = 0
				t.memUsed = 0
				t.latestConns = nil
				t.mu.Unlock()
				if ctx.Err() != nil {
					return
				}
				log.Printf("[traffic] mihomo /connections ws disconnected: %v", err)
				break
			}

			now := time.Now()
			var nodeUpDelta, nodeDownDelta int64
			if initialized {
				if snap.UploadTotal >= prevTotalUp {
					nodeUpDelta = snap.UploadTotal - prevTotalUp
				} else {
					// mihomo restarted
					nodeUpDelta = snap.UploadTotal
					prevConns = make(map[string]connPrev)
				}
				if snap.DownloadTotal >= prevTotalDown {
					nodeDownDelta = snap.DownloadTotal - prevTotalDown
				} else {
					nodeDownDelta = snap.DownloadTotal
				}
			}
			prevTotalUp = snap.UploadTotal
			prevTotalDown = snap.DownloadTotal

			var elapsed float64
			if initialized {
				elapsed = now.Sub(prevTime).Seconds()
			}

			// Track per-connection user, inbound, optional root-domain deltas, and live snapshot
			collectDomains := t.domainStatsEnabled.Load()
			nextConns := make(map[string]connPrev, len(snap.Connections))
			connItems := make([]protocol.ConnectionItem, 0, len(snap.Connections))
			userDeltas := make(map[userKey][2]int64)
			inboundDeltas := make(map[string][2]int64)
			var domainDeltas map[domainKey][2]int64
			if collectDomains {
				domainDeltas = make(map[domainKey][2]int64)
			}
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
						if dom := extractRootDomain(c.Metadata.SniffHost, c.Metadata.Host, c.Metadata.DestinationIP); dom != "" {
							dk := domainKey{
								inboundName: c.Metadata.InboundName,
								inboundUser: c.Metadata.InboundUser,
								domain:      dom,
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
				}
				connItems = append(connItems, protocol.ConnectionItem{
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
					UpRate:        cUpRate,
					DownRate:      cDownRate,
					Start:         c.Start,
				})
			}
			prevConns = nextConns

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
			t.latestConns = connItems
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
	items := make([]protocol.ConnectionItem, len(t.latestConns))
	copy(items, t.latestConns)
	upTotal := t.lastUploadTotal
	downTotal := t.lastDownloadTotal
	mem := t.memUsed
	t.mu.Unlock()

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
	return protocol.ConnectionsSnapshotPayload{
		Success:       true,
		TotalCount:    total,
		Truncated:     truncated,
		UploadTotal:   upTotal,
		DownloadTotal: downTotal,
		Memory:        mem,
		Connections:   items,
	}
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
	if t.domainStatsEnabled.Load() {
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

// SavePending persists any unsent traffic deltas to disk atomically so restarts don't drop counters.
func (t *TrafficCollector) SavePending(path string) error {
	rep := t.DrainReport()
	if rep == nil {
		return nil
	}
	data, err := json.Marshal(rep)
	if err != nil {
		t.RestoreReport(rep)
		return err
	}
	if err := writeFileAtomic(path, data, 0o600); err != nil {
		t.RestoreReport(rep)
		return err
	}
	return nil
}

// LoadPending restores previously persisted unsent traffic deltas on agent startup.
func (t *TrafficCollector) LoadPending(path string) {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() || info.Size() == 0 || info.Size() > maxPendingTrafficFileB {
		return
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return
	}
	_ = os.Remove(path)
	var rep protocol.TrafficReportPayload
	if err := json.Unmarshal(raw, &rep); err != nil {
		log.Printf("[traffic] ignored corrupt pending traffic file: %v", err)
		return
	}
	t.RestoreReport(&rep)
}
