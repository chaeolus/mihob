[简体中文](./README.zh-CN.md)

# mihob

**mihob** is a Hub + Agent control plane for multi-node, multi-user **Mihomo** (`listeners`) proxy deployments. It ships two Go binaries: `mihob` (Hub control plane with embedded web console, also runnable in `agent` mode) and lightweight `mihob-agent` (no embedded web UI, SQLite, or ACME).

## Deployment

### Docker Images

| Image | Role |
| --- | --- |
| `ghcr.io/tom2almighty/mihob-hub:latest` | Hub control plane with embedded web console |
| `ghcr.io/tom2almighty/mihob-agent:latest` | Agent runtime (`mihob-agent` + `mihomo`) |
| `ghcr.io/tom2almighty/mihob-agent:latest-cf` | Agent runtime with built-in `cloudflared` (`CF_TUNNEL_TOKEN`) |

### Docker Compose (Hub)

```yaml
services:
  mihob-hub:
    image: ghcr.io/tom2almighty/mihob-hub:latest
    container_name: mihob-hub
    restart: unless-stopped
    ports:
      - "8080:8080"
    environment:
      MIHOB_HOST: "0.0.0.0"
      MIHOB_PORT: "8080"
      MIHOB_DATA_DIR: "/data"
      MIHOB_ADMIN_USER: "admin"
      MIHOB_ADMIN_PASS: "${MIHOB_ADMIN_PASS:-}"
      TZ: "${TZ:-UTC}"
    volumes:
      - ./hub-data:/data
```

```bash
docker compose -f deploy/docker-compose.hub.yml up -d
```

### Docker Compose (Agent)

```yaml
services:
  mihob-agent:
    image: ghcr.io/tom2almighty/mihob-agent:latest
    container_name: mihob-agent
    restart: unless-stopped
    network_mode: host
    environment:
      MIHOB_HUB_URL: "${MIHOB_HUB_URL:?Set MIHOB_HUB_URL}"
      MIHOB_NODE_TOKEN: "${MIHOB_NODE_TOKEN:?Set MIHOB_NODE_TOKEN}"
      MIHOB_DATA_DIR: "/data"
      TZ: "${TZ:-UTC}"
    volumes:
      - ./agent-data:/data
```

```bash
MIHOB_HUB_URL="https://hub.example.com" MIHOB_NODE_TOKEN="<token>" \
  docker compose -f deploy/docker-compose.agent.yml up -d
```

### Binary

```bash
./mihob hub --host 0.0.0.0 --port 8080 --data ./data
./mihob-agent --hub "https://hub.example.com" --token "<NODE_TOKEN>" --data ./agent-data
```

### Configuration & Environment Variables

On first start, the Hub creates `<data>/config.yaml` (override with `MIHOB_CONFIG` or `--config`). See [`.env.example`](./.env.example) for the full list of variables.

| Scope | Variable | Default | Purpose |
| --- | --- | --- | --- |
| Hub | `MIHOB_HOST` / `MIHOB_PORT` | `0.0.0.0` / `8080` | HTTP listen address |
| Hub | `MIHOB_DATA_DIR` / `MIHOB_CONFIG` | `./data` / `<data>/config.yaml` | Data directory and bootstrap YAML config |
| Hub | `MIHOB_ADMIN_USER` / `MIHOB_ADMIN_PASS` | `admin` / generated | Initial admin credentials |
| Hub | `MIHOB_SECRET_KEY` | `<data>/secret.key` | Encryption key for stored secrets at rest |
| Hub | `MIHOB_TRUST_PROXY` / `MIHOB_CORS_ORIGINS` | `false` / empty | Reverse-proxy IP trust and CORS allowlist |
| Hub | `MIHOB_ALLOW_PRIVATE_WEBHOOK` | `false` | Allow private/loopback webhook destinations |
| Hub | `MIHOB_ALLOW_PRIVATE_SUBSCRIPTION` | `false` | Allow private/loopback relay provider URLs |
| Hub | `MIHOB_TRAFFIC_RETENTION_DAYS` | `365` | Hourly traffic retention (`0` disables pruning) |
| Hub | `TZ` | `UTC` | Default Hub timezone when unset in Settings |
| Agent | `MIHOB_HUB_URL` / `MIHOB_NODE_TOKEN` | Required | Hub endpoint and node token |
| Agent | `MIHOB_MIHOMO_BIN` | `mihomo` | Path to the `mihomo` binary |
| Agent | `CF_TUNNEL_TOKEN` | Empty | Enables `cloudflared` supervision (`-cf` image) |

## Development & Build

**Prerequisites**: Go 1.27+ · Node.js 24+ · pnpm 12.31+

```bash
# Development
cd web && pnpm install --frozen-lockfile && pnpm dev
go run ./cmd/mihob hub --host 0.0.0.0 --port 8080 --data ./data

# Production build (embeds web/dist into mihob; mihob-agent is standalone)
cd web && pnpm install --frozen-lockfile && pnpm build
cd ..
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/mihob ./cmd/mihob
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/mihob-agent ./cmd/mihob-agent
```

## License

[AGPL-3.0](LICENSE)
