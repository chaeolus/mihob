package hub

import (
	"log/slog"
	"math"
	"time"

	"github.com/mihob/mihob/internal/db"
	"github.com/mihob/mihob/internal/model"
	"github.com/mihob/mihob/internal/protocol"
)

func computeNodeTrafficDelta(node *model.Node, report *protocol.TrafficReportPayload) (up, down, usedDelta int64) {
	if node == nil || report == nil {
		return 0, 0, 0
	}
	if model.NormalizeTrafficSource(node.TrafficSource) == model.TrafficSourceInterface && report.NicAvailable {
		return node.ComputeNICDelta(report.NicUpload, report.NicDownload)
	}
	return node.ComputeMihomoDelta(report.NodeUpload, report.NodeDownload)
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
		planned := m.relay.PlanTraffic(nodeID, report, inboundByName, now)
		inboundMultiplierOverride = planned.MultiplierOverrides
		for _, nid := range planned.NodesToSync {
			affectedNodes[nid] = struct{}{}
		}
		for _, in := range planned.Inbounds {
			batch.Inbounds = append(batch.Inbounds, db.InboundTrafficDelta{
				InboundID: in.InboundID,
				Upload:    in.Upload,
				Download:  in.Download,
			})
		}
		for _, rt := range planned.RelayRoutes {
			batch.RelayRoutes = append(batch.RelayRoutes, db.RelayRouteTrafficDelta{
				RouteID:  rt.RouteID,
				Upload:   rt.Upload,
				Download: rt.Download,
			})
		}
		for _, pl := range planned.RelayPools {
			batch.RelayPools = append(batch.RelayPools, db.RelayPoolTrafficDelta{
				PoolID:    pl.PoolID,
				Upload:    pl.Upload,
				Download:  pl.Download,
				UsedDelta: pl.UsedDelta,
			})
		}
	}

	// Shared identifier cache across report.Users and report.Domains to avoid N+1 lookups.
	userCache := make(map[string]*model.User)
	lookupUser := func(ident string) *model.User {
		if ident == "" || ident == model.RelayUsername {
			return nil
		}
		if u, ok := userCache[ident]; ok {
			return u
		}
		u, err := m.store.GetUserByIdentifier(ident)
		if err != nil {
			userCache[ident] = nil
			return nil
		}
		userCache[ident] = u
		return u
	}

	// Aggregate scaled deltas per user ID first so multi-inbound quota crossings
	// on the same report are evaluated accurately on the combined delta.
	type userAgg struct {
		user      *model.User
		wasActive bool
		up        int64
		down      int64
	}
	userAggByID := make(map[int64]*userAgg)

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
		user := lookupUser(uDelta.InboundUser)
		if user == nil {
			continue
		}
		effectiveMult := mult
		if override, ok := inboundMultiplierOverride[uDelta.InboundName]; ok && override > 0 {
			effectiveMult = override
		}
		scaledUp := int64(math.Round(float64(uDelta.Upload) * effectiveMult))
		scaledDown := int64(math.Round(float64(uDelta.Download) * effectiveMult))
		agg, ok := userAggByID[user.ID]
		if !ok {
			agg = &userAgg{
				user:      user,
				wasActive: user.IsActive(now),
			}
			userAggByID[user.ID] = agg
		}
		agg.up += scaledUp
		agg.down += scaledDown
	}

	var exhaustedUsers []*model.User
	for _, agg := range userAggByID {
		batch.Users = append(batch.Users, db.UserTrafficDelta{
			UserID:   agg.user.ID,
			Upload:   agg.up,
			Download: agg.down,
		})
		agg.user.TrafficUsed += agg.up + agg.down
		if agg.wasActive && !agg.user.IsActive(now) {
			kickIdentifiers = append(kickIdentifiers, agg.user.Username, agg.user.UUID)
			if agg.user.TrafficLimit > 0 && agg.user.TrafficUsed >= agg.user.TrafficLimit {
				exhaustedUsers = append(exhaustedUsers, agg.user)
			}
			if fullUser, err := m.store.GetUser(agg.user.ID); err == nil {
				for _, nid := range fullUser.NodeIDs {
					affectedNodes[nid] = struct{}{}
				}
			} else {
				affectedNodes[nodeID] = struct{}{}
			}
		}
	}

	// Record root-domain traffic when globally enabled (reuses userCache).
	if len(report.Domains) > 0 {
		if st, stErr := m.store.GetSystemSettings(); stErr == nil && st != nil && st.DomainStatsEnabled {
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
				if u := lookupUser(d.InboundUser); u != nil {
					uid = u.ID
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
		slog.Error("apply traffic batch failed", "node_id", nodeID, "err", err)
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
		slog.Info("node reached traffic limit, disabling listeners", "node_id", node.ID, "node_name", node.Name)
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
