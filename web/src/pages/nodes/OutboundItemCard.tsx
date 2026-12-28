import { Activity, ChevronDown, ChevronUp, Loader2, Trash2 } from "lucide-react"
import { useId, useState } from "react"
import { useTranslation } from "react-i18next"
import { FormSwitchCard, PasswordInput } from "@/components/common/FormControls"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { Switch } from "@/components/ui/switch"
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip"
import type {
  ChainStrategy,
  Inbound,
  Node,
  NodeOutbound,
  OutboundIPVersion,
  OutboundType,
  ProxyDelayResult,
  RelayProvider,
} from "@/lib/types"
import { OutboundCustomFields } from "./OutboundCustomFields"
import { type OutboundItemMeta, OutboundTunnelFields } from "./OutboundTunnelFields"
import { OUTBOUND_TYPES, summarizeOutbound } from "./outboundDefaults"

const DIALER_NONE = "__none__"
const DIALER_CUSTOM = "__custom__"

export interface DialerCandidate {
  name: string
  type: OutboundType
  enabled: boolean
  cyclic: boolean
}

export function OutboundItemCard({
  item,
  meta,
  delayResult,
  canProbe = false,
  isProbing = false,
  onProbe,
  isExpanded,
  availableNodes,
  inbounds,
  providers = [],
  dialerCandidates,
  canRegisterViaAgent,
  registerSource,
  isRegistering,
  isKeygenPending,
  onToggleExpand,
  onRemove,
  onPatch,
  onRename,
  onChangeType,
  onRememberAddr,
  onChangeRegisterSource,
  onRegisterWARP,
  onKeygen,
}: {
  item: NodeOutbound
  meta?: OutboundItemMeta
  delayResult?: ProxyDelayResult
  canProbe?: boolean
  isProbing?: boolean
  onProbe?: () => void
  isExpanded: boolean
  availableNodes: Node[]
  inbounds: Inbound[]
  providers?: RelayProvider[]
  dialerCandidates: DialerCandidate[]
  canRegisterViaAgent: boolean
  registerSource: "agent" | "hub"
  isRegistering: boolean
  isKeygenPending: boolean
  onToggleExpand: () => void
  onRemove: () => void
  onPatch: (patch: Partial<NodeOutbound>) => void
  onRename: (nextName: string) => void
  onChangeType: (nextType: OutboundType) => void
  onRememberAddr: (ip?: string, ipv6?: string) => void
  onChangeRegisterSource: (source: "agent" | "hub") => void
  onRegisterWARP: (opts: {
    protocol: "wireguard" | "masque"
    license?: string
    jwt?: string
    source: "agent" | "hub"
  }) => void
  onKeygen: (type: "wireguard" | "masque") => void
}) {
  const { t } = useTranslation()
  const baseId = useId()
  const typeLabel = (type: OutboundType) => t(`nodes.form.outbound.types.${type}`)

  const currentDialer = (item.dialer_proxy ?? "").trim()
  const isKnownCandidate = dialerCandidates.some((c) => c.name === currentDialer)
  const [customDialerMode, setCustomDialerMode] = useState(
    () => Boolean(currentDialer) && !isKnownCandidate
  )
  const showCustomDialerInput = customDialerMode || (Boolean(currentDialer) && !isKnownCandidate)
  const dialerSelectValue = showCustomDialerInput ? DIALER_CUSTOM : currentDialer || DIALER_NONE

  const isTunnelType = item.type === "wireguard" || item.type === "masque"
  const targetNodeObj =
    item.type === "mihob-node"
      ? availableNodes.find((n) => String(n.id) === item.node_ref || n.name === item.node_ref)
      : undefined
  const targetInbounds = targetNodeObj
    ? inbounds.filter(
        (inb) =>
          inb.node_id === targetNodeObj.id &&
          inb.enabled &&
          (!(inb.listen === "127.0.0.1" || inb.listen === "::1" || inb.listen === "localhost") ||
            Boolean(inb.settings?.client_server?.trim()))
      )
    : []
  const targetInboundObj =
    item.type === "mihob-node" && item.inbound_ref
      ? targetInbounds.find(
          (inb) => String(inb.id) === item.inbound_ref || inb.name === item.inbound_ref
        )
      : undefined
  const selectedNodeValue = targetNodeObj ? String(targetNodeObj.id) : item.node_ref || ""
  const selectedInboundValue = targetInboundObj
    ? String(targetInboundObj.id)
    : item.inbound_ref || "auto"
  const selectedProviderObj =
    item.type === "relay-provider" && item.provider_id
      ? providers.find((p) => p.id === item.provider_id)
      : undefined

  return (
    <div className="rounded-md border border-border bg-card">
      <div className="flex items-center justify-between gap-2 px-3 py-2.5">
        <div className="flex min-w-0 items-center gap-2.5">
          <Switch
            checked={item.enabled}
            onCheckedChange={(checked) => onPatch({ enabled: checked })}
            aria-label={t("nodes.form.outbound.toggleAria")}
          />
          <button
            type="button"
            aria-expanded={isExpanded}
            onClick={onToggleExpand}
            className="flex min-w-0 items-center gap-2 rounded-sm text-left focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-2"
          >
            <span className="truncate font-mono text-xs font-semibold text-foreground">
              {item.name || t("nodes.form.outbound.unnamed")}
            </span>
            <Badge variant="secondary" className="shrink-0 text-xs">
              {typeLabel(item.type)}
            </Badge>
            {currentDialer && (
              <Badge
                variant="outline"
                className="shrink-0 font-mono text-[11px] text-muted-foreground"
              >
                via {currentDialer}
              </Badge>
            )}
            {item.ip_version && item.ip_version !== "dual" && (
              <Badge variant="outline" className="shrink-0 font-mono text-xs">
                {item.ip_version}
              </Badge>
            )}
            <span className="hidden truncate font-mono text-xs text-muted-foreground sm:inline">
              {summarizeOutbound(item, t("nodes.form.outbound.unconfigured"), {
                nodes: availableNodes,
                inbounds,
                providers,
              })}
            </span>
          </button>
        </div>
        <div className="flex shrink-0 items-center gap-0.5">
          {delayResult &&
            (delayResult.delay > 0 ? (
              <Badge
                variant="secondary"
                className={
                  delayResult.delay < 150
                    ? "bg-success/15 font-mono text-[11px] font-normal text-success tabular-nums"
                    : delayResult.delay < 400
                      ? "bg-warning/15 font-mono text-[11px] font-normal text-warning tabular-nums"
                      : "bg-destructive/15 font-mono text-[11px] font-normal text-destructive tabular-nums"
                }
              >
                {delayResult.delay} ms
              </Badge>
            ) : (
              <Tooltip>
                <TooltipTrigger
                  render={
                    <Badge
                      variant="secondary"
                      className="bg-destructive/15 text-[11px] font-normal text-destructive"
                    >
                      {t("nodes.form.outbound.probeFailed")}
                    </Badge>
                  }
                />
                <TooltipContent className="max-w-xs break-all text-xs">
                  {delayResult.error || t("nodes.form.outbound.probeFailed")}
                </TooltipContent>
              </Tooltip>
            ))}
          {canProbe && onProbe && (
            <Tooltip>
              <TooltipTrigger
                render={
                  <Button
                    type="button"
                    variant="ghost"
                    size="icon"
                    className="size-7 text-muted-foreground hover:text-foreground"
                    disabled={isProbing}
                    aria-label={t("nodes.form.outbound.probeAria")}
                    onClick={onProbe}
                  >
                    {isProbing ? (
                      <Loader2 className="size-3.5 animate-spin" />
                    ) : (
                      <Activity className="size-3.5" />
                    )}
                  </Button>
                }
              />
              <TooltipContent>{t("nodes.form.outbound.probeTooltip")}</TooltipContent>
            </Tooltip>
          )}
          <Tooltip>
            <TooltipTrigger
              render={
                <Button
                  type="button"
                  variant="ghost"
                  size="icon"
                  className="size-7"
                  aria-label={
                    isExpanded
                      ? t("nodes.form.outbound.collapseAria")
                      : t("nodes.form.outbound.expandAria")
                  }
                  onClick={onToggleExpand}
                >
                  {isExpanded ? (
                    <ChevronUp className="size-3.5" />
                  ) : (
                    <ChevronDown className="size-3.5" />
                  )}
                </Button>
              }
            />
            <TooltipContent>
              {isExpanded
                ? t("nodes.form.outbound.collapseAria")
                : t("nodes.form.outbound.expandAria")}
            </TooltipContent>
          </Tooltip>
          <Tooltip>
            <TooltipTrigger
              render={
                <Button
                  type="button"
                  variant="ghost"
                  size="icon"
                  className="size-7 text-destructive hover:bg-destructive/10 hover:text-destructive"
                  aria-label={t("nodes.form.outbound.removeAria")}
                  onClick={onRemove}
                >
                  <Trash2 className="size-3.5" />
                </Button>
              }
            />
            <TooltipContent>{t("nodes.form.outbound.removeAria")}</TooltipContent>
          </Tooltip>
        </div>
      </div>

      {isExpanded && (
        <div className="space-y-3 border-t border-border bg-muted/20 p-3">
          <div className="grid gap-3 sm:grid-cols-4">
            <div className="space-y-1">
              <Label htmlFor={`${baseId}-name`} className="text-xs">
                {t("nodes.form.outbound.name")}
              </Label>
              <Input
                id={`${baseId}-name`}
                value={item.name}
                onChange={(e) => onRename(e.target.value)}
                placeholder="WARP"
                className="h-8 bg-background font-mono text-xs"
              />
            </div>
            <div className="space-y-1">
              <Label htmlFor={`${baseId}-type`} className="text-xs">
                {t("nodes.form.outbound.type")}
              </Label>
              <Select
                value={item.type}
                onValueChange={(v) => {
                  if (!v) return
                  onChangeType(v as OutboundType)
                }}
              >
                <SelectTrigger id={`${baseId}-type`} className="h-8 w-full bg-background text-xs">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {OUTBOUND_TYPES.map((tp) => (
                    <SelectItem key={tp} value={tp}>
                      {typeLabel(tp)}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
            <div className="space-y-1">
              <Label htmlFor={`${baseId}-ip-version`} className="text-xs">
                {t("nodes.form.outbound.ipVersion")}
              </Label>
              <Select
                value={item.ip_version || "dual"}
                onValueChange={(v) =>
                  onPatch({
                    ip_version: (v === "dual" ? "" : (v ?? "")) as OutboundIPVersion,
                  })
                }
              >
                <SelectTrigger
                  id={`${baseId}-ip-version`}
                  className="h-8 w-full bg-background text-xs"
                >
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="dual">{t("nodes.form.outbound.ipVersions.dual")}</SelectItem>
                  <SelectItem value="ipv4">{t("nodes.form.outbound.ipVersions.ipv4")}</SelectItem>
                  <SelectItem value="ipv6">{t("nodes.form.outbound.ipVersions.ipv6")}</SelectItem>
                  <SelectItem value="ipv4-prefer">
                    {t("nodes.form.outbound.ipVersions.ipv4-prefer")}
                  </SelectItem>
                  <SelectItem value="ipv6-prefer">
                    {t("nodes.form.outbound.ipVersions.ipv6-prefer")}
                  </SelectItem>
                </SelectContent>
              </Select>
            </div>
            <div className="space-y-1">
              <Label htmlFor={`${baseId}-dialer-proxy`} className="text-xs">
                {t("nodes.form.outbound.dialerProxy")}
              </Label>
              <Select
                value={dialerSelectValue}
                onValueChange={(v) => {
                  if (!v || v === DIALER_NONE) {
                    setCustomDialerMode(false)
                    onPatch({ dialer_proxy: "" })
                  } else if (v === DIALER_CUSTOM) {
                    setCustomDialerMode(true)
                    if (isKnownCandidate) {
                      onPatch({ dialer_proxy: "" })
                    }
                  } else {
                    setCustomDialerMode(false)
                    onPatch({ dialer_proxy: v })
                  }
                }}
              >
                <SelectTrigger
                  id={`${baseId}-dialer-proxy`}
                  className="h-8 w-full bg-background text-xs"
                >
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value={DIALER_NONE}>
                    {t("nodes.form.outbound.dialerProxyNone")}
                  </SelectItem>
                  {dialerCandidates.map((c) => (
                    <SelectItem key={c.name} value={c.name} disabled={c.cyclic}>
                      <span className="font-mono">{c.name}</span>
                      <span className="ml-1.5 text-muted-foreground">
                        ({typeLabel(c.type)}
                        {!c.enabled ? ` · ${t("common.disabled")}` : ""}
                        {c.cyclic ? ` · ${t("nodes.form.outbound.dialerCycleTag")}` : ""})
                      </span>
                    </SelectItem>
                  ))}
                  <SelectItem value={DIALER_CUSTOM}>
                    {t("nodes.form.outbound.dialerProxyCustom")}
                  </SelectItem>
                </SelectContent>
              </Select>
            </div>
          </div>

          {showCustomDialerInput && (
            <div className="space-y-1">
              <Label htmlFor={`${baseId}-dialer-proxy-custom`} className="text-xs">
                {t("nodes.form.outbound.dialerProxyCustomLabel")}
              </Label>
              <Input
                id={`${baseId}-dialer-proxy-custom`}
                value={item.dialer_proxy ?? ""}
                onChange={(e) => onPatch({ dialer_proxy: e.target.value })}
                placeholder={t("nodes.form.outbound.dialerProxyPlaceholder")}
                className="h-8 bg-background font-mono text-xs"
              />
            </div>
          )}

          {isTunnelType && (
            <OutboundTunnelFields
              key={item.type}
              item={item}
              meta={meta}
              canRegisterViaAgent={canRegisterViaAgent}
              registerSource={registerSource}
              isRegistering={isRegistering}
              isKeygenPending={isKeygenPending}
              onPatch={onPatch}
              onRememberAddr={onRememberAddr}
              onChangeRegisterSource={onChangeRegisterSource}
              onRegisterWARP={onRegisterWARP}
              onKeygen={onKeygen}
            />
          )}

          {(item.type === "socks5" || item.type === "http") && (
            <div className="space-y-3">
              <div className="grid gap-3 sm:grid-cols-3">
                <div className="space-y-1 sm:col-span-2">
                  <Label htmlFor={`${baseId}-server`} className="text-xs">
                    {t("nodes.form.outbound.server")}
                  </Label>
                  <Input
                    id={`${baseId}-server`}
                    value={item.server ?? ""}
                    onChange={(e) => onPatch({ server: e.target.value })}
                    placeholder="127.0.0.1"
                    className="h-8 bg-background font-mono text-xs"
                  />
                </div>
                <div className="space-y-1">
                  <Label htmlFor={`${baseId}-port`} className="text-xs">
                    {t("nodes.form.outbound.port")}
                  </Label>
                  <Input
                    id={`${baseId}-port`}
                    type="number"
                    min={1}
                    max={65535}
                    value={item.port ?? ""}
                    onChange={(e) =>
                      onPatch({
                        port: e.target.value ? Number(e.target.value) : 0,
                      })
                    }
                    placeholder={item.type === "socks5" ? "40000" : "8080"}
                    className="h-8 bg-background font-mono text-xs tabular-nums"
                  />
                </div>
              </div>

              <div className="grid gap-3 sm:grid-cols-2">
                <div className="space-y-1">
                  <Label htmlFor={`${baseId}-username`} className="text-xs">
                    {t("nodes.form.outbound.username")}
                  </Label>
                  <Input
                    id={`${baseId}-username`}
                    value={item.username ?? ""}
                    onChange={(e) => onPatch({ username: e.target.value })}
                    placeholder={t("nodes.form.outbound.optionalPlaceholder")}
                    className="h-8 bg-background font-mono text-xs"
                  />
                </div>
                <div className="space-y-1">
                  <Label htmlFor={`${baseId}-password`} className="text-xs">
                    {t("nodes.form.outbound.password")}
                  </Label>
                  <PasswordInput
                    id={`${baseId}-password`}
                    value={item.password ?? ""}
                    onChange={(e) => onPatch({ password: e.target.value })}
                    placeholder={t("nodes.form.outbound.optionalPlaceholder")}
                    className="h-8 bg-background font-mono text-xs"
                  />
                </div>
              </div>

              <div className="grid gap-2.5 sm:grid-cols-2">
                <FormSwitchCard
                  label={t("nodes.form.outbound.enableTls")}
                  checked={Boolean(item.tls)}
                  onCheckedChange={(checked) => onPatch({ tls: checked })}
                />
                {item.type === "socks5" && (
                  <FormSwitchCard
                    label={t("nodes.form.outbound.enableUdp")}
                    checked={item.udp !== false}
                    onCheckedChange={(checked) => onPatch({ udp: checked })}
                  />
                )}
                {item.tls && (
                  <FormSwitchCard
                    label={t("nodes.form.outbound.skipCertVerify")}
                    checked={Boolean(item.skip_cert_verify)}
                    onCheckedChange={(checked) => onPatch({ skip_cert_verify: checked })}
                  />
                )}
              </div>
            </div>
          )}

          {item.type === "custom" && <OutboundCustomFields item={item} onPatch={onPatch} />}

          {item.type === "mihob-node" && (
            <div className="grid gap-3 sm:grid-cols-2">
              <div className="space-y-1">
                <Label htmlFor={`${baseId}-target-node`} className="text-xs">
                  {t("nodes.form.outbound.targetNode")}
                </Label>
                <Select
                  value={selectedNodeValue}
                  onValueChange={(v) => onPatch({ node_ref: v ?? "", inbound_ref: "" })}
                >
                  <SelectTrigger
                    id={`${baseId}-target-node`}
                    className="h-8 w-full bg-background text-xs"
                  >
                    <SelectValue placeholder={t("templates.form.selectRefNodePlaceholder")} />
                  </SelectTrigger>
                  <SelectContent>
                    {availableNodes.map((n) => (
                      <SelectItem key={n.id} value={String(n.id)}>
                        {n.name}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
              <div className="space-y-1">
                <Label htmlFor={`${baseId}-target-inbound`} className="text-xs">
                  {t("nodes.form.outbound.targetInbound")}
                </Label>
                <Select
                  value={selectedInboundValue}
                  onValueChange={(v) =>
                    onPatch({
                      inbound_ref: v && v !== "auto" ? v : "",
                    })
                  }
                >
                  <SelectTrigger
                    id={`${baseId}-target-inbound`}
                    className="h-8 w-full bg-background text-xs"
                  >
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="auto">{t("templates.form.refInboundAuto")}</SelectItem>
                    {targetInbounds.map((inb) => (
                      <SelectItem key={inb.id} value={String(inb.id)}>
                        {inb.name} ({inb.protocol}:{inb.port})
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
            </div>
          )}

          {item.type === "relay-provider" && (
            <div className="space-y-3">
              <div className="grid gap-3 sm:grid-cols-2">
                <div className="space-y-1">
                  <Label htmlFor={`${baseId}-provider`} className="text-xs">
                    {t("relays.routeForm.provider")}
                  </Label>
                  <Select
                    value={item.provider_id ? String(item.provider_id) : ""}
                    onValueChange={(v) =>
                      onPatch({
                        provider_id: v ? Number(v) : null,
                        provider_proxies: [],
                      })
                    }
                  >
                    <SelectTrigger
                      id={`${baseId}-provider`}
                      className="h-8 w-full bg-background text-xs"
                    >
                      <SelectValue placeholder={t("relays.routeForm.selectProvider")} />
                    </SelectTrigger>
                    <SelectContent>
                      {providers.map((p) => (
                        <SelectItem key={p.id} value={String(p.id)}>
                          {p.name} ({p.proxy_count})
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </div>
                <div className="space-y-1">
                  <Label htmlFor={`${baseId}-chain-strategy`} className="text-xs">
                    {t("relays.routeForm.chainStrategy")}
                  </Label>
                  <Select
                    value={(item.provider_strategy as ChainStrategy) || "url-test"}
                    onValueChange={(v) =>
                      onPatch({ provider_strategy: (v as ChainStrategy) || "url-test" })
                    }
                  >
                    <SelectTrigger
                      id={`${baseId}-chain-strategy`}
                      className="h-8 w-full bg-background text-xs"
                    >
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="url-test">
                        {t("relays.chainStrategies.url-test")}
                      </SelectItem>
                      <SelectItem value="fallback">
                        {t("relays.chainStrategies.fallback")}
                      </SelectItem>
                      <SelectItem value="select">{t("relays.chainStrategies.select")}</SelectItem>
                      <SelectItem value="single">{t("relays.chainStrategies.single")}</SelectItem>
                    </SelectContent>
                  </Select>
                </div>
              </div>
              <div className="space-y-1">
                <Label htmlFor={`${baseId}-chain-filter`} className="text-xs">
                  {t("relays.routeForm.chainFilter")}
                </Label>
                <Input
                  id={`${baseId}-chain-filter`}
                  value={item.provider_filter ?? ""}
                  onChange={(e) => onPatch({ provider_filter: e.target.value })}
                  placeholder={t("relays.routeForm.chainFilterPlaceholder")}
                  className="h-8 bg-background font-mono text-xs"
                />
                {selectedProviderObj && (
                  <p className="text-[11px] text-muted-foreground tabular-nums">
                    {t("nodes.form.outbound.providerSummaryHint", {
                      name: selectedProviderObj.name,
                      count: selectedProviderObj.proxy_count,
                    })}
                  </p>
                )}
              </div>
            </div>
          )}
        </div>
      )}
    </div>
  )
}
