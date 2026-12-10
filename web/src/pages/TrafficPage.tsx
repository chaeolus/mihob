import { useState } from "react"
import { useTranslation } from "react-i18next"
import { useSearchParams } from "react-router-dom"
import { PageHeader } from "@/components/common/CommonUI"
import { DateRangePicker, type DateRangeValue } from "@/components/common/DateRangePicker"
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs"
import type { DashboardRange, DashboardRangeParams, TrafficNodeFilter } from "@/lib/types"
import { TrafficBreakdownTableCard } from "./dashboard/TrafficBreakdownTableCard"
import { DomainTrafficCard } from "./traffic/DomainTrafficCard"

type TrafficTabKey = "breakdown" | "domains"

export function TrafficPage() {
  const { t } = useTranslation()
  const [searchParams, setSearchParams] = useSearchParams()
  const initialTab: TrafficTabKey = searchParams.get("tab") === "domains" ? "domains" : "breakdown"

  const [activeTab, setActiveTab] = useState<TrafficTabKey>(initialTab)
  const [range, setRange] = useState<DashboardRange>("7d")
  const [customRange, setCustomRange] = useState<DateRangeValue | null>(null)
  const [nodeStatusFilter, setNodeStatusFilter] = useState<TrafficNodeFilter>("all")

  const handleTabChange = (next: string) => {
    const val: TrafficTabKey = next === "domains" ? "domains" : "breakdown"
    setActiveTab(val)
    if (val === "breakdown") {
      searchParams.delete("tab")
    } else {
      searchParams.set("tab", val)
    }
    setSearchParams(searchParams, { replace: true })
  }

  const rangeParams: DashboardRangeParams =
    range === "custom" && customRange
      ? { range: "custom", start: customRange.start, end: customRange.end }
      : { range }

  return (
    <div className="space-y-5">
      <PageHeader
        title={t("traffic.title")}
        description={t("traffic.description")}
        actions={
          <div className="flex flex-wrap items-center gap-2">
            <Tabs
              value={nodeStatusFilter}
              onValueChange={(v) => setNodeStatusFilter((v as TrafficNodeFilter) || "all")}
            >
              <TabsList size="sm">
                <TabsTrigger value="all">{t("traffic.nodeFilterAll")}</TabsTrigger>
                <TabsTrigger value="normal">{t("traffic.nodeFilterNormal")}</TabsTrigger>
                <TabsTrigger value="abnormal">{t("traffic.nodeFilterAbnormal")}</TabsTrigger>
              </TabsList>
            </Tabs>

            <Tabs
              value={range === "custom" ? "" : range}
              onValueChange={(v) => {
                if (v) setRange(v as DashboardRange)
              }}
            >
              <TabsList size="sm">
                <TabsTrigger value="24h">{t("dashboard.range24h")}</TabsTrigger>
                <TabsTrigger value="7d">{t("dashboard.range7d")}</TabsTrigger>
                <TabsTrigger value="30d">{t("dashboard.range30d")}</TabsTrigger>
                <TabsTrigger value="all">{t("dashboard.rangeAll")}</TabsTrigger>
              </TabsList>
            </Tabs>

            <DateRangePicker
              value={customRange}
              active={range === "custom"}
              onChange={(val) => {
                setCustomRange(val)
                setRange("custom")
              }}
              onClear={() => {
                setCustomRange(null)
                if (range === "custom") setRange("7d")
              }}
            />
          </div>
        }
      />

      <Tabs value={activeTab} onValueChange={handleTabChange} className="space-y-4">
        <TabsList>
          <TabsTrigger value="breakdown">{t("traffic.tabs.breakdown")}</TabsTrigger>
          <TabsTrigger value="domains">{t("traffic.tabs.domains")}</TabsTrigger>
        </TabsList>

        <TabsContent value="breakdown" className="mt-0">
          <TrafficBreakdownTableCard
            rangeParams={rangeParams}
            nodeStatusFilter={nodeStatusFilter}
          />
        </TabsContent>

        <TabsContent value="domains" className="mt-0">
          <DomainTrafficCard rangeParams={rangeParams} nodeStatusFilter={nodeStatusFilter} />
        </TabsContent>
      </Tabs>
    </div>
  )
}
