import { useMemo, useState } from "react"
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { useTranslation } from "react-i18next"
import {
  ArrowRight,
  GripVertical,
  Lock,
  Pencil,
  Plus,
  Search,
  Trash2,
  Waypoints,
  X,
} from "lucide-react"
import { toast } from "sonner"
import {
  ConfirmDeleteDialog,
  CopyButton,
  EmptyState,
  ErrorState,
  PageHeader,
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
import { PROTOCOL_LABELS, type Inbound, type Node, type Relay } from "@/lib/types"
import { useDragReorder } from "@/lib/useDragReorder"
import { cn } from "@/lib/utils"
import { RelayFormDialog } from "./relays/RelayFormDialog"

type TargetFilter = "all" | "inbound" | "external"

function isNodeQuotaExceeded(n?: Node): boolean {
  return Boolean(n && n.traffic_limit > 0 && n.traffic_used >= n.traffic_limit)
}

export function RelaysPage() {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const [search, setSearch] = useState("")
  const [targetFilter, setTargetFilter] = useState<TargetFilter>("all")
  const [entryFilter, setEntryFilter] = useState<string>("all")
  const [formOpen, setFormOpen] = useState(false)
  const [editingRelay, setEditingRelay] = useState<Relay | null>(null)
  const [deletingRelay, setDeletingRelay] = useState<Relay | null>(null)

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

  const inboundCount = allRelays.filter((r) => r.target_inbound_id !== null).length
  const externalCount = allRelays.length - inboundCount

  const filtered = useMemo(() => {
    const q = search.trim().toLowerCase()
    return allRelays.filter((r) => {
      if (targetFilter === "inbound" && r.target_inbound_id === null) return false
      if (targetFilter === "external" && r.target_inbound_id !== null) return false
      if (entryFilter !== "all" && String(r.entry_node_id) !== entryFilter) return false
      if (!q) return true

      const entry = nodeMap.get(r.entry_node_id)
      const exit = r.exit_node_id ? nodeMap.get(r.exit_node_id) : undefined
      const targetInb = r.target_inbound_id ? inboundMap.get(r.target_inbound_id) : undefined
      const landing = targetInb ? nodeMap.get(targetInb.node_id) : undefined

      return [
        r.name,
        r.share_host,
        r.target_addr,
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
  }, [allRelays, targetFilter, entryFilter, search, nodeMap, inboundMap])

  const hasActiveFilter = Boolean(search.trim()) || targetFilter !== "all" || entryFilter !== "all"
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
    const entry = nodeMap.get(r.entry_node_id)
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
    const entry = nodeMap.get(r.entry_node_id)
    const entryName = entry?.name || `#${r.entry_node_id}`
    if (r.target_inbound_id) {
      const inb = inboundMap.get(r.target_inbound_id)
      const landing = inb ? nodeMap.get(inb.node_id) : undefined
      if (landing && inb) {
        return `${entryName} → ${landing.name} · ${inb.tag || PROTOCOL_LABELS[inb.protocol]}`
      }
    }
    return `${entryName} → ${r.target_addr}`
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

        <Tabs
          value={targetFilter}
          onValueChange={(v) => setTargetFilter((v as TargetFilter) || "all")}
        >
          <TabsList size="sm">
            {(
              [
                { key: "all", label: t("relays.filterAll"), count: allRelays.length },
                { key: "inbound", label: t("relays.filterInbound"), count: inboundCount },
                { key: "external", label: t("relays.filterExternal"), count: externalCount },
              ] as const
            ).map((item) => (
              <TabsTrigger key={item.key} value={item.key} className="gap-1.5">
                <span>{item.label}</span>
                <span className="font-mono text-[11px] opacity-70 tabular-nums">{item.count}</span>
              </TabsTrigger>
            ))}
          </TabsList>
        </Tabs>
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
                <TableHead>{t("relays.colMode")}</TableHead>
                <TableHead className="w-16 text-center">{t("relays.colEnabled")}</TableHead>
                <TableHead className="text-right">{t("relays.colActions")}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {filtered.map((r) => {
                const entry = nodeMap.get(r.entry_node_id)
                const exit = r.exit_node_id ? nodeMap.get(r.exit_node_id) : undefined
                const targetInb = r.target_inbound_id
                  ? inboundMap.get(r.target_inbound_id)
                  : undefined
                const landing = targetInb ? nodeMap.get(targetInb.node_id) : undefined
                const clientHost = r.share_host.trim() || entry?.host || ""
                const clientEndpoint = clientHost
                  ? `${clientHost}:${r.entry_port}`
                  : `:${r.entry_port}`
                const issue = r.enabled ? getHealthIssue(r) : null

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
                          <span
                            className={cn(
                              "size-2 shrink-0 rounded-full",
                              entry?.online ? "bg-success" : "bg-muted-foreground/40"
                            )}
                          />
                          <span>{entry?.name || `#${r.entry_node_id}`}</span>
                          <span className="font-mono text-muted-foreground tabular-nums">
                            :{r.entry_port}
                          </span>
                        </span>

                        <ArrowRight className="size-3.5 shrink-0 text-muted-foreground" />

                        {exit && (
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
                      <div className="flex flex-wrap items-center gap-1">
                        <Badge variant="secondary" className="px-1.5 py-0 text-[11px]">
                          {exit ? t("relays.modeTunnel") : t("relays.modeDirect")}
                        </Badge>
                        <Badge
                          variant="outline"
                          className="px-1.5 py-0 font-mono text-[10px] uppercase"
                        >
                          {r.network === "tcp,udp" ? "TCP+UDP" : r.network}
                        </Badge>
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
