import { BellRing, CalendarClock, History, SlidersHorizontal } from "lucide-react"
import { useTranslation } from "react-i18next"
import { useSearchParams } from "react-router-dom"
import { PageHeader } from "@/components/common/CommonUI"
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { ChannelsTab } from "./notifications/ChannelsTab"
import { LogsTab } from "./notifications/LogsTab"
import { RulesTab } from "./notifications/RulesTab"
import { SchedulesTab } from "./notifications/SchedulesTab"

type NotificationTab = "channels" | "rules" | "schedules" | "logs"

const VALID_TABS = new Set<NotificationTab>(["channels", "rules", "schedules", "logs"])

export function NotificationsPage() {
  const { t } = useTranslation()
  const [searchParams, setSearchParams] = useSearchParams()

  const tabParam = searchParams.get("tab") as NotificationTab | null
  const activeTab: NotificationTab = tabParam && VALID_TABS.has(tabParam) ? tabParam : "channels"

  const handleTabChange = (next: NotificationTab) => {
    const nextParams = new URLSearchParams(searchParams)
    if (next === "channels") {
      nextParams.delete("tab")
    } else {
      nextParams.set("tab", next)
    }
    setSearchParams(nextParams, { replace: true })
  }

  return (
    <div className="space-y-6">
      <PageHeader title={t("notifications.title")} description={t("notifications.description")} />

      <Tabs
        value={activeTab}
        onValueChange={(v) => handleTabChange((v as NotificationTab) || "channels")}
        className="space-y-5"
      >
        <TabsList className="h-auto max-w-full flex-wrap">
          <TabsTrigger value="channels">
            <BellRing className="size-3.5 shrink-0" />
            <span>{t("notifications.tabChannels")}</span>
          </TabsTrigger>
          <TabsTrigger value="rules">
            <SlidersHorizontal className="size-3.5 shrink-0" />
            <span>{t("notifications.tabRules")}</span>
          </TabsTrigger>
          <TabsTrigger value="schedules">
            <CalendarClock className="size-3.5 shrink-0" />
            <span>{t("notifications.tabSchedules")}</span>
          </TabsTrigger>
          <TabsTrigger value="logs">
            <History className="size-3.5 shrink-0" />
            <span>{t("notifications.tabLogs")}</span>
          </TabsTrigger>
        </TabsList>

        <TabsContent value="channels" className="mt-0">
          <ChannelsTab />
        </TabsContent>
        <TabsContent value="rules" className="mt-0">
          <RulesTab />
        </TabsContent>
        <TabsContent value="schedules" className="mt-0">
          <SchedulesTab />
        </TabsContent>
        <TabsContent value="logs" className="mt-0">
          <LogsTab />
        </TabsContent>
      </Tabs>
    </div>
  )
}
