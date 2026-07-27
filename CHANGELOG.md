# Changelog

本项目的版本记录。格式参考 [Keep a Changelog](https://keepachangelog.com/zh-CN/1.1.0/)，版本号遵循 [语义化版本](https://semver.org/lang/zh-CN/)。

`0.x` 阶段破坏性变更随次版本号（minor）发布，升级前请阅读对应版本的 **破坏性变更** 小节。

## [v0.7.2] - 2026-07-27

管理台新增可持久化的明亮主题，并修复发布门禁发现的启动期数据库探测 context 问题。

### 新增

- 管理台新增明亮 / 暗黑主题切换，登录页与控制台顶部均可操作。
- 主题选择保存在浏览器 `localStorage`，刷新或重新登录后保持；页面首屏加载前应用主题，避免闪烁。
- 明亮主题覆盖侧栏、面板、表格、图表、弹层、提示与窄屏布局，并保留中英文无障碍标签。

### 修复

- 启动期密文探测改用带 5 秒超时的 `QueryRowContext`，避免锁住或异常数据库无限阻塞启动，并满足 CI `noctx` 门禁。

## [v0.7.1] - 2026-07-27

v0.7.0 发布后审查修复：访问密钥 fail-closed、加密 sidecar 防误重生、调度/代理热路径正确性，以及总览页版本展示。

### 升级须知

- **禁用 / 过期的已知访问密钥 fail-closed。** 与 `GATEWAY_TOKEN` 同值时也不会被 legacy 回退复活；仅库中无对应行的 env token 仍可作为无租户回退。
- **库内已有密文时，缺少 `key_encryption.salt` / `key_encryption.secret` 会拒绝启动**（不再静默重生导致密钥全丢）。请始终同时备份/恢复 `gateway.db` 与两个 sidecar。

### 新增

- 管理台总览展示构建版本（`GET /admin/api/config` 的 `version` / `commit` / `build_date`，来自 ldflags）。

### 修复

- **禁用 / 过期的已知访问密钥 fail-closed**：与 `GATEWAY_TOKEN` 同值时也不再被 legacy 回退复活。
- **`GET /v1/models` 遵守访问密钥模型白名单**，不再泄漏完整目录。
- **创建访问密钥原子写入** expiry / quota / allowlist；非法 JSON 返回 400。
- **出站 HTTP 重定向**：`CheckRedirect` 不再对未解析主机名调用 dial guard（避免合法公网跳转被误拒）；实际连接仍由 dial 后 `ip:port` 守卫。
- **备份导入 UI**：`settings_applied` / `settings_rejected` 按 map 计数（此前恒为 0）。
- **落盘加密 sidecar fail-closed**：空 `key_encryption.secret` 不再静默重生；secret 创建改为 `O_EXCL`；已有密文的 DB 在缺少 salt/secret 时拒绝启动（避免只恢复 `gateway.db` 导致密钥全丢）。
- **调度 RR 不再跨 band**：公平轮转仅在相同 priority + status + 计数器并列键内进行，保留 affinity 与质量排序。
- **容量类失败不降权 status**：除跳过 `fail_count` 外，status 保持 `valid`，避免共享 worker 限流把健康 Key 排到 `rate_limited` 之后。
- **候选缓存 generation**：invalidate 后并发 fill 不会写回陈旧快照。
- **`max_inflight` 在 endpoint 槽位之后再占用**，排队等待不再占住 per-key 并发配额。
- **`stream` 以 body 为准**：显式 `"stream": false` 不被 `Accept: text/event-stream` 覆盖。
- **纯客户端 4xx 不记 Key 失败**（404 资源未找到、校验错误等），避免污染 Laplace 排序。

### 变更

- README 访问密钥 / 盐与备份说明与 fail-closed 行为对齐。

## [v0.7.0] - 2026-07-27

多租户访问密钥、用量趋势、Webhook 告警、质量感知调度、一键备份、Responses API，以及发布前审查中确认的正确性修复。

### 升级须知

- **启动会把可读的 `enc:v1:` 重加密为 `enc:v2:`**（`api_keys`、`access_keys`、`meta.admin_token`）。迁移成功后，这些记录需要 `key_encryption.secret` **与** `key_encryption.salt` 才能解密。请勿再按 v0.6.0 文档假设「历史 v1 永久只靠 secret 恢复」。盐文件仍与 DB 分开备份；盐丢失后启动会生成新盐，旧 `enc:v2:`（含已迁移行）永久不可读。
- **`GATEWAY_TOKEN` 与库中同值访问密钥时，优先走访问密钥鉴权。** 过期 / 配额 / 模型白名单 / 日志归属会生效。仅存在于环境变量、库中无对应行的 legacy token 仍可作为无租户回退。
- 管理台「设置」新增**备份与恢复**面板（配置包 JSON + 在线 DB 快照）。DB 快照不含 secret/salt。

### 新增

- **多租户访问密钥**：过期时间、生命周期 Token 配额、模型白名单、请求日志 `access_key_id` 归属；总览页可管理。
- **按天用量统计**：`daily_usage` 汇总、`/admin/api/usage/*`、仪表盘近 30 天趋势图。
- **Webhook 告警**：Key 自动禁用、池耗尽、探测失败尖峰；支持 generic / 飞书 / 企微 / Telegram。
- **质量感知调度**：候选 Key 按 Laplace 平滑成功率排序；可选 per-key `max_inflight` 并发上限。
- **一键备份 / 恢复**：配置包导出导入（端点、上游 Key、映射、访问密钥、运行时设置）+ 在线 `VACUUM INTO` 数据库快照。
- **OpenAI Responses API**：`/v1/responses` 一等公民；usage 同时识别 chat 与 Responses 字段方案；不对 Responses 注入 `stream_options`。
- **`enc:v1` → `enc:v2` 启动迁移**：可读历史密文在 Open 时重封装。

### 修复

- 盐文件创建竞态（`O_EXCL`）、空盐 fatal、环境 Token 错误面、CORS `Vary: Origin`、设置 `Apply` 串行持久化。
- 管理台 `renderSeq`：慢请求不再覆盖新结果；滚动恢复与登录序号修正。
- **访问密钥优先于 legacy `GATEWAY_TOKEN`**，避免种子密钥绕过租户控制。
- **容量类失败不计入 `fail_count`**，避免共享 worker 限流污染成功率排序；排序改为真实 Laplace `(s+1)/(s+f+2)`。
- Webhook：并发 POST 上限与 dedupe 映射硬顶淘汰，防止多 Key / 多 model 风暴。
- 备份导入：零值 `expires_at` 视为无过期；端点 URL 与 Key/映射查找统一 `NormalizeBaseURL`。
- Responses：资源路径（retrieve/cancel/delete）在模型白名单下不再因空 model 误 403。
- `/v1/responses` 端到端测试按生产约定使用 `base_url…/v1`。

### 变更

- 候选排序与容量记账语义见上；Webhook 在超并发时可能丢弃告警并打 WARN（告警仍为 best-effort）。
- README 功能表、管理 API、盐/备份说明与 v0.7 行为对齐。

## [v0.6.0] - 2026-07-26

落盘加密强化、测试补全与工程门禁。承接 v0.5.0 审计中被推迟的项目。

### 升级须知

- **备份必须新增 `data/key_encryption.salt`。** 升级后新写入的密钥材料为 `enc:v2:` 格式，解密同时需要 `key_encryption.secret` 与该盐文件。v0.6.0 当时不迁移历史 `enc:v1:`（v0.7.0 起启动会重加密，见上方）。首次启动自动生成盐文件，无需人工操作，但**数据文件目录必须可写**，否则启动失败。详见 README 的[数据文件与备份](./README.md#数据文件与备份)。
- **未配置 CORS 时，`/v1` 与 `/admin/api` 的 OPTIONS 预检不再返回 204。** 此前预检短路在 CORS 判断之外，导致 `CORS_ORIGINS` 为空时仍以未鉴权的 2xx 响应管理端。若浏览器端依赖预检，请显式配置 `CORS_ORIGINS`。

### 新增

- `enc:v2` 落盘加密格式：PBKDF2-HMAC-SHA256（600,000 轮，OWASP 推荐值）+ 持久化 16 字节随机盐，取代无盐 SHA-256 派生。仅新写入使用，成本在启动时一次性支付。使用 Go 1.25 标准库 `crypto/pbkdf2`，未引入新依赖。
- `internal/runtimecfg`、`internal/server`、`internal/logclean`、`internal/metrics` 的测试（83 个测试函数）。这四个包此前零覆盖，其中前两个是 v0.5.0 改动最集中的位置。
- `CHANGELOG.md` 与 `golangci-lint` CI 门禁（errcheck、staticcheck、unused、bodyclose、copyloopvar、noctx、gofmt）。
- `Store.SetMetaMulti`：一个事务内写入多个 meta 键。

### 修复

- **运行时设置写入失败被静默忽略。** `runtimecfg.Apply` 丢弃 `SetMeta` 错误，管理台显示保存成功而设置在重启后回滚。现在先在单个事务内持久化、成功后才改动运行中的 worker，失败则返回错误且运行状态不变。
- 未配置 CORS 时管理端仍响应未鉴权的 OPTIONS 预检（见上方升级须知）。
- `metrics.SetEnabled` 在 nil receiver 上 panic，而该类型其他所有方法都有 nil 保护。
- `ValidateEndpointURL` 的 DNS 解析无超时，解析器挂起会无限阻塞端点创建。现在限制为 5 秒。
- 启动期的 schema 迁移、列升级与统计播种改用带 context 的数据库调用，使启动 DB 操作可取消。

### 变更

- `internal/admin/admin.go` 由 1232 行按域拆分为 9 个文件（现 178 行），沿用 `internal/store` 的拆分方式。61 个顶层声明逐字节比对一致，纯移动无行为变化。
- 删除 `internal/store` 的包级兼容层（`SetKeyEncryptionSecret`、`SealKey`、`OpenKey`、`EncryptionEnabled`、`AllowPrivateEndpoints` 变量）。所有调用方已迁移至 `OpenWithOptions` 与 `Store` 方法，进程级可变全局状态清零。
- 管理台整页重渲染不再丢失输入焦点、光标位置与滚动位置；并加入渲染序号，避免慢请求覆盖新结果（此前 Key 搜索框输入停顿即丢焦点）。

## [v0.5.0] - 2026-07-26

安全加固与热路径正确性修复。本版本来自一次全项目审计，修复了两个会导致服务不可用的缺陷。

### 破坏性变更

- **`ADMIN_TOKEN` 最少 16 个字符。** 短于此长度启动会失败。这与管理台「轮换 Admin Token」一直以来的要求一致。若现有部署使用短 token，请先改长再升级，或直接不设该变量、改用管理台管理。
- **端点域名解析失败由「放行」改为「拒绝」。** SSRF 校验此前在 DNS 查询失败时放行，现在拒绝。使用内网 DNS 或自定义解析的部署，若某端点主机名在网关侧解析不到，创建/校验会失败。
- **Go module 路径改为 `github.com/azoway/somanyapikeys`。** 原路径 `github.com/azaslaq/...` 与仓库地址不符，`go install ...@latest` 无法使用。仅影响以库方式导入本项目的代码。

### 新增

- 上游超时三项配置：`UPSTREAM_RESPONSE_HEADER_TIMEOUT`、`UPSTREAM_NON_STREAM_TIMEOUT`、`UPSTREAM_STREAM_IDLE_TIMEOUT`。
- `TRUSTED_PROXIES`：仅这些来源的 `X-Forwarded-For` / `X-Real-IP` 被采信，默认回环地址。
- `ADMIN_MAX_FAIL_PER_MIN` / `ADMIN_FAIL_BLOCK`：管理端 token 错误的按 IP 限速。
- 出站请求拨号时 SSRF 防护：每次连接与每次重定向都校验解析后的目标 IP。
- `/v1` 代理的 handler 级测试（换 Key、SSE 透传、超时、取消、限流），此前该路径无测试。
- Docker 镜像注入版本信息并加入 `HEALTHCHECK`。

### 修复

- **上游停滞会耗尽端点并发额度。** `NewHTTPClient` 丢弃了传入的 timeout 且未设置整体超时，仅响应头有 120s 限制。上游发完响应头后 body 挂住时请求永不结束，同时占用 `ENDPOINT_MODEL_MAX_INFLIGHT` 槽位，积累后该端点+模型全部返回 503。
- **管理台轮换的 Admin Token 被环境变量静默回滚。** 设置了 `ADMIN_TOKEN` 的部署中，轮换只写数据库，重启时被 env 覆盖，旧 token 复活。现在 env 仍然生效，但会显著告警且不再覆盖数据库中的轮换记录——取消该变量即可恢复轮换结果。
- 客户端断开连接被判为上游失败，导致给无关 Key 记失败、污染指标并轮换整个候选列表。现在识别为 `client_cancel`（状态 499），不计入 Key。
- 客户端可通过伪造 `X-Forwarded-For` 绕过 `/v1` 的按 IP 限速（该限速运行在鉴权之前），并污染请求日志中的客户端 IP。
- 流式请求绕过了端点+模型并发上限，而它们占用上游 worker 的时间最长。
- 并发上限满时直接返回 503，即使其他端点仍有空闲候选 Key。
- 错误的访问密钥会触发 access_keys 全表 AES 解密扫描，且未鉴权即可反复触发。
- 优雅关停时先关闭异步日志写入器，导致排水窗口内的请求日志静默丢失。
- WAL 模式下缺少 `synchronous=NORMAL`，每次自动提交都会 fsync。
- 仪表盘统计对 request_logs 做无边界全表扫描。
- `ApplyOutcome` 在每次成功请求后都失效候选缓存。
- `TrimLogs` 在整个批量删除过程中持有写锁，与其自身注释相悖。
- 模型改写将请求体经 `map[string]any` 往返，破坏大整数。
- 延迟直方图以 `# TYPE ... summary` 暴露却输出 `_bucket{le}` 样本，`promtool` 会拒绝。
- 英文界面混杂中文：控制台存在三套并行的 i18n 机制，浏览器语言为英文时导航为英文而按钮为中文。
- Admin Token 轮换后，约 40 个操作入口的 401 未被处理，界面失效且只弹出错误提示。
- `data/` 目录（含 `credentials.txt`、`key_encryption.secret`、数据库）会被 `COPY . .` 复制进 Docker 构建层。
- README 声明 Go 1.22+，实际 `go.mod` 要求 1.25.0。

### 变更

- `internal/store/store.go` 由 2157 行按表拆分为六个文件（现 559 行）；加密与 SSRF 的包级可变全局状态收入 `Store` 字段（新增 `OpenWithOptions`）。
- 运行时设置收敛为 `internal/runtimecfg` 单一组件，供启动恢复与管理端写入共用，消除两处已经漂移的重复校验。
- 上游 HTTP 客户端全局唯一，`GLOBAL_UPSTREAM_MAX_CONNS` 名副其实（此前探测与代理各持一份连接池）。
- 管理端聊天不再依赖 `net/http/httptest`。
- CI 增加 `go vet` 与 `go test -race`。
- `keys/export` 记入审计日志；所有返回完整密钥的响应加 `Cache-Control: no-store`。

## [v0.4.0] - 2026-07-23

- 容量感知重试：同 Key 退避、端点共享 worker 的容量错误处理。
- 管理台聊天面板。
- 热路径加固。

## [v0.3.0] - 2026-07-22

- 总览页密钥面板，支持运行时轮换 Admin Token。

## [v0.2.0] - 2026-07-22

- Tokens 使用窗口统计（24h / 7d / Top models）。
- 访问密钥按 RPM 限速。
- 智能探测：跳过近期有效的 Key，优先复检问题 Key。

## [v0.1.1] - 2026-07-22

- 模型映射支持 `*` 通配兜底。

## [v0.1.0] - 2026-07-22

首个版本：OpenAI 兼容的多端点 Key 池网关、日志自动清理、基于对话的 Key 探测、中英文 Web 管理台。

[v0.7.2]: https://github.com/azoway/somanyapikeys/releases/tag/v0.7.2
[v0.7.1]: https://github.com/azoway/somanyapikeys/releases/tag/v0.7.1
[v0.7.0]: https://github.com/azoway/somanyapikeys/releases/tag/v0.7.0
[v0.6.0]: https://github.com/azoway/somanyapikeys/releases/tag/v0.6.0
[v0.5.0]: https://github.com/azoway/somanyapikeys/releases/tag/v0.5.0
[v0.4.0]: https://github.com/azoway/somanyapikeys/releases/tag/v0.4.0
[v0.3.0]: https://github.com/azoway/somanyapikeys/releases/tag/v0.3.0
[v0.2.0]: https://github.com/azoway/somanyapikeys/releases/tag/v0.2.0
[v0.1.1]: https://github.com/azoway/somanyapikeys/releases/tag/v0.1.1
[v0.1.0]: https://github.com/azoway/somanyapikeys/releases/tag/v0.1.0
