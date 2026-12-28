import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import {
  ArrowRight,
  Eye,
  GitBranch,
  Globe,
  GripVertical,
  Layers,
  Lock,
  Pencil,
  Plus,
  RefreshCw,
  RotateCcw,
  Rss,
  Search,
  Trash2,
  Waypoints,
  X,
} from "lucide-react"
import { lazy, Suspense, useMemo, useState } from "react"
import { useTranslation } from "react-i18next"
import { useSearchParams } from "react-router-dom"
import { toast } from "sonner"
import {
  ConfirmActionDialog,
  ConfirmDeleteDialog,
  CopyButton,
  EmptyState,
  ErrorState,
  PageHeader,
  TrafficModeToggle,
  TrafficProgress,
} from "@/components/common/CommonUI"
import { isNodeExpired } from "@/components/common/NodeDisplay"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { Skeleton } from "@/components/ui/skeleton"
import { Switch } from "@/components/ui/switch"
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table"
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip"
import { api, queryKeys } from "@/lib/api"
import { daysUntil, formatBytes, formatDateTime } from "@/lib/format"
import { useNodeTrafficDisplayMode } from "@/lib/trafficDisplay"
import {
  type Node,
  PROTOCOL_LABELS,
  type RelayPool,
  type RelayProvider,
  type RelayRoute,
  type RelayRouteMode,
} from "@/lib/types"
import { useDragReorder } from "@/lib/useDragReorder"
import { cn } from "@/lib/utils"

const RelayPoolDialog = lazy(() =>
  import("./relays/RelayPoolDialog").then((m) => ({ default: m.RelayPoolDialog }))
)
const RelayProviderDialog = lazy(() =>
  import("./relays/RelayProviderDialog").then((m) => ({ default: m.RelayProviderDialog }))
)
const RelayProviderProxiesDialog = lazy(() =>
  import("./relays/RelayProviderProxiesDialog").then((m) => ({
    default: m.RelayProviderProxiesDialog,
  }))
)
const RelayRouteDialog = lazy(() =>
  import("./relays/RelayRouteDialog").then((m) => ({ default: m.RelayRouteDialog }))
)

type PageTab = "routes" | "pools" | "providers"
type ModeFilter = "all" | RelayRouteMode

function isNodeQuotaExceeded(n?: Node): boolean {
  return Boolean(n && n.traffic_limit > 0 && n.traffic_used >= n.traffic_limit)
}

function isPoolQuotaExceeded(p?: RelayPool): boolean {
  return Boolean(p && p.traffic_limit > 0 && p.traffic_used >= p.traffic_limit)
}

function isPoolExpired(p?: RelayPool): boolean {
  if (!p?.expire_at) return false
  const days = daysUntil(p.expire_at)
  return days !== null && days <= 0
}

function isProviderQuotaExceeded(p?: RelayProvider): boolean {
  return Boolean(
    p && p.traffic_total > 0 && p.traffic_upload + p.traffic_download >= p.traffic_total
  )
}

function isProviderExpired(p?: RelayProvider): boolean {
  if (!p?.expire_at) return false
  const days = daysUntil(p.expire_at)
  return days !== null && days <= 0
}

export function RelaysPage() {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const [searchParams, setSearchParams] = useSearchParams()
  const tabParam = searchParams.get("tab")
  const activeTab: PageTab =
    tabParam === "pools" ? "pools" : tabParam === "providers" ? "providers" : "routes"

  const handleTabChange = (next: PageTab) => {
    const nextParams = new URLSearchParams(searchParams)
    if (next === "routes") {
      nextParams.delete("tab")
    } else {
      nextParams.set("tab", next)
    }
    setSearchParams(nextParams, { replace: true })
  }

  const [trafficMode, setTrafficMode] = useNodeTrafficDisplayMode()

  // Route filters & modals
  const [routeSearch, setRouteSearch] = useState("")
  const [modeFilter, setModeFilter] = useState<ModeFilter>("all")
  const [sourceFilter, setSourceFilter] = useState<string>("all")
  const [routeDialogOpen, setRouteDialogOpen] = useState(false)
  const [editingRoute, setEditingRoute] = useState<RelayRoute | null>(null)
  const [deletingRoute, setDeletingRoute] = useState<RelayRoute | null>(null)

  // Pool filters & modals
  const [poolSearch, setPoolSearch] = useState("")
  const [poolDialogOpen, setPoolDialogOpen] = useState(false)
  const [editingPool, setEditingPool] = useState<RelayPool | null>(null)
  const [deletingPool, setDeletingPool] = useState<RelayPool | null>(null)
  const [resettingPool, setResettingPool] = useState<RelayPool | null>(null)

  // Provider filters & modals
  const [providerSearch, setProviderSearch] = useState("")
  const [providerDialogOpen, setProviderDialogOpen] = useState(false)
  const [editingProvider, setEditingProvider] = useState<RelayProvider | null>(null)
  const [deletingProvider, setDeletingProvider] = useState<RelayProvider | null>(null)
  const [previewProviderId, setPreviewProviderId] = useState<number | null>(null)
  const [syncingProviderId, setSyncingProviderId] = useState<number | null>(null)

  const routesQuery = useQuery({
    queryKey: queryKeys.relayRoutes,
    queryFn: api.listRelayRoutes,
    refetchInterval: activeTab === "routes" ? 15_000 : false,
  })
  const poolsQuery = useQuery({
    queryKey: queryKeys.relayPools,
    queryFn: api.listRelayPools,
    refetchInterval: activeTab === "pools" ? 10_000 : false,
  })
  const providersQuery = useQuery({
    queryKey: queryKeys.relayProviders,
    queryFn: api.listRelayProviders,
  })
  const nodesQuery = useQuery({
    queryKey: queryKeys.nodes,
    queryFn: api.listNodes,
    refetchInterval: activeTab === "routes" ? 15_000 : false,
  })
  const inboundsQuery = useQuery({
    queryKey: queryKeys.allInbounds,
    queryFn: api.listAllInbounds,
  })

  const toggleRouteMutation = useMutation({
    mutationFn: ({ id, enabled }: { id: number; enabled: boolean }) =>
      api.setRelayRouteEnabled(id, enabled),
    onSuccess: (updated) => {
      qc.setQueryData<RelayRoute[]>(queryKeys.relayRoutes, (prev) =>
        prev?.map((r) => (r.id === updated.id ? updated : r))
      )
      qc.invalidateQueries({ queryKey: queryKeys.nodes })
      toast.success(
        updated.enabled ? t("relays.routes.toastEnabled") : t("relays.routes.toastDisabled")
      )
    },
    onError: (err: Error) => toast.error(err.message),
  })

  const deleteRouteMutation = useMutation({
    mutationFn: (id: number) => api.deleteRelayRoute(id),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: queryKeys.relayRoutes })
      qc.invalidateQueries({ queryKey: queryKeys.nodes })
      toast.success(t("relays.routes.toastDeleted"))
      setDeletingRoute(null)
    },
    onError: (err: Error) => toast.error(err.message),
  })

  const reorderRoutesMutation = useMutation({
    mutationFn: (ids: number[]) => api.reorderRelayRoutes(ids),
    onError: () => {
      qc.invalidateQueries({ queryKey: queryKeys.relayRoutes })
      toast.error(t("common.reorderFailed"))
    },
  })

  const resetRouteTrafficMutation = useMutation({
    mutationFn: (id: number) => api.resetRelayRouteTraffic(id),
    onSuccess: (updated) => {
      qc.setQueryData<RelayRoute[]>(queryKeys.relayRoutes, (prev) =>
        prev?.map((r) => (r.id === updated.id ? updated : r))
      )
      toast.success(t("relays.routes.toastTrafficReset"))
    },
    onError: (err: Error) => toast.error(err.message),
  })

  const togglePoolMutation = useMutation({
    mutationFn: ({ id, enabled }: { id: number; enabled: boolean }) =>
      api.setRelayPoolEnabled(id, enabled),
    onSuccess: (updated) => {
      qc.setQueryData<RelayPool[]>(queryKeys.relayPools, (prev) =>
        prev?.map((p) => (p.id === updated.id ? updated : p))
      )
      qc.invalidateQueries({ queryKey: queryKeys.nodes })
      toast.success(
        updated.enabled ? t("relays.pools.toastEnabled") : t("relays.pools.toastDisabled")
      )
    },
    onError: (err: Error) => toast.error(err.message),
  })

  const resetPoolTrafficMutation = useMutation({
    mutationFn: (id: number) => api.resetRelayPoolTraffic(id),
    onSuccess: (updated) => {
      qc.setQueryData<RelayPool[]>(queryKeys.relayPools, (prev) =>
        prev?.map((p) => (p.id === updated.id ? updated : p))
      )
      qc.invalidateQueries({ queryKey: queryKeys.nodes })
      toast.success(t("relays.pools.toastTrafficReset"))
      setResettingPool(null)
    },
    onError: (err: Error) => toast.error(err.message),
  })

  const deletePoolMutation = useMutation({
    mutationFn: (id: number) => api.deleteRelayPool(id),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: queryKeys.relayPools })
      qc.invalidateQueries({ queryKey: queryKeys.relayRoutes })
      qc.invalidateQueries({ queryKey: queryKeys.nodes })
      toast.success(t("relays.pools.toastDeleted"))
      setDeletingPool(null)
    },
    onError: (err: Error) => toast.error(err.message),
  })

  const reorderPoolsMutation = useMutation({
    mutationFn: (ids: number[]) => api.reorderRelayPools(ids),
    onError: () => {
      qc.invalidateQueries({ queryKey: queryKeys.relayPools })
      toast.error(t("common.reorderFailed"))
    },
  })

  const toggleProviderMutation = useMutation({
    mutationFn: ({ id, enabled }: { id: number; enabled: boolean }) =>
      api.setRelayProviderEnabled(id, enabled),
    onSuccess: (updated) => {
      qc.setQueryData<RelayProvider[]>(queryKeys.relayProviders, (prev) =>
        prev?.map((p) => (p.id === updated.id ? updated : p))
      )
      qc.invalidateQueries({ queryKey: queryKeys.nodes })
      toast.success(
        updated.enabled ? t("relays.providers.toastEnabled") : t("relays.providers.toastDisabled")
      )
    },
    onError: (err: Error) => toast.error(err.message),
  })

  const syncProviderMutation = useMutation({
    mutationFn: (id: number) => {
      setSyncingProviderId(id)
      return api.syncRelayProvider(id)
    },
    onSuccess: (updated) => {
      qc.setQueryData<RelayProvider[]>(queryKeys.relayProviders, (prev) =>
        prev?.map((p) => (p.id === updated.id ? updated : p))
      )
      qc.invalidateQueries({ queryKey: queryKeys.relayRoutes })
      qc.invalidateQueries({ queryKey: queryKeys.nodes })
      toast.success(t("relays.providers.toastSynced", { count: updated.proxy_count }))
    },
    onError: (err: Error) => {
      qc.invalidateQueries({ queryKey: queryKeys.relayProviders })
      toast.error(err.message)
    },
    onSettled: () => setSyncingProviderId(null),
  })

  const deleteProviderMutation = useMutation({
    mutationFn: (id: number) => api.deleteRelayProvider(id),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: queryKeys.relayProviders })
      qc.invalidateQueries({ queryKey: queryKeys.relayRoutes })
      qc.invalidateQueries({ queryKey: queryKeys.nodes })
      toast.success(t("relays.providers.toastDeleted"))
      setDeletingProvider(null)
    },
    onError: (err: Error) => toast.error(err.message),
  })

  const reorderProvidersMutation = useMutation({
    mutationFn: (ids: number[]) => api.reorderRelayProviders(ids),
    onError: () => {
      qc.invalidateQueries({ queryKey: queryKeys.relayProviders })
      toast.error(t("common.reorderFailed"))
    },
  })

  const allRoutes = routesQuery.data ?? []
  const allPools = poolsQuery.data ?? []
  const allProviders = providersQuery.data ?? []
  const nodes = nodesQuery.data ?? []
  const allInbounds = inboundsQuery.data ?? []

  const nodeMap = useMemo(() => new Map(nodes.map((n) => [n.id, n])), [nodes])
  const poolMap = useMemo(() => new Map(allPools.map((p) => [p.id, p])), [allPools])
  const providerMap = useMemo(() => new Map(allProviders.map((p) => [p.id, p])), [allProviders])
  const inboundMap = useMemo(() => new Map(allInbounds.map((i) => [i.id, i])), [allInbounds])
  const previewProvider = useMemo(
    () => (previewProviderId !== null ? (providerMap.get(previewProviderId) ?? null) : null),
    [previewProviderId, providerMap]
  )

  const inboundDistinctPoolCount = useMemo(() => {
    const poolsPerInbound = new Map<number, Set<number>>()
    for (const rt of allRoutes) {
      if (
        (rt.mode === "external" || rt.mode === "chain") &&
        rt.enabled &&
        rt.target_inbound_id &&
        rt.pool_id
      ) {
        let set = poolsPerInbound.get(rt.target_inbound_id)
        if (!set) {
          set = new Set()
          poolsPerInbound.set(rt.target_inbound_id, set)
        }
        set.add(rt.pool_id)
      }
    }
    const counts = new Map<number, number>()
    for (const [tid, set] of poolsPerInbound) counts.set(tid, set.size)
    return counts
  }, [allRoutes])

  const routeCountByPool = useMemo(() => {
    const counts = new Map<number, number>()
    for (const rt of allRoutes) {
      if (rt.pool_id) counts.set(rt.pool_id, (counts.get(rt.pool_id) ?? 0) + 1)
    }
    return counts
  }, [allRoutes])

  const routeCountByProvider = useMemo(() => {
    const counts = new Map<number, number>()
    for (const rt of allRoutes) {
      if (rt.provider_id) counts.set(rt.provider_id, (counts.get(rt.provider_id) ?? 0) + 1)
    }
    return counts
  }, [allRoutes])

  const entryNodeOptions = useMemo(() => {
    const seen = new Set<number>()
    const out: Node[] = []
    for (const rt of allRoutes) {
      if (rt.entry_node_id && !seen.has(rt.entry_node_id)) {
        seen.add(rt.entry_node_id)
        const n = nodeMap.get(rt.entry_node_id)
        if (n) out.push(n)
      }
    }
    return out
  }, [allRoutes, nodeMap])

  const nodeCount = allRoutes.filter((r) => r.mode === "node").length
  const externalCount = allRoutes.filter((r) => r.mode === "external").length
  const chainCount = allRoutes.filter((r) => r.mode === "chain").length

  const hasRouteFilter =
    Boolean(routeSearch.trim()) || modeFilter !== "all" || sourceFilter !== "all"

  const filteredRoutes = useMemo(() => {
    const q = routeSearch.trim().toLowerCase()
    return allRoutes.filter((rt) => {
      if (modeFilter !== "all" && rt.mode !== modeFilter) return false
      if (sourceFilter.startsWith("node:") && String(rt.entry_node_id) !== sourceFilter.slice(5)) {
        return false
      }
      if (sourceFilter.startsWith("pool:") && String(rt.pool_id) !== sourceFilter.slice(5)) {
        return false
      }
      if (
        sourceFilter.startsWith("provider:") &&
        String(rt.provider_id) !== sourceFilter.slice(9)
      ) {
        return false
      }
      if (!q) return true
      const entryName = rt.entry_node_id ? (nodeMap.get(rt.entry_node_id)?.name ?? "") : ""
      const poolName = rt.pool_id ? (poolMap.get(rt.pool_id)?.name ?? "") : ""
      const providerName = rt.provider_id ? (providerMap.get(rt.provider_id)?.name ?? "") : ""
      const targetInb = rt.target_inbound_id ? inboundMap.get(rt.target_inbound_id) : undefined
      const landingName = targetInb ? (nodeMap.get(targetInb.node_id)?.name ?? "") : ""
      return (
        rt.name.toLowerCase().includes(q) ||
        rt.entry_host.toLowerCase().includes(q) ||
        rt.share_host.toLowerCase().includes(q) ||
        rt.target_addr.toLowerCase().includes(q) ||
        rt.chain_filter.toLowerCase().includes(q) ||
        String(rt.entry_port).includes(q) ||
        entryName.toLowerCase().includes(q) ||
        poolName.toLowerCase().includes(q) ||
        providerName.toLowerCase().includes(q) ||
        landingName.toLowerCase().includes(q) ||
        (rt.tags ?? []).some((tag) => tag.toLowerCase().includes(q))
      )
    })
  }, [allRoutes, modeFilter, sourceFilter, routeSearch, nodeMap, poolMap, providerMap, inboundMap])

  const filteredPools = useMemo(() => {
    const q = poolSearch.trim().toLowerCase()
    if (!q) return allPools
    return allPools.filter(
      (p) =>
        p.name.toLowerCase().includes(q) ||
        p.default_host.toLowerCase().includes(q) ||
        p.remark.toLowerCase().includes(q)
    )
  }, [allPools, poolSearch])

  const filteredProviders = useMemo(() => {
    const q = providerSearch.trim().toLowerCase()
    if (!q) return allProviders
    return allProviders.filter(
      (p) =>
        p.name.toLowerCase().includes(q) ||
        p.sub_url.toLowerCase().includes(q) ||
        p.remark.toLowerCase().includes(q)
    )
  }, [allProviders, providerSearch])

  const canDragRoutes = !hasRouteFilter && allRoutes.length > 1
  const canDragPools = !poolSearch.trim() && allPools.length > 1
  const canDragProviders = !providerSearch.trim() && allProviders.length > 1

  const routeDrag = useDragReorder({
    items: filteredRoutes,
    enabled: canDragRoutes,
    onReorder: (nextItems, nextIds) => {
      qc.setQueryData<RelayRoute[]>(queryKeys.relayRoutes, nextItems)
      reorderRoutesMutation.mutate(nextIds)
    },
  })

  const poolDrag = useDragReorder({
    items: filteredPools,
    enabled: canDragPools,
    onReorder: (nextItems, nextIds) => {
      qc.setQueryData<RelayPool[]>(queryKeys.relayPools, nextItems)
      reorderPoolsMutation.mutate(nextIds)
    },
  })

  const providerDrag = useDragReorder({
    items: filteredProviders,
    enabled: canDragProviders,
    onReorder: (nextItems, nextIds) => {
      qc.setQueryData<RelayProvider[]>(queryKeys.relayProviders, nextItems)
      reorderProvidersMutation.mutate(nextIds)
    },
  })

  const getRouteIssue = (rt: RelayRoute): string | null => {
    if (!rt.enabled) return null
    if (rt.mode === "chain") {
      const prov = rt.provider_id ? providerMap.get(rt.provider_id) : undefined
      if (!prov) return t("relays.issueProviderMissing")
      if (!prov.enabled) return t("relays.issueProviderDisabled")
      if (isProviderExpired(prov)) return t("relays.issueProviderExpired")
      if (isProviderQuotaExceeded(prov)) return t("relays.issueProviderQuota")
      if (prov.proxy_count === 0) return t("relays.issueProviderEmpty")
      if (rt.pool_id) {
        const p = poolMap.get(rt.pool_id)
        if (!p) return t("relays.issuePoolMissing")
        if (!p.enabled) return t("relays.issuePoolDisabled")
        if (isPoolExpired(p)) return t("relays.issuePoolExpired")
        if (isPoolQuotaExceeded(p)) return t("relays.issuePoolQuota")
      }
      if (rt.target_inbound_id) {
        const targetInb = inboundMap.get(rt.target_inbound_id)
        if (!targetInb?.enabled) return t("relays.issueTargetDisabled")
        const landing = nodeMap.get(targetInb.node_id)
        if (!landing?.enabled || isNodeQuotaExceeded(landing) || isNodeExpired(landing)) {
          return t("relays.issueTargetUnavailable")
        }
        if ((inboundDistinctPoolCount.get(rt.target_inbound_id) ?? 0) > 1) {
          return t("relays.issueMultiPool")
        }
      }
      return null
    }
    if (rt.mode === "external") {
      if (rt.pool_id) {
        const p = poolMap.get(rt.pool_id)
        if (!p) return t("relays.issuePoolMissing")
        if (!p.enabled) return t("relays.issuePoolDisabled")
        if (isPoolExpired(p)) return t("relays.issuePoolExpired")
        if (isPoolQuotaExceeded(p)) return t("relays.issuePoolQuota")
      }
      if (rt.target_inbound_id) {
        const targetInb = inboundMap.get(rt.target_inbound_id)
        if (!targetInb?.enabled) return t("relays.issueTargetDisabled")
        const landing = nodeMap.get(targetInb.node_id)
        if (!landing?.enabled || isNodeQuotaExceeded(landing) || isNodeExpired(landing)) {
          return t("relays.issueTargetUnavailable")
        }
        if ((inboundDistinctPoolCount.get(rt.target_inbound_id) ?? 0) > 1) {
          return t("relays.issueMultiPool")
        }
      }
      return null
    }

    const entry = rt.entry_node_id ? nodeMap.get(rt.entry_node_id) : undefined
    if (!entry) return t("relays.issueEntryMissing")
    if (!entry.enabled) return t("relays.issueEntryDisabled")
    if (isNodeExpired(entry)) return t("relays.issueEntryExpired")
    if (isNodeQuotaExceeded(entry)) return t("relays.issueEntryQuota")
    if (!entry.online) return t("relays.issueEntryOffline")

    if (rt.exit_node_id) {
      const exitNode = nodeMap.get(rt.exit_node_id)
      if (!exitNode) return t("relays.issueExitMissing")
      if (!exitNode.enabled || isNodeQuotaExceeded(exitNode) || isNodeExpired(exitNode)) {
        return t("relays.issueExitUnavailable")
      }
    }
    if (rt.target_inbound_id) {
      const targetInb = inboundMap.get(rt.target_inbound_id)
      if (!targetInb?.enabled) return t("relays.issueTargetDisabled")
      const landing = nodeMap.get(targetInb.node_id)
      if (!landing?.enabled || isNodeQuotaExceeded(landing) || isNodeExpired(landing)) {
        return t("relays.issueTargetUnavailable")
      }
    }
    return null
  }

  const formatRouteName = (rt: RelayRoute): string => {
    if (rt.name.trim()) return rt.name
    const pool = rt.pool_id ? poolMap.get(rt.pool_id) : undefined
    const provider = rt.provider_id ? providerMap.get(rt.provider_id) : undefined
    const entryName =
      rt.mode === "chain"
        ? provider?.name || `#${rt.provider_id ?? rt.id}`
        : rt.mode === "external"
          ? pool?.name || rt.entry_host || pool?.default_host || `#${rt.id}`
          : rt.entry_node_id
            ? (nodeMap.get(rt.entry_node_id)?.name ?? `#${rt.entry_node_id}`)
            : `#${rt.id}`
    if (rt.target_inbound_id) {
      const inb = inboundMap.get(rt.target_inbound_id)
      const landing = inb ? nodeMap.get(inb.node_id) : undefined
      if (landing && inb) {
        return `${entryName} → ${landing.name} · ${inb.tag || PROTOCOL_LABELS[inb.protocol]}`
      }
    }
    return `${entryName} → ${rt.target_addr}`
  }

  const formatClientEndpoint = (rt: RelayRoute): string => {
    if (rt.mode === "chain") return ""
    const pool = rt.pool_id ? poolMap.get(rt.pool_id) : undefined
    const entry = rt.entry_node_id ? nodeMap.get(rt.entry_node_id) : undefined
    const host =
      rt.mode === "external"
        ? rt.share_host.trim() || rt.entry_host.trim() || pool?.default_host?.trim()
        : rt.share_host.trim() || entry?.host || ""
    return host ? `${host}:${rt.entry_port}` : `:${rt.entry_port}`
  }

  return (
    <div className="space-y-6">
      <PageHeader
        title={t("relays.title")}
        description={t("relays.description")}
        actions={
          <div className="flex items-center gap-2">
            {(activeTab === "pools" || activeTab === "providers") && (
              <TrafficModeToggle value={trafficMode} onChange={setTrafficMode} />
            )}
            <Button
              size="sm"
              onClick={() => {
                if (activeTab === "pools") {
                  setEditingPool(null)
                  setPoolDialogOpen(true)
                } else if (activeTab === "providers") {
                  setEditingProvider(null)
                  setProviderDialogOpen(true)
                } else {
                  setEditingRoute(null)
                  setRouteDialogOpen(true)
                }
              }}
            >
              <Plus className="mr-1.5 size-4" />
              {activeTab === "pools"
                ? t("relays.addPool")
                : activeTab === "providers"
                  ? t("relays.addProvider")
                  : t("relays.addRoute")}
            </Button>
          </div>
        }
      />

      <Tabs
        value={activeTab}
        onValueChange={(v) => handleTabChange(v as PageTab)}
        className="gap-5"
      >
        <TabsList>
          <TabsTrigger value="routes" className="gap-1.5">
            <Waypoints className="size-3.5" />
            <span>{t("relays.tabs.routes")}</span>
            <Badge variant="secondary" className="h-4 px-1.5 text-[10px] tabular-nums">
              {allRoutes.length}
            </Badge>
          </TabsTrigger>
          <TabsTrigger value="pools" className="gap-1.5">
            <Layers className="size-3.5" />
            <span>{t("relays.tabs.pools")}</span>
            <Badge variant="secondary" className="h-4 px-1.5 text-[10px] tabular-nums">
              {allPools.length}
            </Badge>
          </TabsTrigger>
          <TabsTrigger value="providers" className="gap-1.5">
            <Rss className="size-3.5" />
            <span>{t("relays.tabs.providers")}</span>
            <Badge variant="secondary" className="h-4 px-1.5 text-[10px] tabular-nums">
              {allProviders.length}
            </Badge>
          </TabsTrigger>
        </TabsList>

        <TabsContent value="routes" className="mt-0 space-y-4">
          <div className="flex flex-col gap-3 sm:flex-row sm:flex-wrap sm:items-center">
            <div className="relative min-w-0 flex-1 sm:max-w-sm">
              <Search className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground" />
              <Input
                value={routeSearch}
                onChange={(e) => setRouteSearch(e.target.value)}
                placeholder={t("relays.searchRoutesPlaceholder")}
                className="pl-9 pr-8"
              />
              {routeSearch && (
                <button
                  type="button"
                  onClick={() => setRouteSearch("")}
                  aria-label={t("common.clearSearch")}
                  className="absolute top-1/2 right-2.5 -translate-y-1/2 rounded-sm p-0.5 text-muted-foreground hover:text-foreground"
                >
                  <X className="size-3.5" />
                </button>
              )}
            </div>

            {(entryNodeOptions.length > 0 || allPools.length > 0 || allProviders.length > 0) && (
              <Select value={sourceFilter} onValueChange={(v) => setSourceFilter(v ?? "all")}>
                <SelectTrigger className="w-full sm:w-48">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="all">{t("relays.allSources")}</SelectItem>
                  {entryNodeOptions.map((n) => (
                    <SelectItem key={`node:${n.id}`} value={`node:${n.id}`}>
                      {n.name}
                    </SelectItem>
                  ))}
                  {allPools.map((p) => (
                    <SelectItem key={`pool:${p.id}`} value={`pool:${p.id}`}>
                      {p.name}
                    </SelectItem>
                  ))}
                  {allProviders.map((p) => (
                    <SelectItem key={`provider:${p.id}`} value={`provider:${p.id}`}>
                      {p.name}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            )}

            <Tabs
              value={modeFilter}
              onValueChange={(v) => setModeFilter((v as typeof modeFilter) || "all")}
            >
              <TabsList size="default">
                {(
                  [
                    { key: "all", label: t("relays.filterAll"), count: allRoutes.length },
                    { key: "node", label: t("relays.modeNode"), count: nodeCount },
                    { key: "external", label: t("relays.modeExternal"), count: externalCount },
                    { key: "chain", label: t("relays.modeChain"), count: chainCount },
                  ] as const
                ).map((item) => (
                  <TabsTrigger key={item.key} value={item.key} className="gap-1 text-xs">
                    <span>{item.label}</span>
                    <span className="tabular-nums opacity-65">{item.count}</span>
                  </TabsTrigger>
                ))}
              </TabsList>
            </Tabs>
          </div>

          {routesQuery.isError ? (
            <ErrorState message={routesQuery.error.message} onRetry={() => routesQuery.refetch()} />
          ) : routesQuery.isLoading ? (
            <div className="space-y-2">
              <Skeleton className="h-12 w-full" />
              <Skeleton className="h-12 w-full" />
            </div>
          ) : !filteredRoutes.length ? (
            <EmptyState
              icon={<Waypoints className="size-5" />}
              title={hasRouteFilter ? t("relays.emptySearchTitle") : t("relays.routes.emptyTitle")}
              description={
                hasRouteFilter ? t("relays.emptySearchDesc") : t("relays.routes.emptyDesc")
              }
              action={
                !hasRouteFilter && (
                  <Button
                    size="sm"
                    onClick={() => {
                      setEditingRoute(null)
                      setRouteDialogOpen(true)
                    }}
                  >
                    <Plus className="mr-1.5 size-4" />
                    {t("relays.addRoute")}
                  </Button>
                )
              }
            />
          ) : (
            <div className="rounded-lg border border-border bg-card">
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead className="w-8 px-2" />
                    <TableHead>{t("relays.routes.colName")}</TableHead>
                    <TableHead>{t("relays.routes.colTopology")}</TableHead>
                    <TableHead>{t("relays.routes.colEndpoint")}</TableHead>
                    <TableHead>{t("relays.routes.colModePool")}</TableHead>
                    <TableHead className="w-16 text-center">{t("relays.colEnabled")}</TableHead>
                    <TableHead className="text-right">{t("relays.colActions")}</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {filteredRoutes.map((rt) => {
                    const isExt = rt.mode === "external"
                    const isChain = rt.mode === "chain"
                    const pool = rt.pool_id ? poolMap.get(rt.pool_id) : undefined
                    const provider = rt.provider_id ? providerMap.get(rt.provider_id) : undefined
                    const entryNode = rt.entry_node_id ? nodeMap.get(rt.entry_node_id) : undefined
                    const exitNode = rt.exit_node_id ? nodeMap.get(rt.exit_node_id) : undefined
                    const targetInb = rt.target_inbound_id
                      ? inboundMap.get(rt.target_inbound_id)
                      : undefined
                    const landingNode = targetInb ? nodeMap.get(targetInb.node_id) : undefined
                    const issue = getRouteIssue(rt)
                    const endpoint = formatClientEndpoint(rt)

                    return (
                      <TableRow
                        key={rt.id}
                        {...routeDrag.getRowDragProps(rt.id)}
                        className={cn(
                          routeDrag.draggingId === rt.id && "opacity-40",
                          routeDrag.overId === rt.id &&
                            routeDrag.draggingId !== rt.id &&
                            "bg-accent/50"
                        )}
                      >
                        <TableCell className="w-8 px-2">
                          <span
                            role="img"
                            aria-label={t("common.dragToReorder")}
                            className={cn(
                              "inline-flex items-center justify-center text-muted-foreground/60",
                              canDragRoutes
                                ? "cursor-grab hover:text-foreground active:cursor-grabbing"
                                : "cursor-not-allowed opacity-35"
                            )}
                          >
                            <GripVertical className="size-4" />
                          </span>
                        </TableCell>

                        <TableCell>
                          <div className="space-y-1">
                            <div className="font-medium text-foreground">{formatRouteName(rt)}</div>
                            <div className="flex flex-wrap items-center gap-1">
                              {!rt.enabled ? (
                                <Badge
                                  variant="outline"
                                  className="text-[11px] text-muted-foreground"
                                >
                                  {t("common.disabled")}
                                </Badge>
                              ) : issue ? (
                                <Badge variant="destructive" className="text-[11px] font-normal">
                                  {issue}
                                </Badge>
                              ) : (
                                <Badge
                                  variant="secondary"
                                  className="bg-success/15 text-[11px] font-normal text-success"
                                >
                                  {t("relays.statusActive")}
                                </Badge>
                              )}
                              {(rt.tags ?? []).map((tag) => (
                                <Badge
                                  key={tag}
                                  variant="outline"
                                  className="text-[10px] font-normal text-muted-foreground"
                                >
                                  {tag}
                                </Badge>
                              ))}
                            </div>
                          </div>
                        </TableCell>

                        <TableCell>
                          <div className="flex flex-wrap items-center gap-1.5 text-xs">
                            {isChain ? (
                              <span className="inline-flex items-center gap-1 font-medium text-foreground">
                                <GitBranch className="size-3 text-muted-foreground" />
                                <span>{provider?.name ?? `#${rt.provider_id ?? "-"}`}</span>
                                {rt.chain_filter ? (
                                  <span className="font-mono text-[11px] text-muted-foreground">
                                    /{rt.chain_filter}/
                                  </span>
                                ) : rt.chain_proxies?.length > 0 ? (
                                  <span className="text-[11px] text-muted-foreground tabular-nums">
                                    ({rt.chain_proxies.length})
                                  </span>
                                ) : null}
                              </span>
                            ) : (
                              <span className="inline-flex items-center gap-1 font-medium text-foreground">
                                {isExt ? <Globe className="size-3 text-muted-foreground" /> : null}
                                <span className={isExt ? "font-mono" : ""}>
                                  {isExt
                                    ? rt.entry_host || pool?.default_host || "-"
                                    : (entryNode?.name ?? `#${rt.entry_node_id}`)}
                                </span>
                                <span className="font-mono text-muted-foreground tabular-nums">
                                  :{rt.entry_port}
                                </span>
                              </span>
                            )}
                            <ArrowRight className="size-3 text-muted-foreground" />
                            {!isExt && !isChain && exitNode && (
                              <>
                                <span className="inline-flex items-center gap-0.5 font-medium text-muted-foreground">
                                  <Lock className="size-3" />
                                  {exitNode.name}
                                </span>
                                <ArrowRight className="size-3 text-muted-foreground" />
                              </>
                            )}
                            {targetInb ? (
                              <span className="text-foreground">
                                {landingNode?.name ?? `#${targetInb.node_id}`} ·{" "}
                                <span className="text-muted-foreground">
                                  {targetInb.tag || PROTOCOL_LABELS[targetInb.protocol]}
                                </span>
                              </span>
                            ) : (
                              <span className="font-mono text-muted-foreground">
                                {rt.target_addr}
                              </span>
                            )}
                          </div>
                        </TableCell>

                        <TableCell>
                          {isChain ? (
                            <span className="font-mono text-xs text-muted-foreground">
                              dialer-proxy · {rt.chain_strategy || "url-test"}
                            </span>
                          ) : (
                            <div className="flex items-center gap-1 font-mono text-xs text-foreground">
                              <span>{endpoint}</span>
                              <CopyButton value={endpoint} label={t("relays.copyEndpoint")} />
                            </div>
                          )}
                        </TableCell>

                        <TableCell>
                          <div className="flex flex-wrap items-center gap-1.5">
                            {isChain ? (
                              <>
                                <Badge variant="secondary" className="text-[11px] font-normal">
                                  {t("relays.modeChain")}
                                </Badge>
                                <Badge variant="outline" className="font-mono text-[10px]">
                                  {rt.chain_strategy || "url-test"}
                                </Badge>
                                {pool && (
                                  <Badge variant="outline" className="text-[11px] font-normal">
                                    {pool.name}
                                  </Badge>
                                )}
                              </>
                            ) : isExt ? (
                              <>
                                <Badge variant="secondary" className="text-[11px] font-normal">
                                  {t("relays.modeExternal")}
                                </Badge>
                                {pool && (
                                  <Badge variant="outline" className="text-[11px] font-normal">
                                    {pool.name}
                                  </Badge>
                                )}
                              </>
                            ) : (
                              <>
                                <Badge variant="secondary" className="text-[11px] font-normal">
                                  {exitNode ? t("relays.modeTunnel") : t("relays.modeDirect")}
                                </Badge>
                                <Badge
                                  variant="outline"
                                  className="font-mono text-[10px] uppercase"
                                >
                                  {rt.network.replace(",", "/")}
                                </Badge>
                                {rt.traffic_used > 0 && (
                                  <Tooltip>
                                    <TooltipTrigger
                                      render={
                                        <Badge
                                          variant="outline"
                                          className="font-mono text-[10px] font-normal text-muted-foreground tabular-nums"
                                        >
                                          {formatBytes(rt.traffic_used)}
                                        </Badge>
                                      }
                                    />
                                    <TooltipContent className="font-mono text-xs tabular-nums">
                                      ↑ {formatBytes(rt.upload_used)} / ↓{" "}
                                      {formatBytes(rt.download_used)}
                                    </TooltipContent>
                                  </Tooltip>
                                )}
                              </>
                            )}
                          </div>
                        </TableCell>

                        <TableCell className="text-center">
                          <Switch
                            checked={rt.enabled}
                            disabled={toggleRouteMutation.isPending}
                            onCheckedChange={(checked) =>
                              toggleRouteMutation.mutate({ id: rt.id, enabled: checked })
                            }
                            aria-label={t("relays.routes.toggleAria")}
                          />
                        </TableCell>

                        <TableCell className="text-right">
                          <div className="inline-flex items-center justify-end gap-0.5">
                            {rt.mode === "node" && rt.traffic_used > 0 && (
                              <Tooltip>
                                <TooltipTrigger
                                  render={
                                    <Button
                                      variant="ghost"
                                      size="icon-sm"
                                      disabled={resetRouteTrafficMutation.isPending}
                                      aria-label={t("relays.routes.resetTrafficAria")}
                                      onClick={() => resetRouteTrafficMutation.mutate(rt.id)}
                                    >
                                      <RotateCcw className="size-3.5" />
                                    </Button>
                                  }
                                />
                                <TooltipContent>
                                  {t("relays.routes.resetTrafficTooltip")}
                                </TooltipContent>
                              </Tooltip>
                            )}
                            <Tooltip>
                              <TooltipTrigger
                                render={
                                  <Button
                                    variant="ghost"
                                    size="icon-sm"
                                    aria-label={t("relays.routes.editAria")}
                                    onClick={() => {
                                      setEditingRoute(rt)
                                      setRouteDialogOpen(true)
                                    }}
                                  >
                                    <Pencil className="size-3.5" />
                                  </Button>
                                }
                              />
                              <TooltipContent>{t("common.edit")}</TooltipContent>
                            </Tooltip>

                            <Tooltip>
                              <TooltipTrigger
                                render={
                                  <Button
                                    variant="ghost"
                                    size="icon-sm"
                                    className="text-destructive hover:bg-destructive/10 hover:text-destructive"
                                    aria-label={t("relays.routes.deleteAria")}
                                    onClick={() => setDeletingRoute(rt)}
                                  >
                                    <Trash2 className="size-3.5" />
                                  </Button>
                                }
                              />
                              <TooltipContent>{t("common.delete")}</TooltipContent>
                            </Tooltip>
                          </div>
                        </TableCell>
                      </TableRow>
                    )
                  })}
                </TableBody>
              </Table>
            </div>
          )}
        </TabsContent>

        <TabsContent value="pools" className="mt-0 space-y-4">
          <div className="relative max-w-sm">
            <Search className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground" />
            <Input
              value={poolSearch}
              onChange={(e) => setPoolSearch(e.target.value)}
              placeholder={t("relays.searchPoolsPlaceholder")}
              className="pl-9 pr-8"
            />
            {poolSearch && (
              <button
                type="button"
                onClick={() => setPoolSearch("")}
                aria-label={t("common.clearSearch")}
                className="absolute top-1/2 right-2.5 -translate-y-1/2 rounded-sm p-0.5 text-muted-foreground hover:text-foreground"
              >
                <X className="size-3.5" />
              </button>
            )}
          </div>

          {poolsQuery.isError ? (
            <ErrorState message={poolsQuery.error.message} onRetry={() => poolsQuery.refetch()} />
          ) : poolsQuery.isLoading ? (
            <div className="space-y-2">
              <Skeleton className="h-12 w-full" />
              <Skeleton className="h-12 w-full" />
            </div>
          ) : !filteredPools.length ? (
            <EmptyState
              icon={<Layers className="size-5" />}
              title={
                poolSearch.trim() ? t("relays.emptySearchTitle") : t("relays.pools.emptyTitle")
              }
              description={
                poolSearch.trim() ? t("relays.emptySearchDesc") : t("relays.pools.emptyDesc")
              }
              action={
                !poolSearch.trim() && (
                  <Button
                    size="sm"
                    onClick={() => {
                      setEditingPool(null)
                      setPoolDialogOpen(true)
                    }}
                  >
                    <Plus className="mr-1.5 size-4" />
                    {t("relays.addPool")}
                  </Button>
                )
              }
            />
          ) : (
            <div className="rounded-lg border border-border bg-card">
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead className="w-8 px-2" />
                    <TableHead>{t("relays.pools.colName")}</TableHead>
                    <TableHead>{t("relays.pools.colHostRoutes")}</TableHead>
                    <TableHead className="w-56">{t("relays.pools.colTraffic")}</TableHead>
                    <TableHead>{t("relays.pools.colExpiry")}</TableHead>
                    <TableHead className="w-16 text-center">{t("relays.colEnabled")}</TableHead>
                    <TableHead className="text-right">{t("relays.colActions")}</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {filteredPools.map((pool) => {
                    const expired = isPoolExpired(pool)
                    const exhausted = isPoolQuotaExceeded(pool)
                    const boundCount = routeCountByPool.get(pool.id) ?? 0
                    const days = daysUntil(pool.expire_at)

                    return (
                      <TableRow
                        key={pool.id}
                        {...poolDrag.getRowDragProps(pool.id)}
                        className={cn(
                          poolDrag.draggingId === pool.id && "opacity-40",
                          poolDrag.overId === pool.id &&
                            poolDrag.draggingId !== pool.id &&
                            "bg-accent/50"
                        )}
                      >
                        <TableCell className="w-8 px-2">
                          <span
                            role="img"
                            aria-label={t("common.dragToReorder")}
                            className={cn(
                              "inline-flex items-center justify-center text-muted-foreground/60",
                              canDragPools
                                ? "cursor-grab hover:text-foreground active:cursor-grabbing"
                                : "cursor-not-allowed opacity-35"
                            )}
                          >
                            <GripVertical className="size-4" />
                          </span>
                        </TableCell>

                        <TableCell>
                          <div className="space-y-1">
                            <div className="font-medium text-foreground">{pool.name}</div>
                            <div className="flex flex-wrap items-center gap-1">
                              {!pool.enabled ? (
                                <Badge
                                  variant="outline"
                                  className="text-[11px] text-muted-foreground"
                                >
                                  {t("common.disabled")}
                                </Badge>
                              ) : expired ? (
                                <Badge variant="destructive" className="text-[11px] font-normal">
                                  {t("relays.issuePoolExpired")}
                                </Badge>
                              ) : exhausted ? (
                                <Badge variant="destructive" className="text-[11px] font-normal">
                                  {t("relays.issuePoolQuota")}
                                </Badge>
                              ) : (
                                <Badge
                                  variant="secondary"
                                  className="bg-success/15 text-[11px] font-normal text-success"
                                >
                                  {t("relays.statusActive")}
                                </Badge>
                              )}
                              {pool.remark && (
                                <span className="max-w-44 truncate text-xs text-muted-foreground">
                                  {pool.remark}
                                </span>
                              )}
                            </div>
                          </div>
                        </TableCell>

                        <TableCell>
                          <div className="space-y-1">
                            <div className="font-mono text-xs text-foreground">
                              {pool.default_host || "-"}
                            </div>
                            <div className="text-xs text-muted-foreground tabular-nums">
                              {t("relays.pools.boundRoutes", { count: boundCount })}
                            </div>
                          </div>
                        </TableCell>

                        <TableCell>
                          <div className="space-y-1">
                            <TrafficProgress
                              used={pool.traffic_used}
                              limit={pool.traffic_limit}
                              mode={trafficMode}
                            />
                            <div className="flex flex-wrap items-center gap-1.5 text-[11px] text-muted-foreground">
                              <span>
                                {pool.traffic_billing_mode &&
                                pool.traffic_billing_mode !== "bidirectional"
                                  ? t("nodes.form.trafficBillingUnidirectional")
                                  : t("nodes.form.trafficBillingBidirectional")}
                              </span>
                              <span>·</span>
                              <span className="tabular-nums">
                                {pool.traffic_multiplier > 0
                                  ? `${pool.traffic_multiplier}x`
                                  : t("relays.followNodeMultiplier")}
                              </span>
                              {pool.reset_day > 0 && (
                                <>
                                  <span>·</span>
                                  <span className="tabular-nums">
                                    {t("nodes.resetDayShort", { day: pool.reset_day })}
                                  </span>
                                </>
                              )}
                            </div>
                          </div>
                        </TableCell>

                        <TableCell>
                          {days !== null ? (
                            <span
                              className={cn(
                                "inline-flex items-center gap-1 text-xs tabular-nums",
                                days <= 0
                                  ? "font-medium text-destructive"
                                  : days <= 7
                                    ? "font-medium text-warning"
                                    : "text-muted-foreground"
                              )}
                            >
                              {pool.auto_renew && (
                                <RefreshCw className="size-3 shrink-0 opacity-75" />
                              )}
                              {days <= 0 ? t("nodes.expired") : t("nodes.daysLeft", { days })}
                            </span>
                          ) : (
                            <span className="text-xs text-muted-foreground">-</span>
                          )}
                        </TableCell>

                        <TableCell className="text-center">
                          <Switch
                            checked={pool.enabled}
                            disabled={togglePoolMutation.isPending}
                            onCheckedChange={(checked) =>
                              togglePoolMutation.mutate({ id: pool.id, enabled: checked })
                            }
                            aria-label={t("relays.pools.toggleAria")}
                          />
                        </TableCell>

                        <TableCell className="text-right">
                          <div className="inline-flex items-center justify-end gap-0.5">
                            <Tooltip>
                              <TooltipTrigger
                                render={
                                  <Button
                                    variant="ghost"
                                    size="icon-sm"
                                    aria-label={t("relays.pools.resetTrafficAria")}
                                    onClick={() => setResettingPool(pool)}
                                  >
                                    <RotateCcw className="size-3.5" />
                                  </Button>
                                }
                              />
                              <TooltipContent>{t("relays.pools.resetTraffic")}</TooltipContent>
                            </Tooltip>

                            <Tooltip>
                              <TooltipTrigger
                                render={
                                  <Button
                                    variant="ghost"
                                    size="icon-sm"
                                    aria-label={t("relays.pools.editAria")}
                                    onClick={() => {
                                      setEditingPool(pool)
                                      setPoolDialogOpen(true)
                                    }}
                                  >
                                    <Pencil className="size-3.5" />
                                  </Button>
                                }
                              />
                              <TooltipContent>{t("common.edit")}</TooltipContent>
                            </Tooltip>

                            <Tooltip>
                              <TooltipTrigger
                                render={
                                  <Button
                                    variant="ghost"
                                    size="icon-sm"
                                    className="text-destructive hover:bg-destructive/10 hover:text-destructive"
                                    aria-label={t("relays.pools.deleteAria")}
                                    onClick={() => setDeletingPool(pool)}
                                  >
                                    <Trash2 className="size-3.5" />
                                  </Button>
                                }
                              />
                              <TooltipContent>{t("common.delete")}</TooltipContent>
                            </Tooltip>
                          </div>
                        </TableCell>
                      </TableRow>
                    )
                  })}
                </TableBody>
              </Table>
            </div>
          )}
        </TabsContent>

        <TabsContent value="providers" className="mt-0 space-y-4">
          <div className="relative max-w-sm">
            <Search className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground" />
            <Input
              value={providerSearch}
              onChange={(e) => setProviderSearch(e.target.value)}
              placeholder={t("relays.searchProvidersPlaceholder")}
              className="pl-9 pr-8"
            />
            {providerSearch && (
              <button
                type="button"
                onClick={() => setProviderSearch("")}
                aria-label={t("common.clearSearch")}
                className="absolute top-1/2 right-2.5 -translate-y-1/2 rounded-sm p-0.5 text-muted-foreground hover:text-foreground"
              >
                <X className="size-3.5" />
              </button>
            )}
          </div>

          {providersQuery.isError ? (
            <ErrorState
              message={providersQuery.error.message}
              onRetry={() => providersQuery.refetch()}
            />
          ) : providersQuery.isLoading ? (
            <div className="space-y-2">
              <Skeleton className="h-12 w-full" />
              <Skeleton className="h-12 w-full" />
            </div>
          ) : !filteredProviders.length ? (
            <EmptyState
              icon={<Rss className="size-5" />}
              title={
                providerSearch.trim()
                  ? t("relays.emptySearchTitle")
                  : t("relays.providers.emptyTitle")
              }
              description={
                providerSearch.trim()
                  ? t("relays.emptySearchDesc")
                  : t("relays.providers.emptyDesc")
              }
              action={
                !providerSearch.trim() && (
                  <Button
                    size="sm"
                    onClick={() => {
                      setEditingProvider(null)
                      setProviderDialogOpen(true)
                    }}
                  >
                    <Plus className="mr-1.5 size-4" />
                    {t("relays.addProvider")}
                  </Button>
                )
              }
            />
          ) : (
            <div className="rounded-lg border border-border bg-card">
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead className="w-8 px-2" />
                    <TableHead>{t("relays.providers.colName")}</TableHead>
                    <TableHead>{t("relays.providers.colSource")}</TableHead>
                    <TableHead className="w-52">{t("relays.providers.colTraffic")}</TableHead>
                    <TableHead>{t("relays.providers.colSyncExpiry")}</TableHead>
                    <TableHead className="w-16 text-center">{t("relays.colEnabled")}</TableHead>
                    <TableHead className="text-right">{t("relays.colActions")}</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {filteredProviders.map((prov) => {
                    const expired = isProviderExpired(prov)
                    const exhausted = isProviderQuotaExceeded(prov)
                    const usedTraffic = prov.traffic_upload + prov.traffic_download
                    const boundCount = routeCountByProvider.get(prov.id) ?? 0
                    const days = daysUntil(prov.expire_at)
                    const isSyncing =
                      syncProviderMutation.isPending && syncingProviderId === prov.id

                    return (
                      <TableRow
                        key={prov.id}
                        {...providerDrag.getRowDragProps(prov.id)}
                        className={cn(
                          providerDrag.draggingId === prov.id && "opacity-40",
                          providerDrag.overId === prov.id &&
                            providerDrag.draggingId !== prov.id &&
                            "bg-accent/50"
                        )}
                      >
                        <TableCell className="w-8 px-2">
                          <span
                            role="img"
                            aria-label={t("common.dragToReorder")}
                            className={cn(
                              "inline-flex items-center justify-center text-muted-foreground/60",
                              canDragProviders
                                ? "cursor-grab hover:text-foreground active:cursor-grabbing"
                                : "cursor-not-allowed opacity-35"
                            )}
                          >
                            <GripVertical className="size-4" />
                          </span>
                        </TableCell>

                        <TableCell>
                          <div className="space-y-1">
                            <div className="font-medium text-foreground">{prov.name}</div>
                            <div className="flex flex-wrap items-center gap-1">
                              {!prov.enabled ? (
                                <Badge
                                  variant="outline"
                                  className="text-[11px] text-muted-foreground"
                                >
                                  {t("common.disabled")}
                                </Badge>
                              ) : expired ? (
                                <Badge variant="destructive" className="text-[11px] font-normal">
                                  {t("relays.issueProviderExpired")}
                                </Badge>
                              ) : exhausted ? (
                                <Badge variant="destructive" className="text-[11px] font-normal">
                                  {t("relays.issueProviderQuota")}
                                </Badge>
                              ) : prov.last_error ? (
                                <Tooltip>
                                  <TooltipTrigger
                                    render={
                                      <Badge
                                        variant="destructive"
                                        className="cursor-default text-[11px] font-normal"
                                      >
                                        {t("relays.providers.syncFailed")}
                                      </Badge>
                                    }
                                  />
                                  <TooltipContent className="max-w-xs break-all">
                                    {prov.last_error}
                                  </TooltipContent>
                                </Tooltip>
                              ) : (
                                <Badge
                                  variant="secondary"
                                  className="bg-success/15 text-[11px] font-normal text-success"
                                >
                                  {t("relays.statusActive")}
                                </Badge>
                              )}
                              {prov.remark && (
                                <span className="max-w-44 truncate text-xs text-muted-foreground">
                                  {prov.remark}
                                </span>
                              )}
                            </div>
                          </div>
                        </TableCell>

                        <TableCell>
                          <div className="space-y-1">
                            <div className="flex flex-wrap items-center gap-1.5">
                              <Badge variant="outline" className="text-[11px] font-normal">
                                {prov.source_type === "subscription"
                                  ? t("relays.providers.sourceSub")
                                  : t("relays.providers.sourceYAML")}
                              </Badge>
                              <button
                                type="button"
                                aria-label={t("relays.providers.previewAria")}
                                onClick={() => setPreviewProviderId(prov.id)}
                                className="text-xs text-foreground underline-offset-2 tabular-nums hover:underline"
                              >
                                {t("relays.providers.proxyCount", { count: prov.proxy_count })}
                              </button>
                            </div>
                            <div className="text-xs text-muted-foreground tabular-nums">
                              {t("relays.pools.boundRoutes", { count: boundCount })}
                            </div>
                          </div>
                        </TableCell>

                        <TableCell>
                          {prov.traffic_total > 0 ? (
                            <TrafficProgress
                              used={usedTraffic}
                              limit={prov.traffic_total}
                              mode={trafficMode}
                            />
                          ) : usedTraffic > 0 ? (
                            <span className="text-xs text-muted-foreground tabular-nums">
                              {formatBytes(usedTraffic)}
                            </span>
                          ) : (
                            <span className="text-xs text-muted-foreground">-</span>
                          )}
                        </TableCell>

                        <TableCell>
                          <div className="space-y-1 text-xs">
                            <div className="text-muted-foreground tabular-nums">
                              {prov.last_sync_at ? formatDateTime(prov.last_sync_at) : "-"}
                            </div>
                            {days !== null && (
                              <div
                                className={cn(
                                  "tabular-nums",
                                  days <= 0
                                    ? "font-medium text-destructive"
                                    : days <= 7
                                      ? "font-medium text-warning"
                                      : "text-muted-foreground"
                                )}
                              >
                                {days <= 0 ? t("nodes.expired") : t("nodes.daysLeft", { days })}
                              </div>
                            )}
                          </div>
                        </TableCell>

                        <TableCell className="text-center">
                          <Switch
                            checked={prov.enabled}
                            disabled={toggleProviderMutation.isPending}
                            onCheckedChange={(checked) =>
                              toggleProviderMutation.mutate({ id: prov.id, enabled: checked })
                            }
                            aria-label={t("relays.providers.toggleAria")}
                          />
                        </TableCell>

                        <TableCell className="text-right">
                          <div className="inline-flex items-center justify-end gap-0.5">
                            <Tooltip>
                              <TooltipTrigger
                                render={
                                  <Button
                                    variant="ghost"
                                    size="icon-sm"
                                    disabled={isSyncing}
                                    aria-label={t("relays.providers.syncAria")}
                                    onClick={() => syncProviderMutation.mutate(prov.id)}
                                  >
                                    <RefreshCw
                                      className={cn("size-3.5", isSyncing && "animate-spin")}
                                    />
                                  </Button>
                                }
                              />
                              <TooltipContent>{t("relays.providers.sync")}</TooltipContent>
                            </Tooltip>

                            <Tooltip>
                              <TooltipTrigger
                                render={
                                  <Button
                                    variant="ghost"
                                    size="icon-sm"
                                    aria-label={t("relays.providers.previewAria")}
                                    onClick={() => setPreviewProviderId(prov.id)}
                                  >
                                    <Eye className="size-3.5" />
                                  </Button>
                                }
                              />
                              <TooltipContent>{t("relays.providers.preview")}</TooltipContent>
                            </Tooltip>

                            <Tooltip>
                              <TooltipTrigger
                                render={
                                  <Button
                                    variant="ghost"
                                    size="icon-sm"
                                    aria-label={t("relays.providers.editAria")}
                                    onClick={() => {
                                      setEditingProvider(prov)
                                      setProviderDialogOpen(true)
                                    }}
                                  >
                                    <Pencil className="size-3.5" />
                                  </Button>
                                }
                              />
                              <TooltipContent>{t("common.edit")}</TooltipContent>
                            </Tooltip>

                            <Tooltip>
                              <TooltipTrigger
                                render={
                                  <Button
                                    variant="ghost"
                                    size="icon-sm"
                                    className="text-destructive hover:bg-destructive/10 hover:text-destructive"
                                    aria-label={t("relays.providers.deleteAria")}
                                    onClick={() => setDeletingProvider(prov)}
                                  >
                                    <Trash2 className="size-3.5" />
                                  </Button>
                                }
                              />
                              <TooltipContent>{t("common.delete")}</TooltipContent>
                            </Tooltip>
                          </div>
                        </TableCell>
                      </TableRow>
                    )
                  })}
                </TableBody>
              </Table>
            </div>
          )}
        </TabsContent>
      </Tabs>

      {routeDialogOpen && (
        <Suspense fallback={null}>
          <RelayRouteDialog
            open={routeDialogOpen}
            onOpenChange={(o) => {
              setRouteDialogOpen(o)
              if (!o) setEditingRoute(null)
            }}
            route={editingRoute}
          />
        </Suspense>
      )}

      {poolDialogOpen && (
        <Suspense fallback={null}>
          <RelayPoolDialog
            open={poolDialogOpen}
            onOpenChange={(o) => {
              setPoolDialogOpen(o)
              if (!o) setEditingPool(null)
            }}
            pool={editingPool}
          />
        </Suspense>
      )}

      {providerDialogOpen && (
        <Suspense fallback={null}>
          <RelayProviderDialog
            open={providerDialogOpen}
            onOpenChange={(o) => {
              setProviderDialogOpen(o)
              if (!o) setEditingProvider(null)
            }}
            provider={editingProvider}
          />
        </Suspense>
      )}

      {Boolean(previewProvider) && (
        <Suspense fallback={null}>
          <RelayProviderProxiesDialog
            open={Boolean(previewProvider)}
            onOpenChange={(o) => {
              if (!o) setPreviewProviderId(null)
            }}
            provider={previewProvider}
            syncing={syncProviderMutation.isPending && syncingProviderId === previewProvider?.id}
            onSync={() => {
              if (previewProvider) {
                syncProviderMutation.mutate(previewProvider.id)
              }
            }}
          />
        </Suspense>
      )}

      <ConfirmDeleteDialog
        open={Boolean(deletingRoute)}
        onOpenChange={(o) => !o && setDeletingRoute(null)}
        title={t("relays.routes.deleteTitle")}
        description={t("relays.routes.deleteDesc", {
          name: deletingRoute ? formatRouteName(deletingRoute) : "",
        })}
        loading={deleteRouteMutation.isPending}
        onConfirm={() => deletingRoute && deleteRouteMutation.mutate(deletingRoute.id)}
      />

      <ConfirmDeleteDialog
        open={Boolean(deletingPool)}
        onOpenChange={(o) => !o && setDeletingPool(null)}
        title={t("relays.pools.deleteTitle")}
        description={t("relays.pools.deleteDesc", {
          name: deletingPool?.name ?? "",
        })}
        loading={deletePoolMutation.isPending}
        onConfirm={() => deletingPool && deletePoolMutation.mutate(deletingPool.id)}
      />

      <ConfirmDeleteDialog
        open={Boolean(deletingProvider)}
        onOpenChange={(o) => !o && setDeletingProvider(null)}
        title={t("relays.providers.deleteTitle")}
        description={t("relays.providers.deleteDesc", {
          name: deletingProvider?.name ?? "",
        })}
        loading={deleteProviderMutation.isPending}
        onConfirm={() => deletingProvider && deleteProviderMutation.mutate(deletingProvider.id)}
      />

      <ConfirmActionDialog
        open={Boolean(resettingPool)}
        onOpenChange={(o) => !o && setResettingPool(null)}
        title={t("relays.pools.resetTrafficTitle")}
        description={t("relays.pools.resetTrafficDesc", {
          name: resettingPool?.name ?? "",
        })}
        confirmLabel={t("relays.pools.resetTraffic")}
        loading={resetPoolTrafficMutation.isPending}
        onConfirm={() => resettingPool && resetPoolTrafficMutation.mutate(resettingPool.id)}
      />
    </div>
  )
}
