import { zodResolver } from "@hookform/resolvers/zod"
import { useMutation, useQueryClient } from "@tanstack/react-query"
import {
  AlertTriangle,
  ChevronDown,
  ChevronRight,
  FileCode2,
  Link2,
  Loader2,
  Rss,
} from "lucide-react"
import { useEffect, useMemo, useRef, useState } from "react"
import { useForm } from "react-hook-form"
import { useTranslation } from "react-i18next"
import { toast } from "sonner"
import { z } from "zod"
import { Badge } from "@/components/ui/badge"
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
import { NumberInput } from "@/components/ui/number-field"
import { Switch } from "@/components/ui/switch"
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { Textarea } from "@/components/ui/textarea"
import { api, queryKeys } from "@/lib/api"
import type { RelayProvider, RelayProviderInput, RelayProviderSource } from "@/lib/types"

type ProviderFormValues = {
  name: string
  enabled: boolean
  source_type: RelayProviderSource
  sub_url: string
  user_agent: string
  update_interval: number
  raw_yaml: string
  remark: string
}

export function RelayProviderDialog({
  open,
  onOpenChange,
  provider,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  provider: RelayProvider | null
}) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const isEdit = Boolean(provider)
  const initKeyRef = useRef<string | null>(null)
  const [previewOpen, setPreviewOpen] = useState(false)

  const schema = useMemo(
    () =>
      z
        .object({
          name: z.string().trim().min(1, t("relays.validation.providerNameRequired")),
          enabled: z.boolean(),
          source_type: z.enum(["subscription", "yaml"]),
          sub_url: z.string().trim(),
          user_agent: z.string().trim(),
          update_interval: z.coerce.number().int().min(0).max(720),
          raw_yaml: z.string(),
          remark: z.string().trim(),
        })
        .superRefine((val, ctx) => {
          if (val.source_type === "subscription") {
            if (!val.sub_url) {
              ctx.addIssue({
                code: z.ZodIssueCode.custom,
                path: ["sub_url"],
                message: t("relays.validation.subUrlRequired"),
              })
              return
            }
            try {
              const parsed = new URL(val.sub_url)
              if (parsed.protocol !== "http:" && parsed.protocol !== "https:") {
                ctx.addIssue({
                  code: z.ZodIssueCode.custom,
                  path: ["sub_url"],
                  message: t("relays.validation.subUrlInvalid"),
                })
              }
            } catch {
              ctx.addIssue({
                code: z.ZodIssueCode.custom,
                path: ["sub_url"],
                message: t("relays.validation.subUrlInvalid"),
              })
            }
          } else if (!val.raw_yaml.trim()) {
            ctx.addIssue({
              code: z.ZodIssueCode.custom,
              path: ["raw_yaml"],
              message: t("relays.validation.rawYamlRequired"),
            })
          }
        }),
    [t]
  )

  const form = useForm<ProviderFormValues>({
    resolver: zodResolver(schema),
    defaultValues: {
      name: "",
      enabled: true,
      source_type: "subscription",
      sub_url: "",
      user_agent: "",
      update_interval: 12,
      raw_yaml: "",
      remark: "",
    },
  })

  useEffect(() => {
    if (!open) {
      initKeyRef.current = null
      return
    }
    const key = provider ? `edit-${provider.id}` : "new"
    if (initKeyRef.current === key) return
    initKeyRef.current = key
    setPreviewOpen(false)

    if (provider) {
      form.reset({
        name: provider.name || "",
        enabled: provider.enabled,
        source_type: provider.source_type || "subscription",
        sub_url: provider.sub_url || "",
        user_agent: provider.user_agent || "",
        update_interval: provider.update_interval ?? 12,
        raw_yaml: provider.raw_yaml || "",
        remark: provider.remark || "",
      })
      return
    }

    form.reset({
      name: "",
      enabled: true,
      source_type: "subscription",
      sub_url: "",
      user_agent: "",
      update_interval: 12,
      raw_yaml: "",
      remark: "",
    })
  }, [open, provider, form])

  const sourceType = form.watch("source_type")

  const mutation = useMutation({
    mutationFn: (values: ProviderFormValues) => {
      const payload: RelayProviderInput = {
        name: values.name.trim(),
        enabled: values.enabled,
        source_type: values.source_type,
        sub_url: values.source_type === "subscription" ? values.sub_url.trim() : "",
        user_agent: values.source_type === "subscription" ? values.user_agent.trim() : "",
        update_interval:
          values.source_type === "subscription" ? Number(values.update_interval || 0) : 0,
        raw_yaml: values.source_type === "yaml" ? values.raw_yaml : "",
        remark: values.remark.trim(),
      }
      return isEdit && provider
        ? api.updateRelayProvider(provider.id, payload)
        : api.createRelayProvider(payload)
    },
    onSuccess: (saved) => {
      qc.invalidateQueries({ queryKey: queryKeys.relayProviders })
      qc.invalidateQueries({ queryKey: queryKeys.relayRoutes })
      qc.invalidateQueries({ queryKey: queryKeys.nodes })
      if (saved.last_error) {
        toast.warning(t("relays.providers.toastSavedWithSyncError", { error: saved.last_error }))
      } else {
        toast.success(
          isEdit ? t("relays.providers.toastUpdated") : t("relays.providers.toastCreated")
        )
      }
      onOpenChange(false)
    },
    onError: (err: Error) => toast.error(err.message),
  })

  const parsedProxies = provider?.proxies ?? []

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="flex h-[min(640px,88vh)] flex-col gap-0 overflow-hidden p-0 sm:max-w-lg">
        <DialogHeader className="shrink-0 border-b border-border px-6 pt-5 pb-4">
          <DialogTitle className="flex items-center gap-2">
            <Rss className="size-4 text-muted-foreground" />
            {isEdit ? t("relays.providerForm.editTitle") : t("relays.providerForm.createTitle")}
          </DialogTitle>
        </DialogHeader>

        <Form {...form}>
          <form
            id="relay-provider-form"
            noValidate
            onSubmit={form.handleSubmit((v) => mutation.mutate(v))}
            className="flex min-h-0 flex-1 flex-col"
          >
            <div className="shrink-0 border-b border-border bg-muted/20 px-6 py-3">
              <FormField
                control={form.control}
                name="source_type"
                render={({ field }) => (
                  <FormItem>
                    <Tabs
                      value={field.value}
                      onValueChange={(v) =>
                        field.onChange((v as RelayProviderSource) || "subscription")
                      }
                    >
                      <TabsList className="grid w-full grid-cols-2">
                        <TabsTrigger value="subscription" className="gap-1.5 text-xs">
                          <Link2 className="size-3.5" />
                          {t("relays.providerForm.sourceSub")}
                        </TabsTrigger>
                        <TabsTrigger value="yaml" className="gap-1.5 text-xs">
                          <FileCode2 className="size-3.5" />
                          {t("relays.providerForm.sourceYAML")}
                        </TabsTrigger>
                      </TabsList>
                    </Tabs>
                  </FormItem>
                )}
              />
            </div>

            <div className="min-h-0 flex-1 space-y-4 overflow-y-auto px-6 py-4">
              {provider?.last_error && (
                <div className="flex items-start gap-2 rounded-md border border-destructive/40 bg-destructive/10 px-3 py-2 text-xs text-destructive">
                  <AlertTriangle className="mt-0.5 size-3.5 shrink-0" />
                  <span className="break-all">{provider.last_error}</span>
                </div>
              )}

              <FormField
                control={form.control}
                name="name"
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t("relays.providerForm.name")}</FormLabel>
                    <FormControl>
                      <Input placeholder={t("relays.providerForm.namePlaceholder")} {...field} />
                    </FormControl>
                    <FormMessage />
                  </FormItem>
                )}
              />

              {sourceType === "subscription" ? (
                <>
                  <FormField
                    control={form.control}
                    name="sub_url"
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel>{t("relays.providerForm.subUrl")}</FormLabel>
                        <FormControl>
                          <Input
                            placeholder={t("relays.providerForm.subUrlPlaceholder")}
                            className="font-mono text-xs"
                            {...field}
                          />
                        </FormControl>
                        <FormDescription>{t("relays.providerForm.subUrlDesc")}</FormDescription>
                        <FormMessage />
                      </FormItem>
                    )}
                  />

                  <div className="grid items-start gap-3 sm:grid-cols-2">
                    <FormField
                      control={form.control}
                      name="update_interval"
                      render={({ field }) => (
                        <FormItem>
                          <FormLabel>{t("relays.providerForm.updateInterval")}</FormLabel>
                          <FormControl>
                            <NumberInput
                              min={0}
                              max={720}
                              step={1}
                              unit={t("relays.providerForm.hoursUnit")}
                              {...field}
                            />
                          </FormControl>
                          <FormDescription>
                            {t("relays.providerForm.updateIntervalDesc")}
                          </FormDescription>
                          <FormMessage />
                        </FormItem>
                      )}
                    />

                    <FormField
                      control={form.control}
                      name="user_agent"
                      render={({ field }) => (
                        <FormItem>
                          <FormLabel>{t("relays.providerForm.userAgent")}</FormLabel>
                          <FormControl>
                            <Input
                              placeholder="clash.meta"
                              className="font-mono text-xs"
                              {...field}
                            />
                          </FormControl>
                          <FormMessage />
                        </FormItem>
                      )}
                    />
                  </div>
                </>
              ) : (
                <FormField
                  control={form.control}
                  name="raw_yaml"
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t("relays.providerForm.rawYaml")}</FormLabel>
                      <FormControl>
                        <Textarea
                          placeholder={t("relays.providerForm.rawYamlPlaceholder")}
                          className="min-h-44 font-mono text-xs"
                          {...field}
                        />
                      </FormControl>
                      <FormDescription>{t("relays.providerForm.rawYamlDesc")}</FormDescription>
                      <FormMessage />
                    </FormItem>
                  )}
                />
              )}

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

              {isEdit && parsedProxies.length > 0 && (
                <div className="rounded-lg border border-border">
                  <button
                    type="button"
                    onClick={() => setPreviewOpen((v) => !v)}
                    className="flex w-full items-center justify-between px-3.5 py-2.5 text-left text-xs font-medium text-foreground transition-colors hover:bg-muted/40"
                  >
                    <span className="flex items-center gap-1.5">
                      {previewOpen ? (
                        <ChevronDown className="size-3.5 text-muted-foreground" />
                      ) : (
                        <ChevronRight className="size-3.5 text-muted-foreground" />
                      )}
                      {t("relays.providerForm.parsedNodes", { count: parsedProxies.length })}
                    </span>
                  </button>

                  {previewOpen && (
                    <div className="max-h-44 space-y-1 overflow-y-auto border-t border-border p-2.5">
                      {parsedProxies.map((px) => (
                        <div
                          key={px.name}
                          className="flex items-center justify-between gap-2 rounded-md px-2 py-1 text-xs hover:bg-muted/40"
                        >
                          <span className="min-w-0 truncate font-medium text-foreground">
                            {px.name}
                          </span>
                          <div className="flex shrink-0 items-center gap-1.5">
                            {px.server && px.port ? (
                              <span className="font-mono text-[11px] text-muted-foreground tabular-nums">
                                {px.server}:{px.port}
                              </span>
                            ) : null}
                            <Badge variant="outline" className="font-mono text-[10px] uppercase">
                              {px.type}
                            </Badge>
                          </div>
                        </div>
                      ))}
                    </div>
                  )}
                </div>
              )}

              <FormField
                control={form.control}
                name="enabled"
                render={({ field }) => (
                  <FormItem className="flex items-center justify-between rounded-lg border border-border px-3.5 py-2.5">
                    <FormLabel className="cursor-pointer font-normal">
                      {t("relays.providerForm.enabled")}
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
