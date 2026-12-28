import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { Radio } from "lucide-react"
import { useMemo, useState } from "react"
import { useTranslation } from "react-i18next"
import {
  Area,
  AreaChart,
  CartesianGrid,
  Tooltip as RechartsTooltip,
  ResponsiveContainer,
  XAxis,
  YAxis,
} from "recharts"
import { toast } from "sonner"
import { ErrorState } from "@/components/common/CommonUI"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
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
import { api, queryKeys } from "@/lib/api"
import { formatBytes, formatBytesCompact } from "@/lib/format"
import { type DashboardRange, type Node, PROTOCOL_LABELS } from "@/lib/types"

export function NodeTrafficTab({
  node,
  active,
  onManageInbounds,
}: {
  node: Node
  active: boolean
  onManageInbounds: () => void
}) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const [range, setRange] = useState<DashboardRange>("24h")

  const inboundsQuery = useQuery({
    queryKey: queryKeys.inbounds(node.id),
    queryFn: () => api.listInbounds(node.id),
    enabled: active,
  })

  const toggleInboundMutation = useMutation({
    mutationFn: ({ id, enabled }: { id: number; enabled: boolean }) =>
      api.setInboundEnabled(id, enabled),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: queryKeys.inbounds(node.id) })
      qc.invalidateQueries({ queryKey: queryKeys.node(node.id) })
    },
    onError: (err: Error) => toast.error(err.message),
  })

  const seriesQuery = useQuery({
    queryKey: queryKeys.dashboardTrafficSeries(range, "node", String(node.id), 0, node.id),
    queryFn: ({ signal }) =>
      api.dashboardTrafficSeries(range, "node", [node.id], { nodeId: node.id, signal }),
    enabled: active,
  })

  const breakdownQuery = useQuery({
    queryKey: queryKeys.dashboardTrafficBreakdown(range, "", "", "all", node.id, 0),
    queryFn: ({ signal }) => api.dashboardTrafficBreakdown({ range, nodeId: node.id }, signal),
    enabled: active,
  })

  const domainsQuery = useQuery({
    queryKey: queryKeys.dashboardTrafficDomains(range, "", "", "all", node.id, 0, "", 20),
    queryFn: ({ signal }) =>
      api.dashboardTrafficDomains({ range, nodeId: node.id, limit: 20 }, signal),
    enabled: active,
  })

  const chartData = useMemo(() => {
    const first = seriesQuery.data?.series?.[0]
    if (!first) return []
    return first.points.map((pt) => ({
      bucket: pt.bucket.length > 10 ? pt.bucket.slice(5, 16).replace("T", " ") : pt.bucket,
      upload: pt.upload,
      download: pt.download,
    }))
  }, [seriesQuery.data])

  const inbounds = inboundsQuery.data ?? []
  const users = breakdownQuery.data?.users ?? []
  const domains = domainsQuery.data?.domains ?? []

  return (
    <div className="space-y-5">
      {/* Inbounds list */}
      <Card>
        <CardHeader className="flex flex-row flex-wrap items-center justify-between gap-2 pb-3">
          <div className="flex items-center gap-2">
            <Radio className="size-4 text-muted-foreground" />
            <CardTitle className="text-sm font-semibold">
              {t("nodeDetail.traffic.inboundsTitle")}
            </CardTitle>
            <Badge variant="outline" className="font-mono text-xs tabular-nums">
              {inbounds.length}
            </Badge>
          </div>
          <Button type="button" variant="outline" size="sm" onClick={onManageInbounds}>
            {t("nodes.btnProtocol")}
          </Button>
        </CardHeader>
        <CardContent className="p-0">
          {inboundsQuery.isLoading ? (
            <div className="p-4">
              <Skeleton className="h-24 w-full" />
            </div>
          ) : inbounds.length === 0 ? (
            <div className="p-6 text-center text-xs text-muted-foreground">
              {t("nodeDetail.traffic.noInbounds")}
            </div>
          ) : (
            <div className="overflow-x-auto border-t border-border">
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>{t("nodeDetail.traffic.colInboundName")}</TableHead>
                    <TableHead>{t("nodeDetail.traffic.colProtocol")}</TableHead>
                    <TableHead>{t("nodeDetail.traffic.colListen")}</TableHead>
                    <TableHead className="text-right">
                      {t("nodeDetail.traffic.colUpload")}
                    </TableHead>
                    <TableHead className="text-right">
                      {t("nodeDetail.traffic.colDownload")}
                    </TableHead>
                    <TableHead className="text-right">{t("nodeDetail.traffic.colTotal")}</TableHead>
                    <TableHead className="w-16 text-center">{t("nodes.colEnabled")}</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {inbounds.map((inb) => (
                    <TableRow key={inb.id} className="text-xs">
                      <TableCell>
                        <div className="font-medium text-foreground">{inb.name}</div>
                        {inb.tag && (
                          <div className="text-[11px] text-muted-foreground">{inb.tag}</div>
                        )}
                      </TableCell>
                      <TableCell>
                        <Badge variant="outline" className="px-1.5 py-0 text-[10px]">
                          {PROTOCOL_LABELS[inb.protocol] || inb.protocol}
                        </Badge>
                      </TableCell>
                      <TableCell className="font-mono text-muted-foreground tabular-nums">
                        {inb.listen || "0.0.0.0"}:{inb.port}
                      </TableCell>
                      <TableCell className="text-right font-mono tabular-nums">
                        {formatBytes(inb.upload_used)}
                      </TableCell>
                      <TableCell className="text-right font-mono tabular-nums">
                        {formatBytes(inb.download_used)}
                      </TableCell>
                      <TableCell className="text-right font-mono font-medium tabular-nums">
                        {formatBytes(inb.traffic_used)}
                      </TableCell>
                      <TableCell className="text-center">
                        <Switch
                          size="sm"
                          checked={inb.enabled}
                          disabled={toggleInboundMutation.isPending}
                          onCheckedChange={(checked) =>
                            toggleInboundMutation.mutate({ id: inb.id, enabled: checked })
                          }
                          aria-label={t("nodes.toggleAria")}
                        />
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            </div>
          )}
        </CardContent>
      </Card>

      {/* Historical Traffic Trend */}
      <Card>
        <CardHeader className="flex flex-row flex-wrap items-center justify-between gap-2 pb-3">
          <CardTitle className="text-sm font-semibold">
            {t("nodeDetail.traffic.historyTitle")}
          </CardTitle>
          <Tabs value={range} onValueChange={(v) => setRange((v as DashboardRange) || "24h")}>
            <TabsList size="sm">
              <TabsTrigger value="24h">{t("dashboard.range24h")}</TabsTrigger>
              <TabsTrigger value="7d">{t("dashboard.range7d")}</TabsTrigger>
              <TabsTrigger value="30d">{t("dashboard.range30d")}</TabsTrigger>
              <TabsTrigger value="all">{t("dashboard.rangeAll")}</TabsTrigger>
            </TabsList>
          </Tabs>
        </CardHeader>
        <CardContent>
          {seriesQuery.isError ? (
            <ErrorState message={seriesQuery.error.message} onRetry={() => seriesQuery.refetch()} />
          ) : seriesQuery.isLoading ? (
            <Skeleton className="h-60 w-full" />
          ) : chartData.length === 0 ? (
            <div className="flex h-48 items-center justify-center text-xs text-muted-foreground">
              {t("nodeDetail.traffic.noHistory")}
            </div>
          ) : (
            <div className="h-64 w-full">
              <ResponsiveContainer width="100%" height="100%">
                <AreaChart data={chartData} margin={{ top: 8, right: 8, left: 0, bottom: 0 }}>
                  <CartesianGrid strokeDasharray="3 3" className="stroke-border" vertical={false} />
                  <XAxis
                    dataKey="bucket"
                    tick={{ fontSize: 11, fill: "var(--muted-foreground)" }}
                    tickLine={false}
                    axisLine={false}
                    minTickGap={24}
                  />
                  <YAxis
                    tickFormatter={(v) => formatBytesCompact(Number(v))}
                    tick={{ fontSize: 11, fill: "var(--muted-foreground)" }}
                    tickLine={false}
                    axisLine={false}
                    width={58}
                  />
                  <RechartsTooltip
                    contentStyle={{
                      backgroundColor: "var(--popover)",
                      border: "1px solid var(--border)",
                      borderRadius: "var(--radius)",
                      fontSize: "12px",
                      color: "var(--popover-foreground)",
                    }}
                    formatter={(value: unknown, name: unknown) => [
                      formatBytes(Number(value ?? 0)),
                      name === "upload"
                        ? t("nodeDetail.traffic.colUpload")
                        : t("nodeDetail.traffic.colDownload"),
                    ]}
                  />
                  <Area
                    type="monotone"
                    dataKey="download"
                    stroke="var(--chart-1)"
                    fill="var(--chart-1)"
                    fillOpacity={0.18}
                    strokeWidth={2}
                  />
                  <Area
                    type="monotone"
                    dataKey="upload"
                    stroke="var(--chart-2)"
                    fill="var(--chart-2)"
                    fillOpacity={0.14}
                    strokeWidth={2}
                  />
                </AreaChart>
              </ResponsiveContainer>
            </div>
          )}
        </CardContent>
      </Card>

      {/* Per-user & Top domains breakdown */}
      <div className="grid gap-5 lg:grid-cols-2">
        <Card>
          <CardHeader className="pb-3">
            <CardTitle className="text-sm font-semibold">
              {t("nodeDetail.traffic.usersTitle")}
            </CardTitle>
          </CardHeader>
          <CardContent className="p-0">
            {breakdownQuery.isLoading ? (
              <div className="p-4">
                <Skeleton className="h-32 w-full" />
              </div>
            ) : breakdownQuery.isError ? (
              <div className="p-4">
                <ErrorState
                  message={breakdownQuery.error.message}
                  onRetry={() => breakdownQuery.refetch()}
                />
              </div>
            ) : users.length === 0 ? (
              <div className="p-6 text-center text-xs text-muted-foreground">
                {t("nodeDetail.traffic.noHistory")}
              </div>
            ) : (
              <div className="max-h-80 overflow-auto border-t border-border">
                <Table>
                  <TableHeader>
                    <TableRow>
                      <TableHead>{t("nodeDetail.traffic.colUser")}</TableHead>
                      <TableHead className="text-right">
                        {t("nodeDetail.traffic.colUpload")}
                      </TableHead>
                      <TableHead className="text-right">
                        {t("nodeDetail.traffic.colDownload")}
                      </TableHead>
                      <TableHead className="text-right">
                        {t("nodeDetail.traffic.colTotal")}
                      </TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {users.map((u) => (
                      <TableRow key={u.user_id} className="text-xs">
                        <TableCell className="font-medium text-foreground">{u.username}</TableCell>
                        <TableCell className="text-right font-mono tabular-nums">
                          {formatBytes(u.upload)}
                        </TableCell>
                        <TableCell className="text-right font-mono tabular-nums">
                          {formatBytes(u.download)}
                        </TableCell>
                        <TableCell className="text-right font-mono font-medium tabular-nums">
                          {formatBytes(u.total)}
                        </TableCell>
                      </TableRow>
                    ))}
                  </TableBody>
                </Table>
              </div>
            )}
          </CardContent>
        </Card>

        <Card>
          <CardHeader className="pb-3">
            <CardTitle className="text-sm font-semibold">
              {t("nodeDetail.traffic.domainsTitle")}
            </CardTitle>
          </CardHeader>
          <CardContent className="p-0">
            {domainsQuery.isLoading ? (
              <div className="p-4">
                <Skeleton className="h-32 w-full" />
              </div>
            ) : domainsQuery.isError ? (
              <div className="p-4">
                <ErrorState
                  message={domainsQuery.error.message}
                  onRetry={() => domainsQuery.refetch()}
                />
              </div>
            ) : !domainsQuery.data?.enabled ? (
              <div className="p-6 text-center text-xs text-muted-foreground">
                {t("nodeDetail.traffic.domainsDisabled")}
              </div>
            ) : domains.length === 0 ? (
              <div className="p-6 text-center text-xs text-muted-foreground">
                {t("nodeDetail.traffic.noHistory")}
              </div>
            ) : (
              <div className="max-h-80 overflow-auto border-t border-border">
                <Table>
                  <TableHeader>
                    <TableRow>
                      <TableHead>{t("nodeDetail.traffic.colDomain")}</TableHead>
                      <TableHead className="text-right">
                        {t("nodeDetail.traffic.colTotal")}
                      </TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {domains.map((d) => (
                      <TableRow key={d.domain} className="text-xs">
                        <TableCell className="font-mono text-foreground">{d.domain}</TableCell>
                        <TableCell className="text-right font-mono font-medium tabular-nums">
                          {formatBytes(d.total)}
                        </TableCell>
                      </TableRow>
                    ))}
                  </TableBody>
                </Table>
              </div>
            )}
          </CardContent>
        </Card>
      </div>
    </div>
  )
}
