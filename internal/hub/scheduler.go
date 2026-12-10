package hub

import (
	"context"
	"log"
	"math"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/mihob/mihob/internal/acme"
	"github.com/mihob/mihob/internal/db"
	"github.com/mihob/mihob/internal/notify"
	"github.com/mihob/mihob/internal/relay"
)

const defaultTrafficRetentionDays = 365

type Scheduler struct {
	store         *db.Store
	ws            *WSManager
	acme          *acme.Manager
	notify        *notify.Service
	relay         *relay.Service
	retentionDays func() int

	// Tracks which users/nodes were last known active so expiration triggers one push+kick.
	knownActive     map[int64]bool
	knownNodeActive map[int64]bool
	providerSyncing atomic.Bool
}

func NewScheduler(store *db.Store, ws *WSManager, acmeMgr *acme.Manager, notifySvc *notify.Service, relaySvc *relay.Service) *Scheduler {
	if relaySvc == nil && store != nil {
		relaySvc = relay.NewService(store)
	}
	return &Scheduler{
		store:           store,
		ws:              ws,
		acme:            acmeMgr,
		notify:          notifySvc,
		relay:           relaySvc,
		retentionDays:   trafficRetentionDays,
		knownActive:     make(map[int64]bool),
		knownNodeActive: make(map[int64]bool),
	}
}

func (s *Scheduler) SetRetentionDaysProvider(fn func() int) {
	if fn != nil {
		s.retentionDays = fn
	}
}

func (s *Scheduler) Start(ctx context.Context) {
	ticker := time.NewTicker(60 * time.Second)
	acmeTicker := time.NewTicker(6 * time.Hour)
	pruneTicker := time.NewTicker(24 * time.Hour)
	defer ticker.Stop()
	defer acmeTicker.Stop()
	defer pruneTicker.Stop()

	s.tickExpirationAndResets()
	s.tickTrafficPrune()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.tickExpirationAndResets()
		case <-acmeTicker.C:
			s.tickACMERenew()
		case <-pruneTicker.C:
			s.tickTrafficPrune()
		}
	}
}

func trafficRetentionDays() int {
	raw := strings.TrimSpace(os.Getenv("MIHOB_TRAFFIC_RETENTION_DAYS"))
	if raw == "" {
		return defaultTrafficRetentionDays
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return defaultTrafficRetentionDays
	}
	if n <= 0 {
		return 0
	}
	return n
}

func (s *Scheduler) tickTrafficPrune() {
	keepDays := defaultTrafficRetentionDays
	if s.retentionDays != nil {
		keepDays = s.retentionDays()
	}
	if keepDays > 0 {
		if err := s.store.PruneOldTrafficHourly(keepDays); err != nil {
			log.Printf("[scheduler] prune hourly traffic failed: %v", err)
		}
	}
	if st, err := s.store.GetSystemSettings(); err == nil && st != nil && st.DomainStatsRetentionDays > 0 {
		if _, err := s.store.PruneOldDomainTraffic(st.DomainStatsRetentionDays); err != nil {
			log.Printf("[scheduler] prune domain traffic failed: %v", err)
		}
	}
}

func (s *Scheduler) tickExpirationAndResets() {
	now := time.Now().UTC()

	// 1. Check user expirations
	users, err := s.store.ListUsers()
	if err == nil {
		nodesToSync := map[int64][]string{}
		for _, u := range users {
			active := u.IsActive(now)
			if prev, exists := s.knownActive[u.ID]; exists && prev && !active {
				log.Printf("[scheduler] user %s became inactive (expired/quota), revoking on %d nodes", u.Username, len(u.NodeIDs))
				for _, nid := range u.NodeIDs {
					nodesToSync[nid] = append(nodesToSync[nid], u.Username, u.UUID)
				}
			}
			s.knownActive[u.ID] = active
		}
		for nid, idents := range nodesToSync {
			_ = s.ws.PushConfigToNode(nid)
			_ = s.ws.KickUsersOnNode(nid, idents)
		}
	}

	// 2. Check node auto-renew, expiration, grace-period cleanup, and monthly traffic reset day
	_, loc := s.store.GetEffectiveLocation()
	expireDeleteDays := 0
	if st, stErr := s.store.GetSystemSettings(); stErr == nil && st != nil && st.NodeExpireDeleteDays > 0 {
		expireDeleteDays = st.NodeExpireDeleteDays
	}
	nodes, err := s.store.ListNodes()
	if err == nil {
		liveNodeIDs := make(map[int64]bool, len(nodes))
		for i := range nodes {
			n := nodes[i]
			liveNodeIDs[n.ID] = true

			// 2a. Auto-renew expired nodes with a valid recurring billing cycle
			if nextExp, ok := n.AdvanceExpireAt(now, loc); ok {
				if err := s.store.UpdateNodeExpireAt(n.ID, nextExp); err == nil {
					log.Printf("[scheduler] auto-renewed node #%d (%s) expire_at -> %s", n.ID, n.Name, nextExp.Format(time.RFC3339))
					n.ExpireAt = &nextExp
					if prev, exists := s.knownNodeActive[n.ID]; exists && !prev && n.IsActive(now) {
						s.ws.PushConfigToNodes([]int64{n.ID})
					}
				}
			}

			// 2b. Grace-period auto-deletion for expired & offline nodes (safety valve: never delete an online node)
			if expireDeleteDays > 0 && n.ExpireAt != nil && !n.CanAutoRenew() && n.IsExpired(now) {
				graceElapsed := now.Sub(*n.ExpireAt) >= time.Duration(expireDeleteDays)*24*time.Hour
				if graceElapsed && (s.ws == nil || !s.ws.IsNodeOnline(n.ID)) {
					var affected []int64
					if s.ws != nil {
						if _, g, gErr := s.ws.BuildServerGenOptions(); gErr == nil && g != nil {
							affected = append(affected, g.TargetsByNode[n.ID]...)
							affected = append(affected, g.ReferrersByNode[n.ID]...)
						}
					}
					if delErr := s.store.DeleteNode(n.ID); delErr == nil {
						log.Printf("[scheduler] auto-deleted expired offline node #%d (%s) after %d-day grace period", n.ID, n.Name, expireDeleteDays)
						delete(liveNodeIDs, n.ID)
						delete(s.knownNodeActive, n.ID)
						if s.ws != nil {
							s.ws.DisconnectNode(n.ID)
							if len(affected) > 0 {
								s.ws.PushConfigToNodes(affected)
							}
						}
						if s.notify != nil {
							s.notify.OnNodeDeleted(n.ID)
							s.notify.NotifyNodeAutoDeleted(&n, expireDeleteDays)
						}
						continue
					}
				}
			}

			// 2c. Detect active -> inactive transition (e.g. just expired) and push config to stop listeners / update relays
			active := n.IsActive(now)
			if prev, exists := s.knownNodeActive[n.ID]; exists && prev != active {
				if !active && n.IsExpired(now) {
					log.Printf("[scheduler] node #%d (%s) expired, stopping listeners and syncing relays", n.ID, n.Name)
				}
				if s.ws != nil {
					s.ws.PushConfigToNodes([]int64{n.ID})
				}
			}
			s.knownNodeActive[n.ID] = active

			if s.notify != nil && n.ExpireAt != nil {
				daysLeft := int(math.Ceil(n.ExpireAt.Sub(now).Hours() / 24))
				s.notify.NotifyNodeExpiring(&n, daysLeft)
			}
			if n.IsExpired(now) || !n.ShouldReset(now, loc) {
				continue
			}
			wasExceeded := n.IsQuotaExceeded()
			if err := s.store.ResetNodeTraffic(n.ID); err == nil {
				log.Printf("[scheduler] monthly reset traffic for node #%d (%s)", n.ID, n.Name)
				if wasExceeded && s.ws != nil {
					_ = s.ws.PushConfigToNode(n.ID)
				}
			}
		}
		for id := range s.knownNodeActive {
			if !liveNodeIDs[id] {
				delete(s.knownNodeActive, id)
			}
		}
	}

	// 2b. Check monthly reset and expiration for relay pools, and async provider subscription sync
	if s.relay != nil {
		for _, nid := range s.relay.Tick(now, loc) {
			_ = s.ws.PushConfigToNode(nid)
		}
		if s.providerSyncing.CompareAndSwap(false, true) {
			go func(tickTime time.Time) {
				defer s.providerSyncing.Store(false)
				ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
				defer cancel()
				for _, nid := range s.relay.TickProviders(ctx, tickTime) {
					_ = s.ws.PushConfigToNode(nid)
				}
			}(now)
		}
	}

	// 3. Check expiring certificates
	if s.notify != nil {
		if certs, err := s.store.ListCertificates(); err == nil {
			for i := range certs {
				c := certs[i]
				if c.NotAfter == nil {
					continue
				}
				daysLeft := int(math.Ceil(c.NotAfter.Sub(now).Hours() / 24))
				s.notify.NotifyCertExpiring(&c, daysLeft)
			}
		}
		// 4. Scheduled notification reports
		s.notify.TickSchedules(now, s.ws.EnrichNode)
	}
}

func (s *Scheduler) tickACMERenew() {
	renewBefore := time.Now().UTC().Add(30 * 24 * time.Hour)
	certs, err := s.store.ListAutoRenewCerts(renewBefore)
	if err != nil {
		return
	}
	for _, c := range certs {
		log.Printf("[acme] auto-renewing certificate #%d (%s)", c.ID, c.Domain)
		res, err := s.acme.Issue(acme.IssueRequest{
			Domain:      c.Domain,
			SANs:        c.SANs,
			Email:       c.ACMEEmail,
			Provider:    c.ACMEProvider,
			Credentials: c.ACMECredentials,
		})
		if err != nil {
			log.Printf("[acme] renew cert #%d failed: %v", c.ID, err)
			c.LastError = err.Error()
			_ = s.store.UpdateCertificate(&c)
			if s.notify != nil {
				s.notify.NotifyCertRenew(&c, false, err.Error())
			}
			continue
		}
		c.CertPEM = res.CertPEM
		c.KeyPEM = res.KeyPEM
		c.Issuer = res.Meta.Issuer
		c.NotBefore = &res.Meta.NotBefore
		c.NotAfter = &res.Meta.NotAfter
		c.LastError = ""
		if err := s.store.UpdateCertificate(&c); err != nil {
			continue
		}
		if s.notify != nil {
			s.notify.NotifyCertRenew(&c, true, "")
		}
		if nids, err := s.store.ListNodeIDsByCert(c.ID); err == nil {
			s.ws.PushConfigToNodes(nids)
		}
	}
}
