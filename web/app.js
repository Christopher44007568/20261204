"use strict";

const $ = (selector) => document.querySelector(selector);
const sourceEl = $("#source");
const previewFrame = $("#previewFrame");
const sampleList = $("#sampleList");
const findingList = $("#findingList");
const findingCount = $("#findingCount");
const statusDot = $("#statusDot");
const statusText = $("#statusText");
const autoPreview = $("#autoPreview");
const diffOriginal = $("#originalDiff");
const diffSanitized = $("#sanitizedDiff");

const CLIENT_TIMEOUT_MS = 5400;
const DEBOUNCE_MS = 680;

const state = {
  samples: [],
  activeSample: null,
  revision: 0,
  previewOpen: true,
  debounceTimer: null,
  inflight: new Map(),
  lastSubmittedSource: null,
  lastResult: null,
  archive: [],
  currentTrace: null,
  conflict: null,
  closedSource: null,
};

function setStatus(kind, text) {
  statusDot.className = `status-dot ${kind}`;
  statusText.textContent = text;
}

function updateCharCount() {
  $("#charCount").textContent = sourceEl.value.length.toLocaleString("zh-CN");
}

function setDirty(isDirty, label) {
  const pill = $("#dirtyState");
  pill.textContent = label || (isDirty ? "有未预览修改" : "已同步");
  pill.classList.toggle("dirty", Boolean(isDirty));
}

async function loadSamples() {
  try {
    const response = await fetch("/api/samples");
    if (!response.ok) throw new Error(`samples HTTP ${response.status}`);
    const payload = await response.json();
    state.samples = payload.samples || [];
    renderSampleList();
    const first = state.samples[0];
    if (first && !sourceEl.value) {
      loadSample(first, false);
      setTimeout(runPreview, 0);
    }
  } catch (error) {
    sampleList.textContent = "样例加载失败，可直接输入 Markdown。";
    setStatus("error", "样例接口不可用");
    console.error(error);
  }
}

function renderSampleList() {
  sampleList.replaceChildren();
  for (const sample of state.samples) {
    const button = document.createElement("button");
    button.type = "button";
    button.className = "sample-card";
    button.dataset.sampleId = sample.id;
    button.setAttribute("aria-label", `载入样例：${sample.title}`);

    const top = document.createElement("div");
    top.className = "sample-top";
    const title = document.createElement("span");
    title.className = "sample-title";
    title.textContent = sample.title;
    const severity = document.createElement("span");
    severity.className = `sev sev-${sample.severity || "info"}`;
    severity.textContent = (sample.severity || "info").toUpperCase();
    top.append(title, severity);

    const description = document.createElement("p");
    description.className = "sample-desc";
    description.textContent = sample.description;
    button.append(top, description);
    button.addEventListener("click", () => loadSample(sample));
    sampleList.append(button);
  }
}

function loadSample(sample, preview = true) {
  state.activeSample = sample.id;
  sourceEl.value = sample.markdown;
  sourceEl.scrollTop = 0;
  updateCharCount();
  setDirty(true, "已载入样例，等待预览");
  for (const card of sampleList.querySelectorAll(".sample-card")) {
    card.classList.toggle("active", card.dataset.sampleId === sample.id);
  }
  if (state.previewOpen) {
    if (preview) runPreview();
  }
}

function schedulePreview() {
  if (!state.previewOpen || !autoPreview.checked) return;
  clearTimeout(state.debounceTimer);
  state.debounceTimer = setTimeout(runPreview, DEBOUNCE_MS);
}

async function runPreview(options = {}) {
  if (!state.previewOpen && !options.forceOpen) return;
  if (!state.previewOpen && options.forceOpen) openPreview(false);

  const source = sourceEl.value;
  if (!source.trim()) {
    state.lastResult = null;
    state.lastSubmittedSource = "";
    previewFrame.hidden = true;
    previewFrame.removeAttribute("srcdoc");
    $("#previewEmpty").hidden = false;
    $("#previewEmpty").querySelector("h3").textContent = "输入内容后生成安全预览";
    setStatus("idle", "等待内容");
    renderFindings([]);
    renderDiff("", "");
    return;
  }

  const revision = String(++state.revision);
  const previousHash = state.lastResult?.sourceHash || "";
  const sentAt = Math.round(performance.now());
  const payload = {
    source,
    revision,
    previousHash,
    clientSentAt: sentAt,
  };

  setStatus("busy", "Go 代理清洗中…");
  $("#previewEmpty").hidden = true;
  $("#previewClosed").hidden = true;
  state.lastSubmittedSource = source;
  const controller = new AbortController();
  const timer = setTimeout(() => {
    controller.abort("client-timeout");
    recordTimeout(revision, source, payload, sentAt);
  }, CLIENT_TIMEOUT_MS);
  state.inflight.set(revision, { controller, source, payload, sentAt });

  try {
    const response = await fetch("/api/preview", {
      method: "POST",
      headers: { "Content-Type": "application/json; charset=utf-8" },
      body: JSON.stringify(payload),
      signal: controller.signal,
    });
    clearTimeout(timer);
    const requestIdHeader = response.headers.get("X-Request-Id");
    let body;
    const rawBody = await response.text();
    try {
      body = JSON.parse(rawBody);
    } catch {
      body = { error: rawBody || "响应不是有效 JSON" };
    }
    const entry = {
      revision,
      source,
      payload,
      response,
      body,
      requestId: body.requestId || requestIdHeader || `client-${revision}`,
      receivedAt: Date.now(),
      status: response.status,
      timedOut: false,
      conflict: revision !== String(state.revision),
    };
    archiveEntry(entry);
    state.inflight.delete(revision);

    if (!response.ok) {
      setStatus("error", `代理返回 HTTP ${response.status}`);
      showTrace(entry);
      return;
    }
    if (revision !== String(state.revision)) {
      const conflict = registerConflict(entry);
      if (conflict) {
        showTrace(entry);
        setStatus("busy", "检测到矛盾响应，已保留两份来源");
      } else {
        setStatus("busy", "旧响应已归档，等待最新结果");
      }
      return;
    }
    renderResult(entry);
  } catch (error) {
    clearTimeout(timer);
    state.inflight.delete(revision);
    if (controller.signal.reason === "preview-closed") return;
    if (controller.signal.reason === "client-timeout") {
      if (!state.archive.some((item) => item.revision === revision && item.timedOut)) {
        recordTimeout(revision, source, payload, sentAt);
      }
      return;
    }
    if (error?.name === "AbortError" || String(error?.message).includes("abort")) {
      if (!state.archive.some((item) => item.revision === revision && item.timedOut)) {
        recordTimeout(revision, source, payload, sentAt);
      }
      return;
    }
    setStatus("error", "预览请求失败");
    const entry = {
      revision,
      source,
      payload,
      response: null,
      body: { error: String(error) },
      requestId: `client-${revision}`,
      receivedAt: Date.now(),
      status: 0,
      timedOut: false,
      networkError: true,
      conflict: revision !== String(state.revision),
    };
    archiveEntry(entry);
    showTrace(entry);
  }
}

function renderResult(entry) {
  const body = entry.body;
  state.lastResult = body;
  const contradictory = findContradictoryEntry(entry);
  if (contradictory) state.conflict = { first: contradictory, second: entry };
  if (!contradictory && state.conflict?.second?.source !== entry.source) state.conflict = null;
  previewFrame.hidden = false;
  $("#previewEmpty").hidden = true;
  $("#previewClosed").hidden = true;
  $("#previewEmpty").querySelector("h3").textContent = "安全预览尚未生成";
  previewFrame.srcdoc = buildPreviewDocument(body.html || "", body.requestId);
  previewFrame.dataset.requestId = body.requestId || "";
  setStatus(contradictory ? "busy" : "ok",
    contradictory ? "预览完成 · 矛盾响应已保留两份来源" : statusLine(body));
  setDirty(false, `已同步 · ${body.requestId?.slice(0, 8) || "完成"}`);
  renderFindings(body.findings || []);
  renderDiff(body.sources?.original || "", body.sources?.sanitized || "");
  showTrace(entry);
  updateActiveSample(entry.source);
}

function statusLine(body) {
  const parts = [];
  const total = body.timings?.totalMs;
  if (Number.isFinite(total)) parts.push(`${total} ms`);
  const findings = body.findings?.length || 0;
  parts.push(`${findings} 项拦截`);
  const reused = body.scan?.reusedBlocks;
  if (reused) parts.push(`${reused} 个片段复用`);
  return parts.join(" · ");
}

function buildPreviewDocument(html, requestId) {
  return `<!doctype html><html lang="zh-CN"><head><meta charset="utf-8">
    <meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'self'; img-src https: http: data:; base-uri 'none'; form-action 'none'">
    <meta name="referrer" content="no-referrer">
    <link rel="stylesheet" href="${escapeHTML(location.origin)}/preview.css"></head><body>
    ${html || "<p></p>"}
    <div class="preview-note">隔离预览 · 请求 ${escapeHTML(requestId || "")} · 不允许脚本执行</div>
    </body></html>`;
}

function escapeHTML(value) {
  return String(value).replace(/[&<>"']/g, (character) => ({
    "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;",
  })[character]);
}

function renderFindings(findings) {
  findingList.replaceChildren();
  findingCount.textContent = String(findings.length);
  if (!findings.length) {
    const empty = document.createElement("p");
    empty.className = "muted small";
    empty.textContent = "预览后在此列出被移除的标签、事件属性和危险 URL。";
    findingList.append(empty);
    return;
  }
  for (const item of findings) {
    const row = document.createElement("div");
    row.className = "finding-item";
    const kind = document.createElement("span");
    kind.className = `finding-kind kind-${item.severity || "medium"}`;
    kind.textContent = severityLabel(item.severity);
    const content = document.createElement("div");
    const message = document.createElement("div");
    message.className = "finding-msg";
    const line = document.createElement("span");
    line.className = "finding-line";
    line.textContent = `L${item.line} `;
    message.append(line, document.createTextNode(item.message || item.kind));
    const original = document.createElement("div");
    original.className = "finding-orig";
    original.textContent = item.original || "";
    content.append(message, original);
    const action = document.createElement("span");
    action.className = "finding-action";
    action.textContent = item.action || "已清洗";
    row.append(kind, content, action);
    findingList.append(row);
  }
}

function severityLabel(severity) {
  return { critical: "严重", high: "高危", medium: "中危", info: "提示" }[severity] || "清洗";
}

function renderDiff(original, sanitized) {
  $("#originalMeta").textContent = `${original.length} 字符`;
  $("#sanitizedMeta").textContent = `${sanitized.length} 字符`;
  const originalLines = original.split("\n");
  const sanitizedLines = prettyHTML(sanitized).split("\n");
  const originalSet = new Set(originalLines.map((line) => line.trimEnd()));
  const sanitizedSet = new Set(sanitizedLines.map((line) => line.trimEnd()));
  renderDiffColumn(diffOriginal, originalLines, sanitizedSet, "removed");
  renderDiffColumn(diffSanitized, sanitizedLines, originalSet, "added");
}

function prettyHTML(value) {
  return value.replace(/></g, ">\n<").replace(/^\s+|\s+$/g, "");
}

function renderDiffColumn(target, lines, comparison, className) {
  target.replaceChildren();
  const fragment = document.createDocumentFragment();
  for (const line of lines) {
    const row = document.createElement("span");
    row.className = "diff-line";
    if (!comparison.has(line.trimEnd())) row.classList.add(className);
    row.textContent = line || " ";
    fragment.append(row);
  }
  target.append(fragment);
}

function updateActiveSample(source) {
  let active = null;
  for (const sample of state.samples) {
    if (sample.markdown === source) {
      active = sample.id;
      break;
    }
  }
  state.activeSample = active;
  for (const card of sampleList.querySelectorAll(".sample-card")) {
    card.classList.toggle("active", card.dataset.sampleId === active);
  }
}

function archiveEntry(entry) {
  state.archive.push(entry);
  if (state.archive.length > 20) state.archive.shift();
  $("#traceBadge").textContent = String(state.archive.length);
}

function recordTimeout(revision, source, payload, sentAt) {
  if (state.archive.some((item) => item.revision === revision && item.timedOut)) return;
  const entry = {
    revision,
    source,
    payload,
    response: null,
    body: {
      error: "client timeout while waiting for Go preview proxy",
      timings: { timeoutMs: CLIENT_TIMEOUT_MS, clientClockMs: sentAt },
    },
    requestId: `client-timeout-${revision}`,
    receivedAt: Date.now(),
    status: 0,
    timedOut: true,
    conflict: revision !== String(state.revision),
  };
  archiveEntry(entry);
  showTrace(entry);
  setStatus("error", `请求超时 · 保持上一份预览`);
  setDirty(true, "超时未替换正文或预览");
}

function registerConflict(entry) {
  const contradictory = findContradictoryEntry(entry);
  const newer = state.archive.find((item) =>
    item.requestId !== entry.requestId &&
    Number(item.revision) > Number(entry.revision) &&
    !item.timedOut &&
    item.source !== entry.source
  );
  const other = contradictory || newer;
  if (!other) return false;
  state.conflict = { first: other, second: entry };
  return true;
}

function findContradictoryEntry(entry) {
  const hash = entry.body?.sourceHash;
  if (!hash) return null;
  return state.archive.find((item) => {
    if (item.requestId === entry.requestId || item.timedOut) return false;
    if (item.source !== entry.source) return false;
    return Boolean(item.body?.sourceHash) && item.body.sourceHash !== hash;
  }) || null;
}

function showTrace(entry) {
  state.currentTrace = entry;
  $("#traceEmpty").hidden = true;
  $("#traceContent").hidden = false;

  const body = entry.body || {};
  $("#traceRequestId").textContent = entry.requestId || "—";
  const timing = body.timings || {};
  const total = entry.timedOut ? CLIENT_TIMEOUT_MS : timing.totalMs;
  const timeout = timing.timeoutMs || CLIENT_TIMEOUT_MS;
  $("#traceTiming").textContent = Number.isFinite(total)
    ? `${total} / ${timeout} ms`
    : `HTTP ${entry.status || "network error"}`;
  $("#traceReuse").textContent = body.scan
    ? `${body.scan.reusedBlocks || 0} / ${body.scan.totalBlocks || 0}`
    : "无分片数据";
  $("#traceFindings").textContent = String(body.findings?.length || 0);

  const timedOut = entry.timedOut || entry.status === 504 ||
    (entry.status === 0 && !entry.networkError);
  $("#timeoutCard").hidden = !timedOut;
  $("#conflictCard").hidden = !state.conflict;
  renderConflictSources();
  $("#curlSample").textContent = buildCurl(entry);
  renderFragments(body.scan);
  $("#traceJson").textContent = JSON.stringify(diagnosticPayload(entry), null, 2);

  $("#traceBadge").textContent = String(state.archive.length);
}

function renderConflictSources() {
  const host = $("#conflictSources");
  if (!host) return;
  host.replaceChildren();
  if (!state.conflict) return;
  for (const [label, entry] of [["来源 A", state.conflict.first], ["来源 B", state.conflict.second]]) {
    if (!entry) continue;
    const block = document.createElement("div");
    block.className = "conflict-source";
    const title = document.createElement("span");
    title.textContent = `${label} · ${entry.requestId || "unknown"} · rev ${entry.revision}`;
    const preview = document.createElement("pre");
    preview.textContent = truncateText(entry.source, 900);
    block.append(title, preview);
    host.append(block);
  }
}

function renderFragments(scan) {
  const host = $("#fragmentList");
  host.replaceChildren();
  if (!scan?.fragments?.length) {
    const empty = document.createElement("p");
    empty.className = "muted small";
    empty.textContent = "当前响应没有可核对的分片记录。";
    host.append(empty);
    return;
  }
  for (const fragment of scan.fragments) {
    const row = document.createElement("div");
    row.className = "fragment-row";
    const index = document.createElement("span");
    index.className = "frag-index";
    index.textContent = `#${fragment.index + 1}`;
    const kind = document.createElement("span");
    kind.textContent = fragment.kind;
    const hash = document.createElement("code");
    hash.textContent = fragment.hash;
    const status = document.createElement("span");
    status.className = `frag-status ${fragment.status}`;
    status.textContent = fragment.status === "reused" ? "复用" : "重扫";
    row.append(index, kind, hash, status);
    if (fragment.summary) row.title = fragment.summary;
    host.append(row);
  }
}

function diagnosticPayload(entry) {
  const body = entry.body || {};
  const copy = {};
  for (const [key, value] of Object.entries(body)) {
    if (key === "html") {
      copy.html = `${String(value).length} bytes of sanitized HTML`;
    } else if (key === "sources" && value) {
      copy.sources = {
        original: `${String(value.original || "").length} bytes retained`,
        sanitized: `${String(value.sanitized || "").length} bytes retained`,
        originalPreview: truncateText(value.original || "", 320),
      };
    } else {
      copy[key] = value;
    }
  }
  copy.transport = {
    status: entry.status,
    timedOut: entry.timedOut,
    revision: entry.revision,
    receivedAt: new Date(entry.receivedAt).toISOString(),
    sourceBytes: entry.source.length,
  };
  return copy;
}

function truncateText(value, limit) {
  const text = String(value || "");
  return text.length > limit ? `${text.slice(0, limit)}\n… (${text.length} chars total)` : text;
}

function buildCurl(entry) {
  const endpoint = `${location.origin}/api/preview`;
  const body = JSON.stringify(entry.payload || {
    source: entry.source,
    revision: entry.revision,
  }, null, 2);
  return [
    `curl -i --max-time ${Math.ceil(CLIENT_TIMEOUT_MS / 1000)} \\`,
    `  -X POST ${shellQuote(endpoint)} \\`,
    "  -H 'Content-Type: application/json' \\",
    `  --data-binary ${shellQuote(body)}`,
  ].join("\n");
}

function shellQuote(value) {
  return `'${String(value).replace(/'/g, `'\\''`)}'`;
}

function closePreview() {
  state.closedSource = sourceEl.value;
  state.previewOpen = false;
  clearTimeout(state.debounceTimer);
  for (const [, pending] of state.inflight) pending.controller.abort("preview-closed");
  state.inflight.clear();
  previewFrame.hidden = true;
  previewFrame.removeAttribute("srcdoc");
  $("#previewEmpty").hidden = true;
  $("#previewClosed").hidden = false;
  setStatus("closed", "预览已关闭 · 正文未修改");
  setDirty(false, "预览关闭，正文本地保留");
  $("#closeBtn").textContent = "打开预览";
}

function openPreview(run = true) {
  const sourceUnchanged = state.closedSource === sourceEl.value;
  state.previewOpen = true;
  $("#previewClosed").hidden = true;
  $("#closeBtn").textContent = "关闭预览";
  if (state.lastResult && sourceUnchanged) {
    previewFrame.hidden = false;
    previewFrame.srcdoc = buildPreviewDocument(state.lastResult.html || "", state.lastResult.requestId);
    setStatus("ok", `已恢复快照 · 正文未修改`);
  } else {
    previewFrame.hidden = true;
    $("#previewEmpty").hidden = false;
  }
  if (run) runPreview();
}

sourceEl.addEventListener("input", () => {
  updateCharCount();
  setDirty(true, "有未预览修改");
  updateActiveSample(sourceEl.value);
  schedulePreview();
});

sourceEl.addEventListener("keydown", (event) => {
  if ((event.ctrlKey || event.metaKey) && event.key === "Enter") {
    event.preventDefault();
    runPreview();
  }
});

$("#refreshBtn").addEventListener("click", () => runPreview());
$("#closeBtn").addEventListener("click", () => {
  if (state.previewOpen) closePreview();
  else openPreview(true);
});
$("#reopenBtn").addEventListener("click", () => openPreview(true));

autoPreview.addEventListener("change", () => {
  if (autoPreview.checked && state.previewOpen) runPreview();
});

$("#clearBtn").addEventListener("click", () => {
  sourceEl.value = "";
  state.activeSample = null;
  state.lastResult = null;
  updateCharCount();
  updateActiveSample("");
  setDirty(true, "已清空，等待输入");
  previewFrame.hidden = true;
  previewFrame.removeAttribute("srcdoc");
  $("#previewEmpty").hidden = false;
  $("#previewEmpty").querySelector("h3").textContent = "输入内容后生成安全预览";
  renderFindings([]);
  renderDiff("", "");
  setStatus("idle", "等待内容");
  sourceEl.focus();
});

for (const tab of document.querySelectorAll(".tab")) {
  tab.addEventListener("click", () => {
    for (const item of document.querySelectorAll(".tab")) item.classList.toggle("active", item === tab);
    for (const panel of document.querySelectorAll(".tab-panel")) {
      panel.classList.toggle("active", panel.id === `tab-${tab.dataset.tab}`);
    }
  });
}

$("#copyCurlBtn").addEventListener("click", async () => {
  if (!state.currentTrace) return;
  try {
    await navigator.clipboard.writeText(buildCurl(state.currentTrace));
    $("#copyCurlBtn").textContent = "已复制";
    setTimeout(() => { $("#copyCurlBtn").textContent = "复制 cURL"; }, 1400);
  } catch {
    $("#copyCurlBtn").textContent = "复制失败";
  }
});

$("#downloadTraceBtn").addEventListener("click", () => {
  if (!state.currentTrace) return;
  const trace = {
    current: diagnosticPayload(state.currentTrace),
    conflict: state.conflict ? {
      first: diagnosticPayload(state.conflict.first),
      second: state.conflict.second ? diagnosticPayload(state.conflict.second) : null,
    } : null,
    archive: state.archive.map(diagnosticPayload),
  };
  const blob = new Blob([JSON.stringify(trace, null, 2)], { type: "application/json" });
  const url = URL.createObjectURL(blob);
  const link = document.createElement("a");
  link.href = url;
  link.download = `preview-trace-${state.currentTrace.requestId || "sample"}.json`;
  link.click();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
});

updateCharCount();
loadSamples();
