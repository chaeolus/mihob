import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import {
  ArrowRight,
  GitBranch,
  Globe,
  GripVertical,
  Lock,
  Pencil,
  Plus,
  RotateCcw,
  Search,
  Trash2,
  Waypoints,
  X,
} from "lucide-react"
import { lazy, Suspense, useEffect, useMemo, useState } from "react"
import { useTranslation } from "react-i18next"
import { toast } from "sonner"
import {
  ConfirmDeleteDialog,
  CopyButton,
  EmptyState,
  ErrorState,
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
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip"
import { api, queryKeys } from "@/lib/api"
import { formatBytes } from "@/lib/format"
import { type Node, PROTOCOL_LABELS, type RelayRoute, type RelayRouteMode } from "@/lib/types"
import { useDragReorder } from "@/lib/useDragReorder"
import { cn } from "@/lib/utils"
import {
  isNodeQuotaExceeded,
  isPoolExpired,
  isPoolQuotaExceeded,
  isProviderExpired,
  isProviderQuotaExceeded,
} from "./relayStatus"

const RelayRouteDialog = lazy(() =>
  import("./RelayRouteDialog").then((m) => ({ default: m.RelayRouteDialog }))
)

type ModeFilter = "all" | RelayRouteMode

export function RelayRoutesTab({
  pendingCreate,
  onConsumeCreate,
}: {
  pendingCreate: boolean
  onConsumeCreate: () => void
}) {
  const { t } = useTranslation()
  const qc = useQueryClient()

  const [routeSearch, setRouteSearch] = useState("")
  const [modeFilter, setModeFilter] = useState<ModeFilter>("all")
  const [sourceFilter, setSourceFilter] = useState<string>("all")
  const [routeDialogOpen, setRouteDialogOpen] = useState(false)
  const [editingRoute, setEditingRoute] = useState<RelayRoute | null>(null)
  const [deletingRoute, setDeletingRoute] = useState<RelayRoute | null>(null)

  useEffect(() => {
    if (!pendingCreate) return
    onConsumeCreate()
    setEditingRoute(null)
    setRouteDialogOpen(true)
  }, [pendingCreate, onConsumeCreate])

  const routesQuery = useQuery({
    queryKey: queryKeys.relayRoutes,
    queryFn: api.listRelayRoutes,
    refetchInterval: 15_000,
  })
  const poolsQuery = useQuery({
    queryKey: queryKeys.relayPools,
    queryFn: api.listRelayPools,
  })
  const providersQuery = useQuery({
    queryKey: queryKeys.relayProviders,
    queryFn: api.listRelayProviders,
  })
  const nodesQuery = useQuery({
    queryKey: queryKeys.nodes,
    queryFn: api.listNodes,
    refetchInterval: 15_000,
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

  const allRoutes = routesQuery.data ?? []
  const allPools = poolsQuery.data ?? []
  const allProviders = providersQuery.data ?? []
  const nodes = nodesQuery.data ?? []
  const allInbounds = inboundsQuery.data ?? []

  const nodeMap = useMemo(() => new Map(nodes.map((n) => [n.id, n])), [nodes])
  const poolMap = useMemo(() => new Map(allPools.map((p) => [p.id, p])), [allPools])
  const providerMap = useMemo(() => new Map(allProviders.map((p) => [p.id, p])), [allProviders])
  const inboundMap = useMemo(() => new Map(allInbounds.map((i) => [i.id, i])), [allInbounds])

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

  const canDragRoutes = !hasRouteFilter && allRoutes.length > 1

  const routeDrag = useDragReorder({
    items: filteredRoutes,
    enabled: canDragRoutes,
    onReorder: (nextItems, nextIds) => {
      qc.setQueryData<RelayRoute[]>(queryKeys.relayRoutes, nextItems)
      reorderRoutesMutation.mutate(nextIds)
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
    <>
      <div className="space-y-4">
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
                              <Badge variant="outline" className="font-mono text-[10px] uppercase">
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
      </div>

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
    </>
  )
}
