import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { Pause, Play, RefreshCw, Search, Trash2, Unplug, X } from "lucide-react"
import { useMemo, useState } from "react"
import { useTranslation } from "react-i18next"
import { toast } from "sonner"
import { ConfirmActionDialog, EmptyState, ErrorState } from "@/components/common/CommonUI"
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
import { formatBytes, formatDuration, formatRate } from "@/lib/format"
import type { Node, NodeConnection } from "@/lib/types"
import { useDebouncedValue } from "@/lib/useDebouncedValue"
import { cn } from "@/lib/utils"

const EMPTY_CONNECTIONS: NodeConnection[] = []

type SortField = "rate" | "total" | "start" | "upload" | "download"

function getConnectionTarget(c: NodeConnection): { primary: string; secondary: string } {
  const host = c.host || c.sniff_host
  const port = c.destination_port ? `:${c.destination_port}` : ""
  if (host) {
    const extra =
      c.sniff_host && c.host && c.sniff_host !== c.host
        ? `${c.sniff_host} · ${c.destination_ip}`
        : c.destination_ip
    return {
      primary: `${host}${port}`,
      secondary: extra || "",
    }
  }
  return {
    primary: `${c.destination_ip || "-"}${port}`,
    secondary: "",
  }
}

function getConnDurationSec(startIso: string): number {
  if (!startIso) return 0
  const ts = Date.parse(startIso)
  if (Number.isNaN(ts)) return 0
  return Math.max(0, (Date.now() - ts) / 1000)
}

export function NodeConnectionsTab({ node, active }: { node: Node; active: boolean }) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const [paused, setPaused] = useState(false)
  const [search, setSearch] = useState("")
  const [inboundFilter, setInboundFilter] = useState("all")
  const [userFilter, setUserFilter] = useState("all")
  const [networkFilter, setNetworkFilter] = useState("all")
  const [sortBy, setSortBy] = useState<SortField>("rate")
  const [confirmCloseAll, setConfirmCloseAll] = useState(false)

  const query = useQuery({
    queryKey: queryKeys.nodeConnections(node.id, 500),
    queryFn: () => api.getNodeConnections(node.id, 500),
    enabled: active && node.online,
    refetchInterval: active && node.online && !paused ? 3_000 : false,
    retry: false,
  })

  const closeOneMutation = useMutation({
    mutationFn: (connId: string) => api.closeNodeConnection(node.id, connId),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: queryKeys.nodeConnections(node.id, 500) })
      toast.success(t("nodeDetail.connections.toastClosed"))
    },
    onError: (err: Error) => toast.error(err.message),
  })

  const closeAllMutation = useMutation({
    mutationFn: () => api.closeAllNodeConnections(node.id),
    onSuccess: () => {
      setConfirmCloseAll(false)
      qc.invalidateQueries({ queryKey: queryKeys.nodeConnections(node.id, 500) })
      toast.success(t("nodeDetail.connections.toastClosedAll"))
    },
    onError: (err: Error) => toast.error(err.message),
  })

  const connections = query.data?.connections ?? EMPTY_CONNECTIONS
  const debouncedSearch = useDebouncedValue(search, 200)

  const inboundOptions = useMemo(() => {
    const set = new Set<string>()
    for (const c of connections) {
      if (c.inbound_name) set.add(c.inbound_name)
    }
    return Array.from(set).sort()
  }, [connections])

  const userOptions = useMemo(() => {
    const set = new Set<string>()
    for (const c of connections) {
      const label = c.username || c.inbound_user
      if (label) set.add(label)
    }
    return Array.from(set).sort()
  }, [connections])

  const filtered = useMemo(() => {
    const q = debouncedSearch.trim().toLowerCase()
    const list = connections.filter((c) => {
      if (networkFilter !== "all" && c.network.toLowerCase() !== networkFilter) return false
      if (inboundFilter !== "all" && c.inbound_name !== inboundFilter) return false
      if (userFilter !== "all" && (c.username || c.inbound_user) !== userFilter) return false
      if (!q) return true
      const haystack = [
        c.host,
        c.sniff_host,
        c.destination_ip,
        c.destination_port,
        c.source_ip,
        c.inbound_name,
        c.inbound_user,
        c.username,
        c.type,
        c.rule,
        c.rule_payload,
        ...(c.chains ?? []),
      ]
        .filter(Boolean)
        .join(" ")
        .toLowerCase()
      return haystack.includes(q)
    })

    const sorted = [...list]
    sorted.sort((a, b) => {
      switch (sortBy) {
        case "total":
          return b.upload + b.download - (a.upload + a.download)
        case "upload":
          return b.upload - a.upload
        case "download":
          return b.download - a.download
        case "start":
          return (Date.parse(b.start) || 0) - (Date.parse(a.start) || 0)
        default: {
          const diff = b.up_rate + b.down_rate - (a.up_rate + a.down_rate)
          if (diff !== 0) return diff
          return b.upload + b.download - (a.upload + a.download)
        }
      }
    })
    return sorted
  }, [connections, debouncedSearch, networkFilter, inboundFilter, userFilter, sortBy])

  if (!node.online) {
    return (
      <EmptyState
        icon={<Unplug className="size-5" />}
        title={t("nodeDetail.offlineTitle")}
        description={t("nodeDetail.offlineDesc")}
      />
    )
  }

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-2">
          <div className="relative w-64">
            <Search className="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-muted-foreground" />
            <Input
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              placeholder={t("nodeDetail.connections.searchPlaceholder")}
              className="h-8 pr-7 pl-8 text-xs"
            />
            {search && (
              <Button
                type="button"
                variant="ghost"
                size="icon-sm"
                className="absolute top-1/2 right-1 size-6 -translate-y-1/2 text-muted-foreground"
                onClick={() => setSearch("")}
                aria-label={t("common.clearSearch")}
              >
                <X className="size-3" />
              </Button>
            )}
          </div>

          <Select value={networkFilter} onValueChange={(v) => setNetworkFilter(v || "all")}>
            <SelectTrigger size="sm" className="w-28 text-xs">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="all">{t("nodeDetail.connections.allNetworks")}</SelectItem>
              <SelectItem value="tcp">TCP</SelectItem>
              <SelectItem value="udp">UDP</SelectItem>
            </SelectContent>
          </Select>

          <Select value={inboundFilter} onValueChange={(v) => setInboundFilter(v || "all")}>
            <SelectTrigger size="sm" className="w-36 text-xs">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="all">{t("nodeDetail.connections.allInbounds")}</SelectItem>
              {inboundOptions.map((name) => (
                <SelectItem key={name} value={name}>
                  {name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>

          <Select value={userFilter} onValueChange={(v) => setUserFilter(v || "all")}>
            <SelectTrigger size="sm" className="w-36 text-xs">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="all">{t("nodeDetail.connections.allUsers")}</SelectItem>
              {userOptions.map((name) => (
                <SelectItem key={name} value={name}>
                  {name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>

          <Select value={sortBy} onValueChange={(v) => setSortBy((v as SortField) || "rate")}>
            <SelectTrigger size="sm" className="w-32 text-xs">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="rate">{t("nodeDetail.connections.sortRate")}</SelectItem>
              <SelectItem value="total">{t("nodeDetail.connections.sortTotal")}</SelectItem>
              <SelectItem value="upload">{t("nodeDetail.connections.sortUpload")}</SelectItem>
              <SelectItem value="download">{t("nodeDetail.connections.sortDownload")}</SelectItem>
              <SelectItem value="start">{t("nodeDetail.connections.sortNewest")}</SelectItem>
            </SelectContent>
          </Select>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          {query.data && (
            <Badge variant="outline" className="font-mono text-xs tabular-nums">
              {filtered.length} / {query.data.total_count}
            </Badge>
          )}
          <Button type="button" variant="outline" size="sm" onClick={() => setPaused((p) => !p)}>
            {paused ? <Play className="mr-1.5 size-3.5" /> : <Pause className="mr-1.5 size-3.5" />}
            {paused ? t("nodeDetail.connections.resume") : t("nodeDetail.connections.pause")}
          </Button>
          <Tooltip>
            <TooltipTrigger
              render={
                <Button
                  type="button"
                  variant="outline"
                  size="icon-sm"
                  onClick={() => query.refetch()}
                  disabled={query.isFetching}
                  aria-label={t("common.refresh")}
                >
                  <RefreshCw className={cn("size-3.5", query.isFetching && "animate-spin")} />
                </Button>
              }
            />
            <TooltipContent>{t("common.refresh")}</TooltipContent>
          </Tooltip>
          <Button
            type="button"
            variant="destructive"
            size="sm"
            disabled={connections.length === 0 || closeAllMutation.isPending}
            onClick={() => setConfirmCloseAll(true)}
          >
            <Trash2 className="mr-1.5 size-3.5" />
            {t("nodeDetail.connections.closeAll")}
          </Button>
        </div>
      </div>

      {query.data?.truncated && (
        <p className="rounded-md border border-warning/40 bg-warning/10 px-3 py-2 text-xs text-warning">
          {t("nodeDetail.connections.truncatedHint", {
            shown: query.data.connections.length,
            total: query.data.total_count,
          })}
        </p>
      )}

      {query.isError ? (
        <ErrorState message={query.error.message} onRetry={() => query.refetch()} />
      ) : query.isLoading ? (
        <div className="space-y-2">
          <Skeleton className="h-12 w-full" />
          <Skeleton className="h-12 w-full" />
          <Skeleton className="h-12 w-full" />
        </div>
      ) : filtered.length === 0 ? (
        <EmptyState
          icon={<Unplug className="size-5" />}
          title={t("nodeDetail.connections.emptyTitle")}
          description={t("nodeDetail.connections.emptyDesc")}
        />
      ) : (
        <div className="overflow-x-auto rounded-lg border border-border bg-card">
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>{t("nodeDetail.connections.colTarget")}</TableHead>
                <TableHead>{t("nodeDetail.connections.colProtocol")}</TableHead>
                <TableHead>{t("nodeDetail.connections.colInboundUser")}</TableHead>
                <TableHead>{t("nodeDetail.connections.colSource")}</TableHead>
                <TableHead>{t("nodeDetail.connections.colRuleChain")}</TableHead>
                <TableHead className="text-right">{t("nodeDetail.connections.colRate")}</TableHead>
                <TableHead className="text-right">
                  {t("nodeDetail.connections.colTraffic")}
                </TableHead>
                <TableHead className="text-right">
                  {t("nodeDetail.connections.colDuration")}
                </TableHead>
                <TableHead className="w-12 text-right">
                  {t("nodeDetail.connections.colAction")}
                </TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {filtered.map((c) => {
                const target = getConnectionTarget(c)
                const userLabel = c.username || c.inbound_user
                const ruleText = c.rule
                  ? c.rule_payload
                    ? `${c.rule}(${c.rule_payload})`
                    : c.rule
                  : "-"
                const chains = c.chains ?? []
                return (
                  <TableRow key={c.id} className="text-xs">
                    <TableCell className="max-w-64">
                      <div className="truncate font-mono font-medium text-foreground">
                        {target.primary}
                      </div>
                      {target.secondary && (
                        <div className="truncate font-mono text-[11px] text-muted-foreground">
                          {target.secondary}
                        </div>
                      )}
                    </TableCell>
                    <TableCell className="whitespace-nowrap">
                      <div className="flex items-center gap-1">
                        <Badge variant="outline" className="px-1.5 py-0 text-[10px] uppercase">
                          {c.network || "-"}
                        </Badge>
                        <span className="text-muted-foreground">{c.type || "-"}</span>
                      </div>
                    </TableCell>
                    <TableCell className="max-w-44">
                      <div className="truncate font-medium text-foreground">{userLabel || "-"}</div>
                      <div className="truncate font-mono text-[11px] text-muted-foreground">
                        {c.inbound_name || "-"}
                      </div>
                    </TableCell>
                    <TableCell className="whitespace-nowrap font-mono text-[11px] text-muted-foreground">
                      {c.source_ip || "-"}
                      {c.source_port ? `:${c.source_port}` : ""}
                    </TableCell>
                    <TableCell className="max-w-60">
                      <div className="truncate text-muted-foreground">{ruleText}</div>
                      {chains.length > 0 && (
                        <div className="mt-0.5 flex flex-wrap gap-1">
                          {chains.slice(0, 3).map((ch) => (
                            <Badge
                              key={ch}
                              variant="secondary"
                              className="max-w-36 truncate px-1.5 py-0 text-[10px] font-normal"
                            >
                              {ch}
                            </Badge>
                          ))}
                          {chains.length > 3 && (
                            <Badge variant="outline" className="px-1 py-0 text-[10px]">
                              +{chains.length - 3}
                            </Badge>
                          )}
                        </div>
                      )}
                    </TableCell>
                    <TableCell className="whitespace-nowrap text-right font-mono text-[11px] tabular-nums">
                      <div className="text-foreground">↑ {formatRate(c.up_rate)}</div>
                      <div className="text-muted-foreground">↓ {formatRate(c.down_rate)}</div>
                    </TableCell>
                    <TableCell className="whitespace-nowrap text-right font-mono text-[11px] tabular-nums">
                      <div className="text-foreground">↑ {formatBytes(c.upload)}</div>
                      <div className="text-muted-foreground">↓ {formatBytes(c.download)}</div>
                    </TableCell>
                    <TableCell className="whitespace-nowrap text-right font-mono text-[11px] text-muted-foreground tabular-nums">
                      {formatDuration(getConnDurationSec(c.start))}
                    </TableCell>
                    <TableCell className="text-right">
                      <Tooltip>
                        <TooltipTrigger
                          render={
                            <Button
                              type="button"
                              variant="ghost"
                              size="icon-sm"
                              className="size-7 text-muted-foreground hover:text-destructive"
                              disabled={closeOneMutation.isPending}
                              onClick={() => closeOneMutation.mutate(c.id)}
                              aria-label={t("nodeDetail.connections.closeOne")}
                            >
                              <X className="size-3.5" />
                            </Button>
                          }
                        />
                        <TooltipContent>{t("nodeDetail.connections.closeOne")}</TooltipContent>
                      </Tooltip>
                    </TableCell>
                  </TableRow>
                )
              })}
            </TableBody>
          </Table>
        </div>
      )}

      <ConfirmActionDialog
        open={confirmCloseAll}
        onOpenChange={setConfirmCloseAll}
        title={t("nodeDetail.connections.confirmCloseAllTitle")}
        description={t("nodeDetail.connections.confirmCloseAllDesc", {
          count: query.data?.total_count ?? connections.length,
        })}
        confirmLabel={t("nodeDetail.connections.closeAll")}
        variant="destructive"
        loading={closeAllMutation.isPending}
        onConfirm={() => closeAllMutation.mutate()}
      />
    </div>
  )
}
