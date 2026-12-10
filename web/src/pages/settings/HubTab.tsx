import { useEffect, useMemo } from "react"
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { useForm } from "react-hook-form"
import { useTranslation } from "react-i18next"
import { zodResolver } from "@hookform/resolvers/zod"
import { Loader2, RotateCcw } from "lucide-react"
import { toast } from "sonner"
import { z } from "zod"
import { CopyButton, ErrorState } from "@/components/common/CommonUI"
import { FormSwitchCard } from "@/components/common/FormControls"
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
import { Input } from "@/components/ui/input"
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
import { useTheme } from "@/lib/theme"

const RESERVED_SUB_SEGMENTS = new Set([
  "api",
  "ws",
  "assets",
  "install",
  "healthz",
  "login",
  "traffic",
  "nodes",
  "relays",
  "certificates",
  "users",
  "templates",
  "notifications",
  "settings",
  ".well-known",
])

export function isValidSubPath(raw: string): boolean {
  const cleaned = raw.trim().replace(/^\/+|\/+$/g, "")
  if (!cleaned) return true
  if (!/^[a-zA-Z0-9._/-]+$/.test(cleaned)) return false
  const parts = cleaned.split("/")
  if (parts.some((p) => !p || p === "." || p === "..")) return false
  if (RESERVED_SUB_SEGMENTS.has(parts[0].toLowerCase())) return false
  return true
}

const COMMON_TIMEZONES = [
  "Asia/Shanghai",
  "Asia/Hong_Kong",
  "Asia/Taipei",
  "Asia/Tokyo",
  "Asia/Seoul",
  "Asia/Singapore",
  "Europe/London",
  "Europe/Berlin",
  "America/New_York",
  "America/Los_Angeles",
  "UTC",
] as const

type HubFormValues = {
  hub_public_url?: string
  site_title?: string
  site_description?: string
  timezone: string
  custom_timezone?: string
  sub_path: string
  node_expire_delete_days: number
  domain_stats_enabled: boolean
  domain_stats_retention_days: number
}

export function HubTab() {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const { updateSiteMeta } = useTheme()

  const query = useQuery({
    queryKey: queryKeys.settings,
    queryFn: api.getSettings,
  })

  const schema = useMemo(
    () =>
      z.object({
        hub_public_url: z.string().trim().optional(),
        site_title: z.string().trim().max(80).optional(),
        site_description: z.string().trim().max(200).optional(),
        timezone: z.string().trim(),
        custom_timezone: z.string().trim().optional(),
        sub_path: z.string().trim().refine(isValidSubPath, t("settings.validation.subPathInvalid")),
        node_expire_delete_days: z.coerce.number().int().min(0).max(3650),
        domain_stats_enabled: z.boolean(),
        domain_stats_retention_days: z.coerce.number().int().min(1).max(365),
      }),
    [t]
  )

  const form = useForm<HubFormValues>({
    resolver: zodResolver(schema),
    defaultValues: {
      hub_public_url: "",
      site_title: "",
      site_description: "",
      timezone: "auto",
      custom_timezone: "",
      sub_path: "sub",
      node_expire_delete_days: 0,
      domain_stats_enabled: false,
      domain_stats_retention_days: 30,
    },
  })

  useEffect(() => {
    if (query.data) {
      const tz = (query.data.timezone || "").trim()
      const isCommon =
        tz === "" || COMMON_TIMEZONES.includes(tz as (typeof COMMON_TIMEZONES)[number])
      form.reset({
        hub_public_url: query.data.hub_public_url || "",
        site_title: query.data.site_title || "",
        site_description: query.data.site_description || "",
        timezone: tz === "" ? "auto" : isCommon ? tz : "custom",
        custom_timezone: isCommon ? "" : tz,
        sub_path: query.data.sub_path || "sub",
        node_expire_delete_days: query.data.node_expire_delete_days ?? 0,
        domain_stats_enabled: Boolean(query.data.domain_stats_enabled),
        domain_stats_retention_days: query.data.domain_stats_retention_days ?? 30,
      })
    }
  }, [query.data, form])

  const saveMutation = useMutation({
    mutationFn: (v: HubFormValues) => {
      const resolvedTZ =
        v.timezone === "auto"
          ? ""
          : v.timezone === "custom"
            ? (v.custom_timezone || "").trim()
            : v.timezone
      return api.updateSettings({
        hub_public_url: v.hub_public_url || "",
        site_title: (v.site_title || "").trim(),
        site_description: (v.site_description || "").trim(),
        timezone: resolvedTZ,
        sub_path: v.sub_path.trim().replace(/^\/+|\/+$/g, "") || "sub",
        node_expire_delete_days: Math.max(0, Number(v.node_expire_delete_days || 0)),
        domain_stats_enabled: Boolean(v.domain_stats_enabled),
        domain_stats_retention_days: Math.max(1, Number(v.domain_stats_retention_days || 30)),
      })
    },
    onSuccess: (updated) => {
      qc.setQueryData(queryKeys.settings, updated)
      qc.invalidateQueries({ queryKey: queryKeys.settings })
      qc.invalidateQueries({ queryKey: queryKeys.dashboard })
      qc.invalidateQueries({ queryKey: ["dashboard", "traffic-domains"] })
      updateSiteMeta(updated.site_title || "", updated.site_description || "")
      qc.invalidateQueries({ queryKey: queryKeys.publicTheme })
      toast.success(t("settings.toastSaved"))
    },
    onError: (err: Error) => toast.error(err.message),
  })

  const watchedPublicUrl = form.watch("hub_public_url")
  const watchedSubPath = form.watch("sub_path")
  const previewBase = (watchedPublicUrl?.trim() || window.location.origin).replace(/\/+$/, "")
  const previewSubPath = watchedSubPath?.trim().replace(/^\/+|\/+$/g, "") || "sub"
  const subUrlPreview = `${previewBase}/${previewSubPath}/{token}`

  return (
    <div className="space-y-5">
      <div className="space-y-1">
        <h2 className="text-base font-semibold text-foreground">{t("settings.tabs.hub")}</h2>
        <p className="text-sm text-muted-foreground">{t("settings.hub.desc")}</p>
      </div>

      <Separator />

      {query.isError ? (
        <ErrorState message={query.error.message} onRetry={() => query.refetch()} />
      ) : query.isLoading ? (
        <div className="space-y-4">
          <Skeleton className="h-10 w-full" />
          <Skeleton className="h-10 w-full" />
        </div>
      ) : (
        <Form {...form}>
          <form onSubmit={form.handleSubmit((v) => saveMutation.mutate(v))} className="space-y-5">
            <FormField
              control={form.control}
              name="hub_public_url"
              render={({ field }) => (
                <FormItem>
                  <div className="flex items-center justify-between gap-2">
                    <FormLabel>{t("settings.hubPublicUrl")}</FormLabel>
                    <Button
                      type="button"
                      variant="ghost"
                      size="sm"
                      className="h-7 px-2 text-xs text-muted-foreground hover:text-foreground"
                      onClick={() =>
                        form.setValue("hub_public_url", window.location.origin, {
                          shouldDirty: true,
                          shouldValidate: true,
                        })
                      }
                    >
                      {t("settings.useCurrentOrigin")}
                    </Button>
                  </div>
                  <FormControl>
                    <Input
                      placeholder="https://hub.example.com"
                      className="font-mono text-xs sm:text-sm"
                      {...field}
                    />
                  </FormControl>
                  <FormDescription>{t("settings.hubPublicUrlDesc")}</FormDescription>
                  <FormMessage />
                </FormItem>
              )}
            />

            <div className="grid gap-4 sm:grid-cols-2">
              <FormField
                control={form.control}
                name="site_title"
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t("settings.siteTitle")}</FormLabel>
                    <FormControl>
                      <Input
                        placeholder={t("settings.siteTitlePlaceholder")}
                        maxLength={80}
                        {...field}
                      />
                    </FormControl>
                    <FormMessage />
                  </FormItem>
                )}
              />
              <FormField
                control={form.control}
                name="site_description"
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t("settings.siteDescription")}</FormLabel>
                    <FormControl>
                      <Input
                        placeholder={t("settings.siteDescriptionPlaceholder")}
                        maxLength={200}
                        {...field}
                      />
                    </FormControl>
                    <FormMessage />
                  </FormItem>
                )}
              />
            </div>

            <Separator />

            <div className="space-y-3">
              <FormField
                control={form.control}
                name="timezone"
                render={({ field }) => (
                  <FormItem>
                    <div className="flex items-center justify-between gap-2">
                      <FormLabel>{t("settings.timezone")}</FormLabel>
                      <Button
                        type="button"
                        variant="ghost"
                        size="sm"
                        className="h-7 px-2 text-xs text-muted-foreground hover:text-foreground"
                        onClick={() => {
                          const browserTZ =
                            Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC"
                          const isCommon = COMMON_TIMEZONES.includes(
                            browserTZ as (typeof COMMON_TIMEZONES)[number]
                          )
                          if (isCommon) {
                            form.setValue("timezone", browserTZ, {
                              shouldDirty: true,
                              shouldValidate: true,
                            })
                            form.setValue("custom_timezone", "", { shouldDirty: true })
                          } else {
                            form.setValue("timezone", "custom", { shouldDirty: true })
                            form.setValue("custom_timezone", browserTZ, {
                              shouldDirty: true,
                              shouldValidate: true,
                            })
                          }
                        }}
                      >
                        {t("settings.useBrowserTimezone")}
                      </Button>
                    </div>
                    <Select value={field.value} onValueChange={(v) => field.onChange(v || "auto")}>
                      <FormControl>
                        <SelectTrigger className="w-full">
                          <SelectValue />
                        </SelectTrigger>
                      </FormControl>
                      <SelectContent>
                        <SelectItem value="auto">
                          {t("settings.timezoneAuto", {
                            effective: query.data?.effective_timezone || "UTC",
                          })}
                        </SelectItem>
                        {COMMON_TIMEZONES.map((tz) => (
                          <SelectItem key={tz} value={tz}>
                            {tz}
                          </SelectItem>
                        ))}
                        <SelectItem value="custom">{t("settings.timezoneCustomOption")}</SelectItem>
                      </SelectContent>
                    </Select>
                    <FormDescription>{t("settings.timezoneDesc")}</FormDescription>
                    <FormMessage />
                  </FormItem>
                )}
              />

              {form.watch("timezone") === "custom" && (
                <FormField
                  control={form.control}
                  name="custom_timezone"
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t("settings.timezoneCustomLabel")}</FormLabel>
                      <FormControl>
                        <Input
                          placeholder="Asia/Shanghai"
                          className="font-mono text-xs sm:text-sm"
                          {...field}
                        />
                      </FormControl>
                      <FormMessage />
                    </FormItem>
                  )}
                />
              )}
            </div>

            <Separator />

            <FormField
              control={form.control}
              name="sub_path"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t("settings.subPath")}</FormLabel>
                  <FormControl>
                    <Input placeholder="sub" className="font-mono text-xs sm:text-sm" {...field} />
                  </FormControl>
                  <FormDescription>{t("settings.subPathDesc")}</FormDescription>
                  <FormMessage />
                </FormItem>
              )}
            />

            <div className="rounded-lg border border-border bg-muted/30 p-3.5">
              <div className="mb-1.5 flex items-center justify-between gap-2">
                <span className="text-xs font-medium text-muted-foreground">
                  {t("settings.subPreviewLabel")}
                </span>
                <CopyButton value={subUrlPreview} size="icon-sm" />
              </div>
              <p className="break-all font-mono text-xs text-foreground">{subUrlPreview}</p>
            </div>

            <Separator />

            <div className="space-y-4">
              <div className="space-y-1">
                <h3 className="text-sm font-medium text-foreground">
                  {t("settings.lifecycleSectionTitle")}
                </h3>
                <p className="text-xs text-muted-foreground">
                  {t("settings.lifecycleSectionDesc")}
                </p>
              </div>

              <FormField
                control={form.control}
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
                  control={form.control}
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
                  control={form.control}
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
            </div>

            <div className="flex items-center justify-between gap-2 border-t border-border pt-4">
              <div>
                {form.formState.isDirty && (
                  <Badge variant="secondary" className="text-xs font-normal">
                    {t("settings.unsavedChanges")}
                  </Badge>
                )}
              </div>
              <div className="flex items-center gap-2">
                {form.formState.isDirty && (
                  <Button
                    type="button"
                    variant="ghost"
                    size="sm"
                    onClick={() => form.reset()}
                    disabled={saveMutation.isPending}
                  >
                    <RotateCcw className="mr-1.5 size-3.5" />
                    {t("settings.discardChanges")}
                  </Button>
                )}
                <Button type="submit" size="sm" disabled={saveMutation.isPending}>
                  {saveMutation.isPending && <Loader2 className="mr-1.5 size-4 animate-spin" />}
                  {t("settings.saveSettings")}
                </Button>
              </div>
            </div>
          </form>
        </Form>
      )}
    </div>
  )
}
