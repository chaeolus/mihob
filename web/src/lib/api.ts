import i18n from "./i18n"
import type {
  Admin,
  Certificate,
  ClientEndpointTestResult,
  CloudflareInspectResponse,
  CloudflareProvisionResponse,
  CloudflareTunnelRouteInput,
  DashboardData,
  DashboardRange,
  DashboardRangeParams,
  DashboardTrafficDimension,
  DashboardTrafficSeriesResponse,
  DatabaseCleanupResult,
  DatabaseStatsResponse,
  DatabaseVacuumResult,
  DomainTrafficReport,
  GeoDataFileStatus,
  GeoDataTagsResponse,
  Inbound,
  InstallCommands,
  MihomoReleaseInfo,
  Node,
  NodeConnectionsSnapshot,
  NodeKernelInfo,
  NodeOutboundConfig,
  NotificationChannel,
  NotificationLog,
  NotificationRules,
  NotificationSchedule,
  ProxyDelayResult,
  PublicSiteMeta,
  PublicSubInfo,
  RelayPool,
  RelayPoolInput,
  RelayProvider,
  RelayProviderInput,
  RelayRoute,
  RelayRouteInput,
  RuleSet,
  ScheduleRunResult,
  SystemSettings,
  Template,
  TrafficBreakdown,
  TrafficNodeFilter,
  User,
  WARPRegisterResult,
} from "./types"

const TOKEN_KEY = "mihob_admin_token"

export function getStoredToken(): string | null {
  return localStorage.getItem(TOKEN_KEY)
}

export function setStoredToken(token: string | null) {
  if (token) {
    localStorage.setItem(TOKEN_KEY, token)
  } else {
    localStorage.removeItem(TOKEN_KEY)
  }
}

export class ApiError extends Error {
  status: number
  constructor(status: number, message: string) {
    super(message)
    this.status = status
  }
}

async function request<T>(
  path: string,
  init?: RequestInit,
  options?: { public?: boolean }
): Promise<T> {
  const headers = new Headers(init?.headers)
  if (!headers.has("Content-Type") && init?.body && !(init.body instanceof FormData)) {
    headers.set("Content-Type", "application/json")
  }
  const hadToken = !options?.public && Boolean(getStoredToken())
  if (!options?.public) {
    const token = getStoredToken()
    if (token) {
      headers.set("Authorization", `Bearer ${token}`)
    }
  }

  const res = await fetch(path, { ...init, headers })
  if (res.status === 401 && !options?.public) {
    setStoredToken(null)
    if (hadToken) {
      window.dispatchEvent(new Event("mihob:unauthorized"))
    }
  }
  const text = await res.text()
  let data: unknown = null
  let parseFailed = false
  if (text) {
    try {
      data = JSON.parse(text)
    } catch {
      parseFailed = true
      data = text
    }
  }
  if (!res.ok) {
    const msg =
      typeof data === "object" && data && "error" in data
        ? String((data as { error: unknown }).error)
        : i18n.t("common.requestFailed", { status: res.status })
    throw new ApiError(res.status, msg)
  }
  if (parseFailed) {
    throw new ApiError(res.status, i18n.t("common.requestFailed", { status: res.status }))
  }
  return data as T
}

export const queryKeys = {
  me: ["auth", "me"] as const,
  dashboard: ["dashboard"] as const,
  dashboardSummary: ["dashboard", "summary"] as const,
  dashboardRange: (range: DashboardRange, start = "", end = "") =>
    ["dashboard", "summary", range, start, end] as const,
  dashboardTrafficBreakdown: (
    range: DashboardRange,
    start = "",
    end = "",
    nodeFilter: TrafficNodeFilter = "all",
    nodeId = 0,
    userId = 0
  ) => ["dashboard", "traffic-breakdown", range, start, end, nodeFilter, nodeId, userId] as const,
  dashboardTrafficDomains: (
    range: DashboardRange,
    start = "",
    end = "",
    nodeFilter: TrafficNodeFilter = "all",
    nodeId = 0,
    userId = 0,
    search = "",
    limit = 200
  ) =>
    [
      "dashboard",
      "traffic-domains",
      range,
      start,
      end,
      nodeFilter,
      nodeId,
      userId,
      search,
      limit,
    ] as const,
  dashboardTrafficSeries: (
    range: DashboardRange,
    dimension: DashboardTrafficDimension,
    idsKey: string,
    userId = 0,
    nodeId = 0,
    start = "",
    end = ""
  ) =>
    ["dashboard", "traffic-series", range, start, end, dimension, userId, nodeId, idsKey] as const,
  nodes: ["nodes", "list"] as const,
  node: (id: number) => ["nodes", "detail", id] as const,
  nodeConnections: (id: number, limit = 500) => ["nodes", id, "connections", limit] as const,
  nodeKernel: (id: number, ruleLimit = 500) => ["nodes", id, "kernel", ruleLimit] as const,
  mihomoLatest: ["mihomo", "latest"] as const,
  nodeInstall: (id: number) => ["nodes", id, "install"] as const,
  allInbounds: ["inbounds", "all"] as const,
  inbounds: (nodeId: number) => ["nodes", nodeId, "inbounds"] as const,
  relayPools: ["relay-pools"] as const,
  relayProviders: ["relay-providers"] as const,
  relayRoutes: ["relay-routes"] as const,
  certificates: ["certificates"] as const,
  users: ["users"] as const,
  templates: ["templates"] as const,
  ruleSets: ["rulesets"] as const,
  geodataStatus: ["geodata", "status"] as const,
  geodataTags: (kind: "geosite" | "geoip", q: string) => ["geodata", "tags", kind, q] as const,
  settings: ["settings"] as const,
  databaseStats: ["settings", "database", "stats"] as const,
  publicSiteMeta: ["public", "meta"] as const,
  publicSub: (path: string) => ["public", "sub", path] as const,
  notificationChannels: ["notifications", "channels"] as const,
  notificationRules: ["notifications", "rules"] as const,
  notificationSchedules: ["notifications", "schedules"] as const,
  notificationLogs: ["notifications", "logs"] as const,
}

export const api = {
  login: (body: { username: string; password: string }) =>
    request<{ token: string; admin: Admin }>(
      "/api/auth/login",
      {
        method: "POST",
        body: JSON.stringify(body),
      },
      { public: true }
    ),
  me: () => request<Admin>("/api/auth/me"),
  changePassword: (body: { old_password: string; new_password: string }) =>
    request<{ status: string; token?: string }>("/api/auth/password", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  changeUsername: (body: { current_password: string; new_username: string }) =>
    request<{ status: string; token: string; admin: Admin }>("/api/auth/username", {
      method: "POST",
      body: JSON.stringify(body),
    }),

  dashboard: (params: DashboardRangeParams | DashboardRange = "24h", signal?: AbortSignal) => {
    const p: DashboardRangeParams = typeof params === "string" ? { range: params } : params
    const qs = new URLSearchParams({ range: p.range })
    if (p.range === "custom" && p.start && p.end) {
      qs.set("start", p.start)
      qs.set("end", p.end)
    }
    return request<DashboardData>(`/api/dashboard?${qs.toString()}`, { signal })
  },
  dashboardTrafficBreakdown: (
    params:
      | (DashboardRangeParams & {
          nodeFilter?: TrafficNodeFilter
          nodeId?: number
          userId?: number
        })
      | DashboardRange = "24h",
    signal?: AbortSignal
  ) => {
    const p: DashboardRangeParams & {
      nodeFilter?: TrafficNodeFilter
      nodeId?: number
      userId?: number
    } = typeof params === "string" ? { range: params } : params
    const qs = new URLSearchParams({ range: p.range })
    if (p.range === "custom" && p.start && p.end) {
      qs.set("start", p.start)
      qs.set("end", p.end)
    }
    if (p.nodeFilter && p.nodeFilter !== "all") {
      qs.set("node_filter", p.nodeFilter)
    }
    if (p.nodeId && p.nodeId > 0) {
      qs.set("node_id", String(p.nodeId))
    }
    if (p.userId && p.userId > 0) {
      qs.set("user_id", String(p.userId))
    }
    return request<TrafficBreakdown>(`/api/dashboard/traffic-breakdown?${qs.toString()}`, {
      signal,
    })
  },
  dashboardTrafficDomains: (
    params: DashboardRangeParams & {
      nodeFilter?: TrafficNodeFilter
      nodeId?: number
      userId?: number
      search?: string
      limit?: number
    },
    signal?: AbortSignal
  ) => {
    const qs = new URLSearchParams({ range: params.range })
    if (params.range === "custom" && params.start && params.end) {
      qs.set("start", params.start)
      qs.set("end", params.end)
    }
    if (params.nodeFilter && params.nodeFilter !== "all") {
      qs.set("node_filter", params.nodeFilter)
    }
    if (params.nodeId && params.nodeId > 0) {
      qs.set("node_id", String(params.nodeId))
    }
    if (params.userId && params.userId > 0) {
      qs.set("user_id", String(params.userId))
    }
    if (params.search?.trim()) {
      qs.set("search", params.search.trim())
    }
    if (params.limit && params.limit > 0) {
      qs.set("limit", String(params.limit))
    }
    return request<DomainTrafficReport>(`/api/dashboard/traffic-domains?${qs.toString()}`, {
      signal,
    })
  },
  dashboardTrafficSeries: (
    range: DashboardRange,
    dimension: DashboardTrafficDimension,
    ids: number[],
    opts?: { userId?: number; nodeId?: number; start?: string; end?: string; signal?: AbortSignal }
  ) => {
    const params = new URLSearchParams({ range, dimension })
    if (range === "custom" && opts?.start && opts?.end) {
      params.set("start", opts.start)
      params.set("end", opts.end)
    }
    if (ids.length > 0) {
      params.set("ids", ids.join(","))
    }
    if (opts?.userId && opts.userId > 0) {
      params.set("user_id", String(opts.userId))
    }
    if (opts?.nodeId && opts.nodeId > 0) {
      params.set("node_id", String(opts.nodeId))
    }
    return request<DashboardTrafficSeriesResponse>(
      `/api/dashboard/traffic-series?${params.toString()}`,
      { signal: opts?.signal }
    )
  },

  // Nodes
  listNodes: () => request<Node[]>("/api/nodes"),
  getNode: (id: number) => request<Node>(`/api/nodes/${id}`),
  getNodeConnections: (id: number, limit = 500) =>
    request<NodeConnectionsSnapshot>(`/api/nodes/${id}/connections?limit=${limit}`),
  closeNodeConnection: (id: number, connId: string) =>
    request<{ status: string }>(`/api/nodes/${id}/connections/${encodeURIComponent(connId)}`, {
      method: "DELETE",
    }),
  closeAllNodeConnections: (id: number) =>
    request<{ status: string }>(`/api/nodes/${id}/connections`, {
      method: "DELETE",
    }),
  getNodeKernelInfo: (id: number, ruleLimit = 500) =>
    request<NodeKernelInfo>(`/api/nodes/${id}/kernel?rule_limit=${ruleLimit}`),
  getNodeLogsStreamUrl: (id: number, level = "info") =>
    `/api/nodes/${id}/logs/stream?level=${encodeURIComponent(level)}`,
  reorderNodes: (ids: number[]) =>
    request<{ status: string }>("/api/nodes/reorder", {
      method: "PUT",
      body: JSON.stringify({ ids }),
    }),
  createNode: (body: Record<string, unknown>) =>
    request<Node>("/api/nodes", { method: "POST", body: JSON.stringify(body) }),
  updateNode: (id: number, body: Record<string, unknown>) =>
    request<Node>(`/api/nodes/${id}`, { method: "PUT", body: JSON.stringify(body) }),
  setNodeEnabled: (id: number, enabled: boolean) =>
    request<Node>(`/api/nodes/${id}/enabled`, {
      method: "PATCH",
      body: JSON.stringify({ enabled }),
    }),
  deleteNode: (id: number) => request<{ status: string }>(`/api/nodes/${id}`, { method: "DELETE" }),
  resetNodeTraffic: (id: number) =>
    request<{ status: string }>(`/api/nodes/${id}/reset-traffic`, { method: "POST" }),
  regenerateNodeToken: (id: number) =>
    request<{ token: string }>(`/api/nodes/${id}/regenerate-token`, { method: "POST" }),
  pushNodeConfig: (id: number) =>
    request<{ status: string }>(`/api/nodes/${id}/push-config`, { method: "POST" }),
  restartNode: (id: number) =>
    request<{ status: string }>(`/api/nodes/${id}/restart`, { method: "POST" }),
  testNodeOutbounds: (
    id: number,
    body?: { names?: string[]; test_url?: string; timeout_ms?: number }
  ) =>
    request<{ results: Record<string, ProxyDelayResult> }>(`/api/nodes/${id}/outbounds/test`, {
      method: "POST",
      body: JSON.stringify(body ?? {}),
    }),
  getLatestMihomo: (refresh = false) =>
    request<MihomoReleaseInfo>(`/api/mihomo/latest${refresh ? "?refresh=1" : ""}`),
  getNodeInstall: (id: number) => request<InstallCommands>(`/api/nodes/${id}/install`),

  // Inbounds
  listAllInbounds: () => request<Inbound[]>("/api/inbounds"),
  listInbounds: (nodeId: number) => request<Inbound[]>(`/api/nodes/${nodeId}/inbounds`),
  reorderInbounds: (nodeId: number, ids: number[]) =>
    request<{ status: string }>(`/api/nodes/${nodeId}/inbounds/reorder`, {
      method: "PUT",
      body: JSON.stringify({ ids }),
    }),
  createInbound: (nodeId: number, body: Record<string, unknown>) =>
    request<Inbound>(`/api/nodes/${nodeId}/inbounds`, {
      method: "POST",
      body: JSON.stringify(body),
    }),
  previewInbound: (nodeId: number, body: Record<string, unknown>) =>
    request<{ server_yaml: string; client_yaml: string }>(`/api/nodes/${nodeId}/inbounds/preview`, {
      method: "POST",
      body: JSON.stringify(body),
    }),
  updateInbound: (id: number, body: Record<string, unknown>) =>
    request<Inbound>(`/api/inbounds/${id}`, {
      method: "PUT",
      body: JSON.stringify(body),
    }),
  setInboundEnabled: (id: number, enabled: boolean) =>
    request<Inbound>(`/api/inbounds/${id}/enabled`, {
      method: "PATCH",
      body: JSON.stringify({ enabled }),
    }),
  deleteInbound: (id: number) =>
    request<{ status: string }>(`/api/inbounds/${id}`, { method: "DELETE" }),

  // Relay Pools & Routes
  listRelayPools: () => request<RelayPool[]>("/api/relay-pools"),
  reorderRelayPools: (ids: number[]) =>
    request<{ status: string }>("/api/relay-pools/reorder", {
      method: "PUT",
      body: JSON.stringify({ ids }),
    }),
  createRelayPool: (body: RelayPoolInput) =>
    request<RelayPool>("/api/relay-pools", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  updateRelayPool: (id: number, body: RelayPoolInput) =>
    request<RelayPool>(`/api/relay-pools/${id}`, {
      method: "PUT",
      body: JSON.stringify(body),
    }),
  setRelayPoolEnabled: (id: number, enabled: boolean) =>
    request<RelayPool>(`/api/relay-pools/${id}/enabled`, {
      method: "PATCH",
      body: JSON.stringify({ enabled }),
    }),
  resetRelayPoolTraffic: (id: number) =>
    request<RelayPool>(`/api/relay-pools/${id}/reset-traffic`, { method: "POST" }),
  deleteRelayPool: (id: number) =>
    request<{ status: string }>(`/api/relay-pools/${id}`, { method: "DELETE" }),

  listRelayProviders: () => request<RelayProvider[]>("/api/relay-providers"),
  reorderRelayProviders: (ids: number[]) =>
    request<{ status: string }>("/api/relay-providers/reorder", {
      method: "PUT",
      body: JSON.stringify({ ids }),
    }),
  createRelayProvider: (body: RelayProviderInput) =>
    request<RelayProvider>("/api/relay-providers", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  updateRelayProvider: (id: number, body: RelayProviderInput) =>
    request<RelayProvider>(`/api/relay-providers/${id}`, {
      method: "PUT",
      body: JSON.stringify(body),
    }),
  setRelayProviderEnabled: (id: number, enabled: boolean) =>
    request<RelayProvider>(`/api/relay-providers/${id}/enabled`, {
      method: "PATCH",
      body: JSON.stringify({ enabled }),
    }),
  syncRelayProvider: (id: number) =>
    request<RelayProvider>(`/api/relay-providers/${id}/sync`, { method: "POST" }),
  deleteRelayProvider: (id: number) =>
    request<{ status: string }>(`/api/relay-providers/${id}`, { method: "DELETE" }),

  listRelayRoutes: () => request<RelayRoute[]>("/api/relay-routes"),
  reorderRelayRoutes: (ids: number[]) =>
    request<{ status: string }>("/api/relay-routes/reorder", {
      method: "PUT",
      body: JSON.stringify({ ids }),
    }),
  createRelayRoute: (body: RelayRouteInput) =>
    request<RelayRoute>("/api/relay-routes", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  updateRelayRoute: (id: number, body: RelayRouteInput) =>
    request<RelayRoute>(`/api/relay-routes/${id}`, {
      method: "PUT",
      body: JSON.stringify(body),
    }),
  setRelayRouteEnabled: (id: number, enabled: boolean) =>
    request<RelayRoute>(`/api/relay-routes/${id}/enabled`, {
      method: "PATCH",
      body: JSON.stringify({ enabled }),
    }),
  resetRelayRouteTraffic: (id: number) =>
    request<RelayRoute>(`/api/relay-routes/${id}/reset-traffic`, { method: "POST" }),
  deleteRelayRoute: (id: number) =>
    request<{ status: string }>(`/api/relay-routes/${id}`, { method: "DELETE" }),
  keygen: (
    type:
      | "reality"
      | "wireguard"
      | "masque"
      | "ss2022_128"
      | "ss2022_256"
      | "short_id"
      | "password"
      | "snell_psk"
      | "sudoku_key"
      | "sudoku_v2"
  ) =>
    request<Record<string, string>>("/api/tools/keygen", {
      method: "POST",
      body: JSON.stringify({ type }),
    }),
  registerWARP: (body: {
    protocol: "wireguard" | "masque"
    license?: string
    jwt?: string
    node_id?: number
    source?: "auto" | "agent" | "hub"
  }) =>
    request<WARPRegisterResult>("/api/tools/warp-register", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  testClientEndpointAPI: (body: {
    url: string
    name?: string
    count?: number
    port?: number
    match_mode?: "keyword" | "regex"
    include_filter?: string
    exclude_filter?: string
  }) =>
    request<ClientEndpointTestResult>("/api/tools/cf-endpoints/test", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  fetchThemeUrl: (url: string) =>
    request<{ content: string; content_type?: string; final_url?: string }>(
      "/api/tools/fetch-theme",
      {
        method: "POST",
        body: JSON.stringify({ url }),
      }
    ),

  // Certificates
  listCertificates: () => request<Certificate[]>("/api/certificates"),
  reorderCertificates: (ids: number[]) =>
    request<{ status: string }>("/api/certificates/reorder", {
      method: "PUT",
      body: JSON.stringify({ ids }),
    }),
  createCertificate: (body: Record<string, unknown>) =>
    request<Certificate>("/api/certificates", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  renewCertificate: (id: number) =>
    request<Certificate>(`/api/certificates/${id}/renew`, { method: "POST" }),
  deleteCertificate: (id: number) =>
    request<{ status: string }>(`/api/certificates/${id}`, { method: "DELETE" }),

  // Users
  listUsers: () => request<User[]>("/api/users"),
  reorderUsers: (ids: number[]) =>
    request<{ status: string }>("/api/users/reorder", {
      method: "PUT",
      body: JSON.stringify({ ids }),
    }),
  createUser: (body: Record<string, unknown>) =>
    request<User>("/api/users", { method: "POST", body: JSON.stringify(body) }),
  updateUser: (id: number, body: Record<string, unknown>) =>
    request<User>(`/api/users/${id}`, { method: "PUT", body: JSON.stringify(body) }),
  setUserEnabled: (id: number, enabled: boolean) =>
    request<User>(`/api/users/${id}/enabled`, {
      method: "PATCH",
      body: JSON.stringify({ enabled }),
    }),
  deleteUser: (id: number) => request<{ status: string }>(`/api/users/${id}`, { method: "DELETE" }),
  resetUserTraffic: (id: number) =>
    request<{ status: string }>(`/api/users/${id}/reset-traffic`, { method: "POST" }),
  rotateUserToken: (id: number) =>
    request<{ sub_token: string }>(`/api/users/${id}/rotate-token`, { method: "POST" }),

  // Templates
  listTemplates: () => request<Template[]>("/api/templates"),
  createTemplate: (body: Record<string, unknown>) =>
    request<Template>("/api/templates", { method: "POST", body: JSON.stringify(body) }),
  updateTemplate: (id: number, body: Record<string, unknown>) =>
    request<Template>(`/api/templates/${id}`, { method: "PUT", body: JSON.stringify(body) }),
  deleteTemplate: (id: number) =>
    request<{ status: string }>(`/api/templates/${id}`, { method: "DELETE" }),
  previewTemplate: (body: { user_id: number; template_id?: number | null; content?: string }) =>
    request<{ yaml: string }>("/api/templates/preview", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  previewServerConfig: (body: {
    node_id?: number | null
    template_id?: number | null
    content?: string
    use_draft_template?: boolean
    server_log_level?: string
    server_ipv6?: boolean | null
    clear_server_ipv6?: boolean
    outbound_config?: NodeOutboundConfig
    extra_server_yaml?: string
  }) =>
    request<{ yaml: string }>("/api/templates/preview-server", {
      method: "POST",
      body: JSON.stringify(body),
    }),

  // GeoData & Custom MRS Rule Sets
  getGeoDataStatus: () => request<{ files: GeoDataFileStatus[] }>("/api/geodata/status"),
  updateGeoData: (kinds?: string[]) =>
    request<{ files: GeoDataFileStatus[]; errors?: Record<string, string> }>(
      "/api/geodata/update",
      {
        method: "POST",
        body: JSON.stringify({ kinds: kinds ?? [] }),
      }
    ),
  searchGeoDataTags: (kind: "geosite" | "geoip", q = "", limit = 80, signal?: AbortSignal) => {
    const params = new URLSearchParams({ kind, limit: String(limit) })
    if (q.trim()) params.set("q", q.trim())
    return request<GeoDataTagsResponse>(`/api/geodata/tags?${params.toString()}`, { signal })
  },
  listRuleSets: () => request<RuleSet[]>("/api/rulesets"),
  createRuleSet: (body: {
    name: string
    behavior: "domain" | "ipcidr"
    description?: string
    rules_text: string
  }) =>
    request<RuleSet>("/api/rulesets", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  updateRuleSet: (
    id: number,
    body: {
      name: string
      behavior: "domain" | "ipcidr"
      description?: string
      rules_text: string
    }
  ) =>
    request<RuleSet>(`/api/rulesets/${id}`, {
      method: "PUT",
      body: JSON.stringify(body),
    }),
  compileRuleSet: (id: number) =>
    request<RuleSet>(`/api/rulesets/${id}/compile`, { method: "POST" }),
  deleteRuleSet: (id: number) =>
    request<{ status: string }>(`/api/rulesets/${id}`, { method: "DELETE" }),

  // Settings
  getSettings: () => request<SystemSettings>("/api/settings"),
  updateSettings: (body: Partial<SystemSettings>) =>
    request<SystemSettings>("/api/settings", { method: "PUT", body: JSON.stringify(body) }),
  getDatabaseStats: () => request<DatabaseStatsResponse>("/api/settings/database/stats"),
  vacuumDatabase: () =>
    request<DatabaseVacuumResult>("/api/settings/database/vacuum", { method: "POST" }),
  cleanupDatabase: (body: {
    traffic_older_than_days?: number
    traffic_clear_all?: boolean
    traffic_start?: string
    traffic_end?: string
    domain_traffic_older_than_days?: number
    domain_traffic_clear_all?: boolean
    domain_traffic_start?: string
    domain_traffic_end?: string
    clear_notification_logs?: boolean
    clear_deleted_node_traffic?: boolean
    delete_expired_offline_nodes_days?: number
    delete_all_expired_offline_nodes?: boolean
    expired_nodes_start?: string
    expired_nodes_end?: string
  }) =>
    request<DatabaseCleanupResult>("/api/settings/database/cleanup", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  downloadDatabaseBackup: async (): Promise<{ blob: Blob; filename: string }> => {
    const headers = new Headers()
    const token = getStoredToken()
    if (token) {
      headers.set("Authorization", `Bearer ${token}`)
    }
    const res = await fetch("/api/settings/backup", { headers })
    if (res.status === 401) {
      setStoredToken(null)
      window.dispatchEvent(new Event("mihob:unauthorized"))
    }
    if (!res.ok) {
      let msg = i18n.t("common.requestFailed", { status: res.status })
      try {
        const errBody = (await res.json()) as { error?: string }
        if (errBody?.error) msg = errBody.error
      } catch {
        // ignore non-json error body
      }
      throw new ApiError(res.status, msg)
    }
    const disp = res.headers.get("Content-Disposition") || ""
    const match = disp.match(/filename="?([^"]+)"?/i)
    const filename = match?.[1] || `mihob-backup-${new Date().toISOString().slice(0, 10)}.db`
    const blob = await res.blob()
    return { blob, filename }
  },

  // Public Site Meta
  getPublicSiteMeta: () => request<PublicSiteMeta>("/api/public/meta", undefined, { public: true }),

  // Cloudflare Tunnel Provisioning
  inspectCloudflare: (body: { api_token?: string; use_saved?: boolean }) =>
    request<CloudflareInspectResponse>("/api/cloudflare/inspect", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  provisionCloudflareTunnel: (body: {
    api_token?: string
    use_saved?: boolean
    save_token?: boolean
    account_id: string
    tunnel_id?: string
    tunnel_name?: string
    routes: CloudflareTunnelRouteInput[]
  }) =>
    request<CloudflareProvisionResponse>("/api/cloudflare/tunnels/provision", {
      method: "POST",
      body: JSON.stringify(body),
    }),

  // Public Subscription Info
  getPublicSub: (path: string) =>
    request<PublicSubInfo>(`/api/public/sub?path=${encodeURIComponent(path)}`, undefined, {
      public: true,
    }),

  // Notifications
  listNotificationChannels: () => request<NotificationChannel[]>("/api/notifications/channels"),
  createNotificationChannel: (body: Record<string, unknown>) =>
    request<NotificationChannel>("/api/notifications/channels", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  updateNotificationChannel: (id: number, body: Record<string, unknown>) =>
    request<NotificationChannel>(`/api/notifications/channels/${id}`, {
      method: "PUT",
      body: JSON.stringify(body),
    }),
  deleteNotificationChannel: (id: number) =>
    request<{ status: string }>(`/api/notifications/channels/${id}`, { method: "DELETE" }),
  testNotificationChannel: (id: number) =>
    request<{ status: string }>(`/api/notifications/channels/${id}/test`, { method: "POST" }),
  testNotificationUrl: (url: string) =>
    request<{ status: string }>("/api/notifications/test-url", {
      method: "POST",
      body: JSON.stringify({ url }),
    }),
  getNotificationRules: () => request<NotificationRules>("/api/notifications/rules"),
  updateNotificationRules: (body: NotificationRules) =>
    request<NotificationRules>("/api/notifications/rules", {
      method: "PUT",
      body: JSON.stringify(body),
    }),
  listNotificationSchedules: () => request<NotificationSchedule[]>("/api/notifications/schedules"),
  createNotificationSchedule: (body: Record<string, unknown>) =>
    request<NotificationSchedule>("/api/notifications/schedules", {
      method: "POST",
      body: JSON.stringify(body),
    }),
  updateNotificationSchedule: (id: number, body: Record<string, unknown>) =>
    request<NotificationSchedule>(`/api/notifications/schedules/${id}`, {
      method: "PUT",
      body: JSON.stringify(body),
    }),
  deleteNotificationSchedule: (id: number) =>
    request<{ status: string }>(`/api/notifications/schedules/${id}`, { method: "DELETE" }),
  runNotificationSchedule: (id: number) =>
    request<ScheduleRunResult>(`/api/notifications/schedules/${id}/run`, { method: "POST" }),
  listNotificationLogs: () => request<NotificationLog[]>("/api/notifications/logs"),
  clearNotificationLogs: () =>
    request<{ status: string }>("/api/notifications/logs", { method: "DELETE" }),
}
