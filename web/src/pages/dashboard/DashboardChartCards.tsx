import { memo, useMemo, useState, type ReactNode } from "react"
import { useTranslation } from "react-i18next"
import {
  BarChart3,
  CalendarClock,
  Cpu,
  PieChart as PieChartIcon,
  Server,
  Users,
} from "lucide-react"
import { Link } from "react-router-dom"
import {
  Bar,
  BarChart,
  CartesianGrid,
  Pie,
  PieChart,
  Tooltip as RechartsTooltip,
  ResponsiveContainer,
  XAxis,
  YAxis,
} from "recharts"
import { EmptyState, TrafficModeToggle } from "@/components/common/CommonUI"
import { NodeStatusPreviewRow } from "@/components/common/NodeDisplay"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card"
import { Skeleton } from "@/components/ui/skeleton"
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { daysUntil, formatBytes, formatBytesCompact } from "@/lib/format"
import { useNodeTrafficDisplayMode } from "@/lib/trafficDisplay"
import {
  PROTOCOL_LABELS,
  type Node,
  type NodeTrafficStat,
  type Protocol,
  type ProtocolTrafficStat,
  type UserTrafficStat,
} from "@/lib/types"
import { cn } from "@/lib/utils"

type TrafficMetric = "total" | "download" | "upload"

const CARD_BASE = "gap-3 py-4"
const CARD_HEADER = "px-5 pb-0"
const CARD_CONTENT = "px-5"

const CHART_PALETTE = [
  "var(--chart-1)",
  "var(--chart-2)",
  "var(--chart-3)",
  "var(--chart-4)",
  "var(--chart-5)",
]

const TOOLTIP_STYLE = {
  backgroundColor: "var(--popover)",
  border: "1px solid var(--border)",
  borderRadius: "var(--radius)",
  color: "var(--popover-foreground)",
  fontSize: "12px",
}

function MetricTabs({
  value,
  onChange,
}: {
  value: TrafficMetric
  onChange: (next: TrafficMetric) => void
}) {
  const { t } = useTranslation()
  return (
    <Tabs value={value} onValueChange={(v) => onChange(v as TrafficMetric)}>
      <TabsList size="xs">
        <TabsTrigger value="total">{t("dashboard.metricTotal")}</TabsTrigger>
        <TabsTrigger value="download">{t("dashboard.metricDownload")}</TabsTrigger>
        <TabsTrigger value="upload">{t("dashboard.metricUpload")}</TabsTrigger>
      </TabsList>
    </Tabs>
  )
}

function ChartEmpty({ icon, text }: { icon: ReactNode; text: string }) {
  return (
    <div className="flex h-56 flex-col items-center justify-center rounded-md border border-dashed border-border bg-muted/20 px-4 text-center">
      <div className="mb-1.5 text-muted-foreground">{icon}</div>
      <p className="text-xs text-muted-foreground">{text}</p>
    </div>
  )
}

function pickMetricValue(item: { upload: number; download: number }, metric: TrafficMetric) {
  if (metric === "download") return item.download
  if (metric === "upload") return item.upload
  return item.upload + item.download
}

function metricStrokeColor(metric: TrafficMetric) {
  if (metric === "upload") return "var(--chart-2)"
  if (metric === "download") return "var(--chart-1)"
  return "var(--chart-3)"
}

export const NodeExpiryChartCard = memo(function NodeExpiryChartCard({
  loading,
  nodes,
  className,
}: {
  loading: boolean
  nodes: Node[]
  className?: string
}) {
  const { t } = useTranslation()

  const nodeExpiryData = useMemo(
    () =>
      nodes
        .map((n) => {
          const days = daysUntil(n.expire_at)
          return days === null
            ? null
            : {
                id: n.id,
                name: n.name.length > 12 ? `${n.name.slice(0, 12)}…` : n.name,
                fullName: n.name,
                days,
                displayDays: Math.max(0, days),
                cycle: n.billing_cycle,
                fill:
                  days <= 7
                    ? "var(--destructive)"
                    : days <= 30
                      ? "var(--warning)"
                      : "var(--chart-2)",
              }
        })
        .filter((item): item is NonNullable<typeof item> => item !== null)
        .sort((a, b) => a.days - b.days)
        .slice(0, 5),
    [nodes]
  )

  return (
    <Card className={cn(CARD_BASE, className)}>
      <CardHeader className={CARD_HEADER}>
        <div className="flex items-center justify-between gap-2">
          <div className="min-w-0">
            <CardTitle className="truncate text-sm font-semibold">
              {t("dashboard.nodeExpiryChartTitle")}
            </CardTitle>
            <CardDescription className="truncate text-xs">
              {t("dashboard.nodeExpiryChartDesc")}
            </CardDescription>
          </div>
          <CalendarClock className="size-3.5 shrink-0 text-muted-foreground" />
        </div>
      </CardHeader>
      <CardContent className={CARD_CONTENT}>
        {loading ? (
          <Skeleton className="h-56 w-full" />
        ) : nodeExpiryData.length === 0 ? (
          <div className="flex h-56 flex-col items-center justify-center rounded-md border border-dashed border-border bg-muted/20 px-4 text-center">
            <CalendarClock className="mb-1.5 size-4 text-muted-foreground" />
            <p className="text-xs font-medium text-foreground">
              {t("dashboard.nodeExpiryEmptyTitle")}
            </p>
            <p className="mt-0.5 text-[11px] text-muted-foreground">
              {t("dashboard.nodeExpiryEmptyDesc")}
            </p>
          </div>
        ) : (
          <div className="h-56 w-full">
            <BarChart
              responsive
              style={{ width: "100%", height: "100%" }}
              data={nodeExpiryData}
              layout="vertical"
              margin={{ top: 4, right: 14, left: 0, bottom: 0 }}
            >
              <CartesianGrid strokeDasharray="3 3" stroke="var(--border)" horizontal={false} />
              <XAxis
                type="number"
                tick={{ fontSize: 11, fill: "var(--muted-foreground)" }}
                axisLine={false}
                tickLine={false}
                unit={t("dashboard.daysUnit")}
              />
              <YAxis
                type="category"
                dataKey="name"
                tick={{ fontSize: 11, fill: "var(--muted-foreground)" }}
                axisLine={false}
                tickLine={false}
                width={76}
              />
              <RechartsTooltip
                contentStyle={TOOLTIP_STYLE}
                formatter={(_val, _name, item) => {
                  const rawDays = Number(item?.payload?.days ?? 0)
                  return [
                    rawDays <= 0 ? t("nodes.expired") : t("nodes.daysLeft", { days: rawDays }),
                    String(item?.payload?.fullName ?? ""),
                  ]
                }}
              />
              <Bar dataKey="displayDays" radius={[0, 4, 4, 0]} barSize={16} />
            </BarChart>
          </div>
        )}
      </CardContent>
    </Card>
  )
})

export const NodeTrafficChartCard = memo(function NodeTrafficChartCard({
  loading,
  nodeTraffic,
}: {
  loading: boolean
  nodeTraffic: NodeTrafficStat[]
}) {
  const { t } = useTranslation()
  const [metric, setMetric] = useState<TrafficMetric>("total")

  const chartData = useMemo(
    () =>
      nodeTraffic
        .map((item) => ({
          id: item.node_id,
          name: item.node_name.length > 12 ? `${item.node_name.slice(0, 12)}…` : item.node_name,
          fullName: item.node_name,
          upload: item.upload,
          download: item.download,
          total: item.total,
          value: pickMetricValue(item, metric),
        }))
        .filter((item) => item.value > 0)
        .sort((a, b) => b.value - a.value)
        .slice(0, 8),
    [nodeTraffic, metric]
  )

  const metricLabel =
    metric === "download"
      ? t("dashboard.download")
      : metric === "upload"
        ? t("dashboard.upload")
        : t("dashboard.total")

  return (
    <Card className={CARD_BASE}>
      <CardHeader className={CARD_HEADER}>
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="min-w-0">
            <CardTitle className="flex items-center gap-1.5 text-sm font-semibold">
              <BarChart3 className="size-3.5 text-muted-foreground" />
              {t("dashboard.nodeTrafficChartTitle")}
            </CardTitle>
            <CardDescription className="text-xs">
              {t("dashboard.nodeTrafficChartDesc")}
            </CardDescription>
          </div>
          <MetricTabs value={metric} onChange={setMetric} />
        </div>
      </CardHeader>
      <CardContent className={CARD_CONTENT}>
        {loading ? (
          <Skeleton className="h-56 w-full" />
        ) : chartData.length === 0 ? (
          <ChartEmpty icon={<Server className="size-4" />} text={t("dashboard.nodeTrafficEmpty")} />
        ) : (
          <div className="h-56 w-full">
            <ResponsiveContainer width="100%" height="100%" debounce={180}>
              <BarChart data={chartData} margin={{ top: 6, right: 8, left: 0, bottom: 0 }}>
                <CartesianGrid strokeDasharray="3 3" stroke="var(--border)" vertical={false} />
                <XAxis
                  dataKey="name"
                  tick={{ fontSize: 11, fill: "var(--muted-foreground)" }}
                  axisLine={false}
                  tickLine={false}
                />
                <YAxis
                  tickFormatter={(v) => formatBytesCompact(Number(v))}
                  tick={{ fontSize: 11, fill: "var(--muted-foreground)" }}
                  axisLine={false}
                  tickLine={false}
                  width={72}
                />
                <RechartsTooltip
                  contentStyle={TOOLTIP_STYLE}
                  formatter={(val, _name, item) => {
                    const p = item?.payload
                    return [
                      `${formatBytes(Number(val ?? 0))} (${t("dashboard.upload")} ${formatBytes(Number(p?.upload ?? 0))} · ${t("dashboard.download")} ${formatBytes(Number(p?.download ?? 0))})`,
                      String(p?.fullName ?? metricLabel),
                    ]
                  }}
                />
                <Bar
                  dataKey="value"
                  fill={metricStrokeColor(metric)}
                  radius={[4, 4, 0, 0]}
                  maxBarSize={36}
                />
              </BarChart>
            </ResponsiveContainer>
          </div>
        )}
      </CardContent>
    </Card>
  )
})

export const UserTrafficChartCard = memo(function UserTrafficChartCard({
  loading,
  userTraffic,
}: {
  loading: boolean
  userTraffic: UserTrafficStat[]
}) {
  const { t } = useTranslation()
  const [metric, setMetric] = useState<TrafficMetric>("total")

  const chartData = useMemo(
    () =>
      userTraffic
        .map((item) => ({
          id: item.user_id,
          name: item.username.length > 12 ? `${item.username.slice(0, 12)}…` : item.username,
          fullName: item.username,
          upload: item.upload,
          download: item.download,
          total: item.total,
          value: pickMetricValue(item, metric),
        }))
        .filter((item) => item.value > 0)
        .sort((a, b) => b.value - a.value)
        .slice(0, 8),
    [userTraffic, metric]
  )

  const metricLabel =
    metric === "download"
      ? t("dashboard.download")
      : metric === "upload"
        ? t("dashboard.upload")
        : t("dashboard.total")

  return (
    <Card className={CARD_BASE}>
      <CardHeader className={CARD_HEADER}>
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="min-w-0">
            <CardTitle className="flex items-center gap-1.5 text-sm font-semibold">
              <Users className="size-3.5 text-muted-foreground" />
              {t("dashboard.userTrafficChartTitle")}
            </CardTitle>
            <CardDescription className="text-xs">
              {t("dashboard.userTrafficChartDesc")}
            </CardDescription>
          </div>
          <MetricTabs value={metric} onChange={setMetric} />
        </div>
      </CardHeader>
      <CardContent className={CARD_CONTENT}>
        {loading ? (
          <Skeleton className="h-56 w-full" />
        ) : chartData.length === 0 ? (
          <ChartEmpty icon={<Users className="size-4" />} text={t("dashboard.userTrafficEmpty")} />
        ) : (
          <div className="h-56 w-full">
            <ResponsiveContainer width="100%" height="100%" debounce={180}>
              <BarChart data={chartData} margin={{ top: 6, right: 8, left: 0, bottom: 0 }}>
                <CartesianGrid strokeDasharray="3 3" stroke="var(--border)" vertical={false} />
                <XAxis
                  dataKey="name"
                  tick={{ fontSize: 11, fill: "var(--muted-foreground)" }}
                  axisLine={false}
                  tickLine={false}
                />
                <YAxis
                  tickFormatter={(v) => formatBytesCompact(Number(v))}
                  tick={{ fontSize: 11, fill: "var(--muted-foreground)" }}
                  axisLine={false}
                  tickLine={false}
                  width={72}
                />
                <RechartsTooltip
                  contentStyle={TOOLTIP_STYLE}
                  formatter={(val, _name, item) => {
                    const p = item?.payload
                    return [
                      `${formatBytes(Number(val ?? 0))} (${t("dashboard.upload")} ${formatBytes(Number(p?.upload ?? 0))} · ${t("dashboard.download")} ${formatBytes(Number(p?.download ?? 0))})`,
                      String(p?.fullName ?? metricLabel),
                    ]
                  }}
                />
                <Bar
                  dataKey="value"
                  fill={metricStrokeColor(metric)}
                  radius={[4, 4, 0, 0]}
                  maxBarSize={36}
                />
              </BarChart>
            </ResponsiveContainer>
          </div>
        )}
      </CardContent>
    </Card>
  )
})

export const ProtocolShareChartCard = memo(function ProtocolShareChartCard({
  loading,
  protocolTraffic,
}: {
  loading: boolean
  protocolTraffic: ProtocolTrafficStat[]
}) {
  const { t } = useTranslation()
  const [metric, setMetric] = useState<TrafficMetric>("total")

  const protocolData = useMemo(() => {
    const items = protocolTraffic
      .map((item) => ({
        protocol: item.protocol,
        label: PROTOCOL_LABELS[item.protocol as Protocol] ?? item.protocol,
        upload: item.upload,
        download: item.download,
        total: item.total,
        value: pickMetricValue(item, metric),
      }))
      .filter((item) => item.value > 0)
      .sort((a, b) => b.value - a.value)
      .map((item, idx) => ({
        ...item,
        fill: CHART_PALETTE[idx % CHART_PALETTE.length],
      }))
    const sum = items.reduce((acc, cur) => acc + cur.value, 0)
    return { items, sum }
  }, [protocolTraffic, metric])

  return (
    <Card className={CARD_BASE}>
      <CardHeader className={CARD_HEADER}>
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="min-w-0">
            <CardTitle className="flex items-center gap-1.5 text-sm font-semibold">
              <PieChartIcon className="size-3.5 text-muted-foreground" />
              {t("dashboard.protocolChartTitle")}
            </CardTitle>
            <CardDescription className="text-xs">
              {t("dashboard.protocolChartDesc")}
            </CardDescription>
          </div>
          <MetricTabs value={metric} onChange={setMetric} />
        </div>
      </CardHeader>
      <CardContent className={CARD_CONTENT}>
        {loading ? (
          <Skeleton className="h-56 w-full" />
        ) : protocolData.items.length === 0 ? (
          <ChartEmpty
            icon={<PieChartIcon className="size-4" />}
            text={t("dashboard.protocolChartEmpty")}
          />
        ) : (
          <div className="grid h-56 grid-cols-1 items-center gap-3 sm:grid-cols-12">
            <div className="h-44 w-full sm:col-span-6 sm:h-56">
              <ResponsiveContainer width="100%" height="100%" debounce={180}>
                <PieChart>
                  <Pie
                    data={protocolData.items}
                    dataKey="value"
                    nameKey="label"
                    innerRadius="54%"
                    outerRadius="84%"
                    paddingAngle={2}
                  />
                  <RechartsTooltip
                    contentStyle={TOOLTIP_STYLE}
                    formatter={(val, name) => {
                      const numVal = Number(val ?? 0)
                      const pct =
                        protocolData.sum > 0
                          ? Math.round((numVal / protocolData.sum) * 1000) / 10
                          : 0
                      return [
                        `${formatBytes(numVal)} (${t("dashboard.shareLabel", { percent: pct })})`,
                        String(name ?? ""),
                      ]
                    }}
                  />
                </PieChart>
              </ResponsiveContainer>
            </div>
            <div className="max-h-52 space-y-2 overflow-y-auto pr-1 sm:col-span-6">
              {protocolData.items.map((item, idx) => {
                const pct =
                  protocolData.sum > 0 ? Math.round((item.value / protocolData.sum) * 1000) / 10 : 0
                return (
                  <div
                    key={item.protocol}
                    className="flex items-center justify-between gap-2 text-xs tabular-nums"
                  >
                    <div className="flex min-w-0 items-center gap-2">
                      <span
                        className="size-2.5 shrink-0 rounded-full"
                        style={{ backgroundColor: CHART_PALETTE[idx % CHART_PALETTE.length] }}
                      />
                      <span className="truncate font-medium text-foreground">{item.label}</span>
                    </div>
                    <div className="shrink-0 whitespace-nowrap text-right text-muted-foreground">
                      <span className="text-foreground">{formatBytes(item.value)}</span>{" "}
                      <span>({pct}%)</span>
                    </div>
                  </div>
                )
              })}
            </div>
          </div>
        )}
      </CardContent>
    </Card>
  )
})

export const OnlineNodeLoadChartCard = memo(function OnlineNodeLoadChartCard({
  loading,
  nodes,
}: {
  loading: boolean
  nodes: Node[]
}) {
  const { t } = useTranslation()

  const onlineNodeLoadData = useMemo(
    () =>
      nodes
        .filter((n) => n.online)
        .map((n) => {
          const memPct =
            n.mem_total > 0 ? Math.min(100, Math.round((n.mem_used / n.mem_total) * 100)) : 0
          return {
            id: n.id,
            name: n.name.length > 12 ? `${n.name.slice(0, 12)}…` : n.name,
            fullName: n.name,
            cpu: Math.min(100, Math.round(n.cpu_percent * 10) / 10),
            mem: memPct,
            memUsed: n.mem_used,
            memTotal: n.mem_total,
          }
        })
        .slice(0, 8),
    [nodes]
  )

  return (
    <Card className={CARD_BASE}>
      <CardHeader className={CARD_HEADER}>
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="min-w-0">
            <CardTitle className="flex items-center gap-1.5 text-sm font-semibold">
              <Cpu className="size-3.5 text-muted-foreground" />
              {t("dashboard.nodeLoadChartTitle")}
            </CardTitle>
            <CardDescription className="text-xs">
              {t("dashboard.nodeLoadChartDesc")}
            </CardDescription>
          </div>
          <div className="flex items-center gap-3 text-xs text-muted-foreground">
            <span className="flex items-center gap-1.5">
              <span className="size-2 rounded-full bg-chart-1" />
              {t("dashboard.cpuLabel")}
            </span>
            <span className="flex items-center gap-1.5">
              <span className="size-2 rounded-full bg-chart-2" />
              {t("dashboard.memLabel")}
            </span>
          </div>
        </div>
      </CardHeader>
      <CardContent className={CARD_CONTENT}>
        {loading ? (
          <Skeleton className="h-56 w-full" />
        ) : onlineNodeLoadData.length === 0 ? (
          <ChartEmpty icon={<Cpu className="size-4" />} text={t("dashboard.nodeLoadEmpty")} />
        ) : (
          <div className="h-56 w-full">
            <ResponsiveContainer width="100%" height="100%" debounce={180}>
              <BarChart
                data={onlineNodeLoadData}
                margin={{ top: 6, right: 8, left: -12, bottom: 0 }}
              >
                <CartesianGrid strokeDasharray="3 3" stroke="var(--border)" vertical={false} />
                <XAxis
                  dataKey="name"
                  tick={{ fontSize: 11, fill: "var(--muted-foreground)" }}
                  axisLine={false}
                  tickLine={false}
                />
                <YAxis
                  domain={[0, 100]}
                  tickFormatter={(v) => `${v}%`}
                  tick={{ fontSize: 11, fill: "var(--muted-foreground)" }}
                  axisLine={false}
                  tickLine={false}
                  width={46}
                />
                <RechartsTooltip
                  contentStyle={TOOLTIP_STYLE}
                  formatter={(val, name, item) => {
                    const numVal = Number(val ?? 0)
                    if (name === "mem") {
                      const p = item?.payload
                      const detail =
                        Number(p?.memTotal ?? 0) > 0
                          ? ` (${formatBytes(Number(p?.memUsed ?? 0))} / ${formatBytes(Number(p?.memTotal ?? 0))})`
                          : ""
                      return [`${numVal}%${detail}`, t("dashboard.memLabel")]
                    }
                    return [`${numVal}%`, t("dashboard.cpuLabel")]
                  }}
                />
                <Bar dataKey="cpu" fill="var(--chart-1)" radius={[4, 4, 0, 0]} maxBarSize={22} />
                <Bar dataKey="mem" fill="var(--chart-2)" radius={[4, 4, 0, 0]} maxBarSize={22} />
              </BarChart>
            </ResponsiveContainer>
          </div>
        )}
      </CardContent>
    </Card>
  )
})

export const NodeStatusSummaryCard = memo(function NodeStatusSummaryCard({
  loading,
  nodes,
}: {
  loading: boolean
  nodes: Node[]
}) {
  const { t } = useTranslation()
  const [trafficMode, setTrafficMode] = useNodeTrafficDisplayMode()
  const topNodes = useMemo(() => nodes.slice(0, 3), [nodes])

  return (
    <Card className={CARD_BASE}>
      <CardHeader className={cn(CARD_HEADER, "flex flex-row items-center justify-between gap-2")}>
        <div className="min-w-0 space-y-0.5">
          <CardTitle className="text-sm font-semibold">{t("dashboard.nodeStatusTitle")}</CardTitle>
          <CardDescription className="text-xs">{t("dashboard.nodeStatusDesc")}</CardDescription>
        </div>
        <div className="flex shrink-0 items-center gap-2">
          <TrafficModeToggle value={trafficMode} onChange={setTrafficMode} size="xs" />
          <Button
            variant="ghost"
            size="sm"
            className="h-7 px-2 text-xs"
            render={<Link to="/nodes" />}
            nativeButton={false}
          >
            {t("dashboard.viewAll")}
          </Button>
        </div>
      </CardHeader>
      <CardContent className={cn(CARD_CONTENT, "space-y-2.5")}>
        {loading ? (
          <div className="space-y-2.5">
            <Skeleton className="h-14 w-full" />
            <Skeleton className="h-14 w-full" />
            <Skeleton className="h-14 w-full" />
          </div>
        ) : !topNodes.length ? (
          <EmptyState
            className="py-6"
            icon={<Server className="size-4" />}
            title={t("dashboard.noNodesTitle")}
            description={t("dashboard.noNodesDesc")}
          />
        ) : (
          topNodes.map((n) => (
            <NodeStatusPreviewRow key={n.id} node={n} trafficMode={trafficMode} />
          ))
        )}
      </CardContent>
    </Card>
  )
})
