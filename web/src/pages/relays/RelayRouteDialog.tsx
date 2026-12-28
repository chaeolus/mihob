import { zodResolver } from "@hookform/resolvers/zod"
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { GitBranch, Globe, Server, Waypoints } from "lucide-react"
import { useEffect, useMemo, useRef, useState } from "react"
import { useForm, useWatch } from "react-hook-form"
import { useTranslation } from "react-i18next"
import { toast } from "sonner"
import { TagInput } from "@/components/common/TagInput"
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
} from "@/components/ui/form"
import { Switch } from "@/components/ui/switch"
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { api, queryKeys } from "@/lib/api"
import type { ChainStrategy, RelayRoute, RelayRouteMode } from "@/lib/types"
import { RelayChainAdvancedFields, RelayChainEntryFields } from "./RelayChainModeFields"
import { RelayExternalEntryFields, RelayExternalShareHostField } from "./RelayExternalModeFields"
import { RelayNodeAdvancedFields, RelayNodeEntryFields } from "./RelayNodeModeFields"
import { RelayRouteNameField, RelayRoutePreview, RelayRouteSubmitButton } from "./RelayRoutePreview"
import { RelayRouteTargetSection } from "./RelayRouteTargetSection"
import {
  buildRelayRoutePayload,
  computeUsedPorts,
  createRelayRouteSchema,
  DEFAULT_ROUTE_FORM_VALUES,
  isLoopbackListen,
  pickRandomFreePort,
  type RouteFormValues,
} from "./relayRouteSchema"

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
  const providersQuery = useQuery({
    queryKey: queryKeys.relayProviders,
    queryFn: api.listRelayProviders,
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
  const providers = providersQuery.data ?? []
  const allRoutes = routesQuery.data ?? []

  const schema = useMemo(() => createRelayRouteSchema(t, pools), [t, pools])

  const form = useForm<RouteFormValues>({
    resolver: zodResolver(schema),
    defaultValues: DEFAULT_ROUTE_FORM_VALUES,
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
      const isChainRoute = route.mode === "chain"
      const hasAdv = isChainRoute
        ? Boolean(route.chain_test_url) ||
          route.chain_interval > 0 ||
          route.chain_tolerance > 0 ||
          route.chain_expose_group ||
          Boolean(route.pool_id)
        : Boolean(route.exit_node_id) ||
          Boolean(route.share_host) ||
          (route.entry_listen && route.entry_listen !== "0.0.0.0") ||
          route.network !== "tcp,udp"
      setAdvancedOpen(Boolean(hasAdv))

      form.reset({
        name: route.name || "",
        tags: route.tags ?? [],
        enabled: route.enabled,
        mode: route.mode || "node",
        pool_id: route.pool_id ? String(route.pool_id) : "none",
        provider_id: route.provider_id ? String(route.provider_id) : "",
        entry_node_id: route.entry_node_id ? String(route.entry_node_id) : "",
        entry_host: route.entry_host || "",
        entry_listen: route.entry_listen || "0.0.0.0",
        entry_port: route.entry_port || 20001,
        share_host: route.share_host || "",
        network: route.network || "tcp,udp",
        target_type: route.target_inbound_id ? "inbound" : "external",
        landing_node_id: targetInb ? String(targetInb.node_id) : "",
        target_inbound_id: route.target_inbound_id ? String(route.target_inbound_id) : "",
        target_addr: route.target_addr || "",
        exit_node_id: route.exit_node_id ? String(route.exit_node_id) : "none",
        exit_inbound_id: route.exit_inbound_id ? String(route.exit_inbound_id) : "auto",
        chain_proxies: route.chain_proxies ?? [],
        chain_filter: route.chain_filter || "",
        chain_strategy: (route.chain_strategy as ChainStrategy) || "url-test",
        chain_test_url: route.chain_test_url || "",
        chain_interval: route.chain_interval || 300,
        chain_tolerance: route.chain_tolerance || 50,
        chain_expose_group: Boolean(route.chain_expose_group),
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
        ...DEFAULT_ROUTE_FORM_VALUES,
        provider_id: providers[0] ? String(providers[0].id) : "",
        entry_node_id: entryIdStr,
        entry_port: pickRandomFreePort(computeUsedPorts(entryIdStr, allInbounds, allRoutes)),
        landing_node_id: String(presetTarget.nodeId),
        target_inbound_id: String(presetTarget.inboundId),
        exit_node_id: isLoopback ? String(presetTarget.nodeId) : "none",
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
      ...DEFAULT_ROUTE_FORM_VALUES,
      pool_id: pools[0] ? String(pools[0].id) : "none",
      provider_id: providers[0] ? String(providers[0].id) : "",
      entry_node_id: entryIdStr,
      entry_port: pickRandomFreePort(computeUsedPorts(entryIdStr, allInbounds, allRoutes)),
      landing_node_id: defaultLanding ? String(defaultLanding.id) : "",
      target_inbound_id: defaultInbound ? String(defaultInbound.id) : "",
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
    providers,
    form,
  ])

  const modeVal = useWatch({ control: form.control, name: "mode" }) ?? "node"
  const isExternal = modeVal === "external"
  const isChain = modeVal === "chain"

  const mutation = useMutation({
    mutationFn: (values: RouteFormValues) => {
      const payload = buildRelayRoutePayload(values)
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
            noValidate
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
                        if (next === "external" || next === "chain") {
                          form.setValue("target_type", "inbound")
                          form.setValue("exit_node_id", "none")
                          if (!form.getValues("landing_node_id") && nodes[0]) {
                            const nid = String(nodes[0].id)
                            form.setValue("landing_node_id", nid)
                            const firstInb = allInbounds.find((i) => String(i.node_id) === nid)
                            if (firstInb) form.setValue("target_inbound_id", String(firstInb.id))
                          }
                          if (next === "chain" && !form.getValues("provider_id") && providers[0]) {
                            form.setValue("provider_id", String(providers[0].id))
                          }
                        }
                      }}
                    >
                      <TabsList className="grid w-full grid-cols-3">
                        <TabsTrigger value="node" className="gap-1.5 text-xs">
                          <Server className="size-3.5" />
                          {t("relays.modeNode")}
                        </TabsTrigger>
                        <TabsTrigger value="external" className="gap-1.5 text-xs">
                          <Globe className="size-3.5" />
                          {t("relays.modeExternal")}
                        </TabsTrigger>
                        <TabsTrigger value="chain" className="gap-1.5 text-xs">
                          <GitBranch className="size-3.5" />
                          {t("relays.modeChain")}
                        </TabsTrigger>
                      </TabsList>
                    </Tabs>
                  </FormItem>
                )}
              />
            </div>

            <div className="min-h-0 flex-1 space-y-4 overflow-y-auto px-6 py-4">
              <RelayRoutePreview
                control={form.control}
                nodes={nodes}
                allInbounds={allInbounds}
                pools={pools}
                providers={providers}
              />

              {isChain ? (
                <RelayChainEntryFields form={form} providers={providers} routeId={route?.id} />
              ) : isExternal ? (
                <RelayExternalEntryFields form={form} pools={pools} />
              ) : (
                <RelayNodeEntryFields
                  form={form}
                  isEdit={isEdit}
                  routeId={route?.id}
                  nodes={nodes}
                  allInbounds={allInbounds}
                  allRoutes={allRoutes}
                />
              )}

              <RelayRouteTargetSection
                form={form}
                mode={modeVal}
                routeId={route?.id}
                nodes={nodes}
                allInbounds={allInbounds}
                pools={pools}
                allRoutes={allRoutes}
                onOpenAdvanced={() => setAdvancedOpen(true)}
              />

              <RelayRouteNameField
                control={form.control}
                nodes={nodes}
                allInbounds={allInbounds}
                pools={pools}
                providers={providers}
              />

              {isChain ? (
                <RelayChainAdvancedFields
                  control={form.control}
                  pools={pools}
                  open={advancedOpen}
                  onToggle={() => setAdvancedOpen((v) => !v)}
                />
              ) : !isExternal ? (
                <RelayNodeAdvancedFields
                  form={form}
                  nodes={nodes}
                  allInbounds={allInbounds}
                  open={advancedOpen}
                  onToggle={() => setAdvancedOpen((v) => !v)}
                />
              ) : (
                <RelayExternalShareHostField control={form.control} />
              )}

              <FormField
                control={form.control}
                name="tags"
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t("relays.routeForm.tagsLabel")}</FormLabel>
                    <FormControl>
                      <TagInput
                        value={field.value}
                        onChange={field.onChange}
                        placeholder={t("relays.routeForm.tagsPlaceholder")}
                      />
                    </FormControl>
                    <FormDescription className="text-xs">
                      {t("relays.routeForm.tagsDesc")}
                    </FormDescription>
                  </FormItem>
                )}
              />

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
              <RelayRouteSubmitButton
                control={form.control}
                allInbounds={allInbounds}
                isPending={mutation.isPending}
                isEdit={isEdit}
              />
            </DialogFooter>
          </form>
        </Form>
      </DialogContent>
    </Dialog>
  )
}
