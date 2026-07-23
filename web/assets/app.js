/**
 * somanyapikeys admin console
 * Dense ops UI for multi-endpoint OpenAI-compatible key-pool gateway.
 */

const TOKEN_KEY = "smak_admin_token";

const LANG_KEY = "smak_lang";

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
    source: "Source",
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
    source: "Source",
  },
};

function getLang() {
  const v = localStorage.getItem(LANG_KEY) || navigator.language || "zh";
  return String(v).toLowerCase().startsWith("en") ? "en" : "zh";
}

let lang = getLang();

function t(key) {
  const pack = I18N[lang] || I18N.zh;
  return pack[key] || I18N.zh[key] || key;
}

function setLang(next) {
  lang = next === "en" ? "en" : "zh";
  localStorage.setItem(LANG_KEY, lang);
  document.documentElement.lang = lang === "en" ? "en" : "zh-CN";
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
  modelsEndpointFilter: "",
  modelsQuery: "",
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

function normalizeInterval(s) {
  if (!s) return "30m";
  let ms = 0;
  // Support Go durations plus day unit (e.g. 7d, 365d, 1d12h, 8760h).
  const re = /(\d+(?:\.\d+)?)(d|h|m|s)/gi;
  let m;
  const str = String(s);
  while ((m = re.exec(str))) {
    const n = Number(m[1]);
    const u = m[2].toLowerCase();
    if (u === "d") ms += n * 86400000;
    else if (u === "h") ms += n * 3600000;
    else if (u === "m") ms += n * 60000;
    else if (u === "s") ms += n * 1000;
  }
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
  const s = status || "unknown";
  return `<span class="badge badge-${s}">${s.replace("_", " ")}</span>`;
}

function actionBadge(action) {
  const map = {
    selected: "unknown",
    success: "valid",
    fail_switch: "rate_limited",
    fail_final: "invalid",
  };
  return `<span class="badge badge-${map[action] || "unknown"}">${escapeHtml(action || "—")}</span>`;
}

/* ── Login ── */

function renderLogin() {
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
          <div class="seg" id="login-lang">
            <button type="button" data-lang="zh" class="${lang === "zh" ? "active" : ""}">中文</button>
            <button type="button" data-lang="en" class="${lang === "en" ? "active" : ""}">EN</button>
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
      await api("/admin/api/health");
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
            <div class="brand-sub">openai · key pool</div>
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
            <button type="button" data-lang="en" class="${lang === "en" ? "active" : ""}">EN</button>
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
            <div class="topbar-meta">${state.endpoints?.length || 0} 端点 · OpenAI 兼容代理</div>
          </div>
          <div class="topbar-actions">
            ${githubLink("icon-btn github-link-top", "")}
            <button class="btn btn-ghost btn-sm" id="btn-refresh" title="刷新">${icon("refresh")} 刷新</button>
            <button class="btn btn-ghost btn-sm" id="btn-logout" title="退出">${icon("logout")}</button>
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

function pageDashboard() {
  const s = state.stats || {};
  const cards = [
    { label: lang === "en" ? "Pool keys" : "池 Key", value: s.total, hint: lang === "en" ? "Upstream records" : "上游池记录", accent: "var(--info)" },
    { label: lang === "en" ? "Available" : "可用", value: s.available, hint: lang === "en" ? "Enabled · not cooling" : "启用且未冷却", accent: "var(--accent)" },
    { label: lang === "en" ? "Enabled" : "启用中", value: s.enabled, hint: `${lang === "en" ? "Disabled" : "禁用"} ${fmtNum(s.disabled)}`, accent: "var(--info)" },
    { label: lang === "en" ? "Endpoints" : "端点", value: s.endpoints, hint: "OpenAI compatible", accent: "var(--purple)" },
    { label: lang === "en" ? "Success" : "成功调用", value: s.success_total, hint: "success_count Σ", accent: "var(--accent)" },
    { label: lang === "en" ? "Client keys" : "访问密钥", value: state.accessTotal ?? s.access_keys_count ?? 0, hint: "/v1 api_key", accent: "var(--purple)" },
  ];
  const tokenCards = [
    {
      label: lang === "en" ? "Total" : "总计",
      value: s.total_tokens,
      hint: lang === "en" ? "Retained logs" : "保留日志内",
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
      hint: lang === "en" ? "Input" : "输入",
      accent: "var(--info)",
    },
    {
      label: "Completion",
      value: s.completion_tokens,
      hint: lang === "en" ? "Output" : "输出",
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
            <div class="dash-section-title">${lang === "en" ? "Overview" : "概览"}</div>
            <div class="dash-section-sub">${lang === "en"
              ? `Last probe ${fmtTime(s.last_probe_at)} · auto-disable ${s.probe_auto_disable ? "on" : "off"}`
              : `最近探测 ${fmtTime(s.last_probe_at)} · 自动禁用失效 ${s.probe_auto_disable ? "开" : "关"}`}</div>
          </div>
          <div class="toolbar">
            <button class="btn btn-secondary btn-sm" id="dash-probe">${icon("play")} ${lang === "en" ? "Probe all" : "立即全量探测"}</button>
            <button class="btn btn-secondary btn-sm" id="dash-import-go">${icon("import")} ${lang === "en" ? "Import" : "导入 Key"}</button>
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

      <div class="dash-split">
        <section class="panel dash-panel">
          <div class="panel-head">
            <div>
              <div class="panel-title">${lang === "en" ? "Token usage" : "Tokens"}</div>
              <div class="panel-sub">${lang === "en"
                ? "Parsed upstream usage only · stream injects include_usage by default"
                : "仅解析到 usage 的请求 · 流式默认注入 include_usage"}</div>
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
                  <th>Model</th><th>Tokens</th><th>P / C</th><th>${lang === "en" ? "Reqs" : "请求"}</th>
                </tr></thead>
                <tbody>${topRows}</tbody>
              </table>
            </div>`
                : `<p class="muted" style="font-size:12px;margin:0">${lang === "en" ? "No usage samples yet." : "暂无 usage 样本。"}</p>`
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
    `<option value="">全部端点</option>`,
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
        <td class="mono" title="优先级越高越先调度"><strong>${k.priority ?? 100}</strong></td>
        <td class="muted" title="${escapeAttr(k.endpoint_url || "")}">${escapeHtml(k.endpoint_name || shortURL(k.endpoint_url))}</td>
        <td class="muted">${escapeHtml(k.label || "—")}</td>
        <td>${badge(k.status)}</td>
        <td>
          <button class="toggle ${k.enabled ? "on" : ""}" data-toggle="${k.id}" title="${k.enabled ? "禁用" : "启用"}" aria-label="toggle"></button>
        </td>
        <td class="mono">${fmtNum(k.success_count)}</td>
        <td class="mono">${fmtNum(k.fail_count)}</td>
        <td class="mono muted">${fmtTime(k.last_used_at)}</td>
        <td class="err-cell" title="${escapeAttr(k.last_error || "")}">${escapeHtml(k.last_error || "—")}</td>
        <td>
          <div class="row-actions">
            <button class="icon-btn" data-prio="${k.id}" title="改优先级">P</button>
            <button class="icon-btn" data-key-test="${k.id}" title="单 Key 对话探测">${icon("radar")}</button>
            <button class="icon-btn danger" data-del="${k.id}" title="删除">${icon("trash")}</button>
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
          <div class="panel-title">API Key 列表</div>
          <div class="panel-sub">共 ${fmtNum(state.total)} 条 · 按优先级降序 · 单页 ${state.limit} · 雷达按钮可自定义模型/对话探测</div>
        </div>
        <div class="toolbar">
          <div class="seg" id="status-seg">
            ${["all", "valid", "unknown", "rate_limited", "exhausted", "invalid", "error"]
              .map(
                (s) =>
                  `<button data-status="${s}" class="${f.status === s ? "active" : ""}">${s === "all" ? "全部" : s.replace("_", " ")}</button>`
              )
              .join("")}
          </div>
          <select class="select input-sm" id="ep-filter" style="width:auto;max-width:180px">${epOptions}</select>
          <select class="select input-sm" id="enabled-filter" style="width:auto">
            <option value="" ${f.enabled === "" ? "selected" : ""}>启用状态</option>
            <option value="true" ${f.enabled === "true" ? "selected" : ""}>仅启用</option>
            <option value="false" ${f.enabled === "false" ? "selected" : ""}>仅禁用</option>
          </select>
          <input class="input input-sm grow" id="key-q" placeholder="搜索 prefix / label / 端点…" value="${escapeAttr(f.q)}" />
          <button class="btn btn-secondary btn-sm" id="btn-export">${icon("download")} 导出</button>
        </div>
      </div>
      <div class="selection-bar ${selCount ? "" : "hidden"}" id="sel-bar">
        已选 <strong>${selCount}</strong>
        <button class="btn btn-secondary btn-sm" data-batch="enable">启用</button>
        <button class="btn btn-secondary btn-sm" data-batch="disable">禁用</button>
        <button class="btn btn-secondary btn-sm" data-batch="probe">探测</button>
        <button class="btn btn-danger btn-sm" data-batch="delete">删除</button>
        <button class="btn btn-ghost btn-sm" id="sel-clear">清除选择</button>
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
              <th>优先级</th>
              <th>端点</th>
              <th>Label</th>
              <th>状态</th>
              <th>启用</th>
              <th>成功</th>
              <th>失败</th>
              <th>最近使用</th>
              <th>错误</th>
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
          <button class="btn btn-secondary btn-sm" id="page-prev" ${state.offset <= 0 ? "disabled" : ""}>上一页</button>
          <button class="btn btn-secondary btn-sm" id="page-next" ${state.offset + state.limit >= state.total ? "disabled" : ""}>下一页</button>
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
  const t = state.keyTest;
  if (!t) return "";
  const models = defaultProbeModels();
  // prefer models for this key's endpoint when discovered list is filtered
  const epModels = (state.discoveredModels || [])
    .filter((m) => !t.endpointId || String(m.endpoint_id) === String(t.endpointId))
    .map((m) => m.model_id);
  const options = [...new Set([...(epModels.length ? epModels : []), ...models, t.model].filter(Boolean))];
  const modelOpts = options
    .map((id) => `<option value="${escapeAttr(id)}" ${id === t.model ? "selected" : ""}>${escapeHtml(id)}</option>`)
    .join("");
  const res = t.result;
  let resultHTML = "";
  if (t.running) {
    resultHTML = `<div class="key-test-result running">请求上游中…</div>`;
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
            ? `<div class="key-test-content"><div class="key-test-label">模型回复</div><pre>${escapeHtml(res.content)}</pre></div>`
            : ""
        }
        ${
          res.error_message
            ? `<div class="key-test-content"><div class="key-test-label">错误 / 说明</div><pre class="err-text">${escapeHtml(res.error_message)}</pre></div>`
            : ""
        }
        ${
          res.response_body
            ? `<details class="key-test-raw"><summary>原始响应</summary><pre>${escapeHtml(res.response_body)}</pre></details>`
            : ""
        }
      </div>`;
  }
  return `
    <div class="modal-backdrop" id="key-test-backdrop">
      <div class="modal" role="dialog" aria-modal="true" aria-labelledby="key-test-title">
        <div class="modal-head">
          <div>
            <div class="modal-title" id="key-test-title">单 Key 对话探测</div>
            <div class="modal-sub mono">#${t.keyId} ${escapeHtml(t.keyPrefix || "")} · ${escapeHtml(t.endpointName || "—")}</div>
          </div>
          <button class="icon-btn" id="key-test-close" title="关闭">✕</button>
        </div>
        <div class="modal-body">
          <div class="field" style="margin-bottom:12px">
            <label>探测模型</label>
            <select class="select mono" id="key-test-model">${modelOpts}</select>
            <input class="input mono input-sm" id="key-test-model-custom" style="margin-top:8px" placeholder="或输入自定义 model id" value="" />
          </div>
          <div class="field" style="margin-bottom:12px">
            <label>对话内容（user）</label>
            <textarea class="textarea" id="key-test-message" rows="3" placeholder="ping">${escapeHtml(t.message || "ping")}</textarea>
          </div>
          <div class="field" style="margin-bottom:12px">
            <label>max_tokens</label>
            <input class="input input-sm" id="key-test-max-tokens" type="number" min="1" max="2048" value="${t.maxTokens || 64}" style="width:120px" />
          </div>
          ${resultHTML}
        </div>
        <div class="modal-foot">
          <button class="btn btn-secondary" id="key-test-close-2">关闭</button>
          <button class="btn btn-primary" id="key-test-run" ${t.running ? "disabled" : ""}>
            ${icon("radar")} ${t.running ? "探测中…" : "发送探测"}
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
              <label>API 端点（OpenAI 兼容）</label>
              <select class="select" id="import-endpoint">${epOpts || `<option value="">请先添加端点</option>`}</select>
            </div>
            <div class="field">
              <label>调度优先级（0–1000，越大越优先）</label>
              <input class="input" id="import-priority" type="number" min="0" max="1000" value="100" />
            </div>
          </div>
          <div class="field" style="margin-bottom:12px">
            <label>可选 Label</label>
            <input class="input" id="import-label" placeholder="例如 batch-nvidia-2026" />
          </div>
          <div class="field">
            <label>API Keys</label>
            <textarea class="textarea" id="import-keys" placeholder="nvapi-xxxxxxxx&#10;sk-xxxxxxxx&#10;..."></textarea>
          </div>
          <div class="toolbar" style="margin-top:14px">
            <button class="btn btn-primary" id="btn-import">${icon("import")} 导入到池</button>
            <span class="muted" id="import-count" style="font-family:var(--font-mono);font-size:12px"></span>
          </div>
        </div>
      </div>
      <div class="panel">
        <div class="panel-head"><div class="panel-title">说明</div></div>
        <div class="panel-body">
          <ul class="help-list">
            <li>端点可选系统预置（NVIDIA）或在「API 端点」页自定义。</li>
            <li>仅支持 <strong>OpenAI 兼容</strong> 上游（chat/completions、models 等）。</li>
            <li>同一批 Key 共用端点与优先级；导入后可在 Key列表 单条修改优先级。</li>
            <li>优先级高的 Key 优先被调度；同优先级内轮询。</li>
            <li>重复 Key 自动跳过，不覆盖已有状态。</li>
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
              ? `<span class="muted" style="font-size:11px">系统预置</span>`
              : `<button class="icon-btn danger" data-ep-del="${e.id}" title="删除">${icon("trash")}</button>`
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
            <div class="panel-title">已配置端点</div>
            <div class="panel-sub">Key 导入时绑定 · 探测与代理按 Key 端点转发</div>
          </div>
        </div>
        <div class="table-wrap" style="max-height:none;min-height:0">
          <table class="keys">
            <thead>
              <tr><th>ID</th><th>名称</th><th>Base URL</th><th>启用</th><th></th></tr>
            </thead>
            <tbody>${rows || `<tr><td colspan="5" class="empty">暂无端点</td></tr>`}</tbody>
          </table>
        </div>
      </div>
      <div class="panel">
        <div class="panel-head">
          <div class="panel-title">添加自定义端点</div>
        </div>
        <div class="panel-body">
          <div class="field" style="margin-bottom:12px">
            <label>名称</label>
            <input class="input" id="ep-name" placeholder="例如 OpenAI / 自建网关" />
          </div>
          <div class="field" style="margin-bottom:12px">
            <label>Base URL（OpenAI 兼容，含 /v1）</label>
            <input class="input mono" id="ep-url" placeholder="https://api.openai.com/v1" />
          </div>
          <button class="btn btn-primary" id="btn-ep-add">添加端点</button>
          <p class="muted" style="margin-top:14px;font-size:12px;line-height:1.5">
            系统预置：<span class="code">https://integrate.api.nvidia.com/v1</span>。自定义端点须为 OpenAI 兼容协议。
          </p>
        </div>
      </div>
    </div>`;
}

function pageModels() {
  const epOpts = [
    `<option value="">全部端点</option>`,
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
      <td><button class="btn btn-ghost btn-sm" data-map-from="${escapeAttr(m.model_id)}" title="以此为上游目标新建映射">映射</button></td>
    </tr>`
    )
    .join("");
  const mapRows = (state.modelMaps || [])
    .map(
      (m) => `<tr>
      <td class="mono">${escapeHtml(m.client_model)}</td>
      <td class="mono">${escapeHtml(m.target_model)}</td>
      <td class="muted">${m.endpoint_id ? escapeHtml(m.endpoint_name || "#" + m.endpoint_id) : "全局"}</td>
      <td><button class="toggle ${m.enabled ? "on" : ""}" data-map-toggle="${m.id}" title="${m.enabled ? "禁用" : "启用"}"></button></td>
      <td class="muted">${escapeHtml(m.note || "—")}</td>
      <td><button class="icon-btn danger" data-map-del="${m.id}" title="删除">${icon("trash")}</button></td>
    </tr>`
    )
    .join("");
  const epMapOpts = [
    `<option value="0">全局（所有端点）</option>`,
    ...state.endpoints.map((e) => `<option value="${e.id}">${escapeHtml(e.name)}</option>`),
  ].join("");
  const discoveredTargets = [...new Set((state.discoveredModels || []).map((m) => m.model_id).filter(Boolean))].sort();
  const targetDatalist = discoveredTargets.map((id) => `<option value="${escapeAttr(id)}"></option>`).join("");
  return `
    <div class="settings-grid">
      <div class="panel" style="grid-column:1/-1">
        <div class="panel-head">
          <div>
            <div class="panel-title">上游模型探测</div>
            <div class="panel-sub">对端点发 GET /models 拉取支持的模型列表并缓存 · 共 ${fmtNum(models.length)} 条显示</div>
          </div>
          <div class="toolbar">
            <select class="select input-sm" id="models-ep-filter" style="width:auto">${epOpts}</select>
            <input class="input input-sm" id="models-q" placeholder="筛选 model id" value="${escapeAttr(state.modelsQuery)}" style="width:140px" />
            <button class="btn btn-secondary btn-sm" id="btn-models-refresh">刷新缓存</button>
            <button class="btn btn-primary btn-sm" id="btn-models-discover">${icon("radar")} 探测模型</button>
          </div>
        </div>
        <div class="table-wrap">
          ${
            !models.length
              ? `<div class="empty"><div class="empty-title">暂无模型缓存</div><div class="empty-desc">选择端点后点击「探测模型」，需该端点下有启用中的 Key</div></div>`
              : `<table class="keys">
            <thead><tr><th>Model ID</th><th>Owned By</th><th>端点</th><th>探测时间</th><th></th></tr></thead>
            <tbody>${modelRows}</tbody>
          </table>`
          }
        </div>
      </div>
      <div class="panel" style="grid-column:1/-1">
        <div class="panel-head">
          <div>
            <div class="panel-title">模型映射</div>
            <div class="panel-sub">客户端请求中的 model 在转发前改写为上游真实 model · 端点规则优先于全局</div>
          </div>
        </div>
        <div class="panel-body">
          <div class="settings-grid" style="margin-bottom:14px">
            <div class="field">
              <label>客户端 Model</label>
              <input class="input mono" id="map-client" placeholder="例如 gpt-4o / claude-3 / *（兜底）" />
            </div>
            <div class="field">
              <label>上游 Target Model</label>
              <input class="input mono" id="map-target" list="map-target-list" placeholder="例如 meta/llama-3.1-8b-instruct" />
              <datalist id="map-target-list">${targetDatalist}</datalist>
            </div>
            <div class="field">
              <label>作用范围</label>
              <select class="select" id="map-endpoint">${epMapOpts}</select>
            </div>
            <div class="field">
              <label>备注（可选）</label>
              <input class="input" id="map-note" placeholder="说明用途" />
            </div>
          </div>
          <button class="btn btn-primary" id="btn-map-add">添加映射</button>
          <details style="margin-top:14px">
            <summary class="muted" style="cursor:pointer;font-size:13px">批量导入映射（CSV）</summary>
            <div class="field" style="margin-top:10px">
              <label>client_model,target_model[,endpoint_id][,note] 每行一条（client_model 可用 * 兜底）</label>
              <textarea class="input mono" id="map-import-text" rows="4" placeholder="gpt-4o,meta/llama-3.1-8b-instruct,0,global alias&#10;*,meta/llama-3.1-8b-instruct,0,default fallback"></textarea>
            </div>
            <button class="btn btn-secondary btn-sm" id="btn-map-import" style="margin-top:8px">批量导入</button>
          </details>
          <p class="muted" style="margin-top:10px;font-size:12px;line-height:1.5">
            解析顺序：端点精确 → 全局精确 → 端点 <span class="code">*</span> → 全局 <span class="code">*</span> → 原样转发。
            <span class="code">*</span> 为全量兜底（不是前缀通配），不会出现在 <span class="code">GET /v1/models</span>。
            请求日志记录客户端原始 model 与 mapped_model；调度日志在改写时标注 <span class="code">model A → B</span>。
          </p>
        </div>
        <div class="table-wrap" style="max-height:none">
          ${
            !state.modelMaps?.length
              ? `<div class="empty"><div class="empty-title">暂无映射</div></div>`
              : `<table class="keys">
            <thead><tr><th>客户端</th><th>上游目标</th><th>范围</th><th>启用</th><th>备注</th><th></th></tr></thead>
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
  const en = lang === "en";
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
          <div class="chat-empty-title">${en ? "Try the gateway live" : "在线试聊"}</div>
          <div class="chat-empty-sub">${
            en
              ? "Gateway mode uses a client access key through full /v1 scheduling. Upstream mode pins one pool key."
              : "「网关」模式用访问密钥走完整 /v1 调度；「单 Key」模式固定一把上游池 Key。"
          }</div>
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
              <div class="chat-role">${role === "assistant" ? (en ? "Assistant" : "助手") : role === "system" ? "System" : en ? "You" : "你"}</div>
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
            <div class="panel-title">${en ? "Session" : "会话配置"}</div>
            <div class="panel-sub">${en ? "Same path as real /v1 clients in gateway mode" : "网关模式与真实客户端调用路径一致"}</div>
          </div>
        </div>
        <div class="panel-body chat-config-body">
          <label class="field">
            <span>${en ? "Mode" : "模式"}</span>
            <select class="select" id="chat-mode">
              <option value="gateway" ${isGateway ? "selected" : ""}>${en ? "Gateway (access key)" : "网关（访问密钥）"}</option>
              <option value="upstream" ${!isGateway ? "selected" : ""}>${en ? "Upstream pool key" : "单上游 Key"}</option>
            </select>
          </label>
          <label class="field" id="chat-ak-field" style="${isGateway ? "" : "display:none"}">
            <span>${en ? "Access key" : "访问密钥"}</span>
            <select class="select" id="chat-access-key">
              <option value="0">${en ? "— select —" : "— 选择 —"}</option>
              ${akOpts || `<option value="0" disabled>${en ? "No access keys" : "暂无访问密钥"}</option>`}
            </select>
          </label>
          <label class="field" id="chat-uk-field" style="${isGateway ? "display:none" : ""}">
            <span>${en ? "Upstream key" : "上游 Key"}</span>
            <select class="select" id="chat-upstream-key">
              <option value="0">${en ? "— select —" : "— 选择 —"}</option>
              ${ukOpts || `<option value="0" disabled>${en ? "Load keys… open Keys page once if empty" : "列表为空时可先打开 Key 列表刷新"}</option>`}
            </select>
          </label>
          <label class="field">
            <span>${en ? "Model" : "模型"}</span>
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
            <span>${en ? "Stream (SSE)" : "流式输出"} ${isGateway ? "" : en ? "— gateway only" : "— 仅网关模式"}</span>
          </label>
          <label class="field">
            <span>${en ? "System prompt (optional)" : "System（可选）"}</span>
            <textarea class="textarea" id="chat-system" rows="3" placeholder="You are a helpful assistant.">${escapeHtml(c.system || "")}</textarea>
          </label>
          <div class="chat-config-actions">
            <button class="btn btn-secondary btn-sm" id="chat-clear" ${c.running ? "disabled" : ""}>${en ? "Clear chat" : "清空会话"}</button>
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
            <div class="panel-title">${en ? "Conversation" : "对话"}</div>
            <div class="panel-sub">${c.messages.filter((m) => m.role !== "system").length} ${en ? "messages" : "条消息"}${c.running ? (en ? " · generating…" : " · 生成中…") : ""}</div>
          </div>
        </div>
        <div class="chat-messages" id="chat-messages">${msgHTML}</div>
        <div class="chat-composer">
          <textarea class="textarea" id="chat-input" rows="3" placeholder="${en ? "Message… (Enter send, Shift+Enter newline)" : "输入消息… Enter 发送，Shift+Enter 换行"}" ${c.running ? "disabled" : ""}>${escapeHtml(c.input || "")}</textarea>
          <div class="chat-composer-actions">
            ${
              c.running
                ? `<button class="btn btn-danger btn-sm" id="chat-stop">${en ? "Stop" : "停止"}</button>`
                : `<button class="btn btn-primary" id="chat-send">${icon("play")} ${en ? "Send" : "发送"}</button>`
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
    { v: "5m", label: "5 分钟" },
    { v: "10m", label: "10 分钟" },
    { v: "15m", label: "15 分钟" },
    { v: "30m", label: "30 分钟" },
    { v: "1h", label: "1 小时" },
    { v: "2h", label: "2 小时" },
    { v: "6h", label: "6 小时" },
    { v: "12h", label: "12 小时" },
    { v: "24h", label: "24 小时" },
    { v: "7d", label: "7 天" },
    { v: "30d", label: "30 天" },
    { v: "365d", label: "365 天" },
  ];
  const known = presets.some((p) => p.v === current);
  const longHint =
    (() => {
      const re = /(\d+(?:\.\d+)?)(d|h|m|s)/gi;
      let ms = 0;
      let m;
      const str = String(current);
      while ((m = re.exec(str))) {
        const n = Number(m[1]);
        const u = m[2].toLowerCase();
        if (u === "d") ms += n * 86400000;
        else if (u === "h") ms += n * 3600000;
        else if (u === "m") ms += n * 60000;
        else if (u === "s") ms += n * 1000;
      }
      return ms >= 7 * 86400000;
    })();
  const smartOn = s.probe_smart !== false && s.probe_smart !== 0;
  return `
    <div class="panel">
      <div class="panel-head">
        <div>
          <div class="panel-title">Key 探测</div>
          <div class="panel-sub">对各 Key 发最小 chat/completions（max_tokens=1）校验鉴权；不用 /models（NVIDIA 对坏 Key 也返回 200）</div>
        </div>
      </div>
      <div class="panel-body">
        <div class="setting-row">
          <div>
            <div class="setting-title">定时探测</div>
            <div class="setting-desc">按下方频率自动扫描启用中的 Key（智能模式可跳过近期 valid）</div>
          </div>
          <button class="toggle ${s.probe_enabled ? "on" : ""}" id="tog-probe"></button>
        </div>
        <div class="setting-row">
          <div>
            <div class="setting-title">智能探测</div>
            <div class="setting-desc">定时任务优先问题 Key；近期 valid 可跳过以省配额。手动「立即全量」仍扫全部</div>
          </div>
          <button class="toggle ${smartOn ? "on" : ""}" id="tog-probe-smart"></button>
        </div>
        <div class="setting-row setting-row-stack">
          <div>
            <div class="setting-title">探测频率</div>
            <div class="setting-desc">当前 <span class="code">${escapeHtml(current)}</span> · 范围 1m–365d${
              longHint
                ? ` · <span style="color:var(--warn,#e6a23c)">间隔 ≥7 天时失效 Key 可能长期留在池中</span>`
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
              <input class="input input-sm" id="interval-custom" style="width:120px" placeholder="如 45m / 7d" value="${known ? "" : escapeAttr(current)}" />
              <button class="btn btn-secondary btn-sm" id="btn-interval-custom">应用自定义</button>
            </div>
          </div>
        </div>
        <div class="setting-row">
          <div>
            <div class="setting-title">自动禁用失效 Key</div>
            <div class="setting-desc">invalid / exhausted 时自动 enabled=false</div>
          </div>
          <button class="toggle ${s.probe_auto_disable ? "on" : ""}" id="tog-auto-disable"></button>
        </div>
        <div class="setting-row">
          <div>
            <div class="setting-title">立即全量探测</div>
            <div class="setting-desc">并发探测所有启用 Key</div>
          </div>
          <button class="btn btn-primary" id="btn-probe-all" ${s.probe_running ? "disabled" : ""}>
            ${icon("radar")} ${s.probe_running ? "探测中…" : "开始探测"}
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
          <div class="panel-title">${lang === "en" ? "Keys" : "密钥"}</div>
          <div class="panel-sub">${lang === "en"
            ? "Client access keys (/v1) and admin login token. Upstream provider keys stay under Key list."
            : "管理「访问密钥」（客户端 /v1）与「管理密钥」（登录控制台）。上游厂商 Key 仍在 Key 列表。"}</div>
        </div>
      </div>
      <div class="panel-body" style="padding-bottom:8px">
        <div class="seg" id="keys-tab">
          <button type="button" data-keys-tab="access" class="${tab === "access" ? "active" : ""}">${lang === "en" ? "Access keys" : "访问密钥"} · ${fmtNum(state.accessTotal)}</button>
          <button type="button" data-keys-tab="admin" class="${tab === "admin" ? "active" : ""}">${lang === "en" ? "Admin token" : "管理密钥"}</button>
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
        ? `<div class="mono" style="word-break:break-all;font-size:12px;max-width:260px">${escapeHtml(revealed.key)}</div>`
        : `<span class="mono">${escapeHtml(k.key_prefix)}…</span>`;
      const rpm = k.rate_limit_per_min ?? 0;
      return `<tr>
      <td class="mono">#${k.id}</td>
      <td>${secretCell}</td>
      <td>${escapeHtml(k.label || "—")}</td>
      <td class="mono" title="${lang === "en" ? "RPM · 0=unlimited" : "每分钟上限 · 0=不限"}">
        <input class="input input-sm mono" data-ak-rpm="${k.id}" type="number" min="0" max="1000000" value="${rpm}" style="width:68px" />
      </td>
      <td><button class="toggle ${k.enabled ? "on" : ""}" data-ak-toggle="${k.id}" title="enable/disable"></button></td>
      <td class="mono muted">${fmtTime(k.last_used_at)}</td>
      <td>
        <div class="toolbar" style="gap:4px;justify-content:flex-end">
          <button class="btn btn-ghost btn-sm" data-ak-reveal="${k.id}">${isOpen ? (lang === "en" ? "Hide" : "隐藏") : lang === "en" ? "Show" : "查看"}</button>
          <button class="btn btn-secondary btn-sm" data-ak-copy="${k.id}">${lang === "en" ? "Copy" : "复制"}</button>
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
        <div class="setting-title">${lang === "en" ? "New access key" : "新访问密钥"}</div>
        <div class="mono key-banner-secret">${escapeHtml(created.key)}</div>
        <div class="toolbar" style="margin-top:10px">
          <button class="btn btn-primary btn-sm" id="btn-ak-copy">${lang === "en" ? "Copy" : "复制"}</button>
          <button class="btn btn-ghost btn-sm" id="btn-ak-dismiss">${lang === "en" ? "Dismiss" : "关闭"}</button>
        </div>
      </div>` : ""}
      <div class="toolbar" style="margin-bottom:10px;flex-wrap:wrap;gap:8px">
        <input class="input input-sm" id="ak-label" placeholder="${lang === "en" ? "Label" : "备注"}" style="width:120px" />
        <input class="input input-sm mono" id="ak-custom" placeholder="${lang === "en" ? "Custom secret (optional)" : "自定义（可选）"}" style="min-width:160px;flex:1" />
        <button class="btn btn-primary btn-sm" id="btn-ak-create">${lang === "en" ? "Create" : "创建"}</button>
      </div>
      <p class="muted" style="font-size:12px;line-height:1.5;margin:0 0 10px">
        ${lang === "en"
          ? `<span class="code">Authorization: Bearer &lt;key&gt;</span> → <span class="code">/v1</span>`
          : `<span class="code">Authorization: Bearer &lt;key&gt;</span> 调用 <span class="code">/v1</span>`}
      </p>
    </div>
    <div class="table-wrap" style="max-height:360px;min-height:0;border-top:1px solid var(--line)">
      ${
        !state.accessKeys?.length
          ? `<div class="empty"><div class="empty-title">${lang === "en" ? "No access keys" : "暂无访问密钥"}</div>
            <div class="empty-desc">${lang === "en" ? "Created on first run." : "首次启动会自动生成。"}</div></div>`
          : `<table class="keys">
        <thead><tr>
          <th>ID</th><th>${lang === "en" ? "Secret" : "密钥"}</th><th>${lang === "en" ? "Label" : "备注"}</th>
          <th>RPM</th><th>${lang === "en" ? "On" : "启用"}</th>
          <th>${lang === "en" ? "Used" : "最近使用"}</th><th></th>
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
        <div class="setting-title">${lang === "en" ? "Admin token rotated — save now" : "管理密钥已轮换 — 请立即保存"}</div>
        <div class="mono key-banner-secret">${escapeHtml(rotated)}</div>
        <div class="toolbar" style="margin-top:10px">
          <button class="btn btn-primary btn-sm" id="btn-admin-copy-rot">${lang === "en" ? "Copy" : "复制"}</button>
          <button class="btn btn-ghost btn-sm" id="btn-admin-dismiss-rot">${lang === "en" ? "Dismiss" : "关闭"}</button>
        </div>
      </div>` : ""}
      <div class="setting-row" style="align-items:flex-start">
        <div style="flex:1;min-width:0">
          <div class="setting-title">${lang === "en" ? "Admin login token" : "管理密钥"}</div>
          <div class="setting-desc">${lang === "en"
            ? "Used to open this console and call /admin/api. Prefix sk-admin-… · Rotating invalidates old sessions."
            : "用于登录本控制台与调用 /admin/api。前缀 sk-admin-… · 轮换后旧会话立即失效。"}</div>
          <div class="mono" style="margin-top:12px;padding:12px 14px;background:var(--bg-0);border-radius:8px;border:1px solid var(--line);word-break:break-all;font-size:13px;line-height:1.5">
            ${show ? escapeHtml(show) : `<span class="muted">${lang === "en" ? "Hidden — click Show" : "已隐藏 — 点击查看"}</span>`}
          </div>
        </div>
      </div>
      <div class="toolbar" style="margin-top:14px;flex-wrap:wrap;gap:8px">
        <button class="btn btn-secondary btn-sm" id="btn-admin-reveal">${show && !rotated ? (lang === "en" ? "Hide" : "隐藏") : lang === "en" ? "Show" : "查看"}</button>
        <button class="btn btn-primary btn-sm" id="btn-admin-copy">${lang === "en" ? "Copy" : "复制"}</button>
        <button class="btn btn-ghost btn-sm" id="btn-admin-rotate" style="color:var(--warn)">${lang === "en" ? "Rotate" : "轮换"}</button>
      </div>
      <p class="muted" style="font-size:12px;line-height:1.55;margin:14px 0 0">
        ${lang === "en"
          ? "Also stored in <span class=\"code\">data/credentials.txt</span> on first run. After rotate, update localStorage login yourself (auto-updated in this browser)."
          : "首次启动写入 <span class=\"code\">data/credentials.txt</span>。轮换后本浏览器会话会自动更新；其他设备需重新登录。"}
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
  const lastAt = s.log_cleanup_last_at ? fmtTime(s.log_cleanup_last_at) : "尚未执行";
  const intervalPresets = [
    { v: "15m", label: "15 分钟" },
    { v: "30m", label: "30 分钟" },
    { v: "1h", label: "1 小时" },
    { v: "6h", label: "6 小时" },
    { v: "12h", label: "12 小时" },
    { v: "24h", label: "24 小时" },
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
            <div class="panel-title">日志自动清理</div>
            <div class="panel-sub">限制 request_logs / schedule_logs 行数，避免 SQLite 无限膨胀</div>
          </div>
        </div>
        <div class="panel-body">
          <div class="setting-row">
            <div>
              <div class="setting-title">启用自动清理</div>
              <div class="setting-desc">按间隔删除超出保留条数的旧日志（默认开启）</div>
            </div>
            <button class="toggle ${cleanupOn ? "on" : ""}" id="tog-log-cleanup"></button>
          </div>
          <div class="setting-row setting-row-stack">
            <div>
              <div class="setting-title">清理间隔</div>
              <div class="setting-desc">当前 <span class="code">${escapeHtml(interval)}</span> · 启动约 30s 后也会跑一次</div>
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
              <div class="setting-title">保留条数</div>
              <div class="setting-desc">请求日志 / 调度日志 · 当前 <span class="code">${fmtNum(keepReq)}</span> / <span class="code">${fmtNum(keepSched)}</span></div>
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
                <input class="input input-sm" id="keep-req-custom" type="number" min="100" max="1000000" style="width:110px" placeholder="请求条数" value="${keepPresets.some((p) => p.req === keepReq && p.sched === keepSched) ? "" : keepReq}" />
                <input class="input input-sm" id="keep-sched-custom" type="number" min="100" max="3000000" style="width:110px" placeholder="调度条数" value="${keepPresets.some((p) => p.req === keepReq && p.sched === keepSched) ? "" : keepSched}" />
                <button class="btn btn-secondary btn-sm" id="btn-keep-custom">应用</button>
              </div>
            </div>
          </div>
          <div class="setting-row">
            <div>
              <div class="setting-title">当前库存</div>
              <div class="setting-desc mono">请求 ${fmtNum(reqCount)} · 调度 ${fmtNum(schedCount)} · 上次清理 ${escapeHtml(lastAt)}</div>
            </div>
            <button class="btn btn-primary btn-sm" id="btn-log-cleanup-now" ${s.log_cleanup_running ? "disabled" : ""}>
              ${s.log_cleanup_running ? "清理中…" : "立即清理"}
            </button>
          </div>
        </div>
      </div>
      <div class="panel">
        <div class="panel-head"><div class="panel-title">运行时</div></div>
        <div class="panel-body">
          <div class="setting-row"><div><div class="setting-title">默认上游（环境变量）</div><div class="setting-desc mono">${escapeHtml(c.upstream || "—")}</div></div></div>
          <div class="setting-row"><div><div class="setting-title">监听</div><div class="setting-desc mono">${escapeHtml(c.listen || "—")}</div></div></div>
          <div class="setting-row"><div><div class="setting-title">单请求最大换 Key 次数</div><div class="setting-desc mono">${c.retry_max_key_switches ?? "—"}</div></div></div>
          <div class="setting-row"><div><div class="setting-title">限流冷却</div><div class="setting-desc mono">${escapeHtml(c.rate_limit_cooldown || "—")}</div></div></div>
          <div class="setting-row"><div><div class="setting-title">Key 加密 at rest</div><div class="setting-desc mono">${c.key_encryption ? "on" : "off"}</div></div></div>
          <div class="setting-row"><div><div class="setting-title">异步日志</div><div class="setting-desc mono">${c.async_logs ? "on" : "off"}</div></div></div>
          <div class="setting-row"><div><div class="setting-title">Metrics /v1 限流</div><div class="setting-desc mono">${c.metrics_enabled ? "metrics on" : "metrics off"} · ${c.gateway_rate_limit || 0}/min</div></div></div>
          <div class="setting-row"><div><div class="setting-title">CORS / 私有端点</div><div class="setting-desc mono">${c.cors_configured ? "CORS set" : "CORS off"} · private ${c.allow_private_endpoints ? "allow" : "block"}</div></div></div>
          <div class="setting-row"><div><div class="setting-title">客户端访问密钥</div><div class="setting-desc mono">${fmtNum(c.access_keys_count ?? 0)} 条 · 在「总览」页管理</div></div></div>
          ${c.credentials_file ? `<div class="setting-row"><div><div class="setting-title">首次凭证文件</div><div class="setting-desc mono">${escapeHtml(c.credentials_file)}</div></div></div>` : ""}
        </div>
      </div>
      <div class="panel">
        <div class="panel-head"><div class="panel-title">环境变量</div></div>
        <div class="panel-body">
          <ul class="help-list">
            <li><span class="code">ADMIN_TOKEN</span> / <span class="code">GATEWAY_TOKEN</span> 留空则首次自动生成（禁止 change-me-*）</li>
            <li><span class="code">KEY_ENCRYPTION_SECRET</span> 落盘 AES-GCM；留空则首次自动生成（data/key_encryption.secret）</li>
            <li><span class="code">CORS_ORIGINS</span> 空=关闭 · *=全部 · 逗号白名单</li>
            <li><span class="code">ALLOW_PRIVATE_ENDPOINTS</span> 自定义端点 SSRF 放行</li>
            <li><span class="code">GATEWAY_RATE_LIMIT_PER_MIN</span> 网关 per-IP 限流</li>
            <li><span class="code">METRICS_ENABLED</span> · <span class="code">ASYNC_LOGS</span></li>
            <li><span class="code">LOG_CLEANUP_*</span> / <span class="code">PROBE_*</span></li>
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
        <p class="about-lead">多端点、带优先级的 API Key 中转站。默认对接 NVIDIA Integrate API，也可接入任意 OpenAI 兼容上游。对客户端只暴露一个稳定入口，内部自动选 Key、换 Key、记日志。</p>
        <div class="about-actions">
          ${githubLink("btn btn-secondary btn-sm github-link-about", "GitHub 仓库")}
          <span class="muted mono" style="font-size:12px">${escapeHtml(GITHUB_URL.replace("https://", ""))}</span>
        </div>
      </div>
    </div>
    <div class="settings-grid">
      <div class="panel">
        <div class="panel-head"><div class="panel-title">核心能力</div></div>
        <div class="panel-body">
          <ul class="help-list">
            <li><strong>OpenAI 兼容代理</strong>：/v1/* 转发，支持流式 SSE。</li>
            <li><strong>多 API 端点</strong>：系统预置 NVIDIA，可自定义任意 OpenAI 兼容 base URL。</li>
            <li><strong>Key 绑定端点</strong>：导入时选择端点；探测与调度按 Key 所属端点访问。</li>
            <li><strong>调度优先级</strong>：0–1000，数值越大越优先；同优先级内轮询。</li>
            <li><strong>自动切换</strong>：限流 / 失效 / 额度用尽时换 Key 重试。</li>
            <li><strong>探测</strong>：定时/手动校验，可自动禁用失效 Key。</li>
            <li><strong>请求日志 + 调度日志</strong>：完整追溯每次选 Key 与上游结果。</li>
            <li><strong>日志自动清理</strong>：可配置保留条数与间隔，防止数据库无限膨胀。</li>
            <li><strong>模型探测 + 映射</strong>：拉取上游 /models；客户端 model 可改写为上游 id。</li>
          </ul>
        </div>
      </div>
      <div class="panel">
        <div class="panel-head"><div class="panel-title">推荐工作流</div></div>
        <div class="panel-body">
          <ul class="help-list">
            <li>在「API 端点」确认或添加上游 base URL。</li>
            <li>「导入」粘贴 Key，选择端点与优先级。</li>
            <li>「探测」验证有效性，必要时开启自动禁用。</li>
            <li>客户端使用「总览」中的访问密钥 + <span class="code">/v1</span> 调用（不是 Key列表里的上游 Key）。</li>
            <li>出问题看「日志」。</li>
          </ul>
          <pre class="textarea about-code" style="min-height:auto;margin-top:12px;white-space:pre-wrap">from openai import OpenAI
client = OpenAI(
    base_url="http://127.0.0.1:8080/v1",
    api_key="sk-gw-…",  # 访问密钥，见「总览」页
)</pre>
        </div>
      </div>
      <div class="panel">
        <div class="panel-head"><div class="panel-title">调度规则</div></div>
        <div class="panel-body">
          <ul class="help-list">
            <li>仅选 enabled、端点 enabled、未冷却、非 invalid/exhausted 的 Key。</li>
            <li>排序：优先级 DESC → 状态健康度 → 成功率 → 轮询。</li>
            <li>单请求最多换 Key 次数由 <span class="code">RETRY_MAX_KEY_SWITCHES</span> 控制（默认 5）。</li>
            <li>流式一旦写出响应头，不再中途换 Key。</li>
          </ul>
        </div>
      </div>
      <div class="panel">
        <div class="panel-head"><div class="panel-title">安全边界</div></div>
        <div class="panel-body">
          <ul class="help-list">
            <li>Key 明文存本地 SQLite，限制 <span class="code">data/</span> 权限。</li>
            <li>列表与日志只展示 Key 前缀。</li>
            <li>生产务必修改默认 Token；建议内网或 TLS。</li>
            <li>自定义端点须为可信 OpenAI 兼容服务。</li>
          </ul>
        </div>
      </div>
    </div>`;
}

/* ── Render ── */

async function render() {
  if (!state.token) {
    renderLogin();
    return;
  }
  // load page-specific data
  try {
    if (state.page === "keys") {
      await loadKeys();
      // models list for probe dropdown (cache ok if empty)
      if (!state.discoveredModels?.length || !state.modelMaps) {
        try {
          await loadModelsPage();
        } catch (_) {
          /* optional */
        }
      }
    }
    if (state.page === "import" || state.page === "endpoints" || state.page === "keys" || state.page === "models" || state.page === "chat") await loadEndpoints();
    if (state.page === "logs" || state.page === "reqlogs" || state.page === "schedlogs") {
      if (state.logTab === "schedule" || state.page === "schedlogs") await loadSchedLogs();
      else await loadReqLogs();
    }
    if (state.page === "models" || state.page === "chat") await loadModelsPage();
    if (state.page === "dashboard" || state.page === "chat") await loadAccessKeys();
    if (state.page === "chat") {
      // upstream mode needs pool keys; keep list fresh without resetting chat state
      if (state.chat?.mode === "upstream" || !(state.keys || []).length) {
        try {
          await loadKeys();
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
      state.settings = await api("/admin/api/settings");
    }
  } catch (err) {
    if (err.status === 401) {
      state.token = "";
      localStorage.removeItem(TOKEN_KEY);
      renderLogin();
      return;
    }
    toast(err.message, "err");
  }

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
  $("#app").innerHTML = shell(titles[state.page] || "控制台", bodies[state.page]());
  bindShell();
  bindPage();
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
          toast(lang === "en" ? "Empty token" : "密钥为空", "err");
          return;
        }
        await navigator.clipboard.writeText(key);
        toast(lang === "en" ? "Copied" : "已复制");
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
        toast(lang === "en" ? "Copied" : "已复制");
      } catch {
        toast(key);
      }
    });
    $("#btn-admin-dismiss-rot")?.addEventListener("click", () => {
      state.rotatedAdminToken = null;
      render();
    });
    $("#btn-admin-rotate")?.addEventListener("click", async () => {
      const msg =
        lang === "en"
          ? "Rotate admin token? Current sessions (this browser will auto-update) and old logins will stop working."
          : "确认轮换管理密钥？旧密钥立即失效；本浏览器会自动更新登录态，其他设备需重新登录。";
      if (!confirm(msg)) return;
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
        toast(lang === "en" ? "Admin token rotated" : "管理密钥已轮换");
        render();
      } catch (err) {
        toast(err.message, "err");
      }
    });
    $("#btn-ak-create")?.addEventListener("click", async () => {
      const label = ($("#ak-label")?.value || "").trim();
      const key = ($("#ak-custom")?.value || "").trim();
      try {
        const ak = await api("/admin/api/access-keys", {
          method: "POST",
          body: JSON.stringify({ label, key: key || undefined }),
        });
        state.lastCreatedAccessKey = ak;
        toast(lang === "en" ? "Access key created" : "访问密钥已创建");
        await loadAccessKeys();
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
        toast(lang === "en" ? "Copied" : "已复制");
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
          toast(lang === "en" ? "Copied" : "已复制");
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
          toast(lang === "en" ? `RPM set to ${rpm || "unlimited"}` : `RPM 已设为 ${rpm || "不限"}`);
          await loadAccessKeys();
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
          await loadAccessKeys();
          render();
        } catch (err) {
          toast(err.message, "err");
        }
      });
    });
    document.querySelectorAll("[data-ak-del]").forEach((btn) => {
      btn.addEventListener("click", async () => {
        if (!confirm(lang === "en" ? "Delete this access key?" : "删除该访问密钥？")) return;
        try {
          const delId = Number(btn.dataset.akDel);
          await api(`/admin/api/access-keys/${btn.dataset.akDel}`, { method: "DELETE" });
          if (state.revealedAccessKey?.id === delId) state.revealedAccessKey = null;
          toast(lang === "en" ? "Deleted" : "已删除");
          await loadAccessKeys();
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
    let t;
    $("#key-q")?.addEventListener("input", (e) => {
      clearTimeout(t);
      t = setTimeout(() => {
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
        const v = prompt("设置优先级 (0-1000，越大越优先)", String(k?.priority ?? 100));
        if (v == null) return;
        const p = parseInt(v, 10);
        if (Number.isNaN(p)) {
          toast("无效数字", "err");
          return;
        }
        try {
          await api(`/admin/api/keys/${id}`, {
            method: "PATCH",
            body: JSON.stringify({ priority: p }),
          });
          toast(`优先级已设为 ${p}`);
          render();
        } catch (err) {
          toast(err.message, "err");
        }
      });
    });
    document.querySelectorAll("[data-del]").forEach((btn) => {
      btn.addEventListener("click", async () => {
        if (!confirm("删除该 Key？")) return;
        try {
          await api(`/admin/api/keys/${btn.dataset.del}`, { method: "DELETE" });
          state.selected.delete(Number(btn.dataset.del));
          toast("已删除");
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
          toast("Key 不在当前页", "err");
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
        const t = state.keyTest;
        if (!t || t.running) return;
        const custom = ($("#key-test-model-custom")?.value || "").trim();
        const selected = ($("#key-test-model")?.value || "").trim();
        const model = custom || selected;
        const message = ($("#key-test-message")?.value || "").trim() || "ping";
        const maxTokens = Number($("#key-test-max-tokens")?.value || 64) || 64;
        if (!model) {
          toast("请选择或输入模型", "err");
          return;
        }
        t.model = model;
        t.message = message;
        t.maxTokens = maxTokens;
        t.running = true;
        t.result = null;
        render();
        try {
          const res = await api(`/admin/api/keys/${t.keyId}/test`, {
            method: "POST",
            body: JSON.stringify({
              model,
              message,
              max_tokens: maxTokens,
              update_status: true,
            }),
          });
          state.keyTest = { ...t, running: false, result: res };
          toast(res.ok ? `探测成功 · ${res.latency_ms}ms` : `探测失败 · ${res.status || res.status_code}`, res.ok ? "ok" : "err");
          await loadStats();
          await loadKeys();
          render();
        } catch (err) {
          state.keyTest = { ...t, running: false, result: { ok: false, error_message: err.message, status: "error" } };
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
      count.textContent = n ? `${n} 行待导入` : "";
    };
    ta?.addEventListener("input", updateCount);
    $("#btn-import")?.addEventListener("click", async () => {
      const keys = ta.value;
      const label = $("#import-label").value.trim();
      const endpoint_id = Number($("#import-endpoint").value);
      const priority = parseInt($("#import-priority").value, 10);
      if (!keys.trim()) {
        toast("请粘贴 Key", "err");
        return;
      }
      if (!endpoint_id) {
        toast("请选择端点", "err");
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
        toast(`导入完成：新增 ${res.inserted}，跳过 ${res.skipped}，无效 ${res.invalid} · P${res.priority}`);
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
        toast("请填写 Base URL", "err");
        return;
      }
      try {
        await api("/admin/api/endpoints", {
          method: "POST",
          body: JSON.stringify({ name, base_url }),
        });
        toast("端点已添加");
        await loadEndpoints();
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
        if (!confirm("删除该端点？需先清空绑定 Key。")) return;
        try {
          await api(`/admin/api/endpoints/${btn.dataset.epDel}`, { method: "DELETE" });
          toast("已删除");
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
        await loadModelsPage();
        render();
        toast("已刷新");
      } catch (err) {
        toast(err.message, "err");
      }
    });
    $("#btn-models-discover")?.addEventListener("click", async () => {
      try {
        toast("正在探测上游模型…");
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
        toast(errs.length ? `完成 ${ok}/${total} · ${errs[0]}` : `探测完成 ${ok}/${total} 端点`, errs.length ? "err" : "ok");
        await loadModelsPage();
        render();
      } catch (err) {
        toast(err.message, "err");
      }
    });
    document.querySelectorAll("[data-map-from]").forEach((btn) => {
      btn.addEventListener("click", () => {
        const t = $("#map-target");
        if (t) t.value = btn.dataset.mapFrom || "";
        const c = $("#map-client");
        if (c && !c.value) c.focus();
        toast("已填入上游目标，请填写客户端 model");
      });
    });
    $("#btn-map-add")?.addEventListener("click", async () => {
      const client_model = ($("#map-client")?.value || "").trim();
      const target_model = ($("#map-target")?.value || "").trim();
      const endpoint_id = Number($("#map-endpoint")?.value || 0);
      const note = ($("#map-note")?.value || "").trim();
      if (!client_model || !target_model) {
        toast("请填写客户端与上游 model", "err");
        return;
      }
      try {
        await api("/admin/api/model-maps", {
          method: "POST",
          body: JSON.stringify({ client_model, target_model, endpoint_id, note }),
        });
        toast("映射已添加");
        await loadModelsPage();
        render();
      } catch (err) {
        toast(err.message, "err");
      }
    });
    $("#btn-map-import")?.addEventListener("click", async () => {
      const text = ($("#map-import-text")?.value || "").trim();
      if (!text) {
        toast("请粘贴 CSV 行", "err");
        return;
      }
      try {
        const res = await api("/admin/api/model-maps/import", {
          method: "POST",
          body: JSON.stringify({ text }),
        });
        toast(`导入完成：新增 ${res.inserted || 0} · 更新 ${res.updated || 0} · 无效 ${res.invalid || 0}`);
        await loadModelsPage();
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
          await loadModelsPage();
          render();
        } catch (err) {
          toast(err.message, "err");
        }
      });
    });
    document.querySelectorAll("[data-map-del]").forEach((btn) => {
      btn.addEventListener("click", async () => {
        if (!confirm("删除该映射？")) return;
        try {
          await api(`/admin/api/model-maps/${btn.dataset.mapDel}`, { method: "DELETE" });
          toast("已删除");
          await loadModelsPage();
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
          await loadKeys();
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
        toast(lang === "en" ? "Enter a message" : "请输入消息", "err");
        return;
      }
      if (!c.model) {
        toast(lang === "en" ? "Select a model" : "请选择模型", "err");
        return;
      }
      if (c.mode === "gateway" && !c.accessKeyId) {
        toast(lang === "en" ? "Select an access key" : "请选择访问密钥", "err");
        return;
      }
      if (c.mode === "upstream" && !c.upstreamKeyId) {
        toast(lang === "en" ? "Select an upstream key" : "请选择上游 Key", "err");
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
                          `${c.messages.filter((m) => m.role !== "system").length} ${lang === "en" ? "messages" : "条消息"}` +
                          (lang === "en" ? " · generating…" : " · 生成中…");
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
              content: content || (lang === "en" ? "(empty response)" : "（空响应）"),
              meta,
            });
          }
        }
      } catch (err) {
        if (err.name === "AbortError") {
          toast(lang === "en" ? "Stopped" : "已停止");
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
        toast(next ? "已开启定时探测" : "已关闭定时探测");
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
        toast(next ? "已开启智能探测" : "已关闭智能探测（定时全量）");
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
        toast(next ? "已开启自动禁用" : "已关闭自动禁用");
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
        toast("请输入间隔，例如 45m、2h 或 7d", "err");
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
        toast(next ? "已开启日志自动清理" : "已关闭日志自动清理");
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
          toast(`清理间隔已设为 ${normalizeInterval(state.settings.log_cleanup_interval)}`);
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
          toast(`保留条数：请求 ${fmtNum(state.settings.log_keep_request)} / 调度 ${fmtNum(state.settings.log_keep_schedule)}`);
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
        toast("请求保留条数至少 100", "err");
        return;
      }
      if (!Number.isFinite(sched) || sched < 100) {
        toast("调度保留条数至少 100", "err");
        return;
      }
      try {
        state.settings = await api("/admin/api/settings", {
          method: "PUT",
          body: JSON.stringify({ log_keep_request: req, log_keep_schedule: sched }),
        });
        toast(`保留条数：请求 ${fmtNum(state.settings.log_keep_request)} / 调度 ${fmtNum(state.settings.log_keep_schedule)}`);
        render();
      } catch (err) {
        toast(err.message, "err");
      }
    });
    $("#btn-log-cleanup-now")?.addEventListener("click", async () => {
      try {
        toast("正在清理…");
        const res = await api("/admin/api/logs/cleanup", { method: "POST" });
        const delR = res.request_deleted ?? 0;
        const delS = res.schedule_deleted ?? 0;
        toast(`清理完成：删除请求 ${fmtNum(delR)} · 调度 ${fmtNum(delS)}`);
        state.settings = await api("/admin/api/settings");
        render();
      } catch (err) {
        toast(err.message, "err");
      }
    });
  }
}

async function saveProbeInterval(interval) {
  try {
    state.settings = await api("/admin/api/settings", {
      method: "PUT",
      body: JSON.stringify({ probe_interval: interval }),
    });
    if (state.config) state.config.probe_interval = state.settings.probe_interval;
    toast(`探测频率已设为 ${normalizeInterval(state.settings.probe_interval)}`);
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
      toast(`探测 ${ids.length} 个…`);
      const res = await api("/admin/api/probe", {
        method: "POST",
        body: JSON.stringify({ ids }),
      });
      toast(`完成 valid=${res.valid} invalid=${res.invalid} other=${res.other}`);
    } else {
      if (action === "delete" && !confirm(`删除选中的 ${ids.length} 个 Key？`)) return;
      const res = await api("/admin/api/keys/batch", {
        method: "POST",
        body: JSON.stringify({ action, ids }),
      });
      toast(`已处理 ${res.affected} 条`);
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
    toast("全量探测已开始…");
    const res = await api("/admin/api/probe", {
      method: "POST",
      body: JSON.stringify({ all: true }),
    });
    toast(`探测完成：valid ${res.valid} / invalid ${res.invalid} / other ${res.other}`);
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
    toast("已导出");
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
async function loadEndpoints() {
  const data = await api("/admin/api/endpoints");
  state.endpoints = data.items || [];
}
async function loadAccessKeys() {
  const data = await api("/admin/api/access-keys?limit=100");
  state.accessKeys = data.items || [];
  state.accessTotal = data.total || 0;
}
async function loadModelsPage() {
  const p = new URLSearchParams();
  if (state.modelsEndpointFilter) p.set("endpoint_id", state.modelsEndpointFilter);
  const [models, maps] = await Promise.all([
    api(`/admin/api/models?${p}`),
    api("/admin/api/model-maps"),
  ]);
  state.discoveredModels = models.items || [];
  state.modelMaps = maps.items || [];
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
  state.keys = data.items || [];
  state.total = data.total || 0;
}
async function loadReqLogs() {
  const p = new URLSearchParams();
  p.set("limit", "50");
  p.set("offset", String(state.reqOffset));
  if (state.logFilter.request_id) p.set("request_id", state.logFilter.request_id);
  if (state.logFilter.success) p.set("success", state.logFilter.success);
  const data = await api(`/admin/api/logs/requests?${p}`);
  state.reqLogs = data.items || [];
  state.reqTotal = data.total || 0;
}
async function loadSchedLogs() {
  const p = new URLSearchParams();
  p.set("limit", "50");
  p.set("offset", String(state.schedOffset));
  if (state.logFilter.request_id) p.set("request_id", state.logFilter.request_id);
  const data = await api(`/admin/api/logs/schedule?${p}`);
  state.schedLogs = data.items || [];
  state.schedTotal = data.total || 0;
}

async function refreshAll(showToast) {
  try {
    await Promise.all([loadStats(), loadConfig(), loadEndpoints()]);
    if (showToast) toast("已刷新");
    if (showToast) render();
  } catch (err) {
    if (err.status === 401) {
      state.token = "";
      localStorage.removeItem(TOKEN_KEY);
      renderLogin();
      toast("登录已失效", "err");
      return;
    }
    toast(err.message, "err");
  }
}

async function bootApp() {
  try {
    await Promise.all([loadStats(), loadConfig(), loadEndpoints()]);
    render();
  } catch (err) {
    if (err.status === 401) {
      state.token = "";
      localStorage.removeItem(TOKEN_KEY);
      renderLogin();
      toast("Token 无效", "err");
      return;
    }
    toast(err.message, "err");
    renderLogin();
  }
}

if (state.token) bootApp();
else renderLogin();
