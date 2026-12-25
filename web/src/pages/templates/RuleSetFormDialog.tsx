import { zodResolver } from "@hookform/resolvers/zod"
import { useMutation, useQueryClient } from "@tanstack/react-query"
import { ArrowDownAZ, Eraser, Loader2, Sparkles, Wand2 } from "lucide-react"
import { useEffect, useMemo, useRef } from "react"
import { useForm } from "react-hook-form"
import { useTranslation } from "react-i18next"
import { toast } from "sonner"
import { z } from "zod"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import {
  Form,
  FormControl,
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
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip"
import { api, queryKeys } from "@/lib/api"
import type { RuleSet } from "@/lib/types"

type RuleSetFormValues = {
  name: string
  behavior: "domain" | "ipcidr"
  description?: string
  rules_text: string
}

function analyzeRuleLines(raw: string) {
  const allLines = raw.split(/\r?\n/)
  const active: string[] = []
  const seen = new Set<string>()
  let duplicates = 0
  let clashRuleSyntaxCount = 0

  for (const line of allLines) {
    const trimmed = line.trim()
    if (!trimmed || trimmed.startsWith("#") || trimmed.startsWith("//")) continue
    active.push(trimmed)
    const key = trimmed.toLowerCase()
    if (seen.has(key)) {
      duplicates++
    } else {
      seen.add(key)
    }
    if (/^(DOMAIN|DOMAIN-SUFFIX|DOMAIN-KEYWORD|IP-CIDR|IP-CIDR6),/i.test(trimmed)) {
      clashRuleSyntaxCount++
    }
  }

  return {
    totalLines: Math.max(allLines.length, 1),
    validCount: active.length,
    uniqueCount: seen.size,
    duplicates,
    clashRuleSyntaxCount,
  }
}

function extractPureMrsEntries(raw: string, behavior: "domain" | "ipcidr"): string {
  const seen = new Set<string>()
  const out: string[] = []
  for (const line of raw.split(/\r?\n/)) {
    let s = line.trim()
    if (!s || s.startsWith("#") || s.startsWith("//")) continue
    if (s.startsWith("- ")) s = s.slice(2).trim()
    s = s.replace(/^['"]|['"]$/g, "").trim()

    const parts = s.split(",").map((p) => p.trim())
    if (parts.length >= 2) {
      const ruleType = parts[0].toUpperCase()
      const payload = parts[1]
      if (behavior === "domain") {
        if (ruleType === "DOMAIN-SUFFIX" && payload) {
          s = payload.startsWith("+.") ? payload : `+.${payload.replace(/^\.+/, "")}`
        } else if (ruleType === "DOMAIN" && payload) {
          s = payload
        }
      } else if ((ruleType === "IP-CIDR" || ruleType === "IP-CIDR6") && payload) {
        s = payload
      }
    }

    const key = s.toLowerCase()
    if (s && !seen.has(key)) {
      seen.add(key)
      out.push(s)
    }
  }
  return out.join("\n")
}

export function RuleSetFormDialog({
  open,
  onOpenChange,
  ruleSet,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  ruleSet: RuleSet | null
}) {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const isEdit = Boolean(ruleSet)
  const gutterRef = useRef<HTMLDivElement>(null)
  const textareaRef = useRef<HTMLTextAreaElement>(null)

  const schema = useMemo(
    () =>
      z.object({
        name: z
          .string()
          .trim()
          .min(1, t("templates.rulesets.validation.nameRequired"))
          .regex(
            /^[a-zA-Z0-9][a-zA-Z0-9._-]{0,63}$/,
            t("templates.rulesets.validation.namePattern")
          ),
        behavior: z.enum(["domain", "ipcidr"]),
        description: z.string().trim().optional(),
        rules_text: z.string().trim().min(1, t("templates.rulesets.validation.rulesRequired")),
      }),
    [t]
  )

  const form = useForm<RuleSetFormValues>({
    resolver: zodResolver(schema),
    defaultValues: {
      name: "",
      behavior: "domain",
      description: "",
      rules_text: "",
    },
  })

  useEffect(() => {
    if (!open) return
    if (ruleSet) {
      form.reset({
        name: ruleSet.name,
        behavior: ruleSet.behavior,
        description: ruleSet.description || "",
        rules_text: ruleSet.rules_text || "",
      })
    } else {
      form.reset({
        name: "",
        behavior: "domain",
        description: "",
        rules_text: "",
      })
    }
  }, [open, ruleSet, form])

  const mutation = useMutation({
    mutationFn: (v: RuleSetFormValues) =>
      isEdit && ruleSet ? api.updateRuleSet(ruleSet.id, v) : api.createRuleSet(v),
    onSuccess: (res) => {
      qc.invalidateQueries({ queryKey: queryKeys.ruleSets })
      if (res.last_error) {
        toast.warning(t("templates.rulesets.toastSavedCompileWarn", { error: res.last_error }))
      } else {
        toast.success(
          isEdit ? t("templates.rulesets.toastUpdated") : t("templates.rulesets.toastCreated")
        )
      }
      onOpenChange(false)
    },
    onError: (err: Error) => toast.error(err.message),
  })

  const behavior = form.watch("behavior")
  const rulesText = form.watch("rules_text") || ""
  const stats = useMemo(() => analyzeRuleLines(rulesText), [rulesText])

  const handleDedupSort = () => {
    const seen = new Set<string>()
    const cleaned: string[] = []
    for (const line of rulesText.split(/\r?\n/)) {
      const trimmed = line.trim()
      if (!trimmed || trimmed.startsWith("#") || trimmed.startsWith("//")) continue
      const key = trimmed.toLowerCase()
      if (!seen.has(key)) {
        seen.add(key)
        cleaned.push(trimmed)
      }
    }
    cleaned.sort((a, b) => a.localeCompare(b))
    form.setValue("rules_text", cleaned.join("\n"), { shouldDirty: true, shouldValidate: true })
    toast.success(t("templates.rulesets.dedupSortedToast", { count: cleaned.length }))
  }

  const handleNormalizeClashLines = () => {
    const next = extractPureMrsEntries(rulesText, behavior)
    form.setValue("rules_text", next, { shouldDirty: true, shouldValidate: true })
    toast.success(t("templates.rulesets.normalizedToast"))
  }

  const handleInsertSample = () => {
    const sample =
      behavior === "ipcidr"
        ? "1.1.1.0/24\n8.8.8.8/32\n2606:4700::/32"
        : "+.openai.com\n+.chatgpt.com\n+.anthropic.com\n+.claude.ai"
    const merged = rulesText.trim() ? `${rulesText.trim()}\n${sample}` : sample
    form.setValue("rules_text", merged, { shouldDirty: true, shouldValidate: true })
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent
        expandable
        className="flex h-[min(740px,90vh)] flex-col gap-0 overflow-hidden p-0 sm:max-w-4xl"
      >
        <DialogHeader className="shrink-0 border-b border-border px-6 pt-5 pr-20 pb-4">
          <DialogTitle>
            {isEdit ? t("templates.rulesets.editTitle") : t("templates.rulesets.createTitle")}
          </DialogTitle>
          <DialogDescription>{t("templates.rulesets.dialogDesc")}</DialogDescription>
        </DialogHeader>

        <Form {...form}>
          <form
            id="ruleset-form"
            noValidate
            onSubmit={form.handleSubmit((v) => mutation.mutate(v))}
            className="flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto px-6 py-4"
          >
            <div className="grid shrink-0 items-start gap-4 sm:grid-cols-3">
              <FormField
                control={form.control}
                name="name"
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t("templates.rulesets.name")}</FormLabel>
                    <FormControl>
                      <Input
                        placeholder={t("templates.rulesets.namePlaceholder")}
                        className="font-mono text-xs sm:text-sm"
                        {...field}
                      />
                    </FormControl>
                    <FormMessage />
                  </FormItem>
                )}
              />
              <FormField
                control={form.control}
                name="behavior"
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t("templates.rulesets.behavior")}</FormLabel>
                    <Select
                      value={field.value}
                      onValueChange={(v) => field.onChange((v as "domain" | "ipcidr") || "domain")}
                    >
                      <FormControl>
                        <SelectTrigger className="w-full">
                          <SelectValue />
                        </SelectTrigger>
                      </FormControl>
                      <SelectContent>
                        <SelectItem value="domain">
                          {t("templates.rulesets.behaviorDomain")}
                        </SelectItem>
                        <SelectItem value="ipcidr">
                          {t("templates.rulesets.behaviorIpcidr")}
                        </SelectItem>
                      </SelectContent>
                    </Select>
                    <FormMessage />
                  </FormItem>
                )}
              />
              <FormField
                control={form.control}
                name="description"
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t("templates.form.description")}</FormLabel>
                    <FormControl>
                      <Input placeholder={t("templates.rulesets.descPlaceholder")} {...field} />
                    </FormControl>
                  </FormItem>
                )}
              />
            </div>

            <FormField
              control={form.control}
              name="rules_text"
              render={({ field }) => (
                <FormItem className="flex w-full min-w-0 flex-1 flex-col self-stretch">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <div className="flex flex-wrap items-center gap-2">
                      <FormLabel>{t("templates.rulesets.rulesText")}</FormLabel>
                      <Badge
                        variant="secondary"
                        className="font-mono text-[11px] font-normal tabular-nums"
                      >
                        {t("templates.rulesets.ruleCount", { count: stats.validCount })}
                      </Badge>
                      {stats.duplicates > 0 && (
                        <Badge
                          variant="outline"
                          className="border-warning/40 bg-warning/10 font-mono text-[11px] font-normal text-warning tabular-nums"
                        >
                          {t("templates.rulesets.duplicateCount", { count: stats.duplicates })}
                        </Badge>
                      )}
                    </div>

                    <div className="flex flex-wrap items-center gap-1.5">
                      {stats.clashRuleSyntaxCount > 0 && (
                        <Button
                          type="button"
                          variant="secondary"
                          size="sm"
                          className="h-7 px-2.5 text-xs"
                          onClick={handleNormalizeClashLines}
                        >
                          <Wand2 className="mr-1 size-3.5" />
                          {t("templates.rulesets.normalizeClashBtn")}
                        </Button>
                      )}
                      {!rulesText.trim() && (
                        <Button
                          type="button"
                          variant="outline"
                          size="sm"
                          className="h-7 px-2.5 text-xs"
                          onClick={handleInsertSample}
                        >
                          <Sparkles className="mr-1 size-3.5" />
                          {t("templates.rulesets.insertSampleBtn")}
                        </Button>
                      )}
                      <Tooltip>
                        <TooltipTrigger
                          render={
                            <Button
                              type="button"
                              variant="outline"
                              size="sm"
                              className="h-7 px-2.5 text-xs"
                              disabled={stats.validCount === 0}
                              onClick={handleDedupSort}
                            >
                              <ArrowDownAZ className="mr-1 size-3.5" />
                              {t("templates.rulesets.dedupSortBtn")}
                            </Button>
                          }
                        />
                        <TooltipContent>{t("templates.rulesets.dedupSortTooltip")}</TooltipContent>
                      </Tooltip>
                      {rulesText.trim() && (
                        <Button
                          type="button"
                          variant="ghost"
                          size="sm"
                          className="h-7 px-2 text-xs text-muted-foreground hover:text-destructive"
                          onClick={() =>
                            form.setValue("rules_text", "", {
                              shouldDirty: true,
                              shouldValidate: true,
                            })
                          }
                        >
                          <Eraser className="mr-1 size-3.5" />
                          {t("common.clear")}
                        </Button>
                      )}
                    </div>
                  </div>

                  {/* Full-width line-numbered rules editor matching YamlEditor */}
                  <FormControl>
                    <div className="relative flex min-h-[340px] w-full flex-1 overflow-hidden rounded-md border border-input bg-muted/30 font-mono text-xs transition-colors focus-within:border-ring focus-within:ring-[3px] focus-within:ring-ring/50">
                      <div
                        ref={gutterRef}
                        aria-hidden="true"
                        className="w-11 shrink-0 select-none overflow-hidden border-r border-border/60 bg-muted/40 py-3 pr-2.5 text-right leading-5 text-muted-foreground/60 tabular-nums"
                      >
                        {Array.from({ length: stats.totalLines }, (_, idx) => (
                          <div key={idx}>{idx + 1}</div>
                        ))}
                      </div>
                      <textarea
                        ref={(el) => {
                          textareaRef.current = el
                          field.ref(el)
                        }}
                        name={field.name}
                        value={field.value}
                        onChange={field.onChange}
                        onBlur={field.onBlur}
                        onScroll={() => {
                          if (gutterRef.current && textareaRef.current) {
                            gutterRef.current.scrollTop = textareaRef.current.scrollTop
                          }
                        }}
                        placeholder={
                          behavior === "ipcidr"
                            ? "1.1.1.0/24\n8.8.8.8/32\n2606:4700::/32"
                            : "+.openai.com\n+.example.com\nwww.mydomain.org"
                        }
                        spellCheck={false}
                        autoCapitalize="off"
                        autoComplete="off"
                        autoCorrect="off"
                        className="block h-full min-h-[340px] w-full flex-1 resize-none overflow-auto whitespace-pre bg-transparent p-3 font-mono text-xs leading-5 text-foreground outline-none placeholder:text-muted-foreground/60"
                      />
                    </div>
                  </FormControl>

                  <p className="text-xs text-muted-foreground">
                    {behavior === "ipcidr"
                      ? t("templates.rulesets.syntaxHintIpcidr")
                      : t("templates.rulesets.syntaxHintDomain")}
                  </p>
                  <FormMessage />
                </FormItem>
              )}
            />
          </form>
        </Form>

        <DialogFooter>
          <Button
            variant="outline"
            onClick={() => onOpenChange(false)}
            disabled={mutation.isPending}
          >
            {t("common.cancel")}
          </Button>
          <Button type="submit" form="ruleset-form" disabled={mutation.isPending}>
            {mutation.isPending && <Loader2 className="mr-1.5 size-4 animate-spin" />}
            {t("templates.rulesets.saveAndCompile")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
