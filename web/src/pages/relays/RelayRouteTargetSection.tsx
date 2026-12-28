import { useMutation, useQueryClient } from "@tanstack/react-query"
import { AlertTriangle, CopyPlus, Info } from "lucide-react"
import { useMemo } from "react"
import { type UseFormReturn, useWatch } from "react-hook-form"
import { useTranslation } from "react-i18next"
import { toast } from "sonner"
import { Button } from "@/components/ui/button"
import { FormControl, FormField, FormItem, FormLabel, FormMessage } from "@/components/ui/form"
import { Input } from "@/components/ui/input"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { api, queryKeys } from "@/lib/api"
import type { Inbound, Node, RelayPool, RelayRoute, RelayRouteMode } from "@/lib/types"
import {
  isLoopbackListen,
  pickRandomFreePort,
  type RouteFormValues,
  UDP_LANDING_PROTOCOLS,
} from "./relayRouteSchema"

export function RelayRouteTargetSection({
  form,
  mode,
  routeId,
  nodes,
  allInbounds,
  pools,
  allRoutes,
  onOpenAdvanced,
}: {
  form: UseFormReturn<RouteFormValues>
  mode: RelayRouteMode
  routeId?: number
  nodes: Node[]
  allInbounds: Inbound[]
  pools: RelayPool[]
  allRoutes: RelayRoute[]
  onOpenAdvanced: () => void
}) {
  const { t } = useTranslation()
  const qc = useQueryClient()

  const isExternal = mode === "external"
  const isChain = mode === "chain"

  const [
    targetType = "inbound",
    entryNodeId = "",
    landingNodeId = "",
    targetInboundId = "",
    exitNodeId = "none",
    poolIdVal = "none",
  ] = useWatch({
    control: form.control,
    name: [
      "target_type",
      "entry_node_id",
      "landing_node_id",
      "target_inbound_id",
      "exit_node_id",
      "pool_id",
    ],
  })

  const selectedPool = useMemo(
    () =>
      poolIdVal && poolIdVal !== "none" ? pools.find((p) => String(p.id) === poolIdVal) : undefined,
    [pools, poolIdVal]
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

  const needsLoopbackTunnel =
    !isExternal &&
    !isChain &&
    targetType === "inbound" &&
    Boolean(targetInbound) &&
    isLoopbackListen(targetInbound?.listen) &&
    exitNodeId !== landingNodeId

  const externalLoopbackBlocked =
    (isExternal || isChain) && Boolean(targetInbound) && isLoopbackListen(targetInbound?.listen)

  const chainUdpHint =
    isChain &&
    Boolean(targetInbound) &&
    (UDP_LANDING_PROTOCOLS.has(targetInbound?.protocol ?? "") ||
      (targetInbound?.protocol === "naive" &&
        targetInbound?.settings?.security !== "none" &&
        (targetInbound?.settings?.naive_network === "udp" ||
          (targetInbound?.settings?.naive_network !== "tcp" &&
            targetInbound?.settings?.naive_protocol === "quic"))))

  const multiPoolConflict = useMemo(() => {
    if ((!isExternal && !isChain) || !targetInbound || !selectedPool) return false
    for (const rt of allRoutes) {
      if (
        rt.id !== routeId &&
        (rt.mode === "external" || rt.mode === "chain") &&
        rt.enabled &&
        rt.target_inbound_id === targetInbound.id &&
        rt.pool_id &&
        rt.pool_id !== selectedPool.id
      ) {
        return true
      }
    }
    return false
  }, [isExternal, isChain, targetInbound, selectedPool, allRoutes, routeId])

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

  return (
    <div className="space-y-3 rounded-lg border border-border p-3.5">
      <div className="flex items-center justify-between gap-2">
        <span className="text-xs font-medium text-foreground">
          {t("relays.routeForm.targetSection")}
        </span>
        {!isExternal && !isChain && (
          <Tabs
            value={targetType}
            onValueChange={(v) => form.setValue("target_type", v as "inbound" | "external")}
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

      {isExternal || isChain || targetType === "inbound" ? (
        <div className="grid items-start gap-3 sm:grid-cols-2">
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
                    form.setValue("target_inbound_id", firstInb ? String(firstInb.id) : "")
                  }}
                >
                  <FormControl>
                    <SelectTrigger className="w-full">
                      <SelectValue placeholder={t("relays.routeForm.selectNode")} />
                    </SelectTrigger>
                  </FormControl>
                  <SelectContent>
                    {nodes
                      .filter((n) => isExternal || isChain || String(n.id) !== entryNodeId)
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
                <Input placeholder="1.2.3.4:443" className="font-mono text-xs" {...field} />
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
              onOpenAdvanced()
            }}
          >
            {t("relays.routeForm.loopbackQuickFix")}
          </Button>
        </div>
      )}

      {externalLoopbackBlocked && (
        <div className="flex items-center gap-2 rounded-md border border-destructive/40 bg-destructive/10 px-3 py-2 text-xs text-destructive">
          <AlertTriangle className="size-4 shrink-0" />
          <span>
            {isChain
              ? t("relays.routeForm.chainLoopbackWarning")
              : t("relays.routeForm.externalLoopbackWarning")}
          </span>
        </div>
      )}

      {chainUdpHint && (
        <div className="flex items-center gap-2 rounded-md border border-border bg-muted/40 px-3 py-2 text-xs text-muted-foreground">
          <Info className="size-4 shrink-0" />
          <span>{t("relays.routeForm.chainUdpHint")}</span>
        </div>
      )}

      {multiPoolConflict && (
        <div className="flex items-center gap-2 rounded-md border border-warning/40 bg-warning/10 px-3 py-2 text-xs text-warning-foreground">
          <AlertTriangle className="size-4 shrink-0 text-warning" />
          <span>{t("relays.routeForm.multiPoolConflict")}</span>
        </div>
      )}

      {(isExternal || isChain) && targetInbound && !targetInbound.settings?.relay_only && (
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
  )
}
