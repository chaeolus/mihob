import { Pause, Play, Search, Trash2, Unplug } from "lucide-react"
import { useEffect, useMemo, useRef, useState } from "react"
import { useTranslation } from "react-i18next"
import { EmptyState } from "@/components/common/CommonUI"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { Switch } from "@/components/ui/switch"
import { api, getStoredToken, setStoredToken } from "@/lib/api"
import type { Node, NodeLogEvent } from "@/lib/types"
import { cn } from "@/lib/utils"

const MAX_LOG_LINES = 1000

type StreamStatus = "idle" | "connecting" | "connected" | "error"

function levelClass(level: string): string {
  switch (level.toLowerCase()) {
    case "error":
      return "text-destructive"
    case "warning":
    case "warn":
      return "text-warning"
    case "debug":
      return "text-muted-foreground"
    default:
      return "text-primary"
  }
}

function formatLogTime(iso: string): string {
  if (!iso) return ""
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return iso
  return d.toLocaleTimeString(undefined, { hour12: false })
}

export function NodeLogsTab({ node, active }: { node: Node; active: boolean }) {
  const { t } = useTranslation()
  const [level, setLevel] = useState<"debug" | "info" | "warning" | "error">("info")
  const [paused, setPaused] = useState(false)
  const [autoScroll, setAutoScroll] = useState(true)
  const [search, setSearch] = useState("")
  const [status, setStatus] = useState<StreamStatus>("idle")
  const [entriesWithId, setEntriesWithId] = useState<Array<NodeLogEvent & { _id: number }>>([])
  const scrollRef = useRef<HTMLDivElement>(null)
  const nextIdRef = useRef(1)

  useEffect(() => {
    void node.id
    setEntriesWithId([])
  }, [node.id])

  useEffect(() => {
    if (!active || !node.online || paused) {
      setStatus("idle")
      return
    }

    const controller = new AbortController()
    const token = getStoredToken()
    setStatus("connecting")

    const run = async () => {
      let reader: ReadableStreamDefaultReader<Uint8Array> | null = null
      try {
        const res = await fetch(api.getNodeLogsStreamUrl(node.id, level), {
          headers: token ? { Authorization: `Bearer ${token}` } : undefined,
          signal: controller.signal,
        })
        if (res.status === 401) {
          setStoredToken(null)
          window.dispatchEvent(new Event("mihob:unauthorized"))
          return
        }
        if (!res.ok || !res.body) {
          if (!controller.signal.aborted) setStatus("error")
          return
        }
        setStatus("connected")
        reader = res.body.getReader()
        const decoder = new TextDecoder()
        let buffer = ""

        while (!controller.signal.aborted) {
          const { value, done } = await reader.read()
          if (done) break
          buffer += decoder.decode(value, { stream: true })
          const parts = buffer.split("\n\n")
          buffer = parts.pop() ?? ""
          const batch: Array<NodeLogEvent & { _id: number }> = []
          for (const block of parts) {
            for (const line of block.split("\n")) {
              if (!line.startsWith("data:")) continue
              const jsonText = line.slice(5).trim()
              if (!jsonText) continue
              try {
                const ev = JSON.parse(jsonText) as NodeLogEvent
                batch.push({ ...ev, _id: nextIdRef.current++ })
              } catch {
                // ignore malformed SSE line
              }
            }
          }
          if (batch.length > 0) {
            setEntriesWithId((prev) => {
              const merged = [...prev, ...batch]
              return merged.length > MAX_LOG_LINES
                ? merged.slice(merged.length - MAX_LOG_LINES)
                : merged
            })
          }
        }
        if (!controller.signal.aborted) setStatus("idle")
      } catch {
        if (!controller.signal.aborted) setStatus("error")
      } finally {
        if (reader) {
          void reader.cancel().catch(() => {})
        }
      }
    }

    void run()
    return () => {
      controller.abort()
    }
  }, [active, node.id, node.online, level, paused])

  const filtered = useMemo(() => {
    const q = search.trim().toLowerCase()
    if (!q) return entriesWithId
    return entriesWithId.filter(
      (item) => item.payload.toLowerCase().includes(q) || item.level.toLowerCase().includes(q)
    )
  }, [entriesWithId, search])

  const lastEntryId = filtered.length > 0 ? filtered[filtered.length - 1]._id : 0
  useEffect(() => {
    if (!autoScroll || !scrollRef.current || lastEntryId === 0) return
    scrollRef.current.scrollTop = scrollRef.current.scrollHeight
  }, [lastEntryId, autoScroll])

  if (!node.online) {
    return (
      <EmptyState
        icon={<Unplug className="size-5" />}
        title={t("nodeDetail.offlineTitle")}
        description={t("nodeDetail.offlineDesc")}
      />
    )
  }

  return (
    <div className="space-y-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-2">
          <Select
            value={level}
            onValueChange={(v) => setLevel((v as "debug" | "info" | "warning" | "error") || "info")}
          >
            <SelectTrigger size="sm" className="w-28 text-xs">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="debug">debug</SelectItem>
              <SelectItem value="info">info</SelectItem>
              <SelectItem value="warning">warning</SelectItem>
              <SelectItem value="error">error</SelectItem>
            </SelectContent>
          </Select>

          <div className="relative w-64">
            <Search className="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-muted-foreground" />
            <Input
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              placeholder={t("nodeDetail.logs.searchPlaceholder")}
              className="h-8 pl-8 text-xs"
            />
          </div>

          <Badge
            variant={status === "connected" ? "secondary" : "outline"}
            className={cn(
              "text-xs",
              status === "connected" && "bg-success/15 text-success",
              status === "error" && "border-destructive/40 text-destructive"
            )}
          >
            {status === "connected"
              ? t("nodeDetail.logs.statusConnected")
              : status === "connecting"
                ? t("nodeDetail.logs.statusConnecting")
                : status === "error"
                  ? t("nodeDetail.logs.statusError")
                  : t("nodeDetail.logs.statusPaused")}
          </Badge>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <label className="flex items-center gap-1.5 text-xs text-muted-foreground">
            <Switch size="sm" checked={autoScroll} onCheckedChange={setAutoScroll} />
            <span>{t("nodeDetail.logs.autoScroll")}</span>
          </label>
          <Button type="button" variant="outline" size="sm" onClick={() => setPaused((p) => !p)}>
            {paused ? <Play className="mr-1.5 size-3.5" /> : <Pause className="mr-1.5 size-3.5" />}
            {paused ? t("nodeDetail.logs.resume") : t("nodeDetail.logs.pause")}
          </Button>
          <Button
            type="button"
            variant="outline"
            size="sm"
            disabled={entriesWithId.length === 0}
            onClick={() => setEntriesWithId([])}
          >
            <Trash2 className="mr-1.5 size-3.5" />
            {t("nodeDetail.logs.clear")}
          </Button>
        </div>
      </div>

      <div
        ref={scrollRef}
        className="h-[min(560px,62vh)] overflow-y-auto rounded-lg border border-border bg-muted/30 p-3 font-mono text-xs leading-relaxed"
      >
        {filtered.length === 0 ? (
          <div className="flex h-full items-center justify-center text-muted-foreground">
            {status === "connected" ? t("nodeDetail.logs.waiting") : t("nodeDetail.logs.empty")}
          </div>
        ) : (
          <div className="space-y-1">
            {filtered.map((item) => (
              <div
                key={item._id}
                className="flex items-start gap-2 break-all rounded px-1.5 py-0.5 hover:bg-muted/60"
              >
                <span className="shrink-0 text-muted-foreground tabular-nums">
                  {formatLogTime(item.time)}
                </span>
                <span
                  className={cn("w-14 shrink-0 font-semibold uppercase", levelClass(item.level))}
                >
                  {item.level}
                </span>
                <span className="min-w-0 flex-1 text-foreground">{item.payload}</span>
              </div>
            ))}
          </div>
        )}
      </div>
    </div>
  )
}
