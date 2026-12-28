import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { CheckCircle2, Cloud, Loader2, Plus, RefreshCw, ShieldCheck, Trash2 } from "lucide-react"
import { useEffect, useId, useMemo, useState } from "react"
import { useTranslation } from "react-i18next"
import { toast } from "sonner"
import { PasswordInput } from "@/components/common/FormControls"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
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
import { Separator } from "@/components/ui/separator"
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { api, queryKeys } from "@/lib/api"
import type { CloudflareInspectResponse, Inbound, Node } from "@/lib/types"

interface RouteDraft {
  key: string
  subdomain: string
  zoneId: string
  service: string
  noTlsVerify: boolean
  overwriteDns: boolean
}

function slugifyNodeName(name: string): string {
  const s = name
    .toLowerCase()
    .trim()
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-+|-+$/g, "")
    .slice(0, 32)
  return s || "node"
}

export function CfTunnelWizardDialog({
  open,
  onOpenChange,
  node,
  detectedInbounds,
  onSuccessToken,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  node: Node | null
  detectedInbounds: Inbound[]
  onSuccessToken: (token: string) => void
}) {
  const { t } = useTranslation()
  const baseId = useId()
  const qc = useQueryClient()

  const settingsQuery = useQuery({
    queryKey: queryKeys.settings,
    queryFn: api.getSettings,
    enabled: open,
  })
  const hasSavedToken = Boolean(settingsQuery.data?.has_cf_api_token)
  const maskedSavedToken = settingsQuery.data?.cf_api_token_masked || "****"

  const [useSavedToken, setUseSavedToken] = useState(false)
  const [apiToken, setApiToken] = useState("")
  const [saveToken, setSaveToken] = useState(false)
  const [inspected, setInspected] = useState<CloudflareInspectResponse | null>(null)
  const [accountId, setAccountId] = useState("")
  const [tunnelMode, setTunnelMode] = useState<"create" | "existing">("create")
  const [tunnelName, setTunnelName] = useState("")
  const [existingTunnelId, setExistingTunnelId] = useState("")
  const [routes, setRoutes] = useState<RouteDraft[]>([])

  useEffect(() => {
    if (!open) return
    setUseSavedToken(hasSavedToken)
    setApiToken("")
    setSaveToken(false)
    setInspected(null)
    setAccountId("")
    setTunnelMode("create")
    setTunnelName(node ? `mihob-${slugifyNodeName(node.name)}` : "mihob-tunnel")
    setExistingTunnelId("")
  }, [open, hasSavedToken, node])

  const accountZones = useMemo(
    () => (inspected?.zones ?? []).filter((z) => !accountId || z.account_id === accountId),
    [inspected?.zones, accountId]
  )
  const accountTunnels = useMemo(
    () => (inspected?.tunnels ?? []).filter((tn) => !accountId || tn.account_id === accountId),
    [inspected?.tunnels, accountId]
  )

  const initRoutesForZones = (zones: { id: string; name: string }[]) => {
    const defaultZoneId = zones[0]?.id || ""
    const nodeSlug = node ? slugifyNodeName(node.name) : "node"
    if (detectedInbounds.length > 0) {
      setRoutes(
        detectedInbounds.map((inb, idx) => {
          const isTLS = inb.settings?.security === "tls"
          const scheme = isTLS ? "https" : "http"
          return {
            key: `inb-${inb.id}-${idx}`,
            subdomain: idx === 0 ? nodeSlug : `${nodeSlug}-${idx + 1}`,
            zoneId: defaultZoneId,
            service: `${scheme}://127.0.0.1:${inb.port}`,
            noTlsVerify: isTLS,
            overwriteDns: true,
          }
        })
      )
    } else {
      setRoutes([
        {
          key: "manual-0",
          subdomain: nodeSlug,
          zoneId: defaultZoneId,
          service: "http://127.0.0.1:8080",
          noTlsVerify: false,
          overwriteDns: true,
        },
      ])
    }
  }

  const inspectMutation = useMutation({
    mutationFn: () =>
      api.inspectCloudflare({
        api_token: useSavedToken ? "" : apiToken.trim(),
        use_saved: useSavedToken,
      }),
    onSuccess: (res) => {
      setInspected(res)
      const firstAccount = res.accounts[0]?.id || ""
      setAccountId(firstAccount)
      const zonesForAccount = res.zones.filter(
        (z) => !firstAccount || z.account_id === firstAccount
      )
      const tunnelsForAccount = res.tunnels.filter(
        (tn) => !firstAccount || tn.account_id === firstAccount
      )
      setExistingTunnelId(tunnelsForAccount[0]?.id || "")
      initRoutesForZones(zonesForAccount)
      toast.success(t("nodes.install.cfWizard.inspectSuccess"))
    },
    onError: (err: Error) => toast.error(err.message),
  })

  const provisionMutation = useMutation({
    mutationFn: () => {
      const zoneById = new Map(accountZones.map((z) => [z.id, z.name]))
      const preparedRoutes = routes
        .map((rt) => {
          const zoneName = zoneById.get(rt.zoneId) || ""
          const sub = rt.subdomain.trim().replace(/\.+$/, "")
          const hostname = zoneName
            ? sub
              ? sub.endsWith(`.${zoneName}`) || sub === zoneName
                ? sub
                : `${sub}.${zoneName}`
              : zoneName
            : sub
          return {
            hostname,
            zone_id: rt.zoneId,
            service: rt.service.trim(),
            no_tls_verify: rt.noTlsVerify,
            overwrite_dns: rt.overwriteDns,
          }
        })
        .filter((rt) => rt.hostname && rt.service)

      return api.provisionCloudflareTunnel({
        api_token: useSavedToken ? "" : apiToken.trim(),
        use_saved: useSavedToken,
        save_token: !useSavedToken && saveToken,
        account_id: accountId,
        tunnel_id: tunnelMode === "existing" ? existingTunnelId : "",
        tunnel_name: tunnelMode === "create" ? tunnelName.trim() : "",
        routes: preparedRoutes,
      })
    },
    onSuccess: (res) => {
      if (res.saved_token) {
        qc.invalidateQueries({ queryKey: queryKeys.settings })
      }
      onSuccessToken(res.tunnel_token)
      const conflicts = (res.dns_results ?? []).filter(
        (d) => d.status === "conflict" || d.status === "error"
      )
      if (conflicts.length > 0) {
        toast.warning(
          t("nodes.install.cfWizard.provisionDnsWarn", {
            detail: conflicts.map((c) => `${c.hostname}: ${c.message || c.status}`).join("; "),
          })
        )
      } else {
        toast.success(
          t("nodes.install.cfWizard.provisionSuccess", {
            routes: res.routes_applied,
          })
        )
      }
      onOpenChange(false)
    },
    onError: (err: Error) => toast.error(err.message),
  })

  const canInspect = useSavedToken ? hasSavedToken : Boolean(apiToken.trim())
  const canProvision =
    Boolean(inspected && accountId) &&
    (tunnelMode === "create" ? Boolean(tunnelName.trim()) : Boolean(existingTunnelId))

  const updateRoute = (key: string, patch: Partial<RouteDraft>) => {
    setRoutes((prev) => prev.map((r) => (r.key === key ? { ...r, ...patch } : r)))
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="flex max-h-[88vh] flex-col gap-0 overflow-hidden p-0 sm:max-w-2xl">
        <DialogHeader className="border-b border-border px-6 py-4">
          <DialogTitle className="flex items-center gap-2">
            <Cloud className="size-4" />
            {t("nodes.install.cfWizard.title")}
          </DialogTitle>
          <DialogDescription>{t("nodes.install.cfWizard.desc")}</DialogDescription>
        </DialogHeader>

        <div className="flex-1 space-y-4 overflow-y-auto px-6 py-4">
          {/* Step 1: API Token */}
          <div className="space-y-3 rounded-lg border border-border bg-muted/20 p-3.5">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div className="flex items-center gap-2">
                <span className="text-xs font-medium text-foreground">
                  {t("nodes.install.cfWizard.stepToken")}
                </span>
                {hasSavedToken && (
                  <Badge variant="secondary" className="gap-1 font-mono text-[11px] font-normal">
                    <ShieldCheck className="size-3 text-success" />
                    {maskedSavedToken}
                  </Badge>
                )}
              </div>
              {hasSavedToken && (
                <label className="flex cursor-pointer items-center gap-1.5 text-xs text-muted-foreground select-none">
                  <Checkbox
                    checked={useSavedToken}
                    onCheckedChange={(v) => {
                      setUseSavedToken(Boolean(v))
                      setInspected(null)
                    }}
                  />
                  <span>{t("nodes.install.cfWizard.useSavedToken")}</span>
                </label>
              )}
            </div>

            {!useSavedToken && (
              <div className="space-y-2">
                <PasswordInput
                  autoComplete="off"
                  value={apiToken}
                  onChange={(e) => {
                    setApiToken(e.target.value)
                    if (inspected) setInspected(null)
                  }}
                  placeholder={t("nodes.install.cfWizard.tokenPlaceholder")}
                  className="font-mono text-xs"
                />
                <label className="flex cursor-pointer items-center gap-1.5 text-xs text-muted-foreground select-none">
                  <Checkbox checked={saveToken} onCheckedChange={(v) => setSaveToken(Boolean(v))} />
                  <span>{t("nodes.install.cfWizard.saveTokenEncrypted")}</span>
                </label>
              </div>
            )}

            <div className="flex flex-wrap items-center justify-between gap-2">
              <p className="text-[11px] text-muted-foreground">
                {t("nodes.install.cfWizard.permissionsHint")}
              </p>
              <Button
                type="button"
                variant={inspected ? "outline" : "secondary"}
                size="sm"
                disabled={!canInspect || inspectMutation.isPending}
                onClick={() => inspectMutation.mutate()}
              >
                {inspectMutation.isPending ? (
                  <Loader2 className="mr-1.5 size-3.5 animate-spin" />
                ) : inspected ? (
                  <RefreshCw className="mr-1.5 size-3.5" />
                ) : (
                  <CheckCircle2 className="mr-1.5 size-3.5" />
                )}
                {inspected
                  ? t("nodes.install.cfWizard.refreshBtn")
                  : t("nodes.install.cfWizard.verifyBtn")}
              </Button>
            </div>
          </div>

          {/* Step 2: Account, Tunnel & Routes */}
          {inspected && (
            <>
              <div className="space-y-3">
                {inspected.accounts.length > 1 && (
                  <div className="space-y-1.5">
                    <Label htmlFor={`${baseId}-account`} className="text-xs">
                      {t("nodes.install.cfWizard.accountLabel")}
                    </Label>
                    <Select
                      value={accountId}
                      onValueChange={(v) => {
                        if (!v) return
                        setAccountId(v)
                        const nextZones = inspected.zones.filter((z) => z.account_id === v)
                        const nextTunnels = inspected.tunnels.filter((tn) => tn.account_id === v)
                        setExistingTunnelId(nextTunnels[0]?.id || "")
                        initRoutesForZones(nextZones)
                      }}
                    >
                      <SelectTrigger id={`${baseId}-account`} className="w-full">
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        {inspected.accounts.map((acc) => (
                          <SelectItem key={acc.id} value={acc.id}>
                            {acc.name || acc.id}
                          </SelectItem>
                        ))}
                      </SelectContent>
                    </Select>
                  </div>
                )}

                <div className="space-y-2">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <Label htmlFor={`${baseId}-tunnel`} className="text-xs">
                      {t("nodes.install.cfWizard.tunnelSection")}
                    </Label>
                    <Tabs
                      value={tunnelMode}
                      onValueChange={(v) => setTunnelMode((v as "create" | "existing") || "create")}
                    >
                      <TabsList size="sm">
                        <TabsTrigger value="create">
                          {t("nodes.install.cfWizard.modeCreate")}
                        </TabsTrigger>
                        <TabsTrigger value="existing" disabled={accountTunnels.length === 0}>
                          {t("nodes.install.cfWizard.modeExisting", {
                            count: accountTunnels.length,
                          })}
                        </TabsTrigger>
                      </TabsList>
                    </Tabs>
                  </div>

                  {tunnelMode === "create" ? (
                    <Input
                      id={`${baseId}-tunnel`}
                      value={tunnelName}
                      onChange={(e) => setTunnelName(e.target.value)}
                      placeholder="mihob-node-1"
                      className="font-mono text-xs sm:text-sm"
                    />
                  ) : (
                    <Select
                      value={existingTunnelId}
                      onValueChange={(v) => v && setExistingTunnelId(v)}
                    >
                      <SelectTrigger id={`${baseId}-tunnel`} className="w-full">
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        {accountTunnels.map((tn) => (
                          <SelectItem key={tn.id} value={tn.id}>
                            <span className="font-mono text-xs">{tn.name}</span>
                            {tn.status ? ` (${tn.status})` : ""}
                          </SelectItem>
                        ))}
                      </SelectContent>
                    </Select>
                  )}
                </div>
              </div>

              <Separator />

              {/* Routes */}
              <div className="space-y-3">
                <div className="flex items-center justify-between gap-2">
                  <div className="space-y-0.5">
                    <div className="text-xs leading-none font-medium">
                      {t("nodes.install.cfWizard.routesTitle")}
                    </div>
                    <p className="text-[11px] text-muted-foreground">
                      {t("nodes.install.cfWizard.routesDesc")}
                    </p>
                  </div>
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    onClick={() =>
                      setRoutes((prev) => [
                        ...prev,
                        {
                          key: `custom-${Date.now()}`,
                          subdomain: "",
                          zoneId: accountZones[0]?.id || "",
                          service: "http://127.0.0.1:8080",
                          noTlsVerify: false,
                          overwriteDns: true,
                        },
                      ])
                    }
                  >
                    <Plus className="mr-1 size-3.5" />
                    {t("nodes.install.cfWizard.addRoute")}
                  </Button>
                </div>

                {routes.length === 0 ? (
                  <p className="rounded-md border border-dashed border-border p-3 text-center text-xs text-muted-foreground">
                    {t("nodes.install.cfWizard.noRoutesHint")}
                  </p>
                ) : (
                  <div className="space-y-2.5">
                    {routes.map((rt) => {
                      const isHttps = rt.service.trim().toLowerCase().startsWith("https://")
                      return (
                        <div
                          key={rt.key}
                          className="space-y-2 rounded-lg border border-border bg-card p-3"
                        >
                          <div className="grid gap-2 sm:grid-cols-[minmax(0,1fr)_minmax(0,1fr)_auto]">
                            <div className="flex items-center gap-1">
                              <Input
                                value={rt.subdomain}
                                onChange={(e) => updateRoute(rt.key, { subdomain: e.target.value })}
                                placeholder={
                                  accountZones.length > 0
                                    ? t("nodes.install.cfWizard.subdomainPlaceholder")
                                    : "tunnel.example.com"
                                }
                                className="h-8 font-mono text-xs"
                              />
                              {accountZones.length > 0 && (
                                <Select
                                  value={rt.zoneId}
                                  onValueChange={(v) => v && updateRoute(rt.key, { zoneId: v })}
                                >
                                  <SelectTrigger className="h-8 w-36 shrink-0 font-mono text-xs">
                                    <SelectValue />
                                  </SelectTrigger>
                                  <SelectContent>
                                    {accountZones.map((z) => (
                                      <SelectItem key={z.id} value={z.id}>
                                        .{z.name}
                                      </SelectItem>
                                    ))}
                                  </SelectContent>
                                </Select>
                              )}
                            </div>

                            <Input
                              value={rt.service}
                              onChange={(e) => updateRoute(rt.key, { service: e.target.value })}
                              placeholder="http://127.0.0.1:8080"
                              className="h-8 font-mono text-xs"
                            />

                            <Button
                              type="button"
                              variant="ghost"
                              size="icon-sm"
                              className="size-8 text-muted-foreground hover:text-destructive"
                              aria-label={t("common.delete")}
                              onClick={() =>
                                setRoutes((prev) => prev.filter((item) => item.key !== rt.key))
                              }
                            >
                              <Trash2 className="size-3.5" />
                            </Button>
                          </div>

                          <div className="flex flex-wrap items-center gap-4 text-[11px] text-muted-foreground">
                            {isHttps && (
                              <label className="flex cursor-pointer items-center gap-1.5 select-none">
                                <Checkbox
                                  checked={rt.noTlsVerify}
                                  onCheckedChange={(v) =>
                                    updateRoute(rt.key, { noTlsVerify: Boolean(v) })
                                  }
                                />
                                <span>{t("nodes.install.cfWizard.noTlsVerify")}</span>
                              </label>
                            )}
                            {rt.zoneId && (
                              <label className="flex cursor-pointer items-center gap-1.5 select-none">
                                <Checkbox
                                  checked={rt.overwriteDns}
                                  onCheckedChange={(v) =>
                                    updateRoute(rt.key, { overwriteDns: Boolean(v) })
                                  }
                                />
                                <span>{t("nodes.install.cfWizard.overwriteDns")}</span>
                              </label>
                            )}
                          </div>
                        </div>
                      )
                    })}
                  </div>
                )}
              </div>
            </>
          )}
        </div>

        <DialogFooter>
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={() => onOpenChange(false)}
            disabled={provisionMutation.isPending}
          >
            {t("common.cancel")}
          </Button>
          <Button
            type="button"
            size="sm"
            disabled={!canProvision || provisionMutation.isPending}
            onClick={() => provisionMutation.mutate()}
          >
            {provisionMutation.isPending && <Loader2 className="mr-1.5 size-4 animate-spin" />}
            {tunnelMode === "create"
              ? t("nodes.install.cfWizard.createAndFill")
              : t("nodes.install.cfWizard.bindAndFill")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
