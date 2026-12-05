import { useMemo, useState } from "react"
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { useTranslation } from "react-i18next"
import {
  ArrowRight,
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
import { daysUntil } from "@/lib/format"
import { useNodeTrafficDisplayMode } from "@/lib/trafficDisplay"
import { PROTOCOL_LABELS, type Inbound, type Node, type Relay } from "@/lib/types"
import { useDragReorder } from "@/lib/useDragReorder"
import { cn } from "@/lib/utils"
import { RelayFormDialog } from "./relays/RelayFormDialog"

type EntryTypeFilter = "all" | "managed" | "external"

function isNodeQuotaExceeded(n?: Node): boolean {
  return Boolean(n && n.traffic_limit > 0 && n.traffic_used >= n.traffic_limit)
}

function isRelayQuotaExceeded(r: Relay): boolean {
  return r.entry_type === "external" && r.traffic_limit > 0 && r.traffic_used >= r.traffic_limit
}

function isRelayExpired(r: Relay): boolean {
  if (r.entry_type !== "external" || !r.expire_at) return false
  const days = daysUntil(r.expire_at)
  return days !== null && days <= 0
}

export function RelaysPage() {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const [trafficMode, setTrafficMode] = useNodeTrafficDisplayMode()
  const [search, setSearch] = useState("")
  const [typeFilter, setTypeFilter] = useState<EntryTypeFilter>("all")
  const [entryFilter, setEntryFilter] = useState<string>("all")
  const [formOpen, setFormOpen] = useState(false)
  const [editingRelay, setEditingRelay] = useState<Relay | null>(null)
  const [deletingRelay, setDeletingRelay] = useState<Relay | null>(null)
  const [resettingRelay, setResettingRelay] = useState<Relay | null>(null)

  const relaysQuery = useQuery({
    queryKey: queryKeys.relays,
    queryFn: api.listRelays,
    refetchInterval: 10_000,
  })
  const nodesQuery = useQuery({
    queryKey: queryKeys.nodes,
    queryFn: api.listNodes,
    refetchInterval: 10_000,
  })
  const inboundsQuery = useQuery({
    queryKey: queryKeys.allInbounds,
    queryFn: api.listAllInbounds,
  })

  const toggleMutation = useMutation({
    mutationFn: ({ id, enabled }: { id: number; enabled: boolean }) =>
      api.setRelayEnabled(id, enabled),
    onSuccess: (updated) => {
      qc.setQueryData<Relay[]>(queryKeys.relays, (prev) =>
        prev?.map((r) => (r.id === updated.id ? updated : r))
      )
      qc.invalidateQueries({ queryKey: queryKeys.relays })
      qc.invalidateQueries({ queryKey: queryKeys.nodes })
      toast.success(updated.enabled ? t("relays.toastEnabled") : t("relays.toastDisabled"))
    },
    onError: (err: Error) => toast.error(err.message),
  })

  const resetTrafficMutation = useMutation({
    mutationFn: (id: number) => api.resetRelayTraffic(id),
    onSuccess: (updated) => {
      qc.setQueryData<Relay[]>(queryKeys.relays, (prev) =>
        prev?.map((r) => (r.id === updated.id ? updated : r))
      )
      qc.invalidateQueries({ queryKey: queryKeys.relays })
      toast.success(t("relays.toastTrafficReset"))
      setResettingRelay(null)
    },
    onError: (err: Error) => toast.error(err.message),
  })

  const deleteMutation = useMutation({
    mutationFn: (id: number) => api.deleteRelay(id),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: queryKeys.relays })
      qc.invalidateQueries({ queryKey: queryKeys.nodes })
      toast.success(t("relays.toastDeleted"))
      setDeletingRelay(null)
    },
    onError: (err: Error) => toast.error(err.message),
  })

  const reorderMutation = useMutation({
    mutationFn: (ids: number[]) => api.reorderRelays(ids),
    onError: () => {
      qc.invalidateQueries({ queryKey: queryKeys.relays })
      toast.error(t("common.reorderFailed"))
    },
  })

  const allRelays = relaysQuery.data ?? []
  const allNodes = nodesQuery.data ?? []
  const allInbounds = inboundsQuery.data ?? []

  const nodeMap = useMemo(() => {
    const m = new Map<number, Node>()
    for (const n of allNodes) m.set(n.id, n)
    return m
  }, [allNodes])

  const inboundMap = useMemo(() => {
    const m = new Map<number, Inbound>()
    for (const inb of allInbounds) m.set(inb.id, inb)
    return m
  }, [allInbounds])

  const externalByInboundCount = useMemo(() => {
    const m = new Map<number, number>()
    for (const r of allRelays) {
      if (r.entry_type === "external" && r.target_inbound_id) {
        m.set(r.target_inbound_id, (m.get(r.target_inbound_id) ?? 0) + 1)
      }
    }
    return m
  }, [allRelays])

  const managedCount = allRelays.filter((r) => r.entry_type !== "external").length
  const externalCount = allRelays.length - managedCount

  const filtered = useMemo(() => {
    const q = search.trim().toLowerCase()
    return allRelays.filter((r) => {
      const isExt = r.entry_type === "external"
      if (typeFilter === "managed" && isExt) return false
      if (typeFilter === "external" && !isExt) return false
      if (entryFilter !== "all" && String(r.entry_node_id ?? "") !== entryFilter) return false
      if (!q) return true

      const entry = r.entry_node_id ? nodeMap.get(r.entry_node_id) : undefined
      const exit = r.exit_node_id ? nodeMap.get(r.exit_node_id) : undefined
      const targetInb = r.target_inbound_id ? inboundMap.get(r.target_inbound_id) : undefined
      const landing = targetInb ? nodeMap.get(targetInb.node_id) : undefined

      return [
        r.name,
        r.entry_host,
        r.share_host,
        r.target_addr,
        r.remark,
        String(r.entry_port),
        entry?.name,
        entry?.host,
        exit?.name,
        targetInb?.name,
        landing?.name,
      ]
        .filter(Boolean)
        .some((v) => String(v).toLowerCase().includes(q))
    })
  }, [allRelays, typeFilter, entryFilter, search, nodeMap, inboundMap])

  const hasActiveFilter = Boolean(search.trim()) || typeFilter !== "all" || entryFilter !== "all"
  const canDrag = !hasActiveFilter && allRelays.length > 1

  const { draggingId, overId, getRowDragProps } = useDragReorder({
    items: filtered,
    enabled: canDrag,
    onReorder: (nextItems, nextIds) => {
      qc.setQueryData<Relay[]>(queryKeys.relays, nextItems)
      reorderMutation.mutate(nextIds)
    },
  })

  const getHealthIssue = (r: Relay): string | null => {
    if (r.entry_type === "external") {
      if (isRelayExpired(r)) return t("relays.issueExpired")
      if (isRelayQuotaExceeded(r)) return t("relays.issueQuota")
      if (!r.target_inbound_id) return t("relays.issueTargetDisabled")
      const inb = inboundMap.get(r.target_inbound_id)
      if (!inb?.enabled) return t("relays.issueTargetDisabled")
      const landing = nodeMap.get(inb.node_id)
      if (!landing?.enabled || isNodeQuotaExceeded(landing)) {
        return t("relays.issueTargetUnavailable")
      }
      if ((externalByInboundCount.get(inb.id) ?? 0) > 1) {
        return t("relays.issueSharedInbound")
      }
      return null
    }

    const entry = r.entry_node_id ? nodeMap.get(r.entry_node_id) : undefined
    if (!entry) return t("relays.issueEntryMissing")
    if (!entry.enabled) return t("relays.issueEntryDisabled")
    if (isNodeQuotaExceeded(entry)) return t("relays.issueEntryQuota")
    if (!entry.online) return t("relays.issueEntryOffline")

    if (r.exit_node_id) {
      const exit = nodeMap.get(r.exit_node_id)
      if (!exit) return t("relays.issueExitMissing")
      if (!exit.enabled || isNodeQuotaExceeded(exit)) return t("relays.issueExitUnavailable")
    }
    if (r.target_inbound_id) {
      const inb = inboundMap.get(r.target_inbound_id)
      if (!inb?.enabled) return t("relays.issueTargetDisabled")
      const landing = nodeMap.get(inb.node_id)
      if (!landing?.enabled || isNodeQuotaExceeded(landing)) {
        return t("relays.issueTargetUnavailable")
      }
    }
    return null
  }

  const formatDisplayName = (r: Relay) => {
    if (r.name.trim()) return r.name.trim()
    const entryLabel =
      r.entry_type === "external"
        ? r.entry_host || t("relays.modeExternal")
        : (r.entry_node_id ? nodeMap.get(r.entry_node_id)?.name : "") || `#${r.entry_node_id ?? ""}`
    if (r.target_inbound_id) {
      const inb = inboundMap.get(r.target_inbound_id)
      const landing = inb ? nodeMap.get(inb.node_id) : undefined
      if (landing && inb) {
        return `${entryLabel} → ${landing.name} · ${inb.tag || PROTOCOL_LABELS[inb.protocol]}`
      }
    }
    return `${entryLabel} → ${r.target_addr}`
  }

  return (
    <div className="space-y-6">
      <PageHeader
        title={t("relays.title")}
        description={t("relays.description")}
        actions={
          <Button
            size="sm"
            onClick={() => {
              setEditingRelay(null)
              setFormOpen(true)
            }}
          >
            <Plus className="mr-1.5 size-4" />
            {t("relays.addRelay")}
          </Button>
        }
      />

      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex flex-wrap items-center gap-2">
          <div className="relative w-full sm:w-64">
            <Search className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground" />
            <Input
              placeholder={t("relays.searchPlaceholder")}
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              className="pr-8 pl-9"
            />
            {search && (
              <Button
                type="button"
                variant="ghost"
                size="icon"
                className="absolute top-1/2 right-1 size-7 -translate-y-1/2 text-muted-foreground hover:text-foreground"
                onClick={() => setSearch("")}
                aria-label={t("common.clearSearch")}
              >
                <X className="size-3.5" />
              </Button>
            )}
          </div>

          <Select value={entryFilter} onValueChange={(v) => setEntryFilter(v || "all")}>
            <SelectTrigger className="w-44">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="all">{t("relays.allEntryNodes")}</SelectItem>
              {allNodes.map((n) => (
                <SelectItem key={n.id} value={String(n.id)}>
                  {n.name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <TrafficModeToggle value={trafficMode} onChange={setTrafficMode} />
          <Tabs
            value={typeFilter}
            onValueChange={(v) => setTypeFilter((v as EntryTypeFilter) || "all")}
          >
            <TabsList size="sm">
              {(
                [
                  { key: "all", label: t("relays.filterAll"), count: allRelays.length },
                  { key: "managed", label: t("relays.filterManaged"), count: managedCount },
                  { key: "external", label: t("relays.filterExternalType"), count: externalCount },
                ] as const
              ).map((item) => (
                <TabsTrigger key={item.key} value={item.key} className="gap-1.5">
                  <span>{item.label}</span>
                  <span className="font-mono text-[11px] opacity-70 tabular-nums">
                    {item.count}
                  </span>
                </TabsTrigger>
              ))}
            </TabsList>
          </Tabs>
        </div>
      </div>

      {relaysQuery.isError ? (
        <ErrorState message={relaysQuery.error.message} onRetry={() => relaysQuery.refetch()} />
      ) : relaysQuery.isLoading ? (
        <div className="space-y-2.5">
          <Skeleton className="h-14 w-full" />
          <Skeleton className="h-14 w-full" />
          <Skeleton className="h-14 w-full" />
        </div>
      ) : !filtered.length ? (
        <EmptyState
          icon={<Waypoints className="size-5" />}
          title={hasActiveFilter ? t("relays.emptySearchTitle") : t("relays.emptyTitle")}
          description={hasActiveFilter ? t("relays.emptySearchDesc") : t("relays.emptyDesc")}
          action={
            !hasActiveFilter && (
              <Button
                size="sm"
                onClick={() => {
                  setEditingRelay(null)
                  setFormOpen(true)
                }}
              >
                <Plus className="mr-1.5 size-4" />
                {t("relays.createFirst")}
              </Button>
            )
          }
        />
      ) : (
        <div className="overflow-x-auto rounded-lg border border-border bg-card shadow-xs">
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead className="w-8 px-2" />
                <TableHead>{t("relays.colName")}</TableHead>
                <TableHead>{t("relays.colTopology")}</TableHead>
                <TableHead>{t("relays.colClientAddr")}</TableHead>
                <TableHead className="w-48">{t("relays.colTraffic")}</TableHead>
                <TableHead>{t("relays.colMode")}</TableHead>
                <TableHead className="w-16 text-center">{t("relays.colEnabled")}</TableHead>
                <TableHead className="text-right">{t("relays.colActions")}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {filtered.map((r) => {
                const isExt = r.entry_type === "external"
                const entry = r.entry_node_id ? nodeMap.get(r.entry_node_id) : undefined
                const exit = r.exit_node_id ? nodeMap.get(r.exit_node_id) : undefined
                const targetInb = r.target_inbound_id
                  ? inboundMap.get(r.target_inbound_id)
                  : undefined
                const landing = targetInb ? nodeMap.get(targetInb.node_id) : undefined
                const clientHost =
                  r.share_host.trim() || (isExt ? r.entry_host.trim() : entry?.host || "")
                const clientEndpoint = clientHost
                  ? `${clientHost}:${r.entry_port}`
                  : `:${r.entry_port}`
                const issue = r.enabled ? getHealthIssue(r) : null
                const expDays = isExt ? daysUntil(r.expire_at) : null

                return (
                  <TableRow
                    key={r.id}
                    {...getRowDragProps(r.id)}
                    className={cn(
                      draggingId === r.id && "opacity-40",
                      overId === r.id &&
                        draggingId !== r.id &&
                        "bg-accent/50 ring-1 ring-inset ring-primary/40"
                    )}
                  >
                    <TableCell className="w-8 px-2">
                      <Tooltip>
                        <TooltipTrigger
                          render={
                            <span
                              role="img"
                              className={cn(
                                "inline-flex items-center justify-center text-muted-foreground/60",
                                canDrag
                                  ? "cursor-grab hover:text-foreground active:cursor-grabbing"
                                  : "cursor-not-allowed opacity-40"
                              )}
                              aria-label={t("common.dragToReorder")}
                            >
                              <GripVertical className="size-4" />
                            </span>
                          }
                        />
                        <TooltipContent>
                          {canDrag ? t("common.dragToReorder") : t("common.dragDisabledFiltered")}
                        </TooltipContent>
                      </Tooltip>
                    </TableCell>

                    <TableCell>
                      <div className="flex flex-col gap-1">
                        <span className="font-medium text-foreground">{formatDisplayName(r)}</span>
                        <div className="flex flex-wrap items-center gap-1.5">
                          {!r.enabled ? (
                            <Badge
                              variant="outline"
                              className="px-1.5 py-0 text-[11px] text-muted-foreground"
                            >
                              {t("common.disabled")}
                            </Badge>
                          ) : issue ? (
                            <Badge
                              variant="outline"
                              className="border-warning/40 bg-warning/10 px-1.5 py-0 text-[11px] text-warning"
                            >
                              {issue}
                            </Badge>
                          ) : (
                            <Badge
                              variant="outline"
                              className="border-success/40 bg-success/10 px-1.5 py-0 text-[11px] text-success"
                            >
                              {t("relays.statusActive")}
                            </Badge>
                          )}
                        </div>
                      </div>
                    </TableCell>

                    <TableCell>
                      <div className="flex flex-wrap items-center gap-1.5 text-xs">
                        <span className="inline-flex items-center gap-1.5 font-medium text-foreground">
                          {isExt ? (
                            <>
                              <Globe className="size-3 shrink-0 text-muted-foreground" />
                              <span className="font-mono">{r.entry_host}</span>
                            </>
                          ) : (
                            <>
                              <span
                                className={cn(
                                  "size-2 shrink-0 rounded-full",
                                  entry?.online ? "bg-success" : "bg-muted-foreground/40"
                                )}
                              />
                              <span>{entry?.name || `#${r.entry_node_id}`}</span>
                            </>
                          )}
                          <span className="font-mono text-muted-foreground tabular-nums">
                            :{r.entry_port}
                          </span>
                        </span>

                        <ArrowRight className="size-3.5 shrink-0 text-muted-foreground" />

                        {!isExt && exit && (
                          <>
                            <span className="inline-flex items-center gap-1 rounded bg-muted px-1.5 py-0.5 text-[11px] text-foreground">
                              <Lock className="size-3 text-muted-foreground" />
                              {exit.name}
                            </span>
                            <ArrowRight className="size-3.5 shrink-0 text-muted-foreground" />
                          </>
                        )}

                        {r.target_inbound_id ? (
                          targetInb && landing ? (
                            <span className="inline-flex items-center gap-1.5 text-foreground">
                              <span className="font-medium">{landing.name}</span>
                              <span className="text-muted-foreground">·</span>
                              <span>{targetInb.name}</span>
                              <Badge
                                variant="secondary"
                                className="px-1.5 py-0 font-mono text-[10px]"
                              >
                                {PROTOCOL_LABELS[targetInb.protocol]}
                              </Badge>
                            </span>
                          ) : (
                            <span className="text-muted-foreground">#{r.target_inbound_id}</span>
                          )
                        ) : (
                          <span className="font-mono text-foreground">{r.target_addr}</span>
                        )}
                      </div>
                    </TableCell>

                    <TableCell>
                      <div className="flex items-center gap-1">
                        <span className="font-mono text-xs text-foreground tabular-nums">
                          {clientEndpoint}
                        </span>
                        <CopyButton value={clientEndpoint} label={t("relays.copyEndpoint")} />
                      </div>
                    </TableCell>

                    <TableCell>
                      {isExt ? (
                        <div className="space-y-1">
                          <TrafficProgress
                            used={r.traffic_used}
                            limit={r.traffic_limit}
                            mode={trafficMode}
                          />
                          <div className="flex flex-wrap items-center gap-1.5 text-[11px] text-muted-foreground tabular-nums">
                            <span>
                              {r.traffic_multiplier > 0
                                ? `${r.traffic_multiplier}x`
                                : t("relays.followNodeMultiplier")}
                            </span>
                            <span>·</span>
                            <span>{t("nodes.resetDayShort", { day: r.reset_day || 1 })}</span>
                            {expDays !== null && (
                              <>
                                <span>·</span>
                                <span
                                  className={cn(
                                    expDays <= 0
                                      ? "font-medium text-destructive"
                                      : expDays <= 14
                                        ? "font-medium text-warning"
                                        : ""
                                  )}
                                >
                                  {expDays <= 0
                                    ? t("nodes.expired")
                                    : t("nodes.daysLeft", { days: expDays })}
                                </span>
                              </>
                            )}
                          </div>
                        </div>
                      ) : (
                        <span className="text-xs text-muted-foreground">-</span>
                      )}
                    </TableCell>

                    <TableCell>
                      <div className="flex flex-wrap items-center gap-1">
                        <Badge variant="secondary" className="px-1.5 py-0 text-[11px]">
                          {isExt
                            ? t("relays.modeExternal")
                            : exit
                              ? t("relays.modeTunnel")
                              : t("relays.modeDirect")}
                        </Badge>
                        {!isExt && (
                          <Badge
                            variant="outline"
                            className="px-1.5 py-0 font-mono text-[10px] uppercase"
                          >
                            {r.network === "tcp,udp" ? "TCP+UDP" : r.network}
                          </Badge>
                        )}
                      </div>
                    </TableCell>

                    <TableCell className="text-center">
                      <Switch
                        size="sm"
                        checked={r.enabled}
                        disabled={toggleMutation.isPending && toggleMutation.variables?.id === r.id}
                        onCheckedChange={(checked) =>
                          toggleMutation.mutate({ id: r.id, enabled: checked })
                        }
                        aria-label={t("relays.toggleAria")}
                      />
                    </TableCell>

                    <TableCell className="text-right">
                      <div className="inline-flex items-center justify-end gap-1">
                        {isExt && (
                          <Tooltip>
                            <TooltipTrigger
                              render={
                                <Button
                                  variant="ghost"
                                  size="icon"
                                  className="size-8"
                                  aria-label={t("relays.resetTrafficAria")}
                                  onClick={() => setResettingRelay(r)}
                                >
                                  <RotateCcw className="size-3.5" />
                                </Button>
                              }
                            />
                            <TooltipContent>{t("relays.resetTraffic")}</TooltipContent>
                          </Tooltip>
                        )}
                        <Tooltip>
                          <TooltipTrigger
                            render={
                              <Button
                                variant="ghost"
                                size="icon"
                                className="size-8"
                                aria-label={t("relays.editAria")}
                                onClick={() => {
                                  setEditingRelay(r)
                                  setFormOpen(true)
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
                                size="icon"
                                className="size-8 text-destructive hover:bg-destructive/10 hover:text-destructive"
                                aria-label={t("relays.deleteAria")}
                                onClick={() => setDeletingRelay(r)}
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

      <RelayFormDialog open={formOpen} onOpenChange={setFormOpen} relay={editingRelay} />

      <ConfirmActionDialog
        open={Boolean(resettingRelay)}
        onOpenChange={(o) => !o && setResettingRelay(null)}
        title={t("relays.resetTrafficTitle")}
        description={t("relays.resetTrafficDesc", {
          name: resettingRelay ? formatDisplayName(resettingRelay) : "",
        })}
        confirmLabel={t("relays.resetTraffic")}
        loading={resetTrafficMutation.isPending}
        onConfirm={() => resettingRelay && resetTrafficMutation.mutate(resettingRelay.id)}
      />

      <ConfirmDeleteDialog
        open={Boolean(deletingRelay)}
        onOpenChange={(o) => !o && setDeletingRelay(null)}
        title={t("relays.deleteTitle")}
        description={t("relays.deleteDesc", {
          name: deletingRelay ? formatDisplayName(deletingRelay) : "",
        })}
        loading={deleteMutation.isPending}
        onConfirm={() => deletingRelay && deleteMutation.mutate(deletingRelay.id)}
      />
    </div>
  )
}
