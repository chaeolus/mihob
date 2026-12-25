import { zodResolver } from "@hookform/resolvers/zod"
import { useMutation } from "@tanstack/react-query"
import { Loader2, Pencil } from "lucide-react"
import { useEffect, useMemo, useState } from "react"
import { useForm } from "react-hook-form"
import { useTranslation } from "react-i18next"
import { toast } from "sonner"
import { z } from "zod"
import { PasswordInput } from "@/components/common/FormControls"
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
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from "@/components/ui/form"
import { Input } from "@/components/ui/input"
import { Separator } from "@/components/ui/separator"
import { api, setStoredToken } from "@/lib/api"
import { useAuth } from "@/lib/auth"
import { cn } from "@/lib/utils"

function getPasswordStrength(pw: string): 0 | 1 | 2 | 3 {
  if (!pw) return 0
  let score = 0
  if (pw.length >= 6) score++
  if (pw.length >= 10 && /[a-zA-Z]/.test(pw) && /\d/.test(pw)) score++
  if (pw.length >= 12 && /[^a-zA-Z0-9]/.test(pw)) score++
  return Math.max(1, Math.min(3, score)) as 1 | 2 | 3
}

type PasswordFormValues = {
  old_password: string
  new_password: string
  confirm_password: string
}

type UsernameFormValues = {
  new_username: string
  current_password: string
}

export function SecurityTab() {
  const { t } = useTranslation()
  const { admin, loginSuccess } = useAuth()
  const [usernameDialogOpen, setUsernameDialogOpen] = useState(false)

  const pwSchema = useMemo(
    () =>
      z
        .object({
          old_password: z.string().min(1, t("settings.validation.oldPwRequired")),
          new_password: z.string().min(6, t("settings.validation.newPwMin")),
          confirm_password: z.string().min(1, t("settings.validation.confirmPwRequired")),
        })
        .refine((d) => d.new_password === d.confirm_password, {
          message: t("settings.validation.pwMismatch"),
          path: ["confirm_password"],
        }),
    [t]
  )

  const usernameSchema = useMemo(
    () =>
      z.object({
        new_username: z
          .string()
          .trim()
          .regex(/^[a-zA-Z0-9._-]{3,32}$/, t("settings.validation.usernameFormat")),
        current_password: z.string().min(1, t("settings.validation.oldPwRequired")),
      }),
    [t]
  )

  const pwForm = useForm<PasswordFormValues>({
    resolver: zodResolver(pwSchema),
    defaultValues: {
      old_password: "",
      new_password: "",
      confirm_password: "",
    },
  })

  const usernameForm = useForm<UsernameFormValues>({
    resolver: zodResolver(usernameSchema),
    defaultValues: {
      new_username: admin?.username || "",
      current_password: "",
    },
  })

  useEffect(() => {
    if (usernameDialogOpen) {
      usernameForm.reset({
        new_username: admin?.username || "",
        current_password: "",
      })
    }
  }, [usernameDialogOpen, admin?.username, usernameForm])

  const pwMutation = useMutation({
    mutationFn: (v: PasswordFormValues) =>
      api.changePassword({ old_password: v.old_password, new_password: v.new_password }),
    onSuccess: (res) => {
      if (res.token) {
        setStoredToken(res.token)
      }
      pwForm.reset()
      toast.success(t("settings.toastPwUpdated"))
    },
    onError: (err: Error) => toast.error(err.message),
  })

  const usernameMutation = useMutation({
    mutationFn: (v: UsernameFormValues) =>
      api.changeUsername({
        new_username: v.new_username.trim(),
        current_password: v.current_password,
      }),
    onSuccess: (res) => {
      loginSuccess(res.token, res.admin)
      setUsernameDialogOpen(false)
      toast.success(t("settings.toastUsernameUpdated"))
    },
    onError: (err: Error) => toast.error(err.message),
  })

  const watchedNewPw = pwForm.watch("new_password")
  const pwStrength = getPasswordStrength(watchedNewPw || "")

  return (
    <div className="space-y-6">
      <div className="space-y-1">
        <h2 className="text-base font-semibold text-foreground">{t("settings.pwCardTitle")}</h2>
        <p className="text-sm text-muted-foreground">{t("settings.pwCardDesc")}</p>
      </div>

      <Separator />

      <div className="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-border bg-muted/30 p-3.5">
        <div className="flex items-center gap-3">
          <div className="flex size-9 items-center justify-center rounded-full bg-primary text-sm font-semibold text-primary-foreground">
            {(admin?.username || "A").slice(0, 1).toUpperCase()}
          </div>
          <div>
            <div className="text-xs text-muted-foreground">{t("settings.currentAccountLabel")}</div>
            <div className="flex items-center gap-2">
              <span className="font-mono text-sm font-medium text-foreground">
                {admin?.username || "admin"}
              </span>
              <Badge variant="secondary" className="text-[11px] font-normal">
                {t("settings.adminRoleBadge")}
              </Badge>
            </div>
          </div>
        </div>
        <Button
          type="button"
          variant="outline"
          size="sm"
          onClick={() => setUsernameDialogOpen(true)}
        >
          <Pencil className="mr-1.5 size-3.5" />
          {t("settings.changeUsernameBtn")}
        </Button>
      </div>

      <Form {...pwForm}>
        <form
          noValidate
          onSubmit={pwForm.handleSubmit((v) => pwMutation.mutate(v))}
          className="space-y-5"
        >
          <FormField
            control={pwForm.control}
            name="old_password"
            render={({ field }) => (
              <FormItem>
                <FormLabel>{t("settings.oldPassword")}</FormLabel>
                <FormControl>
                  <PasswordInput autoComplete="current-password" {...field} />
                </FormControl>
                <FormMessage />
              </FormItem>
            )}
          />

          <div className="grid items-start gap-4 sm:grid-cols-2">
            <FormField
              control={pwForm.control}
              name="new_password"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t("settings.newPassword")}</FormLabel>
                  <FormControl>
                    <PasswordInput autoComplete="new-password" {...field} />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />

            <FormField
              control={pwForm.control}
              name="confirm_password"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t("settings.confirmPassword")}</FormLabel>
                  <FormControl>
                    <PasswordInput autoComplete="new-password" {...field} />
                  </FormControl>
                  <FormMessage />
                </FormItem>
              )}
            />
          </div>

          {pwStrength > 0 && (
            <div className="space-y-1.5">
              <div className="grid grid-cols-3 gap-1.5">
                {[1, 2, 3].map((step) => (
                  <div
                    key={step}
                    className={cn(
                      "h-1.5 rounded-full transition-colors",
                      pwStrength >= step
                        ? pwStrength === 1
                          ? "bg-destructive"
                          : pwStrength === 2
                            ? "bg-warning"
                            : "bg-success"
                        : "bg-muted"
                    )}
                  />
                ))}
              </div>
              <p className="text-xs text-muted-foreground">
                {pwStrength === 1
                  ? t("settings.pwStrengthWeak")
                  : pwStrength === 2
                    ? t("settings.pwStrengthMedium")
                    : t("settings.pwStrengthStrong")}
              </p>
            </div>
          )}

          <div className="flex items-center justify-end border-t border-border pt-4">
            <Button type="submit" size="sm" disabled={pwMutation.isPending}>
              {pwMutation.isPending && <Loader2 className="mr-1.5 size-4 animate-spin" />}
              {t("settings.updatePassword")}
            </Button>
          </div>
        </form>
      </Form>

      {/* Change Username Dialog */}
      <Dialog open={usernameDialogOpen} onOpenChange={setUsernameDialogOpen}>
        <DialogContent className="sm:max-w-md">
          <DialogHeader>
            <DialogTitle>{t("settings.changeUsernameTitle")}</DialogTitle>
            <DialogDescription>{t("settings.changeUsernameDesc")}</DialogDescription>
          </DialogHeader>
          <Form {...usernameForm}>
            <form
              noValidate
              onSubmit={usernameForm.handleSubmit((v) => usernameMutation.mutate(v))}
              className="space-y-4"
            >
              <FormField
                control={usernameForm.control}
                name="new_username"
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t("settings.newUsername")}</FormLabel>
                    <FormControl>
                      <Input
                        autoComplete="username"
                        className="font-mono text-sm"
                        maxLength={32}
                        {...field}
                      />
                    </FormControl>
                    <FormDescription>{t("settings.newUsernameHint")}</FormDescription>
                    <FormMessage />
                  </FormItem>
                )}
              />
              <FormField
                control={usernameForm.control}
                name="current_password"
                render={({ field }) => (
                  <FormItem>
                    <FormLabel>{t("settings.oldPassword")}</FormLabel>
                    <FormControl>
                      <PasswordInput autoComplete="current-password" {...field} />
                    </FormControl>
                    <FormMessage />
                  </FormItem>
                )}
              />
              <DialogFooter>
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  disabled={usernameMutation.isPending}
                  onClick={() => setUsernameDialogOpen(false)}
                >
                  {t("common.cancel")}
                </Button>
                <Button type="submit" size="sm" disabled={usernameMutation.isPending}>
                  {usernameMutation.isPending && <Loader2 className="mr-1.5 size-4 animate-spin" />}
                  {t("common.save")}
                </Button>
              </DialogFooter>
            </form>
          </Form>
        </DialogContent>
      </Dialog>
    </div>
  )
}
