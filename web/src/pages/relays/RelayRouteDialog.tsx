import { zodResolver } from "@hookform/resolvers/zod"
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import {
  AlertTriangle,
  ArrowRight,
  ChevronDown,
  ChevronRight,
  CopyPlus,
  Dices,
  GitBranch,
  Globe,
  Info,
  Loader2,
  Search,
  Server,
  Waypoints,
} from "lucide-react"
import { useEffect, useMemo, useRef, useState } from "react"
import { useForm } from "react-hook-form"
import { useTranslation } from "react-i18next"
import { toast } from "sonner"
import { z } from "zod"
import { TagInput } from "@/components/common/TagInput"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import {
  Form,
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from "@/components/ui/form"
import { Input } from "@/components/ui/input"
import { NumberInput } from "@/components/ui/number-field"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { Switch } from "@/components/ui/switch"
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip"
import { api, queryKeys } from "@/lib/api"
import {
  type ChainStrategy,
  type Inbound,
  PROTOCOL_LABELS,
  type RelayNetwork,
  type RelayRoute,
  type RelayRouteInput,
  type RelayRouteMode,
} from "@/lib/types"

function isLoopbackListen(listen?: string): boolean {
  const s = (listen ?? "")
    .trim()
    .replace(/^\[|\]$/g, "")
    .toLowerCase()
  return s === "127.0.0.1" || s === "::1" || s === "localhost"
}

function computeUsedPorts(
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

function pickRandomFreePort(usedPorts: Set<number>): number {
  for (let i = 0; i < 64; i++) {
    const candidate = 10000 + Math.floor(Math.random() * 50000)
    if (!usedPorts.has(candidate)) return candidate
  }
  for (let p = 20000; p < 65000; p++) {
    if (!usedPorts.has(p)) return p
  }
  return 20001
}

const UDP_LANDING_PROTOCOLS = new Set(["hysteria2", "tuic", "shadowquic"])

type RouteFormValues = {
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

export function RelayRouteDialog({
  open,
  onOpenChange,
  route,
  presetTarget,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  route: RelayRoute | null
  presetTarget?: { nodeId: number; inboundId: number } | null
}) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const isEdit = Boolean(route)
  const [advancedOpen, setAdvancedOpen] = useState(false)
  const [proxySearch, setProxySearch] = useState("")
  const initKeyRef = useRef<string | null>(null)

  const nodesQuery = useQuery({
    queryKey: queryKeys.nodes,
    queryFn: api.listNodes,
    enabled: open,
  })
  const inboundsQuery = useQuery({
    queryKey: queryKeys.allInbounds,
    queryFn: api.listAllInbounds,
    enabled: open,
  })
  const poolsQuery = useQuery({
    queryKey: queryKeys.relayPools,
    queryFn: api.listRelayPools,
    enabled: open,
  })
  const providersQuery = useQuery({
    queryKey: queryKeys.relayProviders,
    queryFn: api.listRelayProviders,
    enabled: open,
  })
  const routesQuery = useQuery({
    queryKey: queryKeys.relayRoutes,
    queryFn: api.listRelayRoutes,
    enabled: open,
  })

  const nodes = nodesQuery.data ?? []
  const allInbounds = inboundsQuery.data ?? []
  const pools = poolsQuery.data ?? []
  const providers = providersQuery.data ?? []
  const allRoutes = routesQuery.data ?? []

  const schema = useMemo(
    () =>
      z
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
        }),
    [t, pools]
  )

  const form = useForm<RouteFormValues>({
    resolver: zodResolver(schema),
    defaultValues: {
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
    },
  })

  useEffect(() => {
    if (!open) {
      initKeyRef.current = null
      return
    }
    if (nodesQuery.isLoading || inboundsQuery.isLoading) return

    const nextKey = route
      ? `edit-${route.id}`
      : presetTarget
        ? `preset-${presetTarget.nodeId}-${presetTarget.inboundId}`
        : "new"
    if (initKeyRef.current === nextKey) return
    initKeyRef.current = nextKey
    setProxySearch("")

    if (route) {
      const targetInb = route.target_inbound_id
        ? allInbounds.find((i) => i.id === route.target_inbound_id)
        : undefined
      const isChainRoute = route.mode === "chain"
      const hasAdv = isChainRoute
        ? Boolean(route.chain_test_url) ||
          route.chain_interval > 0 ||
          route.chain_tolerance > 0 ||
          route.chain_expose_group ||
          Boolean(route.pool_id)
        : Boolean(route.exit_node_id) ||
          Boolean(route.share_host) ||
          (route.entry_listen && route.entry_listen !== "0.0.0.0") ||
          route.network !== "tcp,udp"
      setAdvancedOpen(Boolean(hasAdv))

      form.reset({
        name: route.name || "",
        tags: route.tags ?? [],
        enabled: route.enabled,
        mode: route.mode || "node",
        pool_id: route.pool_id ? String(route.pool_id) : "none",
        provider_id: route.provider_id ? String(route.provider_id) : "",
        entry_node_id: route.entry_node_id ? String(route.entry_node_id) : "",
        entry_host: route.entry_host || "",
        entry_listen: route.entry_listen || "0.0.0.0",
        entry_port: route.entry_port || 20001,
        share_host: route.share_host || "",
        network: route.network || "tcp,udp",
        target_type: route.target_inbound_id ? "inbound" : "external",
        landing_node_id: targetInb ? String(targetInb.node_id) : "",
        target_inbound_id: route.target_inbound_id ? String(route.target_inbound_id) : "",
        target_addr: route.target_addr || "",
        exit_node_id: route.exit_node_id ? String(route.exit_node_id) : "none",
        exit_inbound_id: route.exit_inbound_id ? String(route.exit_inbound_id) : "auto",
        chain_proxies: route.chain_proxies ?? [],
        chain_filter: route.chain_filter || "",
        chain_strategy: (route.chain_strategy as ChainStrategy) || "url-test",
        chain_test_url: route.chain_test_url || "",
        chain_interval: route.chain_interval || 300,
        chain_tolerance: route.chain_tolerance || 50,
        chain_expose_group: Boolean(route.chain_expose_group),
      })
      return
    }

    if (presetTarget) {
      const presetInb = allInbounds.find((i) => i.id === presetTarget.inboundId)
      const defaultEntry = nodes.find((n) => n.id !== presetTarget.nodeId)
      const entryIdStr = defaultEntry ? String(defaultEntry.id) : ""
      const isLoopback = isLoopbackListen(presetInb?.listen)
      setAdvancedOpen(isLoopback)
      form.reset({
        name: "",
        tags: [],
        enabled: true,
        mode: "node",
        pool_id: "none",
        provider_id: providers[0] ? String(providers[0].id) : "",
        entry_node_id: entryIdStr,
        entry_host: "",
        entry_listen: "0.0.0.0",
        entry_port: pickRandomFreePort(computeUsedPorts(entryIdStr, allInbounds, allRoutes)),
        share_host: "",
        network: "tcp,udp",
        target_type: "inbound",
        landing_node_id: String(presetTarget.nodeId),
        target_inbound_id: String(presetTarget.inboundId),
        target_addr: "",
        exit_node_id: isLoopback ? String(presetTarget.nodeId) : "none",
        exit_inbound_id: "auto",
        chain_proxies: [],
        chain_filter: "",
        chain_strategy: "url-test",
        chain_test_url: "",
        chain_interval: 300,
        chain_tolerance: 50,
        chain_expose_group: false,
      })
      return
    }

    const defaultEntry = nodes[0]
    const defaultLanding = nodes.find((n) => n.id !== defaultEntry?.id) ?? nodes[0]
    const defaultInbound = defaultLanding
      ? (allInbounds.find((i) => i.node_id === defaultLanding.id && i.enabled) ??
        allInbounds.find((i) => i.node_id === defaultLanding.id))
      : undefined
    const entryIdStr = defaultEntry ? String(defaultEntry.id) : ""
    setAdvancedOpen(false)
    form.reset({
      name: "",
      tags: [],
      enabled: true,
      mode: "node",
      pool_id: pools[0] ? String(pools[0].id) : "none",
      provider_id: providers[0] ? String(providers[0].id) : "",
      entry_node_id: entryIdStr,
      entry_host: "",
      entry_listen: "0.0.0.0",
      entry_port: pickRandomFreePort(computeUsedPorts(entryIdStr, allInbounds, allRoutes)),
      share_host: "",
      network: "tcp,udp",
      target_type: "inbound",
      landing_node_id: defaultLanding ? String(defaultLanding.id) : "",
      target_inbound_id: defaultInbound ? String(defaultInbound.id) : "",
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
    })
  }, [
    open,
    route,
    presetTarget,
    nodesQuery.isLoading,
    inboundsQuery.isLoading,
    nodes,
    allInbounds,
    allRoutes,
    pools,
    providers,
    form,
  ])

  const modeVal = form.watch("mode")
  const isExternal = modeVal === "external"
  const isChain = modeVal === "chain"
  const poolIdVal = form.watch("pool_id")
  const providerIdVal = form.watch("provider_id")
  const entryNodeId = form.watch("entry_node_id")
  const entryHostVal = form.watch("entry_host")
  const entryPortVal = form.watch("entry_port")
  const shareHostVal = form.watch("share_host")
  const targetType = form.watch("target_type")
  const landingNodeId = form.watch("landing_node_id")
  const targetInboundId = form.watch("target_inbound_id")
  const targetAddrVal = form.watch("target_addr")
  const exitNodeId = form.watch("exit_node_id")
  const chainProxiesVal = form.watch("chain_proxies")
  const chainFilterVal = form.watch("chain_filter")
  const chainStrategyVal = form.watch("chain_strategy")

  const selectedPool = useMemo(
    () =>
      poolIdVal && poolIdVal !== "none" ? pools.find((p) => String(p.id) === poolIdVal) : undefined,
    [pools, poolIdVal]
  )
  const selectedProvider = useMemo(
    () => (providerIdVal ? providers.find((p) => String(p.id) === providerIdVal) : undefined),
    [providers, providerIdVal]
  )
  const providerProxies = selectedProvider?.proxies ?? []

  const { matchedChainCount, chainFilterInvalid } = useMemo(() => {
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
  }, [selectedProvider, chainFilterVal, chainProxiesVal, chainStrategyVal])

  const filteredProviderProxies = useMemo(() => {
    const q = proxySearch.trim().toLowerCase()
    if (!q) return providerProxies
    return providerProxies.filter(
      (px) =>
        px.name.toLowerCase().includes(q) ||
        px.type.toLowerCase().includes(q) ||
        (px.server ?? "").toLowerCase().includes(q)
    )
  }, [providerProxies, proxySearch])

  const entryNode = useMemo(
    () => nodes.find((n) => String(n.id) === entryNodeId),
    [nodes, entryNodeId]
  )
  const landingNode = useMemo(
    () => nodes.find((n) => String(n.id) === landingNodeId),
    [nodes, landingNodeId]
  )
  const landingInbounds = useMemo(
    () => allInbounds.filter((i) => String(i.node_id) === landingNodeId),
    [allInbounds, landingNodeId]
  )
  const targetInbound = useMemo(
    () => allInbounds.find((i) => String(i.id) === targetInboundId),
    [allInbounds, targetInboundId]
  )
  const exitInbounds = useMemo(() => {
    if (!exitNodeId || exitNodeId === "none") return []
    return allInbounds.filter(
      (i) => String(i.node_id) === exitNodeId && i.enabled && String(i.id) !== targetInboundId
    )
  }, [allInbounds, exitNodeId, targetInboundId])

  const needsLoopbackTunnel =
    !isExternal &&
    !isChain &&
    targetType === "inbound" &&
    Boolean(targetInbound) &&
    isLoopbackListen(targetInbound?.listen) &&
    exitNodeId !== landingNodeId

  const externalLoopbackBlocked =
    (isExternal || isChain) && Boolean(targetInbound) && isLoopbackListen(targetInbound?.listen)

  const chainUdpHint =
    isChain &&
    Boolean(targetInbound) &&
    (UDP_LANDING_PROTOCOLS.has(targetInbound?.protocol ?? "") ||
      (targetInbound?.protocol === "naive" &&
        targetInbound?.settings?.security !== "none" &&
        (targetInbound?.settings?.naive_network === "udp" ||
          (targetInbound?.settings?.naive_network !== "tcp" &&
            targetInbound?.settings?.naive_protocol === "quic"))))

  const multiPoolConflict = useMemo(() => {
    if ((!isExternal && !isChain) || !targetInbound || !selectedPool) return false
    for (const rt of allRoutes) {
      if (
        rt.id !== route?.id &&
        (rt.mode === "external" || rt.mode === "chain") &&
        rt.enabled &&
        rt.target_inbound_id === targetInbound.id &&
        rt.pool_id &&
        rt.pool_id !== selectedPool.id
      ) {
        return true
      }
    }
    return false
  }, [isExternal, isChain, targetInbound, selectedPool, allRoutes, route?.id])

  const previewClientHost = isChain
    ? ""
    : isExternal
      ? shareHostVal.trim() || entryHostVal.trim() || selectedPool?.default_host?.trim() || ""
      : shareHostVal.trim() || entryNode?.host || ""

  const cloneDedicatedInboundMutation = useMutation({
    mutationFn: async () => {
      if (!targetInbound || !landingNode) throw new Error("missing target inbound")
      const usedPorts = new Set(
        allInbounds.filter((i) => i.node_id === landingNode.id).map((i) => i.port)
      )
      const freePort = pickRandomFreePort(usedPorts)
      const baseTag = (targetInbound.tag || targetInbound.name || "Relay").replace(/\s+/g, "-")
      return api.createInbound(landingNode.id, {
        name: `${targetInbound.name}-relay-${freePort}`,
        tag: `${baseTag}-Relay`,
        tags: targetInbound.tags ?? [],
        protocol: targetInbound.protocol,
        listen: "::",
        port: freePort,
        cert_id: targetInbound.cert_id,
        enabled: true,
        settings: {
          ...targetInbound.settings,
          relay_only: true,
        },
      })
    },
    onSuccess: (created) => {
      qc.invalidateQueries({ queryKey: queryKeys.allInbounds })
      qc.invalidateQueries({ queryKey: queryKeys.inbounds(created.node_id) })
      form.setValue("target_inbound_id", String(created.id), { shouldValidate: true })
      toast.success(t("relays.routeForm.cloneSuccess", { name: created.name, port: created.port }))
    },
    onError: (err: Error) => toast.error(err.message),
  })

  const autoPreviewName = useMemo(() => {
    const entryLabel = isChain
      ? selectedProvider?.name || t("relays.routeForm.previewChain")
      : isExternal
        ? selectedPool?.name ||
          entryHostVal.trim() ||
          selectedPool?.default_host ||
          t("relays.routeForm.previewExternal")
        : entryNode?.name || t("relays.routeForm.previewEntry")
    if (isChain || isExternal || targetType === "inbound") {
      if (landingNode && targetInbound) {
        const suffix = targetInbound.tag || PROTOCOL_LABELS[targetInbound.protocol]
        return `${entryLabel} → ${landingNode.name} · ${suffix}`
      }
      return ""
    }
    if (targetAddrVal.trim()) {
      return `${entryLabel} → ${targetAddrVal.trim()}`
    }
    return ""
  }, [
    isChain,
    isExternal,
    selectedProvider,
    selectedPool,
    entryHostVal,
    entryNode,
    landingNode,
    targetInbound,
    targetType,
    targetAddrVal,
    t,
  ])

  const mutation = useMutation({
    mutationFn: (values: RouteFormValues) => {
      const ext = values.mode === "external"
      const chain = values.mode === "chain"
      const payload: RelayRouteInput = {
        name: values.name.trim(),
        tags: values.tags,
        enabled: values.enabled,
        mode: values.mode,
        pool_id:
          (ext || chain) && values.pool_id && values.pool_id !== "none"
            ? Number(values.pool_id)
            : null,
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
      return isEdit && route
        ? api.updateRelayRoute(route.id, payload)
        : api.createRelayRoute(payload)
    },
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: queryKeys.relayRoutes })
      qc.invalidateQueries({ queryKey: queryKeys.relayPools })
      qc.invalidateQueries({ queryKey: queryKeys.nodes })
      toast.success(isEdit ? t("relays.routes.toastUpdated") : t("relays.routes.toastCreated"))
      onOpenChange(false)
    },
    onError: (err: Error) => toast.error(err.message),
  })

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="flex h-[min(640px,88vh)] flex-col gap-0 overflow-hidden p-0 sm:max-w-xl">
        <DialogHeader className="shrink-0 border-b border-border px-6 pt-5 pb-4">
          <DialogTitle className="flex items-center gap-2">
            <Waypoints className="size-4 text-muted-foreground" />
            {isEdit ? t("relays.routeForm.editTitle") : t("relays.routeForm.createTitle")}
          </DialogTitle>
        </DialogHeader>

        <Form {...form}>
          <form
            id="relay-route-form"
            noValidate
            onSubmit={form.handleSubmit((v) => mutation.mutate(v))}
            className="flex min-h-0 flex-1 flex-col"
          >
            {/* Fixed Route Mode Bar */}
            <div className="shrink-0 border-b border-border bg-muted/20 px-6 py-3">
              <FormField
                control={form.control}
                name="mode"
                render={({ field }) => (
                  <FormItem>
                    <Tabs
                      value={field.value}
                      onValueChange={(v) => {
                        const next = (v as RelayRouteMode) || "node"
                        field.onChange(next)
                        if (next === "external" || next === "chain") {
                          form.setValue("target_type", "inbound")
                          form.setValue("exit_node_id", "none")
                          if (!form.getValues("landing_node_id") && nodes[0]) {
                            const nid = String(nodes[0].id)
                            form.setValue("landing_node_id", nid)
                            const firstInb = allInbounds.find((i) => String(i.node_id) === nid)
                            if (firstInb) form.setValue("target_inbound_id", String(firstInb.id))
                          }
                          if (next === "chain" && !form.getValues("provider_id") && providers[0]) {
                            form.setValue("provider_id", String(providers[0].id))
                          }
                        }
                      }}
                    >
                      <TabsList className="grid w-full grid-cols-3">
                        <TabsTrigger value="node" className="gap-1.5 text-xs">
                          <Server className="size-3.5" />
                          {t("relays.modeNode")}
                        </TabsTrigger>
                        <TabsTrigger value="external" className="gap-1.5 text-xs">
                          <Globe className="size-3.5" />
                          {t("relays.modeExternal")}
                        </TabsTrigger>
                        <TabsTrigger value="chain" className="gap-1.5 text-xs">
                          <GitBranch className="size-3.5" />
                          {t("relays.modeChain")}
                        </TabsTrigger>
                      </TabsList>
                    </Tabs>
                  </FormItem>
                )}
              />
            </div>

            <div className="min-h-0 flex-1 space-y-4 overflow-y-auto px-6 py-4">
              {/* Compact Route Preview */}
              <div className="rounded-lg border border-border bg-muted/40 px-3.5 py-2.5 text-xs">
                <div className="flex flex-wrap items-center gap-1.5 font-medium text-foreground">
                  <span className="truncate">
                    {isChain
                      ? `${selectedProvider?.name || t("relays.routeForm.previewChain")} (${matchedChainCount})`
                      : isExternal
                        ? `${entryHostVal.trim() || selectedPool?.default_host || t("relays.routeForm.previewExternal")}:${entryPortVal || "?"}`
                        : `${entryNode?.name || t("relays.routeForm.previewEntry")}:${entryPortVal || "?"}`}
                  </span>
                  <ArrowRight className="size-3.5 shrink-0 text-muted-foreground" />
                  <span className="truncate text-muted-foreground">
                    {isChain || isExternal || targetType === "inbound"
                      ? landingNode && targetInbound
                        ? `${landingNode.name} · ${targetInbound.name}`
                        : t("relays.routeForm.previewTarget")
                      : targetAddrVal.trim() || t("relays.routeForm.previewTarget")}
                  </span>
                </div>
                {isChain && (
                  <div className="mt-1 flex flex-wrap items-center gap-1.5 text-[11px] text-muted-foreground">
                    <span>{t(`relays.chainStrategies.${chainStrategyVal}`)}</span>
                    <span>·</span>
                    <span className="tabular-nums">
                      {t("relays.routeForm.matchedNodes", { count: matchedChainCount })}
                    </span>
                  </div>
                )}
                {previewClientHost && (
                  <div className="mt-1 font-mono text-[11px] text-muted-foreground">
                    {previewClientHost}:{entryPortVal}
                  </div>
                )}
              </div>

              {isChain ? (
                <>
                  <div className="grid items-start gap-3 sm:grid-cols-2">
                    <FormField
                      control={form.control}
                      name="provider_id"
                      render={({ field }) => (
                        <FormItem>
                          <FormLabel>{t("relays.routeForm.provider")}</FormLabel>
                          <Select
                            value={field.value}
                            onValueChange={(nextId) => {
                              field.onChange(nextId)
                              form.setValue("chain_proxies", [])
                              setProxySearch("")
                            }}
                          >
                            <FormControl>
                              <SelectTrigger className="w-full">
                                <SelectValue placeholder={t("relays.routeForm.selectProvider")} />
                              </SelectTrigger>
                            </FormControl>
                            <SelectContent>
                              {providers.map((p) => (
                                <SelectItem key={p.id} value={String(p.id)}>
                                  {p.name} ({p.proxy_count})
                                </SelectItem>
                              ))}
                            </SelectContent>
                          </Select>
                          <FormMessage />
                        </FormItem>
                      )}
                    />

                    <FormField
                      control={form.control}
                      name="chain_strategy"
                      render={({ field }) => (
                        <FormItem>
                          <FormLabel>{t("relays.routeForm.chainStrategy")}</FormLabel>
                          <Select
                            value={field.value}
                            onValueChange={(next) => {
                              const s = next as ChainStrategy
                              field.onChange(s)
                              if (s === "single") {
                                const current = form.getValues("chain_proxies")
                                if (current.length > 1) {
                                  form.setValue("chain_proxies", current.slice(0, 1))
                                }
                                form.setValue("chain_filter", "")
                                form.setValue("chain_expose_group", false)
                              } else if (s === "select") {
                                form.setValue("chain_expose_group", true)
                              } else if (s === "url-test" || s === "fallback") {
                                form.setValue("chain_expose_group", false)
                              }
                            }}
                          >
                            <FormControl>
                              <SelectTrigger className="w-full">
                                <SelectValue />
                              </SelectTrigger>
                            </FormControl>
                            <SelectContent>
                              <SelectItem value="url-test">
                                {t("relays.chainStrategies.url-test")}
                              </SelectItem>
                              <SelectItem value="fallback">
                                {t("relays.chainStrategies.fallback")}
                              </SelectItem>
                              <SelectItem value="select">
                                {t("relays.chainStrategies.select")}
                              </SelectItem>
                              <SelectItem value="single">
                                {t("relays.chainStrategies.single")}
                              </SelectItem>
                            </SelectContent>
                          </Select>
                          <FormMessage />
                        </FormItem>
                      )}
                    />
                  </div>

                  {/* Upstream Proxy Selection */}
                  <div className="space-y-3 rounded-lg border border-border p-3.5">
                    <div className="flex items-center justify-between gap-2">
                      <span className="text-xs font-medium text-foreground">
                        {t("relays.routeForm.upstreamProxies")}
                      </span>
                      <div className="flex items-center gap-2">
                        <Badge
                          variant={chainFilterInvalid ? "destructive" : "secondary"}
                          className="text-[11px] font-normal tabular-nums"
                        >
                          {chainFilterInvalid
                            ? t("relays.validation.chainFilterInvalid")
                            : t("relays.routeForm.matchedNodes", { count: matchedChainCount })}
                        </Badge>
                        {chainProxiesVal.length > 0 && (
                          <button
                            type="button"
                            onClick={() => form.setValue("chain_proxies", [])}
                            className="text-[11px] text-muted-foreground hover:text-foreground"
                          >
                            {t("relays.routeForm.clearSelection")}
                          </button>
                        )}
                      </div>
                    </div>

                    {chainStrategyVal !== "single" && (
                      <FormField
                        control={form.control}
                        name="chain_filter"
                        render={({ field }) => (
                          <FormItem>
                            <FormLabel className="text-xs">
                              {t("relays.routeForm.chainFilter")}
                            </FormLabel>
                            <FormControl>
                              <Input
                                placeholder={t("relays.routeForm.chainFilterPlaceholder")}
                                className="font-mono text-xs"
                                {...field}
                              />
                            </FormControl>
                            <FormDescription>
                              {t("relays.routeForm.chainFilterDesc")}
                            </FormDescription>
                            <FormMessage />
                          </FormItem>
                        )}
                      />
                    )}

                    {providerProxies.length === 0 ? (
                      <div className="rounded-md border border-dashed border-border px-3 py-4 text-center text-xs text-muted-foreground">
                        {selectedProvider
                          ? t("relays.routeForm.noProviderNodes")
                          : t("relays.routeForm.selectProviderFirst")}
                      </div>
                    ) : (
                      <div className="space-y-2">
                        <div className="relative">
                          <Search className="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-muted-foreground" />
                          <Input
                            value={proxySearch}
                            onChange={(e) => setProxySearch(e.target.value)}
                            placeholder={t("relays.routeForm.searchProxiesPlaceholder")}
                            className="h-8 pl-8 text-xs"
                          />
                        </div>

                        <div className="max-h-40 space-y-1 overflow-y-auto rounded-md border border-border p-1.5">
                          {filteredProviderProxies.length === 0 ? (
                            <div className="py-3 text-center text-xs text-muted-foreground">
                              {t("relays.emptySearchTitle")}
                            </div>
                          ) : chainStrategyVal === "single" ? (
                            filteredProviderProxies.map((px) => {
                              const selected = chainProxiesVal[0] === px.name
                              return (
                                <button
                                  key={px.name}
                                  type="button"
                                  onClick={() => form.setValue("chain_proxies", [px.name])}
                                  className={`flex w-full items-center justify-between gap-2 rounded-md px-2.5 py-1.5 text-left text-xs transition-colors ${
                                    selected
                                      ? "bg-primary/10 font-medium text-foreground"
                                      : "text-foreground hover:bg-muted/50"
                                  }`}
                                >
                                  <span className="min-w-0 truncate">{px.name}</span>
                                  <Badge
                                    variant={selected ? "default" : "outline"}
                                    className="shrink-0 font-mono text-[10px] uppercase"
                                  >
                                    {px.type}
                                  </Badge>
                                </button>
                              )
                            })
                          ) : (
                            filteredProviderProxies.map((px) => {
                              const checked = chainProxiesVal.includes(px.name)
                              return (
                                <label
                                  key={px.name}
                                  className="flex cursor-pointer items-center justify-between gap-2 rounded-md px-2 py-1.5 text-xs hover:bg-muted/50"
                                >
                                  <span className="flex min-w-0 items-center gap-2">
                                    <Checkbox
                                      checked={checked}
                                      onCheckedChange={(next) => {
                                        if (next) {
                                          form.setValue("chain_proxies", [
                                            ...chainProxiesVal,
                                            px.name,
                                          ])
                                        } else {
                                          form.setValue(
                                            "chain_proxies",
                                            chainProxiesVal.filter((n) => n !== px.name)
                                          )
                                        }
                                      }}
                                    />
                                    <span className="truncate text-foreground">{px.name}</span>
                                  </span>
                                  <Badge
                                    variant="outline"
                                    className="shrink-0 font-mono text-[10px] uppercase"
                                  >
                                    {px.type}
                                  </Badge>
                                </label>
                              )
                            })
                          )}
                        </div>
                      </div>
                    )}
                  </div>
                </>
              ) : isExternal ? (
                <>
                  <FormField
                    control={form.control}
                    name="pool_id"
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel>{t("relays.routeForm.pool")}</FormLabel>
                        <Select value={field.value} onValueChange={field.onChange}>
                          <FormControl>
                            <SelectTrigger className="w-full">
                              <SelectValue />
                            </SelectTrigger>
                          </FormControl>
                          <SelectContent>
                            <SelectItem value="none">{t("relays.routeForm.poolNone")}</SelectItem>
                            {pools.map((p) => (
                              <SelectItem key={p.id} value={String(p.id)}>
                                {p.name}
                                {p.default_host ? ` (${p.default_host})` : ""}
                              </SelectItem>
                            ))}
                          </SelectContent>
                        </Select>
                        <FormDescription>{t("relays.routeForm.poolDesc")}</FormDescription>
                        <FormMessage />
                      </FormItem>
                    )}
                  />

                  <div className="grid items-start gap-3 sm:grid-cols-3">
                    <FormField
                      control={form.control}
                      name="entry_host"
                      render={({ field }) => (
                        <FormItem className="sm:col-span-2">
                          <FormLabel>{t("relays.routeForm.entryHost")}</FormLabel>
                          <FormControl>
                            <Input
                              placeholder={
                                selectedPool?.default_host ||
                                t("relays.routeForm.entryHostPlaceholder")
                              }
                              className="font-mono text-xs"
                              {...field}
                            />
                          </FormControl>
                          <FormMessage />
                        </FormItem>
                      )}
                    />
                    <FormField
                      control={form.control}
                      name="entry_port"
                      render={({ field }) => (
                        <FormItem>
                          <FormLabel>{t("relays.routeForm.entryPort")}</FormLabel>
                          <FormControl>
                            <Input
                              type="number"
                              min={1}
                              max={65535}
                              className="font-mono tabular-nums"
                              {...field}
                            />
                          </FormControl>
                          <FormMessage />
                        </FormItem>
                      )}
                    />
                  </div>
                </>
              ) : (
                <div className="grid items-start gap-3 sm:grid-cols-3">
                  <FormField
                    control={form.control}
                    name="entry_node_id"
                    render={({ field }) => (
                      <FormItem className="sm:col-span-2">
                        <FormLabel>{t("relays.routeForm.entryNode")}</FormLabel>
                        <Select
                          value={field.value}
                          onValueChange={(nextId) => {
                            field.onChange(nextId)
                            if (nextId && !isEdit) {
                              const nextPort = pickRandomFreePort(
                                computeUsedPorts(nextId, allInbounds, allRoutes, route?.id)
                              )
                              form.setValue("entry_port", nextPort)
                            }
                          }}
                        >
                          <FormControl>
                            <SelectTrigger className="w-full">
                              <SelectValue placeholder={t("relays.routeForm.selectNode")} />
                            </SelectTrigger>
                          </FormControl>
                          <SelectContent>
                            {nodes.map((n) => (
                              <SelectItem key={n.id} value={String(n.id)}>
                                {n.name}
                              </SelectItem>
                            ))}
                          </SelectContent>
                        </Select>
                        <FormMessage />
                      </FormItem>
                    )}
                  />

                  <FormField
                    control={form.control}
                    name="entry_port"
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel>{t("relays.routeForm.entryPort")}</FormLabel>
                        <div className="flex gap-1.5">
                          <FormControl>
                            <Input
                              type="number"
                              min={1}
                              max={65535}
                              className="font-mono tabular-nums"
                              {...field}
                            />
                          </FormControl>
                          <Tooltip>
                            <TooltipTrigger
                              render={
                                <Button
                                  type="button"
                                  variant="outline"
                                  size="icon"
                                  className="shrink-0"
                                  aria-label={t("relays.routeForm.randomPortAria")}
                                  onClick={() => {
                                    const free = pickRandomFreePort(
                                      computeUsedPorts(
                                        entryNodeId,
                                        allInbounds,
                                        allRoutes,
                                        route?.id
                                      )
                                    )
                                    form.setValue("entry_port", free, { shouldValidate: true })
                                  }}
                                >
                                  <Dices className="size-4" />
                                </Button>
                              }
                            />
                            <TooltipContent>
                              {t("relays.routeForm.randomPortTooltip")}
                            </TooltipContent>
                          </Tooltip>
                        </div>
                        <FormMessage />
                      </FormItem>
                    )}
                  />
                </div>
              )}

              {/* Forward Target */}
              <div className="space-y-3 rounded-lg border border-border p-3.5">
                <div className="flex items-center justify-between gap-2">
                  <span className="text-xs font-medium text-foreground">
                    {t("relays.routeForm.targetSection")}
                  </span>
                  {!isExternal && !isChain && (
                    <Tabs
                      value={targetType}
                      onValueChange={(v) =>
                        form.setValue("target_type", v as "inbound" | "external")
                      }
                    >
                      <TabsList className="h-7 p-0.5">
                        <TabsTrigger value="inbound" className="h-6 px-2.5 text-xs">
                          {t("relays.routeForm.targetInboundTab")}
                        </TabsTrigger>
                        <TabsTrigger value="external" className="h-6 px-2.5 text-xs">
                          {t("relays.routeForm.targetExternalTab")}
                        </TabsTrigger>
                      </TabsList>
                    </Tabs>
                  )}
                </div>

                {isExternal || isChain || targetType === "inbound" ? (
                  <div className="grid items-start gap-3 sm:grid-cols-2">
                    <FormField
                      control={form.control}
                      name="landing_node_id"
                      render={({ field }) => (
                        <FormItem>
                          <FormLabel>{t("relays.routeForm.landingNode")}</FormLabel>
                          <Select
                            value={field.value}
                            onValueChange={(nid) => {
                              field.onChange(nid)
                              const firstInb = allInbounds.find((i) => String(i.node_id) === nid)
                              form.setValue(
                                "target_inbound_id",
                                firstInb ? String(firstInb.id) : ""
                              )
                            }}
                          >
                            <FormControl>
                              <SelectTrigger className="w-full">
                                <SelectValue placeholder={t("relays.routeForm.selectNode")} />
                              </SelectTrigger>
                            </FormControl>
                            <SelectContent>
                              {nodes
                                .filter(
                                  (n) => isExternal || isChain || String(n.id) !== entryNodeId
                                )
                                .map((n) => (
                                  <SelectItem key={n.id} value={String(n.id)}>
                                    {n.name}
                                  </SelectItem>
                                ))}
                            </SelectContent>
                          </Select>
                          <FormMessage />
                        </FormItem>
                      )}
                    />

                    <FormField
                      control={form.control}
                      name="target_inbound_id"
                      render={({ field }) => (
                        <FormItem>
                          <FormLabel>{t("relays.routeForm.landingInbound")}</FormLabel>
                          <Select value={field.value} onValueChange={field.onChange}>
                            <FormControl>
                              <SelectTrigger className="w-full">
                                <SelectValue placeholder={t("relays.routeForm.selectInbound")} />
                              </SelectTrigger>
                            </FormControl>
                            <SelectContent>
                              {landingInbounds.map((inb) => (
                                <SelectItem key={inb.id} value={String(inb.id)}>
                                  {inb.name} (:{inb.port})
                                </SelectItem>
                              ))}
                            </SelectContent>
                          </Select>
                          <FormMessage />
                        </FormItem>
                      )}
                    />
                  </div>
                ) : (
                  <FormField
                    control={form.control}
                    name="target_addr"
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel>{t("relays.routeForm.targetAddr")}</FormLabel>
                        <FormControl>
                          <Input
                            placeholder="1.2.3.4:443"
                            className="font-mono text-xs"
                            {...field}
                          />
                        </FormControl>
                        <FormMessage />
                      </FormItem>
                    )}
                  />
                )}

                {needsLoopbackTunnel && (
                  <div className="flex flex-wrap items-center justify-between gap-2 rounded-md border border-warning/40 bg-warning/10 px-3 py-2 text-xs text-warning-foreground">
                    <div className="flex items-center gap-2">
                      <AlertTriangle className="size-4 shrink-0 text-warning" />
                      <span>{t("relays.routeForm.loopbackWarning")}</span>
                    </div>
                    <Button
                      type="button"
                      size="sm"
                      variant="outline"
                      className="h-7 text-xs"
                      onClick={() => {
                        form.setValue("exit_node_id", landingNodeId)
                        form.setValue("exit_inbound_id", "auto")
                        setAdvancedOpen(true)
                      }}
                    >
                      {t("relays.routeForm.loopbackQuickFix")}
                    </Button>
                  </div>
                )}

                {externalLoopbackBlocked && (
                  <div className="flex items-center gap-2 rounded-md border border-destructive/40 bg-destructive/10 px-3 py-2 text-xs text-destructive">
                    <AlertTriangle className="size-4 shrink-0" />
                    <span>
                      {isChain
                        ? t("relays.routeForm.chainLoopbackWarning")
                        : t("relays.routeForm.externalLoopbackWarning")}
                    </span>
                  </div>
                )}

                {chainUdpHint && (
                  <div className="flex items-center gap-2 rounded-md border border-border bg-muted/40 px-3 py-2 text-xs text-muted-foreground">
                    <Info className="size-4 shrink-0" />
                    <span>{t("relays.routeForm.chainUdpHint")}</span>
                  </div>
                )}

                {multiPoolConflict && (
                  <div className="flex items-center gap-2 rounded-md border border-warning/40 bg-warning/10 px-3 py-2 text-xs text-warning-foreground">
                    <AlertTriangle className="size-4 shrink-0 text-warning" />
                    <span>{t("relays.routeForm.multiPoolConflict")}</span>
                  </div>
                )}

                {(isExternal || isChain) &&
                  targetInbound &&
                  !targetInbound.settings?.relay_only && (
                    <div className="flex flex-wrap items-center justify-between gap-2 rounded-md border border-border bg-muted/40 px-3 py-2 text-xs text-muted-foreground">
                      <span>{t("relays.routeForm.sharedInboundHint")}</span>
                      <Button
                        type="button"
                        size="sm"
                        variant="secondary"
                        className="h-7 gap-1 text-xs"
                        disabled={cloneDedicatedInboundMutation.isPending}
                        onClick={() => cloneDedicatedInboundMutation.mutate()}
                      >
                        <CopyPlus className="size-3.5" />
                        {t("relays.routeForm.cloneDedicatedBtn")}
                      </Button>
                    </div>
                  )}
              </div>

              <FormField
                control={form.control}
                name="name"
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t("relays.routeForm.name")}</FormLabel>
                    <FormControl>
                      <Input
                        placeholder={autoPreviewName || t("relays.routeForm.namePlaceholder")}
                        {...field}
                      />
                    </FormControl>
                    <FormMessage />
                  </FormItem>
                )}
              />

              {/* Advanced Options */}
              {isChain ? (
                <div className="rounded-lg border border-border">
                  <button
                    type="button"
                    onClick={() => setAdvancedOpen((v) => !v)}
                    className="flex w-full items-center justify-between px-3.5 py-2.5 text-left text-xs font-medium text-foreground transition-colors hover:bg-muted/40"
                  >
                    <span className="flex items-center gap-1.5">
                      {advancedOpen ? (
                        <ChevronDown className="size-3.5 text-muted-foreground" />
                      ) : (
                        <ChevronRight className="size-3.5 text-muted-foreground" />
                      )}
                      {t("relays.routeForm.chainAdvancedToggle")}
                    </span>
                  </button>

                  {advancedOpen && (
                    <div className="space-y-3 border-t border-border px-3.5 py-3">
                      {(chainStrategyVal === "url-test" || chainStrategyVal === "fallback") && (
                        <>
                          <FormField
                            control={form.control}
                            name="chain_test_url"
                            render={({ field }) => (
                              <FormItem>
                                <FormLabel>{t("relays.routeForm.chainTestUrl")}</FormLabel>
                                <FormControl>
                                  <Input
                                    placeholder="https://www.gstatic.com/generate_204"
                                    className="font-mono text-xs"
                                    {...field}
                                  />
                                </FormControl>
                                <FormMessage />
                              </FormItem>
                            )}
                          />

                          <div className="grid items-start gap-3 sm:grid-cols-2">
                            <FormField
                              control={form.control}
                              name="chain_interval"
                              render={({ field }) => (
                                <FormItem>
                                  <FormLabel>{t("relays.routeForm.chainInterval")}</FormLabel>
                                  <FormControl>
                                    <NumberInput
                                      min={30}
                                      max={86400}
                                      step={30}
                                      unit="s"
                                      {...field}
                                    />
                                  </FormControl>
                                  <FormMessage />
                                </FormItem>
                              )}
                            />

                            {chainStrategyVal === "url-test" && (
                              <FormField
                                control={form.control}
                                name="chain_tolerance"
                                render={({ field }) => (
                                  <FormItem>
                                    <FormLabel>{t("relays.routeForm.chainTolerance")}</FormLabel>
                                    <FormControl>
                                      <NumberInput
                                        min={0}
                                        max={5000}
                                        step={10}
                                        unit="ms"
                                        {...field}
                                      />
                                    </FormControl>
                                    <FormMessage />
                                  </FormItem>
                                )}
                              />
                            )}
                          </div>
                        </>
                      )}

                      {chainStrategyVal !== "single" && (
                        <FormField
                          control={form.control}
                          name="chain_expose_group"
                          render={({ field }) => (
                            <FormItem className="flex items-center justify-between rounded-lg border border-border px-3.5 py-2.5">
                              <div className="space-y-0.5 pr-3">
                                <FormLabel className="cursor-pointer font-normal">
                                  {t("relays.routeForm.chainExposeGroup")}
                                </FormLabel>
                                <FormDescription className="text-[11px]">
                                  {t("relays.routeForm.chainExposeGroupDesc")}
                                </FormDescription>
                              </div>
                              <FormControl>
                                <Switch checked={field.value} onCheckedChange={field.onChange} />
                              </FormControl>
                            </FormItem>
                          )}
                        />
                      )}

                      <FormField
                        control={form.control}
                        name="pool_id"
                        render={({ field }) => (
                          <FormItem>
                            <FormLabel>{t("relays.routeForm.pool")}</FormLabel>
                            <Select value={field.value} onValueChange={field.onChange}>
                              <FormControl>
                                <SelectTrigger className="w-full">
                                  <SelectValue />
                                </SelectTrigger>
                              </FormControl>
                              <SelectContent>
                                <SelectItem value="none">
                                  {t("relays.routeForm.poolNone")}
                                </SelectItem>
                                {pools.map((p) => (
                                  <SelectItem key={p.id} value={String(p.id)}>
                                    {p.name}
                                  </SelectItem>
                                ))}
                              </SelectContent>
                            </Select>
                            <FormMessage />
                          </FormItem>
                        )}
                      />
                    </div>
                  )}
                </div>
              ) : !isExternal ? (
                <div className="rounded-lg border border-border">
                  <button
                    type="button"
                    onClick={() => setAdvancedOpen((v) => !v)}
                    className="flex w-full items-center justify-between px-3.5 py-2.5 text-left text-xs font-medium text-foreground transition-colors hover:bg-muted/40"
                  >
                    <span className="flex items-center gap-1.5">
                      {advancedOpen ? (
                        <ChevronDown className="size-3.5 text-muted-foreground" />
                      ) : (
                        <ChevronRight className="size-3.5 text-muted-foreground" />
                      )}
                      {t("relays.routeForm.advancedToggle")}
                    </span>
                  </button>

                  {advancedOpen && (
                    <div className="space-y-3 border-t border-border px-3.5 py-3">
                      <div className="grid items-start gap-3 sm:grid-cols-2">
                        <FormField
                          control={form.control}
                          name="exit_node_id"
                          render={({ field }) => (
                            <FormItem>
                              <FormLabel>{t("relays.routeForm.exitNode")}</FormLabel>
                              <Select
                                value={field.value}
                                onValueChange={(v) => {
                                  field.onChange(v)
                                  form.setValue("exit_inbound_id", "auto")
                                }}
                              >
                                <FormControl>
                                  <SelectTrigger className="w-full">
                                    <SelectValue />
                                  </SelectTrigger>
                                </FormControl>
                                <SelectContent>
                                  <SelectItem value="none">
                                    {t("relays.routeForm.exitNodeDirect")}
                                  </SelectItem>
                                  {nodes
                                    .filter((n) => String(n.id) !== entryNodeId)
                                    .map((n) => (
                                      <SelectItem key={n.id} value={String(n.id)}>
                                        {n.name}
                                      </SelectItem>
                                    ))}
                                </SelectContent>
                              </Select>
                              <FormMessage />
                            </FormItem>
                          )}
                        />

                        {exitNodeId && exitNodeId !== "none" && (
                          <FormField
                            control={form.control}
                            name="exit_inbound_id"
                            render={({ field }) => (
                              <FormItem>
                                <FormLabel>{t("relays.routeForm.exitInbound")}</FormLabel>
                                <Select value={field.value} onValueChange={field.onChange}>
                                  <FormControl>
                                    <SelectTrigger className="w-full">
                                      <SelectValue />
                                    </SelectTrigger>
                                  </FormControl>
                                  <SelectContent>
                                    <SelectItem value="auto">
                                      {t("relays.routeForm.exitInboundAuto")}
                                    </SelectItem>
                                    {exitInbounds.map((inb) => (
                                      <SelectItem key={inb.id} value={String(inb.id)}>
                                        {inb.name} (:{inb.port})
                                      </SelectItem>
                                    ))}
                                  </SelectContent>
                                </Select>
                                <FormMessage />
                              </FormItem>
                            )}
                          />
                        )}
                      </div>

                      <div className="grid items-start gap-3 sm:grid-cols-3">
                        <FormField
                          control={form.control}
                          name="share_host"
                          render={({ field }) => (
                            <FormItem className="sm:col-span-2">
                              <FormLabel>{t("relays.routeForm.shareHost")}</FormLabel>
                              <FormControl>
                                <Input
                                  placeholder="ddns.example.com"
                                  className="font-mono text-xs"
                                  {...field}
                                />
                              </FormControl>
                              <FormMessage />
                            </FormItem>
                          )}
                        />

                        <FormField
                          control={form.control}
                          name="network"
                          render={({ field }) => (
                            <FormItem>
                              <FormLabel>{t("relays.routeForm.network")}</FormLabel>
                              <Select value={field.value} onValueChange={field.onChange}>
                                <FormControl>
                                  <SelectTrigger className="w-full">
                                    <SelectValue />
                                  </SelectTrigger>
                                </FormControl>
                                <SelectContent>
                                  <SelectItem value="tcp,udp">TCP + UDP</SelectItem>
                                  <SelectItem value="tcp">TCP</SelectItem>
                                  <SelectItem value="udp">UDP</SelectItem>
                                </SelectContent>
                              </Select>
                              <FormMessage />
                            </FormItem>
                          )}
                        />
                      </div>

                      <FormField
                        control={form.control}
                        name="entry_listen"
                        render={({ field }) => (
                          <FormItem>
                            <FormLabel>{t("relays.routeForm.entryListen")}</FormLabel>
                            <FormControl>
                              <Input
                                placeholder="0.0.0.0"
                                className="font-mono text-xs"
                                {...field}
                              />
                            </FormControl>
                            <FormMessage />
                          </FormItem>
                        )}
                      />
                    </div>
                  )}
                </div>
              ) : (
                <FormField
                  control={form.control}
                  name="share_host"
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t("relays.routeForm.shareHost")}</FormLabel>
                      <FormControl>
                        <Input
                          placeholder="ddns.example.com"
                          className="font-mono text-xs"
                          {...field}
                        />
                      </FormControl>
                      <FormMessage />
                    </FormItem>
                  )}
                />
              )}

              <FormField
                control={form.control}
                name="tags"
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t("relays.routeForm.tagsLabel")}</FormLabel>
                    <FormControl>
                      <TagInput
                        value={field.value}
                        onChange={field.onChange}
                        placeholder={t("relays.routeForm.tagsPlaceholder")}
                      />
                    </FormControl>
                    <FormDescription className="text-xs">
                      {t("relays.routeForm.tagsDesc")}
                    </FormDescription>
                  </FormItem>
                )}
              />

              <FormField
                control={form.control}
                name="enabled"
                render={({ field }) => (
                  <FormItem className="flex items-center justify-between rounded-lg border border-border px-3.5 py-2.5">
                    <FormLabel className="cursor-pointer font-normal">
                      {t("relays.routeForm.enabled")}
                    </FormLabel>
                    <FormControl>
                      <Switch checked={field.value} onCheckedChange={field.onChange} />
                    </FormControl>
                  </FormItem>
                )}
              />
            </div>

            <DialogFooter className="shrink-0 border-t border-border px-6 py-4">
              <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
                {t("common.cancel")}
              </Button>
              <Button
                type="submit"
                disabled={mutation.isPending || Boolean(externalLoopbackBlocked)}
              >
                {mutation.isPending && <Loader2 className="mr-1.5 size-4 animate-spin" />}
                {isEdit ? t("common.save") : t("common.create")}
              </Button>
            </DialogFooter>
          </form>
        </Form>
      </DialogContent>
    </Dialog>
  )
}
