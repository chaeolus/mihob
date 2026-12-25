export type Protocol =
  | "vless"
  | "vmess"
  | "trojan"
  | "hysteria2"
  | "tuic"
  | "anytls"
  | "shadowsocks"
  | "mieru"
  | "trusttunnel"
  | "naive"
  | "shadowquic"
  | "snell"
  | "sudoku"
  | "http"
  | "socks"
  | "mixed"

export const PROTOCOL_LABELS: Record<Protocol, string> = {
  vless: "VLESS",
  vmess: "VMess",
  trojan: "Trojan",
  hysteria2: "Hysteria2",
  tuic: "TUIC v5",
  anytls: "AnyTLS",
  shadowsocks: "Shadowsocks",
  mieru: "Mieru",
  trusttunnel: "TrustTunnel",
  naive: "NaiveProxy",
  shadowquic: "ShadowQUIC",
  snell: "Snell",
  sudoku: "Sudoku",
  http: "HTTP / HTTPS",
  socks: "SOCKS5",
  mixed: "Mixed (HTTP+SOCKS5)",
}

export interface Admin {
  id: number
  username: string
  created_at: string
  updated_at: string
}

export type OutboundType =
  "wireguard" | "masque" | "socks5" | "http" | "mihob-node" | "relay-provider" | "custom"
export type OutboundRouteMode = "none" | "split" | "global"
export type OutboundIPVersion = "" | "dual" | "ipv4" | "ipv6" | "ipv4-prefer" | "ipv6-prefer"
export type MASQUENetwork = "" | "quic" | "h2" | "h3-l4proxy"
export type TrafficSource = "mihomo" | "interface"
export type TrafficBillingMode = "bidirectional" | "outbound" | "inbound" | "max"

export interface NodeOutbound {
  name: string
  type: OutboundType
  enabled: boolean
  server?: string
  port?: number
  username?: string
  password?: string
  tls?: boolean
  skip_cert_verify?: boolean
  udp?: boolean
  ip?: string
  ipv6?: string
  private_key?: string
  public_key?: string
  pre_shared_key?: string
  reserved?: string
  mtu?: number
  remote_dns_resolve?: boolean
  dns?: string[]
  sni?: string
  network?: MASQUENetwork
  congestion_controller?: string
  node_ref?: string
  inbound_ref?: string
  provider_id?: number | null
  provider_proxies?: string[]
  provider_filter?: string
  provider_strategy?: ChainStrategy | string
  provider_test_url?: string
  provider_interval?: number
  provider_tolerance?: number
  custom_yaml?: string
  ip_version?: OutboundIPVersion
  dialer_proxy?: string
}

export interface ProxyDelayResult {
  delay: number
  error?: string
}

export interface NodeConnection {
  id: string
  network: string
  type: string
  source_ip: string
  source_port: string
  host: string
  sniff_host: string
  destination_ip: string
  destination_port: string
  inbound_name: string
  inbound_user: string
  username?: string
  rule: string
  rule_payload: string
  chains: string[]
  upload: number
  download: number
  up_rate: number
  down_rate: number
  start: string
}

export interface NodeConnectionsSnapshot {
  success: boolean
  total_count: number
  truncated?: boolean
  upload_total: number
  download_total: number
  memory: number
  connections: NodeConnection[]
  error?: string
}

export interface KernelProxyInfo {
  name: string
  type: string
  alive: boolean
  udp: boolean
  now?: string
  all?: string[]
  last_delay?: number
}

export interface KernelRuleInfo {
  type: string
  payload: string
  proxy: string
}

export interface KernelRuleProviderInfo {
  name: string
  behavior: string
  format: string
  vehicle_type: string
  rule_count: number
  updated_at?: string
}

export interface NodeKernelInfo {
  success: boolean
  proxies: KernelProxyInfo[]
  rules_total: number
  rules: KernelRuleInfo[]
  rule_providers: KernelRuleProviderInfo[]
  error?: string
}

export interface NodeLogEvent {
  session_id: string
  time: string
  level: string
  payload: string
}

export interface WARPRegisterResult {
  protocol: "wireguard" | "masque"
  private_key: string
  public_key: string
  ip: string
  ipv6: string
  server: string
  server_v4?: string
  server_v6?: string
  port: number
  reserved?: string
  sni?: string
  mtu: number
  registered_by?: "agent" | "hub"
}

export interface NodeOutboundRuleGroup {
  target: string
  rule_presets?: string[]
  rule_sets?: string[]
  geo_sites?: string[]
  custom_domains?: string[]
}

export interface NodeOutboundRouting {
  mode?: OutboundRouteMode
  target?: string
  rule_presets?: string[]
  custom_domains?: string[]
  rules?: NodeOutboundRuleGroup[]
  fallback_target?: string
}

export interface NodeOutboundConfig {
  outbounds?: NodeOutbound[]
  routing?: NodeOutboundRouting
}

export interface Node {
  id: number
  name: string
  host: string
  tags: string[]
  token: string
  enabled: boolean
  traffic_limit: number
  traffic_used: number
  upload_used: number
  download_used: number
  traffic_source: TrafficSource
  traffic_billing_mode: TrafficBillingMode
  traffic_interface: string
  traffic_multiplier: number
  reset_day: number
  last_reset_at: string | null
  expire_at: string | null
  billing_cycle: string
  auto_renew: boolean
  remark: string
  server_template_id: number | null
  server_log_level: string
  server_ipv6: boolean | null
  outbound_config?: NodeOutboundConfig
  extra_server_yaml: string
  mihomo_version: string
  agent_version: string
  config_hash: string
  config_status: "synced" | "pending" | "error"
  config_error: string
  last_seen_at: string | null
  created_at: string
  updated_at: string
  online: boolean
  mihomo_running: boolean
  os?: string
  arch?: string
  cpu_percent: number
  mem_used: number
  mem_total: number
  mihomo_mem_used: number
  active_connections: number
  up_rate: number
  down_rate: number
  nic_up_rate: number
  nic_down_rate: number
  uptime_sec: number
  detected_interface?: string
  available_interfaces?: string[]
  inbound_count: number
}

export interface ClientEndpointSource {
  url: string
  name?: string
  count?: number
  port?: number
  match_mode?: "keyword" | "regex"
  include_filter?: string
  exclude_filter?: string
  enabled: boolean
}

export interface ResolvedEndpoint {
  host: string
  port: number
  label?: string
}

export interface ClientEndpointTestResult {
  total: number
  matched: number
  applied: number
  endpoints: ResolvedEndpoint[]
}

export interface InboundSettings {
  proxy_name?: string
  client_server?: string
  client_port?: number
  client_tls?: boolean
  client_endpoint_apis?: ClientEndpointSource[]
  relay_only?: boolean
  // Security
  security?: "none" | "tls" | "reality"
  allow_insecure?: boolean
  sni?: string
  alpn?: string[]
  skip_cert_verify?: boolean
  cert_fingerprint_mode?: "auto" | "pin" | "custom" | "off" | ""
  cert_fingerprint?: string
  client_fingerprint?: string
  ech_key?: string
  ech_enable?: boolean
  ech_config?: string
  client_auth_type?: string
  client_auth_cert?: string
  port_range?: string
  routing_mark?: number
  listener_rule?: string
  listener_proxy?: string
  network?: "tcp" | "ws" | "grpc" | "xhttp"
  ws_path?: string
  ws_host?: string
  grpc_service_name?: string
  xhttp_path?: string
  xhttp_mode?: string
  xhttp_host?: string
  xhttp_no_sse_header?: boolean
  xhttp_x_padding_bytes?: string
  xhttp_max_receive_buffer_per_stream?: number
  reality_dest?: string
  reality_server_names?: string[]
  reality_private_key?: string
  reality_public_key?: string
  reality_short_ids?: string[]
  flow?: string
  vless_decryption?: string
  vless_encryption?: string
  alter_id?: number
  cipher?: string
  up_mbps?: number
  down_mbps?: number
  ignore_client_bandwidth?: boolean
  obfs?: string
  obfs_password?: string
  masquerade?: string
  hop_ports?: string
  bbr_profile?: string
  congestion_controller?: string
  cwnd?: number
  max_idle_time?: number
  udp_relay_mode?: string
  padding_scheme?: string
  ss_cipher?: string
  ss_server_password?: string
  udp?: boolean
  mieru_transport?: string
  mieru_port_range?: string
  mieru_multiplexing?: string
  mieru_handshake_mode?: string
  mieru_traffic_pattern?: string
  mieru_tcp_idle_timeout?: number
  mieru_user_hint_mandatory?: boolean
  trusttunnel_network?: string
  trusttunnel_max_connections?: number
  trusttunnel_min_streams?: number
  trusttunnel_max_streams?: number
  name_cert_verify?: string
  naive_network?: string
  naive_protocol?: string
  naive_udp_over_tcp?: boolean
  naive_udp_over_tcp_version?: number
  naive_insecure_concurrency?: number
  naive_extra_headers?: string
  naive_idle_timeout?: number
  naive_tunnel_timeout?: number
  naive_ca?: string
  shadowquic_jls_addr?: string
  shadowquic_jls_sni?: string
  shadowquic_jls_proxy?: string
  shadowquic_zero_rtt?: boolean
  snell_psk?: string
  snell_version?: number
  snell_mode?: string
  snell_v6_userkey?: boolean
  snell_obfs_mode?: string
  snell_obfs_host?: string
  sudoku_version?: number
  sudoku_key?: string
  sudoku_server_public_key?: string
  sudoku_aead_method?: string
  sudoku_table_type?: string
  sudoku_custom_table?: string
  sudoku_multiplex?: string
  sudoku_padding_rate?: number
  sudoku_udp_mode?: string
  sudoku_conns?: number
  sudoku_enable_pure_downlink?: boolean
  sudoku_disable_http_mask?: boolean
  sudoku_http_mask_mode?: string
  sudoku_http_mask_tls?: boolean
  sudoku_http_mask_host?: string
  sudoku_path_root?: string
  sudoku_fallback?: string
  extra_server_yaml?: string
  extra_client_yaml?: string
}

export interface Inbound {
  id: number
  node_id: number
  name: string
  tag: string
  tags: string[]
  protocol: Protocol
  listen: string
  port: number
  cert_id: number | null
  enabled: boolean
  traffic_used: number
  upload_used: number
  download_used: number
  settings: InboundSettings
  created_at: string
  updated_at: string
}

export type RelayNetwork = "tcp,udp" | "tcp" | "udp"
export type RelayRouteMode = "node" | "external" | "chain"
export type RelayProviderSource = "subscription" | "yaml"
export type ChainStrategy = "single" | "url-test" | "fallback" | "select"

export interface RelayProxySummary {
  name: string
  type: string
  server?: string
  port?: number
  udp?: boolean
}

export interface RelayProvider {
  id: number
  name: string
  enabled: boolean
  source_type: RelayProviderSource
  sub_url: string
  user_agent: string
  update_interval: number
  raw_yaml: string
  proxies: RelayProxySummary[]
  proxy_count: number
  traffic_upload: number
  traffic_download: number
  traffic_total: number
  expire_at: string | null
  last_sync_at: string | null
  last_error: string
  remark: string
  sort_order: number
  created_at: string
  updated_at: string
}

export interface RelayProviderInput {
  name: string
  enabled: boolean
  source_type: RelayProviderSource
  sub_url: string
  user_agent: string
  update_interval: number
  raw_yaml: string
  remark: string
}

export interface RelayPool {
  id: number
  name: string
  enabled: boolean
  default_host: string
  traffic_limit: number
  traffic_used: number
  upload_used: number
  download_used: number
  traffic_billing_mode: TrafficBillingMode
  traffic_multiplier: number
  reset_day: number
  last_reset_at: string | null
  expire_at: string | null
  billing_cycle: string
  auto_renew: boolean
  remark: string
  sort_order: number
  created_at: string
  updated_at: string
}

export interface RelayPoolInput {
  name: string
  enabled: boolean
  default_host: string
  traffic_limit: number
  traffic_used?: number
  traffic_billing_mode: TrafficBillingMode
  traffic_multiplier: number
  reset_day: number
  expire_at: string | null
  billing_cycle: string
  auto_renew: boolean
  remark: string
}

export interface RelayRoute {
  id: number
  name: string
  tags: string[]
  enabled: boolean
  mode: RelayRouteMode
  pool_id: number | null
  provider_id: number | null
  entry_node_id: number | null
  entry_host: string
  entry_listen: string
  entry_port: number
  share_host: string
  network: RelayNetwork
  target_inbound_id: number | null
  target_addr: string
  exit_node_id: number | null
  exit_inbound_id: number | null
  chain_proxies: string[]
  chain_filter: string
  chain_strategy: ChainStrategy | string
  chain_test_url: string
  chain_interval: number
  chain_tolerance: number
  chain_expose_group: boolean
  traffic_used: number
  upload_used: number
  download_used: number
  sort_order: number
  created_at: string
  updated_at: string
}

export interface RelayRouteInput {
  name: string
  tags?: string[]
  enabled: boolean
  mode: RelayRouteMode
  pool_id: number | null
  provider_id?: number | null
  entry_node_id: number | null
  entry_host: string
  entry_listen: string
  entry_port: number
  share_host: string
  network: RelayNetwork
  target_inbound_id: number | null
  target_addr: string
  exit_node_id: number | null
  exit_inbound_id: number | null
  chain_proxies?: string[]
  chain_filter?: string
  chain_strategy?: ChainStrategy | string
  chain_test_url?: string
  chain_interval?: number
  chain_tolerance?: number
  chain_expose_group?: boolean
}

export interface Certificate {
  id: number
  name: string
  domain: string
  sans: string[]
  source: "self_signed" | "manual" | "acme"
  acme_provider?: string
  acme_email?: string
  acme_credentials?: Record<string, string>
  cert_pem?: string
  fingerprint?: string
  issuer: string
  not_before: string | null
  not_after: string | null
  auto_renew: boolean
  last_error: string
  created_at: string
  updated_at: string
}

export type AccessMode = "all" | "rule" | "manual"
export type MatchMode = "all" | "any"

export interface AccessPolicy {
  node_mode: AccessMode
  node_match?: MatchMode
  node_tags?: string[]
  node_name_regex?: string
  node_ids?: number[]
  exclude_node_ids?: number[]

  inbound_mode: AccessMode
  inbound_match?: MatchMode
  inbound_protocols?: Protocol[]
  inbound_tags?: string[]
  inbound_name_regex?: string
  inbound_ids?: number[]
  exclude_inbound_ids?: number[]
}

export type UserTrafficResetCycle = "" | "monthly" | "quarterly" | "semiannual" | "yearly"

export interface User {
  id: number
  username: string
  email: string
  uuid: string
  password: string
  ss_key_16: string
  ss_key_32: string
  sudoku_v2_key: string
  sub_token: string
  enabled: boolean
  access_policy: AccessPolicy
  traffic_limit: number
  traffic_used: number
  upload_used: number
  download_used: number
  traffic_reset_cycle: UserTrafficResetCycle | string
  traffic_reset_day: number
  last_reset_at: string | null
  expire_at: string | null
  template_id: number | null
  node_ids: number[]
  inbound_count: number
  remark: string
  created_at: string
  updated_at: string
}

export type TemplateKind = "client" | "server"

export interface Template {
  id: number
  kind: TemplateKind
  name: string
  description: string
  content: string
  is_default: boolean
  created_at: string
  updated_at: string
}

export type DashboardRange = "24h" | "7d" | "30d" | "all" | "custom"

export interface DashboardRangeParams {
  range: DashboardRange
  start?: string
  end?: string
}

export interface TrafficPoint {
  bucket: string
  upload: number
  download: number
}

export interface EntityTrafficSeries {
  id: number
  name: string
  total: number
  is_other?: boolean
  other_count?: number
  points: TrafficPoint[]
}

export type DashboardTrafficDimension = "node" | "user" | "user_node"

export interface DashboardTrafficSeriesResponse {
  range: DashboardRange
  start?: string
  end?: string
  timezone?: string
  granularity?: "hour" | "day"
  dimension: DashboardTrafficDimension
  series: EntityTrafficSeries[]
}

export interface NodeTrafficStat {
  node_id: number
  node_name: string
  upload: number
  download: number
  total: number
}

export interface UserTrafficStat {
  user_id: number
  username: string
  upload: number
  download: number
  total: number
}

export interface ProtocolTrafficStat {
  protocol: string
  upload: number
  download: number
  total: number
}

export interface TrafficBreakdownSummary {
  upload: number
  download: number
  total: number
}

export type TrafficNodeFilter = "all" | "normal" | "abnormal"
export type TrafficNodeStatus = "normal" | "disabled" | "expired" | "deleted"

export interface TrafficBreakdownNode {
  node_id: number
  node_name: string
  online: boolean
  deleted: boolean
  node_status?: TrafficNodeStatus
  upload: number
  download: number
  total: number
  active_users: number
}

export interface TrafficBreakdownUser {
  user_id: number
  username: string
  upload: number
  download: number
  total: number
  active_nodes: number
  traffic_limit: number
  traffic_used: number
}

export interface TrafficBreakdownUserNode {
  user_id: number
  username: string
  node_id: number
  node_name: string
  deleted: boolean
  node_status?: TrafficNodeStatus
  upload: number
  download: number
  total: number
}

export interface TrafficBreakdownRecordItem {
  id: number
  name: string
  deleted?: boolean
  node_status?: TrafficNodeStatus
  upload: number
  download: number
  total: number
}

export interface TrafficBreakdownRecord {
  bucket: string
  upload: number
  download: number
  total: number
  active_nodes: number
  active_users: number
  nodes: TrafficBreakdownRecordItem[]
  users: TrafficBreakdownRecordItem[]
}

export interface TrafficBreakdown {
  range: DashboardRange
  start?: string
  end?: string
  timezone: string
  granularity: "hour" | "day"
  node_filter?: TrafficNodeFilter
  node_id?: number
  user_id?: number
  bucket_count: number
  summary: TrafficBreakdownSummary
  records: TrafficBreakdownRecord[]
  nodes: TrafficBreakdownNode[]
  users: TrafficBreakdownUser[]
  user_nodes: TrafficBreakdownUserNode[]
  protocols: ProtocolTrafficStat[]
}

export interface DomainTrafficStat {
  domain: string
  upload: number
  download: number
  total: number
  node_count: number
  user_count: number
}

export interface DomainTrafficDetail {
  domain: string
  node_id: number
  node_name: string
  node_status: TrafficNodeStatus
  user_id: number
  username: string
  upload: number
  download: number
  total: number
}

export interface DomainTrafficReport {
  enabled: boolean
  retention_days: number
  range: DashboardRange
  start?: string
  end?: string
  timezone: string
  node_filter: TrafficNodeFilter
  node_id?: number
  user_id?: number
  summary: TrafficBreakdownSummary
  domains: DomainTrafficStat[]
  details: DomainTrafficDetail[]
}

export interface DashboardData {
  range: DashboardRange
  start?: string
  end?: string
  timezone?: string
  granularity?: "hour" | "day"
  summary: {
    total_nodes: number
    online_nodes: number
    expiring_soon_nodes: number
    total_users: number
    active_users: number
    expiring_soon_users: number
    total_certs: number
    expiring_certs: number
    active_connections: number
    up_rate: number
    down_rate: number
    total_traffic: number
  }
  nodes: Node[]
  top_users: User[]
  traffic_series: TrafficPoint[]
  node_traffic_series: EntityTrafficSeries[]
  user_traffic_series: EntityTrafficSeries[]
  node_traffic: NodeTrafficStat[]
  user_traffic: UserTrafficStat[]
  protocol_traffic: ProtocolTrafficStat[]
}

export interface InstallCommands {
  hub_url: string
  token: string
  agent_image?: string
  watchtower_image?: string
  docker_compose: string
  docker_run: string
  binary_install: string
  binary_update?: string
  binary_update_mihomo?: string
  binary_uninstall?: string
}

export interface CloudflareAccount {
  id: string
  name: string
}

export interface CloudflareZone {
  id: string
  name: string
  account_id: string
}

export interface CloudflareTunnelSummary {
  id: string
  name: string
  status: string
  account_id: string
  remote_config: boolean
}

export interface CloudflareInspectResponse {
  accounts: CloudflareAccount[]
  zones: CloudflareZone[]
  tunnels: CloudflareTunnelSummary[]
}

export interface CloudflareTunnelRouteInput {
  hostname: string
  zone_id: string
  service: string
  no_tls_verify?: boolean
  overwrite_dns?: boolean
}

export interface CloudflareDNSResult {
  hostname: string
  status: "created" | "updated" | "unchanged" | "conflict" | "error" | "skipped"
  message?: string
}

export interface CloudflareProvisionResponse {
  tunnel_id: string
  tunnel_name: string
  tunnel_token: string
  saved_token: boolean
  routes_applied: number
  dns_results: CloudflareDNSResult[]
}

export interface GeoXURLs {
  geosite: string
  geoip: string
  mmdb: string
  asn: string
}

export interface SystemSettings {
  hub_public_url: string
  site_title?: string
  site_description?: string
  timezone?: string
  effective_timezone?: string
  acme_email: string
  agent_image: string
  watchtower_image?: string
  sub_path: string
  cf_api_token?: string
  cf_api_token_masked?: string
  has_cf_api_token?: boolean
  clear_cf_api_token?: boolean
  github_token?: string
  github_token_masked?: string
  has_github_token?: boolean
  clear_github_token?: boolean
  geox_url?: GeoXURLs
  node_expire_delete_days?: number
  domain_stats_enabled?: boolean
  domain_stats_retention_days?: number
}

export interface GeoTagItem {
  tag: string
  count: number
}

export interface GeoDataFileStatus {
  kind: "geosite" | "geoip" | "mmdb" | "asn"
  url: string
  downloaded: boolean
  size_bytes: number
  updated_at: string | null
  tag_count: number
}

export interface GeoDataTagsResponse {
  kind: "geosite" | "geoip"
  source: "local" | "builtin"
  total: number
  tags: GeoTagItem[]
}

export interface RuleSet {
  id: number
  name: string
  behavior: "domain" | "ipcidr"
  description: string
  rules_text: string
  rule_count: number
  mrs_size: number
  compiled_at: string | null
  last_error: string
  created_at: string
  updated_at: string
}

export interface DatabaseStats {
  db_path: string
  db_size_bytes: number
  wal_size_bytes: number
  shm_size_bytes: number
  total_size_bytes: number
  page_size: number
  page_count: number
  freelist_count: number
  reclaimable_bytes: number
  journal_mode: string
  table_counts: Record<string, number>
}

export interface RuntimeConfigInfo {
  config_path: string
  data_dir: string
  version: string
  traffic_retention_days: number
  trust_proxy: boolean
  allow_private_webhook: boolean
  cors_origins: string[]
}

export interface DatabaseStatsResponse {
  stats: DatabaseStats
  runtime: RuntimeConfigInfo
}

export interface DatabaseVacuumResult {
  before_bytes: number
  after_bytes: number
  reclaimed_bytes: number
  stats: DatabaseStats
}

export interface DatabaseCleanupResult {
  traffic_deleted: number
  domain_traffic_deleted?: number
  logs_deleted: number
  deleted_node_traffic_removed?: number
  deleted_nodes_removed?: number
  expired_nodes_deleted?: number
  stats: DatabaseStats
}

export interface MihomoReleaseInfo {
  version: string
  published_at?: string
  release_url?: string
  assets: string[]
  checked_at: string
  cached: boolean
}

export interface CustomTheme {
  id: string
  name: string
  source_url?: string
  theme?: Record<string, string>
  light: Record<string, string>
  dark: Record<string, string>
  created_at?: string
  updated_at?: string
}

export interface ThemeConfig {
  active_theme_id: string
  custom_themes: CustomTheme[]
}

export interface PublicSiteMeta {
  site_title?: string
  site_description?: string
}

export interface PublicSubNode {
  name: string
  online: boolean
  protocols: string[]
}

export interface PublicSubInfo {
  username: string
  display_name?: string
  enabled: boolean
  status: "active" | "expiring" | "expired" | "exhausted" | "disabled"
  traffic_limit: number
  traffic_used: number
  upload_used: number
  download_used: number
  traffic_reset_cycle?: string
  traffic_reset_day?: number
  expire_at: string | null
  sub_url: string
  download_url: string
  raw_url: string
  nodes: PublicSubNode[]
  yaml?: string
}

export type NotificationProvider = "telegram" | "bark" | "discord" | "generic" | "smtp" | "custom"

export type NotificationEventType =
  | "node_offline"
  | "node_online"
  | "node_config_error"
  | "node_upgrade"
  | "node_traffic"
  | "node_expiring"
  | "hub_started"
  | "cert_renew"
  | "cert_expiring"
  | "user_exhausted"
  | "admin_login_failed"
  | "scheduled_report"
  | "test"

export interface NotificationChannel {
  id: number
  name: string
  provider: NotificationProvider | string
  url?: string
  masked_url?: string
  enabled: boolean
  events: string[]
  remark: string
  created_at: string
  updated_at: string
}

export interface NotificationRules {
  enabled: boolean
  node_offline: boolean
  node_offline_delay_sec: number
  node_online: boolean
  node_config_error: boolean
  node_upgrade: boolean
  node_traffic_alert: boolean
  node_traffic_thresholds: number[]
  node_expiring: boolean
  node_expiring_days: number
  hub_started: boolean
  cert_renew: boolean
  cert_expiring: boolean
  cert_expiring_days: number
  user_exhausted: boolean
  admin_login_failed: boolean
}

export interface NotificationSchedule {
  id: number
  name: string
  enabled: boolean
  frequency: "daily" | "weekly" | "monthly"
  time_of_day: string
  weekday: number
  day_of_month: number
  timezone: string
  traffic_display_mode: "used" | "remaining"
  include_summary: boolean
  include_node_traffic: boolean
  node_limit: number
  include_expiring: boolean
  include_top_users: boolean
  channel_ids: number[]
  last_run_at: string | null
  created_at: string
  updated_at: string
}

export interface NotificationLog {
  id: number
  event_type: NotificationEventType | string
  channel_id: number | null
  channel_name: string
  title: string
  message: string
  status: "success" | "failed"
  error: string
  created_at: string
}

export interface ScheduleRunResult {
  title: string
  message: string
  total_channels: number
  success_count: number
  failed_count: number
  failed_channels?: string[]
}
