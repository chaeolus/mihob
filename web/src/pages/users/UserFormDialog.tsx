import { zodResolver } from "@hookform/resolvers/zod"
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { format } from "date-fns"
import { Loader2, RefreshCw } from "lucide-react"
import { useEffect, useMemo, useState } from "react"
import { useForm } from "react-hook-form"
import { useTranslation } from "react-i18next"
import { toast } from "sonner"
import { z } from "zod"
import { DatePickerWithPresets } from "@/components/common/DatePickerWithPresets"
import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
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
import { Switch } from "@/components/ui/switch"
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip"
import { DEFAULT_ACCESS_POLICY, normalizeAccessPolicy, validateRegex } from "@/lib/accessPolicy"
import { api, queryKeys } from "@/lib/api"
import { bytesToGB, gbToBytes } from "@/lib/format"
import type { AccessPolicy, User } from "@/lib/types"
import { AccessPolicyEditor } from "./AccessPolicyEditor"

type ResetCycleOption = "none" | "monthly" | "quarterly" | "semiannual" | "yearly"

type UserFormValues = {
  username: string
  email?: string
  traffic_limit_gb: number
  traffic_reset_cycle: ResetCycleOption
  traffic_reset_day: number
  expire_date?: string
  template_id?: string
  enabled: boolean
  remark?: string
}

function generateUsername(): string {
  const bytes = new Uint8Array(4)
  if (typeof crypto !== "undefined" && typeof crypto.getRandomValues === "function") {
    crypto.getRandomValues(bytes)
  } else {
    for (let i = 0; i < bytes.length; i++) {
      bytes[i] = Math.floor(Math.random() * 256)
    }
  }
  const hex = Array.from(bytes, (b) => b.toString(16).padStart(2, "0")).join("")
  return `u_${hex}`
}

function normalizeResetCycle(v?: string | null): ResetCycleOption {
  if (v === "monthly" || v === "quarterly" || v === "semiannual" || v === "yearly") {
    return v
  }
  return "none"
}

function toLocalDateInput(iso: string | null): string {
  if (!iso) return ""
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return ""
  return format(d, "yyyy-MM-dd")
}

export function UserFormDialog({
  open,
  onOpenChange,
  user,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  user: User | null
}) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const isEdit = Boolean(user)
  const [activeTab, setActiveTab] = useState<"basic" | "access">("basic")
  const [accessPolicy, setAccessPolicy] = useState<AccessPolicy>(DEFAULT_ACCESS_POLICY)

  const userSchema = useMemo(
    () =>
      z.object({
        username: z
          .string()
          .trim()
          .min(1, t("users.form.validation.usernameRequired"))
          .regex(/^[a-zA-Z0-9._-]+$/, t("users.form.validation.usernamePattern")),
        email: z.string().trim().optional(),
        traffic_limit_gb: z.coerce.number().min(0, t("users.form.validation.trafficMin")),
        traffic_reset_cycle: z.enum(["none", "monthly", "quarterly", "semiannual", "yearly"]),
        traffic_reset_day: z.coerce
          .number()
          .int()
          .min(1, t("users.form.validation.resetDayRange"))
          .max(31, t("users.form.validation.resetDayRange")),
        expire_date: z.string().optional(),
        template_id: z.string().optional(),
        enabled: z.boolean(),
        remark: z.string().trim().optional(),
      }),
    [t]
  )

  const nodesQuery = useQuery({
    queryKey: queryKeys.nodes,
    queryFn: api.listNodes,
    enabled: open,
  })

  const inboundsQuery = useQuery({
    queryKey: queryKeys.allInbounds,
    queryFn: api.listAllInbounds,
    enabled: open,
  })

  const templatesQuery = useQuery({
    queryKey: queryKeys.templates,
    queryFn: api.listTemplates,
    enabled: open,
  })

  const form = useForm<UserFormValues>({
    resolver: zodResolver(userSchema),
    defaultValues: {
      username: "",
      email: "",
      traffic_limit_gb: 100,
      traffic_reset_cycle: "none",
      traffic_reset_day: 1,
      expire_date: "",
      template_id: "default",
      enabled: true,
      remark: "",
    },
  })

  const resetCycle = form.watch("traffic_reset_cycle")

  useEffect(() => {
    if (!open) return
    setActiveTab("basic")
    if (user) {
      form.reset({
        username: user.username,
        email: user.email || "",
        traffic_limit_gb: bytesToGB(user.traffic_limit),
        traffic_reset_cycle: normalizeResetCycle(user.traffic_reset_cycle),
        traffic_reset_day:
          user.traffic_reset_day >= 1 && user.traffic_reset_day <= 31 ? user.traffic_reset_day : 1,
        expire_date: toLocalDateInput(user.expire_at),
        template_id: user.template_id ? String(user.template_id) : "default",
        enabled: user.enabled,
        remark: user.remark || "",
      })
      setAccessPolicy(normalizeAccessPolicy(user.access_policy))
    } else {
      form.reset({
        username: generateUsername(),
        email: "",
        traffic_limit_gb: 100,
        traffic_reset_cycle: "none",
        traffic_reset_day: 1,
        expire_date: "",
        template_id: "default",
        enabled: true,
        remark: "",
      })
      setAccessPolicy(normalizeAccessPolicy(DEFAULT_ACCESS_POLICY))
    }
  }, [open, user, form])

  const mutation = useMutation({
    mutationFn: (v: UserFormValues) => {
      let expire_at: string | null = null
      if (v.expire_date) {
        expire_at = new Date(`${v.expire_date}T23:59:59`).toISOString()
      }
      const payload = {
        username: v.username,
        email: v.email || "",
        traffic_limit: gbToBytes(v.traffic_limit_gb),
        traffic_reset_cycle: v.traffic_reset_cycle === "none" ? "" : v.traffic_reset_cycle,
        traffic_reset_day: v.traffic_reset_day,
        expire_at,
        template_id: v.template_id && v.template_id !== "default" ? Number(v.template_id) : null,
        access_policy: accessPolicy,
        enabled: v.enabled,
        remark: v.remark || "",
      }
      return isEdit && user ? api.updateUser(user.id, payload) : api.createUser(payload)
    },
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: queryKeys.users })
      qc.invalidateQueries({ queryKey: queryKeys.dashboardSummary })
      toast.success(isEdit ? t("users.toastUpdated") : t("users.toastCreated"))
      onOpenChange(false)
    },
    onError: (err: Error) => toast.error(err.message),
  })

  const handleSubmit = (values: UserFormValues) => {
    const nodeReErr =
      accessPolicy.node_mode === "rule" ? validateRegex(accessPolicy.node_name_regex ?? "") : null
    const inbReErr =
      accessPolicy.inbound_mode === "rule"
        ? validateRegex(accessPolicy.inbound_name_regex ?? "")
        : null
    if (nodeReErr || inbReErr) {
      setActiveTab("access")
      toast.error(t("users.form.invalidRegex", { error: nodeReErr || inbReErr || "" }))
      return
    }
    mutation.mutate(values)
  }

  const handleInvalid = (errors: Record<string, unknown>) => {
    if (
      errors.username ||
      errors.email ||
      errors.traffic_limit_gb ||
      errors.traffic_reset_cycle ||
      errors.traffic_reset_day ||
      errors.expire_date ||
      errors.template_id ||
      errors.remark
    ) {
      setActiveTab("basic")
    }
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="flex h-[min(660px,88vh)] flex-col gap-0 overflow-hidden p-0 sm:max-w-xl">
        <DialogHeader className="shrink-0 border-b border-border px-6 pt-5 pr-14 pb-4">
          <DialogTitle>
            {isEdit ? t("users.form.editTitle") : t("users.form.createTitle")}
          </DialogTitle>
          <DialogDescription>{t("users.form.desc")}</DialogDescription>
        </DialogHeader>

        <Form {...form}>
          <form
            id="user-form"
            noValidate
            onSubmit={form.handleSubmit(handleSubmit, handleInvalid)}
            className="flex min-h-0 flex-1 flex-col"
          >
            <Tabs
              value={activeTab}
              onValueChange={(v) => setActiveTab(v as "basic" | "access")}
              className="flex min-h-0 flex-1 flex-col gap-0"
            >
              <div className="shrink-0 border-b border-border px-6 py-2.5">
                <TabsList className="grid w-full grid-cols-2">
                  <TabsTrigger value="basic">{t("users.form.tabBasic")}</TabsTrigger>
                  <TabsTrigger value="access">{t("users.form.tabAccess")}</TabsTrigger>
                </TabsList>
              </div>

              <div className="min-h-0 flex-1 overflow-y-auto px-6 py-4">
                <TabsContent value="basic" keepMounted className="mt-0 space-y-4">
                  <div className="grid items-start gap-4 sm:grid-cols-2">
                    <FormField
                      control={form.control}
                      name="remark"
                      render={({ field }) => (
                        <FormItem>
                          <FormLabel>{t("users.form.remark")}</FormLabel>
                          <FormControl>
                            <Input placeholder={t("users.form.remarkPlaceholder")} {...field} />
                          </FormControl>
                          <FormDescription>{t("users.form.remarkDesc")}</FormDescription>
                          <FormMessage />
                        </FormItem>
                      )}
                    />
                    <FormField
                      control={form.control}
                      name="username"
                      render={({ field }) => (
                        <FormItem>
                          <FormLabel>{t("users.form.username")}</FormLabel>
                          <div className="flex items-center gap-1.5">
                            <FormControl>
                              <Input
                                placeholder={t("users.form.usernamePlaceholder")}
                                className="font-mono text-xs"
                                {...field}
                              />
                            </FormControl>
                            <Tooltip>
                              <TooltipTrigger
                                render={
                                  <Button
                                    type="button"
                                    variant="outline"
                                    size="icon"
                                    className="size-9 shrink-0"
                                    aria-label={t("users.form.generateUsernameAria")}
                                    onClick={() =>
                                      form.setValue("username", generateUsername(), {
                                        shouldValidate: true,
                                        shouldDirty: true,
                                      })
                                    }
                                  >
                                    <RefreshCw className="size-3.5" />
                                  </Button>
                                }
                              />
                              <TooltipContent>
                                {t("users.form.generateUsernameTooltip")}
                              </TooltipContent>
                            </Tooltip>
                          </div>
                          <FormDescription>{t("users.form.usernameDesc")}</FormDescription>
                          <FormMessage />
                        </FormItem>
                      )}
                    />
                  </div>

                  <div className="grid items-start gap-4 sm:grid-cols-2">
                    <FormField
                      control={form.control}
                      name="email"
                      render={({ field }) => (
                        <FormItem>
                          <FormLabel>{t("users.form.email")}</FormLabel>
                          <FormControl>
                            <Input placeholder="alice@example.com" {...field} />
                          </FormControl>
                          <FormMessage />
                        </FormItem>
                      )}
                    />
                    <FormField
                      control={form.control}
                      name="template_id"
                      render={({ field }) => (
                        <FormItem>
                          <FormLabel>{t("users.form.template")}</FormLabel>
                          <Select
                            value={field.value}
                            onValueChange={(v) => field.onChange(v ?? "default")}
                          >
                            <FormControl>
                              <SelectTrigger className="w-full">
                                <SelectValue />
                              </SelectTrigger>
                            </FormControl>
                            <SelectContent>
                              <SelectItem value="default">
                                {t("users.form.templateDefault")}
                              </SelectItem>
                              {(templatesQuery.data ?? [])
                                .filter((tmpl) => tmpl.kind !== "server")
                                .map((tmpl) => (
                                  <SelectItem key={tmpl.id} value={String(tmpl.id)}>
                                    {tmpl.name}
                                  </SelectItem>
                                ))}
                            </SelectContent>
                          </Select>
                        </FormItem>
                      )}
                    />
                  </div>

                  <div className="grid items-start gap-4 sm:grid-cols-2">
                    <FormField
                      control={form.control}
                      name="traffic_limit_gb"
                      render={({ field }) => (
                        <FormItem>
                          <FormLabel>{t("users.form.trafficLimit")}</FormLabel>
                          <FormControl>
                            <NumberInput min={0} step="any" smallStep={0.5} unit="GB" {...field} />
                          </FormControl>
                          <FormDescription>{t("users.form.trafficLimitDesc")}</FormDescription>
                          <FormMessage />
                        </FormItem>
                      )}
                    />
                    <FormField
                      control={form.control}
                      name="expire_date"
                      render={({ field }) => (
                        <FormItem>
                          <FormLabel>{t("users.form.expireDate")}</FormLabel>
                          <FormControl>
                            <DatePickerWithPresets
                              value={field.value}
                              onChange={field.onChange}
                              placeholder={t("users.form.permanentPlaceholder")}
                            />
                          </FormControl>
                          <FormMessage />
                        </FormItem>
                      )}
                    />
                  </div>

                  <div className="grid items-start gap-4 sm:grid-cols-2">
                    <FormField
                      control={form.control}
                      name="traffic_reset_cycle"
                      render={({ field }) => (
                        <FormItem>
                          <FormLabel>{t("users.form.trafficResetCycle")}</FormLabel>
                          <Select
                            value={field.value}
                            onValueChange={(v) => field.onChange((v as ResetCycleOption) ?? "none")}
                          >
                            <FormControl>
                              <SelectTrigger className="w-full">
                                <SelectValue />
                              </SelectTrigger>
                            </FormControl>
                            <SelectContent>
                              <SelectItem value="none">{t("users.form.resetCycleNone")}</SelectItem>
                              <SelectItem value="monthly">
                                {t("users.form.resetCycleMonthly")}
                              </SelectItem>
                              <SelectItem value="quarterly">
                                {t("users.form.resetCycleQuarterly")}
                              </SelectItem>
                              <SelectItem value="semiannual">
                                {t("users.form.resetCycleSemiannual")}
                              </SelectItem>
                              <SelectItem value="yearly">
                                {t("users.form.resetCycleYearly")}
                              </SelectItem>
                            </SelectContent>
                          </Select>
                          <FormDescription>{t("users.form.trafficResetCycleDesc")}</FormDescription>
                          <FormMessage />
                        </FormItem>
                      )}
                    />
                    <FormField
                      control={form.control}
                      name="traffic_reset_day"
                      render={({ field }) => (
                        <FormItem>
                          <FormLabel>{t("users.form.trafficResetDay")}</FormLabel>
                          <FormControl>
                            <NumberInput
                              min={1}
                              max={31}
                              step={1}
                              disabled={resetCycle === "none"}
                              unit={t("users.form.trafficResetDayUnit")}
                              {...field}
                            />
                          </FormControl>
                          <FormDescription>{t("users.form.trafficResetDayDesc")}</FormDescription>
                          <FormMessage />
                        </FormItem>
                      )}
                    />
                  </div>

                  <FormField
                    control={form.control}
                    name="enabled"
                    render={({ field }) => (
                      <FormItem className="flex items-center justify-between rounded-md border border-border p-3">
                        <div className="space-y-0.5">
                          <FormLabel>{t("users.form.enabled")}</FormLabel>
                          <FormDescription>{t("users.form.enabledDesc")}</FormDescription>
                        </div>
                        <FormControl>
                          <Switch checked={field.value} onCheckedChange={field.onChange} />
                        </FormControl>
                      </FormItem>
                    )}
                  />
                </TabsContent>

                <TabsContent value="access" keepMounted className="mt-0">
                  <AccessPolicyEditor
                    value={accessPolicy}
                    onChange={setAccessPolicy}
                    nodes={nodesQuery.data ?? []}
                    allInbounds={inboundsQuery.data ?? []}
                  />
                </TabsContent>
              </div>
            </Tabs>
          </form>
        </Form>

        <DialogFooter>
          <Button
            variant="outline"
            onClick={() => onOpenChange(false)}
            disabled={mutation.isPending}
          >
            {t("common.cancel")}
          </Button>
          <Button type="submit" form="user-form" disabled={mutation.isPending}>
            {mutation.isPending && <Loader2 className="mr-1.5 size-4 animate-spin" />}
            {isEdit ? t("users.form.saveAndSync") : t("users.createUser")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
