import { daysUntil } from "@/lib/format"
import type { Node, RelayPool, RelayProvider } from "@/lib/types"

export function isNodeQuotaExceeded(n?: Node): boolean {
  return Boolean(n && n.traffic_limit > 0 && n.traffic_used >= n.traffic_limit)
}

export function isPoolQuotaExceeded(p?: RelayPool): boolean {
  return Boolean(p && p.traffic_limit > 0 && p.traffic_used >= p.traffic_limit)
}

export function isPoolExpired(p?: RelayPool): boolean {
  if (!p?.expire_at) return false
  const days = daysUntil(p.expire_at)
  return days !== null && days <= 0
}

export function isProviderQuotaExceeded(p?: RelayProvider): boolean {
  return Boolean(
    p && p.traffic_total > 0 && p.traffic_upload + p.traffic_download >= p.traffic_total
  )
}

export function isProviderExpired(p?: RelayProvider): boolean {
  if (!p?.expire_at) return false
  const days = daysUntil(p.expire_at)
  return days !== null && days <= 0
}
