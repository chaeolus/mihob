import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import {
  Activity,
  ArrowLeft,
  Clock,
  Cpu,
  HardDrive,
  Network,
  Pencil,
  Radio,
  RotateCcw,
  ScrollText,
  Send,
  Server,
  Terminal,
  TrendingUp,
} from "lucide-react"
import { lazy, Suspense, useState } from "react"
import { useTranslation } from "react-i18next"
import { Link, useParams, useSearchParams } from "react-router-dom"
import { toast } from "sonner"
import { ConfirmActionDialog, ErrorState } from "@/components/common/CommonUI"
import { NodeStatusCell } from "@/components/common/NodeDisplay"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent } from "@/components/ui/card"
import { Progress } from "@/components/ui/progress"
import { Skeleton } from "@/components/ui/skeleton"
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { api, queryKeys } from "@/lib/api"
import { formatBytes, formatDuration, formatRate } from "@/lib/format"
import { NodeConnectionsTab } from "./nodes/detail/NodeConnectionsTab"
import { NodeKernelTab } from "./nodes/detail/NodeKernelTab"
import { NodeLogsTab } from "./nodes/detail/NodeLogsTab"

const NodeTrafficTab = lazy(() =>
  import("./nodes/detail/NodeTrafficTab").then((m) => ({ default: m.NodeTrafficTab }))
)

const InboundManagerSheet = lazy(() =>
  import("./nodes/InboundManagerSheet").then((m) => ({ default: m.InboundManagerSheet }))
)
const InstallCommandDialog = lazy(() =>
  import("./nodes/InstallCommandDialog").then((m) => ({ default: m.InstallCommandDialog }))
)
const NodeFormDialog = lazy(() =>
  import("./nodes/NodeFormDialog").then((m) => ({ default: m.NodeFormDialog }))
)

type DetailTab = "connections" | "kernel" | "logs" | "traffic"
const VALID_TABS = new Set<DetailTab>(["connections", "kernel", "logs", "traffic"])

export function NodeDetailPage() {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const params = useParams<{ id: string }>()
  const nodeId = Number(params.id)
  const [searchParams, setSearchParams] = useSearchParams()

  const rawTab = searchParams.get("tab") as DetailTab | null
  const activeTab: DetailTab = rawTab && VALID_TABS.has(rawTab) ? rawTab : "connections"

  const [editOpen, setEditOpen] = useState(false)
  const [inboundOpen, setInboundOpen] = useState(false)
  const [installOpen, setInstallOpen] = useState(false)
  const [pendingAction, setPendingAction] = useState<"push" | "restart" | null>(null)

  const handleTabChange = (val: string) => {
    const next: DetailTab = VALID_TABS.has(val as DetailTab) ? (val as DetailTab) : "connections"
    const nextParams = new URLSearchParams(searchParams)
    if (next === "connections") {
      nextParams.delete("tab")
    } else {
      nextParams.set("tab", next)
    }
    setSearchParams(nextParams, { replace: true })
  }

  const nodeQuery = useQuery({
    queryKey: queryKeys.node(nodeId),
    queryFn: () => api.getNode(nodeId),
    enabled: Number.isFinite(nodeId) && nodeId > 0,
    refetchInterval: 5_000,
  })

  const latestMihomoQuery = useQuery({
    queryKey: queryKeys.mihomoLatest,
    queryFn: () => api.getLatestMihomo(false),
    staleTime: 5 * 60_000,
    retry: false,
  })

  const pushMutation = useMutation({
    mutationFn: () => api.pushNodeConfig(nodeId),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: queryKeys.node(nodeId) })
      qc.invalidateQueries({ queryKey: queryKeys.nodes })
      toast.success(t("nodes.toastPushed"))
      setPendingAction(null)
    },
    onError: (err: Error) => toast.error(err.message),
  })

  const restartMutation = useMutation({
    mutationFn: () => api.restartNode(nodeId),
    onSuccess: () => {
      toast.success(t("nodes.toastRestarted"))
      setPendingAction(null)
    },
    onError: (err: Error) => toast.error(err.message),
  })

  if (!Number.isFinite(nodeId) || nodeId <= 0) {
    return <ErrorState message={t("nodeDetail.invalidNodeId")} />
  }

  if (nodeQuery.isLoading) {
    return (
      <div className="space-y-5">
        <Skeleton className="h-14 w-full" />
        <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-6">
          {Array.from({ length: 6 }).map((_, i) => (
            <Skeleton key={i} className="h-24 w-full" />
          ))}
        </div>
        <Skeleton className="h-72 w-full" />
      </div>
    )
  }

  if (nodeQuery.isError || !nodeQuery.data) {
    return (
      <div className="space-y-4">
        <Link
          to="/nodes"
          className="inline-flex items-center gap-1.5 text-xs text-muted-foreground hover:text-foreground"
        >
          <ArrowLeft className="size-3.5" />
          {t("nodeDetail.backToNodes")}
        </Link>
        <ErrorState
          message={nodeQuery.error?.message || t("nodeDetail.notFound")}
          onRetry={() => nodeQuery.refetch()}
        />
      </div>
    )
  }

  const node = nodeQuery.data
  const memPct =
    node.mem_total > 0 ? Math.min(100, Math.round((node.mem_used / node.mem_total) * 100)) : 0
  const cpuPct = Math.min(100, Math.max(0, Math.round(node.cpu_percent * 10) / 10))
  const platform = [node.os, node.arch].filter(Boolean).join("/")

  return (
    <div className="space-y-5">
      {/* Header */}
      <div className="flex flex-wrap items-start justify-between gap-4">
        <div className="min-w-0 space-y-2">
          <Link
            to="/nodes"
            className="inline-flex items-center gap-1 text-xs text-muted-foreground transition-colors hover:text-foreground"
          >
            <ArrowLeft className="size-3.5" />
            {t("nodeDetail.backToNodes")}
          </Link>
          <div className="flex flex-wrap items-center gap-2.5">
            <h1 className="text-xl font-semibold tracking-tight text-foreground">{node.name}</h1>
            <span className="font-mono text-xs text-muted-foreground">{node.host}</span>
            {platform && (
              <Badge variant="outline" className="font-mono text-[11px]">
                {platform}
              </Badge>
            )}
            {(node.tags ?? []).map((tag) => (
              <Badge key={tag} variant="secondary" className="text-[11px] font-normal">
                {tag}
              </Badge>
            ))}
          </div>
          <NodeStatusCell node={node} latestVersion={latestMihomoQuery.data?.version ?? ""} />
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <Button variant="outline" size="sm" onClick={() => setPendingAction("push")}>
            <Send className="mr-1.5 size-3.5" />
            {t("nodes.pushConfig")}
          </Button>
          <Button
            variant="outline"
            size="sm"
            disabled={!node.online}
            onClick={() => setPendingAction("restart")}
          >
            <RotateCcw className="mr-1.5 size-3.5" />
            {t("nodes.restartMihomo")}
          </Button>
          <Button variant="outline" size="sm" onClick={() => setInboundOpen(true)}>
            <Radio className="mr-1.5 size-3.5" />
            {t("nodes.btnProtocol")}
          </Button>
          <Button variant="outline" size="sm" onClick={() => setInstallOpen(true)}>
            <Terminal className="mr-1.5 size-3.5" />
            {t("nodes.btnDeploy")}
          </Button>
          <Button variant="outline" size="sm" onClick={() => setEditOpen(true)}>
            <Pencil className="mr-1.5 size-3.5" />
            {t("common.edit")}
          </Button>
        </div>
      </div>

      {/* KPI Cards */}
      <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-6">
        <Card className="py-3.5">
          <CardContent className="space-y-2 px-4 py-0">
            <div className="flex items-center justify-between text-xs text-muted-foreground">
              <span>{t("nodeDetail.kpi.cpu")}</span>
              <Cpu className="size-3.5" />
            </div>
            <div className="text-lg font-semibold tabular-nums">
              {node.online ? `${cpuPct.toFixed(1)}%` : "-"}
            </div>
            <Progress value={node.online ? cpuPct : 0} className="h-1.5" />
          </CardContent>
        </Card>

        <Card className="py-3.5">
          <CardContent className="space-y-2 px-4 py-0">
            <div className="flex items-center justify-between text-xs text-muted-foreground">
              <span>{t("nodeDetail.kpi.hostMemory")}</span>
              <HardDrive className="size-3.5" />
            </div>
            <div className="text-lg font-semibold tabular-nums">
              {node.online && node.mem_total > 0 ? `${memPct}%` : "-"}
            </div>
            <div className="truncate text-[11px] text-muted-foreground tabular-nums">
              {node.online && node.mem_total > 0
                ? `${formatBytes(node.mem_used)} / ${formatBytes(node.mem_total)}`
                : "-"}
            </div>
          </CardContent>
        </Card>

        <Card className="py-3.5">
          <CardContent className="space-y-2 px-4 py-0">
            <div className="flex items-center justify-between text-xs text-muted-foreground">
              <span>{t("nodeDetail.kpi.coreMemory")}</span>
              <Server className="size-3.5" />
            </div>
            <div className="text-lg font-semibold tabular-nums">
              {node.online ? formatBytes(node.mihomo_mem_used) : "-"}
            </div>
            <div className="truncate font-mono text-[11px] text-muted-foreground">
              {node.mihomo_version || "-"}
            </div>
          </CardContent>
        </Card>

        <Card className="py-3.5">
          <CardContent className="space-y-1.5 px-4 py-0">
            <div className="flex items-center justify-between text-xs text-muted-foreground">
              <span>{t("nodeDetail.kpi.liveRate")}</span>
              <Activity className="size-3.5" />
            </div>
            <div className="text-sm font-semibold tabular-nums">
              ↑ {node.online ? formatRate(node.up_rate) : "-"}
            </div>
            <div className="text-sm font-semibold text-muted-foreground tabular-nums">
              ↓ {node.online ? formatRate(node.down_rate) : "-"}
            </div>
          </CardContent>
        </Card>

        <Card className="py-3.5">
          <CardContent className="space-y-2 px-4 py-0">
            <div className="flex items-center justify-between text-xs text-muted-foreground">
              <span>{t("nodeDetail.kpi.connections")}</span>
              <Network className="size-3.5" />
            </div>
            <div className="text-lg font-semibold tabular-nums">
              {node.online ? node.active_connections : 0}
            </div>
            <div className="truncate text-[11px] text-muted-foreground tabular-nums">
              {t("nodeDetail.kpi.inboundsCount", { count: node.inbound_count })}
            </div>
          </CardContent>
        </Card>

        <Card className="py-3.5">
          <CardContent className="space-y-2 px-4 py-0">
            <div className="flex items-center justify-between text-xs text-muted-foreground">
              <span>{t("nodeDetail.kpi.uptime")}</span>
              <Clock className="size-3.5" />
            </div>
            <div className="text-lg font-semibold tabular-nums">
              {node.online ? formatDuration(node.uptime_sec) : "-"}
            </div>
            <div className="truncate font-mono text-[11px] text-muted-foreground">
              {node.config_hash ? node.config_hash.slice(0, 12) : "-"}
            </div>
          </CardContent>
        </Card>
      </div>

      {/* Tabs */}
      <Tabs value={activeTab} onValueChange={handleTabChange} className="space-y-4">
        <TabsList className="h-auto max-w-full flex-wrap">
          <TabsTrigger value="connections">
            <Network className="size-3.5 shrink-0" />
            <span>{t("nodeDetail.tabs.connections")}</span>
          </TabsTrigger>
          <TabsTrigger value="kernel">
            <Server className="size-3.5 shrink-0" />
            <span>{t("nodeDetail.tabs.kernel")}</span>
          </TabsTrigger>
          <TabsTrigger value="logs">
            <ScrollText className="size-3.5 shrink-0" />
            <span>{t("nodeDetail.tabs.logs")}</span>
          </TabsTrigger>
          <TabsTrigger value="traffic">
            <TrendingUp className="size-3.5 shrink-0" />
            <span>{t("nodeDetail.tabs.traffic")}</span>
          </TabsTrigger>
        </TabsList>

        <TabsContent value="connections" className="mt-0">
          <NodeConnectionsTab node={node} active={activeTab === "connections"} />
        </TabsContent>

        <TabsContent value="kernel" className="mt-0">
          <NodeKernelTab node={node} active={activeTab === "kernel"} />
        </TabsContent>

        <TabsContent value="logs" className="mt-0">
          <NodeLogsTab node={node} active={activeTab === "logs"} />
        </TabsContent>

        <TabsContent value="traffic" className="mt-0">
          <Suspense fallback={<Skeleton className="h-72 w-full" />}>
            <NodeTrafficTab
              node={node}
              active={activeTab === "traffic"}
              onManageInbounds={() => setInboundOpen(true)}
            />
          </Suspense>
        </TabsContent>
      </Tabs>

      {editOpen && (
        <Suspense fallback={null}>
          <NodeFormDialog open={editOpen} onOpenChange={setEditOpen} node={node} />
        </Suspense>
      )}
      {installOpen && (
        <Suspense fallback={null}>
          <InstallCommandDialog node={node} open={installOpen} onOpenChange={setInstallOpen} />
        </Suspense>
      )}
      {inboundOpen && (
        <Suspense fallback={null}>
          <InboundManagerSheet node={node} open={inboundOpen} onOpenChange={setInboundOpen} />
        </Suspense>
      )}

      <ConfirmActionDialog
        open={Boolean(pendingAction)}
        onOpenChange={(o) => !o && setPendingAction(null)}
        title={
          pendingAction === "push"
            ? t("nodes.confirmPushTitle", { name: node.name })
            : t("nodes.confirmRestartTitle", { name: node.name })
        }
        description={
          pendingAction === "push"
            ? node.online
              ? t("nodes.confirmPushDesc")
              : t("nodes.confirmPushOfflineDesc")
            : t("nodes.confirmRestartDesc")
        }
        confirmLabel={
          pendingAction === "push" ? t("nodes.confirmPushAction") : t("nodes.confirmRestartAction")
        }
        loading={pushMutation.isPending || restartMutation.isPending}
        onConfirm={() => {
          if (pendingAction === "push") pushMutation.mutate()
          else if (pendingAction === "restart") restartMutation.mutate()
        }}
      />
    </div>
  )
}
