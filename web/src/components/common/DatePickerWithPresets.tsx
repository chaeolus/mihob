import { CalendarIcon } from "lucide-react"
import { lazy, Suspense, useState } from "react"
import { useTranslation } from "react-i18next"
import { Button } from "@/components/ui/button"
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { Skeleton } from "@/components/ui/skeleton"
import { normalizeLanguage } from "@/lib/i18n"
import { cn } from "@/lib/utils"

const LazyDatePickerCalendar = lazy(() =>
  import("./DatePickerCalendar").then((m) => ({ default: m.DatePickerCalendar }))
)

function parseDateValue(value?: string): Date | undefined {
  if (!value) return undefined
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(value.trim())
  if (!m) return undefined
  const year = Number(m[1])
  const month = Number(m[2]) - 1
  const day = Number(m[3])
  const d = new Date(year, month, day)
  if (d.getFullYear() !== year || d.getMonth() !== month || d.getDate() !== day) {
    return undefined
  }
  return d
}

function formatDateValue(d: Date): string {
  const yyyy = d.getFullYear()
  const mm = String(d.getMonth() + 1).padStart(2, "0")
  const dd = String(d.getDate()).padStart(2, "0")
  return `${yyyy}-${mm}-${dd}`
}

export function DatePickerWithPresets({
  value,
  onChange,
  placeholder,
  id,
}: {
  value?: string
  onChange: (value: string) => void
  placeholder?: string
  id?: string
}) {
  const { t, i18n } = useTranslation()
  const [open, setOpen] = useState(false)
  const [presetKey, setPresetKey] = useState<string>("")
  const selectedDate = parseDateValue(value)
  const isPermanent = !selectedDate
  const normalizedLang = normalizeLanguage(i18n.resolvedLanguage || i18n.language)
  const currentYear = new Date().getFullYear()

  const handlePreset = (val: string | null) => {
    if (!val) return
    setPresetKey(val)
    if (val === "permanent") {
      onChange("")
      setOpen(false)
      return
    }
    const days = Number(val)
    if (!Number.isNaN(days) && days > 0) {
      const target = new Date()
      target.setDate(target.getDate() + days)
      onChange(formatDateValue(target))
      setOpen(false)
    }
  }

  return (
    <Popover
      open={open}
      onOpenChange={(next) => {
        setOpen(next)
        if (next) setPresetKey("")
      }}
      modal
    >
      <PopoverTrigger
        render={
          <Button
            id={id}
            type="button"
            variant="outline"
            className={cn(
              "w-full justify-start font-normal tabular-nums",
              isPermanent && "text-muted-foreground"
            )}
          />
        }
      >
        <CalendarIcon className="mr-2 size-4 shrink-0 text-muted-foreground" />
        <span className="truncate">
          {selectedDate
            ? formatDateValue(selectedDate)
            : (placeholder ?? t("common.datePresets.permanentPlaceholder"))}
        </span>
      </PopoverTrigger>
      <PopoverContent className="flex w-auto flex-col gap-2 p-2.5" align="start">
        <Select value={presetKey} onValueChange={handlePreset}>
          <SelectTrigger className="w-full">
            <SelectValue placeholder={t("common.datePresets.placeholder")} />
          </SelectTrigger>
          <SelectContent alignItemWithTrigger={false}>
            <SelectItem value="7">{t("common.datePresets.plus7d")}</SelectItem>
            <SelectItem value="30">{t("common.datePresets.plus30d")}</SelectItem>
            <SelectItem value="90">{t("common.datePresets.plus90d")}</SelectItem>
            <SelectItem value="180">{t("common.datePresets.plus180d")}</SelectItem>
            <SelectItem value="365">{t("common.datePresets.plus1y")}</SelectItem>
            <SelectItem value="permanent">{t("common.datePresets.permanent")}</SelectItem>
          </SelectContent>
        </Select>
        <div className="rounded-md border border-border">
          {open && (
            <Suspense fallback={<Skeleton className="h-68 w-62" />}>
              <LazyDatePickerCalendar
                lang={normalizedLang}
                selectedDate={selectedDate}
                currentYear={currentYear}
                onSelect={(date) => {
                  onChange(date ? formatDateValue(date) : "")
                  setOpen(false)
                }}
              />
            </Suspense>
          )}
        </div>
      </PopoverContent>
    </Popover>
  )
}
