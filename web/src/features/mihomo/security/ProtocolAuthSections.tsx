import { KeyRound } from "lucide-react"
import type { UseFormReturn } from "react-hook-form"
import { useTranslation } from "react-i18next"
import { FormSwitchCard } from "@/components/common/FormControls"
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
import type { Protocol } from "@/lib/types"
import type { InboundFormValues } from "@/pages/nodes/inboundSchema"

export function ProtocolAuthSections({
  form,
  protocol,
  keygenLoading,
  onGenerateSSKey,
  onGenerateSecret,
  onGenerateSudokuV2,
}: {
  form: UseFormReturn<InboundFormValues>
  protocol: Protocol
  keygenLoading: boolean
  onGenerateSSKey: () => void
  onGenerateSecret: (field: "snell_psk" | "sudoku_key") => void
  onGenerateSudokuV2: () => void
}) {
  const { t } = useTranslation()
  const ssCipher = form.watch("ss_cipher")
  const snellVersion = Number(form.watch("snell_version") || 4)
  const snellV6UserKey = Boolean(form.watch("snell_v6_userkey"))
  const sudokuVersion = form.watch("sudoku_version") === 1 ? 1 : 2

  return (
    <>
      {protocol === "vmess" && (
        <div className="grid gap-3 rounded-md border border-border bg-muted/30 p-3 sm:grid-cols-2">
          <FormField
            control={form.control}
            name="cipher"
            render={({ field }) => (
              <FormItem>
                <FormLabel>{t("nodes.inbound.fields.vmessCipher")}</FormLabel>
                <Select value={field.value || "auto"} onValueChange={field.onChange}>
                  <FormControl>
                    <SelectTrigger className="w-full bg-background">
                      <SelectValue />
                    </SelectTrigger>
                  </FormControl>
                  <SelectContent>
                    <SelectItem value="auto">auto</SelectItem>
                    <SelectItem value="aes-128-gcm">aes-128-gcm</SelectItem>
                    <SelectItem value="chacha20-poly1305">chacha20-poly1305</SelectItem>
                    <SelectItem value="none">none</SelectItem>
                    <SelectItem value="zero">zero</SelectItem>
                  </SelectContent>
                </Select>
              </FormItem>
            )}
          />
          <FormField
            control={form.control}
            name="alter_id"
            render={({ field }) => (
              <FormItem>
                <FormLabel>{t("nodes.inbound.fields.vmessAlterId")}</FormLabel>
                <FormControl>
                  <Input
                    type="number"
                    min={0}
                    placeholder="0"
                    className="bg-background tabular-nums"
                    {...field}
                  />
                </FormControl>
              </FormItem>
            )}
          />
        </div>
      )}

      {protocol === "vless" && (
        <div className="grid gap-3 rounded-md border border-border bg-muted/30 p-3 sm:grid-cols-2">
          <FormField
            control={form.control}
            name="vless_decryption"
            render={({ field }) => (
              <FormItem>
                <FormLabel>{t("nodes.inbound.fields.vlessDecryption")}</FormLabel>
                <FormControl>
                  <Input
                    className="bg-background font-mono text-xs"
                    placeholder={t("nodes.inbound.fields.vlessDecryptionPlaceholder")}
                    {...field}
                  />
                </FormControl>
              </FormItem>
            )}
          />
          <FormField
            control={form.control}
            name="vless_encryption"
            render={({ field }) => (
              <FormItem>
                <FormLabel>{t("nodes.inbound.fields.vlessEncryption")}</FormLabel>
                <FormControl>
                  <Input
                    className="bg-background font-mono text-xs"
                    placeholder={t("nodes.inbound.fields.vlessEncryptionPlaceholder")}
                    {...field}
                  />
                </FormControl>
              </FormItem>
            )}
          />
        </div>
      )}

      {protocol === "shadowsocks" && (
        <div className="space-y-3 rounded-md border border-border bg-muted/30 p-3">
          <FormField
            control={form.control}
            name="ss_cipher"
            render={({ field }) => (
              <FormItem>
                <FormLabel>{t("nodes.inbound.fields.ssCipher")}</FormLabel>
                <Select
                  value={field.value || "2022-blake3-aes-128-gcm"}
                  onValueChange={field.onChange}
                >
                  <FormControl>
                    <SelectTrigger className="w-full bg-background">
                      <SelectValue />
                    </SelectTrigger>
                  </FormControl>
                  <SelectContent>
                    <SelectItem value="2022-blake3-aes-128-gcm">2022-blake3-aes-128-gcm</SelectItem>
                    <SelectItem value="2022-blake3-aes-256-gcm">2022-blake3-aes-256-gcm</SelectItem>
                    <SelectItem value="aes-256-gcm">aes-256-gcm</SelectItem>
                    <SelectItem value="chacha20-ietf-poly1305">chacha20-ietf-poly1305</SelectItem>
                  </SelectContent>
                </Select>
              </FormItem>
            )}
          />
          {(ssCipher || "").startsWith("2022-") && (
            <FormField
              control={form.control}
              name="ss_server_password"
              render={({ field }) => (
                <FormItem>
                  <div className="flex items-center justify-between">
                    <FormLabel>{t("nodes.inbound.fields.ssServerPassword")}</FormLabel>
                    <Button
                      type="button"
                      variant="outline"
                      size="sm"
                      disabled={keygenLoading}
                      onClick={onGenerateSSKey}
                    >
                      <KeyRound className="mr-1.5 size-3.5" />
                      {t("nodes.inbound.fields.generatePsk")}
                    </Button>
                  </div>
                  <FormControl>
                    <Input className="bg-background font-mono text-xs" {...field} />
                  </FormControl>
                </FormItem>
              )}
            />
          )}
        </div>
      )}

      {protocol === "mieru" && (
        <p className="rounded-md border border-border bg-muted/30 p-3 text-xs text-muted-foreground">
          {t("nodes.inbound.fields.mieruSecurityHint")}
        </p>
      )}

      {protocol === "shadowquic" && (
        <div className="space-y-3 rounded-md border border-border bg-muted/30 p-3">
          <div className="text-xs font-medium text-foreground">
            {t("nodes.inbound.fields.shadowquicJlsTitle")}
          </div>
          <div className="grid gap-3 sm:grid-cols-3">
            <FormField
              control={form.control}
              name="shadowquic_jls_addr"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t("nodes.inbound.fields.shadowquicJlsAddr")}</FormLabel>
                  <FormControl>
                    <Input
                      className="bg-background"
                      placeholder="www.microsoft.com:443"
                      {...field}
                    />
                  </FormControl>
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name="shadowquic_jls_sni"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t("nodes.inbound.fields.shadowquicJlsSni")}</FormLabel>
                  <FormControl>
                    <Input className="bg-background" placeholder="www.microsoft.com" {...field} />
                  </FormControl>
                </FormItem>
              )}
            />
            <FormField
              control={form.control}
              name="shadowquic_jls_proxy"
              render={({ field }) => (
                <FormItem>
                  <FormLabel>{t("nodes.inbound.fields.shadowquicJlsProxy")}</FormLabel>
                  <FormControl>
                    <Input
                      placeholder="DIRECT"
                      className="bg-background font-mono text-xs"
                      {...field}
                    />
                  </FormControl>
                </FormItem>
              )}
            />
          </div>
          <FormField
            control={form.control}
            name="shadowquic_zero_rtt"
            render={({ field }) => (
              <FormItem>
                <FormControl>
                  <FormSwitchCard
                    label={t("nodes.inbound.fields.shadowquicZeroRtt")}
                    checked={Boolean(field.value)}
                    onCheckedChange={field.onChange}
                  />
                </FormControl>
              </FormItem>
            )}
          />
        </div>
      )}

      {protocol === "snell" && (
        <div className="space-y-3 rounded-md border border-border bg-muted/30 p-3">
          <FormField
            control={form.control}
            name="snell_version"
            render={({ field }) => (
              <FormItem>
                <FormLabel>{t("nodes.inbound.fields.snellVersion")}</FormLabel>
                <Select
                  value={String(field.value || 4)}
                  onValueChange={(v) => field.onChange(Number(v))}
                >
                  <FormControl>
                    <SelectTrigger className="w-full bg-background">
                      <SelectValue />
                    </SelectTrigger>
                  </FormControl>
                  <SelectContent>
                    <SelectItem value="6">v6</SelectItem>
                    <SelectItem value="5">v5</SelectItem>
                    <SelectItem value="4">v4</SelectItem>
                    <SelectItem value="3">v3</SelectItem>
                    <SelectItem value="2">v2</SelectItem>
                    <SelectItem value="1">v1</SelectItem>
                  </SelectContent>
                </Select>
              </FormItem>
            )}
          />
          <FormField
            control={form.control}
            name="snell_psk"
            render={({ field }) => (
              <FormItem>
                <div className="flex items-center justify-between">
                  <FormLabel>{t("nodes.inbound.fields.snellPsk")}</FormLabel>
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    disabled={keygenLoading}
                    onClick={() => onGenerateSecret("snell_psk")}
                  >
                    <KeyRound className="mr-1.5 size-3.5" />
                    {t("nodes.inbound.fields.generatePsk")}
                  </Button>
                </div>
                <FormControl>
                  <Input className="bg-background font-mono text-xs" {...field} />
                </FormControl>
              </FormItem>
            )}
          />
          {snellVersion === 6 && (
            <FormField
              control={form.control}
              name="snell_v6_userkey"
              render={({ field }) => (
                <FormItem>
                  <FormControl>
                    <FormSwitchCard
                      label={t("nodes.inbound.fields.snellV6UserKey")}
                      description={t("nodes.inbound.fields.snellV6UserKeyDesc")}
                      checked={Boolean(field.value)}
                      onCheckedChange={field.onChange}
                    />
                  </FormControl>
                </FormItem>
              )}
            />
          )}
          {!(snellVersion === 6 && snellV6UserKey) && (
            <p className="text-xs text-muted-foreground">
              {t("nodes.inbound.fields.sharedSecretHint")}
            </p>
          )}
        </div>
      )}

      {protocol === "sudoku" && (
        <div className="space-y-3 rounded-md border border-border bg-muted/30 p-3">
          <FormField
            control={form.control}
            name="sudoku_version"
            render={({ field }) => (
              <FormItem>
                <FormLabel>{t("nodes.inbound.fields.sudokuVersion")}</FormLabel>
                <Select
                  value={String(field.value === 1 ? 1 : 2)}
                  onValueChange={(v) => {
                    const nextVer = Number(v) === 1 ? 1 : 2
                    field.onChange(nextVer)
                    form.setValue("sudoku_key", "")
                    form.setValue("sudoku_server_public_key", "")
                    form.setValue("sudoku_disable_http_mask", nextVer === 2)
                    if (
                      nextVer === 2 &&
                      form.getValues("sudoku_table_type") !== "prefer_ascii" &&
                      form.getValues("sudoku_table_type") !== "prefer_entropy"
                    ) {
                      form.setValue("sudoku_table_type", "prefer_ascii")
                    }
                  }}
                >
                  <FormControl>
                    <SelectTrigger className="w-full bg-background">
                      <SelectValue />
                    </SelectTrigger>
                  </FormControl>
                  <SelectContent>
                    <SelectItem value="2">{t("nodes.inbound.fields.sudokuVersionV2")}</SelectItem>
                    <SelectItem value="1">{t("nodes.inbound.fields.sudokuVersionV1")}</SelectItem>
                  </SelectContent>
                </Select>
              </FormItem>
            )}
          />

          {sudokuVersion === 2 ? (
            <>
              <div className="flex items-center justify-between gap-2">
                <span className="text-xs font-medium text-foreground">
                  {t("nodes.inbound.fields.sudokuV2KeysTitle")}
                </span>
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  disabled={keygenLoading}
                  onClick={onGenerateSudokuV2}
                >
                  <KeyRound className="mr-1.5 size-3.5" />
                  {t("nodes.inbound.fields.generateKeypair")}
                </Button>
              </div>
              <div className="grid items-start gap-3 sm:grid-cols-2">
                <FormField
                  control={form.control}
                  name="sudoku_key"
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t("nodes.inbound.fields.sudokuV2PrivateKey")}</FormLabel>
                      <FormControl>
                        <Input className="bg-background font-mono text-xs" {...field} />
                      </FormControl>
                    </FormItem>
                  )}
                />
                <FormField
                  control={form.control}
                  name="sudoku_server_public_key"
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t("nodes.inbound.fields.sudokuV2PublicKey")}</FormLabel>
                      <FormControl>
                        <Input className="bg-background font-mono text-xs" readOnly {...field} />
                      </FormControl>
                    </FormItem>
                  )}
                />
              </div>
              <div className="grid items-start gap-3 sm:grid-cols-2">
                <FormField
                  control={form.control}
                  name="sudoku_table_type"
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t("nodes.inbound.fields.sudokuTableType")}</FormLabel>
                      <Select value={field.value || "prefer_ascii"} onValueChange={field.onChange}>
                        <FormControl>
                          <SelectTrigger className="w-full bg-background">
                            <SelectValue />
                          </SelectTrigger>
                        </FormControl>
                        <SelectContent>
                          <SelectItem value="prefer_ascii">prefer_ascii</SelectItem>
                          <SelectItem value="prefer_entropy">prefer_entropy</SelectItem>
                        </SelectContent>
                      </Select>
                    </FormItem>
                  )}
                />
                <FormField
                  control={form.control}
                  name="sudoku_udp_mode"
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t("nodes.inbound.fields.sudokuUdpMode")}</FormLabel>
                      <Select
                        value={field.value || "on"}
                        onValueChange={(v) => {
                          field.onChange(v)
                          if (v === "force") {
                            form.setValue("sudoku_disable_http_mask", true)
                          }
                        }}
                      >
                        <FormControl>
                          <SelectTrigger className="w-full bg-background">
                            <SelectValue />
                          </SelectTrigger>
                        </FormControl>
                        <SelectContent>
                          <SelectItem value="on">on</SelectItem>
                          <SelectItem value="off">off</SelectItem>
                          <SelectItem value="force">force</SelectItem>
                        </SelectContent>
                      </Select>
                    </FormItem>
                  )}
                />
                <FormField
                  control={form.control}
                  name="sudoku_padding_rate"
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t("nodes.inbound.fields.sudokuPaddingRate")}</FormLabel>
                      <FormControl>
                        <Input
                          type="number"
                          min={0}
                          max={1}
                          step={0.05}
                          placeholder="0.3"
                          className="bg-background tabular-nums"
                          value={field.value ?? ""}
                          onChange={(e) =>
                            field.onChange(e.target.value === "" ? undefined : e.target.value)
                          }
                        />
                      </FormControl>
                      <FormMessage />
                    </FormItem>
                  )}
                />
                <FormField
                  control={form.control}
                  name="sudoku_conns"
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t("nodes.inbound.fields.sudokuConns")}</FormLabel>
                      <FormControl>
                        <Input
                          type="number"
                          min={0}
                          max={64}
                          placeholder="2"
                          className="bg-background tabular-nums"
                          {...field}
                        />
                      </FormControl>
                      <FormMessage />
                    </FormItem>
                  )}
                />
              </div>
              <p className="text-xs text-muted-foreground">
                {t("nodes.inbound.fields.sudokuV2MultiUserHint")}
              </p>
            </>
          ) : (
            <>
              <FormField
                control={form.control}
                name="sudoku_key"
                render={({ field }) => (
                  <FormItem>
                    <div className="flex items-center justify-between">
                      <FormLabel>{t("nodes.inbound.fields.sudokuKey")}</FormLabel>
                      <Button
                        type="button"
                        variant="outline"
                        size="sm"
                        disabled={keygenLoading}
                        onClick={() => onGenerateSecret("sudoku_key")}
                      >
                        <KeyRound className="mr-1.5 size-3.5" />
                        {t("nodes.inbound.fields.generateKey")}
                      </Button>
                    </div>
                    <FormControl>
                      <Input className="bg-background font-mono text-xs" {...field} />
                    </FormControl>
                  </FormItem>
                )}
              />
              <div className="grid items-start gap-3 sm:grid-cols-2">
                <FormField
                  control={form.control}
                  name="sudoku_aead_method"
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t("nodes.inbound.fields.sudokuAead")}</FormLabel>
                      <Select
                        value={field.value || "chacha20-poly1305"}
                        onValueChange={field.onChange}
                      >
                        <FormControl>
                          <SelectTrigger className="w-full bg-background">
                            <SelectValue />
                          </SelectTrigger>
                        </FormControl>
                        <SelectContent>
                          <SelectItem value="chacha20-poly1305">chacha20-poly1305</SelectItem>
                          <SelectItem value="aes-128-gcm">aes-128-gcm</SelectItem>
                          <SelectItem value="none">none</SelectItem>
                        </SelectContent>
                      </Select>
                    </FormItem>
                  )}
                />
                <FormField
                  control={form.control}
                  name="sudoku_table_type"
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t("nodes.inbound.fields.sudokuTableType")}</FormLabel>
                      <Select value={field.value || "prefer_ascii"} onValueChange={field.onChange}>
                        <FormControl>
                          <SelectTrigger className="w-full bg-background">
                            <SelectValue />
                          </SelectTrigger>
                        </FormControl>
                        <SelectContent>
                          <SelectItem value="prefer_ascii">prefer_ascii</SelectItem>
                          <SelectItem value="prefer_entropy">prefer_entropy</SelectItem>
                          <SelectItem value="up_ascii_down_entropy">
                            up_ascii_down_entropy
                          </SelectItem>
                          <SelectItem value="up_entropy_down_ascii">
                            up_entropy_down_ascii
                          </SelectItem>
                        </SelectContent>
                      </Select>
                    </FormItem>
                  )}
                />
                <FormField
                  control={form.control}
                  name="sudoku_padding_rate"
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t("nodes.inbound.fields.sudokuPaddingRate")}</FormLabel>
                      <FormControl>
                        <Input
                          type="number"
                          min={0}
                          max={1}
                          step={0.05}
                          placeholder="0.3"
                          className="bg-background tabular-nums"
                          value={field.value ?? ""}
                          onChange={(e) =>
                            field.onChange(e.target.value === "" ? undefined : e.target.value)
                          }
                        />
                      </FormControl>
                      <FormMessage />
                    </FormItem>
                  )}
                />
                <FormField
                  control={form.control}
                  name="sudoku_custom_table"
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t("nodes.inbound.fields.sudokuCustomTable")}</FormLabel>
                      <FormControl>
                        <Input
                          placeholder="xpxvvpvv"
                          className="bg-background font-mono text-xs"
                          {...field}
                        />
                      </FormControl>
                    </FormItem>
                  )}
                />
                <FormField
                  control={form.control}
                  name="sudoku_multiplex"
                  render={({ field }) => (
                    <FormItem>
                      <FormLabel>{t("nodes.inbound.fields.sudokuMultiplex")}</FormLabel>
                      <Select
                        value={field.value || "default"}
                        onValueChange={(v) => field.onChange(v === "default" ? "" : v)}
                      >
                        <FormControl>
                          <SelectTrigger className="w-full bg-background">
                            <SelectValue />
                          </SelectTrigger>
                        </FormControl>
                        <SelectContent>
                          <SelectItem value="default">
                            {t("nodes.inbound.fields.bbrDefault")}
                          </SelectItem>
                          <SelectItem value="off">off</SelectItem>
                          <SelectItem value="auto">auto</SelectItem>
                          <SelectItem value="on">on</SelectItem>
                        </SelectContent>
                      </Select>
                    </FormItem>
                  )}
                />
              </div>
              <p className="text-xs text-muted-foreground">
                {t("nodes.inbound.fields.sharedSecretHint")}
              </p>
            </>
          )}
        </div>
      )}
    </>
  )
}
