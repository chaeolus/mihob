import { type Control, type UseFormReturn, useWatch } from "react-hook-form"
import { useTranslation } from "react-i18next"
import {
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from "@/components/ui/form"
import { Input } from "@/components/ui/input"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import type { RelayPool } from "@/lib/types"
import type { RouteFormValues } from "./relayRouteSchema"

export function RelayExternalEntryFields({
  form,
  pools,
}: {
  form: UseFormReturn<RouteFormValues>
  pools: RelayPool[]
}) {
  const { t } = useTranslation()
  const poolIdVal = useWatch({ control: form.control, name: "pool_id" }) ?? "none"
  const selectedPool =
    poolIdVal && poolIdVal !== "none" ? pools.find((p) => String(p.id) === poolIdVal) : undefined

  return (
    <>
      <FormField
        control={form.control}
        name="pool_id"
        render={({ field }) => (
          <FormItem>
            <FormLabel>{t("relays.routeForm.pool")}</FormLabel>
            <Select value={field.value} onValueChange={field.onChange}>
              <FormControl>
                <SelectTrigger className="w-full">
                  <SelectValue />
                </SelectTrigger>
              </FormControl>
              <SelectContent>
                <SelectItem value="none">{t("relays.routeForm.poolNone")}</SelectItem>
                {pools.map((p) => (
                  <SelectItem key={p.id} value={String(p.id)}>
                    {p.name}
                    {p.default_host ? ` (${p.default_host})` : ""}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
            <FormDescription>{t("relays.routeForm.poolDesc")}</FormDescription>
            <FormMessage />
          </FormItem>
        )}
      />

      <div className="grid items-start gap-3 sm:grid-cols-3">
        <FormField
          control={form.control}
          name="entry_host"
          render={({ field }) => (
            <FormItem className="sm:col-span-2">
              <FormLabel>{t("relays.routeForm.entryHost")}</FormLabel>
              <FormControl>
                <Input
                  placeholder={
                    selectedPool?.default_host || t("relays.routeForm.entryHostPlaceholder")
                  }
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
          name="entry_port"
          render={({ field }) => (
            <FormItem>
              <FormLabel>{t("relays.routeForm.entryPort")}</FormLabel>
              <FormControl>
                <Input
                  type="number"
                  min={1}
                  max={65535}
                  className="font-mono tabular-nums"
                  {...field}
                />
              </FormControl>
              <FormMessage />
            </FormItem>
          )}
        />
      </div>
    </>
  )
}

export function RelayExternalShareHostField({ control }: { control: Control<RouteFormValues> }) {
  const { t } = useTranslation()

  return (
    <FormField
      control={control}
      name="share_host"
      render={({ field }) => (
        <FormItem>
          <FormLabel>{t("relays.routeForm.shareHost")}</FormLabel>
          <FormControl>
            <Input placeholder="ddns.example.com" className="font-mono text-xs" {...field} />
          </FormControl>
          <FormMessage />
        </FormItem>
      )}
    />
  )
}
