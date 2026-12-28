import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { Eye, GripVertical, Pencil, Plus, RefreshCw, Rss, Search, Trash2, X } from "lucide-react"
import { lazy, Suspense, useEffect, useMemo, useState } from "react"
import { useTranslation } from "react-i18next"
import { toast } from "sonner"
import {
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
import { daysUntil, formatBytes, formatDateTime } from "@/lib/format"
import type { TrafficDisplayMode } from "@/lib/trafficDisplay"
import type { RelayProvider, RelayRoute } from "@/lib/types"
import { useDragReorder } from "@/lib/useDragReorder"
import { cn } from "@/lib/utils"
import { isProviderExpired, isProviderQuotaExceeded } from "./relayStatus"

const RelayProviderDialog = lazy(() =>
  import("./RelayProviderDialog").then((m) => ({ default: m.RelayProviderDialog }))
)
const RelayProviderProxiesDialog = lazy(() =>
  import("./RelayProviderProxiesDialog").then((m) => ({
    default: m.RelayProviderProxiesDialog,
  }))
)

function selectRouteCountByProvider(routes: RelayRoute[]): Map<number, number> {
  const counts = new Map<number, number>()
  for (const rt of routes) {
    if (rt.provider_id) counts.set(rt.provider_id, (counts.get(rt.provider_id) ?? 0) + 1)
  }
  return counts
}

export function RelayProvidersTab({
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

  const [providerSearch, setProviderSearch] = useState("")
  const [providerDialogOpen, setProviderDialogOpen] = useState(false)
  const [editingProvider, setEditingProvider] = useState<RelayProvider | null>(null)
  const [deletingProvider, setDeletingProvider] = useState<RelayProvider | null>(null)
  const [previewProviderId, setPreviewProviderId] = useState<number | null>(null)
  const [syncingProviderId, setSyncingProviderId] = useState<number | null>(null)

  useEffect(() => {
    if (!pendingCreate) return
    onConsumeCreate()
    setEditingProvider(null)
    setProviderDialogOpen(true)
  }, [pendingCreate, onConsumeCreate])

  const providersQuery = useQuery({
    queryKey: queryKeys.relayProviders,
    queryFn: api.listRelayProviders,
  })
  const routeCountByProviderQuery = useQuery({
    queryKey: queryKeys.relayRoutes,
    queryFn: api.listRelayRoutes,
    select: selectRouteCountByProvider,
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

  const allProviders = providersQuery.data ?? []
  const routeCountByProvider = routeCountByProviderQuery.data

  const providerMap = useMemo(() => new Map(allProviders.map((p) => [p.id, p])), [allProviders])
  const previewProvider = useMemo(
    () => (previewProviderId !== null ? (providerMap.get(previewProviderId) ?? null) : null),
    [previewProviderId, providerMap]
  )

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

  const canDragProviders = !providerSearch.trim() && allProviders.length > 1

  const providerDrag = useDragReorder({
    items: filteredProviders,
    enabled: canDragProviders,
    onReorder: (nextItems, nextIds) => {
      qc.setQueryData<RelayProvider[]>(queryKeys.relayProviders, nextItems)
      reorderProvidersMutation.mutate(nextIds)
    },
  })

  return (
    <>
      <div className="space-y-4">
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
              providerSearch.trim() ? t("relays.emptySearchDesc") : t("relays.providers.emptyDesc")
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
                  const boundCount = routeCountByProvider?.get(prov.id) ?? 0
                  const days = daysUntil(prov.expire_at)
                  const isSyncing = syncProviderMutation.isPending && syncingProviderId === prov.id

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
      </div>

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
        open={Boolean(deletingProvider)}
        onOpenChange={(o) => !o && setDeletingProvider(null)}
        title={t("relays.providers.deleteTitle")}
        description={t("relays.providers.deleteDesc", {
          name: deletingProvider?.name ?? "",
        })}
        loading={deleteProviderMutation.isPending}
        onConfirm={() => deletingProvider && deleteProviderMutation.mutate(deletingProvider.id)}
      />
    </>
  )
}
