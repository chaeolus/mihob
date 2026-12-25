import { zodResolver } from "@hookform/resolvers/zod"
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { Download, Loader2, RefreshCw, RotateCcw, Sparkles, Trash2 } from "lucide-react"
import { useEffect, useMemo, useState } from "react"
import { useForm } from "react-hook-form"
import { useTranslation } from "react-i18next"
import { toast } from "sonner"
import { z } from "zod"
import { ErrorState } from "@/components/common/CommonUI"
import { DateRangePicker, type DateRangeValue } from "@/components/common/DateRangePicker"
import { FormSwitchCard } from "@/components/common/FormControls"
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import {
  Form,
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from "@/components/ui/form"
import { NumberInput } from "@/components/ui/number-field"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { Separator } from "@/components/ui/separator"
import { Skeleton } from "@/components/ui/skeleton"
import { api, queryKeys } from "@/lib/api"
import { formatBytes } from "@/lib/format"

type PolicyFormValues = {
  domain_stats_enabled: boolean
  domain_stats_retention_days: number
  node_expire_delete_days: number
}

type PendingCleanupAction =
  | { kind: "traffic"; mode: "days"; days: number }
  | { kind: "traffic"; mode: "all" }
  | { kind: "traffic"; mode: "range"; range: DateRangeValue }
  | { kind: "domain_traffic"; mode: "days"; days: number }
  | { kind: "domain_traffic"; mode: "all" }
  | { kind: "domain_traffic"; mode: "range"; range: DateRangeValue }
  | { kind: "deleted_nodes" }
  | { kind: "logs" }
  | { kind: "expired_nodes"; mode: "days"; days: number }
  | { kind: "expired_nodes"; mode: "all" }
  | { kind: "expired_nodes"; mode: "range"; range: DateRangeValue }

export function DatabaseTab() {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const [vacuumConfirmOpen, setVacuumConfirmOpen] = useState(false)
  const [pendingCleanup, setPendingCleanup] = useState<PendingCleanupAction | null>(null)
  const [trafficMode, setTrafficMode] = useState<string>("90")
  const [trafficRange, setTrafficRange] = useState<DateRangeValue | null>(null)
  const [domainTrafficMode, setDomainTrafficMode] = useState<string>("30")
  const [domainTrafficRange, setDomainTrafficRange] = useState<DateRangeValue | null>(null)
  const [expiredOfflineMode, setExpiredOfflineMode] = useState<string>("30")
  const [expiredOfflineRange, setExpiredOfflineRange] = useState<DateRangeValue | null>(null)

  const statsQuery = useQuery({
    queryKey: queryKeys.databaseStats,
    queryFn: api.getDatabaseStats,
  })

  const settingsQuery = useQuery({
    queryKey: queryKeys.settings,
    queryFn: api.getSettings,
  })

  const policySchema = useMemo(
    () =>
      z.object({
        domain_stats_enabled: z.boolean(),
        domain_stats_retention_days: z.coerce.number().int().min(1).max(365),
        node_expire_delete_days: z.coerce.number().int().min(0).max(3650),
      }),
    []
  )

  const policyForm = useForm<PolicyFormValues>({
    resolver: zodResolver(policySchema),
    defaultValues: {
      domain_stats_enabled: false,
      domain_stats_retention_days: 30,
      node_expire_delete_days: 0,
    },
  })

  useEffect(() => {
    if (settingsQuery.data) {
      policyForm.reset({
        domain_stats_enabled: Boolean(settingsQuery.data.domain_stats_enabled),
        domain_stats_retention_days: settingsQuery.data.domain_stats_retention_days ?? 30,
        node_expire_delete_days: settingsQuery.data.node_expire_delete_days ?? 0,
      })
    }
  }, [settingsQuery.data, policyForm])

  const savePolicyMutation = useMutation({
    mutationFn: (v: PolicyFormValues) =>
      api.updateSettings({
        domain_stats_enabled: Boolean(v.domain_stats_enabled),
        domain_stats_retention_days: Math.max(1, Number(v.domain_stats_retention_days || 30)),
        node_expire_delete_days: Math.max(0, Number(v.node_expire_delete_days || 0)),
      }),
    onSuccess: (updated) => {
      qc.setQueryData(queryKeys.settings, updated)
      qc.invalidateQueries({ queryKey: ["dashboard", "traffic-domains"] })
      toast.success(t("settings.toastSaved"))
    },
    onError: (err: Error) => toast.error(err.message),
  })

  const backupMutation = useMutation({
    mutationFn: () => api.downloadDatabaseBackup(),
    onSuccess: ({ blob, filename }) => {
      const url = URL.createObjectURL(blob)
      const a = document.createElement("a")
      a.href = url
      a.download = filename
      document.body.appendChild(a)
      a.click()
      a.remove()
      URL.revokeObjectURL(url)
      toast.success(t("settings.toastBackupSuccess"))
    },
    onError: (err: Error) => toast.error(err.message),
  })

  const vacuumMutation = useMutation({
    mutationFn: () => api.vacuumDatabase(),
    onSuccess: (res) => {
      qc.invalidateQueries({ queryKey: queryKeys.databaseStats })
      setVacuumConfirmOpen(false)
      toast.success(
        t("settings.database.toastVacuumSuccess", {
          reclaimed: formatBytes(res.reclaimed_bytes),
          after: formatBytes(res.after_bytes),
        })
      )
    },
    onError: (err: Error) => toast.error(err.message),
  })

  const cleanupMutation = useMutation({
    mutationFn: (action: PendingCleanupAction) => {
      switch (action.kind) {
        case "traffic":
          if (action.mode === "all") return api.cleanupDatabase({ traffic_clear_all: true })
          if (action.mode === "range") {
            return api.cleanupDatabase({
              traffic_start: action.range.start,
              traffic_end: action.range.end,
            })
          }
          return api.cleanupDatabase({ traffic_older_than_days: action.days })
        case "domain_traffic":
          if (action.mode === "all") return api.cleanupDatabase({ domain_traffic_clear_all: true })
          if (action.mode === "range") {
            return api.cleanupDatabase({
              domain_traffic_start: action.range.start,
              domain_traffic_end: action.range.end,
            })
          }
          return api.cleanupDatabase({ domain_traffic_older_than_days: action.days })
        case "deleted_nodes":
          return api.cleanupDatabase({ clear_deleted_node_traffic: true })
        case "logs":
          return api.cleanupDatabase({ clear_notification_logs: true })
        case "expired_nodes":
          if (action.mode === "all") {
            return api.cleanupDatabase({ delete_all_expired_offline_nodes: true })
          }
          if (action.mode === "range") {
            return api.cleanupDatabase({
              expired_nodes_start: action.range.start,
              expired_nodes_end: action.range.end,
            })
          }
          return api.cleanupDatabase({ delete_expired_offline_nodes_days: action.days })
      }
    },
    onSuccess: (res) => {
      qc.invalidateQueries({ queryKey: queryKeys.databaseStats })
      qc.invalidateQueries({ queryKey: queryKeys.notificationLogs })
      qc.invalidateQueries({ queryKey: queryKeys.nodes })
      qc.invalidateQueries({ queryKey: queryKeys.dashboard })
      setPendingCleanup(null)
      const totalTraffic =
        (res.traffic_deleted ?? 0) +
        (res.domain_traffic_deleted ?? 0) +
        (res.deleted_node_traffic_removed ?? 0)
      toast.success(
        t("settings.database.toastCleanupSummary", {
          traffic: totalTraffic,
          logs: res.logs_deleted ?? 0,
          nodes: res.expired_nodes_deleted ?? 0,
        })
      )
    },
    onError: (err: Error) => toast.error(err.message),
  })

  const stats = statsQuery.data?.stats
  const runtime = statsQuery.data?.runtime
  const trafficRows = stats?.table_counts.traffic_hourly ?? 0
  const domainRows = stats?.table_counts.traffic_domain_daily ?? 0
  const deletedNodesCount = stats?.table_counts.deleted_nodes ?? 0
  const logsCount = stats?.table_counts.notification_logs ?? 0

  const cleanupDialogMeta = useMemo(() => {
    if (!pendingCleanup) return null
    switch (pendingCleanup.kind) {
      case "traffic":
        return {
          title: t("settings.database.confirmTrafficTitle"),
          desc:
            pendingCleanup.mode === "all"
              ? t("settings.database.confirmTrafficAllDesc", {
                  count: trafficRows.toLocaleString(),
                })
              : pendingCleanup.mode === "range"
                ? t("settings.database.confirmTrafficRangeDesc", {
                    start: pendingCleanup.range.start,
                    end: pendingCleanup.range.end,
                  })
                : t("settings.database.confirmTrafficDesc", { days: pendingCleanup.days }),
        }
      case "domain_traffic":
        return {
          title: t("settings.database.confirmDomainTitle"),
          desc:
            pendingCleanup.mode === "all"
              ? t("settings.database.confirmDomainAllDesc", {
                  count: domainRows.toLocaleString(),
                })
              : pendingCleanup.mode === "range"
                ? t("settings.database.confirmDomainRangeDesc", {
                    start: pendingCleanup.range.start,
                    end: pendingCleanup.range.end,
                  })
                : t("settings.database.confirmDomainDesc", { days: pendingCleanup.days }),
        }
      case "deleted_nodes":
        return {
          title: t("settings.database.confirmDeletedNodesTitle"),
          desc: t("settings.database.confirmDeletedNodesDesc", { count: deletedNodesCount }),
        }
      case "logs":
        return {
          title: t("settings.database.confirmLogsTitle"),
          desc: t("settings.database.confirmLogsDesc", { count: logsCount }),
        }
      case "expired_nodes":
        return {
          title: t("settings.database.confirmExpiredNodesTitle"),
          desc:
            pendingCleanup.mode === "all"
              ? t("settings.database.confirmExpiredNodesAllDesc")
              : pendingCleanup.mode === "range"
                ? t("settings.database.confirmExpiredNodesRangeDesc", {
                    start: pendingCleanup.range.start,
                    end: pendingCleanup.range.end,
                  })
                : t("settings.database.confirmExpiredNodesDesc", { days: pendingCleanup.days }),
        }
    }
  }, [pendingCleanup, trafficRows, domainRows, deletedNodesCount, logsCount, t])

  return (
    <div className="space-y-6">
      {/* Header */}
      <div className="flex flex-wrap items-start justify-between gap-2">
        <div className="space-y-1">
          <h2 className="text-base font-semibold text-foreground">
            {t("settings.database.title")}
          </h2>
          <p className="text-sm text-muted-foreground">{t("settings.database.desc")}</p>
        </div>
        <Button
          type="button"
          variant="outline"
          size="sm"
          onClick={() => statsQuery.refetch()}
          disabled={statsQuery.isFetching}
        >
          <RefreshCw className={`mr-1.5 size-3.5 ${statsQuery.isFetching ? "animate-spin" : ""}`} />
          {t("common.refresh")}
        </Button>
      </div>

      <Separator />

      {/* Storage Overview */}
      {statsQuery.isError ? (
        <ErrorState message={statsQuery.error.message} onRetry={() => statsQuery.refetch()} />
      ) : statsQuery.isLoading || !stats ? (
        <div className="grid gap-3 sm:grid-cols-4">
          {[1, 2, 3, 4].map((n) => (
            <Skeleton key={n} className="h-20 w-full rounded-lg" />
          ))}
        </div>
      ) : (
        <>
          <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
            <div className="rounded-lg border border-border bg-card p-3.5">
              <div className="text-xs text-muted-foreground">
                {t("settings.database.totalSize")}
              </div>
              <div className="mt-1 font-mono text-lg font-semibold tabular-nums text-foreground">
                {formatBytes(stats.total_size_bytes)}
              </div>
              <div className="mt-0.5 text-xs text-muted-foreground">
                {t("settings.database.journalMode", { mode: stats.journal_mode.toUpperCase() })}
              </div>
            </div>
            <div className="rounded-lg border border-border bg-card p-3.5">
              <div className="text-xs text-muted-foreground">{t("settings.database.dbAndWal")}</div>
              <div className="mt-1 font-mono text-lg font-semibold tabular-nums text-foreground">
                {formatBytes(stats.db_size_bytes)}
              </div>
              <div className="mt-0.5 font-mono text-xs tabular-nums text-muted-foreground">
                WAL: {formatBytes(stats.wal_size_bytes)}
              </div>
            </div>
            <div className="rounded-lg border border-border bg-card p-3.5">
              <div className="text-xs text-muted-foreground">
                {t("settings.database.reclaimable")}
              </div>
              <div className="mt-1 font-mono text-lg font-semibold tabular-nums text-foreground">
                {formatBytes(stats.reclaimable_bytes)}
              </div>
              <div className="mt-0.5 font-mono text-xs tabular-nums text-muted-foreground">
                {t("settings.database.freePages", { count: stats.freelist_count })}
              </div>
            </div>
            <div className="rounded-lg border border-border bg-card p-3.5">
              <div className="text-xs text-muted-foreground">
                {t("settings.database.historyRows")}
              </div>
              <div className="mt-1 font-mono text-lg font-semibold tabular-nums text-foreground">
                {trafficRows.toLocaleString()}
              </div>
              <div className="mt-0.5 text-xs tabular-nums text-muted-foreground">
                {t("settings.database.logsCount", { count: logsCount })}
              </div>
            </div>
          </div>

          <div className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
            <span>{t("settings.database.entitiesSummary")}</span>
            <Badge variant="secondary" className="font-mono text-xs font-normal tabular-nums">
              {t("settings.database.countNodes", { count: stats.table_counts.nodes ?? 0 })}
            </Badge>
            <Badge variant="secondary" className="font-mono text-xs font-normal tabular-nums">
              {t("settings.database.countInbounds", { count: stats.table_counts.inbounds ?? 0 })}
            </Badge>
            <Badge variant="secondary" className="font-mono text-xs font-normal tabular-nums">
              {t("settings.database.countUsers", { count: stats.table_counts.users ?? 0 })}
            </Badge>
            <Badge variant="secondary" className="font-mono text-xs font-normal tabular-nums">
              {t("settings.database.countCerts", { count: stats.table_counts.certificates ?? 0 })}
            </Badge>
            <Badge variant="secondary" className="font-mono text-xs font-normal tabular-nums">
              {t("settings.database.countTemplates", { count: stats.table_counts.templates ?? 0 })}
            </Badge>
            <Badge variant="secondary" className="font-mono text-xs font-normal tabular-nums">
              {t("settings.database.countDomainRows", { count: domainRows })}
            </Badge>
            <Badge variant="secondary" className="font-mono text-xs font-normal tabular-nums">
              {t("settings.database.countDeletedNodes", { count: deletedNodesCount })}
            </Badge>
          </div>
        </>
      )}

      <Separator />

      {/* Auto Retention & Lifecycle Policies */}
      <div className="space-y-4">
        <div className="flex flex-wrap items-start justify-between gap-2">
          <div className="space-y-1">
            <h3 className="text-sm font-medium text-foreground">
              {t("settings.lifecycleSectionTitle")}
            </h3>
            <p className="text-xs text-muted-foreground">{t("settings.lifecycleSectionDesc")}</p>
          </div>
          {runtime && (
            <Badge variant="outline" className="font-mono text-xs font-normal tabular-nums">
              {t("settings.database.autoRetentionHint", {
                value:
                  runtime.traffic_retention_days > 0
                    ? t("settings.database.retentionDaysValue", {
                        days: runtime.traffic_retention_days,
                      })
                    : t("settings.database.retentionForever"),
              })}
            </Badge>
          )}
        </div>

        {settingsQuery.isLoading ? (
          <Skeleton className="h-24 w-full" />
        ) : (
          <Form {...policyForm}>
            <form
              noValidate
              onSubmit={policyForm.handleSubmit((v) => savePolicyMutation.mutate(v))}
              className="space-y-4"
            >
              <FormField
                control={policyForm.control}
                name="domain_stats_enabled"
                render={({ field }) => (
                  <FormItem>
                    <FormControl>
                      <FormSwitchCard
                        label={t("settings.domainStatsEnabled")}
                        description={t("settings.domainStatsEnabledDesc")}
                        checked={field.value}
                        onCheckedChange={field.onChange}
                      />
                    </FormControl>
                  </FormItem>
                )}
              />

              <div className="grid items-start gap-4 sm:grid-cols-2">
                <FormField
                  control={policyForm.control}
                  name="node_expire_delete_days"
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t("settings.nodeExpireDeleteDays")}</FormLabel>
                      <FormControl>
                        <NumberInput
                          min={0}
                          max={3650}
                          step={1}
                          unit={t("settings.daysUnit")}
                          {...field}
                        />
                      </FormControl>
                      <FormDescription>{t("settings.nodeExpireDeleteDaysDesc")}</FormDescription>
                      <FormMessage />
                    </FormItem>
                  )}
                />
                <FormField
                  control={policyForm.control}
                  name="domain_stats_retention_days"
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t("settings.domainStatsRetentionDays")}</FormLabel>
                      <FormControl>
                        <NumberInput
                          min={1}
                          max={365}
                          step={1}
                          unit={t("settings.daysUnit")}
                          {...field}
                        />
                      </FormControl>
                      <FormDescription>
                        {t("settings.domainStatsRetentionDaysDesc")}
                      </FormDescription>
                      <FormMessage />
                    </FormItem>
                  )}
                />
              </div>

              <div className="flex items-center justify-between gap-2 pt-1">
                <div>
                  {policyForm.formState.isDirty && (
                    <Badge variant="secondary" className="text-xs font-normal">
                      {t("settings.unsavedChanges")}
                    </Badge>
                  )}
                </div>
                <div className="flex items-center gap-2">
                  {policyForm.formState.isDirty && (
                    <Button
                      type="button"
                      variant="ghost"
                      size="sm"
                      onClick={() => policyForm.reset()}
                      disabled={savePolicyMutation.isPending}
                    >
                      <RotateCcw className="mr-1.5 size-3.5" />
                      {t("settings.discardChanges")}
                    </Button>
                  )}
                  <Button type="submit" size="sm" disabled={savePolicyMutation.isPending}>
                    {savePolicyMutation.isPending && (
                      <Loader2 className="mr-1.5 size-4 animate-spin" />
                    )}
                    {t("settings.saveSettings")}
                  </Button>
                </div>
              </div>
            </form>
          </Form>
        )}
      </div>

      <Separator />

      {/* Online Backup */}
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div className="max-w-xl space-y-1">
          <div className="text-sm font-medium text-foreground">{t("settings.backupCardTitle")}</div>
          <p className="text-xs leading-relaxed text-muted-foreground">
            {t("settings.backupHint")}
          </p>
        </div>
        <Button
          type="button"
          variant="outline"
          size="sm"
          onClick={() => backupMutation.mutate()}
          disabled={backupMutation.isPending}
        >
          {backupMutation.isPending ? (
            <Loader2 className="mr-1.5 size-3.5 animate-spin" />
          ) : (
            <Download className="mr-1.5 size-3.5" />
          )}
          {t("settings.backupDownloadBtn")}
        </Button>
      </div>

      <Separator />

      {/* Vacuum & Space Reclamation */}
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div className="max-w-xl space-y-1">
          <div className="text-sm font-medium text-foreground">
            {t("settings.database.vacuumTitle")}
          </div>
          <p className="text-xs leading-relaxed text-muted-foreground">
            {t("settings.database.vacuumDesc")}
          </p>
        </div>
        <Button
          type="button"
          variant="outline"
          size="sm"
          onClick={() => setVacuumConfirmOpen(true)}
          disabled={vacuumMutation.isPending}
        >
          {vacuumMutation.isPending ? (
            <Loader2 className="mr-1.5 size-3.5 animate-spin" />
          ) : (
            <Sparkles className="mr-1.5 size-3.5" />
          )}
          {t("settings.database.vacuumBtn")}
        </Button>
      </div>

      <Separator />

      {/* Independent Manual Cleanup Rows */}
      <div className="space-y-4">
        <div className="space-y-1">
          <div className="text-sm font-medium text-foreground">
            {t("settings.database.cleanupTitle")}
          </div>
          <p className="text-xs leading-relaxed text-muted-foreground">
            {t("settings.database.cleanupDesc")}
          </p>
        </div>

        <div className="divide-y divide-border rounded-lg border border-border bg-card">
          {/* Row 1: Deleted Node Traffic & Name Mapping */}
          <div className="flex flex-wrap items-center justify-between gap-3 p-3.5">
            <div className="min-w-0 flex-1 space-y-0.5">
              <div className="flex items-center gap-2">
                <span className="text-sm font-medium text-foreground">
                  {t("settings.database.clearDeletedNodeTrafficLabel")}
                </span>
                <Badge
                  variant="secondary"
                  className="font-mono text-[11px] font-normal tabular-nums"
                >
                  {deletedNodesCount}
                </Badge>
              </div>
              <p className="text-xs text-muted-foreground">
                {t("settings.database.clearDeletedNodeTrafficDesc")}
              </p>
            </div>
            <Button
              type="button"
              variant="outline"
              size="sm"
              className="shrink-0 text-destructive hover:bg-destructive/10 hover:text-destructive"
              disabled={deletedNodesCount === 0 || cleanupMutation.isPending}
              onClick={() => setPendingCleanup({ kind: "deleted_nodes" })}
            >
              <Trash2 className="mr-1.5 size-3.5" />
              {t("settings.database.clearActionBtn")}
            </Button>
          </div>

          {/* Row 2: Notification Logs */}
          <div className="flex flex-wrap items-center justify-between gap-3 p-3.5">
            <div className="min-w-0 flex-1 space-y-0.5">
              <div className="flex items-center gap-2">
                <span className="text-sm font-medium text-foreground">
                  {t("settings.database.clearLogsRowLabel")}
                </span>
                <Badge
                  variant="secondary"
                  className="font-mono text-[11px] font-normal tabular-nums"
                >
                  {logsCount}
                </Badge>
              </div>
              <p className="text-xs text-muted-foreground">
                {t("settings.database.clearLogsRowDesc")}
              </p>
            </div>
            <Button
              type="button"
              variant="outline"
              size="sm"
              className="shrink-0 text-destructive hover:bg-destructive/10 hover:text-destructive"
              disabled={logsCount === 0 || cleanupMutation.isPending}
              onClick={() => setPendingCleanup({ kind: "logs" })}
            >
              <Trash2 className="mr-1.5 size-3.5" />
              {t("settings.database.clearActionBtn")}
            </Button>
          </div>

          {/* Row 3: Hourly Traffic History */}
          <div className="flex flex-wrap items-center justify-between gap-3 p-3.5">
            <div className="min-w-0 flex-1 space-y-0.5">
              <div className="flex items-center gap-2">
                <span className="text-sm font-medium text-foreground">
                  {t("settings.database.pruneTrafficLabel")}
                </span>
                <Badge
                  variant="secondary"
                  className="font-mono text-[11px] font-normal tabular-nums"
                >
                  {trafficRows.toLocaleString()}
                </Badge>
              </div>
              <p className="text-xs text-muted-foreground">
                {t("settings.database.pruneTrafficDesc")}
              </p>
            </div>
            <div className="flex flex-wrap items-center gap-2">
              <Select value={trafficMode} onValueChange={(v) => v && setTrafficMode(v)}>
                <SelectTrigger className="h-8 w-40 text-xs">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="30">
                    {t("settings.database.pruneDays", { days: 30 })}
                  </SelectItem>
                  <SelectItem value="90">
                    {t("settings.database.pruneDays", { days: 90 })}
                  </SelectItem>
                  <SelectItem value="180">
                    {t("settings.database.pruneDays", { days: 180 })}
                  </SelectItem>
                  <SelectItem value="365">
                    {t("settings.database.pruneDays", { days: 365 })}
                  </SelectItem>
                  <SelectItem value="custom">{t("settings.database.pruneCustomRange")}</SelectItem>
                  <SelectItem value="all">{t("settings.database.pruneAll")}</SelectItem>
                </SelectContent>
              </Select>
              {trafficMode === "custom" && (
                <DateRangePicker
                  value={trafficRange}
                  active={Boolean(trafficRange)}
                  placeholder={t("settings.database.selectDateRange")}
                  onChange={setTrafficRange}
                  onClear={() => setTrafficRange(null)}
                  disabled={cleanupMutation.isPending}
                />
              )}
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="text-destructive hover:bg-destructive/10 hover:text-destructive"
                disabled={
                  trafficRows === 0 ||
                  cleanupMutation.isPending ||
                  (trafficMode === "custom" && !trafficRange)
                }
                onClick={() => {
                  if (trafficMode === "all") {
                    setPendingCleanup({ kind: "traffic", mode: "all" })
                  } else if (trafficMode === "custom" && trafficRange) {
                    setPendingCleanup({ kind: "traffic", mode: "range", range: trafficRange })
                  } else {
                    setPendingCleanup({
                      kind: "traffic",
                      mode: "days",
                      days: Number(trafficMode) || 90,
                    })
                  }
                }}
              >
                <Trash2 className="mr-1.5 size-3.5" />
                {trafficMode === "all"
                  ? t("settings.database.clearActionBtn")
                  : t("settings.database.pruneActionBtn")}
              </Button>
            </div>
          </div>

          {/* Row 4: Domain Traffic History */}
          <div className="flex flex-wrap items-center justify-between gap-3 p-3.5">
            <div className="min-w-0 flex-1 space-y-0.5">
              <div className="flex items-center gap-2">
                <span className="text-sm font-medium text-foreground">
                  {t("settings.database.pruneDomainTrafficLabel")}
                </span>
                <Badge
                  variant="secondary"
                  className="font-mono text-[11px] font-normal tabular-nums"
                >
                  {domainRows.toLocaleString()}
                </Badge>
              </div>
              <p className="text-xs text-muted-foreground">
                {t("settings.database.pruneDomainTrafficDesc")}
              </p>
            </div>
            <div className="flex flex-wrap items-center gap-2">
              <Select value={domainTrafficMode} onValueChange={(v) => v && setDomainTrafficMode(v)}>
                <SelectTrigger className="h-8 w-40 text-xs">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="7">{t("settings.database.pruneDays", { days: 7 })}</SelectItem>
                  <SelectItem value="30">
                    {t("settings.database.pruneDays", { days: 30 })}
                  </SelectItem>
                  <SelectItem value="90">
                    {t("settings.database.pruneDays", { days: 90 })}
                  </SelectItem>
                  <SelectItem value="custom">{t("settings.database.pruneCustomRange")}</SelectItem>
                  <SelectItem value="all">{t("settings.database.pruneAll")}</SelectItem>
                </SelectContent>
              </Select>
              {domainTrafficMode === "custom" && (
                <DateRangePicker
                  value={domainTrafficRange}
                  active={Boolean(domainTrafficRange)}
                  placeholder={t("settings.database.selectDateRange")}
                  onChange={setDomainTrafficRange}
                  onClear={() => setDomainTrafficRange(null)}
                  disabled={cleanupMutation.isPending}
                />
              )}
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="text-destructive hover:bg-destructive/10 hover:text-destructive"
                disabled={
                  domainRows === 0 ||
                  cleanupMutation.isPending ||
                  (domainTrafficMode === "custom" && !domainTrafficRange)
                }
                onClick={() => {
                  if (domainTrafficMode === "all") {
                    setPendingCleanup({ kind: "domain_traffic", mode: "all" })
                  } else if (domainTrafficMode === "custom" && domainTrafficRange) {
                    setPendingCleanup({
                      kind: "domain_traffic",
                      mode: "range",
                      range: domainTrafficRange,
                    })
                  } else {
                    setPendingCleanup({
                      kind: "domain_traffic",
                      mode: "days",
                      days: Number(domainTrafficMode) || 30,
                    })
                  }
                }}
              >
                <Trash2 className="mr-1.5 size-3.5" />
                {domainTrafficMode === "all"
                  ? t("settings.database.clearActionBtn")
                  : t("settings.database.pruneActionBtn")}
              </Button>
            </div>
          </div>

          {/* Row 5: Expired Offline Nodes */}
          <div className="flex flex-wrap items-center justify-between gap-3 p-3.5">
            <div className="min-w-0 flex-1 space-y-0.5">
              <div className="text-sm font-medium text-foreground">
                {t("settings.database.pruneExpiredNodesLabel")}
              </div>
              <p className="text-xs text-muted-foreground">
                {t("settings.database.pruneExpiredNodesDesc")}
              </p>
            </div>
            <div className="flex flex-wrap items-center gap-2">
              <Select
                value={expiredOfflineMode}
                onValueChange={(v) => v && setExpiredOfflineMode(v)}
              >
                <SelectTrigger className="h-8 w-44 text-xs">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="7">
                    {t("settings.database.pruneExpiredNodesDays", { days: 7 })}
                  </SelectItem>
                  <SelectItem value="14">
                    {t("settings.database.pruneExpiredNodesDays", { days: 14 })}
                  </SelectItem>
                  <SelectItem value="30">
                    {t("settings.database.pruneExpiredNodesDays", { days: 30 })}
                  </SelectItem>
                  <SelectItem value="90">
                    {t("settings.database.pruneExpiredNodesDays", { days: 90 })}
                  </SelectItem>
                  <SelectItem value="custom">
                    {t("settings.database.pruneExpiredNodesCustomRange")}
                  </SelectItem>
                  <SelectItem value="all">{t("settings.database.pruneExpiredNodesAll")}</SelectItem>
                </SelectContent>
              </Select>
              {expiredOfflineMode === "custom" && (
                <DateRangePicker
                  value={expiredOfflineRange}
                  active={Boolean(expiredOfflineRange)}
                  placeholder={t("settings.database.selectDateRange")}
                  onChange={setExpiredOfflineRange}
                  onClear={() => setExpiredOfflineRange(null)}
                  disabled={cleanupMutation.isPending}
                />
              )}
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="text-destructive hover:bg-destructive/10 hover:text-destructive"
                disabled={
                  cleanupMutation.isPending ||
                  (expiredOfflineMode === "custom" && !expiredOfflineRange)
                }
                onClick={() => {
                  if (expiredOfflineMode === "all") {
                    setPendingCleanup({ kind: "expired_nodes", mode: "all" })
                  } else if (expiredOfflineMode === "custom" && expiredOfflineRange) {
                    setPendingCleanup({
                      kind: "expired_nodes",
                      mode: "range",
                      range: expiredOfflineRange,
                    })
                  } else {
                    setPendingCleanup({
                      kind: "expired_nodes",
                      mode: "days",
                      days: Number(expiredOfflineMode) || 30,
                    })
                  }
                }}
              >
                <Trash2 className="mr-1.5 size-3.5" />
                {expiredOfflineMode === "all"
                  ? t("settings.database.clearActionBtn")
                  : t("settings.database.pruneActionBtn")}
              </Button>
            </div>
          </div>
        </div>
      </div>

      {/* Vacuum Confirm Dialog */}
      <AlertDialog open={vacuumConfirmOpen} onOpenChange={setVacuumConfirmOpen}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{t("settings.database.vacuumConfirmTitle")}</AlertDialogTitle>
            <AlertDialogDescription>
              {t("settings.database.vacuumConfirmDesc")}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel disabled={vacuumMutation.isPending}>
              {t("common.cancel")}
            </AlertDialogCancel>
            <AlertDialogAction
              disabled={vacuumMutation.isPending}
              onClick={() => vacuumMutation.mutate()}
            >
              {vacuumMutation.isPending && <Loader2 className="mr-1.5 size-4 animate-spin" />}
              {t("settings.database.vacuumBtn")}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>

      {/* Targeted Cleanup Confirm Dialog */}
      <AlertDialog
        open={Boolean(pendingCleanup)}
        onOpenChange={(open) => !open && setPendingCleanup(null)}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{cleanupDialogMeta?.title}</AlertDialogTitle>
            <AlertDialogDescription>{cleanupDialogMeta?.desc}</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel disabled={cleanupMutation.isPending}>
              {t("common.cancel")}
            </AlertDialogCancel>
            <AlertDialogAction
              variant="destructive"
              disabled={cleanupMutation.isPending}
              onClick={() => pendingCleanup && cleanupMutation.mutate(pendingCleanup)}
            >
              {cleanupMutation.isPending && <Loader2 className="mr-1.5 size-4 animate-spin" />}
              {t("settings.database.cleanupBtn")}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  )
}
