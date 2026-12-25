import { useQuery } from "@tanstack/react-query"
import { ArrowDownUp, Server, ShieldAlert, Users } from "lucide-react"
import { type ReactNode, useState } from "react"
import { useTranslation } from "react-i18next"
import { Link } from "react-router-dom"
import { EmptyState, ErrorState, PageHeader, TrafficProgress } from "@/components/common/CommonUI"
import { DateRangePicker, type DateRangeValue } from "@/components/common/DateRangePicker"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card"
import { Skeleton } from "@/components/ui/skeleton"
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { api, queryKeys } from "@/lib/api"
import { formatBytes, formatRate, getUserDisplayName } from "@/lib/format"
import type {
  DashboardRange,
  EntityTrafficSeries,
  Node,
  NodeTrafficStat,
  ProtocolTrafficStat,
  TrafficPoint,
  UserTrafficStat,
} from "@/lib/types"
import { cn } from "@/lib/utils"
import { ClusterTrafficTrendCard } from "./dashboard/ClusterTrafficTrendCard"
import {
  NodeExpiryChartCard,
  NodeStatusSummaryCard,
  NodeTrafficChartCard,
  OnlineNodeLoadChartCard,
  ProtocolShareChartCard,
  UserTrafficChartCard,
} from "./dashboard/DashboardChartCards"

const CARD_BASE = "gap-3 py-4"
const CARD_HEADER = "px-5 pb-0"
const CARD_CONTENT = "px-5"

const EMPTY_TRAFFIC_SERIES: TrafficPoint[] = []
const EMPTY_ENTITY_SERIES: EntityTrafficSeries[] = []
const EMPTY_NODES: Node[] = []
const EMPTY_NODE_TRAFFIC: NodeTrafficStat[] = []
const EMPTY_USER_TRAFFIC: UserTrafficStat[] = []
const EMPTY_PROTOCOL_TRAFFIC: ProtocolTrafficStat[] = []

export function DashboardPage() {
  const { t } = useTranslation()
  const [range, setRange] = useState<DashboardRange>("24h")
  const [customRange, setCustomRange] = useState<DateRangeValue | null>(null)

  const query = useQuery({
    queryKey: queryKeys.dashboardRange(
      range,
      range === "custom" ? (customRange?.start ?? "") : "",
      range === "custom" ? (customRange?.end ?? "") : ""
    ),
    queryFn: ({ signal }) =>
      api.dashboard(
        range === "custom" && customRange
          ? { range: "custom", start: customRange.start, end: customRange.end }
          : { range },
        signal
      ),
    refetchInterval: 10_000,
    placeholderData: (prev) => prev,
  })

  const data = query.data
  const s = data?.summary

  const nodes = data?.nodes ?? EMPTY_NODES
  const nodeTraffic = data?.node_traffic ?? EMPTY_NODE_TRAFFIC
  const userTraffic = data?.user_traffic ?? EMPTY_USER_TRAFFIC
  const protocolTraffic = data?.protocol_traffic ?? EMPTY_PROTOCOL_TRAFFIC
  const topUsers = (data?.top_users ?? []).slice(0, 3)

  if (query.isError) {
    return (
      <div className="space-y-4">
        <PageHeader title={t("dashboard.title")} description={t("dashboard.description")} />
        <ErrorState message={query.error.message} onRetry={() => query.refetch()} />
      </div>
    )
  }

  return (
    <div className="space-y-5">
      <PageHeader
        title={t("dashboard.title")}
        description={t("dashboard.description")}
        actions={
          <div className="flex flex-wrap items-center gap-2">
            <Tabs
              value={range === "custom" ? "" : range}
              onValueChange={(v) => {
                if (v) setRange(v as DashboardRange)
              }}
            >
              <TabsList size="sm">
                <TabsTrigger value="24h">{t("dashboard.range24h")}</TabsTrigger>
                <TabsTrigger value="7d">{t("dashboard.range7d")}</TabsTrigger>
                <TabsTrigger value="30d">{t("dashboard.range30d")}</TabsTrigger>
                <TabsTrigger value="all">{t("dashboard.rangeAll")}</TabsTrigger>
              </TabsList>
            </Tabs>
            <DateRangePicker
              value={customRange}
              active={range === "custom"}
              onChange={(next) => {
                setCustomRange(next)
                setRange("custom")
              }}
              onClear={() => {
                setCustomRange(null)
                if (range === "custom") setRange("24h")
              }}
            />
            <Button size="sm" render={<Link to="/nodes" />} nativeButton={false}>
              {t("dashboard.manageNodes")}
            </Button>
          </div>
        }
      />

      {/* Row 1: KPI Grid */}
      <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
        <KpiCard
          loading={query.isLoading}
          title={t("dashboard.onlineNodes")}
          icon={<Server className="size-4 text-muted-foreground" />}
          value={s ? `${s.online_nodes} / ${s.total_nodes}` : "-"}
          sub={
            s
              ? s.expiring_soon_nodes > 0
                ? t("dashboard.expiringNodes", { count: s.expiring_soon_nodes })
                : t("dashboard.activeConnections", { count: s.active_connections })
              : ""
          }
        />
        <KpiCard
          loading={query.isLoading}
          title={t("dashboard.realtimeRate")}
          icon={<ArrowDownUp className="size-4 text-muted-foreground" />}
          value={s ? formatRate(s.up_rate + s.down_rate) : "-"}
          sub={
            s
              ? t("dashboard.uploadDownloadRate", {
                  up: formatRate(s.up_rate),
                  down: formatRate(s.down_rate),
                })
              : ""
          }
        />
        <KpiCard
          loading={query.isLoading}
          title={t("dashboard.activeUsers")}
          icon={<Users className="size-4 text-muted-foreground" />}
          value={s ? `${s.active_users} / ${s.total_users}` : "-"}
          sub={
            s
              ? s.expiring_soon_users > 0
                ? t("dashboard.expiringUsers", { count: s.expiring_soon_users })
                : t("dashboard.noExpiringUsers")
              : ""
          }
        />
        <KpiCard
          loading={query.isLoading}
          title={t("dashboard.totalNodeTraffic")}
          icon={<ShieldAlert className="size-4 text-muted-foreground" />}
          value={s ? formatBytes(s.total_traffic) : "-"}
          sub={
            s
              ? s.expiring_certs > 0
                ? t("dashboard.expiringCerts", { count: s.expiring_certs })
                : t("dashboard.certsHealthy", { count: s.total_certs })
              : ""
          }
        />
      </div>

      {/* Row 2: Cluster Traffic Trend + Node Renewal Countdown */}
      <div className="grid gap-4 lg:grid-cols-12">
        <ClusterTrafficTrendCard
          range={range}
          customStart={range === "custom" ? customRange?.start : undefined}
          customEnd={range === "custom" ? customRange?.end : undefined}
          granularity={data?.granularity}
          loading={query.isLoading}
          trafficSeries={data?.traffic_series ?? EMPTY_TRAFFIC_SERIES}
          nodeTrafficSeries={data?.node_traffic_series ?? EMPTY_ENTITY_SERIES}
          userTrafficSeries={data?.user_traffic_series ?? EMPTY_ENTITY_SERIES}
          nodes={nodes}
          nodeTraffic={nodeTraffic}
          userTraffic={userTraffic}
          className="lg:col-span-8"
        />

        <NodeExpiryChartCard loading={query.isLoading} nodes={nodes} className="lg:col-span-4" />
      </div>

      {/* Row 3: Period Node Traffic Usage + Period User Traffic Usage */}
      <div className="grid gap-4 lg:grid-cols-2">
        <NodeTrafficChartCard loading={query.isLoading} nodeTraffic={nodeTraffic} />
        <UserTrafficChartCard loading={query.isLoading} userTraffic={userTraffic} />
      </div>

      {/* Row 4: Protocol Traffic Share Donut + Online Node Live Load */}
      <div className="grid gap-4 lg:grid-cols-2">
        <ProtocolShareChartCard loading={query.isLoading} protocolTraffic={protocolTraffic} />
        <OnlineNodeLoadChartCard loading={query.isLoading} nodes={nodes} />
      </div>

      {/* Row 5: Node Status (Top 3) + Top Traffic Users (Top 3) */}
      <div className="grid gap-4 lg:grid-cols-2">
        <NodeStatusSummaryCard loading={query.isLoading} nodes={nodes} />

        <Card className={CARD_BASE}>
          <CardHeader className={cn(CARD_HEADER, "flex flex-row items-center justify-between")}>
            <div className="space-y-0.5">
              <CardTitle className="text-sm font-semibold">
                {t("dashboard.topUsersTitle")}
              </CardTitle>
              <CardDescription className="text-xs">{t("dashboard.topUsersDesc")}</CardDescription>
            </div>
            <Button
              variant="ghost"
              size="sm"
              className="h-7 px-2 text-xs"
              render={<Link to="/users" />}
              nativeButton={false}
            >
              {t("dashboard.viewAll")}
            </Button>
          </CardHeader>
          <CardContent className={cn(CARD_CONTENT, "space-y-2.5")}>
            {query.isLoading ? (
              <div className="space-y-2.5">
                <Skeleton className="h-14 w-full" />
                <Skeleton className="h-14 w-full" />
                <Skeleton className="h-14 w-full" />
              </div>
            ) : !topUsers.length ? (
              <EmptyState
                className="py-6"
                icon={<Users className="size-4" />}
                title={t("dashboard.noUsersTitle")}
                description={t("dashboard.noUsersDesc")}
              />
            ) : (
              topUsers.map((u) => (
                <div
                  key={u.id}
                  className="space-y-1.5 rounded-md border border-border px-3.5 py-2.5"
                >
                  <div className="flex items-center justify-between gap-2">
                    <span className="truncate text-sm font-medium">{getUserDisplayName(u)}</span>
                    <Badge
                      variant={u.enabled ? "secondary" : "destructive"}
                      className="px-1.5 py-0 text-[11px] tabular-nums"
                    >
                      {u.enabled
                        ? t("dashboard.accessCount", {
                            nodes: u.node_ids.length,
                            inbounds: u.inbound_count ?? 0,
                          })
                        : t("common.disabled")}
                    </Badge>
                  </div>
                  <TrafficProgress used={u.traffic_used} limit={u.traffic_limit} />
                </div>
              ))
            )}
          </CardContent>
        </Card>
      </div>
    </div>
  )
}

function KpiCard({
  loading,
  title,
  icon,
  value,
  sub,
}: {
  loading: boolean
  title: string
  icon: ReactNode
  value: string
  sub: string
}) {
  return (
    <Card className="gap-1.5 py-3">
      <CardHeader className="flex flex-row items-center justify-between px-4 pb-0">
        <CardTitle className="text-xs font-medium text-muted-foreground">{title}</CardTitle>
        {icon}
      </CardHeader>
      <CardContent className="px-4">
        {loading ? (
          <div className="space-y-1.5">
            <Skeleton className="h-6 w-20" />
            <Skeleton className="h-3.5 w-28" />
          </div>
        ) : (
          <>
            <div className="text-xl font-semibold tracking-tight tabular-nums">{value}</div>
            <p className="mt-0.5 truncate text-xs text-muted-foreground tabular-nums">{sub}</p>
          </>
        )}
      </CardContent>
    </Card>
  )
}
