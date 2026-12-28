import { useQuery } from "@tanstack/react-query"
import { Layers, Plus, Rss, Waypoints } from "lucide-react"
import { lazy, Suspense, useCallback, useState } from "react"
import { useTranslation } from "react-i18next"
import { useSearchParams } from "react-router-dom"
import { PageHeader, TrafficModeToggle } from "@/components/common/CommonUI"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Skeleton } from "@/components/ui/skeleton"
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { api, queryKeys } from "@/lib/api"
import { useNodeTrafficDisplayMode } from "@/lib/trafficDisplay"
import { RelayRoutesTab } from "./relays/RelayRoutesTab"

const RelayPoolsTab = lazy(() =>
  import("./relays/RelayPoolsTab").then((m) => ({ default: m.RelayPoolsTab }))
)
const RelayProvidersTab = lazy(() =>
  import("./relays/RelayProvidersTab").then((m) => ({ default: m.RelayProvidersTab }))
)

type PageTab = "routes" | "pools" | "providers"

const selectLength = (items: unknown[]) => items.length

export function RelaysPage() {
  const { t } = useTranslation()
  const [searchParams, setSearchParams] = useSearchParams()
  const tabParam = searchParams.get("tab")
  const activeTab: PageTab =
    tabParam === "pools" ? "pools" : tabParam === "providers" ? "providers" : "routes"

  const handleTabChange = (next: PageTab) => {
    const nextParams = new URLSearchParams(searchParams)
    if (next === "routes") {
      nextParams.delete("tab")
    } else {
      nextParams.set("tab", next)
    }
    setSearchParams(nextParams, { replace: true })
  }

  const [trafficMode, setTrafficMode] = useNodeTrafficDisplayMode()
  const [pendingCreate, setPendingCreate] = useState<PageTab | null>(null)
  const consumeCreate = useCallback(() => setPendingCreate(null), [])

  const routesCountQuery = useQuery({
    queryKey: queryKeys.relayRoutes,
    queryFn: api.listRelayRoutes,
    select: selectLength,
  })
  const poolsCountQuery = useQuery({
    queryKey: queryKeys.relayPools,
    queryFn: api.listRelayPools,
    select: selectLength,
  })
  const providersCountQuery = useQuery({
    queryKey: queryKeys.relayProviders,
    queryFn: api.listRelayProviders,
    select: selectLength,
  })

  return (
    <div className="space-y-6">
      <PageHeader
        title={t("relays.title")}
        description={t("relays.description")}
        actions={
          <div className="flex items-center gap-2">
            {(activeTab === "pools" || activeTab === "providers") && (
              <TrafficModeToggle value={trafficMode} onChange={setTrafficMode} />
            )}
            <Button size="sm" onClick={() => setPendingCreate(activeTab)}>
              <Plus className="mr-1.5 size-4" />
              {activeTab === "pools"
                ? t("relays.addPool")
                : activeTab === "providers"
                  ? t("relays.addProvider")
                  : t("relays.addRoute")}
            </Button>
          </div>
        }
      />

      <Tabs
        value={activeTab}
        onValueChange={(v) => handleTabChange(v as PageTab)}
        className="gap-5"
      >
        <TabsList>
          <TabsTrigger value="routes" className="gap-1.5">
            <Waypoints className="size-3.5" />
            <span>{t("relays.tabs.routes")}</span>
            <Badge variant="secondary" className="h-4 px-1.5 text-[10px] tabular-nums">
              {routesCountQuery.data ?? 0}
            </Badge>
          </TabsTrigger>
          <TabsTrigger value="pools" className="gap-1.5">
            <Layers className="size-3.5" />
            <span>{t("relays.tabs.pools")}</span>
            <Badge variant="secondary" className="h-4 px-1.5 text-[10px] tabular-nums">
              {poolsCountQuery.data ?? 0}
            </Badge>
          </TabsTrigger>
          <TabsTrigger value="providers" className="gap-1.5">
            <Rss className="size-3.5" />
            <span>{t("relays.tabs.providers")}</span>
            <Badge variant="secondary" className="h-4 px-1.5 text-[10px] tabular-nums">
              {providersCountQuery.data ?? 0}
            </Badge>
          </TabsTrigger>
        </TabsList>

        <TabsContent value="routes" className="mt-0">
          {activeTab === "routes" && (
            <RelayRoutesTab
              pendingCreate={pendingCreate === "routes"}
              onConsumeCreate={consumeCreate}
            />
          )}
        </TabsContent>

        <TabsContent value="pools" className="mt-0">
          {activeTab === "pools" && (
            <Suspense fallback={<Skeleton className="h-64 w-full" />}>
              <RelayPoolsTab
                trafficMode={trafficMode}
                pendingCreate={pendingCreate === "pools"}
                onConsumeCreate={consumeCreate}
              />
            </Suspense>
          )}
        </TabsContent>

        <TabsContent value="providers" className="mt-0">
          {activeTab === "providers" && (
            <Suspense fallback={<Skeleton className="h-64 w-full" />}>
              <RelayProvidersTab
                trafficMode={trafficMode}
                pendingCreate={pendingCreate === "providers"}
                onConsumeCreate={consumeCreate}
              />
            </Suspense>
          )}
        </TabsContent>
      </Tabs>
    </div>
  )
}
