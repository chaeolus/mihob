import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { ExternalLink, Eye, Loader2, RefreshCw } from "lucide-react"
import { useId, useState } from "react"
import { useTranslation } from "react-i18next"
import { toast } from "sonner"
import { CopyButton } from "@/components/common/CommonUI"
import { YamlCodeBlock } from "@/components/common/YamlEditor"
import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { api, queryKeys } from "@/lib/api"
import { getUserDisplayName } from "@/lib/format"
import type { User } from "@/lib/types"

export function UserSubDialog({
  user,
  open,
  onOpenChange,
}: {
  user: User | null
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const { t } = useTranslation()
  const subUrlId = useId()
  const qc = useQueryClient()
  const [previewYAML, setPreviewYAML] = useState<string | null>(null)

  const settingsQuery = useQuery({
    queryKey: queryKeys.settings,
    queryFn: api.getSettings,
    enabled: open,
  })

  const baseURL = (settingsQuery.data?.hub_public_url || window.location.origin).replace(/\/+$/, "")
  const subPath = (settingsQuery.data?.sub_path || "sub").replace(/^\/+|\/+$/g, "") || "sub"
  const subURL = user ? `${baseURL}/${subPath}/${user.sub_token}` : ""

  const rotateMutation = useMutation({
    mutationFn: () => api.rotateUserToken(user!.id),
    onSuccess: (res) => {
      if (user) {
        qc.setQueryData<User[]>(queryKeys.users, (old) =>
          old?.map((u) => (u.id === user.id ? { ...u, sub_token: res.sub_token } : u))
        )
      }
      qc.invalidateQueries({ queryKey: queryKeys.users })
      toast.success(t("users.toastTokenRotated"))
    },
    onError: (err: Error) => toast.error(err.message),
  })

  const previewMutation = useMutation({
    mutationFn: () => api.previewTemplate({ user_id: user!.id }),
    onSuccess: (res) => setPreviewYAML(res.yaml),
    onError: (err: Error) => toast.error(err.message),
  })

  const handleOpenChange = (next: boolean) => {
    if (!next) setPreviewYAML(null)
    onOpenChange(next)
  }

  return (
    <Dialog open={open} onOpenChange={handleOpenChange}>
      <DialogContent
        expandable
        className="flex h-[min(640px,86vh)] flex-col gap-0 overflow-hidden p-0 sm:max-w-2xl"
      >
        <DialogHeader className="shrink-0 border-b border-border px-6 pt-5 pr-20 pb-4">
          <DialogTitle>
            {t("users.sub.title", { username: user ? getUserDisplayName(user) : "" })}
          </DialogTitle>
          <DialogDescription>{t("users.sub.desc")}</DialogDescription>
        </DialogHeader>

        {user && (
          <div className="flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto px-6 py-4">
            <div className="shrink-0 space-y-1.5">
              <Label htmlFor={subUrlId}>{t("users.sub.subUrlLabel")}</Label>
              <div className="flex flex-wrap items-center gap-2">
                <Input
                  id={subUrlId}
                  readOnly
                  value={subURL}
                  className="min-w-0 flex-1 font-mono text-xs"
                />
                <CopyButton
                  value={subURL}
                  label={t("users.sub.copyUrl")}
                  size="sm"
                  variant="outline"
                />
                <Button
                  variant="outline"
                  size="sm"
                  render={<a href={subURL} target="_blank" rel="noreferrer" />}
                  nativeButton={false}
                >
                  <ExternalLink className="mr-1.5 size-3.5" />
                  {t("users.sub.openPage")}
                </Button>
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  disabled={rotateMutation.isPending}
                  onClick={() => rotateMutation.mutate()}
                >
                  <RefreshCw
                    className={`mr-1.5 size-3.5 ${rotateMutation.isPending ? "animate-spin" : ""}`}
                  />
                  {t("users.sub.rotate")}
                </Button>
              </div>
            </div>

            <div className="grid shrink-0 gap-3 rounded-md border border-border bg-muted/30 p-3 sm:grid-cols-2">
              <div className="space-y-1">
                <div className="flex items-center justify-between">
                  <span className="text-xs text-muted-foreground">{t("users.sub.uuidLabel")}</span>
                  <CopyButton value={user.uuid} label={t("users.sub.copyUuid")} />
                </div>
                <p className="truncate font-mono text-xs text-foreground">{user.uuid}</p>
              </div>
              <div className="space-y-1">
                <div className="flex items-center justify-between">
                  <span className="text-xs text-muted-foreground">
                    {t("users.sub.passwordLabel")}
                  </span>
                  <CopyButton value={user.password} label={t("users.sub.copyPassword")} />
                </div>
                <p className="truncate font-mono text-xs text-foreground">{user.password}</p>
              </div>
            </div>

            <div className="flex min-h-0 flex-1 flex-col gap-2">
              <div className="flex shrink-0 items-center justify-between">
                <span className="text-xs font-medium text-foreground">
                  {t("users.sub.previewTitle")}
                </span>
                <div className="flex items-center gap-2">
                  {previewYAML && (
                    <CopyButton
                      value={previewYAML}
                      label={t("users.sub.copyYaml")}
                      size="sm"
                      variant="outline"
                    />
                  )}
                  <Button
                    type="button"
                    size="sm"
                    variant="secondary"
                    disabled={previewMutation.isPending}
                    onClick={() => previewMutation.mutate()}
                  >
                    {previewMutation.isPending ? (
                      <Loader2 className="mr-1.5 size-3.5 animate-spin" />
                    ) : (
                      <Eye className="mr-1.5 size-3.5" />
                    )}
                    {previewYAML ? t("users.sub.rerender") : t("users.sub.previewBtn")}
                  </Button>
                </div>
              </div>
              {previewYAML && <YamlCodeBlock value={previewYAML} className="min-h-50 flex-1" />}
            </div>
          </div>
        )}
      </DialogContent>
    </Dialog>
  )
}
