import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { ChevronDown, Cloud, RefreshCw, SlidersHorizontal, Sparkles, Terminal } from "lucide-react"
import { useId, useState } from "react"
import { useTranslation } from "react-i18next"
import { toast } from "sonner"
import { CopyButton, ErrorState } from "@/components/common/CommonUI"
import { YamlCodeBlock } from "@/components/common/YamlEditor"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { Skeleton } from "@/components/ui/skeleton"
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip"
import { api, queryKeys } from "@/lib/api"
import type { Node } from "@/lib/types"
import { cn } from "@/lib/utils"
import { CfTunnelWizardDialog } from "./CfTunnelWizardDialog"

type CfProtocol = "auto" | "http2" | "quic"
type CfEdgeIp = "auto" | "4" | "6"
type CfHaConnections = "4" | "2" | "1"
type CfLogLevel = "info" | "warn" | "error"

interface CfOptions {
  cfEnabled: boolean
  cfToken: string
  cfProtocol: CfProtocol
  cfEdgeIp: CfEdgeIp
  cfHaConnections: CfHaConnections
  cfLogLevel: CfLogLevel
}

function toCfAgentImage(image: string): string {
  const trimmed = image.trim()
  if (!trimmed) return "ghcr.io/tom2almighty/mihob-agent:latest-cf"
  const lastSlash = trimmed.lastIndexOf("/")
  const lastColon = trimmed.lastIndexOf(":")
  if (lastColon > lastSlash) {
    const base = trimmed.slice(0, lastColon)
    const tag = trimmed.slice(lastColon + 1)
    return tag.endsWith("-cf") ? trimmed : `${base}:${tag}-cf`
  }
  return `${trimmed}:latest-cf`
}

function shellEscapeDouble(val: string): string {
  return val.replace(/(["\\$`])/g, "\\$1")
}

function buildDockerCompose(
  baseCompose: string,
  agentImage: string,
  watchtowerImage: string,
  opts: CfOptions & {
    watchtowerLabel: boolean
    watchtowerService: boolean
  }
): string {
  let out = baseCompose.trimEnd()
  const addLabel = opts.watchtowerLabel || opts.watchtowerService

  if (opts.cfEnabled) {
    const cfImage = toCfAgentImage(agentImage)
    out = out.replace(/^(\s*image:\s*).+$/m, `$1${cfImage}`)

    const tok = opts.cfToken.trim() || "<YOUR_CLOUDFLARE_TUNNEL_TOKEN>"
    const envLines = [`      CF_TUNNEL_TOKEN: "${shellEscapeDouble(tok)}"`]
    if (opts.cfProtocol !== "auto") envLines.push(`      CF_TUNNEL_PROTOCOL: "${opts.cfProtocol}"`)
    if (opts.cfEdgeIp !== "auto") envLines.push(`      CF_TUNNEL_EDGE_IP: "${opts.cfEdgeIp}"`)
    if (opts.cfHaConnections !== "4") {
      envLines.push(`      CF_TUNNEL_HA_CONNECTIONS: "${opts.cfHaConnections}"`)
    }
    if (opts.cfLogLevel !== "info") envLines.push(`      CF_TUNNEL_LOGLEVEL: "${opts.cfLogLevel}"`)

    out = out.replace(/(MIHOB_DATA_DIR:\s*"[^"]*")/, `$1\n${envLines.join("\n")}`)
  }

  if (addLabel) {
    out += `\n    labels:\n      - "com.centurylinklabs.watchtower.enable=true"`
  }

  if (opts.watchtowerService) {
    const wtImg = watchtowerImage.trim() || "nickfedor/watchtower:latest"
    out += `\n\n  watchtower:\n    image: ${wtImg}\n    container_name: mihob-watchtower\n    restart: unless-stopped\n    volumes:\n      - /var/run/docker.sock:/var/run/docker.sock\n    command: --cleanup --label-enable --interval 3600`
  }

  return `${out}\n`
}

function buildDockerRun(baseRun: string, agentImage: string, opts: CfOptions): string {
  if (!opts.cfEnabled) return baseRun
  const cfImage = toCfAgentImage(agentImage)
  const tok = opts.cfToken.trim() || "<YOUR_CLOUDFLARE_TUNNEL_TOKEN>"
  const flags = [`-e CF_TUNNEL_TOKEN="${shellEscapeDouble(tok)}"`]
  if (opts.cfProtocol !== "auto") flags.push(`-e CF_TUNNEL_PROTOCOL="${opts.cfProtocol}"`)
  if (opts.cfEdgeIp !== "auto") flags.push(`-e CF_TUNNEL_EDGE_IP="${opts.cfEdgeIp}"`)
  if (opts.cfHaConnections !== "4") {
    flags.push(`-e CF_TUNNEL_HA_CONNECTIONS="${opts.cfHaConnections}"`)
  }
  if (opts.cfLogLevel !== "info") flags.push(`-e CF_TUNNEL_LOGLEVEL="${opts.cfLogLevel}"`)

  const trimmed = baseRun.trimEnd()
  if (agentImage && trimmed.endsWith(agentImage)) {
    const prefix = trimmed.slice(0, trimmed.length - agentImage.length).trimEnd()
    return `${prefix} ${flags.join(" ")} ${cfImage}`
  }
  return `${trimmed} ${flags.join(" ")}`
}

function buildBinaryInstall(baseCmd: string, opts: CfOptions): string {
  if (!opts.cfEnabled) return baseCmd
  const tok = opts.cfToken.trim() || "<YOUR_CLOUDFLARE_TUNNEL_TOKEN>"
  const flags = [`--cf-token "${shellEscapeDouble(tok)}"`]
  if (opts.cfProtocol !== "auto") flags.push(`--cf-protocol "${opts.cfProtocol}"`)
  if (opts.cfEdgeIp !== "auto") flags.push(`--cf-edge-ip "${opts.cfEdgeIp}"`)
  if (opts.cfHaConnections !== "4") flags.push(`--cf-ha-connections "${opts.cfHaConnections}"`)
  if (opts.cfLogLevel !== "info") flags.push(`--cf-loglevel "${opts.cfLogLevel}"`)
  return `${baseCmd.trimEnd()} ${flags.join(" ")}`
}

export function InstallCommandDialog({
  node,
  open,
  onOpenChange,
}: {
  node: Node | null
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const [activeTab, setActiveTab] = useState<"compose" | "docker" | "binary">("compose")
  const [watchtowerLabel, setWatchtowerLabel] = useState(false)
  const [watchtowerService, setWatchtowerService] = useState(false)
  const [cfEnabled, setCfEnabled] = useState(false)
  const [cfWizardOpen, setCfWizardOpen] = useState(false)
  const [cfAdvancedOpen, setCfAdvancedOpen] = useState(false)
  const [cfToken, setCfToken] = useState("")
  const [cfProtocol, setCfProtocol] = useState<CfProtocol>("auto")
  const [cfEdgeIp, setCfEdgeIp] = useState<CfEdgeIp>("auto")
  const [cfHaConnections, setCfHaConnections] = useState<CfHaConnections>("4")
  const [cfLogLevel, setCfLogLevel] = useState<CfLogLevel>("info")

  const baseId = useId()
  const cfCustomCount =
    Number(cfProtocol !== "auto") +
    Number(cfEdgeIp !== "auto") +
    Number(cfHaConnections !== "4") +
    Number(cfLogLevel !== "info")

  const query = useQuery({
    queryKey: node ? queryKeys.nodeInstall(node.id) : ["nodes", "install", "none"],
    queryFn: () => api.getNodeInstall(node!.id),
    enabled: open && Boolean(node),
  })

  const inboundsQuery = useQuery({
    queryKey: node ? queryKeys.inbounds(node.id) : ["inbounds", "none"],
    queryFn: () => api.listInbounds(node!.id),
    enabled: open && Boolean(node) && cfEnabled,
  })

  const cfOriginInbounds = (inboundsQuery.data ?? []).filter(
    (inb) => inb.enabled && (inb.settings?.client_tls || inb.listen === "127.0.0.1")
  )

  const regenMutation = useMutation({
    mutationFn: () => api.regenerateNodeToken(node!.id),
    onSuccess: () => {
      if (node) {
        qc.invalidateQueries({ queryKey: queryKeys.nodeInstall(node.id) })
      }
      qc.invalidateQueries({ queryKey: queryKeys.nodes })
      toast.success(t("nodes.install.tokenResetToast"))
    },
    onError: (err: Error) => toast.error(err.message),
  })

  const cfOpts: CfOptions = {
    cfEnabled,
    cfToken,
    cfProtocol,
    cfEdgeIp,
    cfHaConnections,
    cfLogLevel,
  }

  const agentImage = query.data?.agent_image || "ghcr.io/tom2almighty/mihob-agent:latest"
  const watchtowerImage = query.data?.watchtower_image || "nickfedor/watchtower:latest"

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent
        expandable
        className="flex h-[min(680px,88vh)] flex-col gap-0 overflow-hidden p-0 sm:max-w-2xl"
      >
        <DialogHeader className="shrink-0 border-b border-border px-6 pt-5 pr-20 pb-4">
          <DialogTitle className="flex items-center gap-2">
            <Terminal className="size-4" />
            {t("nodes.install.title", { name: node?.name ?? "" })}
          </DialogTitle>
          <DialogDescription>{t("nodes.install.desc")}</DialogDescription>
        </DialogHeader>

        <div className="flex min-h-0 flex-1 flex-col overflow-hidden">
          {query.isLoading ? (
            <div className="flex min-h-0 flex-1 flex-col gap-3 px-6 py-4">
              <Skeleton className="h-10 w-full shrink-0" />
              <Skeleton className="h-9 w-full shrink-0" />
              <Skeleton className="min-h-0 w-full flex-1" />
            </div>
          ) : query.isError ? (
            <div className="flex flex-1 items-center justify-center px-6 py-4">
              <ErrorState message={query.error.message} onRetry={() => query.refetch()} />
            </div>
          ) : query.data ? (
            <>
              <div className="flex shrink-0 flex-wrap items-center justify-between gap-2 border-b border-border bg-muted/30 px-6 py-2.5 text-xs">
                <div className="min-w-0 space-y-0.5">
                  <span className="text-muted-foreground">{t("nodes.install.hubUrl")}</span>{" "}
                  <span className="font-mono text-foreground">{query.data.hub_url}</span>
                </div>
                <Button
                  variant="outline"
                  size="sm"
                  disabled={regenMutation.isPending}
                  onClick={() => regenMutation.mutate()}
                >
                  <RefreshCw className="mr-1.5 size-3.5" />
                  {t("nodes.install.resetToken")}
                </Button>
              </div>

              <Tabs
                value={activeTab}
                onValueChange={(v) =>
                  setActiveTab((v as "compose" | "docker" | "binary") || "compose")
                }
                className="flex min-h-0 flex-1 flex-col gap-0"
              >
                <div className="shrink-0 space-y-2.5 border-b border-border px-6 py-2.5">
                  <TabsList className="grid w-full grid-cols-3">
                    <TabsTrigger value="compose">{t("nodes.install.tabCompose")}</TabsTrigger>
                    <TabsTrigger value="docker">{t("nodes.install.tabDocker")}</TabsTrigger>
                    <TabsTrigger value="binary">{t("nodes.install.tabBinary")}</TabsTrigger>
                  </TabsList>

                  {/* Shared deploy options panel */}
                  <div className="space-y-2 rounded-md border border-border bg-muted/30 p-2.5">
                    <div className="flex flex-wrap items-center gap-x-4 gap-y-2 text-xs">
                      <label className="flex cursor-pointer items-center gap-1.5">
                        <Checkbox
                          checked={cfEnabled}
                          onCheckedChange={(v) => setCfEnabled(Boolean(v))}
                        />
                        <span>{t("nodes.install.optCloudflared")}</span>
                      </label>
                      {activeTab === "compose" && (
                        <>
                          <label className="flex cursor-pointer items-center gap-1.5">
                            <Checkbox
                              checked={watchtowerLabel || watchtowerService}
                              disabled={watchtowerService}
                              onCheckedChange={(v) => setWatchtowerLabel(Boolean(v))}
                            />
                            <span>{t("nodes.install.optWatchtowerLabel")}</span>
                          </label>
                          <label className="flex cursor-pointer items-center gap-1.5">
                            <Checkbox
                              checked={watchtowerService}
                              onCheckedChange={(v) => {
                                const next = Boolean(v)
                                setWatchtowerService(next)
                                if (next) setWatchtowerLabel(true)
                              }}
                            />
                            <span>{t("nodes.install.optWatchtowerService")}</span>
                          </label>
                        </>
                      )}
                    </div>

                    {cfEnabled && (
                      <div className="space-y-2 border-t border-border/60 pt-2">
                        <div className="flex items-center gap-2">
                          <div className="flex min-w-0 flex-1 items-center gap-2 rounded-md border border-muted-foreground/30 bg-background/80 px-2.5 py-0.5 shadow-2xs transition-colors focus-within:border-ring focus-within:ring-3 focus-within:ring-ring/50 dark:border-muted-foreground/35 dark:bg-background/50">
                            <Cloud className="size-3.5 shrink-0 text-muted-foreground" />
                            <Input
                              value={cfToken}
                              onChange={(e) => setCfToken(e.target.value)}
                              placeholder={t("nodes.install.cfTokenPlaceholder")}
                              className="h-7 border-0 bg-transparent px-1 font-mono text-xs shadow-none hover:border-0 focus-visible:ring-0"
                            />
                          </div>
                          <Button
                            type="button"
                            variant="outline"
                            size="sm"
                            className="h-8 shrink-0 gap-1.5 px-2.5 text-xs"
                            onClick={() => setCfWizardOpen(true)}
                          >
                            <Sparkles className="size-3.5" />
                            <span>{t("nodes.install.cfAutoCreateBtn")}</span>
                          </Button>
                          <Button
                            type="button"
                            variant={cfAdvancedOpen ? "secondary" : "outline"}
                            size="sm"
                            className="h-8 shrink-0 gap-1.5 px-2.5 text-xs"
                            aria-expanded={cfAdvancedOpen}
                            onClick={() => setCfAdvancedOpen((v) => !v)}
                          >
                            <SlidersHorizontal className="size-3.5" />
                            <span>{t("nodes.install.cfAdvancedToggle")}</span>
                            {cfCustomCount > 0 && (
                              <Badge
                                variant="secondary"
                                className="h-4 min-w-4 px-1 font-mono text-[10px] tabular-nums"
                              >
                                {cfCustomCount}
                              </Badge>
                            )}
                            <ChevronDown
                              className={cn(
                                "size-3 text-muted-foreground transition-transform",
                                cfAdvancedOpen && "rotate-180"
                              )}
                            />
                          </Button>
                        </div>

                        {cfAdvancedOpen && (
                          <div className="grid grid-cols-2 gap-2 sm:grid-cols-4">
                            <div className="space-y-1">
                              <Tooltip>
                                <TooltipTrigger
                                  render={
                                    <Label
                                      htmlFor={`${baseId}-cf-protocol`}
                                      className="block w-fit truncate text-[11px] text-muted-foreground"
                                    >
                                      {t("nodes.install.cfProtocol")}
                                    </Label>
                                  }
                                />
                                <TooltipContent className="font-mono text-xs">
                                  --protocol
                                </TooltipContent>
                              </Tooltip>
                              <Select
                                value={cfProtocol}
                                onValueChange={(v) => v && setCfProtocol(v as CfProtocol)}
                              >
                                <SelectTrigger
                                  id={`${baseId}-cf-protocol`}
                                  className="h-8 w-full text-xs"
                                >
                                  <SelectValue />
                                </SelectTrigger>
                                <SelectContent>
                                  <SelectItem value="auto">
                                    {t("nodes.install.cfProtocolAuto")}
                                  </SelectItem>
                                  <SelectItem value="http2">http2</SelectItem>
                                  <SelectItem value="quic">quic</SelectItem>
                                </SelectContent>
                              </Select>
                            </div>
                            <div className="space-y-1">
                              <Tooltip>
                                <TooltipTrigger
                                  render={
                                    <Label
                                      htmlFor={`${baseId}-cf-edge-ip`}
                                      className="block w-fit truncate text-[11px] text-muted-foreground"
                                    >
                                      {t("nodes.install.cfEdgeIp")}
                                    </Label>
                                  }
                                />
                                <TooltipContent className="font-mono text-xs">
                                  --edge-ip-version
                                </TooltipContent>
                              </Tooltip>
                              <Select
                                value={cfEdgeIp}
                                onValueChange={(v) => v && setCfEdgeIp(v as CfEdgeIp)}
                              >
                                <SelectTrigger
                                  id={`${baseId}-cf-edge-ip`}
                                  className="h-8 w-full text-xs"
                                >
                                  <SelectValue />
                                </SelectTrigger>
                                <SelectContent>
                                  <SelectItem value="auto">
                                    {t("nodes.install.cfEdgeIpAuto")}
                                  </SelectItem>
                                  <SelectItem value="4">{t("nodes.install.cfEdgeIp4")}</SelectItem>
                                  <SelectItem value="6">{t("nodes.install.cfEdgeIp6")}</SelectItem>
                                </SelectContent>
                              </Select>
                            </div>
                            <div className="space-y-1">
                              <Tooltip>
                                <TooltipTrigger
                                  render={
                                    <Label
                                      htmlFor={`${baseId}-cf-ha`}
                                      className="block w-fit truncate text-[11px] text-muted-foreground"
                                    >
                                      {t("nodes.install.cfHaConnections")}
                                    </Label>
                                  }
                                />
                                <TooltipContent className="font-mono text-xs">
                                  --ha-connections
                                </TooltipContent>
                              </Tooltip>
                              <Select
                                value={cfHaConnections}
                                onValueChange={(v) => v && setCfHaConnections(v as CfHaConnections)}
                              >
                                <SelectTrigger
                                  id={`${baseId}-cf-ha`}
                                  className="h-8 w-full text-xs"
                                >
                                  <SelectValue />
                                </SelectTrigger>
                                <SelectContent>
                                  <SelectItem value="4">
                                    {t("nodes.install.cfHaDefault")}
                                  </SelectItem>
                                  <SelectItem value="2">2</SelectItem>
                                  <SelectItem value="1">1</SelectItem>
                                </SelectContent>
                              </Select>
                            </div>
                            <div className="space-y-1">
                              <Tooltip>
                                <TooltipTrigger
                                  render={
                                    <Label
                                      htmlFor={`${baseId}-cf-log`}
                                      className="block w-fit truncate text-[11px] text-muted-foreground"
                                    >
                                      {t("nodes.install.cfLogLevel")}
                                    </Label>
                                  }
                                />
                                <TooltipContent className="font-mono text-xs">
                                  --loglevel
                                </TooltipContent>
                              </Tooltip>
                              <Select
                                value={cfLogLevel}
                                onValueChange={(v) => v && setCfLogLevel(v as CfLogLevel)}
                              >
                                <SelectTrigger
                                  id={`${baseId}-cf-log`}
                                  className="h-8 w-full text-xs"
                                >
                                  <SelectValue />
                                </SelectTrigger>
                                <SelectContent>
                                  <SelectItem value="info">
                                    {t("nodes.install.cfLogInfo")}
                                  </SelectItem>
                                  <SelectItem value="warn">warn</SelectItem>
                                  <SelectItem value="error">error</SelectItem>
                                </SelectContent>
                              </Select>
                            </div>
                          </div>
                        )}

                        {cfOriginInbounds.length > 0 && (
                          <div className="flex flex-wrap items-center gap-1.5 rounded-md border border-border bg-background/80 px-2.5 py-1.5 text-xs">
                            <span className="text-[11px] text-muted-foreground">
                              {t("nodes.install.cfDetectedOriginsShort")}
                            </span>
                            {cfOriginInbounds.map((inb) => {
                              const scheme = inb.settings?.security === "tls" ? "https" : "http"
                              const originUrl = `${scheme}://127.0.0.1:${inb.port}`
                              return (
                                <span
                                  key={inb.id}
                                  className="inline-flex items-center gap-1 rounded border border-border bg-muted/40 py-0.5 pr-0.5 pl-1.5"
                                >
                                  <span className="font-medium text-foreground">{inb.name}</span>
                                  <code className="font-mono text-[11px] text-muted-foreground">
                                    {originUrl}
                                  </code>
                                  <CopyButton value={originUrl} size="icon-sm" />
                                </span>
                              )
                            })}
                          </div>
                        )}
                      </div>
                    )}
                  </div>
                </div>

                <TabsContent
                  value="compose"
                  keepMounted
                  className="mt-0 flex min-h-0 flex-1 flex-col gap-2.5 overflow-hidden px-6 py-4"
                >
                  {(() => {
                    const composeText = buildDockerCompose(
                      query.data.docker_compose,
                      agentImage,
                      watchtowerImage,
                      {
                        ...cfOpts,
                        watchtowerLabel,
                        watchtowerService,
                      }
                    )
                    return (
                      <>
                        <div className="flex shrink-0 items-center justify-between gap-2 text-xs text-muted-foreground">
                          <span>{t("nodes.install.composeHint")}</span>
                          <CopyButton
                            value={composeText}
                            label={t("nodes.install.copyCompose")}
                            size="sm"
                            variant="outline"
                          />
                        </div>
                        <YamlCodeBlock value={composeText} className="min-h-0 flex-1" />
                      </>
                    )
                  })()}
                </TabsContent>

                <TabsContent
                  value="docker"
                  keepMounted
                  className="mt-0 flex min-h-0 flex-1 flex-col gap-2.5 overflow-hidden px-6 py-4"
                >
                  {(() => {
                    const runText = buildDockerRun(query.data.docker_run, agentImage, cfOpts)
                    return (
                      <>
                        <div className="flex shrink-0 items-center justify-between gap-2 text-xs text-muted-foreground">
                          <span>{t("nodes.install.dockerHint")}</span>
                          <CopyButton
                            value={runText}
                            label={t("nodes.install.copyCommand")}
                            size="sm"
                            variant="outline"
                          />
                        </div>
                        <pre className="min-h-0 flex-1 overflow-auto whitespace-pre-wrap break-all rounded-md border border-border bg-muted/50 p-3 font-mono text-xs/relaxed text-foreground">
                          {runText}
                        </pre>
                      </>
                    )
                  })()}
                </TabsContent>

                <TabsContent
                  value="binary"
                  keepMounted
                  className="mt-0 min-h-0 flex-1 space-y-3 overflow-y-auto px-6 py-4"
                >
                  {(() => {
                    const binaryInstallCmd = buildBinaryInstall(query.data.binary_install, cfOpts)
                    return (
                      <div className="space-y-1.5">
                        <div className="flex items-center justify-between gap-2 text-xs text-muted-foreground">
                          <span>{t("nodes.install.binaryHint")}</span>
                          <CopyButton
                            value={binaryInstallCmd}
                            label={t("nodes.install.copyScript")}
                            size="sm"
                            variant="outline"
                          />
                        </div>
                        <pre className="overflow-auto whitespace-pre-wrap break-all rounded-md border border-border bg-muted/50 p-3 font-mono text-xs/relaxed text-foreground">
                          {binaryInstallCmd}
                        </pre>
                      </div>
                    )
                  })()}

                  {(() => {
                    const updateCmd =
                      query.data.binary_update ||
                      `curl -fsSL '${query.data.hub_url}/install/agent.sh' | sudo bash -s -- --update`
                    return (
                      <div className="space-y-1.5">
                        <div className="flex items-center justify-between gap-2 text-xs text-muted-foreground">
                          <span>{t("nodes.install.binaryUpdateHint")}</span>
                          <CopyButton
                            value={updateCmd}
                            label={t("nodes.install.copyUpdate")}
                            size="sm"
                            variant="outline"
                          />
                        </div>
                        <pre className="overflow-auto whitespace-pre-wrap break-all rounded-md border border-border bg-muted/50 p-3 font-mono text-xs/relaxed text-foreground">
                          {updateCmd}
                        </pre>
                      </div>
                    )
                  })()}

                  {(() => {
                    const updateMihomoCmd =
                      query.data.binary_update_mihomo ||
                      `curl -fsSL '${query.data.hub_url}/install/agent.sh' | sudo bash -s -- --update-mihomo`
                    return (
                      <div className="space-y-1.5">
                        <div className="flex items-center justify-between gap-2 text-xs text-muted-foreground">
                          <span>{t("nodes.install.binaryUpdateMihomoHint")}</span>
                          <CopyButton
                            value={updateMihomoCmd}
                            label={t("nodes.install.copyUpdateMihomo")}
                            size="sm"
                            variant="outline"
                          />
                        </div>
                        <pre className="overflow-auto whitespace-pre-wrap break-all rounded-md border border-border bg-muted/50 p-3 font-mono text-xs/relaxed text-foreground">
                          {updateMihomoCmd}
                        </pre>
                      </div>
                    )
                  })()}

                  {(() => {
                    const uninstallCmd =
                      query.data.binary_uninstall ||
                      `curl -fsSL "${query.data.hub_url}/install/agent.sh" | sudo bash -s -- --uninstall`
                    return (
                      <div className="space-y-1.5">
                        <div className="flex items-center justify-between gap-2 text-xs text-muted-foreground">
                          <span>{t("nodes.install.binaryUninstallHint")}</span>
                          <CopyButton
                            value={uninstallCmd}
                            label={t("nodes.install.copyUninstall")}
                            size="sm"
                            variant="outline"
                          />
                        </div>
                        <pre className="overflow-auto whitespace-pre-wrap break-all rounded-md border border-border bg-muted/50 p-3 font-mono text-xs/relaxed text-foreground">
                          {uninstallCmd}
                        </pre>
                      </div>
                    )
                  })()}
                </TabsContent>
              </Tabs>
            </>
          ) : null}
        </div>
      </DialogContent>

      <CfTunnelWizardDialog
        open={cfWizardOpen}
        onOpenChange={setCfWizardOpen}
        node={node}
        detectedInbounds={cfOriginInbounds}
        onSuccessToken={(tok) => setCfToken(tok)}
      />
    </Dialog>
  )
}
