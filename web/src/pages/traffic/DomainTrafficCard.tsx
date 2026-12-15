import { Fragment, useMemo, useState } from "react"
import { keepPreviousData, useQuery } from "@tanstack/react-query"
import { useTranslation } from "react-i18next"
import { Link } from "react-router-dom"
import {
  ArrowDown,
  ArrowUp,
  ArrowUpDown,
  ChevronDown,
  ChevronRight,
  Download,
  Globe,
  Search,
  Settings,
  X,
} from "lucide-react"
import { EmptyState, ErrorState, TablePagination } from "@/components/common/CommonUI"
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
import { formatBytes, getUserDisplayName } from "@/lib/format"
import { useDebouncedValue } from "@/lib/useDebouncedValue"
import type {
  DashboardRangeParams,
  DomainTrafficDetail,
  DomainTrafficStat,
  TrafficNodeFilter,
  TrafficNodeStatus,
} from "@/lib/types"
import { cn } from "@/lib/utils"

type DomainViewMode = "summary" | "details"
type DomainEntryFilter = "all" | "domain" | "ip"
type SortField = "total" | "upload" | "download"
type SortDir = "asc" | "desc"

const IPV4_RE = /^\d{1,3}(?:\.\d{1,3}){3}$/

function isIpTarget(target: string): boolean {
  return target === "_ip_" || IPV4_RE.test(target) || target.includes(":")
}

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
}: {
  label: string
  field: SortField
  activeField: SortField
  dir: SortDir
  onToggle: (field: SortField) => void
}) {
  const isActive = activeField === field
  return (
    <TableHead className="text-right">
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

function NodeStatusBadge({ status }: { status: TrafficNodeStatus }) {
  const { t } = useTranslation()
  if (status === "deleted") {
    return (
      <Badge variant="outline" className="px-1 py-0 text-[10px]">
        {t("dashboard.breakdown.deletedBadge")}
      </Badge>
    )
  }
  if (status === "expired") {
    return (
      <Badge
        variant="outline"
        className="border-destructive/40 px-1 py-0 text-[10px] text-destructive"
      >
        {t("nodes.expired")}
      </Badge>
    )
  }
  if (status === "disabled") {
    return (
      <Badge variant="outline" className="px-1 py-0 text-[10px]">
        {t("common.disabled")}
      </Badge>
    )
  }
  return null
}

export function DomainTrafficCard({
  rangeParams,
  nodeStatusFilter,
}: {
  rangeParams: DashboardRangeParams
  nodeStatusFilter: TrafficNodeFilter
}) {
  const { t } = useTranslation()
  const [viewMode, setViewMode] = useState<DomainViewMode>("summary")
  const [entryFilter, setEntryFilter] = useState<DomainEntryFilter>("all")
  const [search, setSearch] = useState("")
  const [nodeId, setNodeId] = useState<string>("all")
  const [userId, setUserId] = useState<string>("all")
  const [sortField, setSortField] = useState<SortField>("total")
  const [sortDir, setSortDir] = useState<SortDir>("desc")
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState(20)
  const [expandedDomains, setExpandedDomains] = useState<Record<string, boolean>>({})

  const filterKey = `${rangeParams.range}:${rangeParams.start ?? ""}:${rangeParams.end ?? ""}:${nodeStatusFilter}`
  const [prevFilterKey, setPrevFilterKey] = useState(filterKey)
  if (filterKey !== prevFilterKey) {
    setPrevFilterKey(filterKey)
    setPage(1)
    setExpandedDomains({})
  }

  const nodesQuery = useQuery({
    queryKey: queryKeys.nodes,
    queryFn: api.listNodes,
  })
  const usersQuery = useQuery({
    queryKey: queryKeys.users,
    queryFn: api.listUsers,
  })

  const selectedNodeId = nodeId !== "all" ? Number(nodeId) : 0
  const selectedUserId = userId !== "all" ? Number(userId) : 0
  const debouncedSearch = useDebouncedValue(search.trim(), 280)

  const query = useQuery({
    queryKey: queryKeys.dashboardTrafficDomains(
      rangeParams.range,
      rangeParams.start ?? "",
      rangeParams.end ?? "",
      nodeStatusFilter,
      selectedNodeId,
      selectedUserId,
      debouncedSearch
    ),
    queryFn: ({ signal }) =>
      api.dashboardTrafficDomains(
        {
          ...rangeParams,
          nodeFilter: nodeStatusFilter,
          nodeId: selectedNodeId,
          userId: selectedUserId,
          search: debouncedSearch,
          limit: 200,
        },
        signal
      ),
    placeholderData: keepPreviousData,
    refetchInterval: 30_000,
  })

  const data = query.data

  const formatDomainLabel = (domain: string) => {
    if (domain === "_ip_") return t("traffic.domains.directIp")
    if (domain === "_other_") return t("traffic.domains.other")
    return domain
  }

  const toggleSort = (field: SortField) => {
    if (sortField === field) {
      setSortDir((prev) => (prev === "desc" ? "asc" : "desc"))
    } else {
      setSortField(field)
      setSortDir("desc")
    }
    setPage(1)
  }

  const sortedDomains = useMemo<DomainTrafficStat[]>(() => {
    const items = (data?.domains ?? []).filter((d) => {
      if (entryFilter === "all") return true
      const ip = isIpTarget(d.domain)
      return entryFilter === "ip" ? ip : !ip
    })
    const factor = sortDir === "desc" ? -1 : 1
    items.sort((a, b) => {
      const av = sortField === "upload" ? a.upload : sortField === "download" ? a.download : a.total
      const bv = sortField === "upload" ? b.upload : sortField === "download" ? b.download : b.total
      if (av !== bv) return (av - bv) * factor
      return a.domain.localeCompare(b.domain)
    })
    return items
  }, [data?.domains, entryFilter, sortField, sortDir])

  const sortedDetails = useMemo<DomainTrafficDetail[]>(() => {
    const items = (data?.details ?? []).filter((d) => {
      if (entryFilter === "all") return true
      const ip = isIpTarget(d.domain)
      return entryFilter === "ip" ? ip : !ip
    })
    const factor = sortDir === "desc" ? -1 : 1
    items.sort((a, b) => {
      const av = sortField === "upload" ? a.upload : sortField === "download" ? a.download : a.total
      const bv = sortField === "upload" ? b.upload : sortField === "download" ? b.download : b.total
      if (av !== bv) return (av - bv) * factor
      return a.domain.localeCompare(b.domain)
    })
    return items
  }, [data?.details, entryFilter, sortField, sortDir])

  const filteredSummary = useMemo(() => {
    if (entryFilter === "all" && data?.summary) {
      return data.summary
    }
    let upload = 0
    let download = 0
    let total = 0
    for (const d of sortedDomains) {
      upload += d.upload
      download += d.download
      total += d.total
    }
    return { upload, download, total }
  }, [entryFilter, data?.summary, sortedDomains])

  const totalBytes = Math.max(1, filteredSummary.total)

  const detailsByDomain = useMemo(() => {
    const map = new Map<string, DomainTrafficDetail[]>()
    for (const d of data?.details ?? []) {
      let arr = map.get(d.domain)
      if (!arr) {
        arr = []
        map.set(d.domain, arr)
      }
      arr.push(d)
    }
    return map
  }, [data?.details])

  const activeTotalCount = viewMode === "summary" ? sortedDomains.length : sortedDetails.length
  const totalPages = Math.max(1, Math.ceil(activeTotalCount / pageSize))
  const safePage = Math.min(page, totalPages)
  const sliceStart = (safePage - 1) * pageSize
  const sliceEnd = sliceStart + pageSize
  const pagedDomains = sortedDomains.slice(sliceStart, sliceEnd)
  const pagedDetails = sortedDetails.slice(sliceStart, sliceEnd)

  const handleExport = () => {
    const suffix =
      rangeParams.range === "custom" && rangeParams.start && rangeParams.end
        ? `${rangeParams.start}_${rangeParams.end}`
        : rangeParams.range
    if (viewMode === "summary") {
      downloadCsv(
        `mihob-domains-${suffix}.csv`,
        [
          t("traffic.domains.colDomain"),
          t("traffic.domains.colNodes"),
          t("traffic.domains.colUsers"),
          t("dashboard.upload"),
          t("dashboard.download"),
          t("dashboard.metricTotal"),
        ],
        sortedDomains.map((d) => [
          formatDomainLabel(d.domain),
          d.node_count,
          d.user_count,
          d.upload,
          d.download,
          d.total,
        ])
      )
      return
    }
    downloadCsv(
      `mihob-domain-details-${suffix}.csv`,
      [
        t("traffic.domains.colDomain"),
        t("traffic.domains.colNode"),
        t("traffic.domains.colUser"),
        t("dashboard.upload"),
        t("dashboard.download"),
        t("dashboard.metricTotal"),
      ],
      sortedDetails.map((d) => [
        formatDomainLabel(d.domain),
        d.node_name,
        d.username || "-",
        d.upload,
        d.download,
        d.total,
      ])
    )
  }

  return (
    <Card className="gap-3 py-4">
      <CardHeader className="px-5 pb-0">
        <div className="flex flex-wrap items-start justify-between gap-3">
          <div className="space-y-0.5">
            <CardTitle className="flex items-center gap-2 text-sm font-medium">
              <Globe className="size-4 text-muted-foreground" />
              <span>{t("traffic.domains.title")}</span>
              {data && (
                <Badge variant="secondary" className="font-mono text-[11px] font-normal">
                  {data.enabled
                    ? t("traffic.domains.retentionBadge", { days: data.retention_days })
                    : t("traffic.domains.disabledBadge")}
                </Badge>
              )}
            </CardTitle>
            <CardDescription className="text-xs">{t("traffic.domains.desc")}</CardDescription>
          </div>

          <div className="flex flex-wrap items-center gap-2">
            <Tabs
              value={viewMode}
              onValueChange={(v) => {
                setViewMode((v as DomainViewMode) || "summary")
                setPage(1)
              }}
            >
              <TabsList size="xs">
                <TabsTrigger value="summary">{t("traffic.domains.viewSummary")}</TabsTrigger>
                <TabsTrigger value="details">{t("traffic.domains.viewDetails")}</TabsTrigger>
              </TabsList>
            </Tabs>
            <Button
              type="button"
              variant="outline"
              size="sm"
              className="h-8 text-xs"
              disabled={activeTotalCount === 0}
              onClick={handleExport}
            >
              <Download className="mr-1.5 size-3.5" />
              {t("dashboard.breakdown.exportCsv")}
            </Button>
          </div>
        </div>
      </CardHeader>

      <CardContent className="space-y-4 px-5">
        {data && !data.enabled && (
          <div className="flex flex-wrap items-center justify-between gap-3 rounded-md border border-border bg-muted/30 px-3.5 py-2.5 text-xs">
            <span className="text-muted-foreground">{t("traffic.domains.disabledNotice")}</span>
            <Button
              variant="outline"
              size="sm"
              className="h-7 shrink-0 text-xs"
              render={<Link to="/settings?tab=database" />}
              nativeButton={false}
            >
              <Settings className="mr-1.5 size-3" />
              {t("traffic.domains.goToSettings")}
            </Button>
          </div>
        )}

        {/* Filter Toolbar */}
        <div className="flex flex-wrap items-center gap-2.5">
          <div className="relative w-full sm:w-56">
            <Search className="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-muted-foreground" />
            <Input
              value={search}
              onChange={(e) => {
                setSearch(e.target.value)
                setPage(1)
              }}
              placeholder={t("traffic.domains.searchPlaceholder")}
              className="h-8 pr-7 pl-8 text-xs"
            />
            {search && (
              <Button
                type="button"
                variant="ghost"
                size="icon"
                className="absolute top-1/2 right-0.5 size-7 -translate-y-1/2 text-muted-foreground hover:text-foreground"
                onClick={() => {
                  setSearch("")
                  setPage(1)
                }}
                aria-label={t("common.clearSearch")}
              >
                <X className="size-3" />
              </Button>
            )}
          </div>

          <Select
            value={nodeId}
            onValueChange={(v) => {
              setNodeId(v ?? "all")
              setPage(1)
            }}
          >
            <SelectTrigger className="h-8 w-full text-xs sm:w-44">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="all">{t("traffic.domains.allNodes")}</SelectItem>
              {(nodesQuery.data ?? []).map((n) => (
                <SelectItem key={n.id} value={String(n.id)}>
                  {n.name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>

          <Select
            value={userId}
            onValueChange={(v) => {
              setUserId(v ?? "all")
              setPage(1)
            }}
          >
            <SelectTrigger className="h-8 w-full text-xs sm:w-44">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="all">{t("traffic.domains.allUsers")}</SelectItem>
              {(usersQuery.data ?? []).map((u) => (
                <SelectItem key={u.id} value={String(u.id)}>
                  {getUserDisplayName(u)}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>

          <Tabs
            value={entryFilter}
            onValueChange={(v) => {
              setEntryFilter((v as DomainEntryFilter) || "all")
              setPage(1)
            }}
          >
            <TabsList size="xs">
              <TabsTrigger value="all">{t("traffic.domains.typeAll")}</TabsTrigger>
              <TabsTrigger value="domain">{t("traffic.domains.typeDomain")}</TabsTrigger>
              <TabsTrigger value="ip">{t("traffic.domains.typeIp")}</TabsTrigger>
            </TabsList>
          </Tabs>

          {filteredSummary.total > 0 && (
            <div className="ml-auto flex items-center gap-3 text-xs text-muted-foreground tabular-nums">
              <span>
                {t("dashboard.upload")}:{" "}
                <strong className="font-medium text-foreground">
                  {formatBytes(filteredSummary.upload)}
                </strong>
              </span>
              <span>
                {t("dashboard.download")}:{" "}
                <strong className="font-medium text-foreground">
                  {formatBytes(filteredSummary.download)}
                </strong>
              </span>
              <span>
                {t("dashboard.metricTotal")}:{" "}
                <strong className="font-medium text-foreground">
                  {formatBytes(filteredSummary.total)}
                </strong>
              </span>
            </div>
          )}
        </div>

        {/* Table Body */}
        {query.isError ? (
          <ErrorState message={query.error.message} onRetry={() => query.refetch()} />
        ) : query.isLoading ? (
          <div className="space-y-2">
            <Skeleton className="h-9 w-full" />
            <Skeleton className="h-9 w-full" />
            <Skeleton className="h-9 w-full" />
            <Skeleton className="h-9 w-full" />
          </div>
        ) : activeTotalCount === 0 ? (
          <EmptyState
            icon={<Globe className="size-5" />}
            title={t("traffic.domains.emptyTitle")}
            description={
              data?.enabled ? t("traffic.domains.emptyDesc") : t("traffic.domains.disabledNotice")
            }
          />
        ) : viewMode === "summary" ? (
          <div className="overflow-x-auto rounded-md border border-border">
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead className="w-8" />
                  <TableHead>{t("traffic.domains.colDomain")}</TableHead>
                  <TableHead className="text-right">{t("traffic.domains.colNodes")}</TableHead>
                  <TableHead className="text-right">{t("traffic.domains.colUsers")}</TableHead>
                  <SortableHeader
                    label={t("dashboard.upload")}
                    field="upload"
                    activeField={sortField}
                    dir={sortDir}
                    onToggle={toggleSort}
                  />
                  <SortableHeader
                    label={t("dashboard.download")}
                    field="download"
                    activeField={sortField}
                    dir={sortDir}
                    onToggle={toggleSort}
                  />
                  <SortableHeader
                    label={t("dashboard.metricTotal")}
                    field="total"
                    activeField={sortField}
                    dir={sortDir}
                    onToggle={toggleSort}
                  />
                  <TableHead className="w-32 text-right">{t("traffic.domains.colShare")}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {pagedDomains.map((item) => {
                  const pct = Math.min(100, (item.total / totalBytes) * 100)
                  const isOpen = Boolean(expandedDomains[item.domain])
                  const subItems = detailsByDomain.get(item.domain) ?? []
                  return (
                    <Fragment key={item.domain}>
                      <TableRow
                        className="cursor-pointer"
                        onClick={() =>
                          setExpandedDomains((prev) => ({
                            ...prev,
                            [item.domain]: !prev[item.domain],
                          }))
                        }
                      >
                        <TableCell className="w-8 pr-0">
                          <button
                            type="button"
                            aria-label={t("traffic.domains.toggleDetailAria")}
                            className="inline-flex size-6 items-center justify-center rounded text-muted-foreground hover:text-foreground"
                          >
                            {isOpen ? (
                              <ChevronDown className="size-3.5" />
                            ) : (
                              <ChevronRight className="size-3.5" />
                            )}
                          </button>
                        </TableCell>
                        <TableCell className="font-mono text-xs font-medium text-foreground">
                          <div className="flex items-center gap-1.5">
                            <span>{formatDomainLabel(item.domain)}</span>
                            {isIpTarget(item.domain) && (
                              <Badge
                                variant="outline"
                                className="px-1 py-0 font-sans text-[10px] font-normal text-muted-foreground"
                              >
                                IP
                              </Badge>
                            )}
                          </div>
                        </TableCell>
                        <TableCell className="text-right font-mono text-xs text-muted-foreground tabular-nums">
                          {item.node_count}
                        </TableCell>
                        <TableCell className="text-right font-mono text-xs text-muted-foreground tabular-nums">
                          {item.user_count}
                        </TableCell>
                        <TableCell className="text-right font-mono text-xs text-muted-foreground tabular-nums">
                          {formatBytes(item.upload)}
                        </TableCell>
                        <TableCell className="text-right font-mono text-xs text-muted-foreground tabular-nums">
                          {formatBytes(item.download)}
                        </TableCell>
                        <TableCell className="text-right font-mono text-xs font-medium text-foreground tabular-nums">
                          {formatBytes(item.total)}
                        </TableCell>
                        <TableCell className="text-right">
                          <div className="flex items-center justify-end gap-2">
                            <div className="h-1.5 w-16 overflow-hidden rounded-full bg-muted">
                              <div
                                className="h-full rounded-full bg-primary"
                                style={{ width: `${Math.max(2, pct)}%` }}
                              />
                            </div>
                            <span className="w-10 font-mono text-[11px] text-muted-foreground tabular-nums">
                              {pct.toFixed(1)}%
                            </span>
                          </div>
                        </TableCell>
                      </TableRow>
                      {isOpen && subItems.length > 0 && (
                        <TableRow className="bg-muted/20 hover:bg-muted/20">
                          <TableCell colSpan={8} className="px-4 py-2.5">
                            <div className="grid gap-1.5 sm:grid-cols-2 lg:grid-cols-3">
                              {subItems.map((sub) => (
                                <div
                                  key={`${sub.node_id}-${sub.user_id}`}
                                  className="flex items-center justify-between gap-2 rounded border border-border/70 bg-background px-2.5 py-1.5 text-xs"
                                >
                                  <div className="flex min-w-0 items-center gap-1.5">
                                    <span className="truncate font-medium text-foreground">
                                      {sub.node_name}
                                    </span>
                                    <NodeStatusBadge status={sub.node_status} />
                                    {sub.username && (
                                      <span className="truncate text-muted-foreground">
                                        · {sub.username}
                                      </span>
                                    )}
                                  </div>
                                  <span className="shrink-0 font-mono text-xs text-foreground tabular-nums">
                                    {formatBytes(sub.total)}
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
              </TableBody>
            </Table>
          </div>
        ) : (
          <div className="overflow-x-auto rounded-md border border-border">
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>{t("traffic.domains.colDomain")}</TableHead>
                  <TableHead>{t("traffic.domains.colNode")}</TableHead>
                  <TableHead>{t("traffic.domains.colUser")}</TableHead>
                  <SortableHeader
                    label={t("dashboard.upload")}
                    field="upload"
                    activeField={sortField}
                    dir={sortDir}
                    onToggle={toggleSort}
                  />
                  <SortableHeader
                    label={t("dashboard.download")}
                    field="download"
                    activeField={sortField}
                    dir={sortDir}
                    onToggle={toggleSort}
                  />
                  <SortableHeader
                    label={t("dashboard.metricTotal")}
                    field="total"
                    activeField={sortField}
                    dir={sortDir}
                    onToggle={toggleSort}
                  />
                  <TableHead className="w-28 text-right">{t("traffic.domains.colShare")}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {pagedDetails.map((row) => {
                  const pct = Math.min(100, (row.total / totalBytes) * 100)
                  return (
                    <TableRow key={`${row.domain}-${row.node_id}-${row.user_id}`}>
                      <TableCell className="font-mono text-xs font-medium text-foreground">
                        <div className="flex items-center gap-1.5">
                          <span>{formatDomainLabel(row.domain)}</span>
                          {isIpTarget(row.domain) && (
                            <Badge
                              variant="outline"
                              className="px-1 py-0 font-sans text-[10px] font-normal text-muted-foreground"
                            >
                              IP
                            </Badge>
                          )}
                        </div>
                      </TableCell>
                      <TableCell>
                        <div className="flex items-center gap-1.5 text-xs">
                          <span className="truncate">{row.node_name}</span>
                          <NodeStatusBadge status={row.node_status} />
                        </div>
                      </TableCell>
                      <TableCell className="text-xs text-muted-foreground">
                        {row.username || "-"}
                      </TableCell>
                      <TableCell className="text-right font-mono text-xs text-muted-foreground tabular-nums">
                        {formatBytes(row.upload)}
                      </TableCell>
                      <TableCell className="text-right font-mono text-xs text-muted-foreground tabular-nums">
                        {formatBytes(row.download)}
                      </TableCell>
                      <TableCell className="text-right font-mono text-xs font-medium text-foreground tabular-nums">
                        {formatBytes(row.total)}
                      </TableCell>
                      <TableCell className="text-right font-mono text-[11px] text-muted-foreground tabular-nums">
                        {pct.toFixed(1)}%
                      </TableCell>
                    </TableRow>
                  )
                })}
              </TableBody>
            </Table>
          </div>
        )}

        {activeTotalCount > pageSize && (
          <TablePagination
            page={safePage}
            pageSize={pageSize}
            total={activeTotalCount}
            onPageChange={setPage}
            onPageSizeChange={(size) => {
              setPageSize(size)
              setPage(1)
            }}
          />
        )}
      </CardContent>
    </Card>
  )
}
