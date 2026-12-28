import { CalendarIcon, X } from "lucide-react"
import { lazy, Suspense, useEffect, useState } from "react"
import type { DateRange } from "react-day-picker"
import { useTranslation } from "react-i18next"
import { Button } from "@/components/ui/button"
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover"
import { Skeleton } from "@/components/ui/skeleton"
import { cn } from "@/lib/utils"

const DateRangeCalendar = lazy(() =>
  import("./DateRangeCalendar").then((m) => ({ default: m.DateRangeCalendar }))
)

export interface DateRangeValue {
  start: string
  end: string
}

function formatYMD(d: Date): string {
  const y = d.getFullYear()
  const m = String(d.getMonth() + 1).padStart(2, "0")
  const day = String(d.getDate()).padStart(2, "0")
  return `${y}-${m}-${day}`
}

function parseYMD(v?: string): Date | undefined {
  if (!v) return undefined
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(v.trim())
  if (!m) return undefined
  const d = new Date(Number(m[1]), Number(m[2]) - 1, Number(m[3]))
  return Number.isNaN(d.getTime()) ? undefined : d
}

function addDays(d: Date, delta: number): Date {
  const next = new Date(d)
  next.setDate(next.getDate() + delta)
  return next
}

function startOfMonthDate(d: Date): Date {
  return new Date(d.getFullYear(), d.getMonth(), 1)
}

function endOfMonthDate(d: Date): Date {
  return new Date(d.getFullYear(), d.getMonth() + 1, 0)
}

function subMonthsDate(d: Date, count: number): Date {
  return new Date(d.getFullYear(), d.getMonth() - count, 1)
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
    typeof window !== "undefined" ? window.matchMedia("(min-width: 640px)").matches : true
  )

  useEffect(() => {
    const mql = window.matchMedia("(min-width: 640px)")
    const onChange = (e: MediaQueryListEvent) => setIsDesktop(e.matches)
    setIsDesktop(mql.matches)
    mql.addEventListener("change", onChange)
    return () => mql.removeEventListener("change", onChange)
  }, [])

  useEffect(() => {
    if (open) {
      setDraft(value ? { from: parseYMD(value.start), to: parseYMD(value.end) } : undefined)
    }
  }, [open, value])

  const today = new Date()

  const applyRange = (from: Date, to: Date) => {
    const start = formatYMD(from <= to ? from : to)
    const end = formatYMD(from <= to ? to : from)
    onChange({ start, end })
    setOpen(false)
  }

  const presets: { key: string; label: string; get: () => [Date, Date] }[] = [
    { key: "today", label: t("dashboard.customRange.presetToday"), get: () => [today, today] },
    {
      key: "yesterday",
      label: t("dashboard.customRange.presetYesterday"),
      get: () => {
        const y = addDays(today, -1)
        return [y, y]
      },
    },
    {
      key: "thisMonth",
      label: t("dashboard.customRange.presetThisMonth"),
      get: () => [startOfMonthDate(today), today],
    },
    {
      key: "lastMonth",
      label: t("dashboard.customRange.presetLastMonth"),
      get: () => {
        const prev = subMonthsDate(today, 1)
        return [startOfMonthDate(prev), endOfMonthDate(prev)]
      },
    },
    {
      key: "last90d",
      label: t("dashboard.customRange.presetLast90d"),
      get: () => [addDays(today, -89), today],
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
            {open && (
              <Suspense
                fallback={<Skeleton className={isDesktop ? "h-72 w-[520px]" : "h-72 w-[260px]"} />}
              >
                <DateRangeCalendar
                  language={i18n.resolvedLanguage || i18n.language}
                  numberOfMonths={isDesktop ? 2 : 1}
                  selected={draft}
                  onSelect={setDraft}
                  defaultMonth={draft?.from ?? subMonthsDate(today, isDesktop ? 1 : 0)}
                  maxDate={today}
                />
              </Suspense>
            )}
          </div>
          <div className="flex items-center justify-between gap-2 border-t border-border px-3 py-2">
            <span className="font-mono text-[11px] text-muted-foreground tabular-nums">
              {draft?.from
                ? `${formatYMD(draft.from)} ~ ${formatYMD(draft.to ?? draft.from)}`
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
