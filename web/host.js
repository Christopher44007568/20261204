// host.js — DOM glue for the offline content-package reader host.
import {
  createScrollMemory, createNavGuard, createResultCoordinator,
  createEventLog, createExternalQueue, createPrefs, classifyLink,
} from "/__host/host-core.mjs";
import { wireConsole } from "/__host/console.js";

const $ = (id) => document.getElementById(id);
const els = {
  packMeta: $("packMeta"), tocCount: $("tocCount"), tocList: $("tocList"),
  pageCards: $("pageCards"), landingTitle: $("landingTitle"), landingDesc: $("landingDesc"),
  tocLanding: $("tocLanding"), readerView: $("readerView"), toolbar: $("readerToolbar"),
  pageTitle: $("pageTitle"), frame: $("readerFrame"), frameLoading: $("frameLoading"),
  notice: $("noticeBanner"), noticeTitle: $("noticeTitle"), noticeText: $("noticeText"),
  compare: $("resultCompare"), compareBadge: $("compareBadge"), compareVerdict: $("compareVerdict"),
  resultBadge: $("resultBadge"), localStatus: $("localStatus"), localReason: $("localReason"),
  localMeta: $("localMeta"), lateStatus: $("lateStatus"), lateReason: $("lateReason"), lateMeta: $("lateMeta"),
  extModal: $("extModal"), extUrl: $("extUrl"), extText: $("extText"),
  toast: $("toast"), stage: $("stage"), console: $("testConsole"),
};

const scroll = createScrollMemory();
const guard = createNavGuard();
const coordinator = createResultCoordinator();
const events = createEventLog(400);
const extQueue = createExternalQueue();
const prefs = createPrefs(window.localStorage);
scroll.hydrate(prefs.get("scrollByPage", {}));

const state = { currentPageId: null, mode: "toc", consoleOpen: false };
let manifest = null;
const pageById = new Map();
let toastTimer = null;

function toast(message, kind = "info", ms = 2600) {
  els.toast.textContent = message;
  els.toast.dataset.kind = kind;
  els.toast.hidden = false;
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => { els.toast.hidden = true; }, ms);
}

function showNotice(kind, title, text) {
  els.notice.dataset.kind = kind;
  els.noticeTitle.textContent = title;
  els.noticeText.textContent = text;
  els.notice.hidden = false;
}
function clearNotice() { els.notice.hidden = true; }
$("noticeCloseBtn").addEventListener("click", clearNotice);

function pageUrl(id) { return "/__pack/page/" + encodeURIComponent(id); }

function renderCatalog() {
  const pages = manifest.pages;
  els.tocCount.textContent = String(pages.length);
  els.packMeta.textContent = `${manifest.title} · v${manifest.version} · ${pages.length} 页 · 映射包 ${manifest.id}`;
  els.landingTitle.textContent = "目录 · " + manifest.title;
  els.landingDesc.textContent = manifest.description || "选择一个页面，通过映射资源在隔离区阅读。";
  els.tocList.innerHTML = "";
  els.pageCards.innerHTML = "";
  pages.forEach((p, i) => {
    const num = String(p.order || (i + 1) * 10).padStart(2, "0");
    const li = document.createElement("button");
    li.type = "button";
    li.className = "toc-item";
    li.dataset.pageId = p.id;
    li.dataset.status = "idle";
    li.innerHTML = `<span class="toc-num">${num}</span>
      <span class="toc-label">${escapeHtml(p.title)}
        <span class="toc-sub">${p.fixture ? "测试夹具 · " + escapeHtml(p.fixture) : escapeHtml(p.logical)}</span>
        <span class="toc-progress"><i></i></span>
      </span><span class="toc-status"></span>`;
    li.addEventListener("click", () => openPage(p.id, { source: "toc" }));
    els.tocList.appendChild(li);

    const card = document.createElement("button");
    card.type = "button";
    card.className = "page-card";
    card.dataset.pageId = p.id;
    card.dataset.status = "idle";
    card.innerHTML = `<div class="card-top"><span class="card-num">${num}</span>
        ${p.fixture ? `<span class="card-fixture">${escapeHtml(p.fixture)}</span>` : `<span class="tag info" style="font-size:11px">映射页面</span>`}
      </div>
      <h3>${escapeHtml(p.title)}</h3>
      <div class="card-path">${escapeHtml(p.logical)}</div>
      <div class="card-foot"><span class="card-progress"><i></i></span><span class="card-pct">未读</span></div>`;
    card.addEventListener("click", () => openPage(p.id, { source: "cards" }));
    els.pageCards.appendChild(card);
  });
  updateProgressUi();
}

function escapeHtml(s) {
  return String(s ?? "").replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));
}

function setItemStatus(pageId, status, label) {
  document.querySelectorAll(`[data-page-id="${CSS.escape(pageId)}"]`).forEach((el) => {
    el.dataset.status = status;
    const st = el.querySelector(".toc-status");
    if (st) st.textContent = label || "";
  });
}

function updateActive(pageId) {
  document.querySelectorAll(".toc-item").forEach((el) => el.classList.toggle("active", el.dataset.pageId === pageId));
  const idx = manifest.pages.findIndex((p) => p.id === pageId);
  $("prevPageBtn").disabled = idx <= 0;
  $("nextPageBtn").disabled = idx >= manifest.pages.length - 1;
}

function updateProgressUi() {
  for (const p of manifest.pages) {
    const pos = scroll.get(p.id);
    const pct = Math.round((pos.ratio || 0) * 100);
    document.querySelectorAll(`[data-page-id="${CSS.escape(p.id)}"] .toc-progress i, [data-page-id="${CSS.escape(p.id)}"] .card-progress i`)
      .forEach((bar) => { bar.style.width = pct + "%"; });
    const pctLabel = document.querySelector(`.page-card[data-page-id="${CSS.escape(p.id)}"] .card-pct`);
    if (pctLabel) pctLabel.textContent = pct > 0 ? `已读 ${pct}%` : "未读";
  }
}

function setFrameLoading(on) { els.frameLoading.hidden = !on; }

function showReaderChrome() {
  els.tocLanding.hidden = true;
  els.readerView.hidden = false;
  els.toolbar.hidden = false;
}

async function openPage(pageId, opts = {}) {
  const page = pageById.get(pageId);
  if (!page) {
    events.add("error", "nav-unknown", `未知页面：${pageId}`);
    showNotice("error", "页面不存在", `内容包清单中没有页面 ${pageId}。`);
    return false;
  }
  if (state.currentPageId === pageId && state.mode === "reader" && !opts.force) {
    showReaderChrome();
    updateActive(pageId);
    postFrame({ type: "reader:restore-scroll", y: scroll.get(pageId).y || 0 });
    return true;
  }
  const requestToken = guard.begin(pageId);
  clearNotice();
  setFrameLoading(true);

  let res;
  try {
    res = await fetch(pageUrl(pageId), { method: "GET", cache: "no-store" });
  } catch (err) {
    if (!guard.isCurrent(requestToken)) return false;
    return handleNavFailure(page, { code: "network", status: 0, reason: "无法连接 Go 映射服务：" + err.message });
  }
  if (!guard.isCurrent(requestToken)) return false;
  if (!res.ok) {
    let reason = `映射服务返回 HTTP ${res.status}`;
    let code = "http_error";
    try {
      const body = await res.json();
      if (body?.error?.reason) { reason = body.error.reason; code = body.error.code || code; }
    } catch { /* non-JSON failure body */ }
    return handleNavFailure(page, { code, status: res.status, reason });
  }

  const token = coordinator.start(pageId);
  state.currentPageId = pageId;
  state.mode = "reader";
  events.add("info", "nav-open", `宿主控制导航 → ${pageId}《${page.title}》（预检通过）`, { source: opts.source || "toc" });
  showReaderChrome();
  updateActive(pageId);
  els.pageTitle.textContent = page.title;
  resetCompare(page);
  setItemStatus(pageId, "ok", "");

  els.frame.dataset.pageId = pageId;
  els.frame.src = pageUrl(pageId);
  loadResults(page, token);
  return true;
}

function handleNavFailure(page, err) {
  setFrameLoading(false);
  const stayed = Boolean(state.currentPageId);
  const title = `无法打开「${page.title}」`;
  const text = `${err.reason}。${stayed ? `已停留在当前页《${pageById.get(state.currentPageId)?.title || state.currentPageId}》，未切换隔离页面。` : "当前仍在目录视图，未进入该页。"}`;
  showNotice("error", title, text);
  setItemStatus(page.id, "failed", err.status ? `失败 ${err.status}` : "失败");
  events.add("warn", "nav-blocked", `资源缺失/失败，停留当前页：${page.id} [${err.code}${err.status ? "/" + err.status : ""}] ${err.reason}`);
  toast("资源不可用，已停在当前页", "error", 3200);
  if (stayed) {
    state.mode = "reader";
    els.readerView.hidden = false;
    els.toolbar.hidden = false;
  } else {
    state.mode = "toc";
    els.tocLanding.hidden = false;
    els.readerView.hidden = true;
    els.toolbar.hidden = true;
  }
  return false;
}

function backToToc() {
  if (state.currentPageId) {
    const pos = scroll.get(state.currentPageId);
    events.add("info", "toc-return", `返回目录；《${state.currentPageId}》阅读位置已保存 y=${pos.y}（${Math.round(pos.ratio * 100)}%）`);
  }
  state.mode = "toc";
  els.readerView.hidden = true;
  els.toolbar.hidden = true;
  els.tocLanding.hidden = false;
  updateProgressUi();
  requestAnimationFrame(() => { els.stage.scrollTop = Number(prefs.get("tocScroll", 0)) || 0; });
  toast("已返回目录，阅读位置已保留", "ok", 1800);
}

function postFrame(msg) {
  try { els.frame.contentWindow.postMessage({ __readerHost: true, ...msg }, "*"); } catch { /* frame gone */ }
}

els.frame.addEventListener("load", () => {
  if (!els.frame.dataset.pageId) return;
  setFrameLoading(false);
  const pid = els.frame.dataset.pageId;
  const y = scroll.get(pid).y || 0;
  setTimeout(() => postFrame({ type: "reader:restore-scroll", y }), 80);
  events.add("info", "frame-load", `隔离区页面载入完成：${pid}，恢复滚动 y=${y}`);
});

window.addEventListener("message", (event) => {
  if (event.source !== els.frame.contentWindow) return;
  const d = event.data;
  if (!d || d.__reader !== true || typeof d.type !== "string") return;
  handleFrameMessage(d);
});

function handleFrameMessage(d) {
  switch (d.type) {
    case "reader:scroll": {
      const pid = state.currentPageId;
      if (!pid) break;
      scroll.set(pid, d.y, d.max);
      updateProgressUi();
      prefs.set("scrollByPage", scroll.getAll());
      break;
    }
    case "reader:scroll-ack":
      events.add("info", "scroll-restored", `桥接确认滚动恢复 requested=${d.requested} actual=${d.actual}`);
      break;
    case "reader:link": {
      const verdict = classifyLink(d.url, { origin: location.origin, pages: manifest.pages });
      if (verdict.kind === "page") {
        events.add("info", "frame-link", `页内链接由宿主接管 → ${verdict.pageId}（${d.text || ""}）`);
        openPage(verdict.pageId, { source: "frame-link" });
      } else if (verdict.kind === "external") {
        requestExternal({ url: verdict.url, text: d.text });
      } else if (verdict.kind === "mapped-resource") {
        showNotice("warn", "链接指向映射资源", `「${d.text || d.url}」是包内资源（${verdict.logical}）而非文档页面，已停在当前页。`);
        events.add("warn", "link-resource", `资源链接不做跨页导航：${verdict.logical}`);
      } else {
        showNotice("warn", "链接已被边界策略阻止", `链接类型 ${verdict.kind} 不允许在阅读器中打开：${d.url}`);
        events.add("warn", "link-blocked", `拦截 ${verdict.kind} 链接：${d.url}`);
        toast("该链接超出允许范围，已阻止", "error");
      }
      break;
    }
    case "reader:boundary-attempt": {
      events.add("warn", "boundary-blocked",
        `🛡 内容页越界尝试已阻止：${d.kind}（blocked=${d.blocked}）${d.error ? " / " + d.error : ""}`);
      toast(`已阻止跳出/越界尝试：${d.kind}`, "error", 3200);
      verifyHostStorage();
      break;
    }
    case "reader:lab-event":
      events.add("info", "lab-event", `实验台：${d.scenario} → ${d.result} ${d.detail || ""}`);
      break;
    case "reader:late-demo":
      events.add("info", "pack-late-demo", "内容页请求迟到不一致对照演示");
      runLateDemo(state.currentPageId);
      break;
    case "reader:content-error":
      events.add("error", "content-error", `内容页错误（已隔离）：${d.message}${d.source ? " @ " + d.source + ":" + d.line : ""}`);
      showNotice("warn", "内容页发生错误，宿主已隔离", `${d.message}。宿主状态与存储不受影响，可重新打开本页。`);
      verifyHostStorage();
      break;
    case "reader:bridge-ready":
      events.add("info", "bridge-ready", `隔离区桥接就绪：${d.href || ""}`);
      break;
    default:
      events.add("info", "frame-message", d.type);
  }
}

function verifyHostStorage() {
  try {
    localStorage.setItem("reader.host.integrity", String(Date.now()));
    const probe = localStorage.getItem("reader.host.integrity");
    const polluted = localStorage.getItem("reader.host.pwned");
    events.add("ok", "storage-check",
      `宿主存储读写正常（probe=${probe ? "ok" : "empty"}）；内容页污染键=${polluted ? "存在(异常)" : "无"}；宿主偏好持久化=${prefs.storageAvailable()}`);
    return polluted === null;
  } catch (err) {
    events.add("error", "storage-check", "宿主存储访问异常：" + err.message);
    return false;
  }
}

/* ---------------- External link confirmation ---------------- */
function requestExternal(req) {
  extQueue.enqueue(req);
  events.add("warn", "external-pending", `外部链接生成待确认提示：${req.url}`);
  renderExtModal();
}
function renderExtModal() {
  const head = extQueue.peek();
  if (!head) { els.extModal.hidden = true; return; }
  els.extUrl.textContent = head.url;
  els.extText.textContent = head.text ? `链接文本：${head.text}` : "";
  els.extModal.hidden = false;
  $("extConfirmBtn").focus();
}
function resolveExternal(decision) {
  const head = extQueue.resolve(decision);
  if (!head) return;
  if (decision === "confirmed") {
    events.add("ok", "external-confirmed", `用户确认，宿主在新标签页打开外部链接：${head.url}`);
    try { window.open(head.url, "_blank", "noopener,noreferrer"); }
    catch (err) { events.add("error", "external-open", err.message); }
    toast("已在新标签页打开外部链接", "ok");
  } else {
    events.add("info", "external-canceled", `用户取消外部链接，留在当前页：${head.url}`);
    toast("已取消，仍停留在当前页");
  }
  renderExtModal();
}
$("extConfirmBtn").addEventListener("click", () => resolveExternal("confirmed"));
$("extCancelBtn").addEventListener("click", () => resolveExternal("canceled"));
els.extModal.addEventListener("click", (e) => { if (e.target === els.extModal) resolveExternal("canceled"); });
window.addEventListener("keydown", (e) => {
  if (e.key === "Escape" && !els.extModal.hidden) resolveExternal("canceled");
});

/* ---------------- Result comparison ---------------- */
function resetCompare(page) {
  els.compare.dataset.state = "pending";
  els.compareBadge.dataset.state = "pending";
  els.compareBadge.textContent = "等待结果";
  els.resultBadge.dataset.state = "pending";
  els.resultBadge.textContent = "等待迟到结果";
  els.localStatus.dataset.status = "pending"; els.localStatus.textContent = "等待";
  els.lateStatus.dataset.status = "pending"; els.lateStatus.textContent = "等待";
  els.localReason.textContent = `本地映射结果生成中（${page.logical}）…`;
  els.lateReason.textContent = "Go 响应服务复核结果将延迟到达…";
  els.localMeta.innerHTML = ""; els.lateMeta.innerHTML = "";
  els.compareVerdict.textContent = "";
}

function metaRows(container, rows) {
  container.innerHTML = "";
  for (const [k, v] of rows) {
    const dt = document.createElement("dt"); dt.textContent = k;
    const dd = document.createElement("dd"); dd.textContent = String(v ?? "");
    container.append(dt, dd);
  }
}

function renderLocal(local) {
  const bad = local.status !== "available";
  els.localStatus.dataset.status = local.status;
  els.localStatus.textContent = local.status === "available" ? "可用" : "缺失";
  els.localReason.textContent = local.reason;
  metaRows(els.localMeta, [
    ["来源", local.source], ["页面", local.pageId], ["逻辑资源", local.logical],
    ["映射文件", local.mappedFile], ["字节", local.bytes ?? "-"], ["指纹", local.sha256 || "-"], ["时间", local.checkedAt],
  ]);
  return !bad;
}

function renderLate(late) {
  els.lateStatus.dataset.status = late.status;
  els.lateStatus.textContent = late.status === "available" ? "可用" : "不可用";
  els.lateReason.textContent = late.reason;
  metaRows(els.lateMeta, [
    ["来源", late.source], ["页面", late.pageId], ["延迟", `${late.delayMs}ms / 实测 ${late.latencyMs}ms`],
    ["HTTP", late.httpStatus ? String(late.httpStatus) + "（脚本注入）" : "200"],
    ["时间", late.checkedAt], ["备注", late.serviceNote || "-"],
  ]);
}

function renderComparison(result) {
  const comp = result.comparison;
  els.compare.dataset.state = comp.state;
  els.compareBadge.dataset.state = comp.state;
  els.compareBadge.textContent = comp.state === "conflict" ? "不一致 · 并列展示" : comp.state === "agreed" ? "两处一致" : "等待";
  els.resultBadge.dataset.state = comp.state;
  els.resultBadge.textContent = comp.state === "conflict" ? "结果不一致" : comp.state === "agreed" ? "两处一致" : "对照中";
  els.compareVerdict.textContent = comp.summary;
  if (comp.state === "conflict") {
    events.add("warn", "result-conflict", `两处结果不一致，已并列展示原因：本地[${result.local?.status}] vs 迟到[${result.late?.status}]`);
    toast("两处结果不一致：已并列展示原因", "error", 3600);
  } else if (comp.state === "agreed") {
    events.add("ok", "result-agreed", "本地映射结果与响应服务迟到结果一致");
  }
}

async function loadResults(page, token) {
  try {
    const local = await fetch(`/__api/reading/local?page=${encodeURIComponent(page.id)}`, { cache: "no-store" }).then((r) => r.json());
    const r1 = coordinator.setLocal(token, local);
    if (r1.accepted) { renderLocal(local); if (r1.comparison.state !== "pending") renderComparison(r1); }
  } catch (err) {
    events.add("error", "local-result", "本地结果请求失败：" + err.message);
  }
  try {
    const late = await fetch(`/__api/reading/late?page=${encodeURIComponent(page.id)}`, { cache: "no-store" }).then((r) => r.json());
    const r2 = coordinator.receiveLate(token, late);
    if (!r2.accepted) {
      events.add("warn", "late-dropped", `迟到结果到达时页面已切换（结果 token=${r2.token}，当前 epoch=${r2.current}），已丢弃，未覆盖当前对照`);
      toast("收到迟到结果，但页面已切换，结果已丢弃");
      return;
    }
    renderLate(late);
    renderComparison(r2);
  } catch (err) {
    events.add("error", "late-result", "迟到结果请求失败：" + err.message);
  }
}

async function runLateDemo(pageId = state.currentPageId) {
  if (!pageId) { toast("请先从目录打开一个页面"); return false; }
  events.add("info", "late-demo-arm", `武装一次性迟到不一致脚本：late:${pageId}（1200ms）`);
  try {
    await fetch("/__api/fault/demo-late-mismatch", {
      method: "POST", headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ page: pageId, delayMs: 1200 }),
    });
  } catch (err) {
    events.add("error", "late-demo-arm", err.message);
    return false;
  }
  els.lateStatus.dataset.status = "pending"; els.lateStatus.textContent = "等待";
  els.lateReason.textContent = "已武装脚本，等待迟到的不一致结果（约 1.2s）…";
  const token = coordinator.state.epoch;
  try {
    const late = await fetch(`/__api/reading/late?page=${encodeURIComponent(pageId)}`, { cache: "no-store" }).then((r) => r.json());
    const r = coordinator.receiveLate(token, late);
    if (!r.accepted) { events.add("warn", "late-demo-stale", "演示结果到达时已切换页面，已丢弃"); return false; }
    renderLate(late);
    renderComparison(r);
    return true;
  } catch (err) {
    events.add("error", "late-demo", err.message);
    return false;
  }
}

/* ---------------- Navigation buttons / console ---------------- */
$("backToTocBtn").addEventListener("click", backToToc);
$("startReadingBtn").addEventListener("click", () => openPage(manifest.startPage || manifest.pages[0].id, { source: "hero" }));
$("lateDemoBtn").addEventListener("click", () => runLateDemo());
$("prevPageBtn").addEventListener("click", () => {
  const i = manifest.pages.findIndex((p) => p.id === state.currentPageId);
  if (i > 0) openPage(manifest.pages[i - 1].id, { source: "pager" });
});
$("nextPageBtn").addEventListener("click", () => {
  const i = manifest.pages.findIndex((p) => p.id === state.currentPageId);
  if (i >= 0 && i < manifest.pages.length - 1) openPage(manifest.pages[i + 1].id, { source: "pager" });
});

let tocScrollTimer = null;
els.stage.addEventListener("scroll", () => {
  if (state.mode !== "toc") return;
  clearTimeout(tocScrollTimer);
  tocScrollTimer = setTimeout(() => prefs.set("tocScroll", els.stage.scrollTop), 200);
}, { passive: true });

function toggleConsole(force) {
  state.consoleOpen = typeof force === "boolean" ? force : els.console.hidden;
  els.console.hidden = !state.consoleOpen;
  $("toggleConsoleBtn").setAttribute("aria-expanded", String(state.consoleOpen));
  if (state.consoleOpen) wireConsole.refreshAll();
}
$("toggleConsoleBtn").addEventListener("click", () => toggleConsole());
$("landingConsoleBtn").addEventListener("click", () => toggleConsole(true));
$("consoleCloseBtn").addEventListener("click", () => toggleConsole(false));

/* ---------------- Boot + test hook ---------------- */
async function boot() {
  try {
    const health = await fetch("/__api/health", { cache: "no-store" }).then((r) => r.json());
    events.add("ok", "boot", `Go 响应服务健康（${health.pack}，${health.pages} 页）`);
  } catch (err) {
    events.add("error", "boot", "健康检查失败：" + err.message);
  }
  manifest = await fetch("/__api/manifest", { cache: "no-store" }).then((r) => r.json());
  manifest.pages.forEach((p) => pageById.set(p.id, p));
  renderCatalog();
  wireConsole({
    events, refreshEvents: renderEventLog, refreshAudit: renderAudit,
    getManifest: () => manifest, getCurrentPage: () => state.currentPageId,
    openPage, runLateDemo, toggleConsole,
  });
  events.add("ok", "ready", "宿主阅读器就绪：目录导航、隔离沙箱、外部确认、滚动记忆、迟到对照已启用");
  renderEventLog();
  window.__READER__ = {
    openPage, backToToc, runLateDemo, resolveExternal, toggleConsole,
    requestExternal, verifyHostStorage,
    getState: () => ({
      currentPageId: state.currentPageId, mode: state.mode, consoleOpen: state.consoleOpen,
      coordinator: coordinator.state, scroll: scroll.getAll(),
      events: events.list(), queue: extQueue.all(), prefs: prefs.all(), manifest,
    }),
  };
}

function renderEventLog() {
  const ul = $("eventLog");
  const list = events.list().slice(-120).reverse();
  $("eventCount").textContent = `${events.list().length} 条`;
  ul.innerHTML = list.map((e) => `<li class="level-${e.level}"><span class="t">${e.time.slice(11, 23)}</span><span class="lv">${escapeHtml(e.level)}</span><span class="msg">${escapeHtml(e.message)}</span></li>`).join("");
}

async function renderAudit() {
  try {
    const data = await fetch("/__api/audit", { cache: "no-store" }).then((r) => r.json());
    const list = (data.events || []).slice(-150).reverse();
    $("auditCount").textContent = `${(data.events || []).length} 条`;
    $("auditLog").innerHTML = list.map((e) => `<li class="kind-${e.kind}"><span class="t">${(e.time || "").slice(11, 23)}</span><span class="msg">[${escapeHtml(e.kind)}] ${escapeHtml(e.target || "")} ${e.status ? "→ " + e.status : ""} ${escapeHtml(e.reason || e.detail || e.path || "")}</span></li>`).join("");
  } catch (err) {
    events.add("error", "audit", "审计读取失败：" + err.message);
  }
}

$("clearEventsBtn").addEventListener("click", () => { events.clear(); renderEventLog(); });
$("refreshEventsBtn").addEventListener("click", renderEventLog);
$("refreshAuditBtn").addEventListener("click", renderAudit);

boot().catch((err) => {
  els.packMeta.textContent = "宿主启动失败：" + err.message;
  showNotice("error", "宿主启动失败", String(err && err.stack || err));
});
