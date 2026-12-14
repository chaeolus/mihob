import { enUS, zhCN } from "date-fns/locale"
import { Calendar } from "@/components/ui/calendar"

export function DatePickerCalendar({
  lang,
  selectedDate,
  currentYear,
  onSelect,
}: {
  lang: "zh-CN" | "en-US"
  selectedDate?: Date
  currentYear: number
  onSelect: (date: Date | undefined) => void
}) {
  return (
    <Calendar
      mode="single"
      locale={lang === "zh-CN" ? zhCN : enUS}
      captionLayout="dropdown"
      selected={selectedDate}
      defaultMonth={selectedDate ?? new Date()}
      startMonth={new Date(currentYear - 1, 0)}
      endMonth={new Date(currentYear + 20, 11)}
      onSelect={onSelect}
    />
  )
}
