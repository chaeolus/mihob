package hub

import (
	"context"
	"log"
	"math"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/mihob/mihob/internal/acme"
	"github.com/mihob/mihob/internal/db"
	"github.com/mihob/mihob/internal/notify"
)

const defaultTrafficRetentionDays = 365

type Scheduler struct {
	store         *db.Store
	ws            *WSManager
	acme          *acme.Manager
	notify        *notify.Service
	retentionDays func() int

	// Tracks which users / external relays were last known active so expiration triggers one push+kick.
	knownActive      map[int64]bool
	knownRelayActive map[int64]bool
}

func NewScheduler(store *db.Store, ws *WSManager, acmeMgr *acme.Manager, notifySvc *notify.Service) *Scheduler {
	return &Scheduler{
		store:            store,
		ws:               ws,
		acme:             acmeMgr,
		notify:           notifySvc,
		retentionDays:    trafficRetentionDays,
		knownActive:      make(map[int64]bool),
		knownRelayActive: make(map[int64]bool),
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
	if keepDays <= 0 {
		return
	}
	if err := s.store.PruneOldTrafficHourly(keepDays); err != nil {
		log.Printf("[scheduler] prune hourly traffic failed: %v", err)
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

	// 2. Check monthly node traffic reset day & expiring nodes
	_, loc := s.store.GetEffectiveLocation()
	nodes, err := s.store.ListNodes()
	if err == nil {
		for i := range nodes {
			n := nodes[i]
			if s.notify != nil && n.ExpireAt != nil {
				daysLeft := int(math.Ceil(n.ExpireAt.Sub(now).Hours() / 24))
				s.notify.NotifyNodeExpiring(&n, daysLeft)
			}
			if !shouldResetNodeTraffic(n.ResetDay, n.LastResetAt, now, loc) {
				continue
			}
			wasExceeded := n.IsQuotaExceeded()
			if err := s.store.ResetNodeTraffic(n.ID); err == nil {
				log.Printf("[scheduler] monthly reset traffic for node #%d (%s)", n.ID, n.Name)
				if wasExceeded {
					_ = s.ws.PushConfigToNode(n.ID)
				}
			}
		}
	}

	// 2b. Check monthly reset and expiration for external relays
	if relays, err := s.store.ListRelays(); err == nil {
		for i := range relays {
			rel := relays[i]
			if !rel.IsExternal() {
				continue
			}
			var targetNodeID int64
			if rel.TargetInboundID != nil {
				if inb, iErr := s.store.GetInbound(*rel.TargetInboundID); iErr == nil {
					targetNodeID = inb.NodeID
				}
			}
			if shouldResetNodeTraffic(rel.ResetDay, rel.LastResetAt, now, loc) {
				wasExceeded := rel.IsQuotaExceeded()
				if err := s.store.ResetRelayTraffic(rel.ID); err == nil {
					log.Printf("[scheduler] monthly reset traffic for external relay #%d (%s)", rel.ID, rel.Name)
					rel.TrafficUsed = 0
					if wasExceeded && targetNodeID > 0 {
						_ = s.ws.PushConfigToNode(targetNodeID)
					}
				}
			}
			active := rel.IsActive(now)
			if prev, exists := s.knownRelayActive[rel.ID]; exists && prev && !active && targetNodeID > 0 {
				log.Printf("[scheduler] external relay #%d (%s) became inactive, syncing landing node #%d", rel.ID, rel.Name, targetNodeID)
				_ = s.ws.PushConfigToNode(targetNodeID)
			}
			s.knownRelayActive[rel.ID] = active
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

func daysInMonth(year int, month time.Month) int {
	return time.Date(year, month+1, 0, 0, 0, 0, 0, time.UTC).Day()
}

func shouldResetNodeTraffic(resetDay int, lastResetAt *time.Time, now time.Time, loc *time.Location) bool {
	if resetDay < 1 || resetDay > 31 {
		return false
	}
	if loc == nil {
		loc = time.UTC
	}
	nowLoc := now.In(loc)
	effectiveDay := min(resetDay, daysInMonth(nowLoc.Year(), nowLoc.Month()))
	if nowLoc.Day() != effectiveDay {
		return false
	}
	if lastResetAt != nil {
		lastLoc := lastResetAt.In(loc)
		if lastLoc.Year() == nowLoc.Year() &&
			lastLoc.Month() == nowLoc.Month() &&
			lastLoc.Day() == nowLoc.Day() {
			return false
		}
	}
	return true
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
