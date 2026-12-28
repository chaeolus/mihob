import { ChevronDown, ChevronRight, Search } from "lucide-react"
import { useEffect, useMemo, useRef, useState } from "react"
import { type Control, type UseFormReturn, useWatch } from "react-hook-form"
import { useTranslation } from "react-i18next"
import { Badge } from "@/components/ui/badge"
import { Checkbox } from "@/components/ui/checkbox"
import {
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from "@/components/ui/form"
import { Input } from "@/components/ui/input"
import { NumberInput } from "@/components/ui/number-field"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { Switch } from "@/components/ui/switch"
import type { ChainStrategy, RelayPool, RelayProvider } from "@/lib/types"
import { countMatchedChainProxies, type RouteFormValues } from "./relayRouteSchema"

export function RelayChainEntryFields({
  form,
  providers,
  routeId,
}: {
  form: UseFormReturn<RouteFormValues>
  providers: RelayProvider[]
  routeId?: number
}) {
  const { t } = useTranslation()
  const [proxySearch, setProxySearch] = useState("")
  const prevRouteIdRef = useRef(routeId)

  useEffect(() => {
    if (prevRouteIdRef.current !== routeId) {
      prevRouteIdRef.current = routeId
      setProxySearch("")
    }
  }, [routeId])

  const [
    providerIdVal = "",
    chainStrategyVal = "url-test",
    chainFilterVal = "",
    chainProxiesVal = [],
  ] = useWatch({
    control: form.control,
    name: ["provider_id", "chain_strategy", "chain_filter", "chain_proxies"],
  })

  const selectedProvider = useMemo(
    () => (providerIdVal ? providers.find((p) => String(p.id) === providerIdVal) : undefined),
    [providers, providerIdVal]
  )
  const providerProxies = selectedProvider?.proxies ?? []

  const { matchedChainCount, chainFilterInvalid } = useMemo(
    () =>
      countMatchedChainProxies(selectedProvider, chainFilterVal, chainProxiesVal, chainStrategyVal),
    [selectedProvider, chainFilterVal, chainProxiesVal, chainStrategyVal]
  )

  const filteredProviderProxies = useMemo(() => {
    const q = proxySearch.trim().toLowerCase()
    if (!q) return providerProxies
    return providerProxies.filter(
      (px) =>
        px.name.toLowerCase().includes(q) ||
        px.type.toLowerCase().includes(q) ||
        (px.server ?? "").toLowerCase().includes(q)
    )
  }, [providerProxies, proxySearch])

  return (
    <>
      <div className="grid items-start gap-3 sm:grid-cols-2">
        <FormField
          control={form.control}
          name="provider_id"
          render={({ field }) => (
            <FormItem>
              <FormLabel>{t("relays.routeForm.provider")}</FormLabel>
              <Select
                value={field.value}
                onValueChange={(nextId) => {
                  field.onChange(nextId)
                  form.setValue("chain_proxies", [])
                  setProxySearch("")
                }}
              >
                <FormControl>
                  <SelectTrigger className="w-full">
                    <SelectValue placeholder={t("relays.routeForm.selectProvider")} />
                  </SelectTrigger>
                </FormControl>
                <SelectContent>
                  {providers.map((p) => (
                    <SelectItem key={p.id} value={String(p.id)}>
                      {p.name} ({p.proxy_count})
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
          name="chain_strategy"
          render={({ field }) => (
            <FormItem>
              <FormLabel>{t("relays.routeForm.chainStrategy")}</FormLabel>
              <Select
                value={field.value}
                onValueChange={(next) => {
                  const s = next as ChainStrategy
                  field.onChange(s)
                  if (s === "single") {
                    const current = form.getValues("chain_proxies")
                    if (current.length > 1) {
                      form.setValue("chain_proxies", current.slice(0, 1))
                    }
                    form.setValue("chain_filter", "")
                    form.setValue("chain_expose_group", false)
                  } else if (s === "select") {
                    form.setValue("chain_expose_group", true)
                  } else if (s === "url-test" || s === "fallback") {
                    form.setValue("chain_expose_group", false)
                  }
                }}
              >
                <FormControl>
                  <SelectTrigger className="w-full">
                    <SelectValue />
                  </SelectTrigger>
                </FormControl>
                <SelectContent>
                  <SelectItem value="url-test">{t("relays.chainStrategies.url-test")}</SelectItem>
                  <SelectItem value="fallback">{t("relays.chainStrategies.fallback")}</SelectItem>
                  <SelectItem value="select">{t("relays.chainStrategies.select")}</SelectItem>
                  <SelectItem value="single">{t("relays.chainStrategies.single")}</SelectItem>
                </SelectContent>
              </Select>
              <FormMessage />
            </FormItem>
          )}
        />
      </div>

      {/* Upstream Proxy Selection */}
      <div className="space-y-3 rounded-lg border border-border p-3.5">
        <div className="flex items-center justify-between gap-2">
          <span className="text-xs font-medium text-foreground">
            {t("relays.routeForm.upstreamProxies")}
          </span>
          <div className="flex items-center gap-2">
            <Badge
              variant={chainFilterInvalid ? "destructive" : "secondary"}
              className="text-[11px] font-normal tabular-nums"
            >
              {chainFilterInvalid
                ? t("relays.validation.chainFilterInvalid")
                : t("relays.routeForm.matchedNodes", { count: matchedChainCount })}
            </Badge>
            {chainProxiesVal.length > 0 && (
              <button
                type="button"
                onClick={() => form.setValue("chain_proxies", [])}
                className="text-[11px] text-muted-foreground hover:text-foreground"
              >
                {t("relays.routeForm.clearSelection")}
              </button>
            )}
          </div>
        </div>

        {chainStrategyVal !== "single" && (
          <FormField
            control={form.control}
            name="chain_filter"
            render={({ field }) => (
              <FormItem>
                <FormLabel className="text-xs">{t("relays.routeForm.chainFilter")}</FormLabel>
                <FormControl>
                  <Input
                    placeholder={t("relays.routeForm.chainFilterPlaceholder")}
                    className="font-mono text-xs"
                    {...field}
                  />
                </FormControl>
                <FormDescription>{t("relays.routeForm.chainFilterDesc")}</FormDescription>
                <FormMessage />
              </FormItem>
            )}
          />
        )}

        {providerProxies.length === 0 ? (
          <div className="rounded-md border border-dashed border-border px-3 py-4 text-center text-xs text-muted-foreground">
            {selectedProvider
              ? t("relays.routeForm.noProviderNodes")
              : t("relays.routeForm.selectProviderFirst")}
          </div>
        ) : (
          <div className="space-y-2">
            <div className="relative">
              <Search className="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-muted-foreground" />
              <Input
                value={proxySearch}
                onChange={(e) => setProxySearch(e.target.value)}
                placeholder={t("relays.routeForm.searchProxiesPlaceholder")}
                className="h-8 pl-8 text-xs"
              />
            </div>

            <div className="max-h-40 space-y-1 overflow-y-auto rounded-md border border-border p-1.5">
              {filteredProviderProxies.length === 0 ? (
                <div className="py-3 text-center text-xs text-muted-foreground">
                  {t("relays.emptySearchTitle")}
                </div>
              ) : chainStrategyVal === "single" ? (
                filteredProviderProxies.map((px) => {
                  const selected = chainProxiesVal[0] === px.name
                  return (
                    <button
                      key={px.name}
                      type="button"
                      onClick={() => form.setValue("chain_proxies", [px.name])}
                      className={`flex w-full items-center justify-between gap-2 rounded-md px-2.5 py-1.5 text-left text-xs transition-colors ${
                        selected
                          ? "bg-primary/10 font-medium text-foreground"
                          : "text-foreground hover:bg-muted/50"
                      }`}
                    >
                      <span className="min-w-0 truncate">{px.name}</span>
                      <Badge
                        variant={selected ? "default" : "outline"}
                        className="shrink-0 font-mono text-[10px] uppercase"
                      >
                        {px.type}
                      </Badge>
                    </button>
                  )
                })
              ) : (
                filteredProviderProxies.map((px) => {
                  const checked = chainProxiesVal.includes(px.name)
                  return (
                    <label
                      key={px.name}
                      className="flex cursor-pointer items-center justify-between gap-2 rounded-md px-2 py-1.5 text-xs hover:bg-muted/50"
                    >
                      <span className="flex min-w-0 items-center gap-2">
                        <Checkbox
                          checked={checked}
                          onCheckedChange={(next) => {
                            if (next) {
                              form.setValue("chain_proxies", [...chainProxiesVal, px.name])
                            } else {
                              form.setValue(
                                "chain_proxies",
                                chainProxiesVal.filter((n) => n !== px.name)
                              )
                            }
                          }}
                        />
                        <span className="truncate text-foreground">{px.name}</span>
                      </span>
                      <Badge variant="outline" className="shrink-0 font-mono text-[10px] uppercase">
                        {px.type}
                      </Badge>
                    </label>
                  )
                })
              )}
            </div>
          </div>
        )}
      </div>
    </>
  )
}

export function RelayChainAdvancedFields({
  control,
  pools,
  open,
  onToggle,
}: {
  control: Control<RouteFormValues>
  pools: RelayPool[]
  open: boolean
  onToggle: () => void
}) {
  const { t } = useTranslation()
  const chainStrategyVal = useWatch({ control, name: "chain_strategy" }) ?? "url-test"

  return (
    <div className="rounded-lg border border-border">
      <button
        type="button"
        onClick={onToggle}
        className="flex w-full items-center justify-between px-3.5 py-2.5 text-left text-xs font-medium text-foreground transition-colors hover:bg-muted/40"
      >
        <span className="flex items-center gap-1.5">
          {open ? (
            <ChevronDown className="size-3.5 text-muted-foreground" />
          ) : (
            <ChevronRight className="size-3.5 text-muted-foreground" />
          )}
          {t("relays.routeForm.chainAdvancedToggle")}
        </span>
      </button>

      {open && (
        <div className="space-y-3 border-t border-border px-3.5 py-3">
          {(chainStrategyVal === "url-test" || chainStrategyVal === "fallback") && (
            <>
              <FormField
                control={control}
                name="chain_test_url"
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t("relays.routeForm.chainTestUrl")}</FormLabel>
                    <FormControl>
                      <Input
                        placeholder="https://www.gstatic.com/generate_204"
                        className="font-mono text-xs"
                        {...field}
                      />
                    </FormControl>
                    <FormMessage />
                  </FormItem>
                )}
              />

              <div className="grid items-start gap-3 sm:grid-cols-2">
                <FormField
                  control={control}
                  name="chain_interval"
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t("relays.routeForm.chainInterval")}</FormLabel>
                      <FormControl>
                        <NumberInput min={30} max={86400} step={30} unit="s" {...field} />
                      </FormControl>
                      <FormMessage />
                    </FormItem>
                  )}
                />

                {chainStrategyVal === "url-test" && (
                  <FormField
                    control={control}
                    name="chain_tolerance"
                    render={({ field }) => (
                      <FormItem>
                        <FormLabel>{t("relays.routeForm.chainTolerance")}</FormLabel>
                        <FormControl>
                          <NumberInput min={0} max={5000} step={10} unit="ms" {...field} />
                        </FormControl>
                        <FormMessage />
                      </FormItem>
                    )}
                  />
                )}
              </div>
            </>
          )}

          {chainStrategyVal !== "single" && (
            <FormField
              control={control}
              name="chain_expose_group"
              render={({ field }) => (
                <FormItem className="flex items-center justify-between rounded-lg border border-border px-3.5 py-2.5">
                  <div className="space-y-0.5 pr-3">
                    <FormLabel className="cursor-pointer font-normal">
                      {t("relays.routeForm.chainExposeGroup")}
                    </FormLabel>
                    <FormDescription className="text-[11px]">
                      {t("relays.routeForm.chainExposeGroupDesc")}
                    </FormDescription>
                  </div>
                  <FormControl>
                    <Switch checked={field.value} onCheckedChange={field.onChange} />
                  </FormControl>
                </FormItem>
              )}
            />
          )}

          <FormField
            control={control}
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
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
                <FormMessage />
              </FormItem>
            )}
          />
        </div>
      )}
    </div>
  )
}
