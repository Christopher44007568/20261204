// app.js —— 页面状态机：通过 Go 接口桩完成安全转换，
// 负责选择暂存、取消恢复原始 HTML、成功后同源更新源码与预览、处置清单渲染。
import {
  renderMarkdownToHtml,
  checkPreviewConsistency,
  captureSelection,
  restoreSelection,
} from "./converter.js";

const API = {
  health: "/api/health",
  convert: "/api/convert",
  jobs: "/api/convert/jobs",
  job: (id) => `/api/convert/jobs/${encodeURIComponent(id)}`,
  cancel: (id) => `/api/convert/jobs/${encodeURIComponent(id)}/cancel`,
};

const SAMPLES = {
  article: {
    title: "新闻文章",
    html: `<article>
<h1>安全转换产品发布</h1>
<p>本次更新支持 <strong>标题</strong>、<em>列表</em>、表格与代码块映射，详见 <a href="https://example.com/docs">官方文档</a>。</p>
<h2>功能清单</h2>
<ul><li>危险节点先行移除</li><li>丢弃节点逐条给出原因</li><li>预览与 Markdown 同源更新</li></ul>
<blockquote>转换管线：清洗 → 映射 → 校验。</blockquote>
<pre><code class="language-bash">go run .</code></pre>
</article>`,
  },
  boundary: {
    title: "安全边界陷阱全集",
    html: `<!DOCTYPE html>
<html><head><meta charset="utf-8"><title>边界用例</title>
<script>window.__track=()=>fetch('/collect')</script>
<style>.x{color:red}</style>
</head><body>
<h1>边界 <em>用例</em></h1>
<p>含 <a href="https://example.com">安全链接</a> 与 <a href="javascript:alert(1)">脚本链接</a>，行内代码 <code>a|b &amp; c</code>。</p>
<table><thead><tr><th>项</th><th>值</th></tr></thead><tbody>
<tr><td>管道</td><td><code>x|y</code></td></tr>
<tr><td>代码里的链接文本</td><td><a href="https://e.com"><code>fn()</code></a></td></tr>
</tbody></table>
<pre><code class="language-go">// 下面的内容必须保持为代码
const msg = "&lt;a href=\\"x\\"&gt;not link&lt;/a&gt; [y](z) **bold**"
println(msg)</code></pre>
<ul><li>甲</li><li>乙<ol><li>嵌套有序</li></ol></li></ul>
<img src="/assets/logo.svg" alt="转换标志">
<img src="https://track.example.com/pixel.gif" width="1" height="1" alt="">
<div style="display:none"> invisible tracker <span data-tracking="1">token</span></div>
<div class="tracking-pixel" style="visibility:hidden">tracker</div>
<iframe src="https://ads.example.com/frame"></iframe>
<p onclick="alert(1)">可点击文本</p>
</body></html>`,
  },
  escape: {
    title: "转义幂等用例",
    html: `<p>A &amp; B &lt; C &gt; D</p>
<p>Price *x* and _y_ and [z] and \`code\` and a\\b</p>
<p># 不是标题</p>
<table><tr><td>a|b</td><td>\`x|y\`</td></tr><tr><td>1</td><td>2</td></tr></table>`,
  },
};

const $ = (id) => document.getElementById(id);
const els = {
  engineBadge: $("engine-badge"),
  convertBtn: $("convert-btn"),
  cancelBtn: $("cancel-btn"),
  restoreBtn: $("restore-btn"),
  clearBtn: $("clear-btn"),
  htmlInput: $("html-input"),
  mdSource: $("md-source"),
  preview: $("preview"),
  statusText: $("status-text"),
  consistencyBadge: $("consistency-badge"),
  charCount: $("char-count"),
  selectionInfo: $("selection-info"),
  mdStats: $("md-stats"),
  droppedCount: $("dropped-count"),
  droppedList: $("dropped-list"),
  copyMdBtn: $("copy-md-btn"),
  downloadMdBtn: $("download-md-btn"),
  exportReportBtn: $("export-report-btn"),
  filterBtns: document.querySelectorAll(".filter-btn"),
  sampleBtns: document.querySelectorAll("[data-sample]"),
};

const state = {
  busy: false,
  runToken: 0,
  jobId: null,
  pollTimer: null,
  lastResult: null,
  htmlSnapshot: null,
  selectionStash: null,
  filter: "all",
};

// 验收/手工调试可用 ?delayMs= 拉长接口桩作业，便于观察取消流程；服务端会夹取到 2000ms。
const JOB_DELAY_MS = Number(new URLSearchParams(window.location.search).get("delayMs")) || 350;

function setStatus(text, kind = "") {
  els.statusText.textContent = text;
  els.statusText.className = "status-text" + (kind ? ` is-${kind}` : "");
}

function setBadge(text, kind) {
  els.consistencyBadge.textContent = text;
  els.consistencyBadge.className = `badge badge-${kind}`;
}

function updateCharCount() {
  els.charCount.textContent = `${els.htmlInput.value.length} 字符`;
}

function updateSelectionInfo() {
  const el = els.htmlInput;
  const start = el.selectionStart ?? 0;
  const end = el.selectionEnd ?? 0;
  els.selectionInfo.textContent = start === end ? `光标 @ ${start}` : `选择 ${start}–${end}`;
}

function stashSelection(label = "转换前") {
  state.selectionStash = captureSelection(els.htmlInput);
  if (state.selectionStash) {
    window.__h2m?.recordStash?.(label, state.selectionStash);
  }
  return state.selectionStash;
}

function loadSample(id) {
  const sample = SAMPLES[id];
  if (!sample) return;
  // 新一轮数据进入前，先暂存当前选择（不改变页面选择）。
  stashSelection(`载入样例 ${id} 前`);
  els.htmlInput.value = sample.html;
  updateCharCount();
  updateSelectionInfo();
  setStatus(`已载入示例「${sample.title}」，点击「安全转换」。`, "");
}

function clearInput() {
  stashSelection("清空前");
  els.htmlInput.value = "";
  updateCharCount();
  updateSelectionInfo();
  setStatus("已清空 HTML 输入。", "");
}

/* ---------------- 转换作业（Go 接口桩 + 可取消） ---------------- */

function setBusy(busy) {
  state.busy = busy;
  els.convertBtn.disabled = busy;
  els.cancelBtn.hidden = !busy;
  els.restoreBtn.disabled = !state.htmlSnapshot;
}

async function startConversion() {
  if (state.busy) return;
  const html = els.htmlInput.value;
  if (!html.trim()) {
    setStatus("请先输入或载入 HTML 内容。", "error");
    els.htmlInput.focus();
    return;
  }

  const token = ++state.runToken;
  stopPolling();

  // 转换前暂存当前选择与原始 HTML：取消时据此恢复。
  state.selectionStash = captureSelection(els.htmlInput);
  state.htmlSnapshot = html;
  els.restoreBtn.disabled = false;

  setBusy(true);
  setStatus("正在提交安全转换（Go 接口桩作业）…", "running");
  setBadge("预览一致性：转换中…", "muted");

  let jobId;
  try {
    const resp = await fetch(API.jobs, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ html, delayMs: JOB_DELAY_MS }),
    });
    if (!resp.ok) {
      const err = await resp.json().catch(() => ({}));
      throw new Error(err.message || `HTTP ${resp.status}`);
    }
    const created = await resp.json();
    jobId = created.jobId;
    state.jobId = jobId;
    pollJob(token, jobId);
  } catch (err) {
    if (token !== state.runToken) return;
    setBusy(false);
    setStatus(`转换请求失败：${err.message}（请确认 Go 服务已启动：go run .）`, "error");
    setBadge("预览一致性：不可用", "danger");
  }
}

function pollJob(token, jobId) {
  const tick = async () => {
    if (token !== state.runToken) return;
    try {
      const resp = await fetch(API.job(jobId));
      if (!resp.ok) throw new Error(`轮询失败 HTTP ${resp.status}`);
      const snap = await resp.json();
      if (token !== state.runToken) return;
      if (snap.status === "done" && snap.result) {
        applyResult(snap.result);
        setBusy(false);
        return;
      }
      if (snap.status === "canceled") {
        handleCanceled();
        return;
      }
      if (snap.status === "error") {
        setBusy(false);
        setStatus(`转换作业失败：${snap.error || "未知错误"}`, "error");
        setBadge("预览一致性：转换出错", "danger");
        return;
      }
      els.statusText.textContent =
        snap.status === "running" ? "正在执行安全清洗与 Markdown 映射…" : "作业排队中…";
      state.pollTimer = setTimeout(tick, 120);
    } catch (err) {
      if (token !== state.runToken) return;
      setBusy(false);
      setStatus(`查询转换作业失败：${err.message}`, "error");
    }
  };
  state.pollTimer = setTimeout(tick, 120);
}

function stopPolling() {
  if (state.pollTimer) {
    clearTimeout(state.pollTimer);
    state.pollTimer = null;
  }
}

async function cancelConversion() {
  const token = state.runToken;
  const jobId = state.jobId;
  state.runToken += 1; // 让轮询回调失效
  stopPolling();
  if (jobId) {
    try { await fetch(API.cancel(jobId), { method: "POST" }); } catch { /* 桩可能已结束 */ }
  }
  handleCanceled();
  void token;
}

function handleCanceled() {
  stopPolling();
  setBusy(false);
  // 用户取消：恢复转换前的原始 HTML 与暂存选择。
  if (state.htmlSnapshot !== null) {
    els.htmlInput.value = state.htmlSnapshot;
    updateCharCount();
  }
  if (state.selectionStash) restoreSelection(els.htmlInput, state.selectionStash);
  updateSelectionInfo();
  setStatus("已取消转换，已恢复转换前的原始 HTML 与选区；上一次成功的预览/源码保持不变。", "canceled");
  setBadge("已取消 · 原始 HTML 已恢复", "warn");
}

function restoreOriginalHtml() {
  if (state.htmlSnapshot === null) return;
  stashSelection("手动恢复前");
  els.htmlInput.value = state.htmlSnapshot;
  if (state.selectionStash) restoreSelection(els.htmlInput, state.selectionStash);
  updateCharCount();
  updateSelectionInfo();
  setStatus("已恢复到最近一次转换开始前的原始 HTML。", "");
}

/* ---------------- 结果应用（源码与预览一次同步更新） ---------------- */

function applyResult(result) {
  state.lastResult = result;
  stopPolling();

  // 同一次结果同步写入 Markdown 源码与预览，避免两个面板状态不一致。
  els.mdSource.value = result.markdown;
  els.preview.innerHTML = renderMarkdownToHtml(result.markdown);

  renderStats(result.stats);
  renderDroppedList(result);

  const consistency = checkPreviewConsistency(result.markdown, els.preview);
  if (consistency.ok) {
    setBadge(`预览与源码语义一致 ✓（标题 ${consistency.expected.headings}、表格 ${consistency.expected.tables}、代码块 ${consistency.expected.codeBlocks}）`, "ok");
  } else {
    const diff = consistency.checks.filter((c) => !c.ok).map((c) => `${c.key}: 源码${c.markdown}/预览${c.preview}`).join("，");
    setBadge("预览一致性待核对", "warn");
    console.warn("[h2m] 语义计数不一致", consistency);
    void diff;
  }

  // 不改变输入框选择：仅在选区仍有效时还原暂存范围，不抢夺焦点。
  if (state.selectionStash) restoreSelection(els.htmlInput, state.selectionStash);
  updateSelectionInfo();

  const s = result.stats;
  setStatus(
    `转换成功：Markdown ${s.markdownChars} 字符；移除节点 ${s.droppedNodes} 个、净化属性 ${s.sanitizedAttrs} 项；` +
    `标题 ${s.headings}、列表 ${s.lists}、表格 ${s.tables}、链接 ${s.links}、代码块 ${s.codeBlocks}。`,
    "success",
  );
}

function renderStats(stats) {
  const chips = [
    ["标题", stats.headings],
    ["列表组", stats.lists],
    ["表格", stats.tables],
    ["链接", stats.links],
    ["图片", stats.images],
    ["代码块", stats.codeBlocks],
  ];
  els.mdStats.innerHTML = chips
    .map(([label, value]) => `<span class="chip">${label} ${value}</span>`)
    .join("");
}

function categoryOf(record) {
  return record.category || "sanitized";
}

function renderDroppedList(result) {
  const records = [
    ...result.dropped.map((d) => ({ ...d, kind: "node" })),
    ...result.sanitizations.map((d) => ({ ...d, kind: "attribute" })),
  ];
  els.droppedCount.textContent = String(result.stats.droppedNodes ?? result.dropped.length);
  if (records.length === 0) {
    els.droppedList.innerHTML = `<li class="empty-row">未移除任何节点：输入中没有危险节点或不可见跟踪内容。</li>`;
    return;
  }
  els.droppedList.innerHTML = "";
  for (const rec of records) {
    const li = document.createElement("li");
    li.className = `drop-item cat-${categoryOf(rec)}`;
    li.dataset.category = categoryOf(rec);
    li.dataset.kind = rec.kind;

    const head = document.createElement("div");
    head.className = "drop-head";
    const code = document.createElement("span");
    code.className = "reason-code";
    code.textContent = rec.reasonCode;
    const cat = document.createElement("span");
    cat.className = `cat-tag cat-${categoryOf(rec)}`;
    cat.textContent = categoryLabel(categoryOf(rec));
    const tag = document.createElement("span");
    tag.className = "drop-tag";
    tag.textContent = rec.kind === "attribute" ? `@${rec.attribute} on <${rec.tag || "?"}>` : `<${rec.tag || "?"}>`;
    const id = document.createElement("span");
    id.className = "chip";
    id.textContent = rec.id;
    head.append(code, cat, tag, id);

    const reason = document.createElement("div");
    reason.className = "drop-reason";
    reason.textContent = rec.reason;

    const path = document.createElement("div");
    path.className = "drop-path";
    path.textContent = rec.path ? `定位：${rec.path}` : (rec.attribute ? `属性：${rec.attribute}` : "");

    li.append(head, reason, path);
    const snippetText = rec.snippet || rec.value;
    if (snippetText) {
      const snip = document.createElement("div");
      snip.className = "drop-snippet";
      snip.textContent = snippetText.length > 160 ? `${snippetText.slice(0, 160)}…` : snippetText;
      li.append(snip);
    }
    els.droppedList.append(li);
  }
  applyFilter();
}

function categoryLabel(cat) {
  return { dangerous: "危险节点", tracking: "跟踪内容", invisible: "不可见", "non-content": "非正文", sanitized: "属性净化" }[cat] || cat;
}

function applyFilter() {
  const filter = state.filter;
  for (const item of els.droppedList.querySelectorAll(".drop-item")) {
    const cat = item.dataset.category;
    let show = true;
    if (filter === "dangerous") show = cat === "dangerous";
    else if (filter === "tracking") show = cat === "tracking" || cat === "invisible";
    else if (filter === "sanitized") show = cat === "sanitized";
    item.hidden = !show;
  }
}

/* ---------------- 复制 / 下载 / 导出 ---------------- */

async function copyMarkdown() {
  const text = els.mdSource.value;
  if (!text) { setStatus("还没有可复制的 Markdown。", ""); return; }
  try {
    await navigator.clipboard.writeText(text);
    setStatus("Markdown 源码已复制到剪贴板。", "success");
  } catch {
    els.mdSource.focus();
    els.mdSource.select();
    document.execCommand("copy");
    setStatus("Markdown 源码已复制（兼容模式）。", "success");
  }
}

function download(filename, content, mime) {
  const blob = new Blob([content], { type: mime });
  const url = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = url;
  a.download = filename;
  document.body.append(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

function downloadMarkdown() {
  if (!els.mdSource.value) { setStatus("还没有可下载的 Markdown。", ""); return; }
  download("converted.md", els.mdSource.value, "text/markdown;charset=utf-8");
}

function exportReport() {
  if (!state.lastResult) { setStatus("还没有转换报告可导出。", ""); return; }
  const report = {
    exportedAt: new Date().toISOString(),
    engine: state.lastResult.engine,
    markdown: state.lastResult.markdown,
    dropped: state.lastResult.dropped,
    sanitizations: state.lastResult.sanitizations,
    stats: state.lastResult.stats,
    fingerprint: state.lastResult.fingerprint,
  };
  download("html2md-report.json", JSON.stringify(report, null, 2), "application/json;charset=utf-8");
  setStatus("已导出转换报告（含每个被删除节点的原因清单）。", "success");
}

/* ---------------- 初始化与事件绑定 ---------------- */

async function checkHealth() {
  try {
    const resp = await fetch(API.health);
    const info = await resp.json();
    els.engineBadge.textContent = `Go 接口桩就绪 · ${info.engine || "stub"}`;
    els.engineBadge.classList.add("is-ok");
  } catch {
    els.engineBadge.textContent = "Go 接口桩不可用";
    els.engineBadge.classList.remove("is-ok");
    els.engineBadge.style.background = "rgba(214,59,74,.9)";
    setStatus("无法连接 Go 转换接口：请在仓库根目录运行 `go run .` 后刷新页面。", "error");
  }
}

function bindEvents() {
  els.convertBtn.addEventListener("click", startConversion);
  els.cancelBtn.addEventListener("click", cancelConversion);
  els.restoreBtn.addEventListener("click", restoreOriginalHtml);
  els.clearBtn.addEventListener("click", clearInput);
  els.copyMdBtn.addEventListener("click", copyMarkdown);
  els.downloadMdBtn.addEventListener("click", downloadMarkdown);
  els.exportReportBtn.addEventListener("click", exportReport);

  els.sampleBtns.forEach((btn) => {
    btn.addEventListener("click", () => loadSample(btn.dataset.sample));
  });
  els.filterBtns.forEach((btn) => {
    btn.addEventListener("click", () => {
      state.filter = btn.dataset.filter;
      els.filterBtns.forEach((b) => b.classList.toggle("is-active", b === btn));
      applyFilter();
    });
  });

  ["keyup", "click", "focus", "select"].forEach((evt) =>
    els.htmlInput.addEventListener(evt, updateSelectionInfo),
  );
  els.htmlInput.addEventListener("input", updateCharCount);
  document.addEventListener("selectionchange", () => {
    if (document.activeElement === els.htmlInput) updateSelectionInfo();
  });

  // 快捷键：Ctrl/Cmd+Enter 转换，Esc 取消。
  els.htmlInput.addEventListener("keydown", (e) => {
    if ((e.ctrlKey || e.metaKey) && e.key === "Enter") { e.preventDefault(); startConversion(); }
    if (e.key === "Escape" && state.busy) cancelConversion();
  });
}

function init() {
  bindEvents();
  els.htmlInput.value = SAMPLES.article.html;
  state.htmlSnapshot = null;
  updateCharCount();
  updateSelectionInfo();
  checkHealth();

  // 供 Playwright 验收与手工调试使用的稳定钩子。
  window.__h2m = {
    getState: () => ({
      busy: state.busy,
      filter: state.filter,
      jobId: state.jobId,
      hasResult: Boolean(state.lastResult),
      selectionStash: state.selectionStash,
      htmlSnapshotLength: state.htmlSnapshot ? state.htmlSnapshot.length : 0,
      markdown: els.mdSource.value,
      previewHtml: els.preview.innerHTML,
      dropped: state.lastResult?.dropped ?? [],
      sanitizations: state.lastResult?.sanitizations ?? [],
      consistency: checkPreviewConsistency(els.mdSource.value, els.preview),
    }),
    startConversion,
    cancelConversion,
    loadSample,
    restoreOriginalHtml,
    renderMarkdownToHtml,
  };
}

init();
