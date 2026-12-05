import { Fragment, useMemo, useState } from "react"
import { useQuery } from "@tanstack/react-query"
import { useTranslation } from "react-i18next"
import {
  ArrowDown,
  ArrowUp,
  ArrowUpDown,
  ChevronDown,
  ChevronRight,
  Download,
  Search,
  TableProperties,
  X,
} from "lucide-react"
import { TablePagination, TrafficProgress } from "@/components/common/CommonUI"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card"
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
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { api, queryKeys } from "@/lib/api"
import { formatBytes } from "@/lib/format"
import { PROTOCOL_LABELS, type DashboardRangeParams, type Protocol } from "@/lib/types"
import { cn } from "@/lib/utils"

type BreakdownTab = "nodes" | "users" | "user_nodes" | "protocols"
type SortField = "total" | "download" | "upload" | "name"
type SortDir = "asc" | "desc"

function csvEscape(v: string | number): string {
  const s = String(v)
  if (s.includes(",") || s.includes('"') || s.includes("\n")) {
    return `"${s.replace(/"/g, '""')}"`
  }
  return s
}

function downloadCSV(filename: string, headers: string[], rows: (string | number)[][]) {
  const lines = [headers.map(csvEscape).join(","), ...rows.map((r) => r.map(csvEscape).join(","))]
  const blob = new Blob([`\uFEFF${lines.join("\n")}`], { type: "text/csv;charset=utf-8;" })
  const url = URL.createObjectURL(blob)
  const a = document.createElement("a")
  a.href = url
  a.download = filename
  document.body.appendChild(a)
  a.click()
  document.body.removeChild(a)
  URL.revokeObjectURL(url)
}

function SortIcon({
  field,
  activeField,
  dir,
}: {
  field: SortField
  activeField: SortField
  dir: SortDir
}) {
  if (field !== activeField) return <ArrowUpDown className="ml-1 size-3 opacity-45" />
  return dir === "asc" ? (
    <ArrowUp className="ml-1 size-3 text-primary" />
  ) : (
    <ArrowDown className="ml-1 size-3 text-primary" />
  )
}

export function TrafficBreakdownTableCard({ rangeParams }: { rangeParams: DashboardRangeParams }) {
  const { t } = useTranslation()
  const [tab, setTab] = useState<BreakdownTab>("nodes")
  const [search, setSearch] = useState("")
  const [filterUserId, setFilterUserId] = useState("all")
  const [filterNodeId, setFilterNodeId] = useState("all")
  const [sortField, setSortField] = useState<SortField>("total")
  const [sortDir, setSortDir] = useState<SortDir>("desc")
  const [expandedIds, setExpandedIds] = useState<Set<number>>(() => new Set())
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState(10)

  const query = useQuery({
    queryKey: queryKeys.dashboardTrafficBreakdown(
      rangeParams.range,
      rangeParams.range === "custom" ? (rangeParams.start ?? "") : "",
      rangeParams.range === "custom" ? (rangeParams.end ?? "") : ""
    ),
    queryFn: () => api.dashboardTrafficBreakdown(rangeParams),
    refetchInterval: 15_000,
    placeholderData: (prev) => prev,
  })

  const data = query.data
  const nodes = data?.nodes ?? []
  const users = data?.users ?? []
  const userNodes = data?.user_nodes ?? []
  const protocols = data?.protocols ?? []

  const userNodesByNode = useMemo(() => {
    const m = new Map<number, typeof userNodes>()
    for (const item of userNodes) {
      const list = m.get(item.node_id) ?? []
      list.push(item)
      m.set(item.node_id, list)
    }
    return m
  }, [userNodes])

  const userNodesByUser = useMemo(() => {
    const m = new Map<number, typeof userNodes>()
    for (const item of userNodes) {
      const list = m.get(item.user_id) ?? []
      list.push(item)
      m.set(item.user_id, list)
    }
    return m
  }, [userNodes])

  const handleSort = (field: SortField) => {
    if (sortField === field) {
      setSortDir((d) => (d === "desc" ? "asc" : "desc"))
    } else {
      setSortField(field)
      setSortDir(field === "name" ? "asc" : "desc")
    }
    setPage(1)
  }

  const toggleExpand = (id: number) => {
    setExpandedIds((prev) => {
      const next = new Set(prev)
      if (next.has(id)) next.delete(id)
      else next.add(id)
      return next
    })
  }

  const q = search.trim().toLowerCase()

  const sortedNodes = useMemo(() => {
    const list = nodes.filter((n) => !q || n.node_name.toLowerCase().includes(q))
    const sumTotal = nodes.reduce((acc, n) => acc + n.total, 0)
    return list
      .map((n) => ({ ...n, share: sumTotal > 0 ? (n.total / sumTotal) * 100 : 0 }))
      .sort((a, b) => {
        const cmp =
          sortField === "name"
            ? a.node_name.localeCompare(b.node_name)
            : a[sortField] - b[sortField]
        return sortDir === "asc" ? cmp : -cmp
      })
  }, [nodes, q, sortField, sortDir])

  const sortedUsers = useMemo(() => {
    const list = users.filter((u) => !q || u.username.toLowerCase().includes(q))
    const sumTotal = users.reduce((acc, u) => acc + u.total, 0)
    return list
      .map((u) => ({ ...u, share: sumTotal > 0 ? (u.total / sumTotal) * 100 : 0 }))
      .sort((a, b) => {
        const cmp =
          sortField === "name" ? a.username.localeCompare(b.username) : a[sortField] - b[sortField]
        return sortDir === "asc" ? cmp : -cmp
      })
  }, [users, q, sortField, sortDir])

  const sortedUserNodes = useMemo(() => {
    const list = userNodes.filter((item) => {
      if (filterUserId !== "all" && String(item.user_id) !== filterUserId) return false
      if (filterNodeId !== "all" && String(item.node_id) !== filterNodeId) return false
      if (!q) return true
      return item.username.toLowerCase().includes(q) || item.node_name.toLowerCase().includes(q)
    })
    const sumTotal = userNodes.reduce((acc, item) => acc + item.total, 0)
    return list
      .map((item) => ({ ...item, share: sumTotal > 0 ? (item.total / sumTotal) * 100 : 0 }))
      .sort((a, b) => {
        const cmp =
          sortField === "name"
            ? `${a.username} · ${a.node_name}`.localeCompare(`${b.username} · ${b.node_name}`)
            : a[sortField] - b[sortField]
        return sortDir === "asc" ? cmp : -cmp
      })
  }, [userNodes, filterUserId, filterNodeId, q, sortField, sortDir])

  const sortedProtocols = useMemo(() => {
    const sumTotal = protocols.reduce((acc, p) => acc + p.total, 0)
    return protocols
      .map((p) => ({
        ...p,
        label: PROTOCOL_LABELS[p.protocol as Protocol] ?? p.protocol,
        share: sumTotal > 0 ? (p.total / sumTotal) * 100 : 0,
      }))
      .filter(
        (p) => !q || p.label.toLowerCase().includes(q) || p.protocol.toLowerCase().includes(q)
      )
      .sort((a, b) => {
        const cmp =
          sortField === "name" ? a.label.localeCompare(b.label) : a[sortField] - b[sortField]
        return sortDir === "asc" ? cmp : -cmp
      })
  }, [protocols, q, sortField, sortDir])

  const activeTotalCount =
    tab === "nodes"
      ? sortedNodes.length
      : tab === "users"
        ? sortedUsers.length
        : tab === "user_nodes"
          ? sortedUserNodes.length
          : sortedProtocols.length

  const totalPages = Math.max(1, Math.ceil(activeTotalCount / pageSize))
  const safePage = Math.min(page, totalPages)
  const sliceStart = (safePage - 1) * pageSize
  const sliceEnd = safePage * pageSize

  const pagedNodes = sortedNodes.slice(sliceStart, sliceEnd)
  const pagedUsers = sortedUsers.slice(sliceStart, sliceEnd)
  const pagedUserNodes = sortedUserNodes.slice(sliceStart, sliceEnd)
  const pagedProtocols = sortedProtocols.slice(sliceStart, sliceEnd)

  const activeTotals = useMemo(() => {
    const list =
      tab === "nodes"
        ? sortedNodes
        : tab === "users"
          ? sortedUsers
          : tab === "user_nodes"
            ? sortedUserNodes
            : sortedProtocols
    return list.reduce(
      (acc, item) => {
        acc.upload += item.upload
        acc.download += item.download
        acc.total += item.total
        return acc
      },
      { upload: 0, download: 0, total: 0 }
    )
  }, [tab, sortedNodes, sortedUsers, sortedUserNodes, sortedProtocols])

  const handleExportCSV = () => {
    const rangeTag =
      rangeParams.range === "custom" && rangeParams.start && rangeParams.end
        ? `${rangeParams.start}_${rangeParams.end}`
        : rangeParams.range
    if (tab === "nodes") {
      downloadCSV(
        `mihob-nodes-${rangeTag}.csv`,
        [
          t("dashboard.breakdown.colNode"),
          t("dashboard.upload"),
          t("dashboard.download"),
          t("dashboard.total"),
          t("dashboard.breakdown.colShare"),
          t("dashboard.breakdown.colActiveUsers"),
        ],
        sortedNodes.map((n) => [
          n.node_name,
          n.upload,
          n.download,
          n.total,
          `${n.share.toFixed(1)}%`,
          n.active_users,
        ])
      )
    } else if (tab === "users") {
      downloadCSV(
        `mihob-users-${rangeTag}.csv`,
        [
          t("dashboard.breakdown.colUser"),
          t("dashboard.upload"),
          t("dashboard.download"),
          t("dashboard.total"),
          t("dashboard.breakdown.colShare"),
          t("dashboard.breakdown.colActiveNodes"),
        ],
        sortedUsers.map((u) => [
          u.username,
          u.upload,
          u.download,
          u.total,
          `${u.share.toFixed(1)}%`,
          u.active_nodes,
        ])
      )
    } else if (tab === "user_nodes") {
      downloadCSV(
        `mihob-user-nodes-${rangeTag}.csv`,
        [
          t("dashboard.breakdown.colUser"),
          t("dashboard.breakdown.colNode"),
          t("dashboard.upload"),
          t("dashboard.download"),
          t("dashboard.total"),
          t("dashboard.breakdown.colShare"),
        ],
        sortedUserNodes.map((item) => [
          item.username,
          item.node_name,
          item.upload,
          item.download,
          item.total,
          `${item.share.toFixed(1)}%`,
        ])
      )
    } else {
      downloadCSV(
        `mihob-protocols-${rangeTag}.csv`,
        [
          t("dashboard.breakdown.colProtocol"),
          t("dashboard.upload"),
          t("dashboard.download"),
          t("dashboard.total"),
          t("dashboard.breakdown.colShare"),
        ],
        sortedProtocols.map((p) => [
          p.label,
          p.upload,
          p.download,
          p.total,
          `${p.share.toFixed(1)}%`,
        ])
      )
    }
  }

  const bucketCount = data?.bucket_count ?? 0
  const bucketUnit =
    data?.granularity === "hour"
      ? t("dashboard.breakdown.perHourAvg")
      : t("dashboard.breakdown.perDayAvg")

  const sortButton = (field: SortField, label: string, alignRight = true) => (
    <button
      type="button"
      onClick={() => handleSort(field)}
      className={cn(
        "inline-flex items-center font-medium text-muted-foreground transition-colors hover:text-foreground",
        alignRight && "ml-auto"
      )}
    >
      <span>{label}</span>
      <SortIcon field={field} activeField={sortField} dir={sortDir} />
    </button>
  )

  return (
    <Card className="gap-0 overflow-hidden py-0">
      <CardHeader className="flex flex-row flex-wrap items-center justify-between gap-3 px-5 py-4">
        <div className="min-w-0 space-y-0.5">
          <CardTitle className="flex items-center gap-1.5 text-sm font-semibold">
            <TableProperties className="size-3.5 text-muted-foreground" />
            {t("dashboard.breakdown.title")}
          </CardTitle>
          <CardDescription className="text-xs">{t("dashboard.breakdown.desc")}</CardDescription>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          {data && (
            <div className="flex flex-wrap items-center gap-1.5 font-mono text-[11px] tabular-nums">
              <Badge variant="outline" className="px-2 py-0.5 font-normal">
                {t("dashboard.upload")}: {formatBytes(data.summary.upload)}
              </Badge>
              <Badge variant="outline" className="px-2 py-0.5 font-normal">
                {t("dashboard.download")}: {formatBytes(data.summary.download)}
              </Badge>
              <Badge variant="secondary" className="px-2 py-0.5 font-medium">
                {t("dashboard.total")}: {formatBytes(data.summary.total)}
              </Badge>
            </div>
          )}
          <Button
            type="button"
            variant="outline"
            size="xs"
            className="h-7 gap-1.5 text-xs"
            disabled={activeTotalCount === 0}
            onClick={handleExportCSV}
          >
            <Download className="size-3.5" />
            {t("dashboard.breakdown.exportCsv")}
          </Button>
        </div>
      </CardHeader>

      <div className="flex flex-wrap items-center justify-between gap-2 border-y border-border/60 bg-muted/20 px-5 py-2">
        <Tabs
          value={tab}
          onValueChange={(v) => {
            setTab((v as BreakdownTab) || "nodes")
            setExpandedIds(new Set())
            setPage(1)
          }}
        >
          <TabsList size="sm">
            {(
              [
                { key: "nodes", label: t("dashboard.breakdown.tabNodes"), count: nodes.length },
                { key: "users", label: t("dashboard.breakdown.tabUsers"), count: users.length },
                {
                  key: "user_nodes",
                  label: t("dashboard.breakdown.tabUserNodes"),
                  count: userNodes.length,
                },
                {
                  key: "protocols",
                  label: t("dashboard.breakdown.tabProtocols"),
                  count: protocols.length,
                },
              ] as const
            ).map((item) => (
              <TabsTrigger key={item.key} value={item.key} className="gap-1.5">
                <span>{item.label}</span>
                <span className="font-mono text-[11px] opacity-70 tabular-nums">{item.count}</span>
              </TabsTrigger>
            ))}
          </TabsList>
        </Tabs>

        <div className="flex flex-wrap items-center gap-2">
          {tab === "user_nodes" && (
            <>
              <Select
                value={filterUserId}
                onValueChange={(v) => {
                  setFilterUserId(v || "all")
                  setPage(1)
                }}
              >
                <SelectTrigger className="h-7 w-36 bg-background text-xs">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="all">{t("dashboard.breakdown.allUsers")}</SelectItem>
                  {users.map((u) => (
                    <SelectItem key={u.user_id} value={String(u.user_id)}>
                      {u.username}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
              <Select
                value={filterNodeId}
                onValueChange={(v) => {
                  setFilterNodeId(v || "all")
                  setPage(1)
                }}
              >
                <SelectTrigger className="h-7 w-36 bg-background text-xs">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="all">{t("dashboard.breakdown.allNodes")}</SelectItem>
                  {nodes.map((n) => (
                    <SelectItem key={n.node_id} value={String(n.node_id)}>
                      {n.node_name}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </>
          )}

          <div className="relative w-48 sm:w-56">
            <Search className="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-muted-foreground" />
            <Input
              value={search}
              onChange={(e) => {
                setSearch(e.target.value)
                setPage(1)
              }}
              placeholder={t("dashboard.breakdown.searchPlaceholder")}
              className="h-7 bg-background pr-7 pl-8 text-xs"
            />
            {search && (
              <button
                type="button"
                onClick={() => {
                  setSearch("")
                  setPage(1)
                }}
                aria-label={t("common.clearSearch")}
                className="absolute top-1/2 right-1.5 -translate-y-1/2 rounded p-0.5 text-muted-foreground hover:text-foreground"
              >
                <X className="size-3" />
              </button>
            )}
          </div>
        </div>
      </div>

      <CardContent className="p-0">
        {query.isLoading && !data ? (
          <div className="space-y-2 p-5">
            <Skeleton className="h-10 w-full" />
            <Skeleton className="h-10 w-full" />
            <Skeleton className="h-10 w-full" />
          </div>
        ) : activeTotalCount === 0 ? (
          <div className="py-10 text-center text-xs text-muted-foreground">
            {t("dashboard.breakdown.empty")}
          </div>
        ) : (
          <div className="overflow-x-auto">
            <Table>
              <TableHeader>
                <TableRow>
                  {(tab === "nodes" || tab === "users") && <TableHead className="w-8 px-2" />}
                  <TableHead>
                    {sortButton(
                      "name",
                      tab === "nodes"
                        ? t("dashboard.breakdown.colNode")
                        : tab === "users"
                          ? t("dashboard.breakdown.colUser")
                          : tab === "user_nodes"
                            ? t("dashboard.breakdown.colPair")
                            : t("dashboard.breakdown.colProtocol"),
                      false
                    )}
                  </TableHead>
                  <TableHead className="text-right">
                    {sortButton("upload", t("dashboard.upload"))}
                  </TableHead>
                  <TableHead className="text-right">
                    {sortButton("download", t("dashboard.download"))}
                  </TableHead>
                  <TableHead className="text-right">
                    {sortButton("total", t("dashboard.total"))}
                  </TableHead>
                  <TableHead className="w-36">{t("dashboard.breakdown.colShare")}</TableHead>
                  {tab === "nodes" && (
                    <>
                      <TableHead className="text-right">{bucketUnit}</TableHead>
                      <TableHead className="text-right">
                        {t("dashboard.breakdown.colActiveUsers")}
                      </TableHead>
                    </>
                  )}
                  {tab === "users" && (
                    <>
                      <TableHead className="text-right">
                        {t("dashboard.breakdown.colActiveNodes")}
                      </TableHead>
                      <TableHead className="w-44">{t("dashboard.breakdown.colQuota")}</TableHead>
                    </>
                  )}
                </TableRow>
              </TableHeader>
              <TableBody>
                {tab === "nodes" &&
                  pagedNodes.map((n) => {
                    const expanded = expandedIds.has(n.node_id)
                    const details = userNodesByNode.get(n.node_id) ?? []
                    return (
                      <Fragment key={n.node_id}>
                        <TableRow
                          className={cn(details.length > 0 && "cursor-pointer")}
                          onClick={() => details.length > 0 && toggleExpand(n.node_id)}
                        >
                          <TableCell className="w-8 px-2 text-muted-foreground">
                            {details.length > 0 &&
                              (expanded ? (
                                <ChevronDown className="size-3.5" />
                              ) : (
                                <ChevronRight className="size-3.5" />
                              ))}
                          </TableCell>
                          <TableCell>
                            <div className="flex items-center gap-2">
                              <span
                                className={cn(
                                  "size-2 shrink-0 rounded-full",
                                  n.deleted
                                    ? "bg-muted-foreground/30"
                                    : n.online
                                      ? "bg-success"
                                      : "bg-muted-foreground/50"
                                )}
                              />
                              <span className="font-medium text-foreground">{n.node_name}</span>
                              {n.deleted && (
                                <Badge variant="outline" className="px-1.5 py-0 text-[10px]">
                                  {t("dashboard.breakdown.deletedBadge")}
                                </Badge>
                              )}
                            </div>
                          </TableCell>
                          <TableCell className="text-right font-mono text-xs tabular-nums">
                            {formatBytes(n.upload)}
                          </TableCell>
                          <TableCell className="text-right font-mono text-xs tabular-nums">
                            {formatBytes(n.download)}
                          </TableCell>
                          <TableCell className="text-right font-mono text-xs font-medium tabular-nums">
                            {formatBytes(n.total)}
                          </TableCell>
                          <TableCell>
                            <div className="flex items-center gap-2 text-xs tabular-nums">
                              <div className="h-1.5 flex-1 overflow-hidden rounded-full bg-muted">
                                <div
                                  className="h-full rounded-full bg-primary/80"
                                  style={{ width: `${Math.min(100, Math.max(2, n.share))}%` }}
                                />
                              </div>
                              <span className="w-11 text-right text-muted-foreground">
                                {n.share.toFixed(1)}%
                              </span>
                            </div>
                          </TableCell>
                          <TableCell className="text-right font-mono text-xs text-muted-foreground tabular-nums">
                            {bucketCount > 0 ? formatBytes(Math.round(n.total / bucketCount)) : "-"}
                          </TableCell>
                          <TableCell className="text-right font-mono text-xs tabular-nums">
                            {n.active_users}
                          </TableCell>
                        </TableRow>
                        {expanded && details.length > 0 && (
                          <TableRow className="bg-muted/25 hover:bg-muted/25">
                            <TableCell colSpan={8} className="px-8 py-2.5">
                              <div className="grid gap-1.5 sm:grid-cols-2 lg:grid-cols-3">
                                {details.map((d) => (
                                  <div
                                    key={`${d.node_id}-${d.user_id}`}
                                    className="flex items-center justify-between gap-2 rounded border border-border/60 bg-background px-2.5 py-1 text-xs tabular-nums"
                                  >
                                    <span className="truncate font-medium">{d.username}</span>
                                    <span className="shrink-0 font-mono text-[11px] text-muted-foreground">
                                      {formatBytes(d.total)} (↑{formatBytes(d.upload)} · ↓
                                      {formatBytes(d.download)})
                                    </span>
                                  </div>
                                ))}
                              </div>
                            </TableCell>
                          </TableRow>
                        )}
                      </Fragment>
                    )
                  })}

                {tab === "users" &&
                  pagedUsers.map((u) => {
                    const expanded = expandedIds.has(u.user_id)
                    const details = userNodesByUser.get(u.user_id) ?? []
                    return (
                      <Fragment key={u.user_id}>
                        <TableRow
                          className={cn(details.length > 0 && "cursor-pointer")}
                          onClick={() => details.length > 0 && toggleExpand(u.user_id)}
                        >
                          <TableCell className="w-8 px-2 text-muted-foreground">
                            {details.length > 0 &&
                              (expanded ? (
                                <ChevronDown className="size-3.5" />
                              ) : (
                                <ChevronRight className="size-3.5" />
                              ))}
                          </TableCell>
                          <TableCell className="font-medium text-foreground">
                            {u.username}
                          </TableCell>
                          <TableCell className="text-right font-mono text-xs tabular-nums">
                            {formatBytes(u.upload)}
                          </TableCell>
                          <TableCell className="text-right font-mono text-xs tabular-nums">
                            {formatBytes(u.download)}
                          </TableCell>
                          <TableCell className="text-right font-mono text-xs font-medium tabular-nums">
                            {formatBytes(u.total)}
                          </TableCell>
                          <TableCell>
                            <div className="flex items-center gap-2 text-xs tabular-nums">
                              <div className="h-1.5 flex-1 overflow-hidden rounded-full bg-muted">
                                <div
                                  className="h-full rounded-full bg-primary/80"
                                  style={{ width: `${Math.min(100, Math.max(2, u.share))}%` }}
                                />
                              </div>
                              <span className="w-11 text-right text-muted-foreground">
                                {u.share.toFixed(1)}%
                              </span>
                            </div>
                          </TableCell>
                          <TableCell className="text-right font-mono text-xs tabular-nums">
                            {u.active_nodes}
                          </TableCell>
                          <TableCell>
                            <TrafficProgress used={u.traffic_used} limit={u.traffic_limit} />
                          </TableCell>
                        </TableRow>
                        {expanded && details.length > 0 && (
                          <TableRow className="bg-muted/25 hover:bg-muted/25">
                            <TableCell colSpan={8} className="px-8 py-2.5">
                              <div className="grid gap-1.5 sm:grid-cols-2 lg:grid-cols-3">
                                {details.map((d) => (
                                  <div
                                    key={`${d.user_id}-${d.node_id}`}
                                    className="flex items-center justify-between gap-2 rounded border border-border/60 bg-background px-2.5 py-1 text-xs tabular-nums"
                                  >
                                    <span className="truncate font-medium">{d.node_name}</span>
                                    <span className="shrink-0 font-mono text-[11px] text-muted-foreground">
                                      {formatBytes(d.total)} (↑{formatBytes(d.upload)} · ↓
                                      {formatBytes(d.download)})
                                    </span>
                                  </div>
                                ))}
                              </div>
                            </TableCell>
                          </TableRow>
                        )}
                      </Fragment>
                    )
                  })}

                {tab === "user_nodes" &&
                  pagedUserNodes.map((item) => (
                    <TableRow key={`${item.user_id}-${item.node_id}`}>
                      <TableCell>
                        <div className="flex flex-wrap items-center gap-1.5">
                          <span className="font-medium text-foreground">{item.username}</span>
                          <span className="text-muted-foreground">·</span>
                          <span className="text-foreground">{item.node_name}</span>
                          {item.deleted && (
                            <Badge variant="outline" className="px-1.5 py-0 text-[10px]">
                              {t("dashboard.breakdown.deletedBadge")}
                            </Badge>
                          )}
                        </div>
                      </TableCell>
                      <TableCell className="text-right font-mono text-xs tabular-nums">
                        {formatBytes(item.upload)}
                      </TableCell>
                      <TableCell className="text-right font-mono text-xs tabular-nums">
                        {formatBytes(item.download)}
                      </TableCell>
                      <TableCell className="text-right font-mono text-xs font-medium tabular-nums">
                        {formatBytes(item.total)}
                      </TableCell>
                      <TableCell>
                        <div className="flex items-center gap-2 text-xs tabular-nums">
                          <div className="h-1.5 flex-1 overflow-hidden rounded-full bg-muted">
                            <div
                              className="h-full rounded-full bg-primary/80"
                              style={{ width: `${Math.min(100, Math.max(2, item.share))}%` }}
                            />
                          </div>
                          <span className="w-11 text-right text-muted-foreground">
                            {item.share.toFixed(1)}%
                          </span>
                        </div>
                      </TableCell>
                    </TableRow>
                  ))}

                {tab === "protocols" &&
                  pagedProtocols.map((p) => (
                    <TableRow key={p.protocol}>
                      <TableCell className="font-medium text-foreground">{p.label}</TableCell>
                      <TableCell className="text-right font-mono text-xs tabular-nums">
                        {formatBytes(p.upload)}
                      </TableCell>
                      <TableCell className="text-right font-mono text-xs tabular-nums">
                        {formatBytes(p.download)}
                      </TableCell>
                      <TableCell className="text-right font-mono text-xs font-medium tabular-nums">
                        {formatBytes(p.total)}
                      </TableCell>
                      <TableCell>
                        <div className="flex items-center gap-2 text-xs tabular-nums">
                          <div className="h-1.5 flex-1 overflow-hidden rounded-full bg-muted">
                            <div
                              className="h-full rounded-full bg-primary/80"
                              style={{ width: `${Math.min(100, Math.max(2, p.share))}%` }}
                            />
                          </div>
                          <span className="w-11 text-right text-muted-foreground">
                            {p.share.toFixed(1)}%
                          </span>
                        </div>
                      </TableCell>
                    </TableRow>
                  ))}

                {/* Subtotal Row */}
                <TableRow className="bg-muted/30 font-medium hover:bg-muted/30">
                  {(tab === "nodes" || tab === "users") && <TableCell />}
                  <TableCell className="text-xs text-muted-foreground">
                    {t("dashboard.breakdown.subtotalRow", { count: activeTotalCount })}
                  </TableCell>
                  <TableCell className="text-right font-mono text-xs tabular-nums">
                    {formatBytes(activeTotals.upload)}
                  </TableCell>
                  <TableCell className="text-right font-mono text-xs tabular-nums">
                    {formatBytes(activeTotals.download)}
                  </TableCell>
                  <TableCell className="text-right font-mono text-xs tabular-nums">
                    {formatBytes(activeTotals.total)}
                  </TableCell>
                  <TableCell
                    colSpan={tab === "nodes" || tab === "users" ? 3 : 1}
                    className="text-right text-[11px] text-muted-foreground"
                  >
                    100%
                  </TableCell>
                </TableRow>
              </TableBody>
            </Table>
          </div>
        )}

        <TablePagination
          page={safePage}
          pageSize={pageSize}
          total={activeTotalCount}
          onPageChange={setPage}
          onPageSizeChange={setPageSize}
        />
      </CardContent>
    </Card>
  )
}
