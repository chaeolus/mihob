import { Container, Database, Globe, Globe2, Palette, ShieldCheck } from "lucide-react"
import { lazy, Suspense } from "react"
import { useTranslation } from "react-i18next"
import { useSearchParams } from "react-router-dom"
import { PageHeader } from "@/components/common/CommonUI"
import { Skeleton } from "@/components/ui/skeleton"
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { HubTab } from "./settings/HubTab"

const AppearanceTab = lazy(() =>
  import("./settings/AppearanceTab").then((m) => ({ default: m.AppearanceTab }))
)
const DeploymentTab = lazy(() =>
  import("./settings/DeploymentTab").then((m) => ({ default: m.DeploymentTab }))
)
const GeoDataTab = lazy(() =>
  import("./settings/GeoDataTab").then((m) => ({ default: m.GeoDataTab }))
)
const SecurityTab = lazy(() =>
  import("./settings/SecurityTab").then((m) => ({ default: m.SecurityTab }))
)
const DatabaseTab = lazy(() =>
  import("./settings/DatabaseTab").then((m) => ({ default: m.DatabaseTab }))
)

type SettingsSectionId = "hub" | "appearance" | "deployment" | "geodata" | "security" | "database"

const VALID_SECTIONS = new Set<SettingsSectionId>([
  "hub",
  "appearance",
  "deployment",
  "geodata",
  "security",
  "database",
])

export function SettingsPage() {
  const { t } = useTranslation()
  const [searchParams, setSearchParams] = useSearchParams()
  const tabParam = searchParams.get("tab") as SettingsSectionId | null
  const active: SettingsSectionId = tabParam && VALID_SECTIONS.has(tabParam) ? tabParam : "hub"

  const handleSelect = (next: SettingsSectionId) => {
    const nextParams = new URLSearchParams(searchParams)
    if (next === "hub") {
      nextParams.delete("tab")
    } else {
      nextParams.set("tab", next)
    }
    setSearchParams(nextParams, { replace: true })
  }

  return (
    <div className="space-y-6">
      <PageHeader title={t("settings.title")} description={t("settings.description")} />

      <Tabs
        value={active}
        onValueChange={(v) => handleSelect((v as SettingsSectionId) || "hub")}
        className="space-y-5"
      >
        <TabsList className="h-auto max-w-full flex-wrap">
          <TabsTrigger value="hub">
            <Globe className="size-3.5 shrink-0" />
            <span>{t("settings.tabs.hub")}</span>
          </TabsTrigger>
          <TabsTrigger value="appearance">
            <Palette className="size-3.5 shrink-0" />
            <span>{t("settings.tabs.appearance")}</span>
          </TabsTrigger>
          <TabsTrigger value="deployment">
            <Container className="size-3.5 shrink-0" />
            <span>{t("settings.tabs.deployment")}</span>
          </TabsTrigger>
          <TabsTrigger value="geodata">
            <Globe2 className="size-3.5 shrink-0" />
            <span>{t("settings.tabs.geodata")}</span>
          </TabsTrigger>
          <TabsTrigger value="security">
            <ShieldCheck className="size-3.5 shrink-0" />
            <span>{t("settings.tabs.security")}</span>
          </TabsTrigger>
          <TabsTrigger value="database">
            <Database className="size-3.5 shrink-0" />
            <span>{t("settings.tabs.database")}</span>
          </TabsTrigger>
        </TabsList>

        <div className="max-w-4xl">
          <Suspense fallback={<Skeleton className="h-64 w-full" />}>
            <TabsContent value="hub" className="mt-0">
              <HubTab />
            </TabsContent>
            <TabsContent value="appearance" className="mt-0">
              <AppearanceTab />
            </TabsContent>
            <TabsContent value="deployment" className="mt-0">
              <DeploymentTab />
            </TabsContent>
            <TabsContent value="geodata" className="mt-0">
              <GeoDataTab />
            </TabsContent>
            <TabsContent value="security" className="mt-0">
              <SecurityTab />
            </TabsContent>
            <TabsContent value="database" className="mt-0">
              <DatabaseTab />
            </TabsContent>
          </Suspense>
        </div>
      </Tabs>
    </div>
  )
}
