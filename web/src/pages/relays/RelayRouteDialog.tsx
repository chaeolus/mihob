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
  CopyPlus,
  Dices,
  Globe,
  Loader2,
  Server,
  Waypoints,
} from "lucide-react"
import { toast } from "sonner"
import { z } from "zod"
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
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip"
import { api, queryKeys } from "@/lib/api"
import {
  PROTOCOL_LABELS,
  type Inbound,
  type RelayNetwork,
  type RelayRoute,
  type RelayRouteInput,
  type RelayRouteMode,
} from "@/lib/types"

function isLoopbackListen(listen?: string): boolean {
  const s = (listen ?? "")
    .trim()
    .replace(/^\[|\]$/g, "")
    .toLowerCase()
  return s === "127.0.0.1" || s === "::1" || s === "localhost"
}

function computeUsedPorts(
  nodeIdStr: string,
  allInbounds: Inbound[],
  allRoutes: RelayRoute[],
  excludeRouteId?: number
): Set<number> {
  const nid = Number(nodeIdStr)
  const used = new Set<number>()
  if (!nid) return used
  for (const inb of allInbounds) {
    if (inb.node_id === nid) used.add(inb.port)
  }
  for (const rt of allRoutes) {
    if (rt.mode === "node" && rt.entry_node_id === nid && rt.id !== excludeRouteId) {
      used.add(rt.entry_port)
    }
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

type RouteFormValues = {
  name: string
  enabled: boolean
  mode: RelayRouteMode
  pool_id: string
  entry_node_id: string
  entry_host: string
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

export function RelayRouteDialog({
  open,
  onOpenChange,
  route,
  presetTarget,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  route: RelayRoute | null
  presetTarget?: { nodeId: number; inboundId: number } | null
}) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const isEdit = Boolean(route)
  const [advancedOpen, setAdvancedOpen] = useState(false)
  const initKeyRef = useRef<string | null>(null)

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
  const poolsQuery = useQuery({
    queryKey: queryKeys.relayPools,
    queryFn: api.listRelayPools,
    enabled: open,
  })
  const routesQuery = useQuery({
    queryKey: queryKeys.relayRoutes,
    queryFn: api.listRelayRoutes,
    enabled: open,
  })

  const nodes = nodesQuery.data ?? []
  const allInbounds = inboundsQuery.data ?? []
  const pools = poolsQuery.data ?? []
  const allRoutes = routesQuery.data ?? []

  const schema = useMemo(
    () =>
      z
        .object({
          name: z.string().trim(),
          enabled: z.boolean(),
          mode: z.enum(["node", "external"]),
          pool_id: z.string(),
          entry_node_id: z.string(),
          entry_host: z.string().trim(),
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
          if (val.mode === "external") {
            const selectedPool =
              val.pool_id && val.pool_id !== "none"
                ? pools.find((p) => String(p.id) === val.pool_id)
                : undefined
            if (!val.entry_host && !selectedPool?.default_host?.trim()) {
              ctx.addIssue({
                code: z.ZodIssueCode.custom,
                path: ["entry_host"],
                message: t("relays.validation.entryHostRequired"),
              })
            }
            if (!val.target_inbound_id) {
              ctx.addIssue({
                code: z.ZodIssueCode.custom,
                path: ["target_inbound_id"],
                message: t("relays.validation.targetInboundRequired"),
              })
            }
            return
          }
          if (!val.entry_node_id) {
            ctx.addIssue({
              code: z.ZodIssueCode.custom,
              path: ["entry_node_id"],
              message: t("relays.validation.entryNodeRequired"),
            })
          }
          if (val.target_type === "inbound") {
            if (!val.target_inbound_id) {
              ctx.addIssue({
                code: z.ZodIssueCode.custom,
                path: ["target_inbound_id"],
                message: t("relays.validation.targetInboundRequired"),
              })
            }
          } else if (!val.target_addr) {
            ctx.addIssue({
              code: z.ZodIssueCode.custom,
              path: ["target_addr"],
              message: t("relays.validation.targetAddrRequired"),
            })
          }
        }),
    [t, pools]
  )

  const form = useForm<RouteFormValues>({
    resolver: zodResolver(schema),
    defaultValues: {
      name: "",
      enabled: true,
      mode: "node",
      pool_id: "none",
      entry_node_id: "",
      entry_host: "",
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
    if (nodesQuery.isLoading || inboundsQuery.isLoading) return

    const nextKey = route
      ? `edit-${route.id}`
      : presetTarget
        ? `preset-${presetTarget.nodeId}-${presetTarget.inboundId}`
        : "new"
    if (initKeyRef.current === nextKey) return
    initKeyRef.current = nextKey

    if (route) {
      const targetInb = route.target_inbound_id
        ? allInbounds.find((i) => i.id === route.target_inbound_id)
        : undefined
      const hasAdv =
        Boolean(route.exit_node_id) ||
        Boolean(route.share_host) ||
        (route.entry_listen && route.entry_listen !== "0.0.0.0") ||
        route.network !== "tcp,udp"
      setAdvancedOpen(Boolean(hasAdv))

      form.reset({
        name: route.name || "",
        enabled: route.enabled,
        mode: route.mode || "node",
        pool_id: route.pool_id ? String(route.pool_id) : "none",
        entry_node_id: route.entry_node_id ? String(route.entry_node_id) : "",
        entry_host: route.entry_host || "",
        entry_listen: route.entry_listen || "0.0.0.0",
        entry_port: route.entry_port,
        share_host: route.share_host || "",
        network: route.network || "tcp,udp",
        target_type: route.target_inbound_id ? "inbound" : "external",
        landing_node_id: targetInb ? String(targetInb.node_id) : "",
        target_inbound_id: route.target_inbound_id ? String(route.target_inbound_id) : "",
        target_addr: route.target_addr || "",
        exit_node_id: route.exit_node_id ? String(route.exit_node_id) : "none",
        exit_inbound_id: route.exit_inbound_id ? String(route.exit_inbound_id) : "auto",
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
        mode: "node",
        pool_id: "none",
        entry_node_id: entryIdStr,
        entry_host: "",
        entry_listen: "0.0.0.0",
        entry_port: pickRandomFreePort(computeUsedPorts(entryIdStr, allInbounds, allRoutes)),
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
    const defaultLanding = nodes.find((n) => n.id !== defaultEntry?.id) ?? nodes[0]
    const defaultInbound = defaultLanding
      ? (allInbounds.find((i) => i.node_id === defaultLanding.id && i.enabled) ??
        allInbounds.find((i) => i.node_id === defaultLanding.id))
      : undefined
    const entryIdStr = defaultEntry ? String(defaultEntry.id) : ""
    setAdvancedOpen(false)
    form.reset({
      name: "",
      enabled: true,
      mode: "node",
      pool_id: pools[0] ? String(pools[0].id) : "none",
      entry_node_id: entryIdStr,
      entry_host: "",
      entry_listen: "0.0.0.0",
      entry_port: pickRandomFreePort(computeUsedPorts(entryIdStr, allInbounds, allRoutes)),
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
    route,
    presetTarget,
    nodesQuery.isLoading,
    inboundsQuery.isLoading,
    nodes,
    allInbounds,
    allRoutes,
    pools,
    form,
  ])

  const modeVal = form.watch("mode")
  const isExternal = modeVal === "external"
  const poolIdVal = form.watch("pool_id")
  const entryNodeId = form.watch("entry_node_id")
  const entryHostVal = form.watch("entry_host")
  const entryPortVal = form.watch("entry_port")
  const shareHostVal = form.watch("share_host")
  const targetType = form.watch("target_type")
  const landingNodeId = form.watch("landing_node_id")
  const targetInboundId = form.watch("target_inbound_id")
  const targetAddrVal = form.watch("target_addr")
  const exitNodeId = form.watch("exit_node_id")

  const selectedPool = useMemo(
    () =>
      poolIdVal && poolIdVal !== "none" ? pools.find((p) => String(p.id) === poolIdVal) : undefined,
    [pools, poolIdVal]
  )
  const entryNode = useMemo(
    () => nodes.find((n) => String(n.id) === entryNodeId),
    [nodes, entryNodeId]
  )
  const landingNode = useMemo(
    () => nodes.find((n) => String(n.id) === landingNodeId),
    [nodes, landingNodeId]
  )
  const landingInbounds = useMemo(
    () => allInbounds.filter((i) => String(i.node_id) === landingNodeId),
    [allInbounds, landingNodeId]
  )
  const targetInbound = useMemo(
    () => allInbounds.find((i) => String(i.id) === targetInboundId),
    [allInbounds, targetInboundId]
  )
  const exitInbounds = useMemo(() => {
    if (!exitNodeId || exitNodeId === "none") return []
    return allInbounds.filter(
      (i) => String(i.node_id) === exitNodeId && i.enabled && String(i.id) !== targetInboundId
    )
  }, [allInbounds, exitNodeId, targetInboundId])

  const needsLoopbackTunnel =
    !isExternal &&
    targetType === "inbound" &&
    Boolean(targetInbound) &&
    isLoopbackListen(targetInbound?.listen) &&
    exitNodeId !== landingNodeId

  const externalLoopbackBlocked =
    isExternal && Boolean(targetInbound) && isLoopbackListen(targetInbound?.listen)

  const multiPoolConflict = useMemo(() => {
    if (!isExternal || !targetInbound || !selectedPool) return false
    for (const rt of allRoutes) {
      if (
        rt.id !== route?.id &&
        rt.mode === "external" &&
        rt.enabled &&
        rt.target_inbound_id === targetInbound.id &&
        rt.pool_id &&
        rt.pool_id !== selectedPool.id
      ) {
        return true
      }
    }
    return false
  }, [isExternal, targetInbound, selectedPool, allRoutes, route?.id])

  const previewClientHost = isExternal
    ? shareHostVal.trim() || entryHostVal.trim() || selectedPool?.default_host?.trim() || ""
    : shareHostVal.trim() || entryNode?.host || ""

  const cloneDedicatedInboundMutation = useMutation({
    mutationFn: async () => {
      if (!targetInbound || !landingNode) throw new Error("missing target inbound")
      const usedPorts = new Set(
        allInbounds.filter((i) => i.node_id === landingNode.id).map((i) => i.port)
      )
      const freePort = pickRandomFreePort(usedPorts)
      const baseTag = (targetInbound.tag || targetInbound.name || "Relay").replace(/\s+/g, "-")
      return api.createInbound(landingNode.id, {
        name: `${targetInbound.name}-relay-${freePort}`,
        tag: `${baseTag}-Relay`,
        tags: targetInbound.tags ?? [],
        protocol: targetInbound.protocol,
        listen: "::",
        port: freePort,
        cert_id: targetInbound.cert_id,
        enabled: true,
        settings: {
          ...targetInbound.settings,
          relay_only: true,
        },
      })
    },
    onSuccess: (created) => {
      qc.invalidateQueries({ queryKey: queryKeys.allInbounds })
      qc.invalidateQueries({ queryKey: queryKeys.inbounds(created.node_id) })
      form.setValue("target_inbound_id", String(created.id), { shouldValidate: true })
      toast.success(t("relays.routeForm.cloneSuccess", { name: created.name, port: created.port }))
    },
    onError: (err: Error) => toast.error(err.message),
  })

  const autoPreviewName = useMemo(() => {
    const entryLabel = isExternal
      ? selectedPool?.name ||
        entryHostVal.trim() ||
        selectedPool?.default_host ||
        t("relays.routeForm.previewExternal")
      : entryNode?.name || t("relays.routeForm.previewEntry")
    if (isExternal || targetType === "inbound") {
      if (landingNode && targetInbound) {
        const suffix = targetInbound.tag || PROTOCOL_LABELS[targetInbound.protocol]
        return `${entryLabel} → ${landingNode.name} · ${suffix}`
      }
      return ""
    }
    if (targetAddrVal.trim()) {
      return `${entryLabel} → ${targetAddrVal.trim()}`
    }
    return ""
  }, [
    isExternal,
    selectedPool,
    entryHostVal,
    entryNode,
    landingNode,
    targetInbound,
    targetType,
    targetAddrVal,
    t,
  ])

  const mutation = useMutation({
    mutationFn: (values: RouteFormValues) => {
      const ext = values.mode === "external"
      const payload: RelayRouteInput = {
        name: values.name.trim(),
        enabled: values.enabled,
        mode: values.mode,
        pool_id: ext && values.pool_id && values.pool_id !== "none" ? Number(values.pool_id) : null,
        entry_node_id: !ext && values.entry_node_id ? Number(values.entry_node_id) : null,
        entry_host: ext ? values.entry_host.trim() : "",
        entry_listen: values.entry_listen.trim() || "0.0.0.0",
        entry_port: Number(values.entry_port),
        share_host: values.share_host.trim(),
        network: values.network,
        target_inbound_id:
          (ext || values.target_type === "inbound") && values.target_inbound_id
            ? Number(values.target_inbound_id)
            : null,
        target_addr: !ext && values.target_type === "external" ? values.target_addr.trim() : "",
        exit_node_id:
          !ext && values.exit_node_id && values.exit_node_id !== "none"
            ? Number(values.exit_node_id)
            : null,
        exit_inbound_id:
          !ext &&
          values.exit_node_id &&
          values.exit_node_id !== "none" &&
          values.exit_inbound_id &&
          values.exit_inbound_id !== "auto"
            ? Number(values.exit_inbound_id)
            : null,
      }
      return isEdit && route
        ? api.updateRelayRoute(route.id, payload)
        : api.createRelayRoute(payload)
    },
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: queryKeys.relayRoutes })
      qc.invalidateQueries({ queryKey: queryKeys.relayPools })
      qc.invalidateQueries({ queryKey: queryKeys.nodes })
      toast.success(isEdit ? t("relays.routes.toastUpdated") : t("relays.routes.toastCreated"))
      onOpenChange(false)
    },
    onError: (err: Error) => toast.error(err.message),
  })

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="flex h-[min(640px,88vh)] flex-col gap-0 overflow-hidden p-0 sm:max-w-xl">
        <DialogHeader className="shrink-0 border-b border-border px-6 pt-5 pb-4">
          <DialogTitle className="flex items-center gap-2">
            <Waypoints className="size-4 text-muted-foreground" />
            {isEdit ? t("relays.routeForm.editTitle") : t("relays.routeForm.createTitle")}
          </DialogTitle>
        </DialogHeader>

        <Form {...form}>
          <form
            id="relay-route-form"
            onSubmit={form.handleSubmit((v) => mutation.mutate(v))}
            className="flex min-h-0 flex-1 flex-col"
          >
            {/* Fixed Route Mode Bar */}
            <div className="shrink-0 border-b border-border bg-muted/20 px-6 py-3">
              <FormField
                control={form.control}
                name="mode"
                render={({ field }) => (
                  <FormItem>
                    <Tabs
                      value={field.value}
                      onValueChange={(v) => {
                        const next = (v as RelayRouteMode) || "node"
                        field.onChange(next)
                        if (next === "external") {
                          form.setValue("target_type", "inbound")
                          form.setValue("exit_node_id", "none")
                          if (!form.getValues("landing_node_id") && nodes[0]) {
                            const nid = String(nodes[0].id)
                            form.setValue("landing_node_id", nid)
                            const firstInb = allInbounds.find((i) => String(i.node_id) === nid)
                            if (firstInb) form.setValue("target_inbound_id", String(firstInb.id))
                          }
                        }
                      }}
                    >
                      <TabsList className="grid w-full grid-cols-2">
                        <TabsTrigger value="node" className="gap-1.5 text-xs">
                          <Server className="size-3.5" />
                          {t("relays.modeNode")}
                        </TabsTrigger>
                        <TabsTrigger value="external" className="gap-1.5 text-xs">
                          <Globe className="size-3.5" />
                          {t("relays.modeExternal")}
                        </TabsTrigger>
                      </TabsList>
                    </Tabs>
                  </FormItem>
                )}
              />
            </div>

            <div className="min-h-0 flex-1 space-y-4 overflow-y-auto px-6 py-4">
              {/* Compact Route Preview */}
              <div className="rounded-lg border border-border bg-muted/40 px-3.5 py-2.5 text-xs">
                <div className="flex flex-wrap items-center gap-1.5 font-medium text-foreground">
                  <span className="truncate">
                    {isExternal
                      ? entryHostVal.trim() ||
                        selectedPool?.default_host ||
                        t("relays.routeForm.previewExternal")
                      : entryNode?.name || t("relays.routeForm.previewEntry")}
                    :{entryPortVal || "?"}
                  </span>
                  <ArrowRight className="size-3.5 shrink-0 text-muted-foreground" />
                  <span className="truncate text-muted-foreground">
                    {isExternal || targetType === "inbound"
                      ? landingNode && targetInbound
                        ? `${landingNode.name} · ${targetInbound.name}`
                        : t("relays.routeForm.previewTarget")
                      : targetAddrVal.trim() || t("relays.routeForm.previewTarget")}
                  </span>
                </div>
                {previewClientHost && (
                  <div className="mt-1 font-mono text-[11px] text-muted-foreground">
                    {previewClientHost}:{entryPortVal}
                  </div>
                )}
              </div>

              {isExternal ? (
                <>
                  <FormField
                    control={form.control}
                    name="pool_id"
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel>{t("relays.routeForm.pool")}</FormLabel>
                        <Select value={field.value} onValueChange={field.onChange}>
                          <FormControl>
                            <SelectTrigger className="w-full">
                              <SelectValue />
                            </SelectTrigger>
                          </FormControl>
                          <SelectContent>
                            <SelectItem value="none">{t("relays.routeForm.poolNone")}</SelectItem>
                            {pools.map((p) => (
                              <SelectItem key={p.id} value={String(p.id)}>
                                {p.name}
                                {p.default_host ? ` (${p.default_host})` : ""}
                              </SelectItem>
                            ))}
                          </SelectContent>
                        </Select>
                        <FormDescription>{t("relays.routeForm.poolDesc")}</FormDescription>
                        <FormMessage />
                      </FormItem>
                    )}
                  />

                  <div className="grid gap-3 sm:grid-cols-3">
                    <FormField
                      control={form.control}
                      name="entry_host"
                      render={({ field }) => (
                        <FormItem className="sm:col-span-2">
                          <FormLabel>{t("relays.routeForm.entryHost")}</FormLabel>
                          <FormControl>
                            <Input
                              placeholder={
                                selectedPool?.default_host ||
                                t("relays.routeForm.entryHostPlaceholder")
                              }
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
                      name="entry_port"
                      render={({ field }) => (
                        <FormItem>
                          <FormLabel>{t("relays.routeForm.entryPort")}</FormLabel>
                          <FormControl>
                            <Input
                              type="number"
                              min={1}
                              max={65535}
                              className="font-mono tabular-nums"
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
                <div className="grid gap-3 sm:grid-cols-3">
                  <FormField
                    control={form.control}
                    name="entry_node_id"
                    render={({ field }) => (
                      <FormItem className="sm:col-span-2">
                        <FormLabel>{t("relays.routeForm.entryNode")}</FormLabel>
                        <Select
                          value={field.value}
                          onValueChange={(nextId) => {
                            field.onChange(nextId)
                            if (nextId && !isEdit) {
                              const nextPort = pickRandomFreePort(
                                computeUsedPorts(nextId, allInbounds, allRoutes, route?.id)
                              )
                              form.setValue("entry_port", nextPort)
                            }
                          }}
                        >
                          <FormControl>
                            <SelectTrigger className="w-full">
                              <SelectValue placeholder={t("relays.routeForm.selectNode")} />
                            </SelectTrigger>
                          </FormControl>
                          <SelectContent>
                            {nodes.map((n) => (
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
                    name="entry_port"
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel>{t("relays.routeForm.entryPort")}</FormLabel>
                        <div className="flex gap-1.5">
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
                                  className="shrink-0"
                                  aria-label={t("relays.routeForm.randomPortAria")}
                                  onClick={() => {
                                    const free = pickRandomFreePort(
                                      computeUsedPorts(
                                        entryNodeId,
                                        allInbounds,
                                        allRoutes,
                                        route?.id
                                      )
                                    )
                                    form.setValue("entry_port", free, { shouldValidate: true })
                                  }}
                                >
                                  <Dices className="size-4" />
                                </Button>
                              }
                            />
                            <TooltipContent>
                              {t("relays.routeForm.randomPortTooltip")}
                            </TooltipContent>
                          </Tooltip>
                        </div>
                        <FormMessage />
                      </FormItem>
                    )}
                  />
                </div>
              )}

              {/* Forward Target */}
              <div className="space-y-3 rounded-lg border border-border p-3.5">
                <div className="flex items-center justify-between gap-2">
                  <span className="text-xs font-medium text-foreground">
                    {t("relays.routeForm.targetSection")}
                  </span>
                  {!isExternal && (
                    <Tabs
                      value={targetType}
                      onValueChange={(v) =>
                        form.setValue("target_type", v as "inbound" | "external")
                      }
                    >
                      <TabsList className="h-7 p-0.5">
                        <TabsTrigger value="inbound" className="h-6 px-2.5 text-xs">
                          {t("relays.routeForm.targetInboundTab")}
                        </TabsTrigger>
                        <TabsTrigger value="external" className="h-6 px-2.5 text-xs">
                          {t("relays.routeForm.targetExternalTab")}
                        </TabsTrigger>
                      </TabsList>
                    </Tabs>
                  )}
                </div>

                {isExternal || targetType === "inbound" ? (
                  <div className="grid gap-3 sm:grid-cols-2">
                    <FormField
                      control={form.control}
                      name="landing_node_id"
                      render={({ field }) => (
                        <FormItem>
                          <FormLabel>{t("relays.routeForm.landingNode")}</FormLabel>
                          <Select
                            value={field.value}
                            onValueChange={(nid) => {
                              field.onChange(nid)
                              const firstInb = allInbounds.find((i) => String(i.node_id) === nid)
                              form.setValue(
                                "target_inbound_id",
                                firstInb ? String(firstInb.id) : ""
                              )
                            }}
                          >
                            <FormControl>
                              <SelectTrigger className="w-full">
                                <SelectValue placeholder={t("relays.routeForm.selectNode")} />
                              </SelectTrigger>
                            </FormControl>
                            <SelectContent>
                              {nodes
                                .filter((n) => isExternal || String(n.id) !== entryNodeId)
                                .map((n) => (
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
                          <FormLabel>{t("relays.routeForm.landingInbound")}</FormLabel>
                          <Select value={field.value} onValueChange={field.onChange}>
                            <FormControl>
                              <SelectTrigger className="w-full">
                                <SelectValue placeholder={t("relays.routeForm.selectInbound")} />
                              </SelectTrigger>
                            </FormControl>
                            <SelectContent>
                              {landingInbounds.map((inb) => (
                                <SelectItem key={inb.id} value={String(inb.id)}>
                                  {inb.name} (:{inb.port})
                                </SelectItem>
                              ))}
                            </SelectContent>
                          </Select>
                          <FormMessage />
                        </FormItem>
                      )}
                    />
                  </div>
                ) : (
                  <FormField
                    control={form.control}
                    name="target_addr"
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel>{t("relays.routeForm.targetAddr")}</FormLabel>
                        <FormControl>
                          <Input
                            placeholder="1.2.3.4:443"
                            className="font-mono text-xs"
                            {...field}
                          />
                        </FormControl>
                        <FormMessage />
                      </FormItem>
                    )}
                  />
                )}

                {needsLoopbackTunnel && (
                  <div className="flex flex-wrap items-center justify-between gap-2 rounded-md border border-warning/40 bg-warning/10 px-3 py-2 text-xs text-warning-foreground">
                    <div className="flex items-center gap-2">
                      <AlertTriangle className="size-4 shrink-0 text-warning" />
                      <span>{t("relays.routeForm.loopbackWarning")}</span>
                    </div>
                    <Button
                      type="button"
                      size="sm"
                      variant="outline"
                      className="h-7 text-xs"
                      onClick={() => {
                        form.setValue("exit_node_id", landingNodeId)
                        form.setValue("exit_inbound_id", "auto")
                        setAdvancedOpen(true)
                      }}
                    >
                      {t("relays.routeForm.loopbackQuickFix")}
                    </Button>
                  </div>
                )}

                {externalLoopbackBlocked && (
                  <div className="flex items-center gap-2 rounded-md border border-destructive/40 bg-destructive/10 px-3 py-2 text-xs text-destructive">
                    <AlertTriangle className="size-4 shrink-0" />
                    <span>{t("relays.routeForm.externalLoopbackWarning")}</span>
                  </div>
                )}

                {multiPoolConflict && (
                  <div className="flex items-center gap-2 rounded-md border border-warning/40 bg-warning/10 px-3 py-2 text-xs text-warning-foreground">
                    <AlertTriangle className="size-4 shrink-0 text-warning" />
                    <span>{t("relays.routeForm.multiPoolConflict")}</span>
                  </div>
                )}

                {isExternal && targetInbound && !targetInbound.settings?.relay_only && (
                  <div className="flex flex-wrap items-center justify-between gap-2 rounded-md border border-border bg-muted/40 px-3 py-2 text-xs text-muted-foreground">
                    <span>{t("relays.routeForm.sharedInboundHint")}</span>
                    <Button
                      type="button"
                      size="sm"
                      variant="secondary"
                      className="h-7 gap-1 text-xs"
                      disabled={cloneDedicatedInboundMutation.isPending}
                      onClick={() => cloneDedicatedInboundMutation.mutate()}
                    >
                      <CopyPlus className="size-3.5" />
                      {t("relays.routeForm.cloneDedicatedBtn")}
                    </Button>
                  </div>
                )}
              </div>

              <FormField
                control={form.control}
                name="name"
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t("relays.routeForm.name")}</FormLabel>
                    <FormControl>
                      <Input
                        placeholder={autoPreviewName || t("relays.routeForm.namePlaceholder")}
                        {...field}
                      />
                    </FormControl>
                    <FormMessage />
                  </FormItem>
                )}
              />

              {/* Advanced Options */}
              {!isExternal ? (
                <div className="rounded-lg border border-border">
                  <button
                    type="button"
                    onClick={() => setAdvancedOpen((v) => !v)}
                    className="flex w-full items-center justify-between px-3.5 py-2.5 text-left text-xs font-medium text-foreground transition-colors hover:bg-muted/40"
                  >
                    <span className="flex items-center gap-1.5">
                      {advancedOpen ? (
                        <ChevronDown className="size-3.5 text-muted-foreground" />
                      ) : (
                        <ChevronRight className="size-3.5 text-muted-foreground" />
                      )}
                      {t("relays.routeForm.advancedToggle")}
                    </span>
                  </button>

                  {advancedOpen && (
                    <div className="space-y-3 border-t border-border px-3.5 py-3">
                      <div className="grid gap-3 sm:grid-cols-2">
                        <FormField
                          control={form.control}
                          name="exit_node_id"
                          render={({ field }) => (
                            <FormItem>
                              <FormLabel>{t("relays.routeForm.exitNode")}</FormLabel>
                              <Select
                                value={field.value}
                                onValueChange={(v) => {
                                  field.onChange(v)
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
                                    {t("relays.routeForm.exitNodeDirect")}
                                  </SelectItem>
                                  {nodes
                                    .filter((n) => String(n.id) !== entryNodeId)
                                    .map((n) => (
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

                        {exitNodeId && exitNodeId !== "none" && (
                          <FormField
                            control={form.control}
                            name="exit_inbound_id"
                            render={({ field }) => (
                              <FormItem>
                                <FormLabel>{t("relays.routeForm.exitInbound")}</FormLabel>
                                <Select value={field.value} onValueChange={field.onChange}>
                                  <FormControl>
                                    <SelectTrigger className="w-full">
                                      <SelectValue />
                                    </SelectTrigger>
                                  </FormControl>
                                  <SelectContent>
                                    <SelectItem value="auto">
                                      {t("relays.routeForm.exitInboundAuto")}
                                    </SelectItem>
                                    {exitInbounds.map((inb) => (
                                      <SelectItem key={inb.id} value={String(inb.id)}>
                                        {inb.name} (:{inb.port})
                                      </SelectItem>
                                    ))}
                                  </SelectContent>
                                </Select>
                                <FormMessage />
                              </FormItem>
                            )}
                          />
                        )}
                      </div>

                      <div className="grid gap-3 sm:grid-cols-3">
                        <FormField
                          control={form.control}
                          name="share_host"
                          render={({ field }) => (
                            <FormItem className="sm:col-span-2">
                              <FormLabel>{t("relays.routeForm.shareHost")}</FormLabel>
                              <FormControl>
                                <Input
                                  placeholder="ddns.example.com"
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
                              <FormLabel>{t("relays.routeForm.network")}</FormLabel>
                              <Select value={field.value} onValueChange={field.onChange}>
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
                        name="entry_listen"
                        render={({ field }) => (
                          <FormItem>
                            <FormLabel>{t("relays.routeForm.entryListen")}</FormLabel>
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
                    </div>
                  )}
                </div>
              ) : (
                <FormField
                  control={form.control}
                  name="share_host"
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t("relays.routeForm.shareHost")}</FormLabel>
                      <FormControl>
                        <Input
                          placeholder="ddns.example.com"
                          className="font-mono text-xs"
                          {...field}
                        />
                      </FormControl>
                      <FormMessage />
                    </FormItem>
                  )}
                />
              )}

              <FormField
                control={form.control}
                name="enabled"
                render={({ field }) => (
                  <FormItem className="flex items-center justify-between rounded-lg border border-border px-3.5 py-2.5">
                    <FormLabel className="cursor-pointer font-normal">
                      {t("relays.routeForm.enabled")}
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
              <Button
                type="submit"
                disabled={mutation.isPending || Boolean(externalLoopbackBlocked)}
              >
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
