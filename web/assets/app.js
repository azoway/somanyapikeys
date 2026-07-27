/**
 * somanyapikeys admin console
 * Dense ops UI for multi-endpoint OpenAI-compatible key-pool gateway.
 */

const TOKEN_KEY = "smak_admin_token";

const LANG_KEY = "smak_lang";
const THEME_KEY = "smak_theme";

const I18N = {
  zh: {
    brand_sub: "openai · key pool",
    login_title: "管理控制台",
    login_desc: "使用 ADMIN_TOKEN 登录。Token 仅保存在本机浏览器。",
    login_btn: "进入控制台",
    login_hint: "首次启动会自动生成管理密钥；也可使用环境变量 ADMIN_TOKEN。调用 /v1 请用「总览」中的访问密钥。",
    login_ok: "已登录",
    login_fail: "鉴权失败",
    nav_ops: "操作",
    nav_about: "关于",
    nav_dashboard: "总览",
    nav_endpoints: "API 端点",
    nav_keys: "Key列表",
    nav_import: "导入",
    nav_models: "模型",
    nav_chat: "聊天",
    nav_probe: "探测",
    nav_logs: "日志",
    nav_settings: "设置",
    nav_about_page: "说明",
    available: "可用",
    probe_on: "探测 开",
    probe_off: "探测 关",
    title_dashboard: "总览",
    title_keys: "Key列表",
    title_import: "导入",
    title_endpoints: "API 端点",
    title_models: "模型",
    title_chat: "聊天",
    title_probe: "探测",
    title_logs: "日志",
    title_settings: "设置",
    title_about: "说明",
    tab_request: "请求日志",
    tab_schedule: "调度日志",
    req_logs_title: "请求日志",
    req_logs_sub: "客户端每次代理请求一条",
    sched_logs_title: "调度日志",
    sched_logs_sub: "每次选 Key / 成功 / 换 Key 一条",
    import_title: "导入",
    import_sub: "每行一个 Key · 绑定端点 + 调度优先级",
    keys_empty: "暂无 Key",
    keys_empty_hint: "去「导入」粘贴 API Key，并选择端点与优先级",
    no_req_logs: "暂无请求日志",
    no_sched_logs: "暂无调度日志",
    view_sched: "调度",
    filter: "筛选",
    all_results: "全部结果",
    success: "成功",
    fail: "失败",
    prev: "上一页",
    next: "下一页",
    lang: "语言",
    logout: "退出",
    refresh: "刷新",
    theme_to_light: "切换到明亮主题",
    theme_to_dark: "切换到暗黑主题",
    source: "Source",
    login_expired: "登录已失效",
    console: "控制台",
    topbar_meta: "{n} 端点 · OpenAI 兼容代理",
    // common actions / labels
    copy: "复制",
    copied: "已复制",
    show: "查看",
    hide: "隐藏",
    dismiss: "关闭",
    close: "关闭",
    create: "创建",
    delete: "删除",
    deleted: "已删除",
    enable: "启用",
    disable: "禁用",
    apply: "应用",
    all: "全部",
    export: "导出",
    rotate: "轮换",
    probe: "探测",
    probing: "探测中…",
    unlimited: "不限",
    on_short: "开",
    off_short: "关",
    toast_refreshed: "已刷新",
    toast_exported: "已导出",
    n_minutes: "{n} 分钟",
    n_hours: "{n} 小时",
    n_days: "{n} 天",
    // dashboard
    dash_pool_keys: "池 Key",
    dash_pool_keys_hint: "上游池记录",
    dash_available: "可用",
    dash_available_hint: "启用且未冷却",
    dash_enabled: "启用中",
    dash_disabled_hint: "禁用 {n}",
    dash_endpoints: "端点",
    dash_success: "成功调用",
    dash_client_keys: "访问密钥",
    dash_total: "总计",
    dash_total_hint: "保留日志内",
    dash_input: "输入",
    dash_output: "输出",
    dash_overview: "概览",
    dash_overview_sub: "最近探测 {time} · 自动禁用失效 {auto}",
    dash_version: "版本 {version}",
    dash_version_commit: "版本 {version} · {commit}",
    dash_probe_all: "立即全量探测",
    dash_import_keys: "导入 Key",
    dash_tokens_title: "Tokens",
    dash_tokens_sub: "仅解析到 usage 的请求 · 流式默认注入 include_usage",
    th_reqs: "请求",
    dash_no_usage: "暂无 usage 样本。",
    dash_trend_title: "最近 30 天用量趋势",
    dash_trend_sub: "UTC 日 · 30 天 Σ {reqs} 请求 · {tokens} tokens",
    dash_trend_requests: "请求数",
    dash_trend_tokens: "Token 数",
    dash_trend_empty: "最近 30 天暂无用量",
    dash_trend_tip: "{day} · 请求 {reqs}（成功 {ok} / 失败 {fail}）· tokens {tokens}",
    // keys panel (dashboard)
    keys_panel_title: "密钥",
    keys_panel_sub: "管理「访问密钥」（客户端 /v1）与「管理密钥」（登录控制台）。上游厂商 Key 仍在 Key 列表。",
    tab_access_keys: "访问密钥",
    tab_admin_token: "管理密钥",
    ak_new: "新访问密钥",
    ak_label_ph: "备注",
    ak_custom_ph: "自定义（可选）",
    ak_expires_ph: "过期 RFC3339（可选）",
    ak_quota_ph: "Token 配额 · 0=不限",
    ak_models_ph: "模型白名单，逗号分隔 · 空=全部",
    ak_usage_html: "<span class=\"code\">Authorization: Bearer &lt;key&gt;</span> 调用 <span class=\"code\">/v1</span> · 可设过期、Token 配额与模型白名单",
    ak_empty: "暂无访问密钥",
    ak_empty_hint: "首次启动会自动生成。",
    ak_rpm_title: "每分钟上限 · 0=不限",
    ak_quota_title: "终身 Token 配额 · 0=不限",
    ak_models_title: "允许的模型（客户端请求 model）",
    ak_tokens_used: "已用 {used}{quota}",
    ak_reset_usage: "清零用量",
    toast_ak_quota: "配额已设为 {v}",
    toast_ak_models: "模型白名单已更新",
    toast_ak_expires: "过期时间已更新",
    toast_ak_usage_reset: "用量已清零",
    confirm_reset_ak_usage: "将该访问密钥的 tokens_used 清零？",
    th_secret: "密钥",
    th_label: "备注",
    th_on: "启用",
    th_used: "最近使用",
    th_quota: "配额/用量",
    th_expires: "过期",
    th_models: "模型",
    admin_rotated_banner: "管理密钥已轮换 — 请立即保存",
    admin_token_title: "管理密钥",
    admin_token_desc: "用于登录本控制台与调用 /admin/api。前缀 sk-admin-… · 轮换后旧会话立即失效。",
    admin_hidden: "已隐藏 — 点击查看",
    admin_token_note: "首次启动写入 <span class=\"code\">data/credentials.txt</span>。轮换后本浏览器会话会自动更新；其他设备需重新登录。",
    toast_empty_token: "密钥为空",
    confirm_rotate: "确认轮换管理密钥？旧密钥立即失效；本浏览器会自动更新登录态，其他设备需重新登录。",
    toast_rotated: "管理密钥已轮换",
    toast_ak_created: "访问密钥已创建",
    toast_rpm_set: "RPM 已设为 {v}",
    confirm_del_ak: "删除该访问密钥？",
    // keys page
    keys_title: "API Key 列表",
    keys_sub: "共 {total} 条 · 按优先级降序 · 单页 {limit} · 雷达按钮可自定义模型/对话探测",
    all_endpoints: "全部端点",
    filter_enabled_any: "启用状态",
    filter_enabled_only: "仅启用",
    filter_disabled_only: "仅禁用",
    keys_search_ph: "搜索 prefix / label / 端点…",
    selected: "已选",
    clear_selection: "清除选择",
    prio_title: "优先级越高越先调度",
    set_priority: "改优先级",
    key_test_title: "单 Key 对话探测",
    th_priority: "优先级",
    th_max_inflight: "并发上限",
    max_inflight_title: "单 Key 并发上限（0 = 不限）；满了跳下一个 Key",
    set_max_inflight: "改并发上限",
    prompt_max_inflight: "设置单 Key 并发上限（0 = 不限）",
    toast_max_inflight_set: "并发上限已设为 {v}",
    max_inflight_unlimited: "不限",
    th_endpoint: "端点",
    th_status: "状态",
    th_enabled: "启用",
    th_success: "成功",
    th_fail: "失败",
    th_last_used: "最近使用",
    th_error: "错误",
    th_name: "名称",
    prompt_priority: "设置优先级 (0-1000，越大越优先)",
    invalid_number: "无效数字",
    toast_priority_set: "优先级已设为 {p}",
    confirm_del_key: "删除该 Key？",
    key_not_on_page: "Key 不在当前页",
    select_or_enter_model: "请选择或输入模型",
    toast_test_ok: "探测成功 · {ms}ms",
    toast_test_fail: "探测失败 · {status}",
    confirm_del_selected: "删除选中的 {n} 个 Key？",
    toast_probing_n: "探测 {n} 个…",
    toast_probe_result: "完成 valid={valid} invalid={invalid} other={other}",
    toast_batch_done: "已处理 {n} 条",
    // key test modal
    key_test_running: "请求上游中…",
    key_test_reply: "模型回复",
    key_test_error_label: "错误 / 说明",
    key_test_raw: "原始响应",
    key_test_model: "探测模型",
    key_test_model_custom_ph: "或输入自定义 model id",
    key_test_message_label: "对话内容（user）",
    key_test_send: "发送探测",
    // import page
    import_endpoint_label: "API 端点（OpenAI 兼容）",
    import_no_endpoint: "请先添加端点",
    import_priority_label: "调度优先级（0–1000，越大越优先）",
    import_label_label: "可选 Label",
    import_label_ph: "例如 batch-nvidia-2026",
    import_submit: "导入到池",
    import_count: "{n} 行待导入",
    help_title: "说明",
    import_help_1: "端点可选系统预置（NVIDIA）或在「API 端点」页自定义。",
    import_help_2: "仅支持 <strong>OpenAI 兼容</strong> 上游（chat/completions、models 等）。",
    import_help_3: "同一批 Key 共用端点与优先级；导入后可在 Key列表 单条修改优先级。",
    import_help_4: "优先级高的 Key 优先被调度；同优先级内轮询。",
    import_help_5: "重复 Key 自动跳过，不覆盖已有状态。",
    paste_keys_first: "请粘贴 Key",
    select_endpoint_first: "请选择端点",
    toast_import_done: "导入完成：新增 {inserted}，跳过 {skipped}，无效 {invalid} · P{priority}",
    // endpoints page
    ep_list_title: "已配置端点",
    ep_list_sub: "Key 导入时绑定 · 探测与代理按 Key 端点转发",
    ep_empty: "暂无端点",
    ep_system: "系统预置",
    ep_add_title: "添加自定义端点",
    ep_name_ph: "例如 OpenAI / 自建网关",
    ep_url_label: "Base URL（OpenAI 兼容，含 /v1）",
    ep_add_btn: "添加端点",
    ep_add_note: "系统预置：<span class=\"code\">https://integrate.api.nvidia.com/v1</span>。自定义端点须为 OpenAI 兼容协议。",
    base_url_required: "请填写 Base URL",
    toast_ep_added: "端点已添加",
    confirm_del_ep: "删除该端点？需先清空绑定 Key。",
    // models page
    models_title: "上游模型探测",
    models_sub: "对端点发 GET /models 拉取支持的模型列表并缓存 · 共 {n} 条显示",
    models_filter_ph: "筛选 model id",
    models_refresh: "刷新缓存",
    models_discover: "探测模型",
    models_empty: "暂无模型缓存",
    models_empty_desc: "选择端点后点击「探测模型」，需该端点下有启用中的 Key",
    th_discovered: "探测时间",
    map_btn: "映射",
    map_btn_title: "以此为上游目标新建映射",
    map_global: "全局",
    maps_title: "模型映射",
    maps_sub: "客户端请求中的 model 在转发前改写为上游真实 model · 端点规则优先于全局",
    map_client_label: "客户端 Model",
    map_client_ph: "例如 gpt-4o / claude-3 / *（兜底）",
    map_target_label: "上游 Target Model",
    map_target_ph: "例如 meta/llama-3.1-8b-instruct",
    map_scope_label: "作用范围",
    map_note_label: "备注（可选）",
    map_note_ph: "说明用途",
    map_global_all: "全局（所有端点）",
    map_add_btn: "添加映射",
    map_import_summary: "批量导入映射（CSV）",
    map_import_label: "client_model,target_model[,endpoint_id][,note] 每行一条（client_model 可用 * 兜底）",
    map_import_btn: "批量导入",
    map_note_html: "解析顺序：端点精确 → 全局精确 → 端点 <span class=\"code\">*</span> → 全局 <span class=\"code\">*</span> → 原样转发。<span class=\"code\">*</span> 为全量兜底（不是前缀通配），不会出现在 <span class=\"code\">GET /v1/models</span>。请求日志记录客户端原始 model 与 mapped_model；调度日志在改写时标注 <span class=\"code\">model A → B</span>。",
    th_client: "客户端",
    th_target: "上游目标",
    th_scope: "范围",
    th_note: "备注",
    maps_empty: "暂无映射",
    toast_discovering: "正在探测上游模型…",
    toast_discover_done: "探测完成 {ok}/{total} 端点",
    toast_discover_partial: "完成 {ok}/{total} · {err}",
    toast_map_from: "已填入上游目标，请填写客户端 model",
    map_fields_required: "请填写客户端与上游 model",
    toast_map_added: "映射已添加",
    paste_csv_first: "请粘贴 CSV 行",
    toast_map_import_done: "导入完成：新增 {inserted} · 更新 {updated} · 无效 {invalid}",
    confirm_del_map: "删除该映射？",
    // chat page
    chat_empty_title: "在线试聊",
    chat_empty_sub: "「网关」模式用访问密钥走完整 /v1 调度；「单 Key」模式固定一把上游池 Key。",
    chat_role_assistant: "助手",
    chat_role_you: "你",
    chat_session: "会话配置",
    chat_session_sub: "网关模式与真实客户端调用路径一致",
    chat_mode: "模式",
    chat_mode_gateway: "网关（访问密钥）",
    chat_mode_upstream: "单上游 Key",
    chat_access_key: "访问密钥",
    chat_select: "— 选择 —",
    chat_no_access_keys: "暂无访问密钥",
    chat_upstream_key: "上游 Key",
    chat_no_upstream_keys: "列表为空时可先打开 Key 列表刷新",
    chat_model: "模型",
    chat_stream: "流式输出",
    chat_stream_gateway_only: "— 仅网关模式",
    chat_system_label: "System（可选）",
    chat_clear: "清空会话",
    chat_conversation: "对话",
    chat_messages: "条消息",
    chat_generating: " · 生成中…",
    chat_input_ph: "输入消息… Enter 发送，Shift+Enter 换行",
    chat_stop: "停止",
    chat_send: "发送",
    chat_enter_message: "请输入消息",
    chat_select_model: "请选择模型",
    chat_select_ak: "请选择访问密钥",
    chat_select_uk: "请选择上游 Key",
    chat_empty_response: "（空响应）",
    chat_stopped: "已停止",
    // probe page
    probe_title: "Key 探测",
    probe_sub: "对各 Key 发最小 chat/completions（max_tokens=1）校验鉴权；不用 /models（NVIDIA 对坏 Key 也返回 200）",
    probe_scheduled: "定时探测",
    probe_scheduled_desc: "按下方频率自动扫描启用中的 Key（智能模式可跳过近期 valid）",
    probe_smart: "智能探测",
    probe_smart_desc: "定时任务优先问题 Key；近期 valid 可跳过以省配额。手动「立即全量」仍扫全部",
    probe_interval: "探测频率",
    probe_interval_desc: "当前 <span class=\"code\">{current}</span> · 范围 1m–365d",
    probe_interval_warn: "间隔 ≥7 天时失效 Key 可能长期留在池中",
    probe_custom_ph: "如 45m / 7d",
    probe_apply_custom: "应用自定义",
    probe_auto_disable: "自动禁用失效 Key",
    probe_auto_disable_desc: "invalid / exhausted 时自动 enabled=false",
    probe_all_now: "立即全量探测",
    probe_all_now_desc: "并发探测所有启用 Key",
    probe_start: "开始探测",
    toast_probe_on: "已开启定时探测",
    toast_probe_off: "已关闭定时探测",
    toast_smart_on: "已开启智能探测",
    toast_smart_off: "已关闭智能探测（定时全量）",
    toast_autodisable_on: "已开启自动禁用",
    toast_autodisable_off: "已关闭自动禁用",
    interval_required: "请输入间隔，例如 45m、2h 或 7d",
    toast_interval_set: "探测频率已设为 {v}",
    toast_probe_all_started: "全量探测已开始…",
    toast_probe_all_done: "探测完成：valid {valid} / invalid {invalid} / other {other}",
    // settings page
    cleanup_title: "日志自动清理",
    cleanup_sub: "限制 request_logs / schedule_logs 行数，避免 SQLite 无限膨胀",
    cleanup_enable: "启用自动清理",
    cleanup_enable_desc: "按间隔删除超出保留条数的旧日志（默认开启）",
    cleanup_interval: "清理间隔",
    cleanup_interval_desc: "当前 <span class=\"code\">{current}</span> · 启动约 30s 后也会跑一次",
    cleanup_keep: "保留条数",
    cleanup_keep_desc: "请求日志 / 调度日志 · 当前 <span class=\"code\">{req}</span> / <span class=\"code\">{sched}</span>",
    keep_req_ph: "请求条数",
    keep_sched_ph: "调度条数",
    cleanup_stock: "当前库存",
    cleanup_stock_desc: "请求 {req} · 调度 {sched} · 上次清理 {last}",
    cleanup_never: "尚未执行",
    cleaning: "清理中…",
    cleanup_now: "立即清理",
    toast_cleanup_on: "已开启日志自动清理",
    toast_cleanup_off: "已关闭日志自动清理",
    toast_cleanup_interval_set: "清理间隔已设为 {v}",
    toast_keep_set: "保留条数：请求 {req} / 调度 {sched}",
    keep_req_min: "请求保留条数至少 100",
    keep_sched_min: "调度保留条数至少 100",
    toast_cleaning: "正在清理…",
    toast_cleanup_done: "清理完成：删除请求 {req} · 调度 {sched}",
    webhook_title: "Webhook 告警",
    webhook_sub: "Key 被自动禁用、池耗尽、探测失败率过高时推送通知（同类事件 10 分钟内只报一次）",
    webhook_enable: "启用 Webhook",
    webhook_enable_desc: "关闭后所有告警静默；发送失败仅记日志，不重试",
    webhook_url_label: "Webhook URL",
    webhook_url_desc: "Telegram 需填完整 sendMessage 地址并带 chat_id 参数",
    webhook_url_ph: "https://hooks.example.com/…",
    webhook_format_label: "消息格式",
    webhook_format_desc: "generic=原始 JSON；feishu / wecom / telegram 为对应机器人格式",
    webhook_save: "保存",
    webhook_test: "发送测试",
    toast_webhook_on: "已开启 Webhook 告警",
    toast_webhook_off: "已关闭 Webhook 告警",
    toast_webhook_saved: "Webhook 配置已保存",
    toast_webhook_testing: "正在发送测试通知…",
    toast_webhook_test_ok: "测试通知已发送",
    backup_title: "备份与恢复",
    backup_sub: "一键导出配置包 / 下载数据库快照 / 导入合并恢复",
    backup_export_cfg: "导出配置",
    backup_export_cfg_desc: "端点、上游 Key、模型映射、访问密钥与运行时设置打包为 JSON（含明文密钥，妥善保管）",
    backup_export_btn: "下载 JSON",
    backup_db: "数据库备份",
    backup_db_desc: "在线生成一致性 SQLite 快照（VACUUM INTO），含日志与统计",
    backup_db_btn: "下载数据库",
    backup_import: "导入配置",
    backup_import_desc: "选择导出的 JSON 配置包，按自然键合并（新建 / 更新 / 跳过），不影响运行统计",
    backup_import_btn: "选择文件导入",
    backup_import_confirm: "导入将按自然键合并配置包：同名端点 / 相同 Key / 相同访问密钥会被更新为包内的值，运行时设置也会被覆盖。确认导入？",
    backup_files_warn: "数据库备份不包含 data/key_encryption.secret 与 data/key_encryption.salt 两个文件。开启落盘加密时，请务必将两者与数据库一并备份——缺任何一个，enc:v2 加密记录都无法恢复。",
    backup_invalid_json: "所选文件不是有效的 JSON 配置包",
    toast_backup_exported: "配置包已导出",
    toast_backup_db_done: "数据库快照已下载",
    toast_backup_imported: "配置导入完成",
    backup_result_title: "上次导入结果",
    backup_result_endpoints: "端点",
    backup_result_api_keys: "上游 Key",
    backup_result_model_maps: "模型映射",
    backup_result_access_keys: "访问密钥",
    backup_result_line: "新建 {c} · 更新 {u} · 跳过 {s}{invalid}",
    backup_result_invalid: " · 无效 {n}",
    backup_result_settings: "设置：应用 {a} · 拒绝 {r}",
    runtime_title: "运行时",
    rt_upstream: "默认上游（环境变量）",
    rt_listen: "监听",
    rt_retry: "单请求最大换 Key 次数",
    rt_cooldown: "限流冷却",
    rt_encryption: "Key 加密 at rest",
    rt_async_logs: "异步日志",
    rt_metrics: "Metrics /v1 限流",
    rt_cors: "CORS / 私有端点",
    rt_access_keys: "客户端访问密钥",
    rt_access_keys_desc: "{n} 条 · 在「总览」页管理",
    rt_credentials: "首次凭证文件",
    env_title: "环境变量",
    env_help_1: "<span class=\"code\">ADMIN_TOKEN</span> / <span class=\"code\">GATEWAY_TOKEN</span> 留空则首次自动生成（禁止 change-me-*）",
    env_help_2: "<span class=\"code\">KEY_ENCRYPTION_SECRET</span> 落盘 AES-GCM；留空则首次自动生成（data/key_encryption.secret）",
    env_help_3: "<span class=\"code\">CORS_ORIGINS</span> 空=关闭 · *=全部 · 逗号白名单",
    env_help_4: "<span class=\"code\">ALLOW_PRIVATE_ENDPOINTS</span> 自定义端点 SSRF 放行",
    env_help_5: "<span class=\"code\">GATEWAY_RATE_LIMIT_PER_MIN</span> 网关 per-IP 限流",
    // about page
    about_lead: "多端点、带优先级的 API Key 中转站。默认对接 NVIDIA Integrate API，也可接入任意 OpenAI 兼容上游。对客户端只暴露一个稳定入口，内部自动选 Key、换 Key、记日志。",
    about_github: "GitHub 仓库",
    about_core_title: "核心能力",
    about_core_1: "<strong>OpenAI 兼容代理</strong>：/v1/* 转发，支持流式 SSE。",
    about_core_2: "<strong>多 API 端点</strong>：系统预置 NVIDIA，可自定义任意 OpenAI 兼容 base URL。",
    about_core_3: "<strong>Key 绑定端点</strong>：导入时选择端点；探测与调度按 Key 所属端点访问。",
    about_core_4: "<strong>调度优先级</strong>：0–1000，数值越大越优先；同优先级内轮询。",
    about_core_5: "<strong>自动切换</strong>：限流 / 失效 / 额度用尽时换 Key 重试。",
    about_core_6: "<strong>探测</strong>：定时/手动校验，可自动禁用失效 Key。",
    about_core_7: "<strong>请求日志 + 调度日志</strong>：完整追溯每次选 Key 与上游结果。",
    about_core_8: "<strong>日志自动清理</strong>：可配置保留条数与间隔，防止数据库无限膨胀。",
    about_core_9: "<strong>模型探测 + 映射</strong>：拉取上游 /models；客户端 model 可改写为上游 id。",
    about_flow_title: "推荐工作流",
    about_flow_1: "在「API 端点」确认或添加上游 base URL。",
    about_flow_2: "「导入」粘贴 Key，选择端点与优先级。",
    about_flow_3: "「探测」验证有效性，必要时开启自动禁用。",
    about_flow_4: "客户端使用「总览」中的访问密钥 + <span class=\"code\">/v1</span> 调用（不是 Key列表里的上游 Key）。",
    about_flow_5: "出问题看「日志」。",
    about_code_comment: "访问密钥，见「总览」页",
    about_sched_title: "调度规则",
    about_sched_1: "仅选 enabled、端点 enabled、未冷却、非 invalid/exhausted 的 Key。",
    about_sched_2: "排序：优先级 DESC → 状态健康度 → 成功率 → 轮询。",
    about_sched_3: "单请求最多换 Key 次数由 <span class=\"code\">RETRY_MAX_KEY_SWITCHES</span> 控制（默认 5）。",
    about_sched_4: "流式一旦写出响应头，不再中途换 Key。",
    about_sec_title: "安全边界",
    about_sec_1: "Key 明文存本地 SQLite，限制 <span class=\"code\">data/</span> 权限。",
    about_sec_2: "列表与日志只展示 Key 前缀。",
    about_sec_3: "生产务必修改默认 Token；建议内网或 TLS。",
    about_sec_4: "自定义端点须为可信 OpenAI 兼容服务。",
  },
  en: {
    brand_sub: "openai · key pool",
    login_title: "Admin console",
    login_desc: "Sign in with ADMIN_TOKEN. Token is stored only in this browser.",
    login_btn: "Enter console",
    login_hint: "First run auto-generates admin token. Use Access keys on Dashboard for /v1 clients.",
    login_ok: "Signed in",
    login_fail: "Auth failed",
    nav_ops: "Ops",
    nav_about: "About",
    nav_dashboard: "Dashboard",
    nav_endpoints: "API Endpoints",
    nav_keys: "Keys",
    nav_import: "Import",
    nav_models: "Models",
    nav_chat: "Chat",
    nav_probe: "Probe",
    nav_logs: "Logs",
    nav_settings: "Settings",
    nav_about_page: "About",
    available: "available",
    probe_on: "Probe on",
    probe_off: "Probe off",
    title_dashboard: "Dashboard",
    title_keys: "Keys",
    title_import: "Import",
    title_endpoints: "API Endpoints",
    title_models: "Models",
    title_chat: "Chat",
    title_probe: "Probe",
    title_logs: "Logs",
    title_settings: "Settings",
    title_about: "About",
    tab_request: "Request logs",
    tab_schedule: "Schedule logs",
    req_logs_title: "Request logs",
    req_logs_sub: "One row per client proxy request",
    sched_logs_title: "Schedule logs",
    sched_logs_sub: "One row per key pick / success / switch",
    import_title: "Import",
    import_sub: "One key per line · endpoint + priority",
    keys_empty: "No keys yet",
    keys_empty_hint: "Go to Import to paste API keys",
    no_req_logs: "No request logs",
    no_sched_logs: "No schedule logs",
    view_sched: "Schedule",
    filter: "Filter",
    all_results: "All",
    success: "Success",
    fail: "Failed",
    prev: "Prev",
    next: "Next",
    lang: "Lang",
    logout: "Log out",
    refresh: "Refresh",
    theme_to_light: "Switch to light theme",
    theme_to_dark: "Switch to dark theme",
    source: "Source",
    login_expired: "Session expired",
    console: "Console",
    topbar_meta: "{n} endpoints · OpenAI-compatible proxy",
    // common actions / labels
    copy: "Copy",
    copied: "Copied",
    show: "Show",
    hide: "Hide",
    dismiss: "Dismiss",
    close: "Close",
    create: "Create",
    delete: "Delete",
    deleted: "Deleted",
    enable: "Enable",
    disable: "Disable",
    apply: "Apply",
    all: "All",
    export: "Export",
    rotate: "Rotate",
    probe: "Probe",
    probing: "Probing…",
    unlimited: "unlimited",
    on_short: "on",
    off_short: "off",
    toast_refreshed: "Refreshed",
    toast_exported: "Exported",
    n_minutes: "{n} min",
    n_hours: "{n} h",
    n_days: "{n} d",
    // dashboard
    dash_pool_keys: "Pool keys",
    dash_pool_keys_hint: "Upstream records",
    dash_available: "Available",
    dash_available_hint: "Enabled · not cooling",
    dash_enabled: "Enabled",
    dash_disabled_hint: "Disabled {n}",
    dash_endpoints: "Endpoints",
    dash_success: "Success",
    dash_client_keys: "Client keys",
    dash_total: "Total",
    dash_total_hint: "Retained logs",
    dash_input: "Input",
    dash_output: "Output",
    dash_overview: "Overview",
    dash_overview_sub: "Last probe {time} · auto-disable {auto}",
    dash_version: "Version {version}",
    dash_version_commit: "Version {version} · {commit}",
    dash_probe_all: "Probe all",
    dash_import_keys: "Import",
    dash_tokens_title: "Token usage",
    dash_tokens_sub: "Parsed upstream usage only · stream injects include_usage by default",
    th_reqs: "Reqs",
    dash_no_usage: "No usage samples yet.",
    dash_trend_title: "30-day usage trend",
    dash_trend_sub: "UTC days · 30d Σ {reqs} requests · {tokens} tokens",
    dash_trend_requests: "Requests",
    dash_trend_tokens: "Tokens",
    dash_trend_empty: "No usage in the last 30 days",
    dash_trend_tip: "{day} · {reqs} requests ({ok} ok / {fail} failed) · {tokens} tokens",
    // keys panel (dashboard)
    keys_panel_title: "Keys",
    keys_panel_sub: "Client access keys (/v1) and admin login token. Upstream provider keys stay under Key list.",
    tab_access_keys: "Access keys",
    tab_admin_token: "Admin token",
    ak_new: "New access key",
    ak_label_ph: "Label",
    ak_custom_ph: "Custom secret (optional)",
    ak_expires_ph: "Expiry RFC3339 (optional)",
    ak_quota_ph: "Token quota · 0=unlimited",
    ak_models_ph: "Model allowlist, comma-separated · empty=all",
    ak_usage_html: "<span class=\"code\">Authorization: Bearer &lt;key&gt;</span> → <span class=\"code\">/v1</span> · optional expiry, token quota, model allowlist",
    ak_empty: "No access keys",
    ak_empty_hint: "Created on first run.",
    ak_rpm_title: "RPM · 0=unlimited",
    ak_quota_title: "Lifetime token quota · 0=unlimited",
    ak_models_title: "Allowed client model ids",
    ak_tokens_used: "used {used}{quota}",
    ak_reset_usage: "Reset usage",
    toast_ak_quota: "Quota set to {v}",
    toast_ak_models: "Model allowlist updated",
    toast_ak_expires: "Expiry updated",
    toast_ak_usage_reset: "Usage reset",
    confirm_reset_ak_usage: "Reset tokens_used for this access key to 0?",
    th_secret: "Secret",
    th_label: "Label",
    th_on: "On",
    th_used: "Used",
    th_quota: "Quota/used",
    th_expires: "Expires",
    th_models: "Models",
    admin_rotated_banner: "Admin token rotated — save now",
    admin_token_title: "Admin login token",
    admin_token_desc: "Used to open this console and call /admin/api. Prefix sk-admin-… · Rotating invalidates old sessions.",
    admin_hidden: "Hidden — click Show",
    admin_token_note: "Also stored in <span class=\"code\">data/credentials.txt</span> on first run. After rotate, update localStorage login yourself (auto-updated in this browser).",
    toast_empty_token: "Empty token",
    confirm_rotate: "Rotate admin token? Current sessions (this browser will auto-update) and old logins will stop working.",
    toast_rotated: "Admin token rotated",
    toast_ak_created: "Access key created",
    toast_rpm_set: "RPM set to {v}",
    confirm_del_ak: "Delete this access key?",
    // keys page
    keys_title: "API keys",
    keys_sub: "{total} total · priority desc · {limit} per page · radar button runs a custom chat probe",
    all_endpoints: "All endpoints",
    filter_enabled_any: "Enabled?",
    filter_enabled_only: "Enabled only",
    filter_disabled_only: "Disabled only",
    keys_search_ph: "Search prefix / label / endpoint…",
    selected: "Selected",
    clear_selection: "Clear selection",
    prio_title: "Higher priority is scheduled first",
    set_priority: "Set priority",
    key_test_title: "Single-key chat probe",
    th_priority: "Priority",
    th_max_inflight: "Max inflight",
    max_inflight_title: "Per-key concurrency cap (0 = unlimited); full keys are skipped",
    set_max_inflight: "Set max inflight",
    prompt_max_inflight: "Set per-key concurrency cap (0 = unlimited)",
    toast_max_inflight_set: "Max inflight set to {v}",
    max_inflight_unlimited: "∞",
    th_endpoint: "Endpoint",
    th_status: "Status",
    th_enabled: "Enabled",
    th_success: "Success",
    th_fail: "Fails",
    th_last_used: "Last used",
    th_error: "Error",
    th_name: "Name",
    prompt_priority: "Set priority (0-1000, higher first)",
    invalid_number: "Invalid number",
    toast_priority_set: "Priority set to {p}",
    confirm_del_key: "Delete this key?",
    key_not_on_page: "Key not on this page",
    select_or_enter_model: "Select or enter a model",
    toast_test_ok: "Probe ok · {ms}ms",
    toast_test_fail: "Probe failed · {status}",
    confirm_del_selected: "Delete {n} selected keys?",
    toast_probing_n: "Probing {n}…",
    toast_probe_result: "Done valid={valid} invalid={invalid} other={other}",
    toast_batch_done: "{n} processed",
    // key test modal
    key_test_running: "Contacting upstream…",
    key_test_reply: "Model reply",
    key_test_error_label: "Error / detail",
    key_test_raw: "Raw response",
    key_test_model: "Probe model",
    key_test_model_custom_ph: "or enter a custom model id",
    key_test_message_label: "Message (user)",
    key_test_send: "Send probe",
    // import page
    import_endpoint_label: "API endpoint (OpenAI-compatible)",
    import_no_endpoint: "Add an endpoint first",
    import_priority_label: "Priority (0–1000, higher first)",
    import_label_label: "Optional label",
    import_label_ph: "e.g. batch-nvidia-2026",
    import_submit: "Import to pool",
    import_count: "{n} lines to import",
    help_title: "Notes",
    import_help_1: "Pick the system NVIDIA endpoint or add custom ones under API Endpoints.",
    import_help_2: "Only <strong>OpenAI-compatible</strong> upstreams (chat/completions, models, …).",
    import_help_3: "A batch shares endpoint and priority; adjust per key later in Keys.",
    import_help_4: "Higher priority keys are scheduled first; round-robin within a tier.",
    import_help_5: "Duplicate keys are skipped and keep their state.",
    paste_keys_first: "Paste keys first",
    select_endpoint_first: "Select an endpoint",
    toast_import_done: "Imported: {inserted} added, {skipped} skipped, {invalid} invalid · P{priority}",
    // endpoints page
    ep_list_title: "Configured endpoints",
    ep_list_sub: "Bound at key import · probe and proxy follow each key's endpoint",
    ep_empty: "No endpoints",
    ep_system: "system built-in",
    ep_add_title: "Add custom endpoint",
    ep_name_ph: "e.g. OpenAI / self-hosted gateway",
    ep_url_label: "Base URL (OpenAI-compatible, with /v1)",
    ep_add_btn: "Add endpoint",
    ep_add_note: "System built-in: <span class=\"code\">https://integrate.api.nvidia.com/v1</span>. Custom endpoints must speak the OpenAI-compatible protocol.",
    base_url_required: "Base URL is required",
    toast_ep_added: "Endpoint added",
    confirm_del_ep: "Delete this endpoint? Remove its keys first.",
    // models page
    models_title: "Upstream model discovery",
    models_sub: "GET /models per endpoint, cached · {n} shown",
    models_filter_ph: "Filter model id",
    models_refresh: "Refresh cache",
    models_discover: "Discover models",
    models_empty: "No cached models",
    models_empty_desc: "Pick an endpoint and click Discover; it needs an enabled key on that endpoint",
    th_discovered: "Discovered",
    map_btn: "Map",
    map_btn_title: "Create a mapping targeting this model",
    map_global: "global",
    maps_title: "Model mapping",
    maps_sub: "Rewrites client model to the real upstream model before forwarding · endpoint rules beat global",
    map_client_label: "Client model",
    map_client_ph: "e.g. gpt-4o / claude-3 / * (fallback)",
    map_target_label: "Upstream target model",
    map_target_ph: "e.g. meta/llama-3.1-8b-instruct",
    map_scope_label: "Scope",
    map_note_label: "Note (optional)",
    map_note_ph: "What is this for",
    map_global_all: "Global (all endpoints)",
    map_add_btn: "Add mapping",
    map_import_summary: "Bulk import mappings (CSV)",
    map_import_label: "client_model,target_model[,endpoint_id][,note] one per line (* as client_model = fallback)",
    map_import_btn: "Bulk import",
    map_note_html: "Resolution order: endpoint exact → global exact → endpoint <span class=\"code\">*</span> → global <span class=\"code\">*</span> → pass through. <span class=\"code\">*</span> is a catch-all (not a prefix wildcard) and never appears in <span class=\"code\">GET /v1/models</span>. Request logs keep the original client model and mapped_model; schedule logs mark rewrites as <span class=\"code\">model A → B</span>.",
    th_client: "Client",
    th_target: "Target",
    th_scope: "Scope",
    th_note: "Note",
    maps_empty: "No mappings",
    toast_discovering: "Discovering upstream models…",
    toast_discover_done: "Discovered {ok}/{total} endpoints",
    toast_discover_partial: "Done {ok}/{total} · {err}",
    toast_map_from: "Target filled — now enter the client model",
    map_fields_required: "Client and target model are required",
    toast_map_added: "Mapping added",
    paste_csv_first: "Paste CSV lines first",
    toast_map_import_done: "Imported: {inserted} added · {updated} updated · {invalid} invalid",
    confirm_del_map: "Delete this mapping?",
    // chat page
    chat_empty_title: "Try the gateway live",
    chat_empty_sub: "Gateway mode uses a client access key through full /v1 scheduling. Upstream mode pins one pool key.",
    chat_role_assistant: "Assistant",
    chat_role_you: "You",
    chat_session: "Session",
    chat_session_sub: "Same path as real /v1 clients in gateway mode",
    chat_mode: "Mode",
    chat_mode_gateway: "Gateway (access key)",
    chat_mode_upstream: "Upstream pool key",
    chat_access_key: "Access key",
    chat_select: "— select —",
    chat_no_access_keys: "No access keys",
    chat_upstream_key: "Upstream key",
    chat_no_upstream_keys: "Load keys… open Keys page once if empty",
    chat_model: "Model",
    chat_stream: "Stream (SSE)",
    chat_stream_gateway_only: "— gateway only",
    chat_system_label: "System prompt (optional)",
    chat_clear: "Clear chat",
    chat_conversation: "Conversation",
    chat_messages: "messages",
    chat_generating: " · generating…",
    chat_input_ph: "Message… (Enter send, Shift+Enter newline)",
    chat_stop: "Stop",
    chat_send: "Send",
    chat_enter_message: "Enter a message",
    chat_select_model: "Select a model",
    chat_select_ak: "Select an access key",
    chat_select_uk: "Select an upstream key",
    chat_empty_response: "(empty response)",
    chat_stopped: "Stopped",
    // probe page
    probe_title: "Key probe",
    probe_sub: "Sends a minimal chat/completions (max_tokens=1) per key to verify auth; /models is not used (NVIDIA returns 200 even for bad keys)",
    probe_scheduled: "Scheduled probe",
    probe_scheduled_desc: "Scans enabled keys at the interval below (smart mode may skip recently valid ones)",
    probe_smart: "Smart probe",
    probe_smart_desc: "Scheduled runs prioritize problem keys; recently valid ones can be skipped to save quota. Manual full probe still scans all",
    probe_interval: "Probe interval",
    probe_interval_desc: "Current <span class=\"code\">{current}</span> · range 1m–365d",
    probe_interval_warn: "with intervals ≥7d dead keys may stay in the pool for a long time",
    probe_custom_ph: "e.g. 45m / 7d",
    probe_apply_custom: "Apply custom",
    probe_auto_disable: "Auto-disable dead keys",
    probe_auto_disable_desc: "Sets enabled=false on invalid / exhausted",
    probe_all_now: "Full probe now",
    probe_all_now_desc: "Probes all enabled keys concurrently",
    probe_start: "Start probe",
    toast_probe_on: "Scheduled probe enabled",
    toast_probe_off: "Scheduled probe disabled",
    toast_smart_on: "Smart probe enabled",
    toast_smart_off: "Smart probe disabled (scheduled full scans)",
    toast_autodisable_on: "Auto-disable enabled",
    toast_autodisable_off: "Auto-disable disabled",
    interval_required: "Enter an interval, e.g. 45m, 2h or 7d",
    toast_interval_set: "Probe interval set to {v}",
    toast_probe_all_started: "Full probe started…",
    toast_probe_all_done: "Probe done: valid {valid} / invalid {invalid} / other {other}",
    // settings page
    cleanup_title: "Log auto-cleanup",
    cleanup_sub: "Caps request_logs / schedule_logs rows to keep SQLite from growing forever",
    cleanup_enable: "Enable auto-cleanup",
    cleanup_enable_desc: "Deletes logs beyond the retention counts on an interval (on by default)",
    cleanup_interval: "Cleanup interval",
    cleanup_interval_desc: "Current <span class=\"code\">{current}</span> · also runs ~30s after startup",
    cleanup_keep: "Retention",
    cleanup_keep_desc: "Request / schedule logs · current <span class=\"code\">{req}</span> / <span class=\"code\">{sched}</span>",
    keep_req_ph: "request rows",
    keep_sched_ph: "schedule rows",
    cleanup_stock: "Current rows",
    cleanup_stock_desc: "Requests {req} · schedule {sched} · last cleanup {last}",
    cleanup_never: "not yet run",
    cleaning: "Cleaning…",
    cleanup_now: "Clean now",
    toast_cleanup_on: "Log auto-cleanup enabled",
    toast_cleanup_off: "Log auto-cleanup disabled",
    toast_cleanup_interval_set: "Cleanup interval set to {v}",
    toast_keep_set: "Retention: requests {req} / schedule {sched}",
    keep_req_min: "Request retention must be ≥ 100",
    keep_sched_min: "Schedule retention must be ≥ 100",
    toast_cleaning: "Cleaning…",
    toast_cleanup_done: "Cleanup done: {req} request · {sched} schedule rows deleted",
    webhook_title: "Webhook alerts",
    webhook_sub: "Push a notification when a key is auto-disabled, the pool runs dry, or a probe batch fails hard (each event type at most once per 10 min)",
    webhook_enable: "Enable webhook",
    webhook_enable_desc: "Off silences all alerts; failed sends are logged, never retried",
    webhook_url_label: "Webhook URL",
    webhook_url_desc: "For Telegram paste the full sendMessage URL including the chat_id query param",
    webhook_url_ph: "https://hooks.example.com/…",
    webhook_format_label: "Message format",
    webhook_format_desc: "generic = raw JSON; feishu / wecom / telegram use the matching bot payloads",
    webhook_save: "Save",
    webhook_test: "Send test",
    toast_webhook_on: "Webhook alerts enabled",
    toast_webhook_off: "Webhook alerts disabled",
    toast_webhook_saved: "Webhook settings saved",
    toast_webhook_testing: "Sending test notification…",
    toast_webhook_test_ok: "Test notification delivered",
    backup_title: "Backup & restore",
    backup_sub: "Export the config bundle / download a DB snapshot / import & merge",
    backup_export_cfg: "Export config",
    backup_export_cfg_desc: "Endpoints, upstream keys, model maps, access keys and runtime settings as one JSON (contains plaintext secrets — store safely)",
    backup_export_btn: "Download JSON",
    backup_db: "Database backup",
    backup_db_desc: "Consistent online SQLite snapshot (VACUUM INTO), including logs and stats",
    backup_db_btn: "Download database",
    backup_import: "Import config",
    backup_import_desc: "Pick an exported JSON bundle; merged by natural key (created / updated / skipped), runtime stats untouched",
    backup_import_btn: "Choose file & import",
    backup_import_confirm: "Import merges the bundle by natural key: matching endpoints / keys / access keys are updated to the bundle's values, and runtime settings are overwritten. Continue?",
    backup_files_warn: "The database backup does NOT include data/key_encryption.secret and data/key_encryption.salt. With at-rest encryption enabled, back up both files together with the database — losing either makes enc:v2 records unrecoverable.",
    backup_invalid_json: "Selected file is not a valid JSON config bundle",
    toast_backup_exported: "Config bundle exported",
    toast_backup_db_done: "Database snapshot downloaded",
    toast_backup_imported: "Config import finished",
    backup_result_title: "Last import result",
    backup_result_endpoints: "Endpoints",
    backup_result_api_keys: "Upstream keys",
    backup_result_model_maps: "Model maps",
    backup_result_access_keys: "Access keys",
    backup_result_line: "created {c} · updated {u} · skipped {s}{invalid}",
    backup_result_invalid: " · invalid {n}",
    backup_result_settings: "Settings: applied {a} · rejected {r}",
    runtime_title: "Runtime",
    rt_upstream: "Default upstream (env)",
    rt_listen: "Listen",
    rt_retry: "Max key switches per request",
    rt_cooldown: "Rate-limit cooldown",
    rt_encryption: "Key encryption at rest",
    rt_async_logs: "Async logs",
    rt_metrics: "Metrics · /v1 rate limit",
    rt_cors: "CORS / private endpoints",
    rt_access_keys: "Client access keys",
    rt_access_keys_desc: "{n} · managed on Dashboard",
    rt_credentials: "First-run credentials file",
    env_title: "Environment variables",
    env_help_1: "<span class=\"code\">ADMIN_TOKEN</span> / <span class=\"code\">GATEWAY_TOKEN</span> auto-generated on first run when empty (change-me-* rejected)",
    env_help_2: "<span class=\"code\">KEY_ENCRYPTION_SECRET</span> AES-GCM at rest; auto-generated on first run when empty (data/key_encryption.secret)",
    env_help_3: "<span class=\"code\">CORS_ORIGINS</span> empty=off · *=all · comma allowlist",
    env_help_4: "<span class=\"code\">ALLOW_PRIVATE_ENDPOINTS</span> allow private custom endpoints (SSRF)",
    env_help_5: "<span class=\"code\">GATEWAY_RATE_LIMIT_PER_MIN</span> gateway per-IP rate limit",
    // about page
    about_lead: "A multi-endpoint, priority-aware API key relay. Defaults to the NVIDIA Integrate API and works with any OpenAI-compatible upstream. Clients see one stable entry point while it picks keys, switches keys and logs everything internally.",
    about_github: "GitHub repo",
    about_core_title: "Core features",
    about_core_1: "<strong>OpenAI-compatible proxy</strong>: forwards /v1/* with streaming SSE.",
    about_core_2: "<strong>Multiple endpoints</strong>: NVIDIA built in, any OpenAI-compatible base URL as custom.",
    about_core_3: "<strong>Keys bound to endpoints</strong>: chosen at import; probe and scheduling follow the key's endpoint.",
    about_core_4: "<strong>Priority scheduling</strong>: 0–1000, higher first; round-robin within a tier.",
    about_core_5: "<strong>Auto failover</strong>: retries with another key on rate limit / invalid / exhausted.",
    about_core_6: "<strong>Probing</strong>: scheduled/manual checks, optional auto-disable of dead keys.",
    about_core_7: "<strong>Request + schedule logs</strong>: full trace of every key pick and upstream result.",
    about_core_8: "<strong>Log auto-cleanup</strong>: configurable retention and interval to bound the database.",
    about_core_9: "<strong>Model discovery + mapping</strong>: pulls upstream /models; client models can be rewritten to upstream ids.",
    about_flow_title: "Suggested workflow",
    about_flow_1: "Confirm or add upstream base URLs under API Endpoints.",
    about_flow_2: "Paste keys in Import and pick endpoint + priority.",
    about_flow_3: "Probe to validate, enable auto-disable if needed.",
    about_flow_4: "Clients call <span class=\"code\">/v1</span> with an access key from Dashboard (not the upstream keys in Keys).",
    about_flow_5: "Check Logs when something breaks.",
    about_code_comment: "access key — see Dashboard",
    about_sched_title: "Scheduling rules",
    about_sched_1: "Only picks keys that are enabled, on enabled endpoints, not cooling, not invalid/exhausted.",
    about_sched_2: "Order: priority DESC → status health → success rate → round-robin.",
    about_sched_3: "Max key switches per request is controlled by <span class=\"code\">RETRY_MAX_KEY_SWITCHES</span> (default 5).",
    about_sched_4: "Once streaming headers are sent, keys are never switched mid-response.",
    about_sec_title: "Security notes",
    about_sec_1: "Keys live in local SQLite; restrict <span class=\"code\">data/</span> permissions.",
    about_sec_2: "Lists and logs only show key prefixes.",
    about_sec_3: "Change default tokens in production; prefer private networks or TLS.",
    about_sec_4: "Custom endpoints must be trusted OpenAI-compatible services.",
  },
};

function getLang() {
  const v = localStorage.getItem(LANG_KEY) || navigator.language || "zh";
  return String(v).toLowerCase().startsWith("en") ? "en" : "zh";
}

let lang = getLang();
let theme = document.documentElement.dataset.theme === "light" ? "light" : "dark";

function t(key, params) {
  const pack = I18N[lang] || I18N.zh;
  let s = pack[key] || I18N.zh[key] || key;
  if (params) {
    for (const [k, v] of Object.entries(params)) {
      s = s.split(`{${k}}`).join(String(v));
    }
  }
  return s;
}

function setLang(next) {
  lang = next === "en" ? "en" : "zh";
  localStorage.setItem(LANG_KEY, lang);
  document.documentElement.lang = lang === "en" ? "en" : "zh-CN";
}

function applyTheme(next, persist = true) {
  theme = next === "light" ? "light" : "dark";
  document.documentElement.dataset.theme = theme;
  document.documentElement.style.colorScheme = theme;
  if (persist) {
    try {
      localStorage.setItem(THEME_KEY, theme);
    } catch (_) {}
  }
  document.querySelectorAll("[data-theme-toggle]").forEach((btn) => {
    const label = t(theme === "dark" ? "theme_to_light" : "theme_to_dark");
    btn.innerHTML = icon(theme === "dark" ? "sun" : "moon");
    btn.title = label;
    btn.setAttribute("aria-label", label);
    btn.setAttribute("aria-pressed", String(theme === "light"));
  });
}

function themeToggleHTML(extraClass = "") {
  const label = t(theme === "dark" ? "theme_to_light" : "theme_to_dark");
  return `<button type="button" class="icon-btn theme-toggle ${extraClass}" data-theme-toggle title="${escapeAttr(label)}" aria-label="${escapeAttr(label)}" aria-pressed="${theme === "light"}">${icon(theme === "dark" ? "sun" : "moon")}</button>`;
}

function bindThemeToggles() {
  document.querySelectorAll("[data-theme-toggle]").forEach((btn) => {
    btn.addEventListener("click", () => applyTheme(theme === "dark" ? "light" : "dark"));
  });
}


const state = {
  token: localStorage.getItem(TOKEN_KEY) || "",
  page: "dashboard",
  stats: null,
  config: null,
  keys: [],
  total: 0,
  offset: 0,
  limit: 50,
  filter: { status: "all", enabled: "", q: "", endpoint_id: "" },
  selected: new Set(),
  settings: null,
  endpoints: [],
  reqLogs: [],
  reqTotal: 0,
  reqOffset: 0,
  schedLogs: [],
  schedTotal: 0,
  schedOffset: 0,
  logFilter: { request_id: "", success: "" },
  logTab: "request", // request | schedule
  discoveredModels: [],
  modelMaps: [],
  accessKeys: [],
  accessTotal: 0,
  usageSeries: [], // 30-day daily rollup for the dashboard trend chart

  modelsEndpointFilter: "",
  modelsQuery: "",
  backupImportResult: null, // last /admin/api/backup/import response (settings page summary)
  backupBusy: false, // guards the three backup buttons against double clicks
  lastCreatedAccessKey: null, // full secret after create
  revealedAccessKey: null, // { id, key } when admin reveals a key
  keysTab: "access", // access | admin
  revealedAdminToken: null, // full admin secret when revealed
  rotatedAdminToken: null, // banner after rotate
  // single-key interactive test dialog
  keyTest: null, // { keyId, keyPrefix, endpointId, endpointName, model, message, maxTokens, running, result }
  // admin chat page
  chat: {
    mode: localStorage.getItem("smak_chat_mode") || "gateway", // gateway | upstream
    accessKeyId: Number(localStorage.getItem("smak_chat_ak") || 0) || 0,
    upstreamKeyId: Number(localStorage.getItem("smak_chat_uk") || 0) || 0,
    model: localStorage.getItem("smak_chat_model") || "",
    temperature: Number(localStorage.getItem("smak_chat_temp") || 0.7),
    maxTokens: Number(localStorage.getItem("smak_chat_max") || 1024),
    stream: localStorage.getItem("smak_chat_stream") !== "0",
    system: localStorage.getItem("smak_chat_system") || "",
    input: "",
    messages: [], // { role, content, meta? }
    running: false,
    abort: null,
    lastMeta: null,
    error: "",
  },
};

const $ = (sel, el = document) => el.querySelector(sel);

function toast(msg, type = "ok") {
  const root = $("#toasts");
  const el = document.createElement("div");
  el.className = `toast ${type}`;
  el.textContent = msg;
  root.appendChild(el);
  setTimeout(() => {
    el.style.opacity = "0";
    el.style.transition = "opacity 200ms";
    setTimeout(() => el.remove(), 220);
  }, 3200);
}

async function api(path, opts = {}) {
  const headers = Object.assign(
    { "Content-Type": "application/json" },
    opts.headers || {}
  );
  if (state.token) {
    headers["Authorization"] = `Bearer ${state.token}`;
    headers["X-Admin-Token"] = state.token;
  }
  const res = await fetch(path, { ...opts, headers });
  const text = await res.text();
  let data = null;
  try {
    data = text ? JSON.parse(text) : null;
  } catch {
    data = { raw: text };
  }
  if (!res.ok) {
    const msg = (data && data.error) || res.statusText || "request failed";
    const err = new Error(typeof msg === "string" ? msg : JSON.stringify(msg));
    err.status = res.status;
    err.data = data;
    if (res.status === 401 && !opts.noAuthRedirect) {
      // Central session-expiry handling: drop the stale token and show login.
      // The login form itself calls api() with noAuthRedirect so bad tokens
      // surface as a message instead of re-rendering the login screen.
      state.token = "";
      localStorage.removeItem(TOKEN_KEY);
      err.message = t("login_expired");
      renderLogin();
    }
    throw err;
  }
  return data;
}

function fmtTime(iso) {
  if (!iso) return "—";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "—";
  const pad = (n) => String(n).padStart(2, "0");
  return `${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`;
}

function fmtNum(n) {
  if (n == null) return "0";
  return Number(n).toLocaleString("en-US");
}

function escapeHtml(s) {
  return String(s ?? "")
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;");
}
function escapeAttr(s) {
  return escapeHtml(s).replace(/'/g, "&#39;");
}

// Parse a Go-style duration plus day unit (e.g. 7d, 365d, 1d12h, 8760h) to milliseconds.
function durationToMs(s) {
  let ms = 0;
  const re = /(\d+(?:\.\d+)?)(d|h|m|s)/gi;
  let m;
  const str = String(s || "");
  while ((m = re.exec(str))) {
    const n = Number(m[1]);
    const u = m[2].toLowerCase();
    if (u === "d") ms += n * 86400000;
    else if (u === "h") ms += n * 3600000;
    else if (u === "m") ms += n * 60000;
    else if (u === "s") ms += n * 1000;
  }
  return ms;
}

function normalizeInterval(s) {
  if (!s) return "30m";
  const ms = durationToMs(s);
  if (ms <= 0) return "30m";
  const mins = Math.round(ms / 60000);
  if (mins % (60 * 24) === 0 && mins >= 60 * 24) return `${mins / (60 * 24)}d`;
  if (mins % 60 === 0 && mins >= 60) return `${mins / 60}h`;
  if (mins < 1) return "1m";
  return `${mins}m`;
}

function shortURL(u) {
  if (!u) return "—";
  try {
    const x = new URL(u);
    return x.host + x.pathname.replace(/\/$/, "");
  } catch {
    return u.length > 40 ? u.slice(0, 37) + "…" : u;
  }
}

const GITHUB_URL = "https://github.com/azoway/somanyapikeys";

function icon(name) {
  const paths = {
    gauge: `<path d="M12 15a3 3 0 1 0 0-6 3 3 0 0 0 0 6Z"/><path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 1 1-2.83 2.83l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 1 1-4 0v-.09a1.65 1.65 0 0 0-1-1.51 1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 1 1-2.83-2.83l.06-.06A1.65 1.65 0 0 0 4.6 15a1.65 1.65 0 0 0-1.51-1H3a2 2 0 1 1 0-4h.09A1.65 1.65 0 0 0 4.6 9a1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 1 1 2.83-2.83l.06.06A1.65 1.65 0 0 0 9 4.6a1.65 1.65 0 0 0 1-1.51V3a2 2 0 1 1 4 0v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 1 1 2.83 2.83l-.06.06A1.65 1.65 0 0 0 19.4 9c.36.54.96.9 1.51 1H21a2 2 0 1 1 0 4h-.09a1.65 1.65 0 0 0-1.51 1Z"/>`,
    key: `<path d="m21 2-2 2m-7.61 7.61a5.5 5.5 0 1 1-7.78 7.78 5.5 5.5 0 0 1 7.78-7.78Zm0 0L15.5 7.5m0 0 3 3L22 7l-3-3m-3.5 3.5L19 4"/>`,
    import: `<path d="M12 3v12m0 0 4-4m-4 4-4-4M4 17v2a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2v-2"/>`,
    settings: `<circle cx="12" cy="12" r="3"/><path d="M12 1v2m0 18v2M4.22 4.22l1.42 1.42m12.72 12.72 1.42 1.42M1 12h2m18 0h2M4.22 19.78l1.42-1.42M18.36 5.64l1.42-1.42"/>`,
    radar: `<path d="M12 12m-1 0a1 1 0 1 0 2 0a1 1 0 1 0-2 0"/><path d="M12 12a7 7 0 0 1 7 7"/><path d="M12 12a14 14 0 0 1 14 14"/><circle cx="12" cy="12" r="10"/>`,
    refresh: `<path d="M21 12a9 9 0 1 1-2.64-6.36M21 3v6h-6"/>`,
    sun: `<circle cx="12" cy="12" r="4"/><path d="M12 2v2m0 16v2M4.93 4.93l1.42 1.42m11.3 11.3 1.42 1.42M2 12h2m16 0h2M4.93 19.07l1.42-1.42m11.3-11.3 1.42-1.42"/>`,
    moon: `<path d="M21 12.79A9 9 0 1 1 11.21 3 7 7 0 0 0 21 12.79Z"/>`,
    trash: `<path d="M3 6h18M8 6V4a2 2 0 0 1 2-2h4a2 2 0 0 1 2 2v2m3 0v14a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2V6h14Z"/>`,
    download: `<path d="M12 3v12m0 0 4-4m-4 4-4-4M4 17v2a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2v-2"/>`,
    play: `<path d="M8 5v14l11-7L8 5Z"/>`,
    logout: `<path d="M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4m7 14 5-5-5-5m5 5H9"/>`,
    logo: `<path d="M4 12h4l2-6 4 12 2-6h4" fill="none"/>`,
    docs: `<path d="M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z"/><path d="M14 2v6h6M16 13H8m8 4H8m2-8H8"/>`,
    plug: `<path d="M12 22v-5M9 8V2m6 6V2M7 8h10v4a5 5 0 0 1-10 0V8Z"/>`,
    list: `<path d="M8 6h13M8 12h13M8 18h13M3 6h.01M3 12h.01M3 18h.01"/>`,
    layers: `<path d="m12 2 9 4.5-9 4.5L3 6.5 12 2Zm0 9 9 4.5-9 4.5-9-4.5L12 11Z"/>`,
    cpu: `<rect x="4" y="4" width="16" height="16" rx="2"/><rect x="9" y="9" width="6" height="6"/><path d="M9 1v3m6-3v3M9 20v3m6-3v3M1 9h3m-3 6h3M20 9h3m-3 6h3"/>`,
    chat: `<path d="M21 15a2 2 0 0 1-2 2H7l-4 4V5a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2z"/>`,
    // Octocat mark (filled)
    github: `<path fill="currentColor" stroke="none" d="M12 .3a12 12 0 0 0-3.8 23.4c.6.1.8-.3.8-.6v-2.2c-3.3.7-4-1.4-4-1.4-.5-1.4-1.3-1.8-1.3-1.8-1.1-.7.1-.7.1-.7 1.2.1 1.8 1.2 1.8 1.2 1.1 1.8 2.8 1.3 3.5 1 .1-.8.4-1.3.8-1.6-2.7-.3-5.5-1.3-5.5-6 0-1.3.5-2.4 1.2-3.2-.1-.3-.5-1.5.1-3.1 0 0 1-.3 3.3 1.2a11.5 11.5 0 0 1 6 0c2.3-1.5 3.3-1.2 3.3-1.2.6 1.6.2 2.8.1 3.1.8.8 1.2 1.9 1.2 3.2 0 4.6-2.8 5.6-5.5 5.9.4.4.8 1.1.8 2.2v3.3c0 .3.2.7.8.6A12 12 0 0 0 12 .3Z"/>`,
  };
  return `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round">${paths[name] || ""}</svg>`;
}

function githubLink(className = "", label = "") {
  const text = label ? `<span>${escapeHtml(label)}</span>` : "";
  return `<a class="${className}" href="${GITHUB_URL}" target="_blank" rel="noopener noreferrer" title="GitHub · azoway/somanyapikeys" aria-label="Open GitHub repository">${icon("github")}${text}</a>`;
}

function badge(status) {
  const s = String(status || "unknown");
  return `<span class="badge badge-${escapeAttr(s)}">${escapeHtml(s.replace("_", " "))}</span>`;
}

function actionBadge(action) {
  const map = {
    selected: "unknown",
    success: "valid",
    fail_switch: "rate_limited",
    fail_final: "invalid",
    skip_key_inflight: "rate_limited",
  };
  return `<span class="badge badge-${map[action] || "unknown"}">${escapeHtml(action || "—")}</span>`;
}

/* ── Login ── */

function renderLogin() {
  // Invalidate any in-flight render() so it can neither paint over the login
  // screen nor commit its (possibly stale-token) responses into state.
  renderSeq++;
  const app = $("#app");
  app.innerHTML = `
    <div class="login-screen">
      <div class="login-card">
        <div class="brand" style="padding:0 0 18px;gap:12px">
          <div class="brand-mark">${icon("logo")}</div>
          <div>
            <div class="brand-name">somanyapikeys</div>
            <div class="brand-sub">openai-compatible pool</div>
          </div>
        </div>
        <div class="toolbar" style="justify-content:flex-end;margin-bottom:8px">
          ${themeToggleHTML("login-theme-toggle")}
          <div class="seg" id="login-lang">
            <button type="button" data-lang="zh" class="${lang === "zh" ? "active" : ""}">中文</button>
            <button type="button" data-lang="en" class="${lang === "zh" ? "" : "active"}">EN</button>
          </div>
        </div>
        <h1>${t("login_title")}</h1>
        <p>${t("login_desc")}</p>
        <form id="login-form">
          <div class="field">
            <label for="token">Admin token</label>
            <input class="input" id="token" type="password" autocomplete="current-password" placeholder="ADMIN_TOKEN" required />
          </div>
          <button class="btn btn-primary" type="submit">${t("login_btn")}</button>
        </form>
        <div class="login-hint">
          ${t("login_hint")}<br/>
          base_url → http://host:port/v1
        </div>
        <div class="login-github">
          ${githubLink("github-link github-link-login", "GitHub")}
        </div>
      </div>
    </div>`;
  $("#login-form").addEventListener("submit", async (e) => {
    e.preventDefault();
    const token = $("#token").value.trim();
    if (!token) return;
    state.token = token;
    try {
      await api("/admin/api/health", { noAuthRedirect: true });
      localStorage.setItem(TOKEN_KEY, token);
      toast(t("login_ok"));
      bootApp();
    } catch (err) {
      state.token = "";
      toast(err.message || t("login_fail"), "err");
    }
  });
  $("#login-lang")?.querySelectorAll("button").forEach((btn) => {
    btn.addEventListener("click", () => {
      setLang(btn.dataset.lang);
      renderLogin();
    });
  });
  bindThemeToggles();
}

/* ── Shell ── */

function shell(title, bodyHTML) {
  const mainPages = [
    { id: "dashboard", label: t("nav_dashboard"), ic: "gauge" },
    { id: "endpoints", label: t("nav_endpoints"), ic: "plug" },
    { id: "keys", label: t("nav_keys"), ic: "key" },
    { id: "import", label: t("nav_import"), ic: "import" },
    { id: "models", label: t("nav_models"), ic: "cpu" },
    { id: "chat", label: t("nav_chat"), ic: "chat" },
    { id: "probe", label: t("nav_probe"), ic: "radar" },
    { id: "logs", label: t("nav_logs"), ic: "list" },
    { id: "settings", label: t("nav_settings"), ic: "settings" },
  ];
  const infoPages = [{ id: "about", label: t("nav_about_page"), ic: "docs" }];
  const navBlock = (pages) =>
    pages
      .map(
        (p) => `
            <button class="nav-item ${state.page === p.id ? "active" : ""}" data-page="${p.id}">
              ${icon(p.ic)}
              <span>${p.label}</span>
            </button>`
      )
      .join("");
  const intervalLabel = normalizeInterval(state.settings?.probe_interval || state.config?.probe_interval);
  return `
    <div class="app">
      <aside class="sidebar" id="sidebar">
        <div class="brand">
          <div class="brand-mark">${icon("logo")}</div>
          <div class="brand-text">
            <div class="brand-name">somanyapikeys</div>
            <div class="brand-sub">${t("brand_sub")}</div>
          </div>
        </div>
        <nav class="nav">
          <div class="nav-label">${t("nav_ops")}</div>
          ${navBlock(mainPages)}
          <div class="nav-label">${t("nav_about")}</div>
          ${navBlock(infoPages)}
        </nav>
        <div class="sidebar-foot">
          <div class="seg seg-lang" id="lang-seg" title="${t("lang")}">
            <button type="button" data-lang="zh" class="${lang === "zh" ? "active" : ""}">中</button>
            <button type="button" data-lang="en" class="${lang === "zh" ? "" : "active"}">EN</button>
          </div>
          <div class="pill-status">
            <span class="dot ${state.stats && state.stats.available > 0 ? "ok" : "warn"}"></span>
            <span>${state.stats ? fmtNum(state.stats.available) + " " + t("available") : "—"}</span>
          </div>
          <div class="pill-status">
            <span class="dot ${state.settings?.probe_enabled ? "ok" : ""}"></span>
            <span>${state.settings?.probe_enabled ? t("probe_on") + " · " + intervalLabel : t("probe_off")}</span>
          </div>
          ${githubLink("github-link github-link-side", t("source"))}
        </div>
      </aside>
      <div class="main">
        <header class="topbar">
          <div>
            <div class="topbar-title">${title}</div>
            <div class="topbar-meta">${t("topbar_meta", { n: state.endpoints?.length || 0 })}</div>
          </div>
          <div class="topbar-actions">
            ${githubLink("icon-btn github-link-top", "")}
            ${themeToggleHTML()}
            <button class="btn btn-ghost btn-sm" id="btn-refresh" title="${t("refresh")}">${icon("refresh")} ${t("refresh")}</button>
            <button class="btn btn-ghost btn-sm" id="btn-logout" title="${t("logout")}">${icon("logout")}</button>
          </div>
        </header>
        <div class="content" id="content">${bodyHTML}</div>
      </div>
    </div>`;
}

function abortChatIfLeaving(nextPage) {
  if (state.page === "chat" && nextPage !== "chat") {
    if (state.chat?.abort) {
      try {
        state.chat.abort.abort();
      } catch (_) {}
      state.chat.abort = null;
    }
    if (state.chat) {
      state.chat.running = false;
    }
  }
}

function bindShell() {
  bindThemeToggles();
  document.querySelectorAll(".nav-item").forEach((btn) => {
    btn.addEventListener("click", () => {
      const next = btn.dataset.page;
      abortChatIfLeaving(next);
      state.page = next;
      state.selected = new Set();
      render();
    });
  });
  $("#lang-seg")?.querySelectorAll("button").forEach((btn) => {
    btn.addEventListener("click", () => {
      setLang(btn.dataset.lang);
      render();
    });
  });
  $("#btn-refresh")?.addEventListener("click", () => refreshAll(true));
  $("#btn-logout")?.addEventListener("click", () => {
    localStorage.removeItem(TOKEN_KEY);
    state.token = "";
    renderLogin();
  });
}

/* ── Pages ── */

// Compact axis-tick numbers (1284 → 1.3K). Chart ticks only; tables keep fmtNum.
function fmtCompact(n) {
  n = Number(n) || 0;
  if (n >= 1e9) return (n / 1e9).toFixed(n >= 1e10 ? 0 : 1) + "B";
  if (n >= 1e6) return (n / 1e6).toFixed(n >= 1e7 ? 0 : 1) + "M";
  if (n >= 1e3) return (n / 1e3).toFixed(n >= 1e4 ? 0 : 1) + "K";
  return String(n);
}

// Round a max up to a clean tick value (1/2/5 × 10^k) so gridline labels stay round.
function niceCeil(v) {
  if (v <= 0) return 1;
  const pow = Math.pow(10, Math.floor(Math.log10(v)));
  for (const m of [1, 2, 5, 10]) {
    if (m * pow >= v) return m * pow;
  }
  return 10 * pow;
}

// One hand-drawn SVG mini chart for the 30-day trend. Requests and tokens live
// on different scales, so each measure gets its own chart (never a dual axis).
// mode "bars" = column chart, "line" = 2px line + 10% area wash + end dot.
function usageMiniChart(series, valueOf, color, mode) {
  const W = 600, H = 150;
  const padL = 44, padR = 10, padT = 10, padB = 22;
  const plotW = W - padL - padR;
  const plotH = H - padT - padB;
  const n = series.length;
  const slot = plotW / Math.max(n, 1);
  const maxRaw = Math.max(...series.map(valueOf), 0);
  const yMax = niceCeil(maxRaw);
  const y = (v) => padT + plotH - (v / yMax) * plotH;
  const xMid = (i) => padL + slot * i + slot / 2;

  // recessive grid: baseline + two hairlines with round tick labels
  const gridVals = [yMax / 2, yMax];
  let grid = `<line x1="${padL}" y1="${y(0)}" x2="${W - padR}" y2="${y(0)}" class="chart-axis"/>`;
  for (const gv of gridVals) {
    grid += `<line x1="${padL}" y1="${y(gv)}" x2="${W - padR}" y2="${y(gv)}" class="chart-grid"/>
      <text x="${padL - 6}" y="${y(gv) + 3.5}" class="chart-tick" text-anchor="end">${fmtCompact(gv)}</text>`;
  }

  // sparse x labels: 30 points would collide, so label every 7th day + the last
  let xLabels = "";
  for (let i = 0; i < n; i++) {
    if (i % 7 !== 0 && i !== n - 1) continue;
    if (i !== n - 1 && n - 1 - i < 4) continue; // avoid crowding the last label
    xLabels += `<text x="${xMid(i)}" y="${H - 6}" class="chart-tick" text-anchor="middle">${escapeHtml((series[i].day || "").slice(5))}</text>`;
  }

  let marks = "";
  if (mode === "bars") {
    const barW = Math.min(Math.max(slot - 2, 1), 24); // 2px surface gap, ≤24px thick
    for (let i = 0; i < n; i++) {
      const v = valueOf(series[i]);
      if (v <= 0) continue;
      const h = Math.max(y(0) - y(v), 1);
      const r = Math.min(2, barW / 2, h); // rounded data-end, square baseline
      const x0 = xMid(i) - barW / 2;
      const yTop = y(0) - h;
      marks += `<path d="M${x0} ${y(0)} V${yTop + r} Q${x0} ${yTop} ${x0 + r} ${yTop} H${x0 + barW - r} Q${x0 + barW} ${yTop} ${x0 + barW} ${yTop + r} V${y(0)} Z" style="fill:${color}"/>`;
    }
  } else {
    const pts = series.map((s, i) => `${xMid(i)},${y(valueOf(s))}`);
    marks = `<polygon points="${padL + slot / 2},${y(0)} ${pts.join(" ")} ${xMid(n - 1)},${y(0)}" style="fill:${color};opacity:.1"/>
      <polyline points="${pts.join(" ")}" style="stroke:${color}" class="chart-line"/>
      <circle cx="${xMid(n - 1)}" cy="${y(valueOf(series[n - 1]))}" r="4" style="fill:${color}" class="chart-dot"/>`;
  }

  // full-height hover targets: one per day, native tooltip carries the readout
  let hover = "";
  for (let i = 0; i < n; i++) {
    const s = series[i];
    const tip = t("dash_trend_tip", {
      day: s.day,
      reqs: fmtNum(s.requests),
      ok: fmtNum(s.successes),
      fail: fmtNum(s.failures),
      tokens: fmtNum(s.total_tokens),
    });
    hover += `<rect x="${padL + slot * i}" y="${padT}" width="${slot}" height="${plotH}" fill="transparent"><title>${escapeHtml(tip)}</title></rect>`;
  }

  return `<svg viewBox="0 0 ${W} ${H}" class="usage-chart" role="img">${grid}${marks}${xLabels}${hover}</svg>`;
}

function usageTrendPanel() {
  const series = state.usageSeries || [];
  const sumReq = series.reduce((a, s) => a + (s.requests || 0), 0);
  const sumTok = series.reduce((a, s) => a + (s.total_tokens || 0), 0);
  const body =
    !series.length || (sumReq === 0 && sumTok === 0)
      ? `<div class="empty" style="padding:28px 0"><div class="empty-title">${t("dash_trend_empty")}</div></div>`
      : `<div class="usage-trend">
          <div class="usage-trend-chart">
            <div class="usage-trend-label"><span class="usage-key" style="background:var(--info)"></span>${t("dash_trend_requests")}</div>
            ${usageMiniChart(series, (s) => s.requests || 0, "var(--info)", "bars")}
          </div>
          <div class="usage-trend-chart">
            <div class="usage-trend-label"><span class="usage-key" style="background:var(--accent)"></span>${t("dash_trend_tokens")}</div>
            ${usageMiniChart(series, (s) => s.total_tokens || 0, "var(--accent)", "line")}
          </div>
        </div>`;
  return `
      <section class="panel dash-panel">
        <div class="panel-head">
          <div>
            <div class="panel-title">${t("dash_trend_title")}</div>
            <div class="panel-sub">${t("dash_trend_sub", { reqs: fmtNum(sumReq), tokens: fmtNum(sumTok) })}</div>
          </div>
        </div>
        <div class="panel-body">${body}</div>
      </section>`;
}

function dashVersionLine() {
  const ver = (state.config && state.config.version) || "";
  if (!ver) return "";
  const commit = (state.config && state.config.commit) || "";
  const label = commit
    ? t("dash_version_commit", { version: ver, commit })
    : t("dash_version", { version: ver });
  const title = (state.config && state.config.build_date) || "";
  return `<div class="dash-section-sub mono" title="${escapeHtml(title)}">${escapeHtml(label)}</div>`;
}

function pageDashboard() {
  const s = state.stats || {};
  const cards = [
    { label: t("dash_pool_keys"), value: s.total, hint: t("dash_pool_keys_hint"), accent: "var(--info)" },
    { label: t("dash_available"), value: s.available, hint: t("dash_available_hint"), accent: "var(--accent)" },
    { label: t("dash_enabled"), value: s.enabled, hint: t("dash_disabled_hint", { n: fmtNum(s.disabled) }), accent: "var(--info)" },
    { label: t("dash_endpoints"), value: s.endpoints, hint: "OpenAI compatible", accent: "var(--purple)" },
    { label: t("dash_success"), value: s.success_total, hint: "success_count Σ", accent: "var(--accent)" },
    { label: t("dash_client_keys"), value: state.accessTotal ?? s.access_keys_count ?? 0, hint: "/v1 api_key", accent: "var(--purple)" },
  ];
  const tokenCards = [
    {
      label: t("dash_total"),
      value: s.total_tokens,
      hint: t("dash_total_hint"),
      accent: "var(--accent)",
    },
    {
      label: "24h",
      value: s.total_tokens_24h,
      hint: `P ${fmtNum(s.prompt_tokens_24h)} · C ${fmtNum(s.completion_tokens_24h)}`,
      accent: "var(--info)",
    },
    {
      label: "7d",
      value: s.total_tokens_7d,
      hint: `P ${fmtNum(s.prompt_tokens_7d)} · C ${fmtNum(s.completion_tokens_7d)}`,
      accent: "var(--purple)",
    },
    {
      label: "Prompt",
      value: s.prompt_tokens,
      hint: t("dash_input"),
      accent: "var(--info)",
    },
    {
      label: "Completion",
      value: s.completion_tokens,
      hint: t("dash_output"),
      accent: "var(--purple)",
    },
  ];
  const topModels = s.top_models || [];
  const topRows = topModels
    .map(
      (m) => `<tr>
      <td class="mono">${escapeHtml(m.model || "—")}</td>
      <td class="mono">${fmtNum(m.total_tokens)}</td>
      <td class="mono muted">${fmtNum(m.prompt_tokens)} / ${fmtNum(m.completion_tokens)}</td>
      <td class="mono muted">${fmtNum(m.requests)}</td>
    </tr>`
    )
    .join("");
  return `
    <div class="dash-layout">
      <section class="dash-section">
        <div class="dash-section-head">
          <div>
            <div class="dash-section-title">${t("dash_overview")}</div>
            <div class="dash-section-sub">${t("dash_overview_sub", {
              time: fmtTime(s.last_probe_at),
              auto: s.probe_auto_disable ? t("on_short") : t("off_short"),
            })}</div>
            ${dashVersionLine()}
          </div>
          <div class="toolbar">
            <button class="btn btn-secondary btn-sm" id="dash-probe">${icon("play")} ${t("dash_probe_all")}</button>
            <button class="btn btn-secondary btn-sm" id="dash-import-go">${icon("import")} ${t("dash_import_keys")}</button>
          </div>
        </div>
        <div class="stats-grid stats-grid-5">
          ${cards
            .map(
              (c) => `
            <div class="stat-card" style="--card-accent:${c.accent}">
              <div class="stat-label">${c.label}</div>
              <div class="stat-value">${fmtNum(c.value)}</div>
              <div class="stat-hint">${c.hint}</div>
            </div>`
            )
            .join("")}
        </div>
      </section>

      ${usageTrendPanel()}

      <div class="dash-split">
        <section class="panel dash-panel">
          <div class="panel-head">
            <div>
              <div class="panel-title">${t("dash_tokens_title")}</div>
              <div class="panel-sub">${t("dash_tokens_sub")}</div>
            </div>
          </div>
          <div class="panel-body">
            <div class="stats-grid" style="grid-template-columns:repeat(auto-fit,minmax(120px,1fr));margin:0 0 12px">
              ${tokenCards
                .map(
                  (c) => `
                <div class="stat-card" style="--card-accent:${c.accent}">
                  <div class="stat-label">${c.label}</div>
                  <div class="stat-value" style="font-size:20px">${fmtNum(c.value)}</div>
                  <div class="stat-hint">${c.hint}</div>
                </div>`
                )
                .join("")}
            </div>
            ${
              topModels.length
                ? `<div class="table-wrap" style="max-height:200px;min-height:0">
              <table class="keys">
                <thead><tr>
                  <th>Model</th><th>Tokens</th><th>P / C</th><th>${t("th_reqs")}</th>
                </tr></thead>
                <tbody>${topRows}</tbody>
              </table>
            </div>`
                : `<p class="muted" style="font-size:12px;margin:0">${t("dash_no_usage")}</p>`
            }
          </div>
        </section>

        ${keysPanel()}
      </div>
    </div>`;
}

function pageKeys() {
  const f = state.filter;
  const selCount = state.selected.size;
  const epOptions = [
    `<option value="">${t("all_endpoints")}</option>`,
    ...state.endpoints.map(
      (e) =>
        `<option value="${e.id}" ${String(f.endpoint_id) === String(e.id) ? "selected" : ""}>${escapeHtml(e.name)}</option>`
    ),
  ].join("");

  const rows = state.keys
    .map((k) => {
      const selected = state.selected.has(k.id);
      return `<tr class="${selected ? "selected" : ""}" data-id="${k.id}">
        <td><input type="checkbox" class="check row-check" data-id="${k.id}" ${selected ? "checked" : ""} /></td>
        <td class="mono muted">#${k.id}</td>
        <td><span class="key-prefix">${escapeHtml(k.key_prefix)}</span></td>
        <td class="mono" title="${escapeAttr(t("prio_title"))}"><strong>${k.priority ?? 100}</strong></td>
        <td class="mono" title="${escapeAttr(t("max_inflight_title"))}">${k.max_inflight > 0 ? k.max_inflight : `<span class="muted">${t("max_inflight_unlimited")}</span>`}</td>
        <td class="muted" title="${escapeAttr(k.endpoint_url || "")}">${escapeHtml(k.endpoint_name || shortURL(k.endpoint_url))}</td>
        <td class="muted">${escapeHtml(k.label || "—")}</td>
        <td>${badge(k.status)}</td>
        <td>
          <button class="toggle ${k.enabled ? "on" : ""}" data-toggle="${k.id}" title="${k.enabled ? t("disable") : t("enable")}" aria-label="toggle"></button>
        </td>
        <td class="mono">${fmtNum(k.success_count)}</td>
        <td class="mono">${fmtNum(k.fail_count)}</td>
        <td class="mono muted">${fmtTime(k.last_used_at)}</td>
        <td class="err-cell" title="${escapeAttr(k.last_error || "")}">${escapeHtml(k.last_error || "—")}</td>
        <td>
          <div class="row-actions">
            <button class="icon-btn" data-prio="${k.id}" title="${escapeAttr(t("set_priority"))}">P</button>
            <button class="icon-btn" data-max-inflight="${k.id}" title="${escapeAttr(t("set_max_inflight"))}">C</button>
            <button class="icon-btn" data-key-test="${k.id}" title="${escapeAttr(t("key_test_title"))}">${icon("radar")}</button>
            <button class="icon-btn danger" data-del="${k.id}" title="${escapeAttr(t("delete"))}">${icon("trash")}</button>
          </div>
        </td>
      </tr>`;
    })
    .join("");

  const from = state.total === 0 ? 0 : state.offset + 1;
  const to = Math.min(state.offset + state.limit, state.total);

  return `
    ${keyTestModalHTML()}
    <div class="panel">
      <div class="panel-head">
        <div>
          <div class="panel-title">${t("keys_title")}</div>
          <div class="panel-sub">${t("keys_sub", { total: fmtNum(state.total), limit: state.limit })}</div>
        </div>
        <div class="toolbar">
          <div class="seg" id="status-seg">
            ${["all", "valid", "unknown", "rate_limited", "exhausted", "invalid", "error"]
              .map(
                (s) =>
                  `<button data-status="${s}" class="${f.status === s ? "active" : ""}">${s === "all" ? t("all") : s.replace("_", " ")}</button>`
              )
              .join("")}
          </div>
          <select class="select input-sm" id="ep-filter" style="width:auto;max-width:180px">${epOptions}</select>
          <select class="select input-sm" id="enabled-filter" style="width:auto">
            <option value="" ${f.enabled === "" ? "selected" : ""}>${t("filter_enabled_any")}</option>
            <option value="true" ${f.enabled === "true" ? "selected" : ""}>${t("filter_enabled_only")}</option>
            <option value="false" ${f.enabled === "false" ? "selected" : ""}>${t("filter_disabled_only")}</option>
          </select>
          <input class="input input-sm grow" id="key-q" placeholder="${escapeAttr(t("keys_search_ph"))}" value="${escapeAttr(f.q)}" />
          <button class="btn btn-secondary btn-sm" id="btn-export">${icon("download")} ${t("export")}</button>
        </div>
      </div>
      <div class="selection-bar ${selCount ? "" : "hidden"}" id="sel-bar">
        ${t("selected")} <strong>${selCount}</strong>
        <button class="btn btn-secondary btn-sm" data-batch="enable">${t("enable")}</button>
        <button class="btn btn-secondary btn-sm" data-batch="disable">${t("disable")}</button>
        <button class="btn btn-secondary btn-sm" data-batch="probe">${t("probe")}</button>
        <button class="btn btn-danger btn-sm" data-batch="delete">${t("delete")}</button>
        <button class="btn btn-ghost btn-sm" id="sel-clear">${t("clear_selection")}</button>
      </div>
      <div class="table-wrap">
        ${
          state.keys.length === 0
            ? `<div class="empty"><div class="empty-title">${t("keys_empty")}</div>${t("keys_empty_hint")}</div>`
            : `<table class="keys">
          <thead>
            <tr>
              <th><input type="checkbox" class="check" id="check-all" /></th>
              <th>ID</th>
              <th>Key</th>
              <th>${t("th_priority")}</th>
              <th title="${escapeAttr(t("max_inflight_title"))}">${t("th_max_inflight")}</th>
              <th>${t("th_endpoint")}</th>
              <th>Label</th>
              <th>${t("th_status")}</th>
              <th>${t("th_enabled")}</th>
              <th>${t("th_success")}</th>
              <th>${t("th_fail")}</th>
              <th>${t("th_last_used")}</th>
              <th>${t("th_error")}</th>
              <th></th>
            </tr>
          </thead>
          <tbody>${rows}</tbody>
        </table>`
        }
      </div>
      <div class="pager">
        <span>${from}–${to} / ${fmtNum(state.total)}</span>
        <div class="pager-btns">
          <button class="btn btn-secondary btn-sm" id="page-prev" ${state.offset <= 0 ? "disabled" : ""}>${t("prev")}</button>
          <button class="btn btn-secondary btn-sm" id="page-next" ${state.offset + state.limit >= state.total ? "disabled" : ""}>${t("next")}</button>
        </div>
      </div>
    </div>`;
}

function defaultProbeModels() {
  const cfgModel = state.config?.probe_model || state.settings?.probe_model || "meta/llama-3.1-8b-instruct";
  const discovered = (state.discoveredModels || []).map((m) => m.model_id).filter(Boolean);
  const mapped = (state.modelMaps || [])
    .filter((m) => m.enabled)
    .flatMap((m) => [m.client_model, m.target_model])
    .filter(Boolean);
  const base = [
    cfgModel,
    "meta/llama-3.1-8b-instruct",
    "deepseek-ai/deepseek-v4-pro",
    "google/gemma-2-2b-it",
    "mistralai/mistral-7b-instruct-v0.3",
  ];
  return [...new Set([...base, ...mapped, ...discovered])].filter(Boolean);
}

function keyTestModalHTML() {
  const kt = state.keyTest;
  if (!kt) return "";
  const models = defaultProbeModels();
  // prefer models for this key's endpoint when discovered list is filtered
  const epModels = (state.discoveredModels || [])
    .filter((m) => !kt.endpointId || String(m.endpoint_id) === String(kt.endpointId))
    .map((m) => m.model_id);
  const options = [...new Set([...(epModels.length ? epModels : []), ...models, kt.model].filter(Boolean))];
  const modelOpts = options
    .map((id) => `<option value="${escapeAttr(id)}" ${id === kt.model ? "selected" : ""}>${escapeHtml(id)}</option>`)
    .join("");
  const res = kt.result;
  let resultHTML = "";
  if (kt.running) {
    resultHTML = `<div class="key-test-result running">${t("key_test_running")}</div>`;
  } else if (res) {
    const okCls = res.ok ? "ok" : "err";
    resultHTML = `
      <div class="key-test-result ${okCls}">
        <div class="key-test-meta">
          <span>${badge(res.status || (res.ok ? "valid" : "error"))}</span>
          <span class="mono">HTTP ${res.status_code ?? "—"}</span>
          <span class="mono">${fmtNum(res.latency_ms)}ms</span>
          ${res.response_model ? `<span class="mono muted">resp: ${escapeHtml(res.response_model)}</span>` : ""}
        </div>
        ${
          res.content
            ? `<div class="key-test-content"><div class="key-test-label">${t("key_test_reply")}</div><pre>${escapeHtml(res.content)}</pre></div>`
            : ""
        }
        ${
          res.error_message
            ? `<div class="key-test-content"><div class="key-test-label">${t("key_test_error_label")}</div><pre class="err-text">${escapeHtml(res.error_message)}</pre></div>`
            : ""
        }
        ${
          res.response_body
            ? `<details class="key-test-raw"><summary>${t("key_test_raw")}</summary><pre>${escapeHtml(res.response_body)}</pre></details>`
            : ""
        }
      </div>`;
  }
  return `
    <div class="modal-backdrop" id="key-test-backdrop">
      <div class="modal" role="dialog" aria-modal="true" aria-labelledby="key-test-title">
        <div class="modal-head">
          <div>
            <div class="modal-title" id="key-test-title">${t("key_test_title")}</div>
            <div class="modal-sub mono">#${kt.keyId} ${escapeHtml(kt.keyPrefix || "")} · ${escapeHtml(kt.endpointName || "—")}</div>
          </div>
          <button class="icon-btn" id="key-test-close" title="${escapeAttr(t("close"))}">✕</button>
        </div>
        <div class="modal-body">
          <div class="field" style="margin-bottom:12px">
            <label>${t("key_test_model")}</label>
            <select class="select mono" id="key-test-model">${modelOpts}</select>
            <input class="input mono input-sm" id="key-test-model-custom" style="margin-top:8px" placeholder="${escapeAttr(t("key_test_model_custom_ph"))}" value="" />
          </div>
          <div class="field" style="margin-bottom:12px">
            <label>${t("key_test_message_label")}</label>
            <textarea class="textarea" id="key-test-message" rows="3" placeholder="ping">${escapeHtml(kt.message || "ping")}</textarea>
          </div>
          <div class="field" style="margin-bottom:12px">
            <label>max_tokens</label>
            <input class="input input-sm" id="key-test-max-tokens" type="number" min="1" max="2048" value="${kt.maxTokens || 64}" style="width:120px" />
          </div>
          ${resultHTML}
        </div>
        <div class="modal-foot">
          <button class="btn btn-secondary" id="key-test-close-2">${t("close")}</button>
          <button class="btn btn-primary" id="key-test-run" ${kt.running ? "disabled" : ""}>
            ${icon("radar")} ${kt.running ? t("probing") : t("key_test_send")}
          </button>
        </div>
      </div>
    </div>`;
}

function openKeyTest(key) {
  const cfgModel = state.config?.probe_model || "meta/llama-3.1-8b-instruct";
  // prefer first mapped target or discovered model for this endpoint
  const epModels = (state.discoveredModels || [])
    .filter((m) => String(m.endpoint_id) === String(key.endpoint_id))
    .map((m) => m.model_id);
  const maps = (state.modelMaps || []).filter((m) => m.enabled);
  const prefer =
    maps.find((m) => m.endpoint_id === key.endpoint_id)?.target_model ||
    maps.find((m) => !m.endpoint_id)?.target_model ||
    epModels[0] ||
    cfgModel;
  state.keyTest = {
    keyId: key.id,
    keyPrefix: key.key_prefix,
    endpointId: key.endpoint_id,
    endpointName: key.endpoint_name || shortURL(key.endpoint_url),
    model: prefer,
    message: "ping",
    maxTokens: 64,
    running: false,
    result: null,
  };
  render();
}

function closeKeyTest() {
  state.keyTest = null;
  render();
}

function pageImport() {
  const defEp = state.endpoints.find((e) => e.is_system) || state.endpoints[0];
  const epOpts = state.endpoints
    .map(
      (e) =>
        `<option value="${e.id}" ${defEp && e.id === defEp.id ? "selected" : ""}>${escapeHtml(e.name)} — ${escapeHtml(e.base_url)}</option>`
    )
    .join("");
  return `
    <div class="import-layout">
      <div class="panel">
        <div class="panel-head">
          <div>
            <div class="panel-title">${t("import_title")}</div>
            <div class="panel-sub">${t("import_sub")}</div>
          </div>
        </div>
        <div class="panel-body">
          <div class="settings-grid" style="margin-bottom:12px">
            <div class="field">
              <label>${t("import_endpoint_label")}</label>
              <select class="select" id="import-endpoint">${epOpts || `<option value="">${t("import_no_endpoint")}</option>`}</select>
            </div>
            <div class="field">
              <label>${t("import_priority_label")}</label>
              <input class="input" id="import-priority" type="number" min="0" max="1000" value="100" />
            </div>
          </div>
          <div class="field" style="margin-bottom:12px">
            <label>${t("import_label_label")}</label>
            <input class="input" id="import-label" placeholder="${escapeAttr(t("import_label_ph"))}" />
          </div>
          <div class="field">
            <label>API Keys</label>
            <textarea class="textarea" id="import-keys" placeholder="nvapi-xxxxxxxx&#10;sk-xxxxxxxx&#10;..."></textarea>
          </div>
          <div class="toolbar" style="margin-top:14px">
            <button class="btn btn-primary" id="btn-import">${icon("import")} ${t("import_submit")}</button>
            <span class="muted" id="import-count" style="font-family:var(--font-mono);font-size:12px"></span>
          </div>
        </div>
      </div>
      <div class="panel">
        <div class="panel-head"><div class="panel-title">${t("help_title")}</div></div>
        <div class="panel-body">
          <ul class="help-list">
            <li>${t("import_help_1")}</li>
            <li>${t("import_help_2")}</li>
            <li>${t("import_help_3")}</li>
            <li>${t("import_help_4")}</li>
            <li>${t("import_help_5")}</li>
          </ul>
        </div>
      </div>
    </div>`;
}

function pageEndpoints() {
  const rows = state.endpoints
    .map(
      (e) => `<tr>
      <td class="mono muted">#${e.id}</td>
      <td>${escapeHtml(e.name)} ${e.is_system ? `<span class="badge badge-valid">system</span>` : ""}</td>
      <td class="mono" style="font-size:11.5px">${escapeHtml(e.base_url)}</td>
      <td><button class="toggle ${e.enabled ? "on" : ""}" data-ep-toggle="${e.id}" ${e.is_system ? "" : ""}></button></td>
      <td>
        <div class="row-actions">
          ${
            e.is_system
              ? `<span class="muted" style="font-size:11px">${t("ep_system")}</span>`
              : `<button class="icon-btn danger" data-ep-del="${e.id}" title="${escapeAttr(t("delete"))}">${icon("trash")}</button>`
          }
        </div>
      </td>
    </tr>`
    )
    .join("");
  return `
    <div class="settings-grid">
      <div class="panel">
        <div class="panel-head">
          <div>
            <div class="panel-title">${t("ep_list_title")}</div>
            <div class="panel-sub">${t("ep_list_sub")}</div>
          </div>
        </div>
        <div class="table-wrap" style="max-height:none;min-height:0">
          <table class="keys">
            <thead>
              <tr><th>ID</th><th>${t("th_name")}</th><th>Base URL</th><th>${t("th_enabled")}</th><th></th></tr>
            </thead>
            <tbody>${rows || `<tr><td colspan="5" class="empty">${t("ep_empty")}</td></tr>`}</tbody>
          </table>
        </div>
      </div>
      <div class="panel">
        <div class="panel-head">
          <div class="panel-title">${t("ep_add_title")}</div>
        </div>
        <div class="panel-body">
          <div class="field" style="margin-bottom:12px">
            <label>${t("th_name")}</label>
            <input class="input" id="ep-name" placeholder="${escapeAttr(t("ep_name_ph"))}" />
          </div>
          <div class="field" style="margin-bottom:12px">
            <label>${t("ep_url_label")}</label>
            <input class="input mono" id="ep-url" placeholder="https://api.openai.com/v1" />
          </div>
          <button class="btn btn-primary" id="btn-ep-add">${t("ep_add_btn")}</button>
          <p class="muted" style="margin-top:14px;font-size:12px;line-height:1.5">
            ${t("ep_add_note")}
          </p>
        </div>
      </div>
    </div>`;
}

function pageModels() {
  const epOpts = [
    `<option value="">${t("all_endpoints")}</option>`,
    ...state.endpoints.map(
      (e) =>
        `<option value="${e.id}" ${String(state.modelsEndpointFilter) === String(e.id) ? "selected" : ""}>${escapeHtml(e.name)}</option>`
    ),
  ].join("");
  const q = (state.modelsQuery || "").toLowerCase();
  const models = (state.discoveredModels || []).filter((m) => {
    if (state.modelsEndpointFilter && String(m.endpoint_id) !== String(state.modelsEndpointFilter)) return false;
    if (q && !String(m.model_id || "").toLowerCase().includes(q) && !String(m.owned_by || "").toLowerCase().includes(q)) return false;
    return true;
  });
  const modelRows = models
    .map(
      (m) => `<tr>
      <td class="mono">${escapeHtml(m.model_id)}</td>
      <td class="muted">${escapeHtml(m.owned_by || "—")}</td>
      <td class="muted" title="${escapeAttr(m.endpoint_url || "")}">${escapeHtml(m.endpoint_name || "—")}</td>
      <td class="mono muted">${fmtTime(m.discovered_at)}</td>
      <td><button class="btn btn-ghost btn-sm" data-map-from="${escapeAttr(m.model_id)}" title="${escapeAttr(t("map_btn_title"))}">${t("map_btn")}</button></td>
    </tr>`
    )
    .join("");
  const mapRows = (state.modelMaps || [])
    .map(
      (m) => `<tr>
      <td class="mono">${escapeHtml(m.client_model)}</td>
      <td class="mono">${escapeHtml(m.target_model)}</td>
      <td class="muted">${m.endpoint_id ? escapeHtml(m.endpoint_name || "#" + m.endpoint_id) : t("map_global")}</td>
      <td><button class="toggle ${m.enabled ? "on" : ""}" data-map-toggle="${m.id}" title="${m.enabled ? t("disable") : t("enable")}"></button></td>
      <td class="muted">${escapeHtml(m.note || "—")}</td>
      <td><button class="icon-btn danger" data-map-del="${m.id}" title="${escapeAttr(t("delete"))}">${icon("trash")}</button></td>
    </tr>`
    )
    .join("");
  const epMapOpts = [
    `<option value="0">${t("map_global_all")}</option>`,
    ...state.endpoints.map((e) => `<option value="${e.id}">${escapeHtml(e.name)}</option>`),
  ].join("");
  const discoveredTargets = [...new Set((state.discoveredModels || []).map((m) => m.model_id).filter(Boolean))].sort();
  const targetDatalist = discoveredTargets.map((id) => `<option value="${escapeAttr(id)}"></option>`).join("");
  return `
    <div class="settings-grid">
      <div class="panel" style="grid-column:1/-1">
        <div class="panel-head">
          <div>
            <div class="panel-title">${t("models_title")}</div>
            <div class="panel-sub">${t("models_sub", { n: fmtNum(models.length) })}</div>
          </div>
          <div class="toolbar">
            <select class="select input-sm" id="models-ep-filter" style="width:auto">${epOpts}</select>
            <input class="input input-sm" id="models-q" placeholder="${escapeAttr(t("models_filter_ph"))}" value="${escapeAttr(state.modelsQuery)}" style="width:140px" />
            <button class="btn btn-secondary btn-sm" id="btn-models-refresh">${t("models_refresh")}</button>
            <button class="btn btn-primary btn-sm" id="btn-models-discover">${icon("radar")} ${t("models_discover")}</button>
          </div>
        </div>
        <div class="table-wrap">
          ${
            !models.length
              ? `<div class="empty"><div class="empty-title">${t("models_empty")}</div><div class="empty-desc">${t("models_empty_desc")}</div></div>`
              : `<table class="keys">
            <thead><tr><th>Model ID</th><th>Owned By</th><th>${t("th_endpoint")}</th><th>${t("th_discovered")}</th><th></th></tr></thead>
            <tbody>${modelRows}</tbody>
          </table>`
          }
        </div>
      </div>
      <div class="panel" style="grid-column:1/-1">
        <div class="panel-head">
          <div>
            <div class="panel-title">${t("maps_title")}</div>
            <div class="panel-sub">${t("maps_sub")}</div>
          </div>
        </div>
        <div class="panel-body">
          <div class="settings-grid" style="margin-bottom:14px">
            <div class="field">
              <label>${t("map_client_label")}</label>
              <input class="input mono" id="map-client" placeholder="${escapeAttr(t("map_client_ph"))}" />
            </div>
            <div class="field">
              <label>${t("map_target_label")}</label>
              <input class="input mono" id="map-target" list="map-target-list" placeholder="${escapeAttr(t("map_target_ph"))}" />
              <datalist id="map-target-list">${targetDatalist}</datalist>
            </div>
            <div class="field">
              <label>${t("map_scope_label")}</label>
              <select class="select" id="map-endpoint">${epMapOpts}</select>
            </div>
            <div class="field">
              <label>${t("map_note_label")}</label>
              <input class="input" id="map-note" placeholder="${escapeAttr(t("map_note_ph"))}" />
            </div>
          </div>
          <button class="btn btn-primary" id="btn-map-add">${t("map_add_btn")}</button>
          <details style="margin-top:14px">
            <summary class="muted" style="cursor:pointer;font-size:13px">${t("map_import_summary")}</summary>
            <div class="field" style="margin-top:10px">
              <label>${t("map_import_label")}</label>
              <textarea class="input mono" id="map-import-text" rows="4" placeholder="gpt-4o,meta/llama-3.1-8b-instruct,0,global alias&#10;*,meta/llama-3.1-8b-instruct,0,default fallback"></textarea>
            </div>
            <button class="btn btn-secondary btn-sm" id="btn-map-import" style="margin-top:8px">${t("map_import_btn")}</button>
          </details>
          <p class="muted" style="margin-top:10px;font-size:12px;line-height:1.5">
            ${t("map_note_html")}
          </p>
        </div>
        <div class="table-wrap" style="max-height:none">
          ${
            !state.modelMaps?.length
              ? `<div class="empty"><div class="empty-title">${t("maps_empty")}</div></div>`
              : `<table class="keys">
            <thead><tr><th>${t("th_client")}</th><th>${t("th_target")}</th><th>${t("th_scope")}</th><th>${t("th_enabled")}</th><th>${t("th_note")}</th><th></th></tr></thead>
            <tbody>${mapRows}</tbody>
          </table>`
          }
        </div>
      </div>
    </div>`;
}

function chatPersistPrefs() {
  const c = state.chat;
  localStorage.setItem("smak_chat_mode", c.mode || "gateway");
  localStorage.setItem("smak_chat_ak", String(c.accessKeyId || 0));
  localStorage.setItem("smak_chat_uk", String(c.upstreamKeyId || 0));
  localStorage.setItem("smak_chat_model", c.model || "");
  localStorage.setItem("smak_chat_temp", String(c.temperature ?? 0.7));
  localStorage.setItem("smak_chat_max", String(c.maxTokens || 1024));
  localStorage.setItem("smak_chat_stream", c.stream ? "1" : "0");
  localStorage.setItem("smak_chat_system", c.system || "");
}

function chatModelOptions() {
  const ids = new Set();
  (state.modelMaps || []).forEach((m) => {
    if (m.client_model) ids.add(m.client_model);
    if (m.target_model) ids.add(m.target_model);
  });
  (state.discoveredModels || []).forEach((m) => {
    if (m.model_id) ids.add(m.model_id);
  });
  if (state.chat.model) ids.add(state.chat.model);
  if (state.config?.probe_model) ids.add(state.config.probe_model);
  // common defaults when discovery empty
  ["deepseek-ai/deepseek-v4-flash", "meta/llama-3.1-8b-instruct"].forEach((m) => ids.add(m));
  return [...ids].filter(Boolean).sort((a, b) => a.localeCompare(b));
}

function pageChat() {
  const c = state.chat;
  const isGateway = c.mode !== "upstream";
  const akOpts = (state.accessKeys || [])
    .filter((k) => k.enabled !== false)
    .map((k) => {
      const label = k.label ? `${k.label} · ${k.key_prefix}` : k.key_prefix;
      return `<option value="${k.id}" ${Number(c.accessKeyId) === Number(k.id) ? "selected" : ""}>${escapeHtml(label)}</option>`;
    })
    .join("");
  const ukOpts = (state.keys || [])
    .filter((k) => k.enabled !== false)
    .map((k) => {
      const ep = k.endpoint_name || k.endpoint_url || "";
      const label = `${k.key_prefix || "#" + k.id} · p${k.priority ?? 0}${ep ? " · " + ep : ""}`;
      return `<option value="${k.id}" ${Number(c.upstreamKeyId) === Number(k.id) ? "selected" : ""}>${escapeHtml(label)}</option>`;
    })
    .join("");
  const models = chatModelOptions();
  const modelOpts = models
    .map((m) => `<option value="${escapeAttr(m)}" ${c.model === m ? "selected" : ""}>${escapeHtml(m)}</option>`)
    .join("");
  const msgHTML =
    !c.messages.length && !c.running
      ? `<div class="chat-empty">
          <div class="chat-empty-title">${t("chat_empty_title")}</div>
          <div class="chat-empty-sub">${t("chat_empty_sub")}</div>
        </div>`
      : c.messages
          .map((m, i) => {
            const role = m.role || "user";
            const meta = m.meta
              ? `<div class="chat-meta">${escapeHtml(
                  [
                    m.meta.status != null ? `HTTP ${m.meta.status}` : "",
                    m.meta.latency_ms != null ? `${m.meta.latency_ms}ms` : "",
                    m.meta.key_prefix ? `key ${m.meta.key_prefix}` : m.meta.key_id ? `key#${m.meta.key_id}` : "",
                    m.meta.attempts != null ? `attempts ${m.meta.attempts}` : "",
                    m.meta.mapped_model ? `map→ ${m.meta.mapped_model}` : "",
                    m.meta.capacity ? "capacity" : "",
                    m.meta.request_id ? `rid ${m.meta.request_id}` : "",
                  ]
                    .filter(Boolean)
                    .join(" · ")
                )}</div>`
              : "";
            return `<div class="chat-bubble chat-${role}" data-idx="${i}">
              <div class="chat-role">${role === "assistant" ? t("chat_role_assistant") : role === "system" ? "System" : t("chat_role_you")}</div>
              <div class="chat-text">${escapeHtml(m.content || "")}</div>
              ${meta}
            </div>`;
          })
          .join("");

  return `
    <div class="chat-layout">
      <aside class="chat-config panel">
        <div class="panel-head">
          <div>
            <div class="panel-title">${t("chat_session")}</div>
            <div class="panel-sub">${t("chat_session_sub")}</div>
          </div>
        </div>
        <div class="panel-body chat-config-body">
          <label class="field">
            <span>${t("chat_mode")}</span>
            <select class="select" id="chat-mode">
              <option value="gateway" ${isGateway ? "selected" : ""}>${t("chat_mode_gateway")}</option>
              <option value="upstream" ${!isGateway ? "selected" : ""}>${t("chat_mode_upstream")}</option>
            </select>
          </label>
          <label class="field" id="chat-ak-field" style="${isGateway ? "" : "display:none"}">
            <span>${t("chat_access_key")}</span>
            <select class="select" id="chat-access-key">
              <option value="0">${t("chat_select")}</option>
              ${akOpts || `<option value="0" disabled>${t("chat_no_access_keys")}</option>`}
            </select>
          </label>
          <label class="field" id="chat-uk-field" style="${isGateway ? "display:none" : ""}">
            <span>${t("chat_upstream_key")}</span>
            <select class="select" id="chat-upstream-key">
              <option value="0">${t("chat_select")}</option>
              ${ukOpts || `<option value="0" disabled>${t("chat_no_upstream_keys")}</option>`}
            </select>
          </label>
          <label class="field">
            <span>${t("chat_model")}</span>
            <input class="input" id="chat-model" list="chat-model-list" placeholder="model id" value="${escapeAttr(c.model || "")}" />
            <datalist id="chat-model-list">${modelOpts}</datalist>
          </label>
          <div class="chat-config-row">
            <label class="field">
              <span>temperature</span>
              <input class="input" id="chat-temp" type="number" min="0" max="2" step="0.1" value="${escapeAttr(String(c.temperature ?? 0.7))}" />
            </label>
            <label class="field">
              <span>max_tokens</span>
              <input class="input" id="chat-max" type="number" min="1" max="8192" step="1" value="${escapeAttr(String(c.maxTokens || 1024))}" />
            </label>
          </div>
          <label class="field chat-check" style="${isGateway ? "" : "opacity:0.45"}">
            <input type="checkbox" id="chat-stream" ${c.stream && isGateway ? "checked" : ""} ${isGateway ? "" : "disabled"} />
            <span>${t("chat_stream")} ${isGateway ? "" : t("chat_stream_gateway_only")}</span>
          </label>
          <label class="field">
            <span>${t("chat_system_label")}</span>
            <textarea class="textarea" id="chat-system" rows="3" placeholder="You are a helpful assistant.">${escapeHtml(c.system || "")}</textarea>
          </label>
          <div class="chat-config-actions">
            <button class="btn btn-secondary btn-sm" id="chat-clear" ${c.running ? "disabled" : ""}>${t("chat_clear")}</button>
          </div>
          ${
            c.lastMeta
              ? `<div class="chat-last-meta mono">${escapeHtml(
                  [
                    c.lastMeta.status != null ? `last HTTP ${c.lastMeta.status}` : "",
                    c.lastMeta.latency_ms != null ? `${c.lastMeta.latency_ms}ms` : "",
                    c.lastMeta.key_prefix || "",
                    c.lastMeta.request_id || "",
                  ]
                    .filter(Boolean)
                    .join(" · ")
                )}</div>`
              : ""
          }
          ${c.error ? `<div class="chat-error">${escapeHtml(c.error)}</div>` : ""}
        </div>
      </aside>
      <section class="chat-main panel">
        <div class="panel-head">
          <div>
            <div class="panel-title">${t("chat_conversation")}</div>
            <div class="panel-sub">${c.messages.filter((m) => m.role !== "system").length} ${t("chat_messages")}${c.running ? t("chat_generating") : ""}</div>
          </div>
        </div>
        <div class="chat-messages" id="chat-messages">${msgHTML}</div>
        <div class="chat-composer">
          <textarea class="textarea" id="chat-input" rows="3" placeholder="${escapeAttr(t("chat_input_ph"))}" ${c.running ? "disabled" : ""}>${escapeHtml(c.input || "")}</textarea>
          <div class="chat-composer-actions">
            ${
              c.running
                ? `<button class="btn btn-danger btn-sm" id="chat-stop">${t("chat_stop")}</button>`
                : `<button class="btn btn-primary" id="chat-send">${icon("play")} ${t("chat_send")}</button>`
            }
          </div>
        </div>
      </section>
    </div>`;
}

function pageProbe() {
  const s = state.settings || {};
  const current = normalizeInterval(s.probe_interval || state.config?.probe_interval || "30m");
  const presets = [
    { v: "5m", label: t("n_minutes", { n: 5 }) },
    { v: "10m", label: t("n_minutes", { n: 10 }) },
    { v: "15m", label: t("n_minutes", { n: 15 }) },
    { v: "30m", label: t("n_minutes", { n: 30 }) },
    { v: "1h", label: t("n_hours", { n: 1 }) },
    { v: "2h", label: t("n_hours", { n: 2 }) },
    { v: "6h", label: t("n_hours", { n: 6 }) },
    { v: "12h", label: t("n_hours", { n: 12 }) },
    { v: "24h", label: t("n_hours", { n: 24 }) },
    { v: "7d", label: t("n_days", { n: 7 }) },
    { v: "30d", label: t("n_days", { n: 30 }) },
    { v: "365d", label: t("n_days", { n: 365 }) },
  ];
  const known = presets.some((p) => p.v === current);
  const longHint = durationToMs(current) >= 7 * 86400000;
  const smartOn = s.probe_smart !== false && s.probe_smart !== 0;
  return `
    <div class="panel">
      <div class="panel-head">
        <div>
          <div class="panel-title">${t("probe_title")}</div>
          <div class="panel-sub">${t("probe_sub")}</div>
        </div>
      </div>
      <div class="panel-body">
        <div class="setting-row">
          <div>
            <div class="setting-title">${t("probe_scheduled")}</div>
            <div class="setting-desc">${t("probe_scheduled_desc")}</div>
          </div>
          <button class="toggle ${s.probe_enabled ? "on" : ""}" id="tog-probe"></button>
        </div>
        <div class="setting-row">
          <div>
            <div class="setting-title">${t("probe_smart")}</div>
            <div class="setting-desc">${t("probe_smart_desc")}</div>
          </div>
          <button class="toggle ${smartOn ? "on" : ""}" id="tog-probe-smart"></button>
        </div>
        <div class="setting-row setting-row-stack">
          <div>
            <div class="setting-title">${t("probe_interval")}</div>
            <div class="setting-desc">${t("probe_interval_desc", { current: escapeHtml(current) })}${
              longHint
                ? ` · <span style="color:var(--warn,#e6a23c)">${t("probe_interval_warn")}</span>`
                : ""
            }</div>
          </div>
          <div class="interval-controls">
            <div class="seg" id="interval-seg">
              ${presets
                .map(
                  (p) =>
                    `<button type="button" data-interval="${p.v}" class="${p.v === current ? "active" : ""}">${p.label}</button>`
                )
                .join("")}
            </div>
            <div class="toolbar" style="margin-top:10px">
              <input class="input input-sm" id="interval-custom" style="width:120px" placeholder="${escapeAttr(t("probe_custom_ph"))}" value="${known ? "" : escapeAttr(current)}" />
              <button class="btn btn-secondary btn-sm" id="btn-interval-custom">${t("probe_apply_custom")}</button>
            </div>
          </div>
        </div>
        <div class="setting-row">
          <div>
            <div class="setting-title">${t("probe_auto_disable")}</div>
            <div class="setting-desc">${t("probe_auto_disable_desc")}</div>
          </div>
          <button class="toggle ${s.probe_auto_disable ? "on" : ""}" id="tog-auto-disable"></button>
        </div>
        <div class="setting-row">
          <div>
            <div class="setting-title">${t("probe_all_now")}</div>
            <div class="setting-desc">${t("probe_all_now_desc")}</div>
          </div>
          <button class="btn btn-primary" id="btn-probe-all" ${s.probe_running ? "disabled" : ""}>
            ${icon("radar")} ${s.probe_running ? t("probing") : t("probe_start")}
          </button>
        </div>
      </div>
    </div>`;
}

function pageReqLogsBody() {
  const rows = state.reqLogs
    .map((l) => {
      const tok =
        l.total_tokens || l.prompt_tokens || l.completion_tokens
          ? `${fmtNum(l.total_tokens || (l.prompt_tokens || 0) + (l.completion_tokens || 0))}`
          : "—";
      const tokTitle =
        l.total_tokens || l.prompt_tokens || l.completion_tokens
          ? `P ${l.prompt_tokens || 0} · C ${l.completion_tokens || 0} · T ${l.total_tokens || 0}`
          : "";
      return `<tr>
      <td class="mono" style="font-size:11px">${escapeHtml(l.request_id)}</td>
      <td class="mono muted">${fmtTime(l.created_at)}</td>
      <td class="mono">${escapeHtml(l.method)} ${escapeHtml(l.path)}</td>
      <td class="muted" title="${escapeAttr((l.mapped_model && l.mapped_model !== l.model) ? (l.model + " → " + l.mapped_model) : (l.model || ""))}">${escapeHtml(l.model || "—")}${l.mapped_model && l.mapped_model !== l.model ? ` <span class="muted">→ ${escapeHtml(l.mapped_model)}</span>` : ""}</td>
      <td class="mono">${l.status_code}</td>
      <td>${l.success ? badge("valid") : badge("invalid")}</td>
      <td class="mono" title="${escapeAttr(tokTitle)}">${tok}</td>
      <td class="mono">${fmtNum(l.latency_ms)}ms</td>
      <td class="mono">×${l.attempts}</td>
      <td class="mono muted">#${l.key_id ?? "—"} ${escapeHtml(l.key_prefix || "")}</td>
      <td class="muted" title="${escapeAttr(l.endpoint_url || "")}">${escapeHtml(shortURL(l.endpoint_url))}</td>
      <td class="err-cell" title="${escapeAttr(l.error_message || "")}">${escapeHtml(l.error_message || "—")}</td>
      <td><button class="btn btn-ghost btn-sm" data-rid="${escapeAttr(l.request_id)}">${t("view_sched")}</button></td>
    </tr>`;
    })
    .join("");
  const from = state.reqTotal === 0 ? 0 : state.reqOffset + 1;
  const to = Math.min(state.reqOffset + 50, state.reqTotal);
  return `
    <div class="panel">
      <div class="panel-head">
        <div>
          <div class="panel-title">${t("req_logs_title")}</div>
          <div class="panel-sub">${t("req_logs_sub")} · ${fmtNum(state.reqTotal)}</div>
        </div>
        <div class="toolbar">
          <input class="input input-sm" id="log-rid" placeholder="request_id" value="${escapeAttr(state.logFilter.request_id)}" style="width:140px" />
          <select class="select input-sm" id="log-success" style="width:auto">
            <option value="" ${state.logFilter.success === "" ? "selected" : ""}>${t("all_results")}</option>
            <option value="true" ${state.logFilter.success === "true" ? "selected" : ""}>${t("success")}</option>
            <option value="false" ${state.logFilter.success === "false" ? "selected" : ""}>${t("fail")}</option>
          </select>
          <button class="btn btn-secondary btn-sm" id="btn-log-filter">${t("filter")}</button>
        </div>
      </div>
      <div class="table-wrap">
        ${
          !state.reqLogs.length
            ? `<div class="empty"><div class="empty-title">${t("no_req_logs")}</div></div>`
            : `<table class="keys">
          <thead>
            <tr>
              <th>Request ID</th><th>Time</th><th>Path</th><th>Model</th><th>HTTP</th>
              <th>OK</th><th>Tokens</th><th>Latency</th><th>Attempts</th><th>Key</th><th>Endpoint</th><th>Error</th><th></th>
            </tr>
          </thead>
          <tbody>${rows}</tbody>
        </table>`
        }
      </div>
      <div class="pager">
        <span>${from}–${to} / ${fmtNum(state.reqTotal)}</span>
        <div class="pager-btns">
          <button class="btn btn-secondary btn-sm" id="req-prev" ${state.reqOffset <= 0 ? "disabled" : ""}>${t("prev")}</button>
          <button class="btn btn-secondary btn-sm" id="req-next" ${state.reqOffset + 50 >= state.reqTotal ? "disabled" : ""}>${t("next")}</button>
        </div>
      </div>
    </div>`;
}

function pageSchedLogsBody() {
  const rows = state.schedLogs
    .map(
      (l) => `<tr>
      <td class="mono" style="font-size:11px">${escapeHtml(l.request_id)}</td>
      <td class="mono muted">${fmtTime(l.created_at)}</td>
      <td class="mono">#${l.attempt}</td>
      <td>${actionBadge(l.action)}</td>
      <td class="mono">P${l.priority}</td>
      <td class="mono muted">#${l.key_id} ${escapeHtml(l.key_prefix)}</td>
      <td class="muted" title="${escapeAttr(l.endpoint_url || "")}">${escapeHtml(shortURL(l.endpoint_url))}</td>
      <td class="mono">${l.status_code || "—"}</td>
      <td>${l.classify ? badge(l.classify) : "—"}</td>
      <td class="mono">${l.latency_ms ? fmtNum(l.latency_ms) + "ms" : "—"}</td>
      <td class="err-cell" title="${escapeAttr(l.message || "")}">${escapeHtml(l.message || "—")}</td>
    </tr>`
    )
    .join("");
  const from = state.schedTotal === 0 ? 0 : state.schedOffset + 1;
  const to = Math.min(state.schedOffset + 50, state.schedTotal);
  return `
    <div class="panel">
      <div class="panel-head">
        <div>
          <div class="panel-title">${t("sched_logs_title")}</div>
          <div class="panel-sub">${t("sched_logs_sub")} · ${fmtNum(state.schedTotal)}</div>
        </div>
        <div class="toolbar">
          <input class="input input-sm" id="sched-rid" placeholder="request_id" value="${escapeAttr(state.logFilter.request_id)}" style="width:140px" />
          <button class="btn btn-secondary btn-sm" id="btn-sched-filter">${t("filter")}</button>
        </div>
      </div>
      <div class="table-wrap">
        ${
          !state.schedLogs.length
            ? `<div class="empty"><div class="empty-title">${t("no_sched_logs")}</div></div>`
            : `<table class="keys">
          <thead>
            <tr>
              <th>Request ID</th><th>Time</th><th>#</th><th>Action</th><th>Prio</th>
              <th>Key</th><th>Endpoint</th><th>HTTP</th><th>Class</th><th>Latency</th><th>Message</th>
            </tr>
          </thead>
          <tbody>${rows}</tbody>
        </table>`
        }
      </div>
      <div class="pager">
        <span>${from}–${to} / ${fmtNum(state.schedTotal)}</span>
        <div class="pager-btns">
          <button class="btn btn-secondary btn-sm" id="sched-prev" ${state.schedOffset <= 0 ? "disabled" : ""}>${t("prev")}</button>
          <button class="btn btn-secondary btn-sm" id="sched-next" ${state.schedOffset + 50 >= state.schedTotal ? "disabled" : ""}>${t("next")}</button>
        </div>
      </div>
    </div>`;
}

function pageLogs() {
  const tab = state.logTab === "schedule" ? "schedule" : "request";
  return `
    <div class="panel" style="margin-bottom:12px">
      <div class="panel-body" style="padding:12px 16px">
        <div class="seg" id="logs-tab">
          <button type="button" data-log-tab="request" class="${tab === "request" ? "active" : ""}">${t("tab_request")}</button>
          <button type="button" data-log-tab="schedule" class="${tab === "schedule" ? "active" : ""}">${t("tab_schedule")}</button>
        </div>
      </div>
    </div>
    ${tab === "schedule" ? pageSchedLogsBody() : pageReqLogsBody()}`;
}

function keysPanel() {
  const tab = state.keysTab === "admin" ? "admin" : "access";
  return `
    <section class="panel dash-panel dash-keys">
      <div class="panel-head">
        <div>
          <div class="panel-title">${t("keys_panel_title")}</div>
          <div class="panel-sub">${t("keys_panel_sub")}</div>
        </div>
      </div>
      <div class="panel-body" style="padding-bottom:8px">
        <div class="seg" id="keys-tab">
          <button type="button" data-keys-tab="access" class="${tab === "access" ? "active" : ""}">${t("tab_access_keys")} · ${fmtNum(state.accessTotal)}</button>
          <button type="button" data-keys-tab="admin" class="${tab === "admin" ? "active" : ""}">${t("tab_admin_token")}</button>
        </div>
      </div>
      ${tab === "admin" ? adminTokenPanelBody() : accessKeysPanelBody()}
    </section>`;
}

function accessKeysPanelBody() {
  const revealed = state.revealedAccessKey;
  const rows = (state.accessKeys || [])
    .map((k) => {
      const isOpen = revealed && revealed.id === k.id && revealed.key;
      const secretCell = isOpen
        ? `<div class="mono" style="word-break:break-all;font-size:12px;max-width:220px">${escapeHtml(revealed.key)}</div>`
        : `<span class="mono">${escapeHtml(k.key_prefix)}…</span>`;
      const rpm = k.rate_limit_per_min ?? 0;
      const quota = Number(k.token_quota || 0);
      const used = Number(k.tokens_used || 0);
      const quotaHint = quota > 0 ? ` / ${fmtNum(quota)}` : "";
      const expiresVal = k.expires_at ? String(k.expires_at).replace(/\.\d+Z$/, "Z") : "";
      const modelsVal = k.allowed_models || "";
      return `<tr>
      <td class="mono">#${k.id}</td>
      <td>${secretCell}</td>
      <td>${escapeHtml(k.label || "—")}</td>
      <td class="mono" title="${escapeAttr(t("ak_rpm_title"))}">
        <input class="input input-sm mono" data-ak-rpm="${k.id}" type="number" min="0" max="1000000" value="${rpm}" style="width:64px" />
      </td>
      <td class="mono" title="${escapeAttr(t("ak_quota_title"))}" style="min-width:110px">
        <div style="display:flex;flex-direction:column;gap:4px">
          <input class="input input-sm mono" data-ak-quota="${k.id}" type="number" min="0" value="${quota}" style="width:88px" />
          <span class="muted" style="font-size:11px">${t("ak_tokens_used", { used: fmtNum(used), quota: quotaHint })}</span>
          ${used > 0 ? `<button class="btn btn-ghost btn-sm" data-ak-reset-usage="${k.id}" style="align-self:flex-start;padding:0 4px;font-size:11px">${t("ak_reset_usage")}</button>` : ""}
        </div>
      </td>
      <td title="${escapeAttr(t("ak_models_title"))}">
        <input class="input input-sm mono" data-ak-models="${k.id}" value="${escapeAttr(modelsVal)}" placeholder="*" style="min-width:100px;max-width:160px" />
      </td>
      <td>
        <input class="input input-sm mono" data-ak-expires="${k.id}" value="${escapeAttr(expiresVal)}" placeholder="—" style="min-width:140px;max-width:180px" />
      </td>
      <td><button class="toggle ${k.enabled ? "on" : ""}" data-ak-toggle="${k.id}" title="enable/disable"></button></td>
      <td class="mono muted">${fmtTime(k.last_used_at)}</td>
      <td>
        <div class="toolbar" style="gap:4px;justify-content:flex-end">
          <button class="btn btn-ghost btn-sm" data-ak-reveal="${k.id}">${isOpen ? t("hide") : t("show")}</button>
          <button class="btn btn-secondary btn-sm" data-ak-copy="${k.id}">${t("copy")}</button>
          <button class="icon-btn danger" data-ak-del="${k.id}" title="delete">${icon("trash")}</button>
        </div>
      </td>
    </tr>`;
    })
    .join("");
  const created = state.lastCreatedAccessKey;
  return `
    <div class="panel-body" style="padding-top:0">
      ${created ? `
      <div class="key-banner">
        <div class="setting-title">${t("ak_new")}</div>
        <div class="mono key-banner-secret">${escapeHtml(created.key)}</div>
        <div class="toolbar" style="margin-top:10px">
          <button class="btn btn-primary btn-sm" id="btn-ak-copy">${t("copy")}</button>
          <button class="btn btn-ghost btn-sm" id="btn-ak-dismiss">${t("dismiss")}</button>
        </div>
      </div>` : ""}
      <div class="toolbar" style="margin-bottom:10px;flex-wrap:wrap;gap:8px">
        <input class="input input-sm" id="ak-label" placeholder="${escapeAttr(t("ak_label_ph"))}" style="width:100px" />
        <input class="input input-sm mono" id="ak-custom" placeholder="${escapeAttr(t("ak_custom_ph"))}" style="min-width:140px;flex:1" />
        <input class="input input-sm mono" id="ak-quota" type="number" min="0" placeholder="${escapeAttr(t("ak_quota_ph"))}" style="width:120px" />
        <input class="input input-sm mono" id="ak-expires" placeholder="${escapeAttr(t("ak_expires_ph"))}" style="min-width:160px;flex:1" />
        <input class="input input-sm mono" id="ak-models" placeholder="${escapeAttr(t("ak_models_ph"))}" style="min-width:160px;flex:1" />
        <button class="btn btn-primary btn-sm" id="btn-ak-create">${t("create")}</button>
      </div>
      <p class="muted" style="font-size:12px;line-height:1.5;margin:0 0 10px">
        ${t("ak_usage_html")}
      </p>
    </div>
    <div class="table-wrap" style="max-height:420px;min-height:0;border-top:1px solid var(--line)">
      ${
        !state.accessKeys?.length
          ? `<div class="empty"><div class="empty-title">${t("ak_empty")}</div>
            <div class="empty-desc">${t("ak_empty_hint")}</div></div>`
          : `<table class="keys">
        <thead><tr>
          <th>ID</th><th>${t("th_secret")}</th><th>${t("th_label")}</th>
          <th>RPM</th><th>${t("th_quota")}</th><th>${t("th_models")}</th><th>${t("th_expires")}</th>
          <th>${t("th_on")}</th>
          <th>${t("th_used")}</th><th></th>
        </tr></thead>
        <tbody>${rows}</tbody>
      </table>`
      }
    </div>`;
}

function adminTokenPanelBody() {
  const revealed = state.revealedAdminToken;
  const rotated = state.rotatedAdminToken;
  const show = revealed || rotated;
  return `
    <div class="panel-body" style="padding-top:4px">
      ${rotated ? `
      <div class="key-banner" style="border-color:var(--warn)">
        <div class="setting-title">${t("admin_rotated_banner")}</div>
        <div class="mono key-banner-secret">${escapeHtml(rotated)}</div>
        <div class="toolbar" style="margin-top:10px">
          <button class="btn btn-primary btn-sm" id="btn-admin-copy-rot">${t("copy")}</button>
          <button class="btn btn-ghost btn-sm" id="btn-admin-dismiss-rot">${t("dismiss")}</button>
        </div>
      </div>` : ""}
      <div class="setting-row" style="align-items:flex-start">
        <div style="flex:1;min-width:0">
          <div class="setting-title">${t("admin_token_title")}</div>
          <div class="setting-desc">${t("admin_token_desc")}</div>
          <div class="mono" style="margin-top:12px;padding:12px 14px;background:var(--bg-0);border-radius:8px;border:1px solid var(--line);word-break:break-all;font-size:13px;line-height:1.5">
            ${show ? escapeHtml(show) : `<span class="muted">${t("admin_hidden")}</span>`}
          </div>
        </div>
      </div>
      <div class="toolbar" style="margin-top:14px;flex-wrap:wrap;gap:8px">
        <button class="btn btn-secondary btn-sm" id="btn-admin-reveal">${show && !rotated ? t("hide") : t("show")}</button>
        <button class="btn btn-primary btn-sm" id="btn-admin-copy">${t("copy")}</button>
        <button class="btn btn-ghost btn-sm" id="btn-admin-rotate" style="color:var(--warn)">${t("rotate")}</button>
      </div>
      <p class="muted" style="font-size:12px;line-height:1.55;margin:14px 0 0">
        ${t("admin_token_note")}
      </p>
    </div>`;
}

function pageSettings() {
  const c = state.config || {};
  const s = state.settings || {};
  const cleanupOn = !!s.log_cleanup_enabled;
  const interval = normalizeInterval(s.log_cleanup_interval || "1h");
  const keepReq = s.log_keep_request ?? 5000;
  const keepSched = s.log_keep_schedule ?? 15000;
  const reqCount = s.log_request_count ?? "—";
  const schedCount = s.log_schedule_count ?? "—";
  const lastAt = s.log_cleanup_last_at ? fmtTime(s.log_cleanup_last_at) : t("cleanup_never");
  const intervalPresets = [
    { v: "15m", label: t("n_minutes", { n: 15 }) },
    { v: "30m", label: t("n_minutes", { n: 30 }) },
    { v: "1h", label: t("n_hours", { n: 1 }) },
    { v: "6h", label: t("n_hours", { n: 6 }) },
    { v: "12h", label: t("n_hours", { n: 12 }) },
    { v: "24h", label: t("n_hours", { n: 24 }) },
  ];
  const keepPresets = [
    { req: 1000, sched: 3000, label: "1k / 3k" },
    { req: 5000, sched: 15000, label: "5k / 15k" },
    { req: 20000, sched: 60000, label: "20k / 60k" },
    { req: 50000, sched: 150000, label: "50k / 150k" },
  ];
  return `
    <div class="settings-grid">
      <div class="panel">
        <div class="panel-head">
          <div>
            <div class="panel-title">${t("cleanup_title")}</div>
            <div class="panel-sub">${t("cleanup_sub")}</div>
          </div>
        </div>
        <div class="panel-body">
          <div class="setting-row">
            <div>
              <div class="setting-title">${t("cleanup_enable")}</div>
              <div class="setting-desc">${t("cleanup_enable_desc")}</div>
            </div>
            <button class="toggle ${cleanupOn ? "on" : ""}" id="tog-log-cleanup"></button>
          </div>
          <div class="setting-row setting-row-stack">
            <div>
              <div class="setting-title">${t("cleanup_interval")}</div>
              <div class="setting-desc">${t("cleanup_interval_desc", { current: escapeHtml(interval) })}</div>
            </div>
            <div class="interval-controls">
              <div class="seg" id="log-interval-seg">
                ${intervalPresets
                  .map(
                    (p) =>
                      `<button type="button" data-log-interval="${p.v}" class="${p.v === interval ? "active" : ""}">${p.label}</button>`
                  )
                  .join("")}
              </div>
            </div>
          </div>
          <div class="setting-row setting-row-stack">
            <div>
              <div class="setting-title">${t("cleanup_keep")}</div>
              <div class="setting-desc">${t("cleanup_keep_desc", { req: fmtNum(keepReq), sched: fmtNum(keepSched) })}</div>
            </div>
            <div class="interval-controls">
              <div class="seg" id="log-keep-seg">
                ${keepPresets
                  .map(
                    (p) =>
                      `<button type="button" data-keep-req="${p.req}" data-keep-sched="${p.sched}" class="${p.req === keepReq && p.sched === keepSched ? "active" : ""}">${p.label}</button>`
                  )
                  .join("")}
              </div>
              <div class="toolbar" style="margin-top:10px;flex-wrap:wrap">
                <input class="input input-sm" id="keep-req-custom" type="number" min="100" max="1000000" style="width:110px" placeholder="${escapeAttr(t("keep_req_ph"))}" value="${keepPresets.some((p) => p.req === keepReq && p.sched === keepSched) ? "" : keepReq}" />
                <input class="input input-sm" id="keep-sched-custom" type="number" min="100" max="3000000" style="width:110px" placeholder="${escapeAttr(t("keep_sched_ph"))}" value="${keepPresets.some((p) => p.req === keepReq && p.sched === keepSched) ? "" : keepSched}" />
                <button class="btn btn-secondary btn-sm" id="btn-keep-custom">${t("apply")}</button>
              </div>
            </div>
          </div>
          <div class="setting-row">
            <div>
              <div class="setting-title">${t("cleanup_stock")}</div>
              <div class="setting-desc mono">${t("cleanup_stock_desc", { req: fmtNum(reqCount), sched: fmtNum(schedCount), last: escapeHtml(lastAt) })}</div>
            </div>
            <button class="btn btn-primary btn-sm" id="btn-log-cleanup-now" ${s.log_cleanup_running ? "disabled" : ""}>
              ${s.log_cleanup_running ? t("cleaning") : t("cleanup_now")}
            </button>
          </div>
        </div>
      </div>
      <div class="panel">
        <div class="panel-head">
          <div>
            <div class="panel-title">${t("webhook_title")}</div>
            <div class="panel-sub">${t("webhook_sub")}</div>
          </div>
        </div>
        <div class="panel-body">
          <div class="setting-row">
            <div>
              <div class="setting-title">${t("webhook_enable")}</div>
              <div class="setting-desc">${t("webhook_enable_desc")}</div>
            </div>
            <button class="toggle ${s.webhook_enabled ? "on" : ""}" id="tog-webhook"></button>
          </div>
          <div class="setting-row setting-row-stack">
            <div>
              <div class="setting-title">${t("webhook_url_label")}</div>
              <div class="setting-desc">${t("webhook_url_desc")}</div>
            </div>
            <div class="interval-controls">
              <div class="toolbar" style="flex-wrap:wrap;gap:8px">
                <input class="input input-sm mono" id="webhook-url" style="min-width:240px;flex:1" placeholder="${escapeAttr(t("webhook_url_ph"))}" value="${escapeAttr(s.webhook_url || "")}" />
                <select class="select input-sm" id="webhook-format" style="width:auto" title="${escapeAttr(t("webhook_format_desc"))}">
                  ${["generic", "feishu", "wecom", "telegram"]
                    .map((f) => `<option value="${f}" ${f === (s.webhook_format || "generic") ? "selected" : ""}>${f}</option>`)
                    .join("")}
                </select>
                <button class="btn btn-secondary btn-sm" id="btn-webhook-save">${t("webhook_save")}</button>
                <button class="btn btn-primary btn-sm" id="btn-webhook-test">${t("webhook_test")}</button>
              </div>
              <div class="setting-desc" style="margin-top:8px">${t("webhook_format_desc")}</div>
            </div>
          </div>
        </div>
      </div>
      <div class="panel">
        <div class="panel-head">
          <div>
            <div class="panel-title">${t("backup_title")}</div>
            <div class="panel-sub">${t("backup_sub")}</div>
          </div>
        </div>
        <div class="panel-body">
          <div class="setting-row setting-row-stack">
            <div>
              <div class="setting-title">${t("backup_export_cfg")}</div>
              <div class="setting-desc">${t("backup_export_cfg_desc")}</div>
            </div>
            <button class="btn btn-primary btn-sm" id="btn-backup-export" ${state.backupBusy ? "disabled" : ""}>
              ${icon("download")} ${t("backup_export_btn")}
            </button>
          </div>
          <div class="setting-row setting-row-stack">
            <div>
              <div class="setting-title">${t("backup_db")}</div>
              <div class="setting-desc">${t("backup_db_desc")}</div>
              ${c.key_encryption ? `<div class="setting-desc" style="margin-top:6px;color:var(--warn)">${t("backup_files_warn")}</div>` : ""}
            </div>
            <button class="btn btn-secondary btn-sm" id="btn-backup-db" ${state.backupBusy ? "disabled" : ""}>
              ${icon("download")} ${t("backup_db_btn")}
            </button>
          </div>
          <div class="setting-row setting-row-stack">
            <div>
              <div class="setting-title">${t("backup_import")}</div>
              <div class="setting-desc">${t("backup_import_desc")}</div>
            </div>
            <div class="toolbar" style="flex-wrap:wrap;gap:8px">
              <input type="file" id="backup-import-file" accept="application/json,.json" style="display:none" />
              <button class="btn btn-ghost btn-sm" id="btn-backup-import" ${state.backupBusy ? "disabled" : ""}>
                ${t("backup_import_btn")}
              </button>
            </div>
          </div>
          ${state.backupImportResult ? renderBackupImportResult(state.backupImportResult) : ""}
        </div>
      </div>
      <div class="panel">
        <div class="panel-head"><div class="panel-title">${t("runtime_title")}</div></div>
        <div class="panel-body">
          <div class="setting-row"><div><div class="setting-title">${t("rt_upstream")}</div><div class="setting-desc mono">${escapeHtml(c.upstream || "—")}</div></div></div>
          <div class="setting-row"><div><div class="setting-title">${t("rt_listen")}</div><div class="setting-desc mono">${escapeHtml(c.listen || "—")}</div></div></div>
          <div class="setting-row"><div><div class="setting-title">${t("rt_retry")}</div><div class="setting-desc mono">${c.retry_max_key_switches ?? "—"}</div></div></div>
          <div class="setting-row"><div><div class="setting-title">${t("rt_cooldown")}</div><div class="setting-desc mono">${escapeHtml(c.rate_limit_cooldown || "—")}</div></div></div>
          <div class="setting-row"><div><div class="setting-title">${t("rt_encryption")}</div><div class="setting-desc mono">${c.key_encryption ? "on" : "off"}</div></div></div>
          <div class="setting-row"><div><div class="setting-title">${t("rt_async_logs")}</div><div class="setting-desc mono">${c.async_logs ? "on" : "off"}</div></div></div>
          <div class="setting-row"><div><div class="setting-title">${t("rt_metrics")}</div><div class="setting-desc mono">${c.metrics_enabled ? "metrics on" : "metrics off"} · ${c.gateway_rate_limit || 0}/min</div></div></div>
          <div class="setting-row"><div><div class="setting-title">${t("rt_cors")}</div><div class="setting-desc mono">${c.cors_configured ? "CORS set" : "CORS off"} · private ${c.allow_private_endpoints ? "allow" : "block"}</div></div></div>
          <div class="setting-row"><div><div class="setting-title">${t("rt_access_keys")}</div><div class="setting-desc mono">${t("rt_access_keys_desc", { n: fmtNum(c.access_keys_count ?? 0) })}</div></div></div>
          ${c.credentials_file ? `<div class="setting-row"><div><div class="setting-title">${t("rt_credentials")}</div><div class="setting-desc mono">${escapeHtml(c.credentials_file)}</div></div></div>` : ""}
        </div>
      </div>
      <div class="panel">
        <div class="panel-head"><div class="panel-title">${t("env_title")}</div></div>
        <div class="panel-body">
          <ul class="help-list">
            <li>${t("env_help_1")}</li>
            <li>${t("env_help_2")}</li>
            <li>${t("env_help_3")}</li>
            <li>${t("env_help_4")}</li>
            <li>${t("env_help_5")}</li>
            <li><span class="code">METRICS_ENABLED</span> · <span class="code">ASYNC_LOGS</span></li>
            <li><span class="code">LOG_CLEANUP_*</span> / <span class="code">PROBE_*</span> / <span class="code">WEBHOOK_*</span></li>
          </ul>
        </div>
      </div>
    </div>`;
}

function pageAbout() {
  return `
    <div class="about-hero panel">
      <div class="panel-body">
        <div class="about-kicker">OpenAI-compatible key pool gateway</div>
        <h2 class="about-title">somanyapikeys</h2>
        <p class="about-lead">${t("about_lead")}</p>
        <div class="about-actions">
          ${githubLink("btn btn-secondary btn-sm github-link-about", t("about_github"))}
          <span class="muted mono" style="font-size:12px">${escapeHtml(GITHUB_URL.replace("https://", ""))}</span>
        </div>
      </div>
    </div>
    <div class="settings-grid">
      <div class="panel">
        <div class="panel-head"><div class="panel-title">${t("about_core_title")}</div></div>
        <div class="panel-body">
          <ul class="help-list">
            <li>${t("about_core_1")}</li>
            <li>${t("about_core_2")}</li>
            <li>${t("about_core_3")}</li>
            <li>${t("about_core_4")}</li>
            <li>${t("about_core_5")}</li>
            <li>${t("about_core_6")}</li>
            <li>${t("about_core_7")}</li>
            <li>${t("about_core_8")}</li>
            <li>${t("about_core_9")}</li>
          </ul>
        </div>
      </div>
      <div class="panel">
        <div class="panel-head"><div class="panel-title">${t("about_flow_title")}</div></div>
        <div class="panel-body">
          <ul class="help-list">
            <li>${t("about_flow_1")}</li>
            <li>${t("about_flow_2")}</li>
            <li>${t("about_flow_3")}</li>
            <li>${t("about_flow_4")}</li>
            <li>${t("about_flow_5")}</li>
          </ul>
          <pre class="textarea about-code" style="min-height:auto;margin-top:12px;white-space:pre-wrap">from openai import OpenAI
client = OpenAI(
    base_url="http://127.0.0.1:8080/v1",
    api_key="sk-gw-…",  # ${t("about_code_comment")}
)</pre>
        </div>
      </div>
      <div class="panel">
        <div class="panel-head"><div class="panel-title">${t("about_sched_title")}</div></div>
        <div class="panel-body">
          <ul class="help-list">
            <li>${t("about_sched_1")}</li>
            <li>${t("about_sched_2")}</li>
            <li>${t("about_sched_3")}</li>
            <li>${t("about_sched_4")}</li>
          </ul>
        </div>
      </div>
      <div class="panel">
        <div class="panel-head"><div class="panel-title">${t("about_sec_title")}</div></div>
        <div class="panel-body">
          <ul class="help-list">
            <li>${t("about_sec_1")}</li>
            <li>${t("about_sec_2")}</li>
            <li>${t("about_sec_3")}</li>
            <li>${t("about_sec_4")}</li>
          </ul>
        </div>
      </div>
    </div>`;
}

/* ── Render ── */

// render() awaits its loaders before it touches the DOM, so two overlapping calls can
// resolve out of order and a slow early one can paint over a newer result. Each call
// claims the next number and only paints while it is still the newest. renderSeq only
// ever moves forward, so a loader that throws cannot wedge later renders.
let renderSeq = 0;
let renderedPage = ""; // last painted page, so scroll is only kept for in-place repaints

// Replacing #app wholesale destroys the focused element and drops the page scroll, so
// snapshot focus identity + caret and scroll right before the swap, restore after binding.
function captureUI() {
  // navigation should land at the top; only an in-place repaint keeps the scroll offset
  const same = renderedPage === state.page;
  const snap = { scrollY: same ? window.scrollY || document.documentElement.scrollTop || 0 : 0 };
  const el = document.activeElement;
  if (!el || el === document.body || el === document.documentElement) return snap;
  if (el.id) snap.id = el.id;
  else {
    // no id: fall back to tag + first data-* attribute, which the page renderers re-emit
    const attr = Array.from(el.attributes || []).find((a) => a.name.startsWith("data-") && a.value);
    if (!attr) return snap;
    snap.sel = `${el.tagName.toLowerCase()}[${attr.name}="${attr.value}"]`;
  }
  // selectionStart exists on every input but throws for types that do not support text
  // selection (number, email, ...), so probe it defensively.
  try {
    if (typeof el.selectionStart === "number") {
      snap.start = el.selectionStart;
      snap.end = el.selectionEnd;
      snap.dir = el.selectionDirection || "none";
    }
  } catch (_) {
    /* selection unsupported for this input type */
  }
  return snap;
}

function restoreUI(snap) {
  if (!snap) return;
  // scroll unconditionally: 0 is a valid target (navigation lands at the top)
  window.scrollTo(0, snap.scrollY || 0);
  let el = null;
  if (snap.id) el = document.getElementById(snap.id);
  else if (snap.sel) {
    try {
      el = document.querySelector(snap.sel);
    } catch (_) {
      /* attribute value is not selector-safe */
    }
  }
  if (!el || el.disabled) return;
  const cur = document.activeElement;
  // never steal focus from whatever the user (or bindPage) focused in the meantime
  if (cur && cur !== document.body && cur !== document.documentElement && cur !== el) return;
  try {
    el.focus({ preventScroll: true });
  } catch (_) {
    /* no longer focusable */
  }
  if (snap.start == null) return;
  try {
    el.setSelectionRange(snap.start, snap.end, snap.dir);
  } catch (_) {
    /* setSelectionRange throws on number/email and friends */
  }
}

async function render() {
  const seq = ++renderSeq;
  if (!state.token) {
    renderLogin();
    return;
  }
  // Commit a loader's patch into state only while this render is still the
  // newest. A superseded render must neither paint nor leave its (older)
  // response in state, where event handlers ([data-toggle], #check-all,
  // [data-prio], ...) would act on rows that no longer match the DOM.
  const commit = (patch) => {
    if (seq !== renderSeq || !state.token) return false;
    Object.assign(state, patch);
    return true;
  };
  // load page-specific data; re-check freshness after EVERY await
  try {
    if (state.page === "keys") {
      if (!commit(await loadKeys())) return;
      // models list for probe dropdown (cache ok if empty)
      if (!state.discoveredModels?.length || !state.modelMaps) {
        try {
          if (!commit(await loadModelsPage())) return;
        } catch (_) {
          /* optional */
        }
      }
    }
    if (state.page === "import" || state.page === "endpoints" || state.page === "keys" || state.page === "models" || state.page === "chat") {
      if (!commit(await loadEndpoints())) return;
    }
    if (state.page === "logs" || state.page === "reqlogs" || state.page === "schedlogs") {
      if (state.logTab === "schedule" || state.page === "schedlogs") {
        if (!commit(await loadSchedLogs())) return;
      } else if (!commit(await loadReqLogs())) return;
    }
    if (state.page === "models" || state.page === "chat") {
      if (!commit(await loadModelsPage())) return;
    }
    if (state.page === "dashboard" || state.page === "chat") {
      if (!commit(await loadAccessKeys())) return;
    }
    if (state.page === "dashboard") {
      if (!commit(await loadUsageSeries())) return;
    }
    if (state.page === "chat") {
      // upstream mode needs pool keys; keep list fresh without resetting chat state
      if (state.chat?.mode === "upstream" || !(state.keys || []).length) {
        try {
          if (!commit(await loadKeys())) return;
        } catch (_) {
          /* optional */
        }
      }
      if (!state.chat.model) {
        const opts = chatModelOptions();
        if (opts.length) state.chat.model = opts[0];
      }
      if (!state.chat.accessKeyId && (state.accessKeys || []).length) {
        const first = state.accessKeys.find((k) => k.enabled !== false) || state.accessKeys[0];
        if (first) state.chat.accessKeyId = first.id;
      }
    }
    if (state.page === "settings" || state.page === "probe") {
      if (!commit({ settings: await api("/admin/api/settings") })) return;
    }
  } catch (err) {
    if (!state.token) return; // 401: api() already cleared the token and rendered login
    if (seq !== renderSeq) return; // superseded: don't toast for a page the user already left
    toast(err.message, "err");
  }

  // Superseded while the loaders were in flight (a newer render, or a 401 that already
  // painted the login screen): drop this paint instead of overwriting fresher output.
  if (seq !== renderSeq || !state.token) return;

  // migrate old page ids
  if (state.page === "reqlogs") { state.page = "logs"; state.logTab = "request"; }
  if (state.page === "schedlogs") { state.page = "logs"; state.logTab = "schedule"; }

  if (state.page === "access") state.page = "dashboard";

  const titles = {
    dashboard: t("title_dashboard"),
    keys: t("title_keys"),
    import: t("title_import"),
    endpoints: t("title_endpoints"),
    models: t("title_models"),
    chat: t("title_chat"),
    probe: t("title_probe"),
    logs: t("title_logs"),
    settings: t("title_settings"),
    about: t("title_about"),
  };
  const bodies = {
    dashboard: pageDashboard,
    keys: pageKeys,
    import: pageImport,
    endpoints: pageEndpoints,
    models: pageModels,
    chat: pageChat,
    probe: pageProbe,
    logs: pageLogs,
    settings: pageSettings,
    about: pageAbout,
  };
  const ui = captureUI();
  $("#app").innerHTML = shell(titles[state.page] || t("console"), bodies[state.page]());
  renderedPage = state.page;
  bindShell();
  bindPage();
  restoreUI(ui);
}

function bindPage() {
  if (state.page === "dashboard") {
    $("#dash-probe")?.addEventListener("click", () => runProbeAll());
    $("#dash-import-go")?.addEventListener("click", () => {
      state.page = "import";
      render();
    });
    $("#keys-tab")?.querySelectorAll("button").forEach((b) => {
      b.addEventListener("click", () => {
        const tab = b.dataset.keysTab === "admin" ? "admin" : "access";
        if (state.keysTab === tab) return;
        state.keysTab = tab;
        render();
      });
    });
    $("#btn-admin-reveal")?.addEventListener("click", async () => {
      if (state.revealedAdminToken && !state.rotatedAdminToken) {
        state.revealedAdminToken = null;
        render();
        return;
      }
      try {
        const data = await api("/admin/api/admin-token");
        state.revealedAdminToken = data.key || "";
        render();
      } catch (err) {
        toast(err.message, "err");
      }
    });
    $("#btn-admin-copy")?.addEventListener("click", async () => {
      try {
        let key = state.revealedAdminToken || state.rotatedAdminToken;
        if (!key) {
          const data = await api("/admin/api/admin-token");
          key = data.key || "";
          state.revealedAdminToken = key;
        }
        if (!key) {
          toast(t("toast_empty_token"), "err");
          return;
        }
        await navigator.clipboard.writeText(key);
        toast(t("copied"));
        render();
      } catch (err) {
        toast(err.message, "err");
      }
    });
    $("#btn-admin-copy-rot")?.addEventListener("click", async () => {
      const key = state.rotatedAdminToken;
      if (!key) return;
      try {
        await navigator.clipboard.writeText(key);
        toast(t("copied"));
      } catch {
        toast(key);
      }
    });
    $("#btn-admin-dismiss-rot")?.addEventListener("click", () => {
      state.rotatedAdminToken = null;
      render();
    });
    $("#btn-admin-rotate")?.addEventListener("click", async () => {
      if (!confirm(t("confirm_rotate"))) return;
      try {
        const data = await api("/admin/api/admin-token/rotate", { method: "POST", body: "{}" });
        const newKey = data.key || "";
        if (!newKey) throw new Error("empty token");
        state.rotatedAdminToken = newKey;
        state.revealedAdminToken = newKey;
        state.token = newKey;
        try {
          localStorage.setItem(TOKEN_KEY, newKey);
        } catch {
          /* ignore */
        }
        toast(t("toast_rotated"));
        render();
      } catch (err) {
        toast(err.message, "err");
      }
    });
    $("#btn-ak-create")?.addEventListener("click", async () => {
      const label = ($("#ak-label")?.value || "").trim();
      const key = ($("#ak-custom")?.value || "").trim();
      const expiresAt = ($("#ak-expires")?.value || "").trim();
      const models = ($("#ak-models")?.value || "").trim();
      const quotaRaw = ($("#ak-quota")?.value || "").trim();
      const body = { label, key: key || undefined };
      if (expiresAt) body.expires_at = expiresAt;
      if (models) body.allowed_models = models;
      if (quotaRaw !== "") {
        const q = Number(quotaRaw);
        if (!Number.isFinite(q) || q < 0) {
          toast(t("invalid_number"), "err");
          return;
        }
        body.token_quota = Math.floor(q);
      }
      try {
        const ak = await api("/admin/api/access-keys", {
          method: "POST",
          body: JSON.stringify(body),
        });
        state.lastCreatedAccessKey = ak;
        toast(t("toast_ak_created"));
        Object.assign(state, await loadAccessKeys());
        render();
      } catch (err) {
        toast(err.message, "err");
      }
    });
    $("#btn-ak-copy")?.addEventListener("click", async () => {
      const k = state.lastCreatedAccessKey?.key;
      if (!k) return;
      try {
        await navigator.clipboard.writeText(k);
        toast(t("copied"));
      } catch {
        toast(k);
      }
    });
    $("#btn-ak-dismiss")?.addEventListener("click", () => {
      state.lastCreatedAccessKey = null;
      render();
    });
    const scheduleRevealHide = (id) => {
      if (state._revealHideTimer) clearTimeout(state._revealHideTimer);
      state._revealHideTimer = setTimeout(() => {
        if (state.revealedAccessKey?.id === id) {
          state.revealedAccessKey = null;
          if (state.page === "dashboard") render();
        }
      }, 30000);
    };
    document.querySelectorAll("[data-ak-reveal]").forEach((btn) => {
      btn.addEventListener("click", async () => {
        const id = Number(btn.dataset.akReveal);
        if (state.revealedAccessKey?.id === id) {
          state.revealedAccessKey = null;
          if (state._revealHideTimer) clearTimeout(state._revealHideTimer);
          render();
          return;
        }
        try {
          const ak = await api(`/admin/api/access-keys/${id}`);
          state.revealedAccessKey = { id: ak.id, key: ak.key };
          scheduleRevealHide(id);
          render();
        } catch (err) {
          toast(err.message, "err");
        }
      });
    });
    document.querySelectorAll("[data-ak-copy]").forEach((btn) => {
      btn.addEventListener("click", async () => {
        const id = Number(btn.dataset.akCopy);
        try {
          let key = state.revealedAccessKey?.id === id ? state.revealedAccessKey.key : null;
          if (!key) {
            const ak = await api(`/admin/api/access-keys/${id}`);
            key = ak.key;
            state.revealedAccessKey = { id: ak.id, key: ak.key };
            scheduleRevealHide(id);
          }
          await navigator.clipboard.writeText(key);
          toast(t("copied"));
          render();
        } catch (err) {
          toast(err.message, "err");
        }
      });
    });
    document.querySelectorAll("[data-ak-rpm]").forEach((inp) => {
      inp.addEventListener("change", async () => {
        const id = Number(inp.dataset.akRpm);
        const rpm = Math.max(0, Math.min(1_000_000, Number(inp.value) || 0));
        try {
          await api(`/admin/api/access-keys/${id}`, {
            method: "PATCH",
            body: JSON.stringify({ rate_limit_per_min: rpm }),
          });
          toast(t("toast_rpm_set", { v: rpm || t("unlimited") }));
          Object.assign(state, await loadAccessKeys());
          render();
        } catch (err) {
          toast(err.message, "err");
        }
      });
    });
    document.querySelectorAll("[data-ak-quota]").forEach((inp) => {
      inp.addEventListener("change", async () => {
        const id = Number(inp.dataset.akQuota);
        const quota = Math.max(0, Math.floor(Number(inp.value) || 0));
        try {
          await api(`/admin/api/access-keys/${id}`, {
            method: "PATCH",
            body: JSON.stringify({ token_quota: quota }),
          });
          toast(t("toast_ak_quota", { v: quota || t("unlimited") }));
          Object.assign(state, await loadAccessKeys());
          render();
        } catch (err) {
          toast(err.message, "err");
        }
      });
    });
    document.querySelectorAll("[data-ak-models]").forEach((inp) => {
      inp.addEventListener("change", async () => {
        const id = Number(inp.dataset.akModels);
        const allowed_models = (inp.value || "").trim();
        try {
          await api(`/admin/api/access-keys/${id}`, {
            method: "PATCH",
            body: JSON.stringify({ allowed_models }),
          });
          toast(t("toast_ak_models"));
          Object.assign(state, await loadAccessKeys());
          render();
        } catch (err) {
          toast(err.message, "err");
        }
      });
    });
    document.querySelectorAll("[data-ak-expires]").forEach((inp) => {
      inp.addEventListener("change", async () => {
        const id = Number(inp.dataset.akExpires);
        const expires_at = (inp.value || "").trim();
        try {
          await api(`/admin/api/access-keys/${id}`, {
            method: "PATCH",
            body: JSON.stringify({ expires_at }),
          });
          toast(t("toast_ak_expires"));
          Object.assign(state, await loadAccessKeys());
          render();
        } catch (err) {
          toast(err.message, "err");
        }
      });
    });
    document.querySelectorAll("[data-ak-reset-usage]").forEach((btn) => {
      btn.addEventListener("click", async () => {
        if (!confirm(t("confirm_reset_ak_usage"))) return;
        const id = Number(btn.dataset.akResetUsage);
        try {
          await api(`/admin/api/access-keys/${id}`, {
            method: "PATCH",
            body: JSON.stringify({ tokens_used: 0 }),
          });
          toast(t("toast_ak_usage_reset"));
          Object.assign(state, await loadAccessKeys());
          render();
        } catch (err) {
          toast(err.message, "err");
        }
      });
    });
    document.querySelectorAll("[data-ak-toggle]").forEach((btn) => {
      btn.addEventListener("click", async () => {
        const id = Number(btn.dataset.akToggle);
        const cur = (state.accessKeys || []).find((x) => x.id === id);
        if (!cur) return;
        try {
          await api(`/admin/api/access-keys/${id}`, {
            method: "PATCH",
            body: JSON.stringify({ enabled: !cur.enabled }),
          });
          Object.assign(state, await loadAccessKeys());
          render();
        } catch (err) {
          toast(err.message, "err");
        }
      });
    });
    document.querySelectorAll("[data-ak-del]").forEach((btn) => {
      btn.addEventListener("click", async () => {
        if (!confirm(t("confirm_del_ak"))) return;
        try {
          const delId = Number(btn.dataset.akDel);
          await api(`/admin/api/access-keys/${btn.dataset.akDel}`, { method: "DELETE" });
          if (state.revealedAccessKey?.id === delId) state.revealedAccessKey = null;
          toast(t("deleted"));
          Object.assign(state, await loadAccessKeys());
          render();
        } catch (err) {
          toast(err.message, "err");
        }
      });
    });
  }

  if (state.page === "keys") {
    $("#status-seg")?.querySelectorAll("button").forEach((b) => {
      b.addEventListener("click", () => {
        state.filter.status = b.dataset.status;
        state.offset = 0;
        render();
      });
    });
    $("#ep-filter")?.addEventListener("change", (e) => {
      state.filter.endpoint_id = e.target.value;
      state.offset = 0;
      render();
    });
    $("#enabled-filter")?.addEventListener("change", (e) => {
      state.filter.enabled = e.target.value;
      state.offset = 0;
      render();
    });
    let qTimer;
    $("#key-q")?.addEventListener("input", (e) => {
      clearTimeout(qTimer);
      qTimer = setTimeout(() => {
        state.filter.q = e.target.value.trim();
        state.offset = 0;
        render();
      }, 280);
    });
    $("#btn-export")?.addEventListener("click", exportKeys);
    $("#check-all")?.addEventListener("change", (e) => {
      if (e.target.checked) state.keys.forEach((k) => state.selected.add(k.id));
      else state.selected.clear();
      render();
    });
    document.querySelectorAll(".row-check").forEach((c) => {
      c.addEventListener("change", () => {
        const id = Number(c.dataset.id);
        if (c.checked) state.selected.add(id);
        else state.selected.delete(id);
        render();
      });
    });
    document.querySelectorAll("[data-toggle]").forEach((btn) => {
      btn.addEventListener("click", async () => {
        const id = Number(btn.dataset.toggle);
        const k = state.keys.find((x) => x.id === id);
        if (!k) return;
        try {
          await api(`/admin/api/keys/${id}`, {
            method: "PATCH",
            body: JSON.stringify({ enabled: !k.enabled }),
          });
          await loadStats();
          render();
        } catch (err) {
          toast(err.message, "err");
        }
      });
    });
    document.querySelectorAll("[data-prio]").forEach((btn) => {
      btn.addEventListener("click", async () => {
        const id = Number(btn.dataset.prio);
        const k = state.keys.find((x) => x.id === id);
        const v = prompt(t("prompt_priority"), String(k?.priority ?? 100));
        if (v == null) return;
        const p = parseInt(v, 10);
        if (Number.isNaN(p)) {
          toast(t("invalid_number"), "err");
          return;
        }
        try {
          await api(`/admin/api/keys/${id}`, {
            method: "PATCH",
            body: JSON.stringify({ priority: p }),
          });
          toast(t("toast_priority_set", { p }));
          render();
        } catch (err) {
          toast(err.message, "err");
        }
      });
    });
    document.querySelectorAll("[data-max-inflight]").forEach((btn) => {
      btn.addEventListener("click", async () => {
        const id = Number(btn.dataset.maxInflight);
        const k = state.keys.find((x) => x.id === id);
        const v = prompt(t("prompt_max_inflight"), String(k?.max_inflight ?? 0));
        if (v == null) return;
        const n = parseInt(v, 10);
        if (Number.isNaN(n) || n < 0) {
          toast(t("invalid_number"), "err");
          return;
        }
        try {
          const updated = await api(`/admin/api/keys/${id}`, {
            method: "PATCH",
            body: JSON.stringify({ max_inflight: n }),
          });
          if (k) k.max_inflight = updated?.max_inflight ?? n;
          toast(t("toast_max_inflight_set", { v: n }));
          render();
        } catch (err) {
          toast(err.message, "err");
        }
      });
    });
    document.querySelectorAll("[data-del]").forEach((btn) => {
      btn.addEventListener("click", async () => {
        if (!confirm(t("confirm_del_key"))) return;
        try {
          await api(`/admin/api/keys/${btn.dataset.del}`, { method: "DELETE" });
          state.selected.delete(Number(btn.dataset.del));
          toast(t("deleted"));
          await loadStats();
          render();
        } catch (err) {
          toast(err.message, "err");
        }
      });
    });
    document.querySelectorAll("[data-key-test]").forEach((btn) => {
      btn.addEventListener("click", () => {
        const id = Number(btn.dataset.keyTest);
        const key = (state.keys || []).find((k) => k.id === id);
        if (!key) {
          toast(t("key_not_on_page"), "err");
          return;
        }
        openKeyTest(key);
      });
    });
    // key test modal bindings
    if (state.keyTest) {
      const close = () => closeKeyTest();
      $("#key-test-close")?.addEventListener("click", close);
      $("#key-test-close-2")?.addEventListener("click", close);
      $("#key-test-backdrop")?.addEventListener("click", (e) => {
        if (e.target.id === "key-test-backdrop") close();
      });
      $("#key-test-run")?.addEventListener("click", async () => {
        const kt = state.keyTest;
        if (!kt || kt.running) return;
        const custom = ($("#key-test-model-custom")?.value || "").trim();
        const selected = ($("#key-test-model")?.value || "").trim();
        const model = custom || selected;
        const message = ($("#key-test-message")?.value || "").trim() || "ping";
        const maxTokens = Number($("#key-test-max-tokens")?.value || 64) || 64;
        if (!model) {
          toast(t("select_or_enter_model"), "err");
          return;
        }
        kt.model = model;
        kt.message = message;
        kt.maxTokens = maxTokens;
        kt.running = true;
        kt.result = null;
        render();
        try {
          const res = await api(`/admin/api/keys/${kt.keyId}/test`, {
            method: "POST",
            body: JSON.stringify({
              model,
              message,
              max_tokens: maxTokens,
              update_status: true,
            }),
          });
          state.keyTest = { ...kt, running: false, result: res };
          toast(res.ok ? t("toast_test_ok", { ms: res.latency_ms }) : t("toast_test_fail", { status: res.status || res.status_code }), res.ok ? "ok" : "err");
          await loadStats();
          Object.assign(state, await loadKeys());
          render();
        } catch (err) {
          state.keyTest = { ...kt, running: false, result: { ok: false, error_message: err.message, status: "error" } };
          toast(err.message, "err");
          render();
        }
      });
    }
    document.querySelectorAll("[data-batch]").forEach((btn) => {
      btn.addEventListener("click", () => batchAction(btn.dataset.batch));
    });
    $("#sel-clear")?.addEventListener("click", () => {
      state.selected.clear();
      render();
    });
    $("#page-prev")?.addEventListener("click", () => {
      state.offset = Math.max(0, state.offset - state.limit);
      render();
    });
    $("#page-next")?.addEventListener("click", () => {
      state.offset += state.limit;
      render();
    });
  }

  if (state.page === "import") {
    const ta = $("#import-keys");
    const count = $("#import-count");
    const updateCount = () => {
      const n = ta.value
        .split(/[\n,;]+/)
        .map((s) => s.trim())
        .filter((s) => s && !s.startsWith("#")).length;
      count.textContent = n ? t("import_count", { n }) : "";
    };
    ta?.addEventListener("input", updateCount);
    $("#btn-import")?.addEventListener("click", async () => {
      const keys = ta.value;
      const label = $("#import-label").value.trim();
      const endpoint_id = Number($("#import-endpoint").value);
      const priority = parseInt($("#import-priority").value, 10);
      if (!keys.trim()) {
        toast(t("paste_keys_first"), "err");
        return;
      }
      if (!endpoint_id) {
        toast(t("select_endpoint_first"), "err");
        return;
      }
      try {
        const res = await api("/admin/api/keys/import", {
          method: "POST",
          body: JSON.stringify({
            keys,
            label,
            endpoint_id,
            priority: Number.isNaN(priority) ? 100 : priority,
          }),
        });
        toast(t("toast_import_done", { inserted: res.inserted, skipped: res.skipped, invalid: res.invalid, priority: res.priority }));
        ta.value = "";
        updateCount();
        await loadStats();
      } catch (err) {
        toast(err.message, "err");
      }
    });
  }

  if (state.page === "endpoints") {
    $("#btn-ep-add")?.addEventListener("click", async () => {
      const name = $("#ep-name").value.trim();
      const base_url = $("#ep-url").value.trim();
      if (!base_url) {
        toast(t("base_url_required"), "err");
        return;
      }
      try {
        await api("/admin/api/endpoints", {
          method: "POST",
          body: JSON.stringify({ name, base_url }),
        });
        toast(t("toast_ep_added"));
        Object.assign(state, await loadEndpoints());
        await loadStats();
        render();
      } catch (err) {
        toast(err.message, "err");
      }
    });
    document.querySelectorAll("[data-ep-toggle]").forEach((btn) => {
      btn.addEventListener("click", async () => {
        const id = Number(btn.dataset.epToggle);
        const ep = state.endpoints.find((e) => e.id === id);
        if (!ep) return;
        try {
          await api(`/admin/api/endpoints/${id}`, {
            method: "PATCH",
            body: JSON.stringify({ enabled: !ep.enabled }),
          });
          render();
        } catch (err) {
          toast(err.message, "err");
        }
      });
    });
    document.querySelectorAll("[data-ep-del]").forEach((btn) => {
      btn.addEventListener("click", async () => {
        if (!confirm(t("confirm_del_ep"))) return;
        try {
          await api(`/admin/api/endpoints/${btn.dataset.epDel}`, { method: "DELETE" });
          toast(t("deleted"));
          await loadStats();
          render();
        } catch (err) {
          toast(err.message, "err");
        }
      });
    });
  }

  if (state.page === "models") {
    $("#models-ep-filter")?.addEventListener("change", (e) => {
      state.modelsEndpointFilter = e.target.value;
      render();
    });
    $("#models-q")?.addEventListener("keydown", (e) => {
      if (e.key === "Enter") {
        state.modelsQuery = e.target.value.trim();
        render();
      }
    });
    $("#btn-models-refresh")?.addEventListener("click", async () => {
      try {
        Object.assign(state, await loadModelsPage());
        render();
        toast(t("toast_refreshed"));
      } catch (err) {
        toast(err.message, "err");
      }
    });
    $("#btn-models-discover")?.addEventListener("click", async () => {
      try {
        toast(t("toast_discovering"));
        const body = state.modelsEndpointFilter
          ? { endpoint_id: Number(state.modelsEndpointFilter) }
          : { all: true };
        const res = await api("/admin/api/models/discover", {
          method: "POST",
          body: JSON.stringify(body),
        });
        const ok = res.endpoints_ok ?? 0;
        const total = res.endpoints_total ?? 0;
        const errs = (res.results || []).filter((r) => r.error).map((r) => `${r.endpoint_name || r.endpoint_id}: ${r.error}`);
        toast(errs.length ? t("toast_discover_partial", { ok, total, err: errs[0] }) : t("toast_discover_done", { ok, total }), errs.length ? "err" : "ok");
        Object.assign(state, await loadModelsPage());
        render();
      } catch (err) {
        toast(err.message, "err");
      }
    });
    document.querySelectorAll("[data-map-from]").forEach((btn) => {
      btn.addEventListener("click", () => {
        const tgt = $("#map-target");
        if (tgt) tgt.value = btn.dataset.mapFrom || "";
        const c = $("#map-client");
        if (c && !c.value) c.focus();
        toast(t("toast_map_from"));
      });
    });
    $("#btn-map-add")?.addEventListener("click", async () => {
      const client_model = ($("#map-client")?.value || "").trim();
      const target_model = ($("#map-target")?.value || "").trim();
      const endpoint_id = Number($("#map-endpoint")?.value || 0);
      const note = ($("#map-note")?.value || "").trim();
      if (!client_model || !target_model) {
        toast(t("map_fields_required"), "err");
        return;
      }
      try {
        await api("/admin/api/model-maps", {
          method: "POST",
          body: JSON.stringify({ client_model, target_model, endpoint_id, note }),
        });
        toast(t("toast_map_added"));
        Object.assign(state, await loadModelsPage());
        render();
      } catch (err) {
        toast(err.message, "err");
      }
    });
    $("#btn-map-import")?.addEventListener("click", async () => {
      const text = ($("#map-import-text")?.value || "").trim();
      if (!text) {
        toast(t("paste_csv_first"), "err");
        return;
      }
      try {
        const res = await api("/admin/api/model-maps/import", {
          method: "POST",
          body: JSON.stringify({ text }),
        });
        toast(t("toast_map_import_done", { inserted: res.inserted || 0, updated: res.updated || 0, invalid: res.invalid || 0 }));
        Object.assign(state, await loadModelsPage());
        render();
      } catch (err) {
        toast(err.message, "err");
      }
    });
    document.querySelectorAll("[data-map-toggle]").forEach((btn) => {
      btn.addEventListener("click", async () => {
        const id = Number(btn.dataset.mapToggle);
        const cur = (state.modelMaps || []).find((m) => m.id === id);
        if (!cur) return;
        try {
          await api(`/admin/api/model-maps/${id}`, {
            method: "PATCH",
            body: JSON.stringify({ enabled: !cur.enabled }),
          });
          Object.assign(state, await loadModelsPage());
          render();
        } catch (err) {
          toast(err.message, "err");
        }
      });
    });
    document.querySelectorAll("[data-map-del]").forEach((btn) => {
      btn.addEventListener("click", async () => {
        if (!confirm(t("confirm_del_map"))) return;
        try {
          await api(`/admin/api/model-maps/${btn.dataset.mapDel}`, { method: "DELETE" });
          toast(t("deleted"));
          Object.assign(state, await loadModelsPage());
          render();
        } catch (err) {
          toast(err.message, "err");
        }
      });
    });
  }

  if (state.page === "chat") {
    const scrollChat = () => {
      const el = $("#chat-messages");
      if (el) el.scrollTop = el.scrollHeight;
    };
    queueMicrotask(scrollChat);

    const syncChatFields = () => {
      const c = state.chat;
      c.mode = $("#chat-mode")?.value === "upstream" ? "upstream" : "gateway";
      c.accessKeyId = Number($("#chat-access-key")?.value || 0);
      c.upstreamKeyId = Number($("#chat-upstream-key")?.value || 0);
      c.model = ($("#chat-model")?.value || "").trim();
      c.temperature = Number($("#chat-temp")?.value ?? 0.7);
      c.maxTokens = Number($("#chat-max")?.value || 1024);
      c.stream = !!$("#chat-stream")?.checked && c.mode === "gateway";
      c.system = ($("#chat-system")?.value || "").trim();
      c.input = $("#chat-input")?.value || "";
      chatPersistPrefs();
    };

    $("#chat-mode")?.addEventListener("change", async () => {
      syncChatFields();
      if (state.chat.mode === "upstream") {
        try {
          Object.assign(state, await loadKeys());
        } catch (_) {}
      }
      render();
    });
    ["chat-access-key", "chat-upstream-key", "chat-model", "chat-temp", "chat-max", "chat-stream", "chat-system"].forEach((id) => {
      $(`#${id}`)?.addEventListener("change", () => {
        syncChatFields();
      });
    });
    $("#chat-input")?.addEventListener("input", () => {
      state.chat.input = $("#chat-input")?.value || "";
    });
    $("#chat-clear")?.addEventListener("click", () => {
      if (state.chat.running) return;
      state.chat.messages = [];
      state.chat.error = "";
      state.chat.lastMeta = null;
      render();
    });
    $("#chat-stop")?.addEventListener("click", () => {
      if (state.chat.abort) {
        state.chat.abort.abort();
      }
    });

    const extractAssistantText = (data) => {
      if (!data) return "";
      if (typeof data.content === "string" && data.content) return data.content;
      const ch = data.choices?.[0];
      if (!ch) return "";
      if (ch.message?.content) return ch.message.content;
      if (typeof ch.text === "string") return ch.text;
      if (ch.delta?.content) return ch.delta.content;
      return "";
    };

    const sendChat = async () => {
      if (state.chat.running) return;
      syncChatFields();
      const c = state.chat;
      const text = (c.input || "").trim();
      if (!text) {
        toast(t("chat_enter_message"), "err");
        return;
      }
      if (!c.model) {
        toast(t("chat_select_model"), "err");
        return;
      }
      if (c.mode === "gateway" && !c.accessKeyId) {
        toast(t("chat_select_ak"), "err");
        return;
      }
      if (c.mode === "upstream" && !c.upstreamKeyId) {
        toast(t("chat_select_uk"), "err");
        return;
      }

      c.messages.push({ role: "user", content: text });
      c.input = "";
      c.error = "";
      c.running = true;
      const ac = new AbortController();
      c.abort = ac;
      // optimistic assistant placeholder for stream
      const useStream = c.mode === "gateway" && c.stream;
      if (useStream) {
        c.messages.push({ role: "assistant", content: "" });
      }
      render();

      const history = [];
      if (c.system) history.push({ role: "system", content: c.system });
      for (const m of c.messages) {
        if (m.role === "assistant" && m.content === "" && useStream) continue; // skip empty placeholder
        if (m.role === "user" || m.role === "assistant") {
          history.push({ role: m.role, content: m.content });
        }
      }
      // ensure last user is included (placeholder skip might have dropped nothing important)
      if (!history.length || history[history.length - 1].role !== "user") {
        history.push({ role: "user", content: text });
      }

      const body = {
        mode: c.mode,
        model: c.model,
        messages: history,
        max_tokens: c.maxTokens || 1024,
        temperature: Number.isFinite(c.temperature) ? c.temperature : 0.7,
        stream: useStream,
      };
      if (c.mode === "gateway") body.access_key_id = c.accessKeyId;
      else body.upstream_key_id = c.upstreamKeyId;

      const t0 = performance.now();
      try {
        if (useStream) {
          const res = await fetch("/admin/api/chat/completions", {
            method: "POST",
            headers: {
              "Content-Type": "application/json",
              Authorization: `Bearer ${state.token}`,
              "X-Admin-Token": state.token,
              Accept: "text/event-stream",
            },
            body: JSON.stringify(body),
            signal: ac.signal,
          });
          const meta = {
            status: res.status,
            request_id: res.headers.get("X-Request-Id") || "",
            key_id: res.headers.get("X-Gateway-Key-Id") || "",
            attempts: res.headers.get("X-Gateway-Key-Switches") || "",
            mapped_model: res.headers.get("X-Gateway-Mapped-Model") || "",
            capacity: res.headers.get("X-Gateway-Capacity") === "1",
          };
          if (!res.ok) {
            const errText = await res.text();
            let msg = errText;
            try {
              const j = JSON.parse(errText);
              msg = j.error?.message || j.error || errText;
              if (typeof msg === "object") msg = JSON.stringify(msg);
            } catch (_) {}
            // remove empty assistant bubble
            if (c.messages.length && c.messages[c.messages.length - 1].role === "assistant" && !c.messages[c.messages.length - 1].content) {
              c.messages.pop();
            }
            c.error = String(msg);
            c.lastMeta = { ...meta, latency_ms: Math.round(performance.now() - t0) };
            toast(String(msg).slice(0, 160), "err");
          } else {
            const reader = res.body.getReader();
            const dec = new TextDecoder();
            let buf = "";
            let full = "";
            while (true) {
              const { done, value } = await reader.read();
              if (done) break;
              buf += dec.decode(value, { stream: true });
              const parts = buf.split("\n");
              buf = parts.pop() || "";
              for (const line of parts) {
                const s = line.trim();
                if (!s.startsWith("data:")) continue;
                const data = s.slice(5).trim();
                if (data === "[DONE]") continue;
                try {
                  const j = JSON.parse(data);
                  const delta = j.choices?.[0]?.delta?.content || j.choices?.[0]?.message?.content || "";
                  if (delta) {
                    full += delta;
                    const last = c.messages[c.messages.length - 1];
                    if (last?.role === "assistant") {
                      last.content = full;
                      // soft update without full re-render of shell
                      const bubbles = document.querySelectorAll(".chat-bubble.chat-assistant .chat-text");
                      const el = bubbles[bubbles.length - 1];
                      if (el) el.textContent = full;
                      const sub = document.querySelector(".chat-main .panel-sub");
                      if (sub && c.running) {
                        sub.textContent =
                          `${c.messages.filter((m) => m.role !== "system").length} ${t("chat_messages")}` +
                          t("chat_generating");
                      }
                      scrollChat();
                    }
                  }
                } catch (_) {
                  /* ignore partial json */
                }
              }
            }
            const last = c.messages[c.messages.length - 1];
            if (last?.role === "assistant") {
              last.content = full || last.content || "";
              last.meta = { ...meta, latency_ms: Math.round(performance.now() - t0) };
            }
            c.lastMeta = last?.meta || meta;
          }
        } else {
          const res = await fetch("/admin/api/chat/completions", {
            method: "POST",
            headers: {
              "Content-Type": "application/json",
              Authorization: `Bearer ${state.token}`,
              "X-Admin-Token": state.token,
            },
            body: JSON.stringify(body),
            signal: ac.signal,
          });
          const textBody = await res.text();
          let data = null;
          try {
            data = textBody ? JSON.parse(textBody) : null;
          } catch {
            data = { raw: textBody };
          }
          const meta = {
            status: res.status,
            latency_ms: Math.round(performance.now() - t0),
            request_id: res.headers.get("X-Request-Id") || "",
            key_id: res.headers.get("X-Gateway-Key-Id") || data?.key_id || "",
            key_prefix: data?.key_prefix || "",
            attempts: res.headers.get("X-Gateway-Key-Switches") || "",
            mapped_model: res.headers.get("X-Gateway-Mapped-Model") || "",
            capacity: res.headers.get("X-Gateway-Capacity") === "1",
          };
          if (data?.latency_ms != null) meta.latency_ms = data.latency_ms;
          c.lastMeta = meta;

          if (!res.ok || (data && data.ok === false && !data.choices)) {
            const msg =
              data?.error?.message ||
              data?.error_message ||
              data?.error ||
              textBody ||
              res.statusText;
            c.error = typeof msg === "string" ? msg : JSON.stringify(msg);
            toast(String(c.error).slice(0, 160), "err");
          } else {
            const content = extractAssistantText(data) || data?.raw || "";
            c.messages.push({
              role: "assistant",
              content: content || t("chat_empty_response"),
              meta,
            });
          }
        }
      } catch (err) {
        if (err.name === "AbortError") {
          toast(t("chat_stopped"));
          // keep partial assistant text
        } else {
          c.error = err.message || String(err);
          toast(c.error, "err");
          if (useStream && c.messages.length && c.messages[c.messages.length - 1].role === "assistant" && !c.messages[c.messages.length - 1].content) {
            c.messages.pop();
          }
        }
      } finally {
        c.running = false;
        c.abort = null;
        render();
      }
    };

    $("#chat-send")?.addEventListener("click", () => sendChat());
    $("#chat-input")?.addEventListener("keydown", (e) => {
      if (e.key === "Enter" && !e.shiftKey) {
        e.preventDefault();
        sendChat();
      }
    });
  }

  if (state.page === "probe") {
    $("#tog-probe")?.addEventListener("click", async () => {
      const next = !state.settings?.probe_enabled;
      try {
        state.settings = await api("/admin/api/settings", {
          method: "PUT",
          body: JSON.stringify({ probe_enabled: next }),
        });
        toast(next ? t("toast_probe_on") : t("toast_probe_off"));
        render();
      } catch (err) {
        toast(err.message, "err");
      }
    });
    $("#tog-probe-smart")?.addEventListener("click", async () => {
      const next = !(state.settings?.probe_smart !== false && state.settings?.probe_smart !== 0);
      try {
        state.settings = await api("/admin/api/settings", {
          method: "PUT",
          body: JSON.stringify({ probe_smart: next }),
        });
        toast(next ? t("toast_smart_on") : t("toast_smart_off"));
        render();
      } catch (err) {
        toast(err.message, "err");
      }
    });
    $("#tog-auto-disable")?.addEventListener("click", async () => {
      const next = !state.settings?.probe_auto_disable;
      try {
        state.settings = await api("/admin/api/settings", {
          method: "PUT",
          body: JSON.stringify({ probe_auto_disable: next }),
        });
        toast(next ? t("toast_autodisable_on") : t("toast_autodisable_off"));
        await loadStats();
        render();
      } catch (err) {
        toast(err.message, "err");
      }
    });
    $("#interval-seg")?.querySelectorAll("button").forEach((btn) => {
      btn.addEventListener("click", () => saveProbeInterval(btn.dataset.interval));
    });
    $("#btn-interval-custom")?.addEventListener("click", () => {
      const v = ($("#interval-custom")?.value || "").trim();
      if (!v) {
        toast(t("interval_required"), "err");
        return;
      }
      saveProbeInterval(v);
    });
    $("#btn-probe-all")?.addEventListener("click", () => runProbeAll());
  }

  if (state.page === "logs") {
    $("#logs-tab")?.querySelectorAll("button").forEach((btn) => {
      btn.addEventListener("click", () => {
        state.logTab = btn.dataset.logTab === "schedule" ? "schedule" : "request";
        render();
      });
    });
    $("#btn-log-filter")?.addEventListener("click", () => {
      state.logFilter.request_id = ($("#log-rid")?.value || "").trim();
      state.logFilter.success = $("#log-success")?.value || "";
      state.reqOffset = 0;
      render();
    });
    $("#req-prev")?.addEventListener("click", () => {
      state.reqOffset = Math.max(0, state.reqOffset - 50);
      render();
    });
    $("#req-next")?.addEventListener("click", () => {
      state.reqOffset += 50;
      render();
    });
    document.querySelectorAll("[data-rid]").forEach((btn) => {
      btn.addEventListener("click", () => {
        state.logFilter.request_id = btn.dataset.rid;
        state.page = "logs";
        state.logTab = "schedule";
        state.schedOffset = 0;
        render();
      });
    });
    $("#btn-sched-filter")?.addEventListener("click", () => {
      state.logFilter.request_id = ($("#sched-rid")?.value || "").trim();
      state.schedOffset = 0;
      render();
    });
    $("#sched-prev")?.addEventListener("click", () => {
      state.schedOffset = Math.max(0, state.schedOffset - 50);
      render();
    });
    $("#sched-next")?.addEventListener("click", () => {
      state.schedOffset += 50;
      render();
    });
  }

  if (state.page === "settings") {
    $("#tog-log-cleanup")?.addEventListener("click", async () => {
      const next = !state.settings?.log_cleanup_enabled;
      try {
        state.settings = await api("/admin/api/settings", {
          method: "PUT",
          body: JSON.stringify({ log_cleanup_enabled: next }),
        });
        toast(next ? t("toast_cleanup_on") : t("toast_cleanup_off"));
        render();
      } catch (err) {
        toast(err.message, "err");
      }
    });
    $("#log-interval-seg")?.querySelectorAll("button").forEach((btn) => {
      btn.addEventListener("click", async () => {
        try {
          state.settings = await api("/admin/api/settings", {
            method: "PUT",
            body: JSON.stringify({ log_cleanup_interval: btn.dataset.logInterval }),
          });
          toast(t("toast_cleanup_interval_set", { v: normalizeInterval(state.settings.log_cleanup_interval) }));
          render();
        } catch (err) {
          toast(err.message, "err");
        }
      });
    });
    $("#log-keep-seg")?.querySelectorAll("button").forEach((btn) => {
      btn.addEventListener("click", async () => {
        try {
          state.settings = await api("/admin/api/settings", {
            method: "PUT",
            body: JSON.stringify({
              log_keep_request: Number(btn.dataset.keepReq),
              log_keep_schedule: Number(btn.dataset.keepSched),
            }),
          });
          toast(t("toast_keep_set", { req: fmtNum(state.settings.log_keep_request), sched: fmtNum(state.settings.log_keep_schedule) }));
          render();
        } catch (err) {
          toast(err.message, "err");
        }
      });
    });
    $("#btn-keep-custom")?.addEventListener("click", async () => {
      const req = Number(($("#keep-req-custom")?.value || "").trim());
      const sched = Number(($("#keep-sched-custom")?.value || "").trim());
      if (!Number.isFinite(req) || req < 100) {
        toast(t("keep_req_min"), "err");
        return;
      }
      if (!Number.isFinite(sched) || sched < 100) {
        toast(t("keep_sched_min"), "err");
        return;
      }
      try {
        state.settings = await api("/admin/api/settings", {
          method: "PUT",
          body: JSON.stringify({ log_keep_request: req, log_keep_schedule: sched }),
        });
        toast(t("toast_keep_set", { req: fmtNum(state.settings.log_keep_request), sched: fmtNum(state.settings.log_keep_schedule) }));
        render();
      } catch (err) {
        toast(err.message, "err");
      }
    });
    $("#btn-log-cleanup-now")?.addEventListener("click", async () => {
      try {
        toast(t("toast_cleaning"));
        const res = await api("/admin/api/logs/cleanup", { method: "POST" });
        const delR = res.request_deleted ?? 0;
        const delS = res.schedule_deleted ?? 0;
        toast(t("toast_cleanup_done", { req: fmtNum(delR), sched: fmtNum(delS) }));
        state.settings = await api("/admin/api/settings");
        render();
      } catch (err) {
        toast(err.message, "err");
      }
    });
    $("#tog-webhook")?.addEventListener("click", async () => {
      const next = !state.settings?.webhook_enabled;
      try {
        state.settings = await api("/admin/api/settings", {
          method: "PUT",
          body: JSON.stringify({ webhook_enabled: next }),
        });
        toast(next ? t("toast_webhook_on") : t("toast_webhook_off"));
        render();
      } catch (err) {
        toast(err.message, "err");
      }
    });
    const saveWebhook = async () => {
      const url = ($("#webhook-url")?.value || "").trim();
      const format = $("#webhook-format")?.value || "generic";
      state.settings = await api("/admin/api/settings", {
        method: "PUT",
        body: JSON.stringify({ webhook_url: url, webhook_format: format }),
      });
    };
    $("#btn-webhook-save")?.addEventListener("click", async () => {
      try {
        await saveWebhook();
        toast(t("toast_webhook_saved"));
        render();
      } catch (err) {
        toast(err.message, "err");
      }
    });
    $("#btn-webhook-test")?.addEventListener("click", async () => {
      try {
        // Persist the current inputs first so the test hits what will be used.
        await saveWebhook();
        toast(t("toast_webhook_testing"));
        await api("/admin/api/webhook/test", { method: "POST" });
        toast(t("toast_webhook_test_ok"));
        render();
      } catch (err) {
        toast(err.message, "err");
      }
    });
    $("#btn-backup-export")?.addEventListener("click", () => exportBackupConfig());
    $("#btn-backup-db")?.addEventListener("click", () => downloadBackupDB());
    $("#btn-backup-import")?.addEventListener("click", () => {
      $("#backup-import-file")?.click();
    });
    $("#backup-import-file")?.addEventListener("change", async (e) => {
      const file = e.target?.files?.[0];
      e.target.value = "";
      if (!file) return;
      await importBackupConfig(file);
    });
  }
}

function backupCountsLine(bucket) {
  if (!bucket) return "—";
  const inv = bucket.invalid ? t("backup_result_invalid", { n: bucket.invalid }) : "";
  return t("backup_result_line", {
    c: bucket.created ?? 0,
    u: bucket.updated ?? 0,
    s: bucket.skipped ?? 0,
    invalid: inv,
  });
}

function settingsMapCount(v) {
  if (Array.isArray(v)) return v.length;
  if (v && typeof v === "object") return Object.keys(v).length;
  return 0;
}

function renderBackupImportResult(res) {
  // API returns applied/rejected as maps (key → value/reason), not arrays.
  const settingsApplied = settingsMapCount(res.settings_applied);
  const settingsRejected = settingsMapCount(res.settings_rejected);
  return `
    <div class="setting-row setting-row-stack" style="margin-top:8px">
      <div>
        <div class="setting-title">${t("backup_result_title")}</div>
        <div class="setting-desc mono">
          ${t("backup_result_endpoints")}: ${backupCountsLine(res.endpoints)}<br/>
          ${t("backup_result_api_keys")}: ${backupCountsLine(res.api_keys)}<br/>
          ${t("backup_result_model_maps")}: ${backupCountsLine(res.model_maps)}<br/>
          ${t("backup_result_access_keys")}: ${backupCountsLine(res.access_keys)}<br/>
          ${t("backup_result_settings", { a: settingsApplied, r: settingsRejected })}
        </div>
      </div>
    </div>`;
}

async function downloadAdminBlob(path, fallbackName, method = "GET") {
  const res = await fetch(path, {
    method,
    headers: {
      Authorization: `Bearer ${state.token}`,
      "X-Admin-Token": state.token,
    },
  });
  if (!res.ok) {
    let msg = res.statusText || "request failed";
    try {
      const data = await res.json();
      if (data && data.error) msg = typeof data.error === "string" ? data.error : JSON.stringify(data.error);
    } catch { /* body may be binary */ }
    const err = new Error(msg);
    err.status = res.status;
    if (res.status === 401) {
      state.token = "";
      localStorage.removeItem(TOKEN_KEY);
      err.message = t("login_expired");
      renderLogin();
    }
    throw err;
  }
  const cd = res.headers.get("Content-Disposition") || "";
  const m = /filename=([^;]+)/i.exec(cd);
  const name = m ? m[1].replace(/["']/g, "").trim() : fallbackName;
  const blob = await res.blob();
  const a = document.createElement("a");
  a.href = URL.createObjectURL(blob);
  a.download = name;
  a.click();
  URL.revokeObjectURL(a.href);
}

async function exportBackupConfig() {
  if (state.backupBusy) return;
  state.backupBusy = true;
  render();
  try {
    await downloadAdminBlob(
      "/admin/api/backup/export",
      `somanyapikeys-config-${new Date().toISOString().slice(0, 10)}.json`
    );
    toast(t("toast_backup_exported"));
  } catch (err) {
    toast(err.message, "err");
  } finally {
    state.backupBusy = false;
    render();
  }
}

async function downloadBackupDB() {
  if (state.backupBusy) return;
  state.backupBusy = true;
  render();
  try {
    await downloadAdminBlob(
      "/admin/api/backup/db",
      `somanyapikeys-${new Date().toISOString().slice(0, 10)}.db`,
      "POST"
    );
    toast(t("toast_backup_db_done"));
  } catch (err) {
    toast(err.message, "err");
  } finally {
    state.backupBusy = false;
    render();
  }
}

async function importBackupConfig(file) {
  if (state.backupBusy) return;
  if (!confirm(t("backup_import_confirm"))) return;
  state.backupBusy = true;
  render();
  try {
    let text;
    try {
      text = await file.text();
      JSON.parse(text);
    } catch {
      throw new Error(t("backup_invalid_json"));
    }
    const res = await api("/admin/api/backup/import", {
      method: "POST",
      body: text,
    });
    state.backupImportResult = res;
    toast(t("toast_backup_imported"));
    await refreshAll(false);
  } catch (err) {
    toast(err.message, "err");
  } finally {
    state.backupBusy = false;
    render();
  }
}

async function saveProbeInterval(interval) {
  try {
    state.settings = await api("/admin/api/settings", {
      method: "PUT",
      body: JSON.stringify({ probe_interval: interval }),
    });
    if (state.config) state.config.probe_interval = state.settings.probe_interval;
    toast(t("toast_interval_set", { v: normalizeInterval(state.settings.probe_interval) }));
    render();
  } catch (err) {
    toast(err.message, "err");
  }
}

async function batchAction(action) {
  const ids = [...state.selected];
  if (!ids.length) return;
  try {
    if (action === "probe") {
      toast(t("toast_probing_n", { n: ids.length }));
      const res = await api("/admin/api/probe", {
        method: "POST",
        body: JSON.stringify({ ids }),
      });
      toast(t("toast_probe_result", { valid: res.valid, invalid: res.invalid, other: res.other }));
    } else {
      if (action === "delete" && !confirm(t("confirm_del_selected", { n: ids.length }))) return;
      const res = await api("/admin/api/keys/batch", {
        method: "POST",
        body: JSON.stringify({ action, ids }),
      });
      toast(t("toast_batch_done", { n: res.affected }));
      if (action === "delete") state.selected.clear();
    }
    await loadStats();
    render();
  } catch (err) {
    toast(err.message, "err");
  }
}

async function runProbeAll() {
  try {
    toast(t("toast_probe_all_started"));
    const res = await api("/admin/api/probe", {
      method: "POST",
      body: JSON.stringify({ all: true }),
    });
    toast(t("toast_probe_all_done", { valid: res.valid, invalid: res.invalid, other: res.other }));
    await refreshAll(false);
    render();
  } catch (err) {
    toast(err.message, "err");
  }
}

async function exportKeys() {
  try {
    const res = await fetch("/admin/api/keys/export?format=text", {
      headers: {
        Authorization: `Bearer ${state.token}`,
        "X-Admin-Token": state.token,
      },
    });
    if (!res.ok) throw new Error("export failed");
    const blob = await res.blob();
    const a = document.createElement("a");
    a.href = URL.createObjectURL(blob);
    a.download = "apikeys.txt";
    a.click();
    URL.revokeObjectURL(a.href);
    toast(t("toast_exported"));
  } catch (err) {
    toast(err.message, "err");
  }
}

async function loadStats() {
  state.stats = await api("/admin/api/stats");
}
async function loadConfig() {
  state.config = await api("/admin/api/config");
  state.settings = await api("/admin/api/settings");
}
// The load* helpers below return a patch of state fields instead of writing
// state themselves, so callers decide when (and whether) to commit: render()
// drops patches from superseded runs, event handlers apply them immediately.
async function loadEndpoints() {
  const data = await api("/admin/api/endpoints");
  return { endpoints: data.items || [] };
}
async function loadAccessKeys() {
  const data = await api("/admin/api/access-keys?limit=100");
  return { accessKeys: data.items || [], accessTotal: data.total || 0 };
}
async function loadUsageSeries() {
  const data = await api("/admin/api/usage/series?days=30");
  return { usageSeries: data.items || [] };
}
async function loadModelsPage() {
  const p = new URLSearchParams();
  if (state.modelsEndpointFilter) p.set("endpoint_id", state.modelsEndpointFilter);
  const [models, maps] = await Promise.all([
    api(`/admin/api/models?${p}`),
    api("/admin/api/model-maps"),
  ]);
  return { discoveredModels: models.items || [], modelMaps: maps.items || [] };
}
async function loadKeys() {
  const p = new URLSearchParams();
  p.set("limit", String(state.limit));
  p.set("offset", String(state.offset));
  if (state.filter.status && state.filter.status !== "all") p.set("status", state.filter.status);
  if (state.filter.enabled) p.set("enabled", state.filter.enabled);
  if (state.filter.endpoint_id) p.set("endpoint_id", state.filter.endpoint_id);
  if (state.filter.q) p.set("q", state.filter.q);
  const data = await api(`/admin/api/keys?${p}`);
  return { keys: data.items || [], total: data.total || 0 };
}
async function loadReqLogs() {
  const p = new URLSearchParams();
  p.set("limit", "50");
  p.set("offset", String(state.reqOffset));
  if (state.logFilter.request_id) p.set("request_id", state.logFilter.request_id);
  if (state.logFilter.success) p.set("success", state.logFilter.success);
  const data = await api(`/admin/api/logs/requests?${p}`);
  return { reqLogs: data.items || [], reqTotal: data.total || 0 };
}
async function loadSchedLogs() {
  const p = new URLSearchParams();
  p.set("limit", "50");
  p.set("offset", String(state.schedOffset));
  if (state.logFilter.request_id) p.set("request_id", state.logFilter.request_id);
  const data = await api(`/admin/api/logs/schedule?${p}`);
  return { schedLogs: data.items || [], schedTotal: data.total || 0 };
}

async function refreshAll(showToast) {
  try {
    const [, , eps] = await Promise.all([loadStats(), loadConfig(), loadEndpoints()]);
    Object.assign(state, eps);
    if (showToast) toast(t("toast_refreshed"));
    if (showToast) render();
  } catch (err) {
    // 401 is handled centrally in api(); err.message already says the session expired.
    toast(err.message, "err");
  }
}

async function bootApp() {
  try {
    const [, , eps] = await Promise.all([loadStats(), loadConfig(), loadEndpoints()]);
    Object.assign(state, eps);
    render();
  } catch (err) {
    // 401 is handled centrally in api() (token cleared + login rendered).
    toast(err.message, "err");
    renderLogin();
  }
}

if (state.token) bootApp();
else renderLogin();
