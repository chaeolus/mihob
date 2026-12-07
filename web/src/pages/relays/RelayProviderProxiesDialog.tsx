import { useEffect, useMemo, useState } from "react"
import { useTranslation } from "react-i18next"
import { AlertTriangle, RefreshCw, Rss, Search, X } from "lucide-react"
import { EmptyState } from "@/components/common/CommonUI"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table"
import { formatDateTime } from "@/lib/format"
import type { RelayProvider } from "@/lib/types"
import { cn } from "@/lib/utils"

export function RelayProviderProxiesDialog({
  open,
  onOpenChange,
  provider,
  onSync,
  syncing,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  provider: RelayProvider | null
  onSync: () => void
  syncing?: boolean
}) {
  const { t } = useTranslation()
  const [search, setSearch] = useState("")
  const [typeFilter, setTypeFilter] = useState("all")

  useEffect(() => {
    if (!open) {
      setSearch("")
      setTypeFilter("all")
    }
  }, [open])

  const proxies = provider?.proxies ?? []

  const protocolTypes = useMemo(() => {
    const counts = new Map<string, number>()
    for (const px of proxies) {
      const tp = px.type.toLowerCase()
      counts.set(tp, (counts.get(tp) ?? 0) + 1)
    }
    return Array.from(counts.entries()).sort((a, b) => b[1] - a[1])
  }, [proxies])

  const filteredProxies = useMemo(() => {
    const q = search.trim().toLowerCase()
    return proxies.filter((px) => {
      if (typeFilter !== "all" && px.type.toLowerCase() !== typeFilter) {
        return false
      }
      if (!q) return true
      const endpoint = px.server && px.port ? `${px.server}:${px.port}` : px.server || ""
      return (
        px.name.toLowerCase().includes(q) ||
        px.type.toLowerCase().includes(q) ||
        endpoint.toLowerCase().includes(q)
      )
    })
  }, [proxies, search, typeFilter])

  const hasFilter = Boolean(search.trim()) || typeFilter !== "all"

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="flex h-[min(640px,86vh)] flex-col gap-0 overflow-hidden p-0 sm:max-w-2xl">
        <DialogHeader className="shrink-0 border-b border-border px-6 pt-5 pb-4">
          <DialogTitle className="flex flex-wrap items-center gap-2 pr-6">
            <Rss className="size-4 text-muted-foreground" />
            <span className="truncate">{provider?.name ?? ""}</span>
            {provider && (
              <>
                <Badge variant="outline" className="text-[11px] font-normal">
                  {provider.source_type === "subscription"
                    ? t("relays.providers.sourceSub")
                    : t("relays.providers.sourceYAML")}
                </Badge>
                <Badge variant="secondary" className="text-[11px] font-normal tabular-nums">
                  {t("relays.providers.proxyCount", { count: proxies.length })}
                </Badge>
              </>
            )}
          </DialogTitle>
        </DialogHeader>

        {/* Toolbar */}
        <div className="flex shrink-0 flex-wrap items-center gap-2.5 border-b border-border bg-muted/20 px-6 py-3">
          <div className="relative min-w-0 flex-1">
            <Search className="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-muted-foreground" />
            <Input
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              placeholder={t("relays.providerProxies.searchPlaceholder")}
              className="h-8 pl-8 pr-7 text-xs"
            />
            {search && (
              <button
                type="button"
                onClick={() => setSearch("")}
                aria-label={t("common.clearSearch")}
                className="absolute top-1/2 right-2 -translate-y-1/2 rounded-sm p-0.5 text-muted-foreground hover:text-foreground"
              >
                <X className="size-3.5" />
              </button>
            )}
          </div>

          {protocolTypes.length > 1 && (
            <Select value={typeFilter} onValueChange={(v) => setTypeFilter(v ?? "all")}>
              <SelectTrigger className="h-8 w-36 text-xs">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="all">{t("relays.providerProxies.allTypes")}</SelectItem>
                {protocolTypes.map(([tp, count]) => (
                  <SelectItem key={tp} value={tp}>
                    {tp.toUpperCase()} ({count})
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          )}

          <Button
            type="button"
            variant="outline"
            size="sm"
            className="h-8 gap-1.5 text-xs"
            disabled={Boolean(syncing) || !provider}
            onClick={onSync}
          >
            <RefreshCw className={cn("size-3.5", syncing && "animate-spin")} />
            {t("relays.providers.sync")}
          </Button>
        </div>

        {provider?.last_error && (
          <div className="flex shrink-0 items-start gap-2 border-b border-destructive/30 bg-destructive/10 px-6 py-2.5 text-xs text-destructive">
            <AlertTriangle className="mt-0.5 size-3.5 shrink-0" />
            <span className="break-all">{provider.last_error}</span>
          </div>
        )}

        {/* Body */}
        <div className="min-h-0 flex-1 overflow-y-auto px-6 py-4">
          {!filteredProxies.length ? (
            <EmptyState
              icon={<Rss className="size-5" />}
              title={
                hasFilter ? t("relays.emptySearchTitle") : t("relays.providerProxies.emptyTitle")
              }
              description={
                hasFilter ? t("relays.emptySearchDesc") : t("relays.providerProxies.emptyDesc")
              }
            />
          ) : (
            <div className="rounded-lg border border-border bg-card">
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead className="w-12 text-center">#</TableHead>
                    <TableHead>{t("relays.providerProxies.colName")}</TableHead>
                    <TableHead className="w-28">{t("relays.providerProxies.colType")}</TableHead>
                    <TableHead>{t("relays.providerProxies.colEndpoint")}</TableHead>
                    <TableHead className="w-16 text-center">UDP</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {filteredProxies.map((px, idx) => (
                    <TableRow key={px.name}>
                      <TableCell className="text-center text-xs text-muted-foreground tabular-nums">
                        {idx + 1}
                      </TableCell>
                      <TableCell className="max-w-56 truncate font-medium text-foreground">
                        {px.name}
                      </TableCell>
                      <TableCell>
                        <Badge variant="outline" className="font-mono text-[10px] uppercase">
                          {px.type}
                        </Badge>
                      </TableCell>
                      <TableCell className="font-mono text-xs text-muted-foreground tabular-nums">
                        {px.server ? (px.port ? `${px.server}:${px.port}` : px.server) : "-"}
                      </TableCell>
                      <TableCell className="text-center">
                        {px.udp ? (
                          <Badge variant="secondary" className="text-[10px] font-normal">
                            UDP
                          </Badge>
                        ) : (
                          <span className="text-xs text-muted-foreground">-</span>
                        )}
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            </div>
          )}
        </div>

        <DialogFooter className="flex shrink-0 items-center justify-between gap-2 border-t border-border px-6 py-3.5 sm:justify-between">
          <div className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground tabular-nums">
            <span>
              {t("relays.providerProxies.showingCount", {
                shown: filteredProxies.length,
                total: proxies.length,
              })}
            </span>
            {provider?.last_sync_at && (
              <>
                <span>·</span>
                <span>
                  {t("relays.providerProxies.lastSync", {
                    time: formatDateTime(provider.last_sync_at),
                  })}
                </span>
              </>
            )}
          </div>
          <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
            {t("common.close")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
