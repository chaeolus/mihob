import { enUS, zhCN } from "date-fns/locale"
import type { DateRange } from "react-day-picker"
import { Calendar } from "@/components/ui/calendar"
import { normalizeLanguage } from "@/lib/i18n"

export function DateRangeCalendar({
  language,
  numberOfMonths,
  selected,
  onSelect,
  defaultMonth,
  maxDate,
}: {
  language: string
  numberOfMonths: number
  selected: DateRange | undefined
  onSelect: (next: DateRange | undefined) => void
  defaultMonth: Date
  maxDate: Date
}) {
  const calendarLocale = normalizeLanguage(language) === "zh-CN" ? zhCN : enUS
  return (
    <Calendar
      mode="range"
      locale={calendarLocale}
      numberOfMonths={numberOfMonths}
      selected={selected}
      onSelect={onSelect}
      defaultMonth={defaultMonth}
      disabled={{ after: maxDate }}
    />
  )
}
