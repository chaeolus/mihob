import { ChevronDown, ChevronRight, Dices } from "lucide-react"
import { useMemo } from "react"
import { type UseFormReturn, useWatch } from "react-hook-form"
import { useTranslation } from "react-i18next"
import { Button } from "@/components/ui/button"
import { FormControl, FormField, FormItem, FormLabel, FormMessage } from "@/components/ui/form"
import { Input } from "@/components/ui/input"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip"
import type { Inbound, Node, RelayRoute } from "@/lib/types"
import { computeUsedPorts, pickRandomFreePort, type RouteFormValues } from "./relayRouteSchema"

export function RelayNodeEntryFields({
  form,
  isEdit,
  routeId,
  nodes,
  allInbounds,
  allRoutes,
}: {
  form: UseFormReturn<RouteFormValues>
  isEdit: boolean
  routeId?: number
  nodes: Node[]
  allInbounds: Inbound[]
  allRoutes: RelayRoute[]
}) {
  const { t } = useTranslation()

  return (
    <div className="grid items-start gap-3 sm:grid-cols-3">
      <FormField
        control={form.control}
        name="entry_node_id"
        render={({ field }) => (
          <FormItem className="sm:col-span-2">
            <FormLabel>{t("relays.routeForm.entryNode")}</FormLabel>
            <Select
              value={field.value}
              onValueChange={(nextId) => {
                field.onChange(nextId)
                if (nextId && !isEdit) {
                  const nextPort = pickRandomFreePort(
                    computeUsedPorts(nextId, allInbounds, allRoutes, routeId)
                  )
                  form.setValue("entry_port", nextPort)
                }
              }}
            >
              <FormControl>
                <SelectTrigger className="w-full">
                  <SelectValue placeholder={t("relays.routeForm.selectNode")} />
                </SelectTrigger>
              </FormControl>
              <SelectContent>
                {nodes.map((n) => (
                  <SelectItem key={n.id} value={String(n.id)}>
                    {n.name}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
            <FormMessage />
          </FormItem>
        )}
      />

      <FormField
        control={form.control}
        name="entry_port"
        render={({ field }) => (
          <FormItem>
            <FormLabel>{t("relays.routeForm.entryPort")}</FormLabel>
            <div className="flex gap-1.5">
              <FormControl>
                <Input
                  type="number"
                  min={1}
                  max={65535}
                  className="font-mono tabular-nums"
                  {...field}
                />
              </FormControl>
              <Tooltip>
                <TooltipTrigger
                  render={
                    <Button
                      type="button"
                      variant="outline"
                      size="icon"
                      className="shrink-0"
                      aria-label={t("relays.routeForm.randomPortAria")}
                      onClick={() => {
                        const free = pickRandomFreePort(
                          computeUsedPorts(
                            form.getValues("entry_node_id"),
                            allInbounds,
                            allRoutes,
                            routeId
                          )
                        )
                        form.setValue("entry_port", free, { shouldValidate: true })
                      }}
                    >
                      <Dices className="size-4" />
                    </Button>
                  }
                />
                <TooltipContent>{t("relays.routeForm.randomPortTooltip")}</TooltipContent>
              </Tooltip>
            </div>
            <FormMessage />
          </FormItem>
        )}
      />
    </div>
  )
}

export function RelayNodeAdvancedFields({
  form,
  nodes,
  allInbounds,
  open,
  onToggle,
}: {
  form: UseFormReturn<RouteFormValues>
  nodes: Node[]
  allInbounds: Inbound[]
  open: boolean
  onToggle: () => void
}) {
  const { t } = useTranslation()
  const [entryNodeId = "", exitNodeId = "none", targetInboundId = ""] = useWatch({
    control: form.control,
    name: ["entry_node_id", "exit_node_id", "target_inbound_id"],
  })

  const exitInbounds = useMemo(() => {
    if (!exitNodeId || exitNodeId === "none") return []
    return allInbounds.filter(
      (i) => String(i.node_id) === exitNodeId && i.enabled && String(i.id) !== targetInboundId
    )
  }, [allInbounds, exitNodeId, targetInboundId])

  return (
    <div className="rounded-lg border border-border">
      <button
        type="button"
        onClick={onToggle}
        className="flex w-full items-center justify-between px-3.5 py-2.5 text-left text-xs font-medium text-foreground transition-colors hover:bg-muted/40"
      >
        <span className="flex items-center gap-1.5">
          {open ? (
            <ChevronDown className="size-3.5 text-muted-foreground" />
          ) : (
            <ChevronRight className="size-3.5 text-muted-foreground" />
          )}
          {t("relays.routeForm.advancedToggle")}
        </span>
      </button>

      {open && (
        <div className="space-y-3 border-t border-border px-3.5 py-3">
          <div className="grid items-start gap-3 sm:grid-cols-2">
            <FormField
              control={form.control}
              name="exit_node_id"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t("relays.routeForm.exitNode")}</FormLabel>
                  <Select
                    value={field.value}
                    onValueChange={(v) => {
                      field.onChange(v)
                      form.setValue("exit_inbound_id", "auto")
                    }}
                  >
                    <FormControl>
                      <SelectTrigger className="w-full">
                        <SelectValue />
                      </SelectTrigger>
                    </FormControl>
                    <SelectContent>
                      <SelectItem value="none">{t("relays.routeForm.exitNodeDirect")}</SelectItem>
                      {nodes
                        .filter((n) => String(n.id) !== entryNodeId)
                        .map((n) => (
                          <SelectItem key={n.id} value={String(n.id)}>
                            {n.name}
                          </SelectItem>
                        ))}
                    </SelectContent>
                  </Select>
                  <FormMessage />
                </FormItem>
              )}
            />

            {exitNodeId && exitNodeId !== "none" && (
              <FormField
                control={form.control}
                name="exit_inbound_id"
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t("relays.routeForm.exitInbound")}</FormLabel>
                    <Select value={field.value} onValueChange={field.onChange}>
                      <FormControl>
                        <SelectTrigger className="w-full">
                          <SelectValue />
                        </SelectTrigger>
                      </FormControl>
                      <SelectContent>
                        <SelectItem value="auto">
                          {t("relays.routeForm.exitInboundAuto")}
                        </SelectItem>
                        {exitInbounds.map((inb) => (
                          <SelectItem key={inb.id} value={String(inb.id)}>
                            {inb.name} (:{inb.port})
                          </SelectItem>
                        ))}
                      </SelectContent>
                    </Select>
                    <FormMessage />
                  </FormItem>
                )}
              />
            )}
          </div>

          <div className="grid items-start gap-3 sm:grid-cols-3">
            <FormField
              control={form.control}
              name="share_host"
              render={({ field }) => (
                <FormItem className="sm:col-span-2">
                  <FormLabel>{t("relays.routeForm.shareHost")}</FormLabel>
                  <FormControl>
                    <Input
                      placeholder="ddns.example.com"
                      className="font-mono text-xs"
                      {...field}
                    />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />

            <FormField
              control={form.control}
              name="network"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t("relays.routeForm.network")}</FormLabel>
                  <Select value={field.value} onValueChange={field.onChange}>
                    <FormControl>
                      <SelectTrigger className="w-full">
                        <SelectValue />
                      </SelectTrigger>
                    </FormControl>
                    <SelectContent>
                      <SelectItem value="tcp,udp">TCP + UDP</SelectItem>
                      <SelectItem value="tcp">TCP</SelectItem>
                      <SelectItem value="udp">UDP</SelectItem>
                    </SelectContent>
                  </Select>
                  <FormMessage />
                </FormItem>
              )}
            />
          </div>

          <FormField
            control={form.control}
            name="entry_listen"
            render={({ field }) => (
              <FormItem>
                <FormLabel>{t("relays.routeForm.entryListen")}</FormLabel>
                <FormControl>
                  <Input placeholder="0.0.0.0" className="font-mono text-xs" {...field} />
                </FormControl>
                <FormMessage />
              </FormItem>
            )}
          />
        </div>
      )}
    </div>
  )
}
