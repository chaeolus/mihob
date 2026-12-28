[English](./README.md)

# mihob

**mihob** 是一个基于 Mihomo `listeners` 的 Hub + Agent 多节点、多用户代理控制平面，提供两个 Go 二进制：`mihob`（内嵌 Web 控制台的 Hub，也支持 `agent` 模式）与轻量的 `mihob-agent`（不含前端、SQLite 和 ACME）。

## 部署

### Docker 镜像

| 镜像 | 说明 |
| --- | --- |
| `ghcr.io/tom2almighty/mihob-hub:latest` | Hub 控制平面（内嵌 Web 控制台） |
| `ghcr.io/tom2almighty/mihob-agent:latest` | 标准 Agent 镜像（内置 `mihob-agent` + `mihomo`） |
| `ghcr.io/tom2almighty/mihob-agent:latest-cf` | 集成 `cloudflared` 的 Agent 镜像（配置 `CF_TUNNEL_TOKEN` 启用） |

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

### 二进制运行

```bash
./mihob hub --host 0.0.0.0 --port 8080 --data ./data
./mihob-agent --hub "https://hub.example.com" --token "<NODE_TOKEN>" --data ./agent-data
```

### 配置与环境变量

Hub 首次启动会在 `<data>/config.yaml` 生成配置文件（可通过 `MIHOB_CONFIG` 或 `--config` 覆盖）。完整环境变量见 [`.env.example`](./.env.example)。

| 作用范围 | 变量 | 默认值 | 说明 |
| --- | --- | --- | --- |
| Hub | `MIHOB_HOST` / `MIHOB_PORT` | `0.0.0.0` / `8080` | HTTP 监听地址 |
| Hub | `MIHOB_DATA_DIR` / `MIHOB_CONFIG` | `./data` / `<data>/config.yaml` | 数据目录与引导 YAML 配置路径 |
| Hub | `MIHOB_ADMIN_USER` / `MIHOB_ADMIN_PASS` | `admin` / 随机生成 | 初始管理员凭据 |
| Hub | `MIHOB_SECRET_KEY` | `<data>/secret.key` | 静态敏感凭据加密主密钥 |
| Hub | `MIHOB_TRUST_PROXY` / `MIHOB_CORS_ORIGINS` | `false` / 空 | 反向代理真实 IP 信任与 CORS 白名单 |
| Hub | `MIHOB_ALLOW_PRIVATE_WEBHOOK` | `false` | 是否允许通知 Webhook 访问私网/回环地址 |
| Hub | `MIHOB_ALLOW_PRIVATE_SUBSCRIPTION` | `false` | 是否允许中转机场订阅访问私网/回环地址 |
| Hub | `MIHOB_TRAFFIC_RETENTION_DAYS` | `365` | 小时流量保留天数（`0` 永久保留） |
| Hub | `TZ` | `UTC` | 未在后台指定时区时的默认时区 |
| Agent | `MIHOB_HUB_URL` / `MIHOB_NODE_TOKEN` | 必填 | Hub 地址与节点 Token |
| Agent | `MIHOB_MIHOMO_BIN` | `mihomo` | `mihomo` 二进制路径 |
| Agent | `CF_TUNNEL_TOKEN` | 空 | 启用内置 `cloudflared`（`-cf` 镜像） |

## 开发与构建

**环境要求**：Go 1.27+ · Node.js 24+ · pnpm 12.31+

```bash
# 本地开发
cd web && pnpm install --frozen-lockfile && pnpm dev
go run ./cmd/mihob hub --host 0.0.0.0 --port 8080 --data ./data

# 生产构建（前端产物内嵌至 mihob；mihob-agent 独立构建）
cd web && pnpm install --frozen-lockfile && pnpm build
cd ..
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/mihob ./cmd/mihob
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/mihob-agent ./cmd/mihob-agent
```

## 开源许可证

[AGPL-3.0](LICENSE)
