import { useEffect, useMemo, useState } from "react"
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { useForm } from "react-hook-form"
import { useTranslation } from "react-i18next"
import { zodResolver } from "@hookform/resolvers/zod"
import { Loader2, RotateCcw, ShieldCheck, X } from "lucide-react"
import { toast } from "sonner"
import { z } from "zod"
import { ErrorState } from "@/components/common/CommonUI"
import { PasswordInput } from "@/components/common/FormControls"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import {
  Form,
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from "@/components/ui/form"
import { Input } from "@/components/ui/input"
import { Separator } from "@/components/ui/separator"
import { Skeleton } from "@/components/ui/skeleton"
import { api, queryKeys } from "@/lib/api"

const DEFAULT_AGENT_IMAGE = "ghcr.io/tom2almighty/mihob-agent:latest"
const DEFAULT_WATCHTOWER_IMAGE = "nickfedor/watchtower:latest"

type DeploymentFormValues = {
  agent_image: string
  watchtower_image: string
  acme_email?: string
  cf_api_token?: string
  github_token?: string
}

export function DeploymentTab() {
  const { t } = useTranslation()
  const qc = useQueryClient()
  const [clearCfToken, setClearCfToken] = useState(false)
  const [clearGithubToken, setClearGithubToken] = useState(false)

  const query = useQuery({
    queryKey: queryKeys.settings,
    queryFn: api.getSettings,
  })

  const schema = useMemo(
    () =>
      z.object({
        agent_image: z.string().trim().min(1, t("settings.validation.agentImageRequired")),
        watchtower_image: z
          .string()
          .trim()
          .min(1, t("settings.validation.watchtowerImageRequired")),
        acme_email: z.string().trim().optional(),
        cf_api_token: z.string().trim().optional(),
        github_token: z.string().trim().optional(),
      }),
    [t]
  )

  const form = useForm<DeploymentFormValues>({
    resolver: zodResolver(schema),
    defaultValues: {
      agent_image: DEFAULT_AGENT_IMAGE,
      watchtower_image: DEFAULT_WATCHTOWER_IMAGE,
      acme_email: "",
      cf_api_token: "",
      github_token: "",
    },
  })

  useEffect(() => {
    if (query.data) {
      form.reset({
        agent_image: query.data.agent_image || DEFAULT_AGENT_IMAGE,
        watchtower_image: query.data.watchtower_image || DEFAULT_WATCHTOWER_IMAGE,
        acme_email: query.data.acme_email || "",
        cf_api_token: "",
        github_token: "",
      })
      setClearCfToken(false)
      setClearGithubToken(false)
    }
  }, [query.data, form])

  const saveMutation = useMutation({
    mutationFn: (v: DeploymentFormValues) =>
      api.updateSettings({
        agent_image: v.agent_image.trim(),
        watchtower_image: v.watchtower_image.trim(),
        acme_email: (v.acme_email || "").trim(),
        cf_api_token: clearCfToken ? "" : v.cf_api_token?.trim() || "",
        clear_cf_api_token: clearCfToken,
        github_token: clearGithubToken ? "" : v.github_token?.trim() || "",
        clear_github_token: clearGithubToken,
      }),
    onSuccess: (updated) => {
      setClearCfToken(false)
      setClearGithubToken(false)
      qc.setQueryData(queryKeys.settings, updated)
      qc.invalidateQueries({ queryKey: queryKeys.settings })
      qc.invalidateQueries({ queryKey: queryKeys.mihomoLatest })
      toast.success(t("settings.toastSaved"))
    },
    onError: (err: Error) => toast.error(err.message),
  })

  const isDirty = form.formState.isDirty || clearCfToken || clearGithubToken
  const hasSavedCfToken = Boolean(query.data?.has_cf_api_token) && !clearCfToken
  const hasSavedGithubToken = Boolean(query.data?.has_github_token) && !clearGithubToken

  return (
    <div className="space-y-5">
      <div className="space-y-1">
        <h2 className="text-base font-semibold text-foreground">{t("settings.tabs.deployment")}</h2>
        <p className="text-sm text-muted-foreground">{t("settings.deployment.desc")}</p>
      </div>

      <Separator />

      {query.isError ? (
        <ErrorState message={query.error.message} onRetry={() => query.refetch()} />
      ) : query.isLoading ? (
        <div className="space-y-4">
          <Skeleton className="h-10 w-full" />
          <Skeleton className="h-10 w-full" />
          <Skeleton className="h-10 w-full" />
        </div>
      ) : (
        <Form {...form}>
          <form
            noValidate
            onSubmit={form.handleSubmit((v) => saveMutation.mutate(v))}
            className="space-y-5"
          >
            <FormField
              control={form.control}
              name="agent_image"
              render={({ field }) => (
                <FormItem>
                  <div className="flex items-center justify-between gap-2">
                    <FormLabel>{t("settings.agentImage")}</FormLabel>
                    <Button
                      type="button"
                      variant="ghost"
                      size="sm"
                      className="h-7 px-2 text-xs text-muted-foreground hover:text-foreground"
                      onClick={() =>
                        form.setValue("agent_image", DEFAULT_AGENT_IMAGE, {
                          shouldDirty: true,
                          shouldValidate: true,
                        })
                      }
                    >
                      {t("settings.useDefaultImage")}
                    </Button>
                  </div>
                  <FormControl>
                    <Input className="font-mono text-xs sm:text-sm" {...field} />
                  </FormControl>
                  <FormDescription>{t("settings.agentImageDesc")}</FormDescription>
                  <FormMessage />
                </FormItem>
              )}
            />

            <FormField
              control={form.control}
              name="watchtower_image"
              render={({ field }) => (
                <FormItem>
                  <div className="flex items-center justify-between gap-2">
                    <FormLabel>{t("settings.watchtowerImage")}</FormLabel>
                    <Button
                      type="button"
                      variant="ghost"
                      size="sm"
                      className="h-7 px-2 text-xs text-muted-foreground hover:text-foreground"
                      onClick={() =>
                        form.setValue("watchtower_image", DEFAULT_WATCHTOWER_IMAGE, {
                          shouldDirty: true,
                          shouldValidate: true,
                        })
                      }
                    >
                      {t("settings.useDefaultImage")}
                    </Button>
                  </div>
                  <FormControl>
                    <Input className="font-mono text-xs sm:text-sm" {...field} />
                  </FormControl>
                  <FormDescription>{t("settings.watchtowerImageDesc")}</FormDescription>
                  <FormMessage />
                </FormItem>
              )}
            />

            <FormField
              control={form.control}
              name="acme_email"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t("settings.acmeEmail")}</FormLabel>
                  <FormControl>
                    <Input type="email" placeholder="ops@example.com" {...field} />
                  </FormControl>
                  <FormDescription>{t("settings.acmeEmailDesc")}</FormDescription>
                  <FormMessage />
                </FormItem>
              )}
            />

            <Separator />

            <FormField
              control={form.control}
              name="cf_api_token"
              render={({ field }) => (
                <FormItem>
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <div className="flex flex-wrap items-center gap-2">
                      <FormLabel>{t("settings.cfApiToken")}</FormLabel>
                      {hasSavedCfToken && (
                        <Badge variant="secondary" className="gap-1 font-mono text-xs font-normal">
                          <ShieldCheck className="size-3 text-success" />
                          {t("settings.cfApiTokenSavedBadge", {
                            masked: query.data?.cf_api_token_masked || "****",
                          })}
                        </Badge>
                      )}
                      {clearCfToken && (
                        <Badge variant="outline" className="text-xs font-normal text-destructive">
                          {t("settings.tokenClearPending")}
                        </Badge>
                      )}
                    </div>
                    {hasSavedCfToken && (
                      <Button
                        type="button"
                        variant="ghost"
                        size="sm"
                        className="h-7 px-2 text-xs text-muted-foreground hover:text-destructive"
                        onClick={() => {
                          setClearCfToken(true)
                          form.setValue("cf_api_token", "")
                        }}
                      >
                        <X className="mr-1 size-3" />
                        {t("settings.cfApiTokenClear")}
                      </Button>
                    )}
                  </div>
                  <FormControl>
                    <PasswordInput
                      autoComplete="off"
                      placeholder={
                        hasSavedCfToken
                          ? t("settings.cfApiTokenKeepPlaceholder")
                          : t("settings.cfApiTokenPlaceholder")
                      }
                      className="font-mono text-xs sm:text-sm"
                      {...field}
                      onChange={(e) => {
                        if (clearCfToken && e.target.value) {
                          setClearCfToken(false)
                        }
                        field.onChange(e)
                      }}
                    />
                  </FormControl>
                  <FormDescription>{t("settings.cfApiTokenDesc")}</FormDescription>
                  <FormMessage />
                </FormItem>
              )}
            />

            <Separator />

            <FormField
              control={form.control}
              name="github_token"
              render={({ field }) => (
                <FormItem>
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <div className="flex items-center gap-2">
                      <FormLabel>{t("settings.githubToken")}</FormLabel>
                      {hasSavedGithubToken && (
                        <Badge variant="secondary" className="font-mono text-xs font-normal">
                          {t("settings.githubTokenSavedBadge", {
                            masked: query.data?.github_token_masked || "****",
                          })}
                        </Badge>
                      )}
                      {clearGithubToken && (
                        <Badge variant="outline" className="text-xs font-normal text-destructive">
                          {t("settings.githubTokenClearPending")}
                        </Badge>
                      )}
                    </div>
                    {hasSavedGithubToken && (
                      <Button
                        type="button"
                        variant="ghost"
                        size="sm"
                        className="h-7 px-2 text-xs text-muted-foreground hover:text-destructive"
                        onClick={() => {
                          setClearGithubToken(true)
                          form.setValue("github_token", "")
                        }}
                      >
                        <X className="mr-1 size-3" />
                        {t("settings.githubTokenClear")}
                      </Button>
                    )}
                  </div>
                  <FormControl>
                    <PasswordInput
                      autoComplete="off"
                      placeholder={
                        hasSavedGithubToken
                          ? t("settings.githubTokenKeepPlaceholder")
                          : t("settings.githubTokenPlaceholder")
                      }
                      className="font-mono text-xs sm:text-sm"
                      {...field}
                      onChange={(e) => {
                        if (clearGithubToken && e.target.value) {
                          setClearGithubToken(false)
                        }
                        field.onChange(e)
                      }}
                    />
                  </FormControl>
                  <FormDescription>{t("settings.githubTokenDesc")}</FormDescription>
                  <FormMessage />
                </FormItem>
              )}
            />

            <div className="flex items-center justify-between gap-2 border-t border-border pt-4">
              <div>
                {isDirty && (
                  <Badge variant="secondary" className="text-xs font-normal">
                    {t("settings.unsavedChanges")}
                  </Badge>
                )}
              </div>
              <div className="flex items-center gap-2">
                {isDirty && (
                  <Button
                    type="button"
                    variant="ghost"
                    size="sm"
                    onClick={() => {
                      form.reset()
                      setClearCfToken(false)
                      setClearGithubToken(false)
                    }}
                    disabled={saveMutation.isPending}
                  >
                    <RotateCcw className="mr-1.5 size-3.5" />
                    {t("settings.discardChanges")}
                  </Button>
                )}
                <Button type="submit" size="sm" disabled={saveMutation.isPending}>
                  {saveMutation.isPending && <Loader2 className="mr-1.5 size-4 animate-spin" />}
                  {t("settings.saveSettings")}
                </Button>
              </div>
            </div>
          </form>
        </Form>
      )}
    </div>
  )
}
