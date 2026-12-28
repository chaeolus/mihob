import { BookOpen, ExternalLink } from "lucide-react"
import { useTranslation } from "react-i18next"
import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"

const GITHUB_ICON_PATH =
  "M12 .297c-6.63 0-12 5.373-12 12 0 5.303 3.438 9.8 8.205 11.385.6.113.82-.258.82-.577 0-.285-.01-1.04-.015-2.04-3.338.724-4.042-1.61-4.042-1.61C4.422 18.07 3.633 17.7 3.633 17.7c-1.087-.744.084-.729.084-.729 1.205.084 1.838 1.236 1.838 1.236 1.07 1.835 2.809 1.305 3.495.998.108-.776.417-1.305.76-1.605-2.665-.3-5.466-1.332-5.466-5.93 0-1.31.465-2.38 1.235-3.22-.135-.303-.54-1.523.105-3.176 0 0 1.005-.322 3.3 1.23.96-.267 1.98-.399 3-.405 1.02.006 2.04.138 3 .405 2.28-1.552 3.285-1.23 3.285-1.23.645 1.653.24 2.873.12 3.176.765.84 1.23 1.91 1.23 3.22 0 4.61-2.805 5.625-5.475 5.92.42.36.81 1.096.81 2.22 0 1.606-.015 2.896-.015 3.286 0 .315.21.69.825.57C20.565 22.092 24 17.592 24 12.297c0-6.627-5.373-12-12-12"

function GithubIcon({ className = "size-4" }: { className?: string }) {
  return (
    <svg
      role="img"
      viewBox="0 0 24 24"
      fill="currentColor"
      className={className}
      aria-hidden="true"
    >
      <path d={GITHUB_ICON_PATH} />
    </svg>
  )
}

export function AboutDialog({
  open,
  onOpenChange,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const { t } = useTranslation()

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-xl">
        <DialogHeader>
          <DialogTitle>{t("settings.tabs.about")}</DialogTitle>
          <DialogDescription>{t("settings.projectsCardDesc")}</DialogDescription>
        </DialogHeader>

        <div className="grid gap-3 sm:grid-cols-2">
          <div className="flex flex-col justify-between gap-4 rounded-lg border border-border bg-card p-4">
            <div className="space-y-2">
              <div className="flex items-center gap-2.5">
                <div className="flex size-9 shrink-0 items-center justify-center rounded-lg border border-border bg-background text-foreground">
                  <GithubIcon className="size-5" />
                </div>
                <div className="min-w-0">
                  <div className="truncate text-sm font-semibold text-foreground">mihob</div>
                  <div className="truncate font-mono text-xs text-muted-foreground">
                    tom2almighty/mihob
                  </div>
                </div>
              </div>
              <p className="text-xs leading-relaxed text-muted-foreground">
                {t("settings.projectMihobDesc")}
              </p>
            </div>
            <div className="flex flex-wrap items-center gap-2">
              <Button
                variant="outline"
                size="sm"
                render={
                  <a
                    href="https://github.com/tom2almighty/mihob"
                    target="_blank"
                    rel="noreferrer"
                  />
                }
                nativeButton={false}
              >
                <GithubIcon className="mr-1.5 size-3.5" />
                {t("settings.openGithub")}
                <ExternalLink className="ml-1 size-3 text-muted-foreground" />
              </Button>
              <Button
                variant="ghost"
                size="sm"
                render={
                  <a
                    href="https://github.com/tom2almighty/mihob/releases"
                    target="_blank"
                    rel="noreferrer"
                  />
                }
                nativeButton={false}
              >
                {t("settings.openReleases")}
                <ExternalLink className="ml-1 size-3 text-muted-foreground" />
              </Button>
            </div>
          </div>

          <div className="flex flex-col justify-between gap-4 rounded-lg border border-border bg-card p-4">
            <div className="space-y-2">
              <div className="flex items-center gap-2.5">
                <div className="flex size-9 shrink-0 items-center justify-center rounded-lg border border-border bg-background text-foreground">
                  <GithubIcon className="size-5" />
                </div>
                <div className="min-w-0">
                  <div className="truncate text-sm font-semibold text-foreground">Mihomo</div>
                  <div className="truncate font-mono text-xs text-muted-foreground">
                    MetaCubeX/mihomo
                  </div>
                </div>
              </div>
              <p className="text-xs leading-relaxed text-muted-foreground">
                {t("settings.projectMihomoDesc")}
              </p>
            </div>
            <div className="flex flex-wrap items-center gap-2">
              <Button
                variant="outline"
                size="sm"
                render={
                  <a href="https://github.com/MetaCubeX/mihomo" target="_blank" rel="noreferrer" />
                }
                nativeButton={false}
              >
                <GithubIcon className="mr-1.5 size-3.5" />
                {t("settings.openGithub")}
                <ExternalLink className="ml-1 size-3 text-muted-foreground" />
              </Button>
              <Button
                variant="ghost"
                size="sm"
                render={<a href="https://wiki.metacubex.one/" target="_blank" rel="noreferrer" />}
                nativeButton={false}
              >
                <BookOpen className="mr-1.5 size-3.5" />
                {t("settings.openDocs")}
                <ExternalLink className="ml-1 size-3 text-muted-foreground" />
              </Button>
            </div>
          </div>
        </div>
      </DialogContent>
    </Dialog>
  )
}
