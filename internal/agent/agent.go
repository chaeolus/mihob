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
	cfg       Config
	sup       *MihomoSupervisor
	cfSup     *CloudflaredSupervisor
	collector *TrafficCollector
	nic       *NICCollector
	startedAt time.Time
}

func New(cfg Config) *Agent {
	sup := NewMihomoSupervisor(cfg.MihomoBin, cfg.DataDir)
	return &Agent{
		cfg:       cfg,
		sup:       sup,
		cfSup:     NewCloudflaredSupervisor(cfg.Cloudflared),
		collector: NewTrafficCollector(sup),
		nic:       NewNICCollector(),
		startedAt: time.Now(),
	}
}

func (a *Agent) Run(ctx context.Context) error {
	if err := a.sup.Start(ctx); err != nil {
		return fmt.Errorf("start mihomo supervisor: %w", err)
	}
	pendingTrafficPath := filepath.Join(a.cfg.DataDir, "pending-traffic.json")
	a.collector.LoadPending(pendingTrafficPath)
	defer func() {
		if err := a.collector.SavePending(pendingTrafficPath); err != nil {
			log.Printf("[agent] failed to persist pending traffic on exit: %v", err)
		}
	}()
	a.cfSup.Start(ctx)
	a.collector.Start(ctx)
	a.nic.Start(ctx)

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
	conn, _, err := dialer.DialContext(ctx, wsURL, header)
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

	// Dedicated serialized worker for applying pushed configs so slow validations
	// or reloads never block the WS read loop (and Pong processing).
	configCh := make(chan configApplyJob, 16)
	go func() {
		for {
			select {
			case <-sessionCtx.Done():
				return
			case job := <-configCh:
				a.nic.SetTargetInterface(job.payload.TrafficInterface)
				a.collector.SetDomainStatsEnabled(job.payload.DomainStatsEnabled)
				log.Printf("[agent] applying pushed config (hash=%.12s, certs=%d)", job.payload.ConfigHash, len(job.payload.Certs))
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
				conns, upRate, downRate, memUsed := a.collector.SnapshotLive()
				nicName, availIfaces, nicUpRate, nicDownRate := a.nic.SnapshotLive()
				if err := sendEnv(protocol.MsgHeartbeat, "", protocol.HeartbeatPayload{
					MihomoRunning:       running,
					MihomoVersion:       mVer,
					MemUsed:             memUsed,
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
				kicked := a.sup.KickUsers(p.Identifiers)
				log.Printf("[agent] kicked %d active connections for %v", kicked, p.Identifiers)
			}

		case protocol.MsgRestartMihomo:
			log.Printf("[agent] restarting mihomo by hub command")
			a.sup.Restart()

		case protocol.MsgUpgradeMihomo:
			var p protocol.UpgradeMihomoPayload
			if err := json.Unmarshal(env.Payload, &p); err != nil {
				_ = sendEnv(protocol.MsgUpgradeAck, env.RequestID, protocol.UpgradeAckPayload{
					Success: false,
					Error:   "invalid upgrade payload",
				})
				continue
			}
			reqID := env.RequestID
			go func(payload protocol.UpgradeMihomoPayload, id string) {
				ver, err := a.sup.UpgradeMihomo(sessionCtx, a.cfg.HubURL, a.cfg.NodeToken, &payload)
				ack := protocol.UpgradeAckPayload{
					Success: err == nil,
					Version: ver,
				}
				if err != nil {
					ack.Error = err.Error()
					log.Printf("[agent] mihomo upgrade to %s failed: %v", payload.Version, err)
				}
				_ = sendEnv(protocol.MsgUpgradeAck, id, ack)
			}(p, reqID)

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
		}
	}
}
