import { Fragment, useMemo, useState } from "react"
import { keepPreviousData, useQuery } from "@tanstack/react-query"
import { useTranslation } from "react-i18next"
import {
  ArrowDown,
  ArrowUp,
  ArrowUpDown,
  CalendarDays,
  ChevronDown,
  ChevronRight,
  Download,
  Search,
  Server,
  Users,
  X,
} from "lucide-react"
import {
  EmptyState,
  ErrorState,
  TablePagination,
  TrafficProgress,
} from "@/components/common/CommonUI"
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
  TableFooter,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table"
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { api, queryKeys } from "@/lib/api"
import { formatBytes } from "@/lib/format"
import type {
  DashboardRangeParams,
  TrafficBreakdownNode,
  TrafficBreakdownRecord,
  TrafficBreakdownRecordItem,
  TrafficBreakdownUser,
  TrafficNodeFilter,
} from "@/lib/types"
import { cn } from "@/lib/utils"

type BreakdownTab = "records" | "nodes" | "users"
type SortField = "bucket" | "total" | "upload" | "download" | "count"
type SortDir = "asc" | "desc"

function csvEscape(val: string | number): string {
  const s = String(val)
  if (s.includes(",") || s.includes('"') || s.includes("\n")) {
    return `"${s.replace(/"/g, '""')}"`
  }
  return s
}

function downloadCsv(filename: string, headers: string[], rows: Array<Array<string | number>>) {
  const lines = [headers.map(csvEscape).join(","), ...rows.map((r) => r.map(csvEscape).join(","))]
  const blob = new Blob([`\uFEFF${lines.join("\n")}`], { type: "text/csv;charset=utf-8;" })
  const url = URL.createObjectURL(blob)
  const a = document.createElement("a")
  a.href = url
  a.download = filename
  a.click()
  URL.revokeObjectURL(url)
}

function SortableHeader({
  label,
  field,
  activeField,
  dir,
  onToggle,
  align = "right",
}: {
  label: string
  field: SortField
  activeField: SortField
  dir: SortDir
  onToggle: (field: SortField) => void
  align?: "left" | "right"
}) {
  const isActive = activeField === field
  return (
    <TableHead className={cn(align === "right" ? "text-right" : "text-left")}>
      <button
        type="button"
        onClick={() => onToggle(field)}
        className={cn(
          "inline-flex items-center gap-1 text-xs font-medium text-muted-foreground transition-colors hover:text-foreground",
          isActive && "text-foreground"
        )}
      >
        <span>{label}</span>
        {isActive ? (
          dir === "desc" ? (
            <ArrowDown className="size-3" />
          ) : (
            <ArrowUp className="size-3" />
          )
        ) : (
          <ArrowUpDown className="size-3 opacity-45" />
        )}
      </button>
    </TableHead>
  )
}

interface FilteredRecordRow {
  bucket: string
  upload: number
  download: number
  total: number
  activeNodes: number
  activeUsers: number
  nodes: TrafficBreakdownRecordItem[]
  users: TrafficBreakdownRecordItem[]
}

export function TrafficBreakdownTableCard({
  rangeParams,
  nodeStatusFilter = "all",
}: {
  rangeParams: DashboardRangeParams
  nodeStatusFilter?: TrafficNodeFilter
}) {
  const { t } = useTranslation()
  const [tab, setTab] = useState<BreakdownTab>("records")
  const [search, setSearch] = useState("")
  const [nodeFilter, setNodeFilter] = useState<string>("all")
  const [userFilter, setUserFilter] = useState<string>("all")
  const [sortField, setSortField] = useState<SortField>("bucket")
  const [sortDir, setSortDir] = useState<SortDir>("desc")
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState(10)
  const [expandedBuckets, setExpandedBuckets] = useState<Record<string, boolean>>({})

  const rangeKey = `${rangeParams.range}:${rangeParams.start ?? ""}:${rangeParams.end ?? ""}:${nodeStatusFilter}`
  const [prevRangeKey, setPrevRangeKey] = useState(rangeKey)
  if (rangeKey !== prevRangeKey) {
    setPrevRangeKey(rangeKey)
    setPage(1)
    setNodeFilter("all")
    setExpandedBuckets({})
  }

  const query = useQuery({
    queryKey: queryKeys.dashboardTrafficBreakdown(
      rangeParams.range,
      rangeParams.start ?? "",
      rangeParams.end ?? "",
      nodeStatusFilter
    ),
    queryFn: ({ signal }) =>
      api.dashboardTrafficBreakdown(
        {
          ...rangeParams,
          nodeFilter: nodeStatusFilter,
        },
        signal
      ),
    placeholderData: keepPreviousData,
    refetchInterval: 30_000,
  })

  const data = query.data
  const bucketCount = Math.max(1, data?.bucket_count ?? 1)
  const avgLabel =
    data?.granularity === "day"
      ? t("dashboard.breakdown.perDayAvg")
      : t("dashboard.breakdown.perHourAvg")

  const handleTabChange = (next: string) => {
    const nextTab = (next as BreakdownTab) || "records"
    setTab(nextTab)
    setSearch("")
    setPage(1)
    if (nextTab === "records") {
      setSortField("bucket")
      setSortDir("desc")
    } else {
      setSortField("total")
      setSortDir("desc")
    }
  }

  const toggleSort = (field: SortField) => {
    if (sortField === field) {
      setSortDir((prev) => (prev === "desc" ? "asc" : "desc"))
    } else {
      setSortField(field)
      setSortDir("desc")
    }
  }

  const toggleExpanded = (bucket: string) => {
    setExpandedBuckets((prev) => ({ ...prev, [bucket]: !prev[bucket] }))
  }

  const nodeOptions = useMemo(() => {
    const items = data?.nodes ?? []
    return items.map((n) => ({
      value: String(n.node_id),
      label: n.deleted ? `${n.node_name} (${t("dashboard.breakdown.deletedBadge")})` : n.node_name,
    }))
  }, [data?.nodes, t])

  const userOptions = useMemo(() => {
    const items = data?.users ?? []
    return items.map((u) => ({
      value: String(u.user_id),
      label: u.username,
    }))
  }, [data?.users])

  const filteredRecords = useMemo<FilteredRecordRow[]>(() => {
    const raw: TrafficBreakdownRecord[] = data?.records ?? []
    const nid = nodeFilter !== "all" ? Number(nodeFilter) : 0
    const uid = userFilter !== "all" ? Number(userFilter) : 0

    const mapped: FilteredRecordRow[] = []
    for (const rec of raw) {
      if (nid > 0) {
        const match = rec.nodes.find((n) => n.id === nid)
        if (!match || match.total <= 0) continue
        mapped.push({
          bucket: rec.bucket,
          upload: match.upload,
          download: match.download,
          total: match.total,
          activeNodes: 1,
          activeUsers: rec.active_users,
          nodes: [match],
          users: rec.users,
        })
      } else if (uid > 0) {
        const match = rec.users.find((u) => u.id === uid)
        if (!match || match.total <= 0) continue
        mapped.push({
          bucket: rec.bucket,
          upload: match.upload,
          download: match.download,
          total: match.total,
          activeNodes: rec.active_nodes,
          activeUsers: 1,
          nodes: rec.nodes,
          users: [match],
        })
      } else {
        mapped.push({
          bucket: rec.bucket,
          upload: rec.upload,
          download: rec.download,
          total: rec.total,
          activeNodes: rec.active_nodes,
          activeUsers: rec.active_users,
          nodes: rec.nodes,
          users: rec.users,
        })
      }
    }

    const factor = sortDir === "desc" ? -1 : 1
    mapped.sort((a, b) => {
      if (sortField === "bucket") {
        return a.bucket === b.bucket ? 0 : (a.bucket > b.bucket ? 1 : -1) * factor
      }
      if (sortField === "upload") return (a.upload - b.upload) * factor
      if (sortField === "download") return (a.download - b.download) * factor
      if (sortField === "count")
        return (a.activeNodes + a.activeUsers - (b.activeNodes + b.activeUsers)) * factor
      return (a.total - b.total) * factor
    })
    return mapped
  }, [data?.records, nodeFilter, userFilter, sortField, sortDir])

  const filteredNodes = useMemo<TrafficBreakdownNode[]>(() => {
    const q = search.trim().toLowerCase()
    const items = (data?.nodes ?? []).filter((n) => !q || n.node_name.toLowerCase().includes(q))
    const factor = sortDir === "desc" ? -1 : 1
    return [...items].sort((a, b) => {
      if (sortField === "upload") return (a.upload - b.upload) * factor
      if (sortField === "download") return (a.download - b.download) * factor
      if (sortField === "count") return (a.active_users - b.active_users) * factor
      return (a.total - b.total) * factor
    })
  }, [data?.nodes, search, sortField, sortDir])

  const filteredUsers = useMemo<TrafficBreakdownUser[]>(() => {
    const q = search.trim().toLowerCase()
    const items = (data?.users ?? []).filter((u) => !q || u.username.toLowerCase().includes(q))
    const factor = sortDir === "desc" ? -1 : 1
    return [...items].sort((a, b) => {
      if (sortField === "upload") return (a.upload - b.upload) * factor
      if (sortField === "download") return (a.download - b.download) * factor
      if (sortField === "count") return (a.active_nodes - b.active_nodes) * factor
      return (a.total - b.total) * factor
    })
  }, [data?.users, search, sortField, sortDir])

  const activeRowsCount =
    tab === "records"
      ? filteredRecords.length
      : tab === "nodes"
        ? filteredNodes.length
        : filteredUsers.length

  const totalPages = Math.max(1, Math.ceil(activeRowsCount / pageSize))
  const safePage = Math.min(page, totalPages)
  const sliceStart = (safePage - 1) * pageSize
  const sliceEnd = sliceStart + pageSize

  const pagedRecords = filteredRecords.slice(sliceStart, sliceEnd)
  const pagedNodes = filteredNodes.slice(sliceStart, sliceEnd)
  const pagedUsers = filteredUsers.slice(sliceStart, sliceEnd)

  const subtotal = useMemo(() => {
    const list =
      tab === "records" ? filteredRecords : tab === "nodes" ? filteredNodes : filteredUsers
    let upload = 0
    let download = 0
    let total = 0
    for (const row of list) {
      upload += row.upload
      download += row.download
      total += row.total
    }
    return { upload, download, total, count: list.length }
  }, [tab, filteredRecords, filteredNodes, filteredUsers])

  const clusterTotal = Math.max(1, data?.summary?.total ?? subtotal.total)

  const handleExport = () => {
    const tag =
      rangeParams.range === "custom" ? `${rangeParams.start}_${rangeParams.end}` : rangeParams.range
    if (tab === "records") {
      downloadCsv(
        `traffic-records-${tag}.csv`,
        [
          t("dashboard.breakdown.colTime"),
          t("dashboard.breakdown.colUpload"),
          t("dashboard.breakdown.colDownload"),
          t("dashboard.breakdown.colTotal"),
          t("dashboard.breakdown.colActiveNodes"),
          t("dashboard.breakdown.colActiveUsers"),
        ],
        filteredRecords.map((r) => [
          r.bucket,
          r.upload,
          r.download,
          r.total,
          r.activeNodes,
          r.activeUsers,
        ])
      )
      return
    }
    if (tab === "nodes") {
      downloadCsv(
        `traffic-nodes-${tag}.csv`,
        [
          t("dashboard.breakdown.colNode"),
          t("dashboard.breakdown.colUpload"),
          t("dashboard.breakdown.colDownload"),
          t("dashboard.breakdown.colTotal"),
          t("dashboard.breakdown.colActiveUsers"),
        ],
        filteredNodes.map((n) => [n.node_name, n.upload, n.download, n.total, n.active_users])
      )
      return
    }
    downloadCsv(
      `traffic-users-${tag}.csv`,
      [
        t("dashboard.breakdown.colUser"),
        t("dashboard.breakdown.colUpload"),
        t("dashboard.breakdown.colDownload"),
        t("dashboard.breakdown.colTotal"),
        t("dashboard.breakdown.colActiveNodes"),
      ],
      filteredUsers.map((u) => [u.username, u.upload, u.download, u.total, u.active_nodes])
    )
  }

  return (
    <Card className="gap-3 py-4">
      <CardHeader className="px-5 pb-0">
        <div className="flex flex-wrap items-start justify-between gap-3">
          <div className="min-w-0">
            <CardTitle className="flex items-center gap-1.5 text-sm font-semibold">
              <CalendarDays className="size-3.5 text-muted-foreground" />
              {t("dashboard.breakdown.title")}
            </CardTitle>
            <CardDescription className="text-xs">{t("dashboard.breakdown.desc")}</CardDescription>
          </div>

          <div className="flex flex-wrap items-center gap-2">
            <Tabs value={tab} onValueChange={handleTabChange}>
              <TabsList size="sm">
                <TabsTrigger value="records">{t("dashboard.breakdown.tabRecords")}</TabsTrigger>
                <TabsTrigger value="nodes">{t("dashboard.breakdown.tabNodes")}</TabsTrigger>
                <TabsTrigger value="users">{t("dashboard.breakdown.tabUsers")}</TabsTrigger>
              </TabsList>
            </Tabs>
            <Button
              type="button"
              size="sm"
              variant="outline"
              className="h-8 gap-1.5 px-2.5 text-xs"
              onClick={handleExport}
              disabled={activeRowsCount === 0}
            >
              <Download className="size-3.5" />
              {t("dashboard.breakdown.exportCsv")}
            </Button>
          </div>
        </div>
      </CardHeader>

      <CardContent className="space-y-3 px-5">
        {/* Toolbar filters */}
        <div className="flex flex-wrap items-center justify-between gap-2">
          {tab === "records" ? (
            <div className="flex flex-wrap items-center gap-2">
              <Select
                value={nodeFilter}
                onValueChange={(v) => {
                  const next = v ?? "all"
                  setNodeFilter(next)
                  if (next !== "all") setUserFilter("all")
                  setPage(1)
                }}
              >
                <SelectTrigger className="h-8 w-44 text-xs">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="all">{t("dashboard.breakdown.allNodes")}</SelectItem>
                  {nodeOptions.map((opt) => (
                    <SelectItem key={opt.value} value={opt.value}>
                      {opt.label}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>

              <Select
                value={userFilter}
                onValueChange={(v) => {
                  const next = v ?? "all"
                  setUserFilter(next)
                  if (next !== "all") setNodeFilter("all")
                  setPage(1)
                }}
              >
                <SelectTrigger className="h-8 w-44 text-xs">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="all">{t("dashboard.breakdown.allUsers")}</SelectItem>
                  {userOptions.map((opt) => (
                    <SelectItem key={opt.value} value={opt.value}>
                      {opt.label}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
          ) : (
            <div className="relative w-full sm:w-64">
              <Search className="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-muted-foreground" />
              <Input
                value={search}
                onChange={(e) => {
                  setSearch(e.target.value)
                  setPage(1)
                }}
                placeholder={t("dashboard.breakdown.searchPlaceholder")}
                className="h-8 pl-8 pr-7 text-xs"
              />
              {search && (
                <button
                  type="button"
                  onClick={() => {
                    setSearch("")
                    setPage(1)
                  }}
                  aria-label={t("common.clearSearch")}
                  className="absolute top-1/2 right-2 -translate-y-1/2 rounded-sm p-0.5 text-muted-foreground hover:text-foreground"
                >
                  <X className="size-3.5" />
                </button>
              )}
            </div>
          )}

          {data?.summary && (
            <div className="flex flex-wrap items-center gap-3 text-xs text-muted-foreground tabular-nums">
              <span>
                {t("dashboard.metricUpload")}:{" "}
                <strong className="font-medium text-foreground">
                  {formatBytes(data.summary.upload)}
                </strong>
              </span>
              <span>
                {t("dashboard.metricDownload")}:{" "}
                <strong className="font-medium text-foreground">
                  {formatBytes(data.summary.download)}
                </strong>
              </span>
              <span>
                {t("dashboard.metricTotal")}:{" "}
                <strong className="font-medium text-foreground">
                  {formatBytes(data.summary.total)}
                </strong>
              </span>
            </div>
          )}
        </div>

        {query.isError ? (
          <ErrorState message={query.error.message} onRetry={() => query.refetch()} />
        ) : query.isLoading ? (
          <div className="space-y-2">
            <Skeleton className="h-10 w-full" />
            <Skeleton className="h-10 w-full" />
            <Skeleton className="h-10 w-full" />
          </div>
        ) : activeRowsCount === 0 ? (
          <EmptyState
            className="py-8"
            icon={<CalendarDays className="size-4" />}
            title={t("dashboard.breakdown.empty")}
            description=""
          />
        ) : (
          <>
            <div className="overflow-x-auto rounded-lg border border-border">
              <Table>
                <TableHeader>
                  {tab === "records" ? (
                    <TableRow className="bg-muted/35 hover:bg-muted/35">
                      <TableHead className="w-8 px-2" />
                      <SortableHeader
                        align="left"
                        label={t("dashboard.breakdown.colTime")}
                        field="bucket"
                        activeField={sortField}
                        dir={sortDir}
                        onToggle={toggleSort}
                      />
                      <SortableHeader
                        label={t("dashboard.breakdown.colUpload")}
                        field="upload"
                        activeField={sortField}
                        dir={sortDir}
                        onToggle={toggleSort}
                      />
                      <SortableHeader
                        label={t("dashboard.breakdown.colDownload")}
                        field="download"
                        activeField={sortField}
                        dir={sortDir}
                        onToggle={toggleSort}
                      />
                      <SortableHeader
                        label={t("dashboard.breakdown.colTotal")}
                        field="total"
                        activeField={sortField}
                        dir={sortDir}
                        onToggle={toggleSort}
                      />
                      <SortableHeader
                        label={t("dashboard.breakdown.colBreakdown")}
                        field="count"
                        activeField={sortField}
                        dir={sortDir}
                        onToggle={toggleSort}
                      />
                    </TableRow>
                  ) : tab === "nodes" ? (
                    <TableRow className="bg-muted/35 hover:bg-muted/35">
                      <TableHead className="text-xs font-medium text-muted-foreground">
                        {t("dashboard.breakdown.colNode")}
                      </TableHead>
                      <SortableHeader
                        label={t("dashboard.breakdown.colUpload")}
                        field="upload"
                        activeField={sortField}
                        dir={sortDir}
                        onToggle={toggleSort}
                      />
                      <SortableHeader
                        label={t("dashboard.breakdown.colDownload")}
                        field="download"
                        activeField={sortField}
                        dir={sortDir}
                        onToggle={toggleSort}
                      />
                      <SortableHeader
                        label={t("dashboard.breakdown.colTotal")}
                        field="total"
                        activeField={sortField}
                        dir={sortDir}
                        onToggle={toggleSort}
                      />
                      <TableHead className="text-right text-xs font-medium text-muted-foreground">
                        {avgLabel}
                      </TableHead>
                      <TableHead className="text-right text-xs font-medium text-muted-foreground">
                        {t("dashboard.breakdown.colShare")}
                      </TableHead>
                      <SortableHeader
                        label={t("dashboard.breakdown.colActiveUsers")}
                        field="count"
                        activeField={sortField}
                        dir={sortDir}
                        onToggle={toggleSort}
                      />
                    </TableRow>
                  ) : (
                    <TableRow className="bg-muted/35 hover:bg-muted/35">
                      <TableHead className="text-xs font-medium text-muted-foreground">
                        {t("dashboard.breakdown.colUser")}
                      </TableHead>
                      <SortableHeader
                        label={t("dashboard.breakdown.colUpload")}
                        field="upload"
                        activeField={sortField}
                        dir={sortDir}
                        onToggle={toggleSort}
                      />
                      <SortableHeader
                        label={t("dashboard.breakdown.colDownload")}
                        field="download"
                        activeField={sortField}
                        dir={sortDir}
                        onToggle={toggleSort}
                      />
                      <SortableHeader
                        label={t("dashboard.breakdown.colTotal")}
                        field="total"
                        activeField={sortField}
                        dir={sortDir}
                        onToggle={toggleSort}
                      />
                      <TableHead className="text-right text-xs font-medium text-muted-foreground">
                        {avgLabel}
                      </TableHead>
                      <TableHead className="text-right text-xs font-medium text-muted-foreground">
                        {t("dashboard.breakdown.colShare")}
                      </TableHead>
                      <SortableHeader
                        label={t("dashboard.breakdown.colActiveNodes")}
                        field="count"
                        activeField={sortField}
                        dir={sortDir}
                        onToggle={toggleSort}
                      />
                      <TableHead className="min-w-36 text-xs font-medium text-muted-foreground">
                        {t("dashboard.breakdown.colQuota")}
                      </TableHead>
                    </TableRow>
                  )}
                </TableHeader>

                <TableBody>
                  {tab === "records" &&
                    pagedRecords.map((rec) => {
                      const isExpanded = Boolean(expandedBuckets[rec.bucket])
                      return (
                        <Fragment key={rec.bucket}>
                          <TableRow
                            className="cursor-pointer transition-colors hover:bg-muted/40"
                            onClick={() => toggleExpanded(rec.bucket)}
                          >
                            <TableCell className="w-8 px-2">
                              <button
                                type="button"
                                aria-label={rec.bucket}
                                onClick={(e) => {
                                  e.stopPropagation()
                                  toggleExpanded(rec.bucket)
                                }}
                                className="inline-flex size-6 items-center justify-center rounded-sm text-muted-foreground hover:bg-muted hover:text-foreground"
                              >
                                {isExpanded ? (
                                  <ChevronDown className="size-3.5" />
                                ) : (
                                  <ChevronRight className="size-3.5" />
                                )}
                              </button>
                            </TableCell>
                            <TableCell className="font-mono text-xs font-medium tabular-nums">
                              {rec.bucket}
                            </TableCell>
                            <TableCell className="text-right text-xs text-muted-foreground tabular-nums">
                              {formatBytes(rec.upload)}
                            </TableCell>
                            <TableCell className="text-right text-xs text-muted-foreground tabular-nums">
                              {formatBytes(rec.download)}
                            </TableCell>
                            <TableCell className="text-right text-xs font-semibold tabular-nums">
                              {formatBytes(rec.total)}
                            </TableCell>
                            <TableCell className="text-right text-xs text-muted-foreground tabular-nums">
                              {t("dashboard.breakdown.activeCount", {
                                nodes: rec.activeNodes,
                                users: rec.activeUsers,
                              })}
                            </TableCell>
                          </TableRow>

                          {isExpanded && (
                            <TableRow className="bg-muted/20 hover:bg-muted/20">
                              <TableCell colSpan={6} className="px-4 py-3">
                                <div className="grid gap-4 md:grid-cols-2">
                                  <RecordDetailList
                                    title={t("dashboard.breakdown.nodesSection")}
                                    icon={<Server className="size-3.5 text-muted-foreground" />}
                                    items={rec.nodes}
                                    parentTotal={rec.total}
                                    emptyLabel={t("dashboard.breakdown.noDetail")}
                                    deletedLabel={t("dashboard.breakdown.deletedBadge")}
                                  />
                                  <RecordDetailList
                                    title={t("dashboard.breakdown.usersSection")}
                                    icon={<Users className="size-3.5 text-muted-foreground" />}
                                    items={rec.users}
                                    parentTotal={rec.total}
                                    emptyLabel={t("dashboard.breakdown.noDetail")}
                                    deletedLabel={t("dashboard.breakdown.deletedBadge")}
                                  />
                                </div>
                              </TableCell>
                            </TableRow>
                          )}
                        </Fragment>
                      )
                    })}

                  {tab === "nodes" &&
                    pagedNodes.map((n) => {
                      const pct = Math.round((n.total / clusterTotal) * 1000) / 10
                      return (
                        <TableRow key={n.node_id}>
                          <TableCell className="text-xs font-medium">
                            <div className="flex items-center gap-1.5">
                              <span
                                className={cn(
                                  "size-2 shrink-0 rounded-full",
                                  n.deleted
                                    ? "bg-muted-foreground/40"
                                    : n.online
                                      ? "bg-success"
                                      : "bg-muted-foreground/60"
                                )}
                              />
                              <span className="truncate">{n.node_name}</span>
                              {n.deleted ? (
                                <Badge variant="outline" className="px-1 py-0 text-[10px]">
                                  {t("dashboard.breakdown.deletedBadge")}
                                </Badge>
                              ) : n.node_status === "expired" ? (
                                <Badge
                                  variant="outline"
                                  className="border-destructive/40 px-1 py-0 text-[10px] text-destructive"
                                >
                                  {t("nodes.expired")}
                                </Badge>
                              ) : n.node_status === "disabled" ? (
                                <Badge variant="outline" className="px-1 py-0 text-[10px]">
                                  {t("common.disabled")}
                                </Badge>
                              ) : null}
                            </div>
                          </TableCell>
                          <TableCell className="text-right text-xs text-muted-foreground tabular-nums">
                            {formatBytes(n.upload)}
                          </TableCell>
                          <TableCell className="text-right text-xs text-muted-foreground tabular-nums">
                            {formatBytes(n.download)}
                          </TableCell>
                          <TableCell className="text-right text-xs font-semibold tabular-nums">
                            {formatBytes(n.total)}
                          </TableCell>
                          <TableCell className="text-right text-xs text-muted-foreground tabular-nums">
                            {formatBytes(Math.round(n.total / bucketCount))}
                          </TableCell>
                          <TableCell className="text-right text-xs text-muted-foreground tabular-nums">
                            {pct}%
                          </TableCell>
                          <TableCell className="text-right text-xs text-muted-foreground tabular-nums">
                            {n.active_users}
                          </TableCell>
                        </TableRow>
                      )
                    })}

                  {tab === "users" &&
                    pagedUsers.map((u) => {
                      const pct = Math.round((u.total / clusterTotal) * 1000) / 10
                      return (
                        <TableRow key={u.user_id}>
                          <TableCell className="text-xs font-medium">{u.username}</TableCell>
                          <TableCell className="text-right text-xs text-muted-foreground tabular-nums">
                            {formatBytes(u.upload)}
                          </TableCell>
                          <TableCell className="text-right text-xs text-muted-foreground tabular-nums">
                            {formatBytes(u.download)}
                          </TableCell>
                          <TableCell className="text-right text-xs font-semibold tabular-nums">
                            {formatBytes(u.total)}
                          </TableCell>
                          <TableCell className="text-right text-xs text-muted-foreground tabular-nums">
                            {formatBytes(Math.round(u.total / bucketCount))}
                          </TableCell>
                          <TableCell className="text-right text-xs text-muted-foreground tabular-nums">
                            {pct}%
                          </TableCell>
                          <TableCell className="text-right text-xs text-muted-foreground tabular-nums">
                            {u.active_nodes}
                          </TableCell>
                          <TableCell>
                            <TrafficProgress used={u.traffic_used} limit={u.traffic_limit} />
                          </TableCell>
                        </TableRow>
                      )
                    })}
                </TableBody>

                <TableFooter>
                  <TableRow className="bg-muted/30 text-xs font-medium">
                    {tab === "records" ? (
                      <>
                        <TableCell colSpan={2}>
                          {t("dashboard.breakdown.subtotalRow", { count: subtotal.count })}
                        </TableCell>
                        <TableCell className="text-right tabular-nums">
                          {formatBytes(subtotal.upload)}
                        </TableCell>
                        <TableCell className="text-right tabular-nums">
                          {formatBytes(subtotal.download)}
                        </TableCell>
                        <TableCell className="text-right tabular-nums">
                          {formatBytes(subtotal.total)}
                        </TableCell>
                        <TableCell />
                      </>
                    ) : (
                      <>
                        <TableCell>
                          {t("dashboard.breakdown.subtotalRow", { count: subtotal.count })}
                        </TableCell>
                        <TableCell className="text-right tabular-nums">
                          {formatBytes(subtotal.upload)}
                        </TableCell>
                        <TableCell className="text-right tabular-nums">
                          {formatBytes(subtotal.download)}
                        </TableCell>
                        <TableCell className="text-right tabular-nums">
                          {formatBytes(subtotal.total)}
                        </TableCell>
                        <TableCell colSpan={tab === "users" ? 4 : 3} />
                      </>
                    )}
                  </TableRow>
                </TableFooter>
              </Table>
            </div>

            <TablePagination
              total={activeRowsCount}
              page={safePage}
              pageSize={pageSize}
              onPageChange={setPage}
              onPageSizeChange={(nextSize) => {
                setPageSize(nextSize)
                setPage(1)
              }}
            />
          </>
        )}
      </CardContent>
    </Card>
  )
}

function RecordDetailList({
  title,
  icon,
  items,
  parentTotal,
  emptyLabel,
  deletedLabel,
}: {
  title: string
  icon: React.ReactNode
  items: TrafficBreakdownRecordItem[]
  parentTotal: number
  emptyLabel: string
  deletedLabel: string
}) {
  const denom = Math.max(1, parentTotal)
  return (
    <div className="space-y-2 rounded-md border border-border bg-card p-3">
      <div className="flex items-center justify-between text-xs font-medium text-foreground">
        <span className="flex items-center gap-1.5">
          {icon}
          {title}
        </span>
        <span className="text-[11px] text-muted-foreground tabular-nums">{items.length}</span>
      </div>
      {items.length === 0 ? (
        <p className="py-2 text-xs text-muted-foreground">{emptyLabel}</p>
      ) : (
        <div className="max-h-44 space-y-1.5 overflow-y-auto pr-1">
          {items.map((item) => {
            const pct = Math.min(100, Math.round((item.total / denom) * 1000) / 10)
            return (
              <div
                key={item.id}
                className="flex items-center justify-between gap-2 text-xs tabular-nums"
              >
                <div className="flex min-w-0 items-center gap-1.5">
                  <span className="truncate font-medium text-foreground">{item.name}</span>
                  {item.deleted && (
                    <Badge variant="outline" className="px-1 py-0 text-[10px]">
                      {deletedLabel}
                    </Badge>
                  )}
                </div>
                <div className="flex shrink-0 items-center gap-2 whitespace-nowrap text-muted-foreground">
                  <span className="hidden sm:inline">
                    ↑{formatBytes(item.upload)} · ↓{formatBytes(item.download)}
                  </span>
                  <span className="font-medium text-foreground">{formatBytes(item.total)}</span>
                  <span className="w-11 text-right text-[11px]">({pct}%)</span>
                </div>
              </div>
            )
          })}
        </div>
      )}
    </div>
  )
}
