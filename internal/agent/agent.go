package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"github.com/mihob/mihob/internal/protocol"
	"github.com/mihob/mihob/internal/warp"
)

type Config struct {
	HubURL      string
	NodeToken   string
	DataDir     string
	MihomoBin   string
	Version     string
	Cloudflared CloudflaredConfig
}

type Agent struct {
	cfg        Config
	sup        *MihomoSupervisor
	cfSup      *CloudflaredSupervisor
	collector  *TrafficCollector
	nic        *NICCollector
	sysMetrics *SysMetricsCollector
	startedAt  time.Time
}

func New(cfg Config) *Agent {
	sup := NewMihomoSupervisor(cfg.MihomoBin, cfg.DataDir)
	return &Agent{
		cfg:        cfg,
		sup:        sup,
		cfSup:      NewCloudflaredSupervisor(cfg.Cloudflared),
		collector:  NewTrafficCollector(sup),
		nic:        NewNICCollector(),
		sysMetrics: NewSysMetricsCollector(),
		startedAt:  time.Now(),
	}
}

func (a *Agent) Run(ctx context.Context) error {
	runCtx, runCancel := context.WithCancel(ctx)
	if err := a.sup.Start(runCtx); err != nil {
		runCancel()
		return fmt.Errorf("start mihomo supervisor: %w", err)
	}
	pendingTrafficPath := filepath.Join(a.cfg.DataDir, "pending-traffic.json")
	nicUp, nicDown := a.collector.LoadPending(pendingTrafficPath)
	if nicUp > 0 || nicDown > 0 {
		a.nic.Restore(nicUp, nicDown)
	}
	defer func() {
		runCancel()
		a.collector.Wait()
		a.nic.Wait()
		a.sup.Wait()
		nUp, nDown, _ := a.nic.Drain()
		if err := a.collector.SavePending(pendingTrafficPath, nUp, nDown); err != nil {
			log.Printf("[agent] failed to persist pending traffic on exit: %v", err)
		}
	}()
	a.cfSup.Start(runCtx)
	a.collector.Start(runCtx)
	a.nic.Start(runCtx)
	a.sysMetrics.Start(runCtx)

	wsURL, err := buildAgentWSURL(a.cfg.HubURL)
	if err != nil {
		return err
	}

	backoff := time.Second
	for {
		select {
		case <-ctx.Done():
			return nil
		default:
		}

		log.Printf("[agent] connecting to hub %s ...", wsURL)
		startedAt := time.Now()
		err := a.connectAndServe(ctx, wsURL)
		if ctx.Err() != nil {
			return nil
		}
		if time.Since(startedAt) >= 30*time.Second {
			backoff = time.Second
		}
		log.Printf("[agent] disconnected: %v; reconnecting in %s", err, backoff)
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(backoff):
		}
		backoff *= 2
		if backoff > 30*time.Second {
			backoff = 30 * time.Second
		}
	}
}

func buildAgentWSURL(hubURL string) (string, error) {
	u, err := url.Parse(strings.TrimRight(strings.TrimSpace(hubURL), "/"))
	if err != nil {
		return "", err
	}
	switch u.Scheme {
	case "https":
		u.Scheme = "wss"
	case "http", "":
		u.Scheme = "ws"
	}
	u.Path = strings.TrimRight(u.Path, "/") + "/ws/agent"
	return u.String(), nil
}

const (
	agentWSReadLimit  = 4 * 1024 * 1024 // 4 MiB max inbound hub frame
	agentWSPongWait   = 35 * time.Second
	agentWSPingPeriod = 10 * time.Second
)

type configApplyJob struct {
	reqID   string
	payload protocol.PushConfigPayload
}

func (a *Agent) connectAndServe(ctx context.Context, wsURL string) error {
	header := http.Header{}
	header.Set("X-Node-Token", a.cfg.NodeToken)

	dialer := websocket.Dialer{HandshakeTimeout: 15 * time.Second}
	conn, resp, err := dialer.DialContext(ctx, wsURL, header)
	if resp != nil && resp.Body != nil {
		_ = resp.Body.Close()
	}
	if err != nil {
		return err
	}
	defer conn.Close()

	conn.SetReadLimit(agentWSReadLimit)
	_ = conn.SetReadDeadline(time.Now().Add(agentWSPongWait))
	conn.SetPongHandler(func(string) error {
		_ = conn.SetReadDeadline(time.Now().Add(agentWSPongWait))
		return nil
	})

	var writeMu sync.Mutex
	sendEnv := func(msgType, reqID string, payload any) error {
		env, err := protocol.NewEnvelope(msgType, reqID, payload)
		if err != nil {
			return err
		}
		writeMu.Lock()
		defer writeMu.Unlock()
		_ = conn.SetWriteDeadline(time.Now().Add(15 * time.Second))
		return conn.WriteJSON(env)
	}
	sendPing := func() error {
		writeMu.Lock()
		defer writeMu.Unlock()
		return conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(10*time.Second))
	}

	// Send Hello
	hostname, _ := os.Hostname()
	_, mihomoVer, _ := a.sup.Status()
	_ = sendEnv(protocol.MsgHello, "", protocol.HelloPayload{
		AgentVersion:  a.cfg.Version,
		MihomoVersion: mihomoVer,
		OS:            runtime.GOOS,
		Arch:          runtime.GOARCH,
		Hostname:      hostname,
	})
	log.Printf("[agent] connected to hub successfully")

	sessionCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	// Unblock conn.ReadJSON immediately whenever the session or parent context is cancelled.
	go func() {
		<-sessionCtx.Done()
		_ = conn.Close()
	}()

	const (
		maxAgentLogSessions = 4
		agentLogSessionTTL  = 15 * time.Minute
	)
	var logMu sync.Mutex
	logCancels := make(map[string]context.CancelFunc)
	stopLogSession := func(id string) {
		logMu.Lock()
		cancelFn, ok := logCancels[id]
		if ok {
			delete(logCancels, id)
		}
		logMu.Unlock()
		if ok && cancelFn != nil {
			cancelFn()
		}
	}
	defer func() {
		logMu.Lock()
		fns := make([]context.CancelFunc, 0, len(logCancels))
		for id, fn := range logCancels {
			fns = append(fns, fn)
			delete(logCancels, id)
		}
		logMu.Unlock()
		for _, fn := range fns {
			fn()
		}
	}()

	// Dedicated serialized worker for applying pushed configs so slow validations
	// or reloads never block the WS read loop (and Pong processing).
	configCh := make(chan configApplyJob, 16)
	go func() {
		for {
			select {
			case <-sessionCtx.Done():
				return
			case job := <-configCh:
				// Coalesce burst pushes to apply only the newest queued config.
				superseded := make([]string, 0, 4)
			drainLoop:
				for {
					select {
					case newer := <-configCh:
						if job.reqID != "" {
							superseded = append(superseded, job.reqID)
						}
						job = newer
					default:
						break drainLoop
					}
				}
				a.nic.SetTargetInterface(job.payload.TrafficInterface)
				a.collector.SetDomainStatsEnabled(job.payload.DomainStatsEnabled)
				log.Printf("[agent] applying pushed config (hash=%.12s, certs=%d, coalesced=%d)", job.payload.ConfigHash, len(job.payload.Certs), len(superseded))
				err := a.sup.ApplyConfig(sessionCtx, &job.payload)
				ack := protocol.ConfigAckPayload{
					Success:    err == nil,
					ConfigHash: job.payload.ConfigHash,
				}
				if err != nil {
					ack.Error = err.Error()
					log.Printf("[agent] config apply failed: %v", err)
				} else {
					log.Printf("[agent] config applied & reloaded successfully")
				}
				for _, oldReqID := range superseded {
					_ = sendEnv(protocol.MsgConfigAck, oldReqID, ack)
				}
				_ = sendEnv(protocol.MsgConfigAck, job.reqID, ack)
			}
		}
	}()

	// Heartbeat + traffic report + WS ping loop
	go func() {
		hbTicker := time.NewTicker(5 * time.Second)
		trTicker := time.NewTicker(10 * time.Second)
		pingTicker := time.NewTicker(agentWSPingPeriod)
		defer hbTicker.Stop()
		defer trTicker.Stop()
		defer pingTicker.Stop()
		for {
			select {
			case <-sessionCtx.Done():
				return
			case <-pingTicker.C:
				if err := sendPing(); err != nil {
					cancel()
					return
				}
			case <-hbTicker.C:
				running, mVer, cfgHash := a.sup.Status()
				if running && mVer == "" {
					a.sup.RefreshVersionAsync()
				}
				conns, upRate, downRate, mihomoMem := a.collector.SnapshotLive()
				cpuPct, hostMemUsed, hostMemTotal := a.sysMetrics.Snapshot()
				nicName, availIfaces, nicUpRate, nicDownRate := a.nic.SnapshotLive()
				if err := sendEnv(protocol.MsgHeartbeat, "", protocol.HeartbeatPayload{
					MihomoRunning:       running,
					MihomoVersion:       mVer,
					CPUPercent:          cpuPct,
					MemUsed:             hostMemUsed,
					MemTotal:            hostMemTotal,
					MihomoMemUsed:       mihomoMem,
					ActiveConnections:   conns,
					UpRate:              upRate,
					DownRate:            downRate,
					NicUpRate:           nicUpRate,
					NicDownRate:         nicDownRate,
					NicName:             nicName,
					AvailableInterfaces: availIfaces,
					ConfigHash:          cfgHash,
					UptimeSec:           int64(time.Since(a.startedAt).Seconds()),
				}); err != nil {
					cancel()
					return
				}
			case <-trTicker.C:
				rep := a.collector.DrainReport()
				nicUp, nicDown, nicOK := a.nic.Drain()
				if rep == nil && nicOK && (nicUp > 0 || nicDown > 0) {
					rep = &protocol.TrafficReportPayload{}
				}
				if rep != nil {
					rep.NicUpload = nicUp
					rep.NicDownload = nicDown
					rep.NicAvailable = nicOK
					if err := sendEnv(protocol.MsgTrafficReport, "", rep); err != nil {
						a.collector.RestoreReport(rep)
						if nicOK {
							a.nic.Restore(nicUp, nicDown)
						}
						cancel()
						return
					}
				}
			}
		}
	}()

	// Read loop
	for {
		var env protocol.Envelope
		if err := conn.ReadJSON(&env); err != nil {
			return err
		}
		_ = conn.SetReadDeadline(time.Now().Add(agentWSPongWait))
		switch env.Type {
		case protocol.MsgPushConfig:
			var p protocol.PushConfigPayload
			if err := json.Unmarshal(env.Payload, &p); err != nil {
				continue
			}
			select {
			case configCh <- configApplyJob{reqID: env.RequestID, payload: p}:
			default:
				// Drop oldest queued config if burst exceeds buffer, keeping latest.
				select {
				case <-configCh:
				default:
				}
				select {
				case configCh <- configApplyJob{reqID: env.RequestID, payload: p}:
				case <-sessionCtx.Done():
					return sessionCtx.Err()
				}
			}

		case protocol.MsgKickUser:
			var p protocol.KickUserPayload
			if err := json.Unmarshal(env.Payload, &p); err == nil {
				go func(idents []string) {
					kCtx, kCancel := context.WithTimeout(sessionCtx, 15*time.Second)
					defer kCancel()
					kicked := a.sup.KickUsers(kCtx, idents)
					log.Printf("[agent] kicked %d active connections for %v", kicked, idents)
				}(p.Identifiers)
			}

		case protocol.MsgRestartMihomo:
			log.Printf("[agent] restarting mihomo by hub command")
			a.sup.Restart()

		case protocol.MsgWARPRegister:
			var p protocol.WARPRegisterPayload
			if err := json.Unmarshal(env.Payload, &p); err != nil {
				_ = sendEnv(protocol.MsgWARPRegisterAck, env.RequestID, protocol.WARPRegisterAckPayload{
					Success: false,
					Error:   "invalid warp_register payload",
				})
				continue
			}
			reqID := env.RequestID
			go func(payload protocol.WARPRegisterPayload, id string) {
				regCtx, regCancel := context.WithTimeout(sessionCtx, 24*time.Second)
				defer regCancel()
				res, err := warp.Register(regCtx, payload.Protocol, payload.License, payload.JWT)
				ack := protocol.WARPRegisterAckPayload{
					Success: err == nil,
					Result:  res,
				}
				if err != nil {
					ack.Error = err.Error()
					log.Printf("[agent] WARP (%s) registration failed: %v", payload.Protocol, err)
				} else {
					log.Printf("[agent] WARP (%s) registered successfully", payload.Protocol)
				}
				_ = sendEnv(protocol.MsgWARPRegisterAck, id, ack)
			}(p, reqID)

		case protocol.MsgProxyDelay:
			var p protocol.ProxyDelayPayload
			if err := json.Unmarshal(env.Payload, &p); err != nil {
				_ = sendEnv(protocol.MsgProxyDelayAck, env.RequestID, protocol.ProxyDelayAckPayload{
					Success: false,
					Error:   "invalid proxy_delay payload",
				})
				continue
			}
			reqID := env.RequestID
			go func(payload protocol.ProxyDelayPayload, id string) {
				probeCtx, probeCancel := context.WithTimeout(sessionCtx, 20*time.Second)
				defer probeCancel()
				results := a.sup.ProbeProxyDelays(probeCtx, payload.ProxyNames, payload.TestURL, payload.TimeoutMs)
				_ = sendEnv(protocol.MsgProxyDelayAck, id, protocol.ProxyDelayAckPayload{
					Success: true,
					Results: results,
				})
			}(p, reqID)

		case protocol.MsgGetConnections:
			var p protocol.GetConnectionsPayload
			_ = json.Unmarshal(env.Payload, &p)
			snap := a.collector.SnapshotConnections(p.Limit)
			_ = sendEnv(protocol.MsgGetConnectionsAck, env.RequestID, snap)

		case protocol.MsgCloseConnection:
			var p protocol.CloseConnectionPayload
			if err := json.Unmarshal(env.Payload, &p); err != nil {
				_ = sendEnv(protocol.MsgCloseConnectionAck, env.RequestID, protocol.CommandAckPayload{
					Success: false,
					Error:   "invalid close_connection payload",
				})
				continue
			}
			reqID := env.RequestID
			go func(payload protocol.CloseConnectionPayload, id string) {
				opCtx, opCancel := context.WithTimeout(sessionCtx, 8*time.Second)
				defer opCancel()
				err := a.sup.CloseConnection(opCtx, payload.ConnectionID, payload.All)
				ack := protocol.CommandAckPayload{Success: err == nil}
				if err != nil {
					ack.Error = err.Error()
				}
				_ = sendEnv(protocol.MsgCloseConnectionAck, id, ack)
			}(p, reqID)

		case protocol.MsgGetKernelInfo:
			var p protocol.GetKernelInfoPayload
			_ = json.Unmarshal(env.Payload, &p)
			reqID := env.RequestID
			go func(payload protocol.GetKernelInfoPayload, id string) {
				opCtx, opCancel := context.WithTimeout(sessionCtx, 10*time.Second)
				defer opCancel()
				info, err := a.sup.FetchKernelInfo(opCtx, payload.RuleLimit)
				if err != nil {
					_ = sendEnv(protocol.MsgGetKernelInfoAck, id, protocol.KernelInfoPayload{
						Success: false,
						Error:   err.Error(),
					})
					return
				}
				_ = sendEnv(protocol.MsgGetKernelInfoAck, id, info)
			}(p, reqID)

		case protocol.MsgLogSubscribe:
			var p protocol.LogSubscribePayload
			if err := json.Unmarshal(env.Payload, &p); err != nil || strings.TrimSpace(p.SessionID) == "" {
				continue
			}
			sid := strings.TrimSpace(p.SessionID)
			logMu.Lock()
			if old, exists := logCancels[sid]; exists {
				old()
				delete(logCancels, sid)
			}
			if len(logCancels) >= maxAgentLogSessions {
				logMu.Unlock()
				_ = sendEnv(protocol.MsgLogEvent, "", protocol.LogEventPayload{
					SessionID: sid,
					Time:      time.Now().UTC().Format(time.RFC3339),
					Level:     "error",
					Payload:   "too many concurrent log streams on agent",
				})
				continue
			}
			logCtx, logCancel := context.WithTimeout(sessionCtx, agentLogSessionTTL)
			logCancels[sid] = logCancel
			logMu.Unlock()

			go func(sessionID, level string, lCtx context.Context) {
				defer stopLogSession(sessionID)
				logConn, err := a.sup.DialLogsWS(lCtx, level)
				if err != nil {
					if lCtx.Err() == nil {
						_ = sendEnv(protocol.MsgLogEvent, "", protocol.LogEventPayload{
							SessionID: sessionID,
							Time:      time.Now().UTC().Format(time.RFC3339),
							Level:     "error",
							Payload:   "failed to connect mihomo log stream: " + err.Error(),
						})
					}
					return
				}
				defer logConn.Close()
				go func() {
					<-lCtx.Done()
					_ = logConn.Close()
				}()
				for {
					var entry struct {
						Type    string `json:"type"`
						Payload string `json:"payload"`
					}
					if err := logConn.ReadJSON(&entry); err != nil {
						return
					}
					if err := sendEnv(protocol.MsgLogEvent, "", protocol.LogEventPayload{
						SessionID: sessionID,
						Time:      time.Now().UTC().Format(time.RFC3339),
						Level:     entry.Type,
						Payload:   entry.Payload,
					}); err != nil {
						return
					}
				}
			}(sid, p.Level, logCtx)

		case protocol.MsgLogUnsubscribe:
			var p protocol.LogUnsubscribePayload
			if err := json.Unmarshal(env.Payload, &p); err == nil && strings.TrimSpace(p.SessionID) != "" {
				stopLogSession(strings.TrimSpace(p.SessionID))
			}
		}
	}
}
