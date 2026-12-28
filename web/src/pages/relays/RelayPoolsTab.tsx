import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import {
  GripVertical,
  Layers,
  Pencil,
  Plus,
  RefreshCw,
  RotateCcw,
  Search,
  Trash2,
  X,
} from "lucide-react"
import { lazy, Suspense, useEffect, useMemo, useState } from "react"
import { useTranslation } from "react-i18next"
import { toast } from "sonner"
import {
  ConfirmActionDialog,
  ConfirmDeleteDialog,
  EmptyState,
  ErrorState,
  TrafficProgress,
} from "@/components/common/CommonUI"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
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
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip"
import { api, queryKeys } from "@/lib/api"
import { daysUntil } from "@/lib/format"
import type { TrafficDisplayMode } from "@/lib/trafficDisplay"
import type { RelayPool, RelayRoute } from "@/lib/types"
import { useDragReorder } from "@/lib/useDragReorder"
import { cn } from "@/lib/utils"
import { isPoolExpired, isPoolQuotaExceeded } from "./relayStatus"

const RelayPoolDialog = lazy(() =>
  import("./RelayPoolDialog").then((m) => ({ default: m.RelayPoolDialog }))
)

function selectRouteCountByPool(routes: RelayRoute[]): Map<number, number> {
  const counts = new Map<number, number>()
  for (const rt of routes) {
    if (rt.pool_id) counts.set(rt.pool_id, (counts.get(rt.pool_id) ?? 0) + 1)
  }
  return counts
}

export function RelayPoolsTab({
  trafficMode,
  pendingCreate,
  onConsumeCreate,
}: {
  trafficMode: TrafficDisplayMode
  pendingCreate: boolean
  onConsumeCreate: () => void
}) {
  const { t } = useTranslation()
  const qc = useQueryClient()

  const [poolSearch, setPoolSearch] = useState("")
  const [poolDialogOpen, setPoolDialogOpen] = useState(false)
  const [editingPool, setEditingPool] = useState<RelayPool | null>(null)
  const [deletingPool, setDeletingPool] = useState<RelayPool | null>(null)
  const [resettingPool, setResettingPool] = useState<RelayPool | null>(null)

  useEffect(() => {
    if (!pendingCreate) return
    onConsumeCreate()
    setEditingPool(null)
    setPoolDialogOpen(true)
  }, [pendingCreate, onConsumeCreate])

  const poolsQuery = useQuery({
    queryKey: queryKeys.relayPools,
    queryFn: api.listRelayPools,
    refetchInterval: 10_000,
  })
  const routeCountByPoolQuery = useQuery({
    queryKey: queryKeys.relayRoutes,
    queryFn: api.listRelayRoutes,
    select: selectRouteCountByPool,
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

  const allPools = poolsQuery.data ?? []
  const routeCountByPool = routeCountByPoolQuery.data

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

  const canDragPools = !poolSearch.trim() && allPools.length > 1

  const poolDrag = useDragReorder({
    items: filteredPools,
    enabled: canDragPools,
    onReorder: (nextItems, nextIds) => {
      qc.setQueryData<RelayPool[]>(queryKeys.relayPools, nextItems)
      reorderPoolsMutation.mutate(nextIds)
    },
  })

  return (
    <>
      <div className="space-y-4">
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
            title={poolSearch.trim() ? t("relays.emptySearchTitle") : t("relays.pools.emptyTitle")}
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
                  const boundCount = routeCountByPool?.get(pool.id) ?? 0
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
      </div>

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
    </>
  )
}
