package hub

import (
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/mihob/mihob/internal/mihomogen"
	"github.com/mihob/mihob/internal/model"
)

type relayUpsertRequest struct {
	Name               string     `json:"name"`
	Enabled            *bool      `json:"enabled"`
	EntryType          string     `json:"entry_type"`
	EntryNodeID        *int64     `json:"entry_node_id"`
	EntryHost          string     `json:"entry_host"`
	EntryListen        string     `json:"entry_listen"`
	EntryPort          int        `json:"entry_port"`
	ShareHost          string     `json:"share_host"`
	Network            string     `json:"network"`
	TargetInboundID    *int64     `json:"target_inbound_id"`
	TargetAddr         string     `json:"target_addr"`
	ExitNodeID         *int64     `json:"exit_node_id"`
	ExitInboundID      *int64     `json:"exit_inbound_id"`
	TrafficLimit       int64      `json:"traffic_limit"`
	TrafficUsed        *int64     `json:"traffic_used"`
	TrafficBillingMode string     `json:"traffic_billing_mode"`
	TrafficMultiplier  float64    `json:"traffic_multiplier"`
	ResetDay           int        `json:"reset_day"`
	ExpireAt           *time.Time `json:"expire_at"`
	BillingCycle       string     `json:"billing_cycle"`
	Remark             string     `json:"remark"`
}

func (s *Server) handleListRelays(w http.ResponseWriter, r *http.Request) {
	relays, err := s.store.ListRelays()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, relays)
}

func (s *Server) handleReorderRelays(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IDs []int64 `json:"ids"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if err := s.store.ReorderRelays(req.IDs); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleCreateRelay(w http.ResponseWriter, r *http.Request) {
	var req relayUpsertRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	relay := &model.Relay{
		Name:               req.Name,
		Enabled:            enabled,
		EntryType:          model.NormalizeRelayEntryType(req.EntryType),
		EntryNodeID:        req.EntryNodeID,
		EntryHost:          req.EntryHost,
		EntryListen:        req.EntryListen,
		EntryPort:          req.EntryPort,
		ShareHost:          req.ShareHost,
		Network:            req.Network,
		TargetInboundID:    req.TargetInboundID,
		TargetAddr:         req.TargetAddr,
		ExitNodeID:         req.ExitNodeID,
		ExitInboundID:      req.ExitInboundID,
		TrafficLimit:       max(req.TrafficLimit, 0),
		TrafficBillingMode: model.NormalizeTrafficBillingMode(req.TrafficBillingMode),
		TrafficMultiplier:  max(req.TrafficMultiplier, 0),
		ResetDay:           req.ResetDay,
		ExpireAt:           req.ExpireAt,
		BillingCycle:       req.BillingCycle,
		Remark:             req.Remark,
	}
	affected, err := s.validateAndNormalizeRelay(relay, 0)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.store.CreateRelay(relay); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if req.TrafficUsed != nil && *req.TrafficUsed > 0 {
		_ = s.store.SetRelayTraffic(relay.ID, *req.TrafficUsed)
		if reloaded, err := s.store.GetRelay(relay.ID); err == nil {
			relay = reloaded
		}
	}
	s.ws.PushConfigToNodes(affected)
	writeJSON(w, http.StatusCreated, relay)
}

func (s *Server) handleUpdateRelay(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid relay id")
		return
	}
	existing, err := s.store.GetRelay(id)
	if err != nil {
		writeError(w, http.StatusNotFound, "relay not found")
		return
	}
	prevAffected := s.collectRelayAffectedNodes(existing)

	var req relayUpsertRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	existing.Name = req.Name
	if req.Enabled != nil {
		existing.Enabled = *req.Enabled
	}
	if strings.TrimSpace(req.EntryType) != "" {
		existing.EntryType = model.NormalizeRelayEntryType(req.EntryType)
	}
	existing.EntryNodeID = req.EntryNodeID
	existing.EntryHost = req.EntryHost
	existing.EntryListen = req.EntryListen
	existing.EntryPort = req.EntryPort
	existing.ShareHost = req.ShareHost
	existing.Network = req.Network
	existing.TargetInboundID = req.TargetInboundID
	existing.TargetAddr = req.TargetAddr
	existing.ExitNodeID = req.ExitNodeID
	existing.ExitInboundID = req.ExitInboundID
	existing.TrafficLimit = max(req.TrafficLimit, 0)
	if strings.TrimSpace(req.TrafficBillingMode) != "" {
		existing.TrafficBillingMode = model.NormalizeTrafficBillingMode(req.TrafficBillingMode)
	}
	existing.TrafficMultiplier = max(req.TrafficMultiplier, 0)
	existing.ResetDay = req.ResetDay
	existing.ExpireAt = req.ExpireAt
	existing.BillingCycle = req.BillingCycle
	existing.Remark = req.Remark

	nextAffected, err := s.validateAndNormalizeRelay(existing, id)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.store.UpdateRelay(existing); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if req.TrafficUsed != nil {
		val := max(*req.TrafficUsed, 0)
		if err := s.store.SetRelayTraffic(existing.ID, val); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if reloaded, err := s.store.GetRelay(existing.ID); err == nil {
			existing = reloaded
		}
	}
	s.ws.PushConfigToNodes(append(prevAffected, nextAffected...))
	writeJSON(w, http.StatusOK, existing)
}

func (s *Server) handleSetRelayEnabled(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid relay id")
		return
	}
	var req struct {
		Enabled *bool `json:"enabled"`
	}
	if err := decodeJSON(r, &req); err != nil || req.Enabled == nil {
		writeError(w, http.StatusBadRequest, "invalid request body: enabled is required")
		return
	}
	existing, err := s.store.GetRelay(id)
	if err != nil {
		writeError(w, http.StatusNotFound, "relay not found")
		return
	}
	if err := s.store.SetRelayEnabled(id, *req.Enabled); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	existing.Enabled = *req.Enabled
	s.ws.PushConfigToNodes(s.collectRelayAffectedNodes(existing))
	writeJSON(w, http.StatusOK, existing)
}

func (s *Server) handleResetRelayTraffic(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid relay id")
		return
	}
	existing, err := s.store.GetRelay(id)
	if err != nil {
		writeError(w, http.StatusNotFound, "relay not found")
		return
	}
	if err := s.store.ResetRelayTraffic(id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.ws.PushConfigToNodes(s.collectRelayAffectedNodes(existing))
	if reloaded, err := s.store.GetRelay(id); err == nil {
		writeJSON(w, http.StatusOK, reloaded)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleDeleteRelay(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid relay id")
		return
	}
	existing, err := s.store.GetRelay(id)
	if err != nil {
		writeError(w, http.StatusNotFound, "relay not found")
		return
	}
	affected := s.collectRelayAffectedNodes(existing)
	if err := s.store.DeleteRelay(id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.ws.PushConfigToNodes(affected)
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (s *Server) collectRelayAffectedNodes(r *model.Relay) []int64 {
	if r == nil {
		return nil
	}
	var ids []int64
	if r.EntryNodeID != nil && *r.EntryNodeID > 0 {
		ids = append(ids, *r.EntryNodeID)
	}
	if r.ExitNodeID != nil && *r.ExitNodeID > 0 {
		ids = append(ids, *r.ExitNodeID)
	}
	if r.TargetInboundID != nil && *r.TargetInboundID > 0 {
		if inb, err := s.store.GetInbound(*r.TargetInboundID); err == nil {
			ids = append(ids, inb.NodeID)
		}
	}
	return ids
}

func (s *Server) validateAndNormalizeRelay(r *model.Relay, excludeID int64) ([]int64, error) {
	r.Name = strings.TrimSpace(r.Name)
	r.EntryType = model.NormalizeRelayEntryType(r.EntryType)
	r.EntryHost = strings.TrimSpace(r.EntryHost)
	r.ShareHost = strings.TrimSpace(r.ShareHost)
	r.EntryListen = strings.TrimSpace(r.EntryListen)
	if r.EntryListen == "" {
		r.EntryListen = "0.0.0.0"
	}
	r.Network = model.NormalizeRelayNetwork(r.Network)
	r.TrafficBillingMode = model.NormalizeTrafficBillingMode(r.TrafficBillingMode)
	if r.TrafficMultiplier < 0 {
		r.TrafficMultiplier = 0
	}
	if r.ResetDay < 1 || r.ResetDay > 31 {
		r.ResetDay = 1
	}
	r.BillingCycle = strings.TrimSpace(r.BillingCycle)
	r.Remark = strings.TrimSpace(r.Remark)

	if r.EntryPort < 1 || r.EntryPort > 65535 {
		return nil, fmt.Errorf("入口端口必须在 1-65535 之间")
	}

	if r.IsExternal() {
		if r.EntryHost == "" {
			return nil, fmt.Errorf("请填写外部中转的入口地址")
		}
		if r.TargetInboundID == nil || *r.TargetInboundID <= 0 {
			return nil, fmt.Errorf("外部中转必须绑定一个落地入站以便统计隧道流量")
		}
		inb, err := s.store.GetInbound(*r.TargetInboundID)
		if err != nil {
			return nil, fmt.Errorf("目标落地入站不存在")
		}
		if mihomogen.IsLoopbackListen(inb.Listen) {
			return nil, fmt.Errorf("外部中转无法连接仅监听本机回环 (127.0.0.1) 的入站，请选择监听公网地址的入站")
		}
		r.EntryNodeID = nil
		r.TargetAddr = ""
		r.ExitNodeID = nil
		r.ExitInboundID = nil
		return []int64{inb.NodeID}, nil
	}

	if r.EntryNodeID == nil || *r.EntryNodeID <= 0 {
		return nil, fmt.Errorf("请选择入口节点")
	}
	entryNodeID := *r.EntryNodeID
	if _, err := s.store.GetNode(entryNodeID); err != nil {
		return nil, fmt.Errorf("入口节点不存在")
	}
	r.EntryHost = ""

	relayConflict, err := s.store.HasRelayPortConflict(entryNodeID, r.EntryPort, excludeID)
	if err != nil {
		return nil, err
	}
	if relayConflict {
		return nil, fmt.Errorf("入口节点端口 %d 已被其他中转规则占用", r.EntryPort)
	}
	inboundConflict, err := s.store.HasInboundPortConflict(entryNodeID, r.EntryPort, 0)
	if err != nil {
		return nil, err
	}
	if inboundConflict {
		return nil, fmt.Errorf("入口节点端口 %d 已被入站协议占用", r.EntryPort)
	}

	affected := []int64{entryNodeID}

	var targetInbound *model.Inbound
	if r.TargetInboundID != nil && *r.TargetInboundID > 0 {
		inb, err := s.store.GetInbound(*r.TargetInboundID)
		if err != nil {
			return nil, fmt.Errorf("目标落地入站不存在")
		}
		targetInbound = inb
		r.TargetAddr = ""
		if targetInbound.NodeID == entryNodeID {
			return nil, fmt.Errorf("入口节点与目标落地节点不能为同一台服务器")
		}
		if mihomogen.IsLoopbackListen(targetInbound.Listen) {
			if r.ExitNodeID == nil || *r.ExitNodeID != targetInbound.NodeID {
				return nil, fmt.Errorf("目标入站仅监听本机回环地址，必须通过出口指向落地节点的加密隧道对接")
			}
		}
		affected = append(affected, targetInbound.NodeID)
	} else {
		r.TargetInboundID = nil
		r.TargetAddr = strings.TrimSpace(r.TargetAddr)
		if r.TargetAddr == "" {
			return nil, fmt.Errorf("请选择目标落地入站或填写外部目标地址")
		}
		host, portStr, err := net.SplitHostPort(r.TargetAddr)
		if err != nil || strings.TrimSpace(host) == "" {
			return nil, fmt.Errorf("目标地址格式无效，需为 host:port")
		}
		portNum, err := strconv.Atoi(portStr)
		if err != nil || portNum < 1 || portNum > 65535 {
			return nil, fmt.Errorf("目标端口必须在 1-65535 之间")
		}
	}

	if r.ExitNodeID != nil && *r.ExitNodeID > 0 {
		if *r.ExitNodeID == entryNodeID {
			return nil, fmt.Errorf("隧道出口节点不能与入口节点相同")
		}
		if _, err := s.store.GetNode(*r.ExitNodeID); err != nil {
			return nil, fmt.Errorf("隧道出口节点不存在")
		}
		affected = append(affected, *r.ExitNodeID)

		exitInbounds, err := s.store.ListInboundsByNode(*r.ExitNodeID)
		if err != nil {
			return nil, err
		}
		if r.ExitInboundID != nil && *r.ExitInboundID > 0 {
			exitInb, err := s.store.GetInbound(*r.ExitInboundID)
			if err != nil || exitInb.NodeID != *r.ExitNodeID {
				return nil, fmt.Errorf("指定的隧道出口入站不存在或不属于出口节点")
			}
			if targetInbound != nil && exitInb.ID == targetInbound.ID {
				return nil, fmt.Errorf("隧道出口入站不能与目标落地入站为同一入站，请新建或选择另一个入站用于隧道连接")
			}
		} else {
			r.ExitInboundID = nil
			var targetID int64
			if targetInbound != nil {
				targetID = targetInbound.ID
			}
			if mihomogen.ResolveRelayExitInbound(r, *r.ExitNodeID, targetID, exitInbounds) == nil {
				return nil, fmt.Errorf("隧道出口节点上没有可用于隧道连接的已启用入站（不能复用目标落地入站本身）")
			}
		}
	} else {
		r.ExitNodeID = nil
		r.ExitInboundID = nil
	}

	return affected, nil
}
