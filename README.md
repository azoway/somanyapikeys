# somanyapikeys

[![GitHub](https://img.shields.io/badge/GitHub-azoway%2Fsomanyapikeys-181717?logo=github)](https://github.com/azoway/somanyapikeys)

OpenAI 兼容 API 中转站：多端点 Key 池、优先级调度、自动换 Key、探测标注、请求/调度日志、Web 管理台。

仓库：<https://github.com/azoway/somanyapikeys>

系统预置上游：[`https://integrate.api.nvidia.com/v1`](https://integrate.api.nvidia.com/v1)，也可添加任意 OpenAI 兼容自定义端点。

## 功能

- **OpenAI 兼容代理**：`/v1/chat/completions`、`/v1/models` 等原样转发，支持流式 SSE
- **多 API 端点**：系统预置 NVIDIA；可自定义 OpenAI 兼容 base URL；Key 导入时绑定端点
- **调度优先级**：Key 可设 0–1000 优先级，越大越优先；同优先级内轮询
- **Key 池自动切换**：额度用尽、鉴权失败、限流时换 Key 重试（可配置次数）
- **可选探测**：定时 / 手动探测（频率可配）；用最小 `chat/completions` 校验 Key（**不用** `/models`，因 NVIDIA 对无效 Key 也返回 200）
- **可选自动禁用**：失效或耗尽的 Key 自动 `enabled=false`
- **请求日志 / 调度日志**：追溯每次客户端请求与选 Key 过程
- **日志自动清理**：可配置保留条数与清理间隔，防止 SQLite 无限膨胀（默认开启）
- **模型探测**：对端点 `GET /models` 拉取并缓存上游支持的模型列表
- **模型映射**：客户端 `model` 可按全局或端点规则改写为上游真实 model id
- **批量管理**：导入 / 导出 / 筛选 / 批量启停删除
- **Web 管理台**：深色运维控制台

## 快速开始

### 本地运行

```bash
export GATEWAY_TOKEN=my-gateway-token
export ADMIN_TOKEN=my-admin-token
go run ./cmd/server
```

- 管理台：<http://localhost:8080/>（用 `ADMIN_TOKEN` 登录）
- 代理：`http://localhost:8080/v1`

### Docker

```bash
export GATEWAY_TOKEN=my-gateway-token
export ADMIN_TOKEN=my-admin-token
docker compose up -d --build
```

## 客户端用法

```bash
curl http://localhost:8080/v1/chat/completions \
  -H "Authorization: Bearer $GATEWAY_TOKEN" \
  -H "Content-Type: application/json" \
  -d '{
    "model": "meta/llama-3.1-8b-instruct",
    "messages": [{"role":"user","content":"hello"}]
  }'
```

Python（OpenAI SDK）：

```python
from openai import OpenAI

client = OpenAI(
    base_url="http://localhost:8080/v1",
    api_key="my-gateway-token",  # GATEWAY_TOKEN，不是 NVIDIA key
)
```

## 环境变量

| 变量 | 默认 | 说明 |
|------|------|------|
| `LISTEN` | `:8080` | 监听地址 |
| `UPSTREAM` | `https://integrate.api.nvidia.com/v1` | 上游 |
| `GATEWAY_TOKEN` | `change-me-gateway` | 客户端访问令牌 |
| `ADMIN_TOKEN` | `change-me-admin` | 管理 API / Web 令牌 |
| `DB_PATH` | `./data/gateway.db` | SQLite 路径 |
| `RETRY_MAX_KEY_SWITCHES` | `5` | 单请求最多换 Key 次数 |
| `RATE_LIMIT_COOLDOWN` | `60s` | 429 冷却 |
| `SERVER_ERROR_COOLDOWN` | `10s` | 5xx 冷却 |
| `INVALID_COOLDOWN` | `24h` | 失效 Key 冷却 |
| `PROBE_ENABLED` | `false` | 启动时开启定时探测 |
| `PROBE_INTERVAL` | `30m` | 探测间隔 |
| `PROBE_CONCURRENCY` | `10` | 探测并发 |
| `PROBE_AUTO_DISABLE` | `false` | 失效自动禁用 |
| `PROBE_TIMEOUT` | `15s` | 单 Key 探测超时 |
| `PROBE_MODEL` | `meta/llama-3.1-8b-instruct` | 探测用模型（需端点支持） |
| `LOG_CLEANUP_ENABLED` | `true` | 启动时开启日志自动清理 |
| `LOG_CLEANUP_INTERVAL` | `1h` | 清理间隔（1m–24h） |
| `LOG_KEEP_REQUEST` | `5000` | 请求日志最多保留条数 |
| `LOG_KEEP_SCHEDULE` | `15000` | 调度日志最多保留条数 |

Web「设置」页可运行时改开关 / 间隔 / 保留条数，并支持立即清理；配置写入 SQLite meta，重启后仍生效。

## 管理 API（摘要）

均需 Header：`Authorization: Bearer <ADMIN_TOKEN>` 或 `X-Admin-Token`。

| 方法 | 路径 | 说明 |
|------|------|------|
| GET | `/admin/api/stats` | 池统计 |
| GET/POST | `/admin/api/endpoints` | 端点列表 / 添加自定义端点 |
| GET | `/admin/api/keys` | 列表（`status` / `enabled` / `endpoint_id` / `q`） |
| POST | `/admin/api/keys/import` | `{"keys","label","endpoint_id","priority"}` |
| PATCH | `/admin/api/keys/{id}` | 改 `enabled` / `priority` / `endpoint_id` / `label` |
| GET | `/admin/api/keys/export` | 导出纯文本 |
| POST | `/admin/api/keys/batch` | `enable` / `disable` / `delete` |
| POST | `/admin/api/probe` | `{"all":true}` 或 `{"ids":[1,2]}` 批量状态探测 |
| POST | `/admin/api/keys/{id}/test` | 单 Key 对话探测：`{"model","message","max_tokens"}`，返回上游回复 |
| GET/PUT | `/admin/api/settings` | 探测 / 日志清理开关、频率、保留条数 |
| POST | `/admin/api/logs/cleanup` | 立即执行一次日志清理 |
| GET | `/admin/api/models` | 已缓存的上游模型（`endpoint_id` 可选） |
| POST | `/admin/api/models/discover` | `{"all":true}` 或 `{"endpoint_id":1}` 探测 `/models` |
| GET/POST | `/admin/api/model-maps` | 模型映射列表 / 创建 |
| PATCH/DELETE | `/admin/api/model-maps/{id}` | 更新 / 删除映射 |
| GET | `/admin/api/logs/requests` | 请求日志 |
| GET | `/admin/api/logs/schedule` | 调度日志 |

### 模型映射

客户端请求 body 中的 `model` 在转发前按规则改写：

1. 优先匹配 **端点级** 映射（`endpoint_id` = Key 所属端点）
2. 否则匹配 **全局** 映射（`endpoint_id` = 0）
3. 无映射则原样转发

请求日志保留客户端原始 model；调度日志在改写时写入 `model A → B`。

## 切换逻辑

1. 从启用、端点启用、未冷却的 Key 中按 **优先级 DESC** → 状态健康度 → 轮询选取
2. 每个 Key 使用其绑定端点的 `base_url` 访问上游
3. 上游返回：
   - `401/403` → `invalid`（可自动禁用）
   - `429` → `rate_limited` + 冷却
   - 配额类文案 → `exhausted`（可自动禁用）
   - `5xx` → 短冷却后可再试
4. 可重试则换下一个 Key，直到成功或达到 `RETRY_MAX_KEY_SWITCHES`
5. **流式**：响应头一旦写出不再换 Key，避免半截双流
6. 每次请求写入 **请求日志**；每次选 Key / 成功 / 换 Key 写入 **调度日志**

## 安全说明

- NVIDIA Key 明文存本地 SQLite，请限制主机与 `data/` 目录权限
- 日志与 Web 列表只展示 Key 前缀
- 生产环境务必修改默认 `GATEWAY_TOKEN` / `ADMIN_TOKEN`
- 建议仅内网或反向代理 + TLS 暴露

## 开发

```bash
go test ./...
go build -o bin/somanyapikeys ./cmd/server
```

## License

见 [LICENSE](./LICENSE)。
