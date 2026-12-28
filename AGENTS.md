# AGENTS.md

Guidance for coding agents working in the **mihob** repository.

## Project Overview

**mihob** is a Hub + Agent control plane for multi-node, multi-user **Mihomo** (`listeners:`) server deployments.
The repository builds two Go binaries: `cmd/mihob` (runs `mihob hub` or `mihob agent`, embeds `web/dist` via `web/embed.go`) and lightweight `cmd/mihob-agent` (no embedded web UI, SQLite, or ACME).

- **Backend**: Go 1.27 (`CGO_ENABLED=0`), pure-Go SQLite (`modernc.org/sqlite`), Gorilla WebSocket (Agent reverse tunnel to Hub), `go-acme/lego/v4` (ACME certificates), `gopkg.in/yaml.v3` (Mihomo YAML generation).
- **Frontend**: React 19 + TypeScript + Vite 6 + Tailwind CSS v4 (`@tailwindcss/vite`) + shadcn/ui on `@base-ui/react` (`neutral` base color, OKLCH tokens) + TanStack Query v5 + React Hook Form + Zod + `i18next` (`zh-CN` / `en-US`).

---

## Repository Map

```text
cmd/
  mihob/                CLI entrypoint (`mihob hub` / `mihob agent` / `mihob healthcheck`)
  mihob-agent/          Lightweight standalone Agent binary (`mihob-agent` / `healthcheck`)
internal/
  acme/                 ACME issuance & renewal (Cloudflare / AliDNS / DNSPod DNS-01, HTTP-01)
  agent/                Agent runtime, mihomo process supervisor, Unix-socket traffic collector, NIC/sysmetrics, cloudflared
  config/               Hub bootstrap YAML config (`config.yaml` auto-init + env/flag precedence)
  crypto/               Bcrypt, JWT, Reality X25519 keypair, SS-2022 PSK, AES-256-GCM secrets, self-signed cert helpers
  db/                   SQLite schema, WAL readDB pool, migrations, maintenance, traffic batch & analytics, CRUD
  hub/                  HTTP API (`handlers_*.go`), WSManager (`ws_*.go`), scheduler, geodata/rulesets, public subscriptions
  mihomogen/            Server `listeners:` config generator & client template renderer
  model/                Shared domain structs, `AccessPolicy` (`CompiledAccessPolicy`), `NodeOutboundConfig`
  notify/               Shoutrrr notification dispatch, deduplication, offline delay timers, schedules
  protocol/             Hub <-> Agent WebSocket wire messages & shared frame size limits
  relay/                Consolidated relay planner (`ClusterIndex`), validation, pool attribution, lifecycle ticker
  safenet/              SSRF-safe outbound HTTP client & dialer helpers
  warp/                 Cloudflare WARP WireGuard / MASQUE registration helpers
web/
  embed.go              `//go:embed all:dist` packaging for the Hub binary
  src/
    components/ui/      shadcn/ui primitives on `@base-ui/react` (DropdownMenu defaults to `modal = false`)
    components/layout/  `AppShell.tsx` (collapsible sidebar, language & theme switchers), lazy `AboutDialog.tsx`
    components/common/  `CommonUI.tsx`, `BrandMark`, `ErrorBoundary`, `YamlEditor`, `NodeDisplay`, `DatePicker*`, `DateRangePicker`, `SortableHeader`
    features/mihomo/    Mihomo protocol registry (`registry.ts`) & modular security/transport form sections
    lib/                `api.ts` (fetch client + query keys), `auth.tsx`, `theme.tsx`, `i18n.ts`, `format.ts`, `csv.ts`, `types.ts`
    locales/            `zh-CN.json` and `en-US.json` (must always have identical key trees)
    pages/              Route-level lazy pages + feature subdirs (`dashboard/`, `nodes/`, `notifications/`, `relays/`, `settings/`, `templates/`, `traffic/`, `users/`, `certificates/`)
deploy/                 `Dockerfile.hub`, `Dockerfile.agent`, and `docker-compose.*.yml`
.github/workflows/      `ci.yml`, `release.yml` (`v*`, `hub-v*`, `agent-v*`, `workflow_dispatch`), and `sync-mihomo.yml`
```

---

## Build, Test & Development Commands

> **Important**: `web/embed.go` embeds `web/dist`. Always build the frontend **before** running `go build` or `go test` on packages that import `web` if frontend assets changed.

### Frontend (`web/`)
```bash
cd web
pnpm install --frozen-lockfile
pnpm dev          # Vite dev server on :5173 (proxies /api, /sub, /install, /ws to :8080)
pnpm check        # Biome lint & format check (`pnpm check:fix` to auto-fix, `pnpm format` to format)
pnpm build        # Runs `tsc -b && vite build` -> outputs to web/dist
```

### Backend (repo root)
```bash
gofmt -l .
go vet ./...
golangci-lint run
go test -race -cover ./...
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/mihob ./cmd/mihob
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/mihob-agent ./cmd/mihob-agent
```

---

## Architecture & Domain Rules

1. **Hub <-> Agent Reverse Tunnel (`internal/hub/ws_*.go`, `internal/agent/`)**
   - Agents authenticate via `Authorization: Bearer <node_token>` or `X-Node-Token` over WebSocket (`/ws/agent`).
   - Any mutation to a node, its inbounds, its referenced certificates, or authorized users/traffic status must trigger `PushConfigToNode` / `PushConfigToNodes` so active agents hot-reload immediately.
   - Before hot-reloading, the agent backs up certs, writes certs, injects controller settings (Unix socket + secret on POSIX; re-injected on restart), runs `mihomo -t`, backs up the previous config, calls `PUT /configs?force=true` with brief startup retry, rolls back config and certs on failure, and prunes orphaned cert files on success.

2. **Subscription Routing (`internal/hub/server.go`, `internal/hub/handlers_sub.go`)**
   - The subscription path prefix is configurable via `SystemSettings.SubPath` (default `"sub"`, stored in `settings` table under key `sub_path`).
   - `normalizeSubPath` rejects 15 reserved first segments (`api`, `ws`, `assets`, `install`, `healthz`, `login`, `traffic`, `nodes`, `relays`, `certificates`, `users`, `templates`, `notifications`, `settings`, `.well-known`) and any substring `".."`. Keep `isValidSubPath` in `web/src/pages/settings/HubTab.tsx` in sync with this list.
   - Requests to `/{sub_path}/{token}`:
     - If `Accept` prefers `text/html` and neither `?raw=1`, `?download=1`, nor `?flag=1` is set, the Hub serves the SPA `index.html` so the browser renders `SubscriptionPage.tsx` (which calls `GET /api/public/sub?path=...`).
     - Otherwise (Mihomo/Clash clients, `curl`, `?raw=1`, `?download=1`), the Hub directly returns the rendered Mihomo YAML with `Subscription-Userinfo` and `Content-Disposition` headers.

3. **Mihomo Config Generation (`internal/mihomogen/`)**
   - Supported protocols (16): `vless`, `vmess`, `trojan`, `hysteria2`, `tuic`, `anytls`, `shadowsocks`, `mieru`, `trusttunnel`, `naive`, `shadowquic`, `snell`, `sudoku`, `http`, `socks`, `mixed`.
   - Shadowsocks 2022 (`2022-blake3-*`) derives per-user EIH subkeys (`<server_psk>:<user_subkey>`); classic SS ciphers fall back to single-password/port behavior.
   - Exclude disabled, expired, or traffic-exhausted users (and nodes over their traffic limit) from generated server `listeners:` and client proxies.

---

## Frontend Conventions

1. **Design System & Styling**
   - Use shadcn/ui **`neutral`** semantic tokens (`bg-background`, `bg-card`, `text-foreground`, `text-muted-foreground`, `border-border`, `bg-primary`, `bg-destructive`, `bg-success`, `bg-warning`). Never hardcode raw Tailwind palette colors (`slate-*`, `zinc-*`, hex) in components.
   - Keep numeric columns, rates, quotas, and timestamps aligned with `tabular-nums` (or `font-mono` for tokens/hosts/ports).
   - Every icon-only button requires an `aria-label` and a `<Tooltip>`.

2. **No Layout Shift / No Dialog Drift**
   - `DropdownMenu` defaults to `modal = false` (`web/src/components/ui/dropdown-menu.tsx`) and `body[data-scroll-locked]` neutralizes scroll-lock margins in `web/src/index.css`. Do not set `modal={true}` on top-bar menus.
   - UI primitives use `@base-ui/react`: when wrapping `<NavLink>` inside `<TooltipTrigger>`, pass `render={link}` with a plain string `className` (compute active state with `useMatch`).
   - Multi-tab dialog forms (`NodeFormDialog`, `InboundFormDialog`, `UserFormDialog`, `CertFormDialog`, `InstallCommandDialog`) use a fixed-height scrollable tab body (`h-[...] max-h-[58vh] overflow-y-auto`) and jump to the first tab containing validation errors on submit.

3. **State & Cache Hygiene**
   - Use **TanStack Query** (`queryKeys` in `web/src/lib/api.ts`) for all server state.
   - `queryKeys.nodes` (`["nodes", "list"]`) and `queryKeys.node(id)` (`["nodes", "detail", id]`) are intentionally non-prefix-colliding with `inbounds`/`nodeConnections`/`nodeKernel`/`nodeInstall`.
   - When opening detail/sub-dialogs for an entity (`NodesPage`, `UsersPage`), store the entity **ID** in state and derive the object from `query.data` (or update the query cache via `qc.setQueryData` on mutation) so token resets and edits reflect immediately without reopening the dialog.

4. **Code Splitting**
   - All top-level pages in `web/src/App.tsx` are loaded via `React.lazy`. Vendor chunks are grouped in `web/vite.config.ts` (`vendor-react`, `vendor-d3`, `vendor-charts`, `vendor-ui`, `vendor-data`). Keep individual chunks under the 500 kB warning limit.

5. **Internationalization (i18n)**
   - All user-visible strings (including Zod validation messages, toasts, aria-labels, placeholders, and empty states) must go through `useTranslation()` (`t("...")`).
   - Do not leave hardcoded CJK or English UI copy in `.tsx` / `.ts` files outside `web/src/locales/`.
   - Whenever adding, renaming, or removing a translation key, update **both** `web/src/locales/zh-CN.json` and `web/src/locales/en-US.json` so their key sets remain 100% identical (`web/src/types/i18n.d.ts` derives strict key types from `zh-CN.json`).

---

## Pre-Commit Verification Checklist

Before finishing any task that touches code:

1. **i18n parity check** (if locales or UI text changed):
   Verify `zh-CN.json` and `en-US.json` have identical keys and no untranslated CJK characters exist in `web/src` outside `locales/`.
2. **Frontend lint & format (Biome)**:
   Run `pnpm check` in `web/` (use `pnpm check:fix` or `pnpm format` to auto-fix formatting/lint issues) and ensure zero Biome errors.
3. **Frontend typecheck & build**:
   Run `pnpm build` in `web/` and confirm zero TypeScript errors and zero Vite chunk size warnings.
4. **Backend checks**:
   Run `gofmt -l .` (must return empty), `go vet ./...`, `golangci-lint run`, and `go test -race ./...` at the repository root.
