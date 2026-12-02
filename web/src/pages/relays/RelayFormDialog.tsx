import { useEffect, useMemo, useRef, useState } from "react"
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { useForm } from "react-hook-form"
import { useTranslation } from "react-i18next"
import { zodResolver } from "@hookform/resolvers/zod"
import {
  AlertTriangle,
  ArrowRight,
  ChevronDown,
  ChevronRight,
  Dices,
  Loader2,
  Lock,
  Waypoints,
} from "lucide-react"
import { toast } from "sonner"
import { z } from "zod"
import { Badge } from "@/components/ui/badge"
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
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { Switch } from "@/components/ui/switch"
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip"
import { api, queryKeys } from "@/lib/api"
import {
  PROTOCOL_LABELS,
  type Inbound,
  type Relay,
  type RelayInput,
  type RelayNetwork,
} from "@/lib/types"
import { cn } from "@/lib/utils"

function isLoopbackListen(listen?: string): boolean {
  const s = (listen ?? "")
    .trim()
    .replace(/^\[|\]$/g, "")
    .toLowerCase()
  return s === "127.0.0.1" || s === "::1" || s === "localhost"
}

function computeUsedPorts(
  entryNodeIdStr: string,
  allInbounds: Inbound[],
  allRelays: Relay[],
  excludeRelayId?: number
): Set<number> {
  const nid = Number(entryNodeIdStr)
  const used = new Set<number>()
  if (!nid) return used
  for (const inb of allInbounds) {
    if (inb.node_id === nid) used.add(inb.port)
  }
  for (const rel of allRelays) {
    if (rel.entry_node_id === nid && rel.id !== excludeRelayId) used.add(rel.entry_port)
  }
  return used
}

function pickRandomFreePort(usedPorts: Set<number>): number {
  for (let i = 0; i < 64; i++) {
    const candidate = 10000 + Math.floor(Math.random() * 50000)
    if (!usedPorts.has(candidate)) return candidate
  }
  for (let p = 20000; p < 65000; p++) {
    if (!usedPorts.has(p)) return p
  }
  return 20001
}

type RelayFormValues = {
  name: string
  enabled: boolean
  entry_node_id: string
  entry_listen: string
  entry_port: number
  share_host: string
  network: RelayNetwork
  target_type: "inbound" | "external"
  landing_node_id: string
  target_inbound_id: string
  target_addr: string
  exit_node_id: string
  exit_inbound_id: string
}

export function RelayFormDialog({
  open,
  onOpenChange,
  relay,
  presetTarget,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  relay: Relay | null
  presetTarget?: { nodeId: number; inboundId: number } | null
}) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const isEdit = Boolean(relay)
  const [advancedOpen, setAdvancedOpen] = useState(false)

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
  const relaysQuery = useQuery({
    queryKey: queryKeys.relays,
    queryFn: api.listRelays,
    enabled: open,
  })

  const nodes = nodesQuery.data ?? []
  const allInbounds = inboundsQuery.data ?? []
  const allRelays = relaysQuery.data ?? []
  const initKeyRef = useRef<string | null>(null)

  const schema = useMemo(
    () =>
      z
        .object({
          name: z.string().trim(),
          enabled: z.boolean(),
          entry_node_id: z.string().min(1, t("relays.validation.entryNodeRequired")),
          entry_listen: z.string().trim(),
          entry_port: z.coerce
            .number()
            .int()
            .min(1, t("relays.validation.portRange"))
            .max(65535, t("relays.validation.portRange")),
          share_host: z.string().trim(),
          network: z.enum(["tcp,udp", "tcp", "udp"]),
          target_type: z.enum(["inbound", "external"]),
          landing_node_id: z.string(),
          target_inbound_id: z.string(),
          target_addr: z.string().trim(),
          exit_node_id: z.string(),
          exit_inbound_id: z.string(),
        })
        .superRefine((val, ctx) => {
          if (val.target_type === "inbound") {
            if (!val.target_inbound_id) {
              ctx.addIssue({
                code: z.ZodIssueCode.custom,
                path: ["target_inbound_id"],
                message: t("relays.validation.targetInboundRequired"),
              })
            }
          } else {
            if (!val.target_addr) {
              ctx.addIssue({
                code: z.ZodIssueCode.custom,
                path: ["target_addr"],
                message: t("relays.validation.targetAddrRequired"),
              })
            }
          }
        }),
    [t]
  )

  const form = useForm<RelayFormValues>({
    resolver: zodResolver(schema),
    defaultValues: {
      name: "",
      enabled: true,
      entry_node_id: "",
      entry_listen: "0.0.0.0",
      entry_port: 20001,
      share_host: "",
      network: "tcp,udp",
      target_type: "inbound",
      landing_node_id: "",
      target_inbound_id: "",
      target_addr: "",
      exit_node_id: "none",
      exit_inbound_id: "auto",
    },
  })

  useEffect(() => {
    if (!open) {
      initKeyRef.current = null
      return
    }
    if (nodesQuery.isLoading || inboundsQuery.isLoading) {
      return
    }
    const nextKey = relay
      ? `edit-${relay.id}`
      : presetTarget
        ? `preset-${presetTarget.nodeId}-${presetTarget.inboundId}`
        : "new"
    if (initKeyRef.current === nextKey) {
      return
    }
    initKeyRef.current = nextKey

    if (relay) {
      const targetInb = relay.target_inbound_id
        ? allInbounds.find((i) => i.id === relay.target_inbound_id)
        : undefined
      const hasAdv =
        Boolean(relay.exit_node_id) ||
        Boolean(relay.share_host) ||
        (relay.entry_listen && relay.entry_listen !== "0.0.0.0") ||
        relay.network !== "tcp,udp"
      setAdvancedOpen(Boolean(hasAdv))

      form.reset({
        name: relay.name || "",
        enabled: relay.enabled,
        entry_node_id: String(relay.entry_node_id),
        entry_listen: relay.entry_listen || "0.0.0.0",
        entry_port: relay.entry_port,
        share_host: relay.share_host || "",
        network: relay.network || "tcp,udp",
        target_type: relay.target_inbound_id ? "inbound" : "external",
        landing_node_id: targetInb ? String(targetInb.node_id) : "",
        target_inbound_id: relay.target_inbound_id ? String(relay.target_inbound_id) : "",
        target_addr: relay.target_addr || "",
        exit_node_id: relay.exit_node_id ? String(relay.exit_node_id) : "none",
        exit_inbound_id: relay.exit_inbound_id ? String(relay.exit_inbound_id) : "auto",
      })
      return
    }

    if (presetTarget) {
      const presetInb = allInbounds.find((i) => i.id === presetTarget.inboundId)
      const defaultEntry = nodes.find((n) => n.id !== presetTarget.nodeId)
      const entryIdStr = defaultEntry ? String(defaultEntry.id) : ""
      const isLoopback = isLoopbackListen(presetInb?.listen)
      setAdvancedOpen(isLoopback)
      form.reset({
        name: "",
        enabled: true,
        entry_node_id: entryIdStr,
        entry_listen: "0.0.0.0",
        entry_port: pickRandomFreePort(computeUsedPorts(entryIdStr, allInbounds, allRelays)),
        share_host: "",
        network: "tcp,udp",
        target_type: "inbound",
        landing_node_id: String(presetTarget.nodeId),
        target_inbound_id: String(presetTarget.inboundId),
        target_addr: "",
        exit_node_id: isLoopback ? String(presetTarget.nodeId) : "none",
        exit_inbound_id: "auto",
      })
      return
    }

    const defaultEntry = nodes[0]
    const defaultLanding = nodes.find((n) => n.id !== defaultEntry?.id)
    const defaultInbound = defaultLanding
      ? (allInbounds.find((i) => i.node_id === defaultLanding.id && i.enabled) ??
        allInbounds.find((i) => i.node_id === defaultLanding.id))
      : undefined
    const entryIdStr = defaultEntry ? String(defaultEntry.id) : ""
    setAdvancedOpen(false)
    form.reset({
      name: "",
      enabled: true,
      entry_node_id: entryIdStr,
      entry_listen: "0.0.0.0",
      entry_port: pickRandomFreePort(computeUsedPorts(entryIdStr, allInbounds, allRelays)),
      share_host: "",
      network: "tcp,udp",
      target_type: "inbound",
      landing_node_id: defaultLanding ? String(defaultLanding.id) : "",
      target_inbound_id: defaultInbound ? String(defaultInbound.id) : "",
      target_addr: "",
      exit_node_id: "none",
      exit_inbound_id: "auto",
    })
  }, [
    open,
    relay,
    presetTarget,
    nodes,
    allInbounds,
    allRelays,
    nodesQuery.isLoading,
    inboundsQuery.isLoading,
    form,
  ])

  const entryNodeIdStr = form.watch("entry_node_id")
  const entryPortVal = form.watch("entry_port")
  const shareHostVal = form.watch("share_host")
  const targetType = form.watch("target_type")
  const landingNodeIdStr = form.watch("landing_node_id")
  const targetInboundIdStr = form.watch("target_inbound_id")
  const targetAddrVal = form.watch("target_addr")
  const exitNodeIdStr = form.watch("exit_node_id")

  const entryNode = useMemo(
    () => nodes.find((n) => String(n.id) === entryNodeIdStr),
    [nodes, entryNodeIdStr]
  )
  const landingNode = useMemo(
    () => nodes.find((n) => String(n.id) === landingNodeIdStr),
    [nodes, landingNodeIdStr]
  )
  const targetInbound = useMemo(
    () => allInbounds.find((i) => String(i.id) === targetInboundIdStr),
    [allInbounds, targetInboundIdStr]
  )
  const exitNode = useMemo(
    () =>
      exitNodeIdStr !== "none" ? nodes.find((n) => String(n.id) === exitNodeIdStr) : undefined,
    [nodes, exitNodeIdStr]
  )

  const landingCandidates = useMemo(
    () => nodes.filter((n) => String(n.id) !== entryNodeIdStr),
    [nodes, entryNodeIdStr]
  )

  const landingInbounds = useMemo(
    () => allInbounds.filter((i) => String(i.node_id) === landingNodeIdStr),
    [allInbounds, landingNodeIdStr]
  )

  const exitInbounds = useMemo(() => {
    if (exitNodeIdStr === "none") return []
    const tid = targetType === "inbound" ? Number(targetInboundIdStr) : 0
    return allInbounds.filter(
      (i) => String(i.node_id) === exitNodeIdStr && i.enabled && i.id !== tid
    )
  }, [allInbounds, exitNodeIdStr, targetType, targetInboundIdStr])

  const targetIsLoopback =
    targetType === "inbound" && Boolean(targetInbound) && isLoopbackListen(targetInbound?.listen)
  const needsLoopbackExitFix = targetIsLoopback && (!exitNode || exitNode.id !== landingNode?.id)

  const autoPreviewName = useMemo(() => {
    const entryName = entryNode?.name || t("relays.form.previewEntryPlaceholder")
    if (targetType === "inbound") {
      if (landingNode && targetInbound) {
        const suffix = targetInbound.tag || PROTOCOL_LABELS[targetInbound.protocol]
        return `${entryName} → ${landingNode.name} · ${suffix}`
      }
      return ""
    }
    if (targetAddrVal.trim()) {
      return `${entryName} → ${targetAddrVal.trim()}`
    }
    return ""
  }, [entryNode, landingNode, targetInbound, targetType, targetAddrVal, t])

  const mutation = useMutation({
    mutationFn: (values: RelayFormValues) => {
      const payload: RelayInput = {
        name: values.name.trim(),
        enabled: values.enabled,
        entry_node_id: Number(values.entry_node_id),
        entry_listen: values.entry_listen.trim() || "0.0.0.0",
        entry_port: Number(values.entry_port),
        share_host: values.share_host.trim(),
        network: values.network,
        target_inbound_id:
          values.target_type === "inbound" && values.target_inbound_id
            ? Number(values.target_inbound_id)
            : null,
        target_addr: values.target_type === "external" ? values.target_addr.trim() : "",
        exit_node_id:
          values.exit_node_id && values.exit_node_id !== "none"
            ? Number(values.exit_node_id)
            : null,
        exit_inbound_id:
          values.exit_node_id &&
          values.exit_node_id !== "none" &&
          values.exit_inbound_id &&
          values.exit_inbound_id !== "auto"
            ? Number(values.exit_inbound_id)
            : null,
      }
      return isEdit && relay ? api.updateRelay(relay.id, payload) : api.createRelay(payload)
    },
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: queryKeys.relays })
      qc.invalidateQueries({ queryKey: queryKeys.nodes })
      toast.success(isEdit ? t("relays.toastUpdated") : t("relays.toastCreated"))
      onOpenChange(false)
    },
    onError: (err: Error) => toast.error(err.message),
  })

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="flex max-h-[88vh] flex-col gap-0 overflow-hidden p-0 sm:max-w-xl">
        <DialogHeader className="shrink-0 border-b border-border px-6 pt-5 pb-4">
          <DialogTitle className="flex items-center gap-2">
            <Waypoints className="size-4 text-muted-foreground" />
            {isEdit ? t("relays.form.editTitle") : t("relays.form.createTitle")}
          </DialogTitle>
          <DialogDescription>{t("relays.form.description")}</DialogDescription>
        </DialogHeader>

        <Form {...form}>
          <form
            id="relay-form"
            onSubmit={form.handleSubmit((v) => mutation.mutate(v))}
            className="flex min-h-0 flex-1 flex-col"
          >
            <div className="min-h-0 flex-1 space-y-4 overflow-y-auto px-6 py-4">
              {/* Live route preview banner */}
              <div className="rounded-lg border border-border bg-muted/40 p-3">
                <div className="mb-1.5 flex items-center justify-between gap-2 text-[11px] font-medium text-muted-foreground">
                  <span>{t("relays.form.routePreview")}</span>
                  <Badge variant="outline" className="px-1.5 py-0 text-[10px]">
                    {exitNode ? t("relays.modeTunnel") : t("relays.modeDirect")}
                  </Badge>
                </div>
                <div className="flex flex-wrap items-center gap-1.5 text-xs">
                  <span className="inline-flex items-center gap-1.5 rounded-md border border-border bg-background px-2 py-1 font-medium text-foreground">
                    <span
                      className={cn(
                        "size-1.5 rounded-full",
                        entryNode?.online ? "bg-success" : "bg-muted-foreground/40"
                      )}
                    />
                    <span>{entryNode?.name || t("relays.form.previewEntryPlaceholder")}</span>
                    <span className="font-mono text-muted-foreground tabular-nums">
                      :{entryPortVal || "?"}
                    </span>
                  </span>

                  <ArrowRight className="size-3.5 shrink-0 text-muted-foreground" />

                  {exitNode && (
                    <>
                      <span className="inline-flex items-center gap-1 rounded-md border border-border bg-background px-2 py-1 text-foreground">
                        <Lock className="size-3 text-muted-foreground" />
                        <span>{exitNode.name}</span>
                      </span>
                      <ArrowRight className="size-3.5 shrink-0 text-muted-foreground" />
                    </>
                  )}

                  <span className="inline-flex items-center gap-1.5 rounded-md border border-border bg-background px-2 py-1 font-medium text-foreground">
                    {targetType === "inbound" ? (
                      targetInbound && landingNode ? (
                        <>
                          <span>{landingNode.name}</span>
                          <span className="text-muted-foreground">·</span>
                          <span>{targetInbound.name}</span>
                          <span className="font-mono text-muted-foreground tabular-nums">
                            {exitNode?.id === landingNode.id
                              ? `127.0.0.1:${targetInbound.port}`
                              : `:${targetInbound.port}`}
                          </span>
                        </>
                      ) : (
                        <span className="text-muted-foreground">
                          {t("relays.form.previewTargetPlaceholder")}
                        </span>
                      )
                    ) : (
                      <span className="font-mono">
                        {targetAddrVal.trim() || t("relays.form.previewTargetPlaceholder")}
                      </span>
                    )}
                  </span>
                </div>
                {shareHostVal.trim() && (
                  <p className="mt-1.5 text-[11px] text-muted-foreground">
                    {t("relays.form.previewClientAddress")}{" "}
                    <span className="font-mono text-foreground">
                      {shareHostVal.trim()}:{entryPortVal}
                    </span>
                  </p>
                )}
              </div>

              {/* Entry Node + Entry Port */}
              <div className="grid gap-3 sm:grid-cols-[1fr_170px]">
                <FormField
                  control={form.control}
                  name="entry_node_id"
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t("relays.form.entryNode")}</FormLabel>
                      <Select
                        value={field.value}
                        onValueChange={(val) => {
                          if (!val) return
                          field.onChange(val)
                          if (form.getValues("landing_node_id") === val) {
                            form.setValue("landing_node_id", "")
                            form.setValue("target_inbound_id", "")
                          }
                          if (form.getValues("exit_node_id") === val) {
                            form.setValue("exit_node_id", "none")
                            form.setValue("exit_inbound_id", "auto")
                          }
                        }}
                      >
                        <FormControl>
                          <SelectTrigger className="w-full">
                            <SelectValue placeholder={t("relays.form.selectNodePlaceholder")} />
                          </SelectTrigger>
                        </FormControl>
                        <SelectContent>
                          {nodes.map((n) => (
                            <SelectItem key={n.id} value={String(n.id)}>
                              {n.name} ({n.host})
                            </SelectItem>
                          ))}
                        </SelectContent>
                      </Select>
                      <FormMessage />
                    </FormItem>
                  )}
                />

                <FormField
                  control={form.control}
                  name="entry_port"
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t("relays.form.entryPort")}</FormLabel>
                      <div className="flex items-center gap-1.5">
                        <FormControl>
                          <Input
                            type="number"
                            min={1}
                            max={65535}
                            className="font-mono tabular-nums"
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
                                className="size-8 shrink-0"
                                aria-label={t("relays.form.randomPortAria")}
                                onClick={() =>
                                  field.onChange(
                                    pickRandomFreePort(
                                      computeUsedPorts(
                                        form.getValues("entry_node_id"),
                                        allInbounds,
                                        allRelays,
                                        relay?.id
                                      )
                                    )
                                  )
                                }
                              >
                                <Dices className="size-3.5" />
                              </Button>
                            }
                          />
                          <TooltipContent>{t("relays.form.randomPortTooltip")}</TooltipContent>
                        </Tooltip>
                      </div>
                      <FormMessage />
                    </FormItem>
                  )}
                />
              </div>

              {/* Target Type & Target */}
              <div className="space-y-3 rounded-lg border border-border p-3.5">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <span className="text-sm font-medium text-foreground">
                    {t("relays.form.targetSection")}
                  </span>
                  <Tabs
                    value={targetType}
                    onValueChange={(v) => {
                      const next = v as "inbound" | "external"
                      form.setValue("target_type", next)
                    }}
                  >
                    <TabsList size="xs">
                      <TabsTrigger value="inbound">{t("relays.form.targetInboundTab")}</TabsTrigger>
                      <TabsTrigger value="external">
                        {t("relays.form.targetExternalTab")}
                      </TabsTrigger>
                    </TabsList>
                  </Tabs>
                </div>

                {targetType === "inbound" ? (
                  <div className="space-y-3">
                    <div className="grid gap-3 sm:grid-cols-2">
                      <FormField
                        control={form.control}
                        name="landing_node_id"
                        render={({ field }) => (
                          <FormItem>
                            <FormLabel>{t("relays.form.landingNode")}</FormLabel>
                            <Select
                              value={field.value}
                              onValueChange={(val) => {
                                if (!val) return
                                field.onChange(val)
                                const first =
                                  allInbounds.find((i) => String(i.node_id) === val && i.enabled) ??
                                  allInbounds.find((i) => String(i.node_id) === val)
                                form.setValue("target_inbound_id", first ? String(first.id) : "")
                                if (first && isLoopbackListen(first.listen)) {
                                  setAdvancedOpen(true)
                                  if (form.getValues("exit_node_id") === "none") {
                                    form.setValue("exit_node_id", val)
                                    form.setValue("exit_inbound_id", "auto")
                                  }
                                }
                              }}
                            >
                              <FormControl>
                                <SelectTrigger className="w-full">
                                  <SelectValue
                                    placeholder={t("relays.form.selectNodePlaceholder")}
                                  />
                                </SelectTrigger>
                              </FormControl>
                              <SelectContent>
                                {landingCandidates.map((n) => (
                                  <SelectItem key={n.id} value={String(n.id)}>
                                    {n.name}
                                  </SelectItem>
                                ))}
                              </SelectContent>
                            </Select>
                            <FormMessage />
                          </FormItem>
                        )}
                      />

                      <FormField
                        control={form.control}
                        name="target_inbound_id"
                        render={({ field }) => (
                          <FormItem>
                            <FormLabel>{t("relays.form.landingInbound")}</FormLabel>
                            <Select
                              value={field.value}
                              onValueChange={(val) => {
                                if (!val) return
                                field.onChange(val)
                                const chosen = allInbounds.find((i) => String(i.id) === val)
                                if (chosen && isLoopbackListen(chosen.listen)) {
                                  setAdvancedOpen(true)
                                  if (form.getValues("exit_node_id") === "none") {
                                    form.setValue("exit_node_id", String(chosen.node_id))
                                    form.setValue("exit_inbound_id", "auto")
                                  }
                                }
                              }}
                            >
                              <FormControl>
                                <SelectTrigger className="w-full">
                                  <SelectValue
                                    placeholder={t("relays.form.selectInboundPlaceholder")}
                                  />
                                </SelectTrigger>
                              </FormControl>
                              <SelectContent>
                                {landingInbounds.map((inb) => (
                                  <SelectItem key={inb.id} value={String(inb.id)}>
                                    {inb.name} ({PROTOCOL_LABELS[inb.protocol]} :{inb.port}
                                    {isLoopbackListen(inb.listen) ? " · 127.0.0.1" : ""})
                                  </SelectItem>
                                ))}
                              </SelectContent>
                            </Select>
                            <FormMessage />
                          </FormItem>
                        )}
                      />
                    </div>

                    {needsLoopbackExitFix && (
                      <div className="flex flex-wrap items-center justify-between gap-2 rounded-md border border-warning/40 bg-warning/5 px-3 py-2 text-xs text-foreground">
                        <span className="flex items-center gap-1.5">
                          <AlertTriangle className="size-3.5 shrink-0 text-warning" />
                          {t("relays.form.loopbackWarning")}
                        </span>
                        {landingNode && (
                          <Button
                            type="button"
                            size="sm"
                            variant="outline"
                            className="h-6 px-2 text-xs"
                            onClick={() => {
                              setAdvancedOpen(true)
                              form.setValue("exit_node_id", String(landingNode.id))
                              form.setValue("exit_inbound_id", "auto")
                            }}
                          >
                            {t("relays.form.loopbackQuickFix")}
                          </Button>
                        )}
                      </div>
                    )}
                  </div>
                ) : (
                  <FormField
                    control={form.control}
                    name="target_addr"
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel>{t("relays.form.targetAddr")}</FormLabel>
                        <FormControl>
                          <Input
                            placeholder="1.2.3.4:443"
                            className="font-mono text-xs"
                            {...field}
                          />
                        </FormControl>
                        <FormDescription>{t("relays.form.targetAddrDesc")}</FormDescription>
                        <FormMessage />
                      </FormItem>
                    )}
                  />
                )}
              </div>

              {/* Display Name */}
              <FormField
                control={form.control}
                name="name"
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t("relays.form.name")}</FormLabel>
                    <FormControl>
                      <Input
                        placeholder={autoPreviewName || t("relays.form.namePlaceholder")}
                        {...field}
                      />
                    </FormControl>
                    <FormDescription>{t("relays.form.nameDesc")}</FormDescription>
                    <FormMessage />
                  </FormItem>
                )}
              />

              {/* Collapsible Advanced Options */}
              <div className="rounded-lg border border-border">
                <button
                  type="button"
                  onClick={() => setAdvancedOpen((prev) => !prev)}
                  className="flex w-full items-center justify-between px-3.5 py-2.5 text-left text-xs font-medium text-foreground transition-colors hover:bg-muted/40 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
                >
                  <span className="flex items-center gap-1.5">
                    {advancedOpen ? (
                      <ChevronDown className="size-3.5 text-muted-foreground" />
                    ) : (
                      <ChevronRight className="size-3.5 text-muted-foreground" />
                    )}
                    {t("relays.form.advancedToggle")}
                  </span>
                  <span className="text-[11px] font-normal text-muted-foreground">
                    {exitNode ? exitNode.name : t("relays.form.advancedSummaryDirect")}
                  </span>
                </button>

                {advancedOpen && (
                  <div className="space-y-3.5 border-t border-border px-3.5 py-3">
                    <div className="grid gap-3 sm:grid-cols-2">
                      <FormField
                        control={form.control}
                        name="exit_node_id"
                        render={({ field }) => (
                          <FormItem>
                            <FormLabel>{t("relays.form.exitNode")}</FormLabel>
                            <Select
                              value={field.value}
                              onValueChange={(val) => {
                                if (!val) return
                                field.onChange(val)
                                form.setValue("exit_inbound_id", "auto")
                              }}
                            >
                              <FormControl>
                                <SelectTrigger className="w-full">
                                  <SelectValue />
                                </SelectTrigger>
                              </FormControl>
                              <SelectContent>
                                <SelectItem value="none">
                                  {t("relays.form.exitNodeDirect")}
                                </SelectItem>
                                {landingCandidates.map((n) => (
                                  <SelectItem key={n.id} value={String(n.id)}>
                                    {n.name}
                                  </SelectItem>
                                ))}
                              </SelectContent>
                            </Select>
                            <FormDescription>{t("relays.form.exitNodeDesc")}</FormDescription>
                            <FormMessage />
                          </FormItem>
                        )}
                      />

                      {exitNodeIdStr !== "none" && (
                        <FormField
                          control={form.control}
                          name="exit_inbound_id"
                          render={({ field }) => (
                            <FormItem>
                              <FormLabel>{t("relays.form.exitInbound")}</FormLabel>
                              <Select
                                value={field.value}
                                onValueChange={(val) => val && field.onChange(val)}
                              >
                                <FormControl>
                                  <SelectTrigger className="w-full">
                                    <SelectValue />
                                  </SelectTrigger>
                                </FormControl>
                                <SelectContent>
                                  <SelectItem value="auto">
                                    {t("relays.form.exitInboundAuto")}
                                  </SelectItem>
                                  {exitInbounds.map((inb) => (
                                    <SelectItem key={inb.id} value={String(inb.id)}>
                                      {inb.name} ({PROTOCOL_LABELS[inb.protocol]} :{inb.port})
                                    </SelectItem>
                                  ))}
                                </SelectContent>
                              </Select>
                              {exitInbounds.length === 0 ? (
                                <p className="text-xs text-destructive">
                                  {t("relays.form.noExitInboundWarning")}
                                </p>
                              ) : (
                                <FormDescription>
                                  {t("relays.form.exitInboundDesc")}
                                </FormDescription>
                              )}
                              <FormMessage />
                            </FormItem>
                          )}
                        />
                      )}
                    </div>

                    <FormField
                      control={form.control}
                      name="share_host"
                      render={({ field }) => (
                        <FormItem>
                          <FormLabel>{t("relays.form.shareHost")}</FormLabel>
                          <FormControl>
                            <Input
                              placeholder={entryNode?.host || "ddns.example.com"}
                              className="font-mono text-xs"
                              {...field}
                            />
                          </FormControl>
                          <FormDescription>{t("relays.form.shareHostDesc")}</FormDescription>
                          <FormMessage />
                        </FormItem>
                      )}
                    />

                    <div className="grid gap-3 sm:grid-cols-2">
                      <FormField
                        control={form.control}
                        name="entry_listen"
                        render={({ field }) => (
                          <FormItem>
                            <FormLabel>{t("relays.form.entryListen")}</FormLabel>
                            <FormControl>
                              <Input
                                placeholder="0.0.0.0"
                                className="font-mono text-xs"
                                {...field}
                              />
                            </FormControl>
                            <FormMessage />
                          </FormItem>
                        )}
                      />

                      <FormField
                        control={form.control}
                        name="network"
                        render={({ field }) => (
                          <FormItem>
                            <FormLabel>{t("relays.form.network")}</FormLabel>
                            <Select
                              value={field.value}
                              onValueChange={(val) => val && field.onChange(val as RelayNetwork)}
                            >
                              <FormControl>
                                <SelectTrigger className="w-full">
                                  <SelectValue />
                                </SelectTrigger>
                              </FormControl>
                              <SelectContent>
                                <SelectItem value="tcp,udp">TCP + UDP</SelectItem>
                                <SelectItem value="tcp">TCP</SelectItem>
                                <SelectItem value="udp">UDP</SelectItem>
                              </SelectContent>
                            </Select>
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
                          <FormLabel>{t("relays.form.enabled")}</FormLabel>
                          <FormControl>
                            <Switch checked={field.value} onCheckedChange={field.onChange} />
                          </FormControl>
                        </FormItem>
                      )}
                    />
                  </div>
                )}
              </div>
            </div>

            <DialogFooter className="shrink-0 border-t border-border px-6 py-4">
              <Button
                type="button"
                variant="outline"
                onClick={() => onOpenChange(false)}
                disabled={mutation.isPending}
              >
                {t("common.cancel")}
              </Button>
              <Button type="submit" form="relay-form" disabled={mutation.isPending}>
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
