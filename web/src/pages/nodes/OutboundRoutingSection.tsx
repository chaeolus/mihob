import { Plus, Trash2 } from "lucide-react"
import { useId, useMemo } from "react"
import { useTranslation } from "react-i18next"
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
import { Textarea } from "@/components/ui/textarea"
import type {
  NodeOutboundRouting,
  NodeOutboundRuleGroup,
  OutboundRouteMode,
  RuleSet,
} from "@/lib/types"
import { RULE_PRESET_KEYS } from "./outboundDefaults"

const FALLBACK_DEFAULT = "__default__"

function deriveRuleGroups(
  routing: NodeOutboundRouting,
  defaultTarget: string
): NodeOutboundRuleGroup[] {
  if (routing.rules && routing.rules.length > 0) {
    return routing.rules
  }
  return [
    {
      target: routing.target || defaultTarget,
      rule_presets: routing.rule_presets ?? [],
      rule_sets: [],
      geo_sites: [],
      custom_domains: routing.custom_domains ?? [],
    },
  ]
}

export function OutboundRoutingSection({
  routing,
  enabledOutboundNames,
  ruleSets = [],
  onUpdateRouting,
}: {
  routing: NodeOutboundRouting
  enabledOutboundNames: string[]
  ruleSets?: RuleSet[]
  onUpdateRouting: (patch: Partial<NodeOutboundRouting>) => void
}) {
  const { t } = useTranslation()
  const baseId = useId()
  const routeMode: OutboundRouteMode = routing.mode || "none"
  const defaultTarget = enabledOutboundNames[0] || ""

  const ruleGroups = useMemo(
    () => (routeMode === "split" ? deriveRuleGroups(routing, defaultTarget) : []),
    [routeMode, routing, defaultTarget]
  )

  const selectableTargets = useMemo(() => {
    const out = [...enabledOutboundNames]
    if (!out.includes("DIRECT")) out.push("DIRECT")
    if (!out.includes("REJECT")) out.push("REJECT")
    return out
  }, [enabledOutboundNames])

  const commitRuleGroups = (nextGroups: NodeOutboundRuleGroup[]) => {
    const first = nextGroups[0]
    onUpdateRouting({
      rules: nextGroups,
      target: first?.target || defaultTarget,
      rule_presets: [],
      custom_domains: [],
    })
  }

  const updateGroup = (idx: number, patch: Partial<NodeOutboundRuleGroup>) => {
    const next = ruleGroups.map((g, i) => (i === idx ? { ...g, ...patch } : g))
    commitRuleGroups(next)
  }

  const toggleGroupList = (idx: number, key: "rule_presets" | "rule_sets", item: string) => {
    const cur = ruleGroups[idx]?.[key] ?? []
    const next = cur.includes(item) ? cur.filter((x) => x !== item) : [...cur, item]
    updateGroup(idx, { [key]: next })
  }

  const addRuleGroup = () => {
    const unusedTarget =
      enabledOutboundNames.find((n) => !ruleGroups.some((g) => g.target === n)) ||
      defaultTarget ||
      "DIRECT"
    commitRuleGroups([
      ...ruleGroups,
      {
        target: unusedTarget,
        rule_presets: [],
        rule_sets: [],
        geo_sites: [],
        custom_domains: [],
      },
    ])
  }

  const removeRuleGroup = (idx: number) => {
    const next = ruleGroups.filter((_, i) => i !== idx)
    commitRuleGroups(
      next.length > 0
        ? next
        : [
            {
              target: defaultTarget,
              rule_presets: [],
              rule_sets: [],
              geo_sites: [],
              custom_domains: [],
            },
          ]
    )
  }

  return (
    <div className="space-y-3 rounded-md border border-border bg-muted/20 p-3.5">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="text-sm font-medium">{t("nodes.form.outbound.routingTitle")}</div>
        {routeMode === "split" && (
          <Button
            type="button"
            variant="outline"
            size="sm"
            className="h-7 px-2.5 text-xs"
            onClick={addRuleGroup}
          >
            <Plus className="mr-1 size-3.5" />
            {t("nodes.form.outbound.addRuleGroupBtn")}
          </Button>
        )}
      </div>

      <div className="grid gap-3 sm:grid-cols-2">
        <div className="space-y-1">
          <Label htmlFor={`${baseId}-route-mode`} className="text-xs">
            {t("nodes.form.outbound.routeMode")}
          </Label>
          <Select
            value={routeMode}
            onValueChange={(v) => {
              const nextMode = (v ?? "none") as OutboundRouteMode
              if (nextMode === "split") {
                const groups = deriveRuleGroups(routing, defaultTarget)
                onUpdateRouting({
                  mode: nextMode,
                  target: groups[0]?.target || defaultTarget,
                  rules: groups,
                })
              } else {
                const nextTarget =
                  nextMode === "global" && !routing.target ? defaultTarget : routing.target || ""
                onUpdateRouting({ mode: nextMode, target: nextTarget })
              }
            }}
          >
            <SelectTrigger id={`${baseId}-route-mode`} className="h-8 w-full bg-background text-xs">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="none">{t("nodes.form.outbound.routeModeNone")}</SelectItem>
              <SelectItem value="split">{t("nodes.form.outbound.routeModeSplit")}</SelectItem>
              <SelectItem value="global">{t("nodes.form.outbound.routeModeGlobal")}</SelectItem>
            </SelectContent>
          </Select>
        </div>

        {routeMode === "global" && (
          <div className="space-y-1">
            <Label htmlFor={`${baseId}-global-target`} className="text-xs">
              {t("nodes.form.outbound.routeTarget")}
            </Label>
            {enabledOutboundNames.length > 0 ? (
              <Select
                value={routing.target || ""}
                onValueChange={(v) => onUpdateRouting({ target: v ?? "" })}
              >
                <SelectTrigger
                  id={`${baseId}-global-target`}
                  className="h-8 w-full bg-background font-mono text-xs"
                >
                  <SelectValue placeholder={t("nodes.form.outbound.routeTargetPlaceholder")} />
                </SelectTrigger>
                <SelectContent>
                  {enabledOutboundNames.map((name) => (
                    <SelectItem key={name} value={name}>
                      {name}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            ) : (
              <Input
                id={`${baseId}-global-target`}
                value={routing.target || ""}
                onChange={(e) => onUpdateRouting({ target: e.target.value })}
                placeholder={t("nodes.form.outbound.routeTargetPlaceholder")}
                className="h-8 bg-background font-mono text-xs"
              />
            )}
          </div>
        )}

        {routeMode === "split" && (
          <div className="space-y-1">
            <Label htmlFor={`${baseId}-fallback-target`} className="text-xs">
              {t("nodes.form.outbound.fallbackTarget")}
            </Label>
            <Select
              value={routing.fallback_target || FALLBACK_DEFAULT}
              onValueChange={(v) =>
                onUpdateRouting({
                  fallback_target: !v || v === FALLBACK_DEFAULT ? "" : v,
                })
              }
            >
              <SelectTrigger
                id={`${baseId}-fallback-target`}
                className="h-8 w-full bg-background font-mono text-xs"
              >
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value={FALLBACK_DEFAULT}>
                  {t("nodes.form.outbound.fallbackDefault")}
                </SelectItem>
                {selectableTargets.map((name) => (
                  <SelectItem key={name} value={name}>
                    {name}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
        )}
      </div>

      {routeMode === "split" && (
        <div className="space-y-3 pt-1">
          {ruleGroups.map((group, idx) => {
            const geoSitesText = (group.geo_sites ?? []).join(", ")
            const domainsText = (group.custom_domains ?? []).join("\n")
            return (
              <div key={idx} className="space-y-3 rounded-md border border-border bg-card p-3">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div className="flex items-center gap-2">
                    <Badge variant="secondary" className="font-mono text-[11px] tabular-nums">
                      #{idx + 1}
                    </Badge>
                    <Label htmlFor={`${baseId}-group-${idx}-target`} className="text-xs">
                      {t("nodes.form.outbound.routeTarget")}
                    </Label>
                    {selectableTargets.length > 0 ? (
                      <Select
                        value={group.target || ""}
                        onValueChange={(v) => updateGroup(idx, { target: v ?? "" })}
                      >
                        <SelectTrigger
                          id={`${baseId}-group-${idx}-target`}
                          className="h-7 w-44 bg-background font-mono text-xs"
                        >
                          <SelectValue
                            placeholder={t("nodes.form.outbound.routeTargetPlaceholder")}
                          />
                        </SelectTrigger>
                        <SelectContent>
                          {selectableTargets.map((name) => (
                            <SelectItem key={name} value={name}>
                              {name}
                            </SelectItem>
                          ))}
                        </SelectContent>
                      </Select>
                    ) : (
                      <Input
                        id={`${baseId}-group-${idx}-target`}
                        value={group.target || ""}
                        onChange={(e) => updateGroup(idx, { target: e.target.value })}
                        placeholder={t("nodes.form.outbound.routeTargetPlaceholder")}
                        className="h-7 w-44 bg-background font-mono text-xs"
                      />
                    )}
                  </div>

                  {ruleGroups.length > 1 && (
                    <Button
                      type="button"
                      variant="ghost"
                      size="icon-sm"
                      className="size-7 text-muted-foreground hover:text-destructive"
                      aria-label={t("nodes.form.outbound.removeRuleGroupAria")}
                      onClick={() => removeRuleGroup(idx)}
                    >
                      <Trash2 className="size-3.5" />
                    </Button>
                  )}
                </div>

                {/* Built-in Presets */}
                <div className="space-y-1.5">
                  <div className="text-xs leading-none font-medium text-muted-foreground">
                    {t("nodes.form.outbound.rulePresets")}
                  </div>
                  <div className="flex flex-wrap gap-1.5">
                    {RULE_PRESET_KEYS.map((preset) => {
                      const active = (group.rule_presets ?? []).includes(preset)
                      return (
                        <Button
                          key={preset}
                          type="button"
                          size="sm"
                          variant={active ? "default" : "outline"}
                          className="h-7 px-2.5 text-xs"
                          onClick={() => toggleGroupList(idx, "rule_presets", preset)}
                        >
                          {t(`nodes.form.outbound.presets.${preset}`)}
                        </Button>
                      )
                    })}
                  </div>
                </div>

                {/* Hub MRS RuleSets */}
                {ruleSets.length > 0 && (
                  <div className="space-y-1.5">
                    <div className="text-xs leading-none font-medium text-muted-foreground">
                      {t("nodes.form.outbound.ruleSetsLabel")}
                    </div>
                    <div className="flex flex-wrap gap-1.5">
                      {ruleSets.map((rs) => {
                        const active = (group.rule_sets ?? []).includes(rs.name)
                        return (
                          <Button
                            key={rs.id}
                            type="button"
                            size="sm"
                            variant={active ? "default" : "outline"}
                            className="h-7 gap-1 px-2.5 font-mono text-xs"
                            onClick={() => toggleGroupList(idx, "rule_sets", rs.name)}
                          >
                            <span>{rs.name}</span>
                            <span className="text-[10px] opacity-70">{rs.behavior}</span>
                          </Button>
                        )
                      })}
                    </div>
                  </div>
                )}

                {/* GeoSite tags */}
                <div className="space-y-1">
                  <Label
                    htmlFor={`${baseId}-group-${idx}-geosites`}
                    className="text-xs text-muted-foreground"
                  >
                    {t("nodes.form.outbound.geoSitesLabel")}
                  </Label>
                  <Input
                    id={`${baseId}-group-${idx}-geosites`}
                    value={geoSitesText}
                    onChange={(e) => {
                      const parsed = e.target.value
                        .split(/[,\s]+/)
                        .map((s) => s.trim())
                        .filter(Boolean)
                      updateGroup(idx, { geo_sites: parsed })
                    }}
                    placeholder={t("nodes.form.outbound.geoSitesPlaceholder")}
                    className="h-8 bg-background font-mono text-xs"
                  />
                </div>

                {/* Custom Domains / Raw Rules */}
                <div className="space-y-1">
                  <Label
                    htmlFor={`${baseId}-group-${idx}-domains`}
                    className="text-xs text-muted-foreground"
                  >
                    {t("nodes.form.outbound.customDomains")}
                  </Label>
                  <Textarea
                    id={`${baseId}-group-${idx}-domains`}
                    value={domainsText}
                    onChange={(e) => {
                      const parsed = e.target.value
                        .split(/\r?\n/)
                        .map((s) => s.trim())
                        .filter(Boolean)
                      updateGroup(idx, { custom_domains: parsed })
                    }}
                    placeholder={t("nodes.form.outbound.customDomainsPlaceholder")}
                    className="field-sizing-fixed min-h-20 resize-y bg-background font-mono text-xs"
                  />
                  <p className="text-xs text-muted-foreground">
                    {t("nodes.form.outbound.customDomainsDesc")}
                  </p>
                </div>
              </div>
            )
          })}
        </div>
      )}
    </div>
  )
}
