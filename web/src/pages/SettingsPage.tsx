import { useEffect, useState, type ComponentType } from "react"
import { useTranslation } from "react-i18next"
import { useSearchParams } from "react-router-dom"
import {
  Container,
  Database,
  Globe,
  Globe2,
  Info,
  Palette,
  ShieldCheck,
  type LucideIcon,
} from "lucide-react"
import { PageHeader } from "@/components/common/CommonUI"
import { cn } from "@/lib/utils"
import { AboutTab } from "./settings/AboutTab"
import { AppearanceTab } from "./settings/AppearanceTab"
import { DatabaseTab } from "./settings/DatabaseTab"
import { DeploymentTab } from "./settings/DeploymentTab"
import { GeoDataTab } from "./settings/GeoDataTab"
import { HubTab } from "./settings/HubTab"
import { SecurityTab } from "./settings/SecurityTab"

type SettingsSectionId =
  | "hub"
  | "appearance"
  | "deployment"
  | "geodata"
  | "security"
  | "database"
  | "about"

interface SettingsNavItem {
  id: SettingsSectionId
  icon: LucideIcon
  component: ComponentType
}

const SETTINGS_GROUPS: {
  key: "general" | "runtime" | "system"
  items: SettingsNavItem[]
}[] = [
  {
    key: "general",
    items: [
      { id: "hub", icon: Globe, component: HubTab },
      { id: "appearance", icon: Palette, component: AppearanceTab },
    ],
  },
  {
    key: "runtime",
    items: [
      { id: "deployment", icon: Container, component: DeploymentTab },
      { id: "geodata", icon: Globe2, component: GeoDataTab },
    ],
  },
  {
    key: "system",
    items: [
      { id: "security", icon: ShieldCheck, component: SecurityTab },
      { id: "database", icon: Database, component: DatabaseTab },
      { id: "about", icon: Info, component: AboutTab },
    ],
  },
]

const ALL_ITEMS = SETTINGS_GROUPS.flatMap((g) => g.items)
const VALID_SECTIONS = new Set<string>(ALL_ITEMS.map((i) => i.id))

export function SettingsPage() {
  const { t } = useTranslation()
  const [searchParams, setSearchParams] = useSearchParams()
  const tabParam = searchParams.get("tab")

  const [active, setActive] = useState<SettingsSectionId>(() =>
    tabParam && VALID_SECTIONS.has(tabParam) ? (tabParam as SettingsSectionId) : "hub"
  )

  useEffect(() => {
    if (tabParam && VALID_SECTIONS.has(tabParam) && tabParam !== active) {
      setActive(tabParam as SettingsSectionId)
    }
  }, [tabParam, active])

  const handleSelect = (next: SettingsSectionId) => {
    setActive(next)
    if (next === "hub") {
      searchParams.delete("tab")
    } else {
      searchParams.set("tab", next)
    }
    setSearchParams(searchParams, { replace: true })
  }

  const ActiveComponent = ALL_ITEMS.find((i) => i.id === active)?.component ?? HubTab

  return (
    <div className="space-y-6">
      <PageHeader title={t("settings.title")} description={t("settings.description")} />

      <div className="grid max-w-5xl gap-6 md:grid-cols-[200px_minmax(0,1fr)]">
        {/* Desktop grouped sidebar & mobile horizontal pill bar */}
        <nav aria-label={t("settings.title")} className="min-w-0">
          <div className="flex gap-1.5 overflow-x-auto pb-1 md:hidden">
            {ALL_ITEMS.map((item) => {
              const Icon = item.icon
              const isActive = item.id === active
              return (
                <button
                  key={item.id}
                  type="button"
                  onClick={() => handleSelect(item.id)}
                  className={cn(
                    "inline-flex h-8 shrink-0 items-center gap-1.5 rounded-md border px-2.5 text-xs font-medium transition-colors",
                    isActive
                      ? "border-primary bg-primary text-primary-foreground"
                      : "border-border bg-card text-muted-foreground hover:text-foreground"
                  )}
                >
                  <Icon className="size-3.5 shrink-0" />
                  <span>{t(`settings.tabs.${item.id}`)}</span>
                </button>
              )
            })}
          </div>

          <div className="hidden space-y-5 md:block">
            {SETTINGS_GROUPS.map((group) => (
              <div key={group.key} className="space-y-1">
                <div className="px-2.5 text-[11px] font-medium text-muted-foreground">
                  {t(`settings.groups.${group.key}`)}
                </div>
                <div className="space-y-0.5">
                  {group.items.map((item) => {
                    const Icon = item.icon
                    const isActive = item.id === active
                    return (
                      <button
                        key={item.id}
                        type="button"
                        onClick={() => handleSelect(item.id)}
                        className={cn(
                          "flex h-9 w-full items-center gap-2 rounded-md px-2.5 text-left text-sm transition-colors",
                          "focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring",
                          isActive
                            ? "bg-muted font-medium text-foreground"
                            : "text-muted-foreground hover:bg-muted/50 hover:text-foreground"
                        )}
                      >
                        <Icon className="size-4 shrink-0" />
                        <span className="truncate">{t(`settings.tabs.${item.id}`)}</span>
                      </button>
                    )
                  })}
                </div>
              </div>
            ))}
          </div>
        </nav>

        <div className="min-w-0 max-w-3xl">
          <ActiveComponent />
        </div>
      </div>
    </div>
  )
}
