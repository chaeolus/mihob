import i18n, { normalizeLanguage } from "./i18n"

export const GB = 1024 * 1024 * 1024

export function formatBytes(bytes: number): string {
  if (!bytes || bytes <= 0) return "0 B"
  const units = ["B", "KB", "MB", "GB", "TB", "PB"]
  const i = Math.min(Math.floor(Math.log(bytes) / Math.log(1024)), units.length - 1)
  const val = bytes / 1024 ** i
  return `${val >= 100 ? val.toFixed(0) : val >= 10 ? val.toFixed(1) : val.toFixed(2)} ${units[i]}`
}

export function formatBytesCompact(bytes: number): string {
  if (!bytes || bytes <= 0) return "0B"
  const units = ["B", "KB", "MB", "GB", "TB", "PB"]
  const i = Math.min(Math.floor(Math.log(bytes) / Math.log(1024)), units.length - 1)
  const val = bytes / 1024 ** i
  return `${val >= 100 ? val.toFixed(0) : val >= 10 ? val.toFixed(1) : val.toFixed(2)}${units[i]}`
}

export function formatRate(bytesPerSec: number): string {
  return `${formatBytes(bytesPerSec)}/s`
}

const dateTimeFormatterCache = new Map<string, Intl.DateTimeFormat>()
const dateShortFormatterCache = new Map<string, Intl.DateTimeFormat>()

function getDateTimeFormatter(lng: string): Intl.DateTimeFormat {
  let fmt = dateTimeFormatterCache.get(lng)
  if (!fmt) {
    fmt = new Intl.DateTimeFormat(lng, {
      year: "numeric",
      month: "2-digit",
      day: "2-digit",
      hour: "2-digit",
      minute: "2-digit",
    })
    dateTimeFormatterCache.set(lng, fmt)
  }
  return fmt
}

function getDateShortFormatter(lng: string): Intl.DateTimeFormat {
  let fmt = dateShortFormatterCache.get(lng)
  if (!fmt) {
    fmt = new Intl.DateTimeFormat(lng, {
      year: "numeric",
      month: "2-digit",
      day: "2-digit",
    })
    dateShortFormatterCache.set(lng, fmt)
  }
  return fmt
}

export function formatDateTime(iso: string | null | undefined, locale?: string): string {
  if (!iso) return i18n.t("common.neverExpires")
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return "-"
  const lng = normalizeLanguage(locale || i18n.resolvedLanguage || i18n.language)
  return getDateTimeFormatter(lng).format(d)
}

export function formatDateShort(iso: string | null | undefined, locale?: string): string {
  if (!iso) return i18n.t("common.permanent")
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return "-"
  const lng = normalizeLanguage(locale || i18n.resolvedLanguage || i18n.language)
  return getDateShortFormatter(lng).format(d)
}

export function toLocalDateInput(iso: string | null | undefined): string {
  if (!iso) return ""
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return ""
  const y = d.getFullYear()
  const m = String(d.getMonth() + 1).padStart(2, "0")
  const day = String(d.getDate()).padStart(2, "0")
  return `${y}-${m}-${day}`
}

export function daysUntil(iso: string | null | undefined): number | null {
  if (!iso) return null
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return null
  return Math.ceil((d.getTime() - Date.now()) / (1000 * 60 * 60 * 24))
}

export function bytesToGB(bytes: number): number {
  if (!bytes || bytes <= 0) return 0
  return Math.round((bytes / GB) * 100) / 100
}

export function gbToBytes(gb: number): number {
  if (!gb || gb <= 0) return 0
  return Math.round(gb * GB)
}

export function getUserDisplayName(user: { username: string; remark?: string | null }): string {
  const remark = user.remark?.trim()
  return remark || user.username
}

export function formatDuration(seconds: number): string {
  if (!seconds || seconds <= 0) return "0s"
  const s = Math.floor(seconds)
  const days = Math.floor(s / 86400)
  const hours = Math.floor((s % 86400) / 3600)
  const mins = Math.floor((s % 3600) / 60)
  const secs = s % 60
  if (days > 0) return `${days}d ${hours}h`
  if (hours > 0) return `${hours}h ${mins}m`
  if (mins > 0) return `${mins}m ${secs}s`
  return `${secs}s`
}
