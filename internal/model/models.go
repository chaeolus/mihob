package model

import (
	"encoding/json"
	"slices"
	"strings"
	"time"
)

const (
	ProtoVLESS       = "vless"
	ProtoVMess       = "vmess"
	ProtoTrojan      = "trojan"
	ProtoHysteria2   = "hysteria2"
	ProtoTUIC        = "tuic"
	ProtoAnyTLS      = "anytls"
	ProtoShadowsocks = "shadowsocks"
	ProtoMieru       = "mieru"
	ProtoTrustTunnel = "trusttunnel"
	ProtoNaive       = "naive"
	ProtoShadowQuic  = "shadowquic"
	ProtoSnell       = "snell"
	ProtoSudoku      = "sudoku"
	ProtoHTTP        = "http"
	ProtoSocks       = "socks"
	ProtoMixed       = "mixed"
)

var SupportedProtocols = []string{
	ProtoVLESS,
	ProtoVMess,
	ProtoTrojan,
	ProtoHysteria2,
	ProtoTUIC,
	ProtoAnyTLS,
	ProtoShadowsocks,
	ProtoMieru,
	ProtoTrustTunnel,
	ProtoNaive,
	ProtoShadowQuic,
	ProtoSnell,
	ProtoSudoku,
	ProtoHTTP,
	ProtoSocks,
	ProtoMixed,
}

func IsValidProtocol(p string) bool {
	return slices.Contains(SupportedProtocols, p)
}

const (
	TemplateKindClient           = "client"
	TemplateKindServer           = "server"
	RelayUsername                = "_mihob_relay"
	TrafficSourceMihomo          = "mihomo"
	TrafficSourceInterface       = "interface"
	TrafficBillingBidirectional  = "bidirectional"
	TrafficBillingOutbound       = "outbound"
	TrafficBillingInbound        = "inbound"
	TrafficBillingMax            = "max"
	TrafficBillingUnidirectional = "unidirectional" // normalized alias for outbound
)

func NormalizeTrafficSource(s string) string {
	if strings.EqualFold(strings.TrimSpace(s), TrafficSourceInterface) {
		return TrafficSourceInterface
	}
	return TrafficSourceMihomo
}

func NormalizeTrafficBillingMode(m string) string {
	switch strings.ToLower(strings.TrimSpace(m)) {
	case TrafficBillingOutbound, TrafficBillingUnidirectional:
		return TrafficBillingOutbound
	case TrafficBillingInbound:
		return TrafficBillingInbound
	case TrafficBillingMax:
		return TrafficBillingMax
	default:
		return TrafficBillingBidirectional
	}
}

func NormalizeTemplateKind(kind string) string {
	if kind == TemplateKindServer {
		return TemplateKindServer
	}
	return TemplateKindClient
}

func IsValidServerLogLevel(level string) bool {
	switch level {
	case "", "silent", "error", "warning", "info", "debug":
		return true
	default:
		return false
	}
}

type Admin struct {
	ID           int64     `json:"id"`
	Username     string    `json:"username"`
	PasswordHash string    `json:"-"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

type TrafficQuota struct {
	TrafficLimit       int64      `json:"traffic_limit"`
	TrafficUsed        int64      `json:"traffic_used"`
	UploadUsed         int64      `json:"upload_used"`
	DownloadUsed       int64      `json:"download_used"`
	TrafficBillingMode string     `json:"traffic_billing_mode"`
	TrafficMultiplier  float64    `json:"traffic_multiplier"`
	ResetDay           int        `json:"reset_day"`
	LastResetAt        *time.Time `json:"last_reset_at"`
	ExpireAt           *time.Time `json:"expire_at"`
	BillingCycle       string     `json:"billing_cycle"`
	AutoRenew          bool       `json:"auto_renew"`
}

func (q *TrafficQuota) IsQuotaExceeded() bool {
	return q != nil && q.TrafficLimit > 0 && q.TrafficUsed >= q.TrafficLimit
}

func (q *TrafficQuota) IsExpired(now time.Time) bool {
	return q != nil && q.ExpireAt != nil && now.After(*q.ExpireAt)
}

func BillingCycleMonths(cycle string) int {
	switch strings.ToLower(strings.TrimSpace(cycle)) {
	case "monthly":
		return 1
	case "quarterly":
		return 3
	case "semiannual":
		return 6
	case "yearly":
		return 12
	default:
		return 0
	}
}

func addCalendarMonths(t time.Time, months int) time.Time {
	year, month, day := t.Date()
	hour, min, sec := t.Clock()
	nsec := t.Nanosecond()
	loc := t.Location()

	totalMonths := int(month-1) + months
	targetYear := year + totalMonths/12
	rem := totalMonths % 12
	if rem < 0 {
		rem += 12
		targetYear--
	}
	targetMonth := time.Month(rem + 1)
	maxDay := daysInMonth(targetYear, targetMonth)
	if day > maxDay {
		day = maxDay
	}
	return time.Date(targetYear, targetMonth, day, hour, min, sec, nsec, loc)
}

func (q *TrafficQuota) CanAutoRenew() bool {
	return q != nil && q.AutoRenew && q.ExpireAt != nil && BillingCycleMonths(q.BillingCycle) > 0
}

// AdvanceExpireAt rolls ExpireAt forward by BillingCycle until it is after now.
func (q *TrafficQuota) AdvanceExpireAt(now time.Time, loc *time.Location) (time.Time, bool) {
	if !q.CanAutoRenew() || !q.IsExpired(now) {
		return time.Time{}, false
	}
	months := BillingCycleMonths(q.BillingCycle)
	if months <= 0 {
		return time.Time{}, false
	}
	if loc == nil {
		loc = time.UTC
	}
	next := q.ExpireAt.In(loc)
	nowLoc := now.In(loc)
	for i := 0; i < 1200 && !next.After(nowLoc); i++ {
		next = addCalendarMonths(next, months)
	}
	if !next.After(nowLoc) {
		return time.Time{}, false
	}
	return next.UTC(), true
}

// ComputeMihomoDelta converts one-leg Mihomo byte counters into host-level traffic stats.
// Bidirectional mirrors each proxy leg across both client-side and upstream-side sockets (up = down = rawUp+rawDown, total = 2x).
// Unidirectional records raw counters directly (total = rawUp+rawDown).
func (q *TrafficQuota) ComputeMihomoDelta(rawUp, rawDown int64) (outUp, outDown, usedDelta int64) {
	up := max(rawUp, 0)
	down := max(rawDown, 0)
	mode := TrafficBillingBidirectional
	if q != nil {
		mode = NormalizeTrafficBillingMode(q.TrafficBillingMode)
	}
	if mode == TrafficBillingBidirectional {
		leg := up + down
		return leg, leg, 2 * leg
	}
	return up, down, up + down
}

// ComputeNICDelta converts host NIC RX/TX byte counters according to the traffic direction mode.
func (q *TrafficQuota) ComputeNICDelta(nicUp, nicDown int64) (outUp, outDown, usedDelta int64) {
	up := max(nicUp, 0)
	down := max(nicDown, 0)
	mode := TrafficBillingBidirectional
	if q != nil {
		mode = NormalizeTrafficBillingMode(q.TrafficBillingMode)
	}
	switch mode {
	case TrafficBillingOutbound:
		return up, down, up
	case TrafficBillingInbound:
		return up, down, down
	case TrafficBillingMax:
		return up, down, max(up, down)
	default:
		return up, down, up + down
	}
}

func daysInMonth(year int, month time.Month) int {
	return time.Date(year, month+1, 0, 0, 0, 0, 0, time.UTC).Day()
}

func mostRecentMonthlyReset(nowLoc time.Time, resetDay int, loc *time.Location) time.Time {
	eff := min(resetDay, daysInMonth(nowLoc.Year(), nowLoc.Month()))
	if nowLoc.Day() >= eff {
		return time.Date(nowLoc.Year(), nowLoc.Month(), eff, 0, 0, 0, 0, loc)
	}
	prevMonth := time.Date(nowLoc.Year(), nowLoc.Month()-1, 1, 0, 0, 0, 0, loc)
	prevEff := min(resetDay, daysInMonth(prevMonth.Year(), prevMonth.Month()))
	return time.Date(prevMonth.Year(), prevMonth.Month(), prevEff, 0, 0, 0, 0, loc)
}

func (q *TrafficQuota) ShouldReset(now time.Time, loc *time.Location) bool {
	if q == nil || q.ResetDay < 1 || q.ResetDay > 31 {
		return false
	}
	if loc == nil {
		loc = time.UTC
	}
	nowLoc := now.In(loc)
	if q.LastResetAt != nil {
		scheduled := mostRecentMonthlyReset(nowLoc, q.ResetDay, loc)
		return q.LastResetAt.In(loc).Before(scheduled)
	}
	effectiveDay := min(q.ResetDay, daysInMonth(nowLoc.Year(), nowLoc.Month()))
	return nowLoc.Day() == effectiveDay
}

type Node struct {
	ID      int64    `json:"id"`
	Name    string   `json:"name"`
	Host    string   `json:"host"`
	Tags    []string `json:"tags"`
	Token   string   `json:"token"`
	Enabled bool     `json:"enabled"`
	TrafficQuota
	TrafficSource    string             `json:"traffic_source"`
	TrafficInterface string             `json:"traffic_interface"`
	Remark           string             `json:"remark"`
	ServerTemplateID *int64             `json:"server_template_id"`
	ServerLogLevel   string             `json:"server_log_level"`
	ServerIPv6       *bool              `json:"server_ipv6"`
	OutboundConfig   NodeOutboundConfig `json:"outbound_config"`
	ExtraServerYAML  string             `json:"extra_server_yaml"`
	MihomoVersion    string             `json:"mihomo_version"`
	AgentVersion     string             `json:"agent_version"`
	ConfigHash       string             `json:"config_hash"`
	ConfigStatus     string             `json:"config_status"`
	ConfigError      string             `json:"config_error"`
	LastSeenAt       *time.Time         `json:"last_seen_at"`
	CreatedAt        time.Time          `json:"created_at"`
	UpdatedAt        time.Time          `json:"updated_at"`

	// Runtime fields populated from WS manager
	Online              bool     `json:"online"`
	MihomoRunning       bool     `json:"mihomo_running"`
	OS                  string   `json:"os,omitempty"`
	Arch                string   `json:"arch,omitempty"`
	CPUPercent          float64  `json:"cpu_percent"`
	MemUsed             uint64   `json:"mem_used"`
	MemTotal            uint64   `json:"mem_total"`
	MihomoMemUsed       uint64   `json:"mihomo_mem_used"`
	ActiveConnections   int      `json:"active_connections"`
	UpRate              int64    `json:"up_rate"`
	DownRate            int64    `json:"down_rate"`
	NicUpRate           int64    `json:"nic_up_rate"`
	NicDownRate         int64    `json:"nic_down_rate"`
	UptimeSec           int64    `json:"uptime_sec"`
	DetectedInterface   string   `json:"detected_interface,omitempty"`
	AvailableInterfaces []string `json:"available_interfaces,omitempty"`
	InboundCount        int      `json:"inbound_count"`
}

type ClientEndpointSource struct {
	URL           string `json:"url"`
	Name          string `json:"name,omitempty"`
	Count         int    `json:"count,omitempty"`
	Port          int    `json:"port,omitempty"`
	MatchMode     string `json:"match_mode,omitempty"`     // "keyword" (default) | "regex"
	IncludeFilter string `json:"include_filter,omitempty"` // keyword list or RE2 regex
	ExcludeFilter string `json:"exclude_filter,omitempty"` // keyword list or RE2 regex
	Enabled       bool   `json:"enabled"`
}

type ResolvedEndpoint struct {
	Host  string `json:"host"`
	Port  int    `json:"port"`
	Label string `json:"label,omitempty"`
}

type InboundSettings struct {
	// Custom client proxy display name (overrides "<NodeName> · <Tag>" when non-empty)
	ProxyName string `json:"proxy_name,omitempty"`

	// Client endpoint overrides (for Cloudflare Tunnel / CDN / reverse proxy)
	ClientServer       string                 `json:"client_server,omitempty"`
	ClientPort         int                    `json:"client_port,omitempty"`
	ClientTLS          bool                   `json:"client_tls,omitempty"`
	ClientEndpointAPIs []ClientEndpointSource `json:"client_endpoint_apis,omitempty"`
	RelayOnly          bool                   `json:"relay_only,omitempty"`

	// Security: "none" | "tls" | "reality"
	Security            string   `json:"security,omitempty"`
	AllowInsecure       bool     `json:"allow_insecure,omitempty"`
	SNI                 string   `json:"sni,omitempty"`
	ALPN                []string `json:"alpn,omitempty"`
	SkipCertVerify      bool     `json:"skip_cert_verify,omitempty"`
	CertFingerprintMode string   `json:"cert_fingerprint_mode,omitempty"` // "" | "auto" | "pin" | "custom" | "off"
	CertFingerprint     string   `json:"cert_fingerprint,omitempty"`
	ClientFingerprint   string   `json:"client_fingerprint,omitempty"`
	ECHKey              string   `json:"ech_key,omitempty"`
	ECHEnable           bool     `json:"ech_enable,omitempty"`
	ECHConfig           string   `json:"ech_config,omitempty"`
	ClientAuthType      string   `json:"client_auth_type,omitempty"`
	ClientAuthCert      string   `json:"client_auth_cert,omitempty"`

	// Common listener overrides
	PortRange     string `json:"port_range,omitempty"`
	RoutingMark   int    `json:"routing_mark,omitempty"`
	ListenerRule  string `json:"listener_rule,omitempty"`
	ListenerProxy string `json:"listener_proxy,omitempty"`

	// Transport for vless/vmess/trojan: "tcp" | "ws" | "grpc" | "xhttp"
	Network                        string `json:"network,omitempty"`
	WSPath                         string `json:"ws_path,omitempty"`
	WSHost                         string `json:"ws_host,omitempty"`
	GRPCServiceName                string `json:"grpc_service_name,omitempty"`
	XHTTPPath                      string `json:"xhttp_path,omitempty"`
	XHTTPMode                      string `json:"xhttp_mode,omitempty"`
	XHTTPHost                      string `json:"xhttp_host,omitempty"`
	XHTTPNoSSEHeader               bool   `json:"xhttp_no_sse_header,omitempty"`
	XHTTPPaddingBytes              string `json:"xhttp_x_padding_bytes,omitempty"`
	XHTTPMaxReceiveBufferPerStream int    `json:"xhttp_max_receive_buffer_per_stream,omitempty"`

	// Reality
	RealityDest        string   `json:"reality_dest,omitempty"`
	RealityServerNames []string `json:"reality_server_names,omitempty"`
	RealityPrivateKey  string   `json:"reality_private_key,omitempty"`
	RealityPublicKey   string   `json:"reality_public_key,omitempty"`
	RealityShortIDs    []string `json:"reality_short_ids,omitempty"`

	// VLESS
	Flow            string `json:"flow,omitempty"`
	VLESSDecryption string `json:"vless_decryption,omitempty"`
	VLESSEncryption string `json:"vless_encryption,omitempty"`

	// VMess
	AlterID int    `json:"alter_id,omitempty"`
	Cipher  string `json:"cipher,omitempty"`

	// Hysteria2 / QUIC shared
	UpMbps                int    `json:"up_mbps,omitempty"`
	DownMbps              int    `json:"down_mbps,omitempty"`
	IgnoreClientBandwidth bool   `json:"ignore_client_bandwidth,omitempty"`
	Obfs                  string `json:"obfs,omitempty"`
	ObfsPassword          string `json:"obfs_password,omitempty"`
	Masquerade            string `json:"masquerade,omitempty"`
	HopPorts              string `json:"hop_ports,omitempty"`
	BBRProfile            string `json:"bbr_profile,omitempty"`

	// TUIC v5 / TrustTunnel / ShadowQUIC / Hysteria2 shared
	CongestionController string `json:"congestion_controller,omitempty"`
	CWND                 int    `json:"cwnd,omitempty"`
	MaxIdleTime          int    `json:"max_idle_time,omitempty"`
	UDPRelayMode         string `json:"udp_relay_mode,omitempty"`

	// AnyTLS
	PaddingScheme string `json:"padding_scheme,omitempty"`

	// Shadowsocks
	SSCipher         string `json:"ss_cipher,omitempty"`
	SSServerPassword string `json:"ss_server_password,omitempty"`
	UDP              bool   `json:"udp,omitempty"`

	// Mieru
	MieruTransport         string `json:"mieru_transport,omitempty"`      // "TCP" | "UDP"
	MieruPortRange         string `json:"mieru_port_range,omitempty"`     // e.g. "20000-20010"
	MieruMultiplexing      string `json:"mieru_multiplexing,omitempty"`   // MULTIPLEXING_OFF | LOW | MIDDLE | HIGH
	MieruHandshakeMode     string `json:"mieru_handshake_mode,omitempty"` // HANDSHAKE_STANDARD | HANDSHAKE_NO_WAIT
	MieruTrafficPattern    string `json:"mieru_traffic_pattern,omitempty"`
	MieruTCPIdleTimeout    int    `json:"mieru_tcp_idle_timeout,omitempty"` // >= 60s
	MieruUserHintMandatory bool   `json:"mieru_user_hint_mandatory,omitempty"`

	// TrustTunnel
	TrustTunnelNetwork        string `json:"trusttunnel_network,omitempty"` // "both" | "tcp" | "udp" (legacy "quic")
	TrustTunnelMaxConnections int    `json:"trusttunnel_max_connections,omitempty"`
	TrustTunnelMinStreams     int    `json:"trusttunnel_min_streams,omitempty"`
	TrustTunnelMaxStreams     int    `json:"trusttunnel_max_streams,omitempty"`
	NameCertVerify            string `json:"name_cert_verify,omitempty"`

	// NaiveProxy
	NaiveNetwork             string `json:"naive_network,omitempty"`              // "both" | "tcp" | "udp"
	NaiveProtocol            string `json:"naive_protocol,omitempty"`             // "https" | "quic" (client preference when server is "both")
	NaiveUDPOverTCP          *bool  `json:"naive_udp_over_tcp,omitempty"`         // pointer so explicit false survives omitempty
	NaiveUDPOverTCPVersion   int    `json:"naive_udp_over_tcp_version,omitempty"` // 0 (default 1) | 1 | 2
	NaiveInsecureConcurrency int    `json:"naive_insecure_concurrency,omitempty"` // 0..MaxInt32
	NaiveExtraHeaders        string `json:"naive_extra_headers,omitempty"`
	NaiveIdleTimeout         int    `json:"naive_idle_timeout,omitempty"`   // seconds, 0..MaxInt32
	NaiveTunnelTimeout       int    `json:"naive_tunnel_timeout,omitempty"` // seconds, 0..MaxInt32
	NaiveCA                  string `json:"naive_ca,omitempty"`             // PEM root CA bundle

	// ShadowQUIC
	ShadowQuicJLSAddr  string `json:"shadowquic_jls_addr,omitempty"` // e.g. "www.microsoft.com:443"
	ShadowQuicJLSSNI   string `json:"shadowquic_jls_sni,omitempty"`
	ShadowQuicJLSProxy string `json:"shadowquic_jls_proxy,omitempty"`
	ShadowQuicZeroRTT  bool   `json:"shadowquic_zero_rtt,omitempty"`

	// Snell (single-PSK)
	SnellPSK       string `json:"snell_psk,omitempty"`
	SnellVersion   int    `json:"snell_version,omitempty"`    // 1..6 (default 4)
	SnellMode      string `json:"snell_mode,omitempty"`       // v6 only: default | unshaped | unsafe-raw
	SnellV6UserKey bool   `json:"snell_v6_userkey,omitempty"` // v6 only: emit per-user client userkey (Mihomo v1.19.35+)
	SnellObfsMode  string `json:"snell_obfs_mode,omitempty"`
	SnellObfsHost  string `json:"snell_obfs_host,omitempty"`

	// Sudoku (v2 multi-user X25519 or v1 single-key)
	SudokuVersion            int      `json:"sudoku_version,omitempty"` // 2 (default) | 1
	SudokuKey                string   `json:"sudoku_key,omitempty"`
	SudokuServerPublicKey    string   `json:"sudoku_server_public_key,omitempty"`
	SudokuAEADMethod         string   `json:"sudoku_aead_method,omitempty"`
	SudokuTableType          string   `json:"sudoku_table_type,omitempty"`
	SudokuCustomTable        string   `json:"sudoku_custom_table,omitempty"`
	SudokuMultiplex          string   `json:"sudoku_multiplex,omitempty"`
	SudokuPaddingRate        *float64 `json:"sudoku_padding_rate,omitempty"` // [0, 1]
	SudokuUDPMode            string   `json:"sudoku_udp_mode,omitempty"`     // v2: "on" | "off" | "force"
	SudokuConns              int      `json:"sudoku_conns,omitempty"`        // v2 client session pool size
	SudokuEnablePureDownlink *bool    `json:"sudoku_enable_pure_downlink,omitempty"`
	SudokuDisableHTTPMask    bool     `json:"sudoku_disable_http_mask,omitempty"`
	SudokuHTTPMaskMode       string   `json:"sudoku_http_mask_mode,omitempty"`
	SudokuHTTPMaskTLS        bool     `json:"sudoku_http_mask_tls,omitempty"`
	SudokuHTTPMaskHost       string   `json:"sudoku_http_mask_host,omitempty"`
	SudokuPathRoot           string   `json:"sudoku_path_root,omitempty"`
	SudokuFallback           string   `json:"sudoku_fallback,omitempty"`

	// Advanced YAML Deep Merge Overrides
	ExtraServerYAML string `json:"extra_server_yaml,omitempty"`
	ExtraClientYAML string `json:"extra_client_yaml,omitempty"`
}

type Inbound struct {
	ID           int64           `json:"id"`
	NodeID       int64           `json:"node_id"`
	Name         string          `json:"name"`
	Tag          string          `json:"tag"`
	Tags         []string        `json:"tags"`
	Protocol     string          `json:"protocol"`
	Listen       string          `json:"listen"`
	Port         int             `json:"port"`
	CertID       *int64          `json:"cert_id"`
	Enabled      bool            `json:"enabled"`
	TrafficUsed  int64           `json:"traffic_used"`
	UploadUsed   int64           `json:"upload_used"`
	DownloadUsed int64           `json:"download_used"`
	Settings     InboundSettings `json:"settings"`
	CreatedAt    time.Time       `json:"created_at"`
	UpdatedAt    time.Time       `json:"updated_at"`
}

type Certificate struct {
	ID              int64             `json:"id"`
	Name            string            `json:"name"`
	Domain          string            `json:"domain"`
	SANs            []string          `json:"sans"`
	Source          string            `json:"source"` // "self_signed" | "manual" | "acme"
	ACMEProvider    string            `json:"acme_provider,omitempty"`
	ACMEEmail       string            `json:"acme_email,omitempty"`
	ACMECredentials map[string]string `json:"acme_credentials,omitempty"`
	CertPEM         string            `json:"cert_pem,omitempty"`
	KeyPEM          string            `json:"key_pem,omitempty"`
	Fingerprint     string            `json:"fingerprint,omitempty"`
	Issuer          string            `json:"issuer"`
	NotBefore       *time.Time        `json:"not_before"`
	NotAfter        *time.Time        `json:"not_after"`
	AutoRenew       bool              `json:"auto_renew"`
	LastError       string            `json:"last_error"`
	CreatedAt       time.Time         `json:"created_at"`
	UpdatedAt       time.Time         `json:"updated_at"`
}

const (
	UserResetCycleNone       = ""
	UserResetCycleMonthly    = "monthly"
	UserResetCycleQuarterly  = "quarterly"
	UserResetCycleSemiannual = "semiannual"
	UserResetCycleYearly     = "yearly"
)

func NormalizeUserResetCycle(v string) string {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case UserResetCycleMonthly, UserResetCycleQuarterly, UserResetCycleSemiannual, UserResetCycleYearly:
		return strings.ToLower(strings.TrimSpace(v))
	default:
		return UserResetCycleNone
	}
}

type User struct {
	ID                int64        `json:"id"`
	Username          string       `json:"username"`
	Email             string       `json:"email"`
	UUID              string       `json:"uuid"`
	Password          string       `json:"password"`
	SSKey16           string       `json:"ss_key_16"`
	SSKey32           string       `json:"ss_key_32"`
	SudokuV2Key       string       `json:"sudoku_v2_key"`
	SubToken          string       `json:"sub_token"`
	Enabled           bool         `json:"enabled"`
	AccessPolicy      AccessPolicy `json:"access_policy"`
	TrafficLimit      int64        `json:"traffic_limit"`
	TrafficUsed       int64        `json:"traffic_used"`
	UploadUsed        int64        `json:"upload_used"`
	DownloadUsed      int64        `json:"download_used"`
	TrafficResetCycle string       `json:"traffic_reset_cycle"`
	TrafficResetDay   int          `json:"traffic_reset_day"`
	LastResetAt       *time.Time   `json:"last_reset_at"`
	ExpireAt          *time.Time   `json:"expire_at"`
	TemplateID        *int64       `json:"template_id"`
	NodeIDs           []int64      `json:"node_ids"`
	InboundCount      int          `json:"inbound_count"`
	Remark            string       `json:"remark"`
	CreatedAt         time.Time    `json:"created_at"`
	UpdatedAt         time.Time    `json:"updated_at"`
}

func (u *User) DisplayName() string {
	if u == nil {
		return ""
	}
	if r := strings.TrimSpace(u.Remark); r != "" {
		return r
	}
	return u.Username
}

func (u *User) IsQuotaExceeded() bool {
	return u != nil && u.TrafficLimit > 0 && u.TrafficUsed >= u.TrafficLimit
}

func isResetMonthForCycle(month time.Month, cycle string) bool {
	switch cycle {
	case UserResetCycleMonthly:
		return true
	case UserResetCycleQuarterly:
		return month == time.January || month == time.April || month == time.July || month == time.October
	case UserResetCycleSemiannual:
		return month == time.January || month == time.July
	case UserResetCycleYearly:
		return month == time.January
	default:
		return false
	}
}

func (u *User) ShouldResetTraffic(now time.Time, loc *time.Location) bool {
	if u == nil {
		return false
	}
	cycle := NormalizeUserResetCycle(u.TrafficResetCycle)
	if cycle == UserResetCycleNone {
		return false
	}
	resetDay := u.TrafficResetDay
	if resetDay < 1 || resetDay > 31 {
		resetDay = 1
	}
	if loc == nil {
		loc = time.UTC
	}
	nowLoc := now.In(loc)
	if u.LastResetAt != nil {
		// Walk backward month-by-month (up to 13 months) to find the most recent scheduled reset date <= nowLoc.
		for back := 0; back <= 13; back++ {
			candMonth := time.Date(nowLoc.Year(), nowLoc.Month()-time.Month(back), 1, 0, 0, 0, 0, loc)
			if !isResetMonthForCycle(candMonth.Month(), cycle) {
				continue
			}
			eff := min(resetDay, daysInMonth(candMonth.Year(), candMonth.Month()))
			scheduled := time.Date(candMonth.Year(), candMonth.Month(), eff, 0, 0, 0, 0, loc)
			if scheduled.After(nowLoc) {
				continue
			}
			return u.LastResetAt.In(loc).Before(scheduled)
		}
		return false
	}
	month := nowLoc.Month()
	if !isResetMonthForCycle(month, cycle) {
		return false
	}
	effectiveDay := min(resetDay, daysInMonth(nowLoc.Year(), month))
	return nowLoc.Day() == effectiveDay
}

func (u *User) IsActive(now time.Time) bool {
	if !u.Enabled {
		return false
	}
	if u.ExpireAt != nil && now.After(*u.ExpireAt) {
		return false
	}
	if u.TrafficLimit > 0 && u.TrafficUsed >= u.TrafficLimit {
		return false
	}
	return true
}

func (n *Node) IsQuotaExceeded() bool {
	return n != nil && n.TrafficQuota.IsQuotaExceeded()
}

func (n *Node) IsActive(now time.Time) bool {
	return n != nil && n.Enabled && !n.IsQuotaExceeded() && !n.IsExpired(now)
}

func (n *Node) IsNormal(now time.Time) bool {
	return n != nil && n.Enabled && !n.IsExpired(now)
}

type Template struct {
	ID          int64     `json:"id"`
	Kind        string    `json:"kind"` // "client" | "server"
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Content     string    `json:"content"`
	IsDefault   bool      `json:"is_default"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type TrafficPoint struct {
	Bucket   string `json:"bucket"`
	Upload   int64  `json:"upload"`
	Download int64  `json:"download"`
}

type EntityTrafficSeries struct {
	ID         int64          `json:"id"`
	Name       string         `json:"name"`
	Total      int64          `json:"total"`
	IsOther    bool           `json:"is_other,omitempty"`
	OtherCount int            `json:"other_count,omitempty"`
	Points     []TrafficPoint `json:"points"`
}

type NodeTrafficStat struct {
	NodeID   int64  `json:"node_id"`
	NodeName string `json:"node_name"`
	Upload   int64  `json:"upload"`
	Download int64  `json:"download"`
	Total    int64  `json:"total"`
}

type UserTrafficStat struct {
	UserID   int64  `json:"user_id"`
	Username string `json:"username"`
	Upload   int64  `json:"upload"`
	Download int64  `json:"download"`
	Total    int64  `json:"total"`
}

type ProtocolTrafficStat struct {
	Protocol string `json:"protocol"`
	Upload   int64  `json:"upload"`
	Download int64  `json:"download"`
	Total    int64  `json:"total"`
}

type TrafficBreakdownSummary struct {
	Upload   int64 `json:"upload"`
	Download int64 `json:"download"`
	Total    int64 `json:"total"`
}

const (
	NodeStatusNormal   = "normal"
	NodeStatusDisabled = "disabled"
	NodeStatusExpired  = "expired"
	NodeStatusDeleted  = "deleted"
)

type TrafficBreakdownNode struct {
	NodeID      int64  `json:"node_id"`
	NodeName    string `json:"node_name"`
	Online      bool   `json:"online"`
	Deleted     bool   `json:"deleted"`
	NodeStatus  string `json:"node_status"`
	Upload      int64  `json:"upload"`
	Download    int64  `json:"download"`
	Total       int64  `json:"total"`
	ActiveUsers int    `json:"active_users"`
}

type TrafficBreakdownUser struct {
	UserID       int64  `json:"user_id"`
	Username     string `json:"username"`
	Upload       int64  `json:"upload"`
	Download     int64  `json:"download"`
	Total        int64  `json:"total"`
	ActiveNodes  int    `json:"active_nodes"`
	TrafficLimit int64  `json:"traffic_limit"`
	TrafficUsed  int64  `json:"traffic_used"`
}

type TrafficBreakdownUserNode struct {
	UserID     int64  `json:"user_id"`
	Username   string `json:"username"`
	NodeID     int64  `json:"node_id"`
	NodeName   string `json:"node_name"`
	Deleted    bool   `json:"deleted"`
	NodeStatus string `json:"node_status"`
	Upload     int64  `json:"upload"`
	Download   int64  `json:"download"`
	Total      int64  `json:"total"`
}

type TrafficBreakdownRecordItem struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	Deleted    bool   `json:"deleted,omitempty"`
	NodeStatus string `json:"node_status,omitempty"`
	Upload     int64  `json:"upload"`
	Download   int64  `json:"download"`
	Total      int64  `json:"total"`
}

type TrafficBreakdownRecord struct {
	Bucket      string                       `json:"bucket"`
	Upload      int64                        `json:"upload"`
	Download    int64                        `json:"download"`
	Total       int64                        `json:"total"`
	ActiveNodes int                          `json:"active_nodes"`
	ActiveUsers int                          `json:"active_users"`
	Nodes       []TrafficBreakdownRecordItem `json:"nodes"`
	Users       []TrafficBreakdownRecordItem `json:"users"`
}

type TrafficBreakdown struct {
	Range       string                     `json:"range"`
	Start       string                     `json:"start,omitempty"`
	End         string                     `json:"end,omitempty"`
	Timezone    string                     `json:"timezone"`
	Granularity string                     `json:"granularity"`
	NodeFilter  string                     `json:"node_filter,omitempty"`
	NodeID      int64                      `json:"node_id,omitempty"`
	UserID      int64                      `json:"user_id,omitempty"`
	BucketCount int                        `json:"bucket_count"`
	Summary     TrafficBreakdownSummary    `json:"summary"`
	Records     []TrafficBreakdownRecord   `json:"records"`
	Nodes       []TrafficBreakdownNode     `json:"nodes"`
	Users       []TrafficBreakdownUser     `json:"users"`
	UserNodes   []TrafficBreakdownUserNode `json:"user_nodes"`
	Protocols   []ProtocolTrafficStat      `json:"protocols"`
}

type DomainTrafficStat struct {
	Domain    string `json:"domain"`
	Upload    int64  `json:"upload"`
	Download  int64  `json:"download"`
	Total     int64  `json:"total"`
	NodeCount int    `json:"node_count"`
	UserCount int    `json:"user_count"`
}

type DomainTrafficDetail struct {
	Domain     string `json:"domain"`
	NodeID     int64  `json:"node_id"`
	NodeName   string `json:"node_name"`
	NodeStatus string `json:"node_status"`
	UserID     int64  `json:"user_id"`
	Username   string `json:"username"`
	Upload     int64  `json:"upload"`
	Download   int64  `json:"download"`
	Total      int64  `json:"total"`
}

type DomainTrafficReport struct {
	Enabled       bool                    `json:"enabled"`
	RetentionDays int                     `json:"retention_days"`
	Range         string                  `json:"range"`
	Start         string                  `json:"start,omitempty"`
	End           string                  `json:"end,omitempty"`
	Timezone      string                  `json:"timezone"`
	NodeFilter    string                  `json:"node_filter"`
	NodeID        int64                   `json:"node_id,omitempty"`
	UserID        int64                   `json:"user_id,omitempty"`
	Summary       TrafficBreakdownSummary `json:"summary"`
	Domains       []DomainTrafficStat     `json:"domains"`
	Details       []DomainTrafficDetail   `json:"details"`
}

type GeoXURLs struct {
	GeoSite string `json:"geosite"`
	GeoIP   string `json:"geoip"`
	MMDB    string `json:"mmdb"`
	ASN     string `json:"asn"`
}

func DefaultGeoXURLs() GeoXURLs {
	return GeoXURLs{
		GeoSite: "https://github.com/MetaCubeX/meta-rules-dat/releases/download/latest/geosite.dat",
		GeoIP:   "https://github.com/MetaCubeX/meta-rules-dat/releases/download/latest/geoip.dat",
		MMDB:    "https://github.com/MetaCubeX/meta-rules-dat/releases/download/latest/country.mmdb",
		ASN:     "https://github.com/MetaCubeX/meta-rules-dat/releases/download/latest/GeoLite2-ASN.mmdb",
	}
}

type SystemSettings struct {
	HubPublicURL             string   `json:"hub_public_url"`
	SiteTitle                string   `json:"site_title"`
	SiteDescription          string   `json:"site_description"`
	Timezone                 string   `json:"timezone"`
	EffectiveTimezone        string   `json:"effective_timezone,omitempty"`
	ACMEEmail                string   `json:"acme_email"`
	AgentImage               string   `json:"agent_image"`
	WatchtowerImage          string   `json:"watchtower_image"`
	SubPath                  string   `json:"sub_path"`
	CFAPIToken               string   `json:"cf_api_token,omitempty"`
	CFAPITokenMasked         string   `json:"cf_api_token_masked,omitempty"`
	HasCFAPIToken            bool     `json:"has_cf_api_token,omitempty"`
	ClearCFAPIToken          bool     `json:"clear_cf_api_token,omitempty"`
	GitHubToken              string   `json:"github_token,omitempty"`
	GitHubTokenMasked        string   `json:"github_token_masked,omitempty"`
	HasGitHubToken           bool     `json:"has_github_token,omitempty"`
	ClearGitHubToken         bool     `json:"clear_github_token,omitempty"`
	GeoXURLs                 GeoXURLs `json:"geox_url"`
	NodeExpireDeleteDays     int      `json:"node_expire_delete_days"`
	DomainStatsEnabled       bool     `json:"domain_stats_enabled"`
	DomainStatsRetentionDays int      `json:"domain_stats_retention_days"`
}

type GeoTagItem struct {
	Tag   string `json:"tag"`
	Count int    `json:"count"`
}

type GeoDataFileStatus struct {
	Kind       string     `json:"kind"`
	URL        string     `json:"url"`
	Downloaded bool       `json:"downloaded"`
	SizeBytes  int64      `json:"size_bytes"`
	UpdatedAt  *time.Time `json:"updated_at"`
	TagCount   int        `json:"tag_count"`
}

type RuleSet struct {
	ID          int64      `json:"id"`
	Name        string     `json:"name"`
	Behavior    string     `json:"behavior"` // "domain" | "ipcidr"
	Description string     `json:"description"`
	RulesText   string     `json:"rules_text"`
	RuleCount   int        `json:"rule_count"`
	MRSSize     int64      `json:"mrs_size"`
	CompiledAt  *time.Time `json:"compiled_at"`
	LastError   string     `json:"last_error"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

type MihomoReleaseInfo struct {
	Version     string    `json:"version"`
	PublishedAt string    `json:"published_at,omitempty"`
	ReleaseURL  string    `json:"release_url,omitempty"`
	Assets      []string  `json:"assets"`
	CheckedAt   time.Time `json:"checked_at"`
	Cached      bool      `json:"cached"`
}

type PublicSiteMeta struct {
	SiteTitle       string `json:"site_title,omitempty"`
	SiteDescription string `json:"site_description,omitempty"`
}

type PublicSubNode struct {
	Name      string   `json:"name"`
	Online    bool     `json:"online"`
	Protocols []string `json:"protocols"`
}

type PublicSubInfo struct {
	Username          string          `json:"username"`
	DisplayName       string          `json:"display_name,omitempty"`
	Enabled           bool            `json:"enabled"`
	Status            string          `json:"status"` // active | expiring | expired | exhausted | disabled
	TrafficLimit      int64           `json:"traffic_limit"`
	TrafficUsed       int64           `json:"traffic_used"`
	UploadUsed        int64           `json:"upload_used"`
	DownloadUsed      int64           `json:"download_used"`
	TrafficResetCycle string          `json:"traffic_reset_cycle,omitempty"`
	TrafficResetDay   int             `json:"traffic_reset_day,omitempty"`
	ExpireAt          *time.Time      `json:"expire_at"`
	SubURL            string          `json:"sub_url"`
	DownloadURL       string          `json:"download_url"`
	RawURL            string          `json:"raw_url"`
	Nodes             []PublicSubNode `json:"nodes"`
	YAML              string          `json:"yaml,omitempty"`
}

// Notification event types
const (
	NotifyEventNodeOffline     = "node_offline"
	NotifyEventNodeOnline      = "node_online"
	NotifyEventNodeConfigError = "node_config_error"
	NotifyEventNodeUpgrade     = "node_upgrade"
	NotifyEventNodeTraffic     = "node_traffic"
	NotifyEventNodeExpiring    = "node_expiring"
	NotifyEventHubStarted      = "hub_started"
	NotifyEventCertRenew       = "cert_renew"
	NotifyEventCertExpiring    = "cert_expiring"
	NotifyEventUserExhausted   = "user_exhausted"
	NotifyEventAdminLoginFail  = "admin_login_failed"
	NotifyEventScheduledReport = "scheduled_report"
	NotifyEventTest            = "test"
)

type NotificationChannel struct {
	ID        int64     `json:"id"`
	Name      string    `json:"name"`
	Provider  string    `json:"provider"` // telegram | bark | discord | generic | smtp | custom
	URL       string    `json:"url,omitempty"`
	MaskedURL string    `json:"masked_url,omitempty"`
	Enabled   bool      `json:"enabled"`
	Events    []string  `json:"events"` // empty => all alert events
	Remark    string    `json:"remark"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type NotificationRules struct {
	Enabled bool `json:"enabled"`

	// Agent / Node events
	NodeOffline           bool  `json:"node_offline"`
	NodeOfflineDelaySec   int   `json:"node_offline_delay_sec"`
	NodeOnline            bool  `json:"node_online"`
	NodeConfigError       bool  `json:"node_config_error"`
	NodeUpgrade           bool  `json:"node_upgrade"`
	NodeTrafficAlert      bool  `json:"node_traffic_alert"`
	NodeTrafficThresholds []int `json:"node_traffic_thresholds"`
	NodeExpiring          bool  `json:"node_expiring"`
	NodeExpiringDays      int   `json:"node_expiring_days"`

	// Hub / Cert / Security events
	HubStarted       bool `json:"hub_started"`
	CertRenew        bool `json:"cert_renew"`
	CertExpiring     bool `json:"cert_expiring"`
	CertExpiringDays int  `json:"cert_expiring_days"`
	UserExhausted    bool `json:"user_exhausted"`
	AdminLoginFailed bool `json:"admin_login_failed"`
}

func DefaultNotificationRules() NotificationRules {
	return NotificationRules{
		Enabled:               true,
		NodeOffline:           true,
		NodeOfflineDelaySec:   60,
		NodeOnline:            true,
		NodeConfigError:       true,
		NodeUpgrade:           true,
		NodeTrafficAlert:      true,
		NodeTrafficThresholds: []int{80, 95, 100},
		NodeExpiring:          true,
		NodeExpiringDays:      7,
		HubStarted:            false,
		CertRenew:             true,
		CertExpiring:          true,
		CertExpiringDays:      14,
		UserExhausted:         false,
		AdminLoginFailed:      true,
	}
}

type NotificationSchedule struct {
	ID                 int64      `json:"id"`
	Name               string     `json:"name"`
	Enabled            bool       `json:"enabled"`
	Frequency          string     `json:"frequency"`            // daily | weekly | monthly
	TimeOfDay          string     `json:"time_of_day"`          // "HH:MM"
	Weekday            int        `json:"weekday"`              // 0=Sun..6=Sat
	DayOfMonth         int        `json:"day_of_month"`         // 1..31
	Timezone           string     `json:"timezone"`             // e.g. "Asia/Shanghai"
	TrafficDisplayMode string     `json:"traffic_display_mode"` // used | remaining
	IncludeSummary     bool       `json:"include_summary"`
	IncludeNodeTraffic bool       `json:"include_node_traffic"`
	NodeLimit          int        `json:"node_limit"` // 0 = all
	IncludeExpiring    bool       `json:"include_expiring"`
	IncludeTopUsers    bool       `json:"include_top_users"`
	ChannelIDs         []int64    `json:"channel_ids"` // empty = all enabled
	LastRunAt          *time.Time `json:"last_run_at"`
	CreatedAt          time.Time  `json:"created_at"`
	UpdatedAt          time.Time  `json:"updated_at"`
}

type NotificationLog struct {
	ID          int64     `json:"id"`
	EventType   string    `json:"event_type"`
	ChannelID   *int64    `json:"channel_id"`
	ChannelName string    `json:"channel_name"`
	Title       string    `json:"title"`
	Message     string    `json:"message"`
	Status      string    `json:"status"` // success | failed
	Error       string    `json:"error"`
	CreatedAt   time.Time `json:"created_at"`
}

const (
	RelayRouteModeNode     = "node"
	RelayRouteModeExternal = "external"
	RelayRouteModeChain    = "chain"

	RelayProviderSourceSubscription = "subscription"
	RelayProviderSourceYAML         = "yaml"

	ChainStrategySingle   = "single"
	ChainStrategyURLTest  = "url-test"
	ChainStrategyFallback = "fallback"
	ChainStrategySelect   = "select"
)

func NormalizeRelayRouteMode(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case RelayRouteModeExternal:
		return RelayRouteModeExternal
	case RelayRouteModeChain:
		return RelayRouteModeChain
	default:
		return RelayRouteModeNode
	}
}

func NormalizeRelayProviderSource(raw string) string {
	if strings.EqualFold(strings.TrimSpace(raw), RelayProviderSourceYAML) {
		return RelayProviderSourceYAML
	}
	return RelayProviderSourceSubscription
}

func NormalizeChainStrategy(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case ChainStrategySingle:
		return ChainStrategySingle
	case ChainStrategyFallback:
		return ChainStrategyFallback
	case ChainStrategySelect:
		return ChainStrategySelect
	default:
		return ChainStrategyURLTest
	}
}

// RelayProxySummary describes a single parsed upstream proxy entry for UI preview and selection.
type RelayProxySummary struct {
	Name   string `json:"name"`
	Type   string `json:"type"`
	Server string `json:"server,omitempty"`
	Port   int    `json:"port,omitempty"`
	UDP    bool   `json:"udp,omitempty"`
}

// RelayProvider represents an upstream Mihomo proxy source (subscription URL or raw YAML).
type RelayProvider struct {
	ID              int64               `json:"id"`
	Name            string              `json:"name"`
	Enabled         bool                `json:"enabled"`
	SourceType      string              `json:"source_type"` // "subscription" | "yaml"
	SubURL          string              `json:"sub_url"`
	UserAgent       string              `json:"user_agent"`
	UpdateInterval  int                 `json:"update_interval"` // hours; 0 = manual only
	RawYAML         string              `json:"raw_yaml"`
	ProxiesJSON     string              `json:"-"`
	Proxies         []RelayProxySummary `json:"proxies"`
	ProxyCount      int                 `json:"proxy_count"`
	TrafficUpload   int64               `json:"traffic_upload"`
	TrafficDownload int64               `json:"traffic_download"`
	TrafficTotal    int64               `json:"traffic_total"`
	ExpireAt        *time.Time          `json:"expire_at"`
	LastSyncAt      *time.Time          `json:"last_sync_at"`
	LastError       string              `json:"last_error"`
	Remark          string              `json:"remark"`
	SortOrder       int                 `json:"sort_order"`
	CreatedAt       time.Time           `json:"created_at"`
	UpdatedAt       time.Time           `json:"updated_at"`
}

func (p *RelayProvider) IsExpired(now time.Time) bool {
	return p != nil && p.ExpireAt != nil && now.After(*p.ExpireAt)
}

func (p *RelayProvider) IsQuotaExceeded() bool {
	return p != nil && p.TrafficTotal > 0 && (p.TrafficUpload+p.TrafficDownload) >= p.TrafficTotal
}

func (p *RelayProvider) IsActive(now time.Time) bool {
	return p != nil && p.Enabled && !p.IsQuotaExceeded() && !p.IsExpired(now)
}

// ParsedProxyMaps decodes ProxiesJSON into a slice of raw Mihomo proxy maps.
func (p *RelayProvider) ParsedProxyMaps() []map[string]any {
	if p == nil || strings.TrimSpace(p.ProxiesJSON) == "" {
		return nil
	}
	var out []map[string]any
	if err := json.Unmarshal([]byte(p.ProxiesJSON), &out); err != nil {
		return nil
	}
	return out
}

// RelayPool represents an external transit resource/quota pool without an Agent.
type RelayPool struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Enabled     bool   `json:"enabled"`
	DefaultHost string `json:"default_host"`
	TrafficQuota
	Remark    string    `json:"remark"`
	SortOrder int       `json:"sort_order"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (p *RelayPool) IsActive(now time.Time) bool {
	return p != nil && p.Enabled && !p.IsQuotaExceeded() && !p.IsExpired(now)
}

// RelayRoute maps an entry point (managed node listener, external endpoint, or upstream chain provider)
// to a landing inbound or target address.
type RelayRoute struct {
	ID               int64     `json:"id"`
	Name             string    `json:"name"`
	Tags             []string  `json:"tags"`
	Enabled          bool      `json:"enabled"`
	Mode             string    `json:"mode"` // "node" | "external" | "chain"
	PoolID           *int64    `json:"pool_id"`
	ProviderID       *int64    `json:"provider_id"`
	EntryNodeID      *int64    `json:"entry_node_id"`
	EntryHost        string    `json:"entry_host"`
	EntryListen      string    `json:"entry_listen"`
	EntryPort        int       `json:"entry_port"`
	ShareHost        string    `json:"share_host"`
	Network          string    `json:"network"` // "tcp,udp" | "tcp" | "udp"
	TargetInboundID  *int64    `json:"target_inbound_id"`
	TargetAddr       string    `json:"target_addr"`
	ExitNodeID       *int64    `json:"exit_node_id"`
	ExitInboundID    *int64    `json:"exit_inbound_id"`
	ChainProxies     []string  `json:"chain_proxies"`
	ChainFilter      string    `json:"chain_filter"`
	ChainStrategy    string    `json:"chain_strategy"`
	ChainTestURL     string    `json:"chain_test_url"`
	ChainInterval    int       `json:"chain_interval"`
	ChainTolerance   int       `json:"chain_tolerance"`
	ChainExposeGroup bool      `json:"chain_expose_group"`
	TrafficUsed      int64     `json:"traffic_used"`
	UploadUsed       int64     `json:"upload_used"`
	DownloadUsed     int64     `json:"download_used"`
	SortOrder        int       `json:"sort_order"`
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`
}

func (r *RelayRoute) IsExternal() bool {
	return r != nil && NormalizeRelayRouteMode(r.Mode) == RelayRouteModeExternal
}

func (r *RelayRoute) IsChain() bool {
	return r != nil && NormalizeRelayRouteMode(r.Mode) == RelayRouteModeChain
}

func NormalizeRelayNetwork(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "tcp":
		return "tcp"
	case "udp":
		return "udp"
	default:
		return "tcp,udp"
	}
}

func RelayNetworkSlice(raw string) []string {
	switch NormalizeRelayNetwork(raw) {
	case "tcp":
		return []string{"tcp"}
	case "udp":
		return []string{"udp"}
	default:
		return []string{"tcp", "udp"}
	}
}
