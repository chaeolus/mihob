import { ArrowRight, Loader2 } from "lucide-react"
import { useMemo } from "react"
import { type Control, useWatch } from "react-hook-form"
import { useTranslation } from "react-i18next"
import { Button } from "@/components/ui/button"
import { FormControl, FormField, FormItem, FormLabel, FormMessage } from "@/components/ui/form"
import { Input } from "@/components/ui/input"
import {
  type Inbound,
  type Node,
  PROTOCOL_LABELS,
  type RelayPool,
  type RelayProvider,
} from "@/lib/types"
import {
  countMatchedChainProxies,
  isLoopbackListen,
  type RouteFormValues,
} from "./relayRouteSchema"

export function RelayRoutePreview({
  control,
  nodes,
  allInbounds,
  pools,
  providers,
}: {
  control: Control<RouteFormValues>
  nodes: Node[]
  allInbounds: Inbound[]
  pools: RelayPool[]
  providers: RelayProvider[]
}) {
  const { t } = useTranslation()
  const [
    modeVal = "node",
    providerIdVal = "",
    chainProxiesVal = [],
    chainFilterVal = "",
    chainStrategyVal = "url-test",
    poolIdVal = "none",
    entryHostVal = "",
    entryPortVal = 0,
    shareHostVal = "",
    entryNodeId = "",
    targetType = "inbound",
    landingNodeId = "",
    targetInboundId = "",
    targetAddrVal = "",
  ] = useWatch({
    control,
    name: [
      "mode",
      "provider_id",
      "chain_proxies",
      "chain_filter",
      "chain_strategy",
      "pool_id",
      "entry_host",
      "entry_port",
      "share_host",
      "entry_node_id",
      "target_type",
      "landing_node_id",
      "target_inbound_id",
      "target_addr",
    ],
  })

  const isExternal = modeVal === "external"
  const isChain = modeVal === "chain"

  const selectedPool = useMemo(
    () =>
      poolIdVal && poolIdVal !== "none" ? pools.find((p) => String(p.id) === poolIdVal) : undefined,
    [pools, poolIdVal]
  )
  const selectedProvider = useMemo(
    () => (providerIdVal ? providers.find((p) => String(p.id) === providerIdVal) : undefined),
    [providers, providerIdVal]
  )
  const entryNode = useMemo(
    () => nodes.find((n) => String(n.id) === entryNodeId),
    [nodes, entryNodeId]
  )
  const landingNode = useMemo(
    () => nodes.find((n) => String(n.id) === landingNodeId),
    [nodes, landingNodeId]
  )
  const targetInbound = useMemo(
    () => allInbounds.find((i) => String(i.id) === targetInboundId),
    [allInbounds, targetInboundId]
  )

  const { matchedChainCount } = useMemo(
    () =>
      countMatchedChainProxies(selectedProvider, chainFilterVal, chainProxiesVal, chainStrategyVal),
    [selectedProvider, chainFilterVal, chainProxiesVal, chainStrategyVal]
  )

  const previewClientHost = isChain
    ? ""
    : isExternal
      ? shareHostVal.trim() || entryHostVal.trim() || selectedPool?.default_host?.trim() || ""
      : shareHostVal.trim() || entryNode?.host || ""

  return (
    <div className="rounded-lg border border-border bg-muted/40 px-3.5 py-2.5 text-xs">
      <div className="flex flex-wrap items-center gap-1.5 font-medium text-foreground">
        <span className="truncate">
          {isChain
            ? `${selectedProvider?.name || t("relays.routeForm.previewChain")} (${matchedChainCount})`
            : isExternal
              ? `${entryHostVal.trim() || selectedPool?.default_host || t("relays.routeForm.previewExternal")}:${entryPortVal || "?"}`
              : `${entryNode?.name || t("relays.routeForm.previewEntry")}:${entryPortVal || "?"}`}
        </span>
        <ArrowRight className="size-3.5 shrink-0 text-muted-foreground" />
        <span className="truncate text-muted-foreground">
          {isChain || isExternal || targetType === "inbound"
            ? landingNode && targetInbound
              ? `${landingNode.name} · ${targetInbound.name}`
              : t("relays.routeForm.previewTarget")
            : targetAddrVal.trim() || t("relays.routeForm.previewTarget")}
        </span>
      </div>
      {isChain && (
        <div className="mt-1 flex flex-wrap items-center gap-1.5 text-[11px] text-muted-foreground">
          <span>{t(`relays.chainStrategies.${chainStrategyVal}`)}</span>
          <span>·</span>
          <span className="tabular-nums">
            {t("relays.routeForm.matchedNodes", { count: matchedChainCount })}
          </span>
        </div>
      )}
      {previewClientHost && (
        <div className="mt-1 font-mono text-[11px] text-muted-foreground">
          {previewClientHost}:{entryPortVal}
        </div>
      )}
    </div>
  )
}

export function RelayRouteNameField({
  control,
  nodes,
  allInbounds,
  pools,
  providers,
}: {
  control: Control<RouteFormValues>
  nodes: Node[]
  allInbounds: Inbound[]
  pools: RelayPool[]
  providers: RelayProvider[]
}) {
  const { t } = useTranslation()
  const [
    modeVal = "node",
    providerIdVal = "",
    poolIdVal = "none",
    entryHostVal = "",
    entryNodeId = "",
    landingNodeId = "",
    targetInboundId = "",
    targetType = "inbound",
    targetAddrVal = "",
  ] = useWatch({
    control,
    name: [
      "mode",
      "provider_id",
      "pool_id",
      "entry_host",
      "entry_node_id",
      "landing_node_id",
      "target_inbound_id",
      "target_type",
      "target_addr",
    ],
  })

  const isExternal = modeVal === "external"
  const isChain = modeVal === "chain"

  const autoPreviewName = useMemo(() => {
    const selectedPool =
      poolIdVal && poolIdVal !== "none" ? pools.find((p) => String(p.id) === poolIdVal) : undefined
    const selectedProvider = providerIdVal
      ? providers.find((p) => String(p.id) === providerIdVal)
      : undefined
    const entryNode = nodes.find((n) => String(n.id) === entryNodeId)
    const landingNode = nodes.find((n) => String(n.id) === landingNodeId)
    const targetInbound = allInbounds.find((i) => String(i.id) === targetInboundId)

    const entryLabel = isChain
      ? selectedProvider?.name || t("relays.routeForm.previewChain")
      : isExternal
        ? selectedPool?.name ||
          entryHostVal.trim() ||
          selectedPool?.default_host ||
          t("relays.routeForm.previewExternal")
        : entryNode?.name || t("relays.routeForm.previewEntry")
    if (isChain || isExternal || targetType === "inbound") {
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
    isChain,
    isExternal,
    providers,
    providerIdVal,
    pools,
    poolIdVal,
    entryHostVal,
    nodes,
    entryNodeId,
    landingNodeId,
    allInbounds,
    targetInboundId,
    targetType,
    targetAddrVal,
    t,
  ])

  return (
    <FormField
      control={control}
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
  )
}

export function RelayRouteSubmitButton({
  control,
  allInbounds,
  isPending,
  isEdit,
}: {
  control: Control<RouteFormValues>
  allInbounds: Inbound[]
  isPending: boolean
  isEdit: boolean
}) {
  const { t } = useTranslation()
  const [modeVal = "node", targetInboundId = ""] = useWatch({
    control,
    name: ["mode", "target_inbound_id"],
  })

  const isExternalOrChain = modeVal === "external" || modeVal === "chain"
  const targetInbound = targetInboundId
    ? allInbounds.find((i) => String(i.id) === targetInboundId)
    : undefined
  const externalLoopbackBlocked =
    isExternalOrChain && Boolean(targetInbound) && isLoopbackListen(targetInbound?.listen)

  return (
    <Button type="submit" disabled={isPending || externalLoopbackBlocked}>
      {isPending && <Loader2 className="mr-1.5 size-4 animate-spin" />}
      {isEdit ? t("common.save") : t("common.create")}
    </Button>
  )
}
