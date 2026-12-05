import { useEffect, useMemo, useRef } from "react"
import { useMutation, useQueryClient } from "@tanstack/react-query"
import { useForm } from "react-hook-form"
import { useTranslation } from "react-i18next"
import { zodResolver } from "@hookform/resolvers/zod"
import { format } from "date-fns"
import { Layers, Loader2 } from "lucide-react"
import { toast } from "sonner"
import { z } from "zod"
import { DatePickerWithPresets } from "@/components/common/DatePickerWithPresets"
import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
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
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { Switch } from "@/components/ui/switch"
import { api, queryKeys } from "@/lib/api"
import { bytesToGB, gbToBytes } from "@/lib/format"
import type { RelayPool, RelayPoolInput } from "@/lib/types"

function toLocalDateInput(iso: string | null): string {
  if (!iso) return ""
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return ""
  return format(d, "yyyy-MM-dd")
}

type PoolFormValues = {
  name: string
  enabled: boolean
  default_host: string
  traffic_limit_gb: number
  traffic_used_gb?: number
  traffic_billing_mode: "bidirectional" | "outbound"
  traffic_multiplier: number
  reset_day: number
  billing_cycle: string
  expire_date?: string
  remark?: string
}

export function RelayPoolDialog({
  open,
  onOpenChange,
  pool,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  pool: RelayPool | null
}) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const isEdit = Boolean(pool)
  const initKeyRef = useRef<string | null>(null)

  const schema = useMemo(
    () =>
      z.object({
        name: z.string().trim().min(1, t("relays.validation.poolNameRequired")),
        enabled: z.boolean(),
        default_host: z.string().trim(),
        traffic_limit_gb: z.coerce.number().min(0),
        traffic_used_gb: z.coerce.number().min(0).optional(),
        traffic_billing_mode: z.enum(["bidirectional", "outbound"]),
        traffic_multiplier: z.coerce.number().min(0).max(100),
        reset_day: z.coerce.number().int().min(1).max(31),
        billing_cycle: z.string(),
        expire_date: z.string().optional(),
        remark: z.string().trim().optional(),
      }),
    [t]
  )

  const form = useForm<PoolFormValues>({
    resolver: zodResolver(schema),
    defaultValues: {
      name: "",
      enabled: true,
      default_host: "",
      traffic_limit_gb: 0,
      traffic_used_gb: 0,
      traffic_billing_mode: "bidirectional",
      traffic_multiplier: 0,
      reset_day: 1,
      billing_cycle: "none",
      expire_date: "",
      remark: "",
    },
  })

  useEffect(() => {
    if (!open) {
      initKeyRef.current = null
      return
    }
    const key = pool ? `edit-${pool.id}` : "new"
    if (initKeyRef.current === key) return
    initKeyRef.current = key

    if (pool) {
      form.reset({
        name: pool.name || "",
        enabled: pool.enabled,
        default_host: pool.default_host || "",
        traffic_limit_gb: bytesToGB(pool.traffic_limit || 0),
        traffic_used_gb: bytesToGB(pool.traffic_used || 0),
        traffic_billing_mode:
          pool.traffic_billing_mode && pool.traffic_billing_mode !== "bidirectional"
            ? "outbound"
            : "bidirectional",
        traffic_multiplier: pool.traffic_multiplier || 0,
        reset_day: pool.reset_day || 1,
        billing_cycle: pool.billing_cycle || "none",
        expire_date: toLocalDateInput(pool.expire_at),
        remark: pool.remark || "",
      })
      return
    }

    form.reset({
      name: "",
      enabled: true,
      default_host: "",
      traffic_limit_gb: 0,
      traffic_used_gb: 0,
      traffic_billing_mode: "bidirectional",
      traffic_multiplier: 0,
      reset_day: 1,
      billing_cycle: "none",
      expire_date: "",
      remark: "",
    })
  }, [open, pool, form])

  const mutation = useMutation({
    mutationFn: (values: PoolFormValues) => {
      let expire_at: string | null = null
      if (values.expire_date) {
        expire_at = new Date(`${values.expire_date}T23:59:59`).toISOString()
      }
      const payload: RelayPoolInput = {
        name: values.name.trim(),
        enabled: values.enabled,
        default_host: values.default_host.trim(),
        traffic_limit: gbToBytes(values.traffic_limit_gb),
        traffic_billing_mode: values.traffic_billing_mode,
        traffic_multiplier: Number(values.traffic_multiplier || 0),
        reset_day: Number(values.reset_day || 1),
        billing_cycle: values.billing_cycle !== "none" ? values.billing_cycle : "",
        expire_at,
        remark: values.remark?.trim() || "",
      }
      if (isEdit && form.formState.dirtyFields.traffic_used_gb) {
        payload.traffic_used = gbToBytes(values.traffic_used_gb ?? 0)
      }
      return isEdit && pool ? api.updateRelayPool(pool.id, payload) : api.createRelayPool(payload)
    },
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: queryKeys.relayPools })
      qc.invalidateQueries({ queryKey: queryKeys.relayRoutes })
      qc.invalidateQueries({ queryKey: queryKeys.nodes })
      toast.success(isEdit ? t("relays.pools.toastUpdated") : t("relays.pools.toastCreated"))
      onOpenChange(false)
    },
    onError: (err: Error) => toast.error(err.message),
  })

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="flex max-h-[88vh] flex-col gap-0 overflow-hidden p-0 sm:max-w-lg">
        <DialogHeader className="shrink-0 border-b border-border px-6 pt-5 pb-4">
          <DialogTitle className="flex items-center gap-2">
            <Layers className="size-4 text-muted-foreground" />
            {isEdit ? t("relays.poolForm.editTitle") : t("relays.poolForm.createTitle")}
          </DialogTitle>
        </DialogHeader>

        <Form {...form}>
          <form
            id="relay-pool-form"
            onSubmit={form.handleSubmit((v) => mutation.mutate(v))}
            className="flex min-h-0 flex-1 flex-col"
          >
            <div className="min-h-0 flex-1 space-y-4 overflow-y-auto px-6 py-4">
              <div className="grid gap-3 sm:grid-cols-2">
                <FormField
                  control={form.control}
                  name="name"
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t("relays.poolForm.name")}</FormLabel>
                      <FormControl>
                        <Input placeholder={t("relays.poolForm.namePlaceholder")} {...field} />
                      </FormControl>
                      <FormMessage />
                    </FormItem>
                  )}
                />

                <FormField
                  control={form.control}
                  name="default_host"
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t("relays.poolForm.defaultHost")}</FormLabel>
                      <FormControl>
                        <Input
                          placeholder={t("relays.poolForm.defaultHostPlaceholder")}
                          className="font-mono text-xs"
                          {...field}
                        />
                      </FormControl>
                      <FormMessage />
                    </FormItem>
                  )}
                />
              </div>

              <div className="grid gap-3 sm:grid-cols-2">
                <FormField
                  control={form.control}
                  name="traffic_limit_gb"
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t("relays.poolForm.trafficLimit")}</FormLabel>
                      <FormControl>
                        <div className="relative">
                          <Input
                            type="number"
                            min={0}
                            step="any"
                            className="pr-10 tabular-nums"
                            {...field}
                          />
                          <span className="pointer-events-none absolute top-1/2 right-3 -translate-y-1/2 text-xs text-muted-foreground">
                            GB
                          </span>
                        </div>
                      </FormControl>
                      <FormDescription>{t("relays.poolForm.trafficLimitDesc")}</FormDescription>
                      <FormMessage />
                    </FormItem>
                  )}
                />

                {isEdit ? (
                  <FormField
                    control={form.control}
                    name="traffic_used_gb"
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel>{t("relays.poolForm.trafficUsed")}</FormLabel>
                        <FormControl>
                          <div className="relative">
                            <Input
                              type="number"
                              min={0}
                              step="any"
                              className="pr-10 tabular-nums"
                              {...field}
                            />
                            <span className="pointer-events-none absolute top-1/2 right-3 -translate-y-1/2 text-xs text-muted-foreground">
                              GB
                            </span>
                          </div>
                        </FormControl>
                        <FormMessage />
                      </FormItem>
                    )}
                  />
                ) : (
                  <FormField
                    control={form.control}
                    name="traffic_multiplier"
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel>{t("relays.poolForm.multiplier")}</FormLabel>
                        <FormControl>
                          <div className="relative">
                            <Input
                              type="number"
                              min={0}
                              max={100}
                              step={0.1}
                              className="pr-8 tabular-nums"
                              {...field}
                            />
                            <span className="pointer-events-none absolute top-1/2 right-3 -translate-y-1/2 text-xs text-muted-foreground">
                              x
                            </span>
                          </div>
                        </FormControl>
                        <FormDescription>{t("relays.poolForm.multiplierDesc")}</FormDescription>
                        <FormMessage />
                      </FormItem>
                    )}
                  />
                )}
              </div>

              {isEdit && (
                <FormField
                  control={form.control}
                  name="traffic_multiplier"
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t("relays.poolForm.multiplier")}</FormLabel>
                      <FormControl>
                        <div className="relative">
                          <Input
                            type="number"
                            min={0}
                            max={100}
                            step={0.1}
                            className="pr-8 tabular-nums"
                            {...field}
                          />
                          <span className="pointer-events-none absolute top-1/2 right-3 -translate-y-1/2 text-xs text-muted-foreground">
                            x
                          </span>
                        </div>
                      </FormControl>
                      <FormDescription>{t("relays.poolForm.multiplierDesc")}</FormDescription>
                      <FormMessage />
                    </FormItem>
                  )}
                />
              )}

              <div className="grid gap-3 sm:grid-cols-2">
                <FormField
                  control={form.control}
                  name="traffic_billing_mode"
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t("relays.poolForm.billingMode")}</FormLabel>
                      <Select value={field.value} onValueChange={field.onChange}>
                        <FormControl>
                          <SelectTrigger className="w-full">
                            <SelectValue />
                          </SelectTrigger>
                        </FormControl>
                        <SelectContent>
                          <SelectItem value="bidirectional">
                            {t("nodes.form.trafficBillingBidirectional")}
                          </SelectItem>
                          <SelectItem value="outbound">
                            {t("nodes.form.trafficBillingUnidirectional")}
                          </SelectItem>
                        </SelectContent>
                      </Select>
                      <FormMessage />
                    </FormItem>
                  )}
                />

                <FormField
                  control={form.control}
                  name="reset_day"
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t("relays.poolForm.resetDay")}</FormLabel>
                      <FormControl>
                        <Input type="number" min={1} max={31} className="tabular-nums" {...field} />
                      </FormControl>
                      <FormMessage />
                    </FormItem>
                  )}
                />
              </div>

              <div className="grid gap-3 sm:grid-cols-2">
                <FormField
                  control={form.control}
                  name="billing_cycle"
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t("nodes.form.billingCycle")}</FormLabel>
                      <Select value={field.value} onValueChange={field.onChange}>
                        <FormControl>
                          <SelectTrigger className="w-full">
                            <SelectValue />
                          </SelectTrigger>
                        </FormControl>
                        <SelectContent>
                          <SelectItem value="none">{t("nodes.billingCycles.none")}</SelectItem>
                          <SelectItem value="monthly">
                            {t("nodes.billingCycles.monthly")}
                          </SelectItem>
                          <SelectItem value="quarterly">
                            {t("nodes.billingCycles.quarterly")}
                          </SelectItem>
                          <SelectItem value="yearly">{t("nodes.billingCycles.yearly")}</SelectItem>
                        </SelectContent>
                      </Select>
                      <FormMessage />
                    </FormItem>
                  )}
                />

                <FormField
                  control={form.control}
                  name="expire_date"
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t("nodes.form.expireDate")}</FormLabel>
                      <FormControl>
                        <DatePickerWithPresets
                          value={field.value || ""}
                          onChange={field.onChange}
                          placeholder={t("nodes.form.expireDatePlaceholder")}
                        />
                      </FormControl>
                      <FormMessage />
                    </FormItem>
                  )}
                />
              </div>

              <FormField
                control={form.control}
                name="remark"
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t("nodes.form.remark")}</FormLabel>
                    <FormControl>
                      <Input placeholder={t("nodes.form.remarkPlaceholder")} {...field} />
                    </FormControl>
                    <FormMessage />
                  </FormItem>
                )}
              />

              <FormField
                control={form.control}
                name="enabled"
                render={({ field }) => (
                  <FormItem className="flex items-center justify-between rounded-lg border border-border px-3.5 py-2.5">
                    <FormLabel className="cursor-pointer font-normal">
                      {t("relays.poolForm.enabled")}
                    </FormLabel>
                    <FormControl>
                      <Switch checked={field.value} onCheckedChange={field.onChange} />
                    </FormControl>
                  </FormItem>
                )}
              />
            </div>

            <DialogFooter className="shrink-0 border-t border-border px-6 py-4">
              <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
                {t("common.cancel")}
              </Button>
              <Button type="submit" disabled={mutation.isPending}>
                {mutation.isPending && <Loader2 className="mr-1.5 size-4 animate-spin" />}
                {isEdit ? t("common.save") : t("common.create")}
              </Button>
            </DialogFooter>
          </form>
        </Form>
      </DialogContent>
    </Dialog>
  )
}
