import { useMutation, useQuery } from "@tanstack/react-query"
import { Activity, Loader2, RefreshCw, Search, Shield, Unplug } from "lucide-react"
import { useMemo, useState } from "react"
import { useTranslation } from "react-i18next"
import { toast } from "sonner"
import { EmptyState, ErrorState } from "@/components/common/CommonUI"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
import { Input } from "@/components/ui/input"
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
import { formatDateTime } from "@/lib/format"
import type { Node, ProxyDelayResult } from "@/lib/types"
import { cn } from "@/lib/utils"

const BUILTIN_PROXY_TYPES = new Set(["Direct", "Reject", "RejectDrop", "Pass", "Compatible"])

export function NodeKernelTab({ node, active }: { node: Node; active: boolean }) {
  const { t, i18n } = useTranslation()
  const [proxySearch, setProxySearch] = useState("")
  const [ruleSearch, setRuleSearch] = useState("")
  const [delayResults, setDelayResults] = useState<Record<string, ProxyDelayResult>>({})

  const query = useQuery({
    queryKey: queryKeys.nodeKernel(node.id, 500),
    queryFn: () => api.getNodeKernelInfo(node.id, 500),
    enabled: active && node.online,
    retry: false,
  })

  const probeMutation = useMutation({
    mutationFn: (names: string[]) => api.testNodeOutbounds(node.id, { names }),
    onSuccess: (res) => {
      setDelayResults((prev) => ({ ...prev, ...res.results }))
    },
    onError: (err: Error) => toast.error(err.message),
  })

  const proxies = query.data?.proxies ?? []
  const rules = query.data?.rules ?? []
  const ruleProviders = query.data?.rule_providers ?? []

  const filteredProxies = useMemo(() => {
    const q = proxySearch.trim().toLowerCase()
    if (!q) return proxies
    return proxies.filter(
      (p) =>
        p.name.toLowerCase().includes(q) ||
        p.type.toLowerCase().includes(q) ||
        (p.now ?? "").toLowerCase().includes(q)
    )
  }, [proxies, proxySearch])

  const filteredRules = useMemo(() => {
    const q = ruleSearch.trim().toLowerCase()
    if (!q) return rules
    return rules.filter(
      (r) =>
        r.type.toLowerCase().includes(q) ||
        r.payload.toLowerCase().includes(q) ||
        r.proxy.toLowerCase().includes(q)
    )
  }, [rules, ruleSearch])

  const testableNames = useMemo(
    () =>
      filteredProxies
        .filter((p) => !BUILTIN_PROXY_TYPES.has(p.type))
        .slice(0, 50)
        .map((p) => p.name),
    [filteredProxies]
  )

  if (!node.online) {
    return (
      <EmptyState
        icon={<Unplug className="size-5" />}
        title={t("nodeDetail.offlineTitle")}
        description={t("nodeDetail.offlineDesc")}
      />
    )
  }

  if (query.isError) {
    return <ErrorState message={query.error.message} onRetry={() => query.refetch()} />
  }

  if (query.isLoading) {
    return (
      <div className="space-y-4">
        <Skeleton className="h-56 w-full" />
        <Skeleton className="h-40 w-full" />
      </div>
    )
  }

  return (
    <div className="space-y-5">
      {/* Proxies & Groups */}
      <Card>
        <CardHeader className="flex flex-row flex-wrap items-center justify-between gap-2 pb-3">
          <div className="flex items-center gap-2">
            <CardTitle className="text-sm font-semibold">
              {t("nodeDetail.kernel.proxiesTitle")}
            </CardTitle>
            <Badge variant="outline" className="font-mono text-xs tabular-nums">
              {proxies.length}
            </Badge>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <div className="relative w-52">
              <Search className="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-muted-foreground" />
              <Input
                value={proxySearch}
                onChange={(e) => setProxySearch(e.target.value)}
                placeholder={t("nodeDetail.kernel.searchProxies")}
                className="h-8 pl-8 text-xs"
              />
            </div>
            <Button
              type="button"
              variant="outline"
              size="sm"
              disabled={testableNames.length === 0 || probeMutation.isPending}
              onClick={() => probeMutation.mutate(testableNames)}
            >
              {probeMutation.isPending ? (
                <Loader2 className="mr-1.5 size-3.5 animate-spin" />
              ) : (
                <Activity className="mr-1.5 size-3.5" />
              )}
              {t("nodeDetail.kernel.testAll")}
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
          </div>
        </CardHeader>
        <CardContent className="p-0">
          {filteredProxies.length === 0 ? (
            <div className="p-6 text-center text-xs text-muted-foreground">
              {t("nodeDetail.kernel.noProxies")}
            </div>
          ) : (
            <div className="max-h-96 overflow-auto border-t border-border">
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>{t("nodeDetail.kernel.colName")}</TableHead>
                    <TableHead>{t("nodeDetail.kernel.colType")}</TableHead>
                    <TableHead>{t("nodeDetail.kernel.colStatus")}</TableHead>
                    <TableHead>{t("nodeDetail.kernel.colUdp")}</TableHead>
                    <TableHead>{t("nodeDetail.kernel.colCurrent")}</TableHead>
                    <TableHead className="text-right">{t("nodeDetail.kernel.colDelay")}</TableHead>
                    <TableHead className="w-12 text-right" />
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {filteredProxies.map((p) => {
                    const live = delayResults[p.name]
                    const delay = live ? live.delay : (p.last_delay ?? 0)
                    const hasError = Boolean(live?.error && live.delay <= 0)
                    const isBuiltin = BUILTIN_PROXY_TYPES.has(p.type)
                    return (
                      <TableRow key={p.name} className="text-xs">
                        <TableCell className="font-mono font-medium text-foreground">
                          {p.name}
                        </TableCell>
                        <TableCell>
                          <Badge variant="outline" className="px-1.5 py-0 text-[10px]">
                            {p.type}
                          </Badge>
                        </TableCell>
                        <TableCell>
                          <Badge
                            variant="secondary"
                            className={
                              p.alive
                                ? "bg-success/15 text-success"
                                : "bg-destructive/15 text-destructive"
                            }
                          >
                            {p.alive ? t("nodeDetail.kernel.alive") : t("nodeDetail.kernel.down")}
                          </Badge>
                        </TableCell>
                        <TableCell className="text-muted-foreground">
                          {p.udp ? "UDP" : "-"}
                        </TableCell>
                        <TableCell className="max-w-44 truncate font-mono text-muted-foreground">
                          {p.now ||
                            (p.all?.length
                              ? t("nodeDetail.kernel.groupItems", { count: p.all.length })
                              : "-")}
                        </TableCell>
                        <TableCell className="text-right font-mono tabular-nums">
                          {hasError ? (
                            <Tooltip>
                              <TooltipTrigger
                                render={
                                  <Badge variant="destructive" className="cursor-help text-[10px]">
                                    {t("nodeDetail.kernel.timeout")}
                                  </Badge>
                                }
                              />
                              <TooltipContent className="max-w-xs">{live?.error}</TooltipContent>
                            </Tooltip>
                          ) : delay > 0 ? (
                            <span
                              className={cn(
                                delay < 150
                                  ? "text-success"
                                  : delay < 400
                                    ? "text-warning"
                                    : "text-destructive"
                              )}
                            >
                              {delay} ms
                            </span>
                          ) : (
                            <span className="text-muted-foreground">-</span>
                          )}
                        </TableCell>
                        <TableCell className="text-right">
                          {!isBuiltin && (
                            <Tooltip>
                              <TooltipTrigger
                                render={
                                  <Button
                                    type="button"
                                    variant="ghost"
                                    size="icon-sm"
                                    className="size-7"
                                    disabled={probeMutation.isPending}
                                    onClick={() => probeMutation.mutate([p.name])}
                                    aria-label={t("nodeDetail.kernel.testOne")}
                                  >
                                    <Activity className="size-3.5" />
                                  </Button>
                                }
                              />
                              <TooltipContent>{t("nodeDetail.kernel.testOne")}</TooltipContent>
                            </Tooltip>
                          )}
                        </TableCell>
                      </TableRow>
                    )
                  })}
                </TableBody>
              </Table>
            </div>
          )}
        </CardContent>
      </Card>

      {/* Rule Providers */}
      <Card>
        <CardHeader className="flex flex-row items-center gap-2 pb-3">
          <Shield className="size-4 text-muted-foreground" />
          <CardTitle className="text-sm font-semibold">
            {t("nodeDetail.kernel.providersTitle")}
          </CardTitle>
          <Badge variant="outline" className="font-mono text-xs tabular-nums">
            {ruleProviders.length}
          </Badge>
        </CardHeader>
        <CardContent className="p-0">
          {ruleProviders.length === 0 ? (
            <div className="p-6 text-center text-xs text-muted-foreground">
              {t("nodeDetail.kernel.noProviders")}
            </div>
          ) : (
            <div className="overflow-x-auto border-t border-border">
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>{t("nodeDetail.kernel.colName")}</TableHead>
                    <TableHead>{t("nodeDetail.kernel.colBehavior")}</TableHead>
                    <TableHead>{t("nodeDetail.kernel.colFormat")}</TableHead>
                    <TableHead>{t("nodeDetail.kernel.colVehicle")}</TableHead>
                    <TableHead className="text-right">
                      {t("nodeDetail.kernel.colRuleCount")}
                    </TableHead>
                    <TableHead className="text-right">
                      {t("nodeDetail.kernel.colUpdatedAt")}
                    </TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {ruleProviders.map((rp) => (
                    <TableRow key={rp.name} className="text-xs">
                      <TableCell className="font-mono font-medium text-foreground">
                        {rp.name}
                      </TableCell>
                      <TableCell className="text-muted-foreground">{rp.behavior || "-"}</TableCell>
                      <TableCell className="uppercase text-muted-foreground">
                        {rp.format || "-"}
                      </TableCell>
                      <TableCell className="text-muted-foreground">
                        {rp.vehicle_type || "-"}
                      </TableCell>
                      <TableCell className="text-right font-mono tabular-nums">
                        {rp.rule_count}
                      </TableCell>
                      <TableCell className="whitespace-nowrap text-right text-muted-foreground tabular-nums">
                        {rp.updated_at ? formatDateTime(rp.updated_at, i18n.language) : "-"}
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            </div>
          )}
        </CardContent>
      </Card>

      {/* Loaded Rules */}
      <Card>
        <CardHeader className="flex flex-row flex-wrap items-center justify-between gap-2 pb-3">
          <div className="flex items-center gap-2">
            <CardTitle className="text-sm font-semibold">
              {t("nodeDetail.kernel.rulesTitle")}
            </CardTitle>
            <Badge variant="outline" className="font-mono text-xs tabular-nums">
              {query.data?.rules_total ?? rules.length}
            </Badge>
          </div>
          <div className="relative w-56">
            <Search className="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-muted-foreground" />
            <Input
              value={ruleSearch}
              onChange={(e) => setRuleSearch(e.target.value)}
              placeholder={t("nodeDetail.kernel.searchRules")}
              className="h-8 pl-8 text-xs"
            />
          </div>
        </CardHeader>
        <CardContent className="p-0">
          {filteredRules.length === 0 ? (
            <div className="p-6 text-center text-xs text-muted-foreground">
              {t("nodeDetail.kernel.noRules")}
            </div>
          ) : (
            <div className="max-h-96 overflow-auto border-t border-border">
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead className="w-40">{t("nodeDetail.kernel.colRuleType")}</TableHead>
                    <TableHead>{t("nodeDetail.kernel.colRulePayload")}</TableHead>
                    <TableHead className="w-48">{t("nodeDetail.kernel.colRuleTarget")}</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {filteredRules.map((r, idx) => (
                    <TableRow key={`${r.type}-${r.payload}-${r.proxy}-${idx}`} className="text-xs">
                      <TableCell>
                        <Badge variant="outline" className="px-1.5 py-0 font-mono text-[10px]">
                          {r.type}
                        </Badge>
                      </TableCell>
                      <TableCell className="font-mono text-foreground">
                        {r.payload || "-"}
                      </TableCell>
                      <TableCell className="font-mono text-muted-foreground">{r.proxy}</TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            </div>
          )}
        </CardContent>
      </Card>
    </div>
  )
}
