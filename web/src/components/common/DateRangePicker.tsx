import { useEffect, useState } from "react"
import { useTranslation } from "react-i18next"
import { format, isValid, parse, startOfMonth, subDays, subMonths, endOfMonth } from "date-fns"
import { enUS, zhCN } from "date-fns/locale"
import type { DateRange } from "react-day-picker"
import { CalendarIcon, X } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Calendar } from "@/components/ui/calendar"
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover"
import { normalizeLanguage } from "@/lib/i18n"
import { cn } from "@/lib/utils"

export interface DateRangeValue {
  start: string
  end: string
}

function parseYMD(v?: string): Date | undefined {
  if (!v) return undefined
  const parsed = parse(v, "yyyy-MM-dd", new Date())
  return isValid(parsed) ? parsed : undefined
}

export function DateRangePicker({
  value,
  active,
  onChange,
  onClear,
  placeholder,
  align = "end",
  disabled,
}: {
  value: DateRangeValue | null
  active: boolean
  onChange: (next: DateRangeValue) => void
  onClear?: () => void
  placeholder?: string
  align?: "start" | "center" | "end"
  disabled?: boolean
}) {
  const { t, i18n } = useTranslation()
  const [open, setOpen] = useState(false)
  const [draft, setDraft] = useState<DateRange | undefined>(() =>
    value ? { from: parseYMD(value.start), to: parseYMD(value.end) } : undefined
  )
  const [isDesktop, setIsDesktop] = useState(() =>
    typeof window !== "undefined" ? window.innerWidth >= 640 : true
  )

  useEffect(() => {
    const onResize = () => setIsDesktop(window.innerWidth >= 640)
    window.addEventListener("resize", onResize)
    return () => window.removeEventListener("resize", onResize)
  }, [])

  useEffect(() => {
    if (open) {
      setDraft(value ? { from: parseYMD(value.start), to: parseYMD(value.end) } : undefined)
    }
  }, [open, value])

  const calendarLocale =
    normalizeLanguage(i18n.resolvedLanguage || i18n.language) === "zh-CN" ? zhCN : enUS
  const today = new Date()

  const applyRange = (from: Date, to: Date) => {
    const start = format(from <= to ? from : to, "yyyy-MM-dd")
    const end = format(from <= to ? to : from, "yyyy-MM-dd")
    onChange({ start, end })
    setOpen(false)
  }

  const presets: { key: string; label: string; get: () => [Date, Date] }[] = [
    { key: "today", label: t("dashboard.customRange.presetToday"), get: () => [today, today] },
    {
      key: "yesterday",
      label: t("dashboard.customRange.presetYesterday"),
      get: () => {
        const y = subDays(today, 1)
        return [y, y]
      },
    },
    {
      key: "thisMonth",
      label: t("dashboard.customRange.presetThisMonth"),
      get: () => [startOfMonth(today), today],
    },
    {
      key: "lastMonth",
      label: t("dashboard.customRange.presetLastMonth"),
      get: () => {
        const prev = subMonths(today, 1)
        return [startOfMonth(prev), endOfMonth(prev)]
      },
    },
    {
      key: "last90d",
      label: t("dashboard.customRange.presetLast90d"),
      get: () => [subDays(today, 89), today],
    },
  ]

  const canApply = Boolean(draft?.from)
  const displayLabel =
    active && value
      ? value.start === value.end
        ? value.start
        : `${value.start} ~ ${value.end}`
      : (placeholder ?? t("dashboard.customRange.trigger"))

  return (
    <div className="inline-flex items-center gap-1">
      <Popover open={open} onOpenChange={setOpen}>
        <PopoverTrigger
          render={
            <Button
              type="button"
              variant={active ? "secondary" : "outline"}
              size="sm"
              disabled={disabled}
              className={cn(
                "h-8 gap-1.5 text-xs font-normal tabular-nums",
                active &&
                  "border-primary/40 bg-primary/10 font-medium text-primary hover:bg-primary/15"
              )}
            />
          }
        >
          <CalendarIcon className="size-3.5 shrink-0 opacity-80" />
          <span>{displayLabel}</span>
        </PopoverTrigger>
        <PopoverContent align={align} className="w-auto gap-0 p-0">
          <div className="flex flex-wrap gap-1 border-b border-border px-3 py-2">
            {presets.map((p) => (
              <Button
                key={p.key}
                type="button"
                variant="ghost"
                size="xs"
                className="h-6 px-2 text-xs"
                onClick={() => {
                  const [from, to] = p.get()
                  applyRange(from, to)
                }}
              >
                {p.label}
              </Button>
            ))}
          </div>
          <div className="p-2">
            <Calendar
              mode="range"
              locale={calendarLocale}
              numberOfMonths={isDesktop ? 2 : 1}
              selected={draft}
              onSelect={setDraft}
              defaultMonth={draft?.from ?? subMonths(today, isDesktop ? 1 : 0)}
              disabled={{ after: today }}
            />
          </div>
          <div className="flex items-center justify-between gap-2 border-t border-border px-3 py-2">
            <span className="font-mono text-[11px] text-muted-foreground tabular-nums">
              {draft?.from
                ? `${format(draft.from, "yyyy-MM-dd")} ~ ${format(draft.to ?? draft.from, "yyyy-MM-dd")}`
                : t("dashboard.customRange.pickHint")}
            </span>
            <div className="flex items-center gap-1.5">
              {onClear && (
                <Button
                  type="button"
                  variant="ghost"
                  size="xs"
                  onClick={() => {
                    onClear()
                    setOpen(false)
                  }}
                >
                  {t("dashboard.customRange.clear")}
                </Button>
              )}
              <Button
                type="button"
                size="xs"
                disabled={!canApply}
                onClick={() => {
                  if (!draft?.from) return
                  applyRange(draft.from, draft.to ?? draft.from)
                }}
              >
                {t("dashboard.customRange.apply")}
              </Button>
            </div>
          </div>
        </PopoverContent>
      </Popover>
      {active && onClear && (
        <Button
          type="button"
          variant="ghost"
          size="icon"
          className="size-8 text-muted-foreground hover:text-foreground"
          aria-label={t("dashboard.customRange.clear")}
          onClick={onClear}
        >
          <X className="size-3.5" />
        </Button>
      )}
    </div>
  )
}
