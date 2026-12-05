[English](./README.md)

# mihob

**mihob** 是一个基于 Mihomo `listeners` 的单二进制 Hub + Agent 多节点、多用户代理控制平面。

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
      TZ: "UTC"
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
      TZ: "UTC"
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

### 常用环境变量

| 作用范围 | 变量 | 默认值 | 说明 |
| --- | --- | --- | --- |
| Hub | `MIHOB_HOST` / `MIHOB_PORT` | `0.0.0.0` / `8080` | HTTP 监听地址 |
| Hub | `MIHOB_DATA_DIR` | `./data` | SQLite 与 ACME 数据目录 |
| Hub | `MIHOB_ADMIN_USER` / `MIHOB_ADMIN_PASS` | `admin` / 随机生成 | 初始管理员凭据 |
| Hub | `MIHOB_TRAFFIC_RETENTION_DAYS` | `365` | 小时流量保留天数（`0` 永久保留） |
| Hub | `TZ` | `UTC` | 未在后台指定时区时的默认时区 |
| Agent | `MIHOB_HUB_URL` / `MIHOB_NODE_TOKEN` | 必填 | Hub 地址与节点 Token |
| Agent | `CF_TUNNEL_TOKEN` | 空 | 启用内置 `cloudflared`（`-cf` 镜像） |

## 开发与构建

**环境要求**：Go 1.27+ · Node.js 24+ · pnpm 12+

```bash
# 本地开发
cd web && pnpm install --frozen-lockfile && pnpm dev
go run ./cmd/mihob hub --host 0.0.0.0 --port 8080 --data ./data

# 生产构建（前端产物内嵌至二进制）
cd web && pnpm install --frozen-lockfile && pnpm build
cd .. && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/mihob ./cmd/mihob
```

## 开源许可证

[AGPL-3.0](LICENSE)
