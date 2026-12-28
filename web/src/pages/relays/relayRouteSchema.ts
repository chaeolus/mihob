import type { TFunction } from "i18next"
import { z } from "zod"
import type {
  ChainStrategy,
  Inbound,
  RelayNetwork,
  RelayPool,
  RelayProvider,
  RelayRoute,
  RelayRouteInput,
  RelayRouteMode,
} from "@/lib/types"

export const UDP_LANDING_PROTOCOLS = new Set(["hysteria2", "tuic", "shadowquic"])

export type RouteFormValues = {
  name: string
  tags: string[]
  enabled: boolean
  mode: RelayRouteMode
  pool_id: string
  provider_id: string
  entry_node_id: string
  entry_host: string
  entry_listen: string
  entry_port: number
  share_host: string
  network: RelayNetwork
  target_type: "inbound" | "external"
  landing_node_id: string
  target_inbound_id: string
  target_addr: string
  exit_node_id: string
  exit_inbound_id: string
  chain_proxies: string[]
  chain_filter: string
  chain_strategy: ChainStrategy
  chain_test_url: string
  chain_interval: number
  chain_tolerance: number
  chain_expose_group: boolean
}

export const DEFAULT_ROUTE_FORM_VALUES: RouteFormValues = {
  name: "",
  tags: [],
  enabled: true,
  mode: "node",
  pool_id: "none",
  provider_id: "",
  entry_node_id: "",
  entry_host: "",
  entry_listen: "0.0.0.0",
  entry_port: 20001,
  share_host: "",
  network: "tcp,udp",
  target_type: "inbound",
  landing_node_id: "",
  target_inbound_id: "",
  target_addr: "",
  exit_node_id: "none",
  exit_inbound_id: "auto",
  chain_proxies: [],
  chain_filter: "",
  chain_strategy: "url-test",
  chain_test_url: "",
  chain_interval: 300,
  chain_tolerance: 50,
  chain_expose_group: false,
}

export function isLoopbackListen(listen?: string): boolean {
  const s = (listen ?? "")
    .trim()
    .replace(/^\[|\]$/g, "")
    .toLowerCase()
  return s === "127.0.0.1" || s === "::1" || s === "localhost"
}

export function computeUsedPorts(
  nodeIdStr: string,
  allInbounds: Inbound[],
  allRoutes: RelayRoute[],
  excludeRouteId?: number
): Set<number> {
  const nid = Number(nodeIdStr)
  const used = new Set<number>()
  if (!nid) return used
  for (const inb of allInbounds) {
    if (inb.node_id === nid) used.add(inb.port)
  }
  for (const rt of allRoutes) {
    if (rt.mode === "node" && rt.entry_node_id === nid && rt.id !== excludeRouteId) {
      used.add(rt.entry_port)
    }
  }
  return used
}

export function pickRandomFreePort(usedPorts: Set<number>): number {
  for (let i = 0; i < 64; i++) {
    const candidate = 10000 + Math.floor(Math.random() * 50000)
    if (!usedPorts.has(candidate)) return candidate
  }
  for (let p = 20000; p < 65000; p++) {
    if (!usedPorts.has(p)) return p
  }
  return 20001
}

export function countMatchedChainProxies(
  selectedProvider: RelayProvider | undefined,
  chainFilterVal: string,
  chainProxiesVal: string[],
  chainStrategyVal: ChainStrategy
): { matchedChainCount: number; chainFilterInvalid: boolean } {
  if (!selectedProvider) return { matchedChainCount: 0, chainFilterInvalid: false }
  const all = selectedProvider.proxies ?? []
  const pattern = chainFilterVal.trim()
  let re: RegExp | null = null
  if (pattern) {
    try {
      re = new RegExp(pattern, "i")
    } catch {
      return { matchedChainCount: 0, chainFilterInvalid: true }
    }
  }
  if (chainStrategyVal === "single") {
    if (chainProxiesVal.length > 0 && all.some((p) => p.name === chainProxiesVal[0])) {
      return { matchedChainCount: 1, chainFilterInvalid: false }
    }
    return { matchedChainCount: all.length > 0 ? 1 : 0, chainFilterInvalid: false }
  }
  if (chainProxiesVal.length === 0 && !re) {
    return { matchedChainCount: all.length, chainFilterInvalid: false }
  }
  const matched = new Set<string>()
  for (const sel of chainProxiesVal) {
    if (all.some((p) => p.name === sel)) matched.add(sel)
  }
  if (re) {
    for (const px of all) {
      if (re.test(px.name)) matched.add(px.name)
    }
  }
  return { matchedChainCount: matched.size, chainFilterInvalid: false }
}

export function createRelayRouteSchema(t: TFunction, pools: RelayPool[]) {
  return z
    .object({
      name: z.string().trim(),
      tags: z.array(z.string()),
      enabled: z.boolean(),
      mode: z.enum(["node", "external", "chain"]),
      pool_id: z.string(),
      provider_id: z.string(),
      entry_node_id: z.string(),
      entry_host: z.string().trim(),
      entry_listen: z.string().trim(),
      entry_port: z.coerce.number().int(),
      share_host: z.string().trim(),
      network: z.enum(["tcp,udp", "tcp", "udp"]),
      target_type: z.enum(["inbound", "external"]),
      landing_node_id: z.string(),
      target_inbound_id: z.string(),
      target_addr: z.string().trim(),
      exit_node_id: z.string(),
      exit_inbound_id: z.string(),
      chain_proxies: z.array(z.string()),
      chain_filter: z.string().trim(),
      chain_strategy: z.enum(["single", "url-test", "fallback", "select"]),
      chain_test_url: z.string().trim(),
      chain_interval: z.coerce.number().int().min(0),
      chain_tolerance: z.coerce.number().int().min(0),
      chain_expose_group: z.boolean(),
    })
    .superRefine((val, ctx) => {
      if (val.mode === "chain") {
        if (!val.provider_id) {
          ctx.addIssue({
            code: z.ZodIssueCode.custom,
            path: ["provider_id"],
            message: t("relays.validation.providerRequired"),
          })
        }
        if (!val.target_inbound_id) {
          ctx.addIssue({
            code: z.ZodIssueCode.custom,
            path: ["target_inbound_id"],
            message: t("relays.validation.targetInboundRequired"),
          })
        }
        if (val.chain_filter) {
          try {
            new RegExp(val.chain_filter, "i")
          } catch {
            ctx.addIssue({
              code: z.ZodIssueCode.custom,
              path: ["chain_filter"],
              message: t("relays.validation.chainFilterInvalid"),
            })
          }
        }
        return
      }

      if (val.entry_port < 1 || val.entry_port > 65535) {
        ctx.addIssue({
          code: z.ZodIssueCode.custom,
          path: ["entry_port"],
          message: t("relays.validation.portRange"),
        })
      }

      if (val.mode === "external") {
        const selectedPool =
          val.pool_id && val.pool_id !== "none"
            ? pools.find((p) => String(p.id) === val.pool_id)
            : undefined
        if (!val.entry_host && !selectedPool?.default_host?.trim()) {
          ctx.addIssue({
            code: z.ZodIssueCode.custom,
            path: ["entry_host"],
            message: t("relays.validation.entryHostRequired"),
          })
        }
        if (!val.target_inbound_id) {
          ctx.addIssue({
            code: z.ZodIssueCode.custom,
            path: ["target_inbound_id"],
            message: t("relays.validation.targetInboundRequired"),
          })
        }
        return
      }
      if (!val.entry_node_id) {
        ctx.addIssue({
          code: z.ZodIssueCode.custom,
          path: ["entry_node_id"],
          message: t("relays.validation.entryNodeRequired"),
        })
      }
      if (val.target_type === "inbound") {
        if (!val.target_inbound_id) {
          ctx.addIssue({
            code: z.ZodIssueCode.custom,
            path: ["target_inbound_id"],
            message: t("relays.validation.targetInboundRequired"),
          })
        }
      } else if (!val.target_addr) {
        ctx.addIssue({
          code: z.ZodIssueCode.custom,
          path: ["target_addr"],
          message: t("relays.validation.targetAddrRequired"),
        })
      }
    })
}

export function buildRelayRoutePayload(values: RouteFormValues): RelayRouteInput {
  const ext = values.mode === "external"
  const chain = values.mode === "chain"
  return {
    name: values.name.trim(),
    tags: values.tags,
    enabled: values.enabled,
    mode: values.mode,
    pool_id:
      (ext || chain) && values.pool_id && values.pool_id !== "none" ? Number(values.pool_id) : null,
    provider_id: chain && values.provider_id ? Number(values.provider_id) : null,
    entry_node_id: !ext && !chain && values.entry_node_id ? Number(values.entry_node_id) : null,
    entry_host: ext ? values.entry_host.trim() : "",
    entry_listen: chain ? "0.0.0.0" : values.entry_listen.trim() || "0.0.0.0",
    entry_port: chain ? 0 : Number(values.entry_port),
    share_host: chain ? "" : values.share_host.trim(),
    network: values.network,
    target_inbound_id:
      (ext || chain || values.target_type === "inbound") && values.target_inbound_id
        ? Number(values.target_inbound_id)
        : null,
    target_addr:
      !ext && !chain && values.target_type === "external" ? values.target_addr.trim() : "",
    exit_node_id:
      !ext && !chain && values.exit_node_id && values.exit_node_id !== "none"
        ? Number(values.exit_node_id)
        : null,
    exit_inbound_id:
      !ext &&
      !chain &&
      values.exit_node_id &&
      values.exit_node_id !== "none" &&
      values.exit_inbound_id &&
      values.exit_inbound_id !== "auto"
        ? Number(values.exit_inbound_id)
        : null,
    chain_proxies: chain ? values.chain_proxies : [],
    chain_filter: chain ? values.chain_filter.trim() : "",
    chain_strategy: chain ? values.chain_strategy : "",
    chain_test_url: chain ? values.chain_test_url.trim() : "",
    chain_interval: chain ? Number(values.chain_interval || 0) : 0,
    chain_tolerance: chain ? Number(values.chain_tolerance || 0) : 0,
    chain_expose_group: chain ? values.chain_expose_group : false,
  }
}
