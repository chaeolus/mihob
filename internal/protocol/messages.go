package protocol

import (
	"encoding/json"

	"github.com/mihob/mihob/internal/warp"
)

const (
	// MaxHubWSReadBytes is the maximum WebSocket frame size accepted by the Hub from an Agent.
	MaxHubWSReadBytes = 2 * 1024 * 1024

	MsgHello              = "hello"
	MsgHeartbeat          = "heartbeat"
	MsgPushConfig         = "push_config"
	MsgConfigAck          = "config_ack"
	MsgKickUser           = "kick_user"
	MsgRestartMihomo      = "restart_mihomo"
	MsgWARPRegister       = "warp_register"
	MsgWARPRegisterAck    = "warp_register_ack"
	MsgProxyDelay         = "proxy_delay"
	MsgProxyDelayAck      = "proxy_delay_ack"
	MsgGetConnections     = "get_connections"
	MsgGetConnectionsAck  = "get_connections_ack"
	MsgCloseConnection    = "close_connection"
	MsgCloseConnectionAck = "close_connection_ack"
	MsgGetKernelInfo      = "get_kernel_info"
	MsgGetKernelInfoAck   = "get_kernel_info_ack"
	MsgLogSubscribe       = "log_subscribe"
	MsgLogUnsubscribe     = "log_unsubscribe"
	MsgLogEvent           = "log_event"
	MsgTrafficReport      = "traffic_report"
	MsgCommandAck         = "command_ack"
	MsgPing               = "ping"
	MsgPong               = "pong"
)

type Envelope struct {
	Type      string          `json:"type"`
	RequestID string          `json:"request_id,omitempty"`
	Payload   json.RawMessage `json:"payload,omitempty"`
}

func NewEnvelope(msgType, requestID string, payload any) (*Envelope, error) {
	var raw json.RawMessage
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			return nil, err
		}
		raw = b
	}
	return &Envelope{
		Type:      msgType,
		RequestID: requestID,
		Payload:   raw,
	}, nil
}

type HelloPayload struct {
	AgentVersion  string `json:"agent_version"`
	MihomoVersion string `json:"mihomo_version"`
	OS            string `json:"os"`
	Arch          string `json:"arch"`
	Hostname      string `json:"hostname"`
}

type HeartbeatPayload struct {
	MihomoRunning       bool     `json:"mihomo_running"`
	MihomoVersion       string   `json:"mihomo_version"`
	CPUPercent          float64  `json:"cpu_percent"`
	MemUsed             uint64   `json:"mem_used"`
	MemTotal            uint64   `json:"mem_total"`
	MihomoMemUsed       uint64   `json:"mihomo_mem_used"`
	ActiveConnections   int      `json:"active_connections"`
	UpRate              int64    `json:"up_rate"`
	DownRate            int64    `json:"down_rate"`
	NicUpRate           int64    `json:"nic_up_rate"`
	NicDownRate         int64    `json:"nic_down_rate"`
	NicName             string   `json:"nic_name,omitempty"`
	AvailableInterfaces []string `json:"available_interfaces,omitempty"`
	ConfigHash          string   `json:"config_hash"`
	UptimeSec           int64    `json:"uptime_sec"`
}

type CertFile struct {
	ID      int64  `json:"id"`
	CertPEM string `json:"cert_pem"`
	KeyPEM  string `json:"key_pem"`
}

type PushConfigPayload struct {
	ConfigYAML         string     `json:"config_yaml"`
	ConfigHash         string     `json:"config_hash"`
	Certs              []CertFile `json:"certs"`
	TrafficInterface   string     `json:"traffic_interface,omitempty"`
	DomainStatsEnabled bool       `json:"domain_stats_enabled,omitempty"`
}

type ConfigAckPayload struct {
	Success    bool   `json:"success"`
	ConfigHash string `json:"config_hash"`
	Error      string `json:"error,omitempty"`
}

type KickUserPayload struct {
	Identifiers []string `json:"identifiers"`
}

type UserTrafficDelta struct {
	InboundName string `json:"inbound_name"`
	InboundUser string `json:"inbound_user"`
	Upload      int64  `json:"upload"`
	Download    int64  `json:"download"`
}

type InboundTrafficDelta struct {
	InboundName string `json:"inbound_name"`
	Upload      int64  `json:"upload"`
	Download    int64  `json:"download"`
}

type DomainTrafficDelta struct {
	InboundName string `json:"inbound_name,omitempty"`
	InboundUser string `json:"inbound_user,omitempty"`
	Domain      string `json:"domain"`
	Upload      int64  `json:"upload"`
	Download    int64  `json:"download"`
}

type TrafficReportPayload struct {
	NodeUpload   int64                 `json:"node_upload"`
	NodeDownload int64                 `json:"node_download"`
	NicUpload    int64                 `json:"nic_upload"`
	NicDownload  int64                 `json:"nic_download"`
	NicAvailable bool                  `json:"nic_available,omitempty"`
	Users        []UserTrafficDelta    `json:"users"`
	Inbounds     []InboundTrafficDelta `json:"inbounds,omitempty"`
	Domains      []DomainTrafficDelta  `json:"domains,omitempty"`
}

type CommandAckPayload struct {
	Success bool   `json:"success"`
	Message string `json:"message,omitempty"`
	Error   string `json:"error,omitempty"`
}

type WARPRegisterPayload struct {
	Protocol string `json:"protocol"` // "wireguard" | "masque"
	License  string `json:"license,omitempty"`
	JWT      string `json:"jwt,omitempty"`
}

type WARPRegisterAckPayload struct {
	Success bool         `json:"success"`
	Result  *warp.Result `json:"result,omitempty"`
	Error   string       `json:"error,omitempty"`
}

type ProxyDelayPayload struct {
	ProxyNames []string `json:"proxy_names"`
	TestURL    string   `json:"test_url,omitempty"`
	TimeoutMs  int      `json:"timeout_ms,omitempty"`
}

type ProxyDelayResult struct {
	Delay int    `json:"delay"` // milliseconds; 0 when failed
	Error string `json:"error,omitempty"`
}

type ProxyDelayAckPayload struct {
	Success bool                        `json:"success"`
	Results map[string]ProxyDelayResult `json:"results,omitempty"`
	Error   string                      `json:"error,omitempty"`
}

type GetConnectionsPayload struct {
	Limit int `json:"limit,omitempty"`
}

type ConnectionItem struct {
	ID            string   `json:"id"`
	Network       string   `json:"network"`
	Type          string   `json:"type"`
	SourceIP      string   `json:"source_ip"`
	SourcePort    string   `json:"source_port"`
	Host          string   `json:"host"`
	SniffHost     string   `json:"sniff_host"`
	DestinationIP string   `json:"destination_ip"`
	DestPort      string   `json:"destination_port"`
	InboundName   string   `json:"inbound_name"`
	InboundUser   string   `json:"inbound_user"`
	Username      string   `json:"username,omitempty"`
	Rule          string   `json:"rule"`
	RulePayload   string   `json:"rule_payload"`
	Chains        []string `json:"chains"`
	Upload        int64    `json:"upload"`
	Download      int64    `json:"download"`
	UpRate        int64    `json:"up_rate"`
	DownRate      int64    `json:"down_rate"`
	Start         string   `json:"start"`
}

type ConnectionsSnapshotPayload struct {
	Success       bool             `json:"success"`
	TotalCount    int              `json:"total_count"`
	Truncated     bool             `json:"truncated,omitempty"`
	UploadTotal   int64            `json:"upload_total"`
	DownloadTotal int64            `json:"download_total"`
	Memory        uint64           `json:"memory"`
	Connections   []ConnectionItem `json:"connections"`
	Error         string           `json:"error,omitempty"`
}

type CloseConnectionPayload struct {
	ConnectionID string `json:"connection_id,omitempty"`
	All          bool   `json:"all,omitempty"`
}

type GetKernelInfoPayload struct {
	RuleLimit int `json:"rule_limit,omitempty"`
}

type KernelProxyInfo struct {
	Name      string   `json:"name"`
	Type      string   `json:"type"`
	Alive     bool     `json:"alive"`
	UDP       bool     `json:"udp"`
	Now       string   `json:"now,omitempty"`
	All       []string `json:"all,omitempty"`
	LastDelay int      `json:"last_delay,omitempty"`
}

type KernelRuleInfo struct {
	Type    string `json:"type"`
	Payload string `json:"payload"`
	Proxy   string `json:"proxy"`
}

type KernelRuleProviderInfo struct {
	Name        string `json:"name"`
	Behavior    string `json:"behavior"`
	Format      string `json:"format"`
	VehicleType string `json:"vehicle_type"`
	RuleCount   int    `json:"rule_count"`
	UpdatedAt   string `json:"updated_at,omitempty"`
}

type KernelInfoPayload struct {
	Success       bool                     `json:"success"`
	Proxies       []KernelProxyInfo        `json:"proxies"`
	RulesTotal    int                      `json:"rules_total"`
	Rules         []KernelRuleInfo         `json:"rules"`
	RuleProviders []KernelRuleProviderInfo `json:"rule_providers"`
	Error         string                   `json:"error,omitempty"`
}

type LogSubscribePayload struct {
	SessionID string `json:"session_id"`
	Level     string `json:"level,omitempty"`
}

type LogUnsubscribePayload struct {
	SessionID string `json:"session_id"`
}

type LogEventPayload struct {
	SessionID string `json:"session_id"`
	Time      string `json:"time"`
	Level     string `json:"level"`
	Payload   string `json:"payload"`
}
