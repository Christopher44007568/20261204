"use strict";

const MAX_UPLOAD = 8 * 1024 * 1024;
const CHECK_DEFS = [
  { key: "scripts", label: "脚本节点" },
  { key: "events", label: "事件处理器" },
  { key: "external-images", label: "外部图片引用" },
  { key: "external-fonts", label: "外部字体引用" },
  { key: "embedded-content", label: "嵌入内容" },
  { key: "external-links", label: "外部导航链接" },
];

const CATEGORY_LABELS = {
  scripts: "脚本",
  events: "事件",
  "external-images": "外部图片",
  "external-fonts": "外部字体",
  "embedded-content": "嵌入内容",
  "external-links": "外部链接",
};

const MALICIOUS_SAMPLE = `<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" viewBox="0 0 800 600" width="800" height="600">
  <title>Risk sample</title>
  <script>window.top.location = "https://attacker.invalid"</script>
  <style>
    @import url("https://fonts.invalid/remote.css");
    @font-face { font-family: Remote; src: url("https://fonts.invalid/remote.woff2"); }
    .glow { filter: url(https://images.invalid/filter.svg); }
  </style>
  <defs>
    <linearGradient id="sky" x1="0" y1="0" x2="1" y2="1">
      <stop offset="0" stop-color="#d9f39a"/>
      <stop offset="1" stop-color="#7dba6b"/>
    </linearGradient>
  </defs>
  <rect width="800" height="600" fill="#f4f0e4"/>
  <circle cx="405" cy="282" r="172" fill="url(#sky)" onclick="alert('event')"/>
  <path d="M210 425 C310 300 490 300 590 425 C500 510 300 510 210 425 Z" fill="#1e2a22" onload="alert('event')"/>
  <circle cx="342" cy="258" r="38" fill="#f4f0e4"/>
  <circle cx="470" cy="258" r="38" fill="#f4f0e4"/>
  <circle cx="342" cy="258" r="17" fill="#1e2a22"/>
  <circle cx="470" cy="258" r="17" fill="#1e2a22"/>
  <image xlink:href="https://tracker.invalid/pixel.png" x="700" y="520" width="48" height="32"/>
  <a href="https://attacker.invalid"><text x="405" y="570" text-anchor="middle" font-family="monospace" font-size="14">EXTERNAL LINK</text></a>
</svg>`;

const SAFE_SAMPLE = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 760 560" width="760" height="560">
  <title>Safe geometric sample</title>
  <defs>
    <linearGradient id="lime" x1="0" y1="0" x2="1" y2="1">
      <stop offset="0" stop-color="#e9ffb4"/>
      <stop offset="1" stop-color="#83b64d"/>
    </linearGradient>
    <pattern id="grid" width="32" height="32" patternUnits="userSpaceOnUse">
      <path d="M 32 0 L 0 0 0 32" fill="none" stroke="#263128" stroke-opacity=".12" stroke-width="1"/>
    </pattern>
  </defs>
  <rect width="760" height="560" fill="#f4f0e4"/>
  <rect width="760" height="560" fill="url(#grid)"/>
  <rect x="40" y="40" width="680" height="480" rx="28" fill="#fffef8" stroke="#263128" stroke-width="2"/>
  <circle cx="380" cy="270" r="168" fill="url(#lime)" stroke="#263128" stroke-width="2"/>
  <path d="M210 300 L302 392 L548 146" fill="none" stroke="#263128" stroke-width="32" stroke-linecap="square"/>
  <circle cx="620" cy="98" r="20" fill="#c9f268" stroke="#263128" stroke-width="2"/>
</svg>`;

const state = {
  mode: "preview",
  upload: null,
  result: null,
  findings: [],
  checks: CHECK_DEFS.map((entry) => ({
    key: entry.key,
    label: entry.label,
    status: "waiting",
    issueCount: 0,
    message: "等待安全检查",
  })),
  phase: "idle",
  error: "",
  retryCount: 0,
  view: {
    zoom: 1,
    panX: 0,
    panY: 0,
    fitWidth: 1,
    fitHeight: 1,
    stageWidth: 1,
    stageHeight: 1,
  },
  toastTimer: 0,
};

const ui = {
  fileInput: document.getElementById("fileInput"),
  dropZone: document.getElementById("dropZone"),
  chooseButton: document.getElementById("chooseButton"),
  maliciousSample: document.getElementById("maliciousSample"),
  safeSample: document.getElementById("safeSample"),
  fileCard: document.getElementById("fileCard"),
  fileName: document.getElementById("fileName"),
  fileSize: document.getElementById("fileSize"),
  scanSummary: document.getElementById("scanSummary"),
  checkList: document.getElementById("checkList"),
  checksFootnote: document.getElementById("checksFootnote"),
  findingsCard: document.getElementById("findingsCard"),
  findingCount: document.getElementById("findingCount"),
  findingList: document.getElementById("findingList"),
  gatePanel: document.getElementById("gatePanel"),
  gateTitle: document.getElementById("gateTitle"),
  gateCopy: document.getElementById("gateCopy"),
  retryButton: document.getElementById("retryButton"),
  scanProgress: document.getElementById("scanProgress"),
  previewPanel: document.getElementById("previewPanel"),
  exportOnlyPanel: document.getElementById("exportOnlyPanel"),
  exportOnlyButton: document.getElementById("exportOnlyButton"),
  previewStage: document.getElementById("previewStage"),
  isolatedFrame: document.getElementById("isolatedFrame"),
  stageEmpty: document.getElementById("stageEmpty"),
  canvasLabel: document.getElementById("canvasLabel"),
  canvasTitle: document.getElementById("canvasTitle"),
  canvasMeta: document.getElementById("canvasMeta"),
  zoomReadout: document.getElementById("zoomReadout"),
  zoomOut: document.getElementById("zoomOut"),
  zoomIn: document.getElementById("zoomIn"),
  fitView: document.getElementById("fitView"),
  resetPan: document.getElementById("resetPan"),
  exportCard: document.getElementById("exportCard"),
  exportButton: document.getElementById("exportButton"),
  auditCard: document.getElementById("auditCard"),
  requestId: document.getElementById("requestId"),
  sourceHash: document.getElementById("sourceHash"),
  cleanHash: document.getElementById("cleanHash"),
  retryState: document.getElementById("retryState"),
  systemState: document.getElementById("systemState"),
  pulseDot: document.querySelector(".pulse-dot"),
  toast: document.getElementById("toast"),
  clock: document.getElementById("clock"),
};

const modeInputs = Array.from(document.querySelectorAll('input[name="viewMode"]'));

function formatBytes(bytes) {
  if (!Number.isFinite(bytes) || bytes <= 0) return "0 KB";
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(2)} MB`;
}

function setSystemState(text, busy) {
  ui.systemState.textContent = text;
  ui.pulseDot.classList.toggle("busy", Boolean(busy));
}

function showToast(message, error = false) {
  window.clearTimeout(state.toastTimer);
  ui.toast.textContent = message;
  ui.toast.classList.toggle("error", error);
  ui.toast.hidden = false;
  state.toastTimer = window.setTimeout(() => {
    ui.toast.hidden = true;
  }, 4200);
}

function element(tag, className, text) {
  const node = document.createElement(tag);
  if (className) node.className = className;
  if (text !== undefined) node.textContent = text;
  return node;
}

function checkStatusText(check) {
  switch (check.status) {
    case "clear":
      return "CLEAR";
    case "remediated":
      return `REMOVED ${check.issueCount}`;
    case "failed":
      return "FAILED";
    case "working":
      return "VERIFY";
    default:
      return "WAIT";
  }
}

function renderFileCard() {
  if (!state.upload) {
    ui.fileCard.hidden = true;
    return;
  }
  ui.fileCard.hidden = false;
  ui.fileName.textContent = state.upload.source.name;
  ui.fileName.title = state.upload.source.name;
  ui.fileSize.textContent = formatBytes(state.upload.source.size);
}

function renderChecks() {
  const fragment = document.createDocumentFragment();
  for (const check of state.checks) {
    const item = element("li", "check-item");
    item.dataset.status = check.status;
    const indicator = element("span", "check-indicator", check.status === "clear" || check.status === "remediated" ? "✓" : check.status === "failed" ? "!" : "·");
    indicator.setAttribute("aria-hidden", "true");
    const copy = element("div", "check-copy");
    copy.append(element("p", "check-label", check.label));
    copy.append(element("p", "check-message", check.message || "等待安全检查"));
    const tag = element("span", "check-tag", checkStatusText(check));
    item.append(indicator, copy, tag);
    fragment.append(item);
  }
  ui.checkList.replaceChildren(fragment);
}

function renderFindings() {
  if (!state.findings.length) {
    ui.findingsCard.hidden = true;
    ui.findingCount.textContent = "0";
    ui.findingList.replaceChildren();
    return;
  }
  ui.findingsCard.hidden = false;
  ui.findingCount.textContent = String(state.findings.length);
  const fragment = document.createDocumentFragment();
  for (const finding of state.findings) {
    const item = element("li", "finding-item");
    const title = element("p", "finding-title");
    const dot = element("span", `severity-dot ${finding.severity === "high" ? "high" : ""}`);
    dot.setAttribute("aria-hidden", "true");
    title.append(dot, element("span", "", finding.title));
    const detail = element("p", "finding-detail");
    detail.textContent = `${CATEGORY_LABELS[finding.category] || "风险"} · ${finding.detail}`;
    item.append(title, detail);
    fragment.append(item);
  }
  ui.findingList.replaceChildren(fragment);
}

function renderSummary() {
  const sum = state.checks.reduce((total, check) => total + (check.issueCount || 0), 0);
  ui.scanSummary.className = "summary-badge";
  if (state.phase === "inspecting") {
    ui.scanSummary.textContent = "逐项核验中";
    ui.scanSummary.classList.add("working");
    return;
  }
  if (state.phase === "confirmed") {
    if (sum > 0) {
      ui.scanSummary.textContent = `${sum} 项风险已处置`;
      ui.scanSummary.classList.add("risk");
    } else {
      ui.scanSummary.textContent = "全部通过";
      ui.scanSummary.classList.add("clean");
    }
    return;
  }
  if (state.phase === "partial" || state.phase === "error") {
    ui.scanSummary.textContent = "检查未完成";
    ui.scanSummary.classList.add("failed");
    return;
  }
  ui.scanSummary.textContent = "等待文件";
}

function renderChecksFootnote() {
  if (state.phase === "inspecting") {
    ui.checksFootnote.textContent = "Go 本地服务正在独立请求中核验脚本、事件、外部图片与字体引用。";
    return;
  }
  if (state.phase === "confirmed") {
    ui.checksFootnote.textContent = "检查完成。只有清洗后确认的节点会被送入隔离画布。";
    return;
  }
  if (state.phase === "partial" || state.phase === "error") {
    ui.checksFootnote.textContent = "部分检查未完成；已成功的检查与处置明细仍被保留，可使用稳定幂等键重试。";
    return;
  }
  ui.checksFootnote.textContent = "脚本、事件、外部图片、外部字体与嵌入内容会逐项核验。";
}

function renderGate() {
  const confirmed = state.phase === "confirmed" && state.result && state.result.confirmed;
  ui.scanProgress.hidden = state.phase !== "inspecting";
  ui.retryButton.hidden = !(state.phase === "partial" || state.phase === "error");
  ui.retryButton.disabled = Boolean(state.upload && state.upload.scanInFlight);

  if (confirmed) {
    ui.gatePanel.hidden = true;
    return;
  }
  ui.gatePanel.hidden = false;
  switch (state.phase) {
    case "reading":
      ui.gateTitle.textContent = "正在读取本地文件";
      ui.gateCopy.textContent = "原始内容只保留在只读变量中，不会写入主页面 DOM。";
      break;
    case "inspecting":
      ui.gateTitle.textContent = "正在逐项检查";
      ui.gateCopy.textContent = "先核验脚本、事件、外部图片与字体引用；检查确认前，隔离画布不会载入任何 SVG。";
      break;
    case "partial":
      ui.gateTitle.textContent = "检查未全部完成";
      ui.gateCopy.textContent = state.error || "已成功的检查明细仍保留。请使用同一幂等键重试，不会重复应用结果。";
      break;
    case "error":
      ui.gateTitle.textContent = "检查请求未完成";
      ui.gateCopy.textContent = `${state.error || "网络请求失败"}。已成功的检查明细已保留，可安全重试。`;
      break;
    case "confirmed":
      ui.gateTitle.textContent = state.mode === "export" ? "已确认，可仅导出" : "检查完成";
      ui.gateCopy.textContent = "确认节点已准备好。模式切换只改变预览显示。";
      break;
    default:
      if (state.mode === "export") {
        ui.gateTitle.textContent = "仅导出模式";
        ui.gateCopy.textContent = "上传后先完成安全检查，再导出清洗文件；此模式不会创建可视预览。";
      } else {
        ui.gateTitle.textContent = "等待上传";
        ui.gateCopy.textContent = "文件会先在独立请求中完成安全检查；检查确认前，画布保持关闭。";
      }
  }
}

function renderAudit() {
  if (!state.result) {
    ui.auditCard.hidden = true;
    return;
  }
  ui.auditCard.hidden = false;
  ui.requestId.textContent = state.result.requestId || "—";
  ui.sourceHash.textContent = state.result.sha256 || "—";
  ui.sourceHash.title = state.result.sha256 || "";
  ui.cleanHash.textContent = state.result.sanitizedSha256 || "未生成（检查未完成）";
  ui.cleanHash.title = state.result.sanitizedSha256 || "";
  if (state.retryCount > 0) {
    ui.retryState.textContent = state.lastReplayed
      ? `稳定幂等键 · 第 ${state.retryCount} 次重试为缓存重放`
      : `稳定幂等键 · 已重试 ${state.retryCount} 次，结果替换而非追加`;
  } else {
    ui.retryState.textContent = "稳定幂等键 · 不重复生效";
  }
}

function renderExportState() {
  const confirmed = state.phase === "confirmed" && Boolean(state.result && state.result.confirmed && state.result.sanitizedSvg);
  ui.exportButton.disabled = !confirmed;
  ui.exportOnlyButton.disabled = !confirmed;
  ui.exportCard.hidden = !confirmed;
  if (confirmed) {
    const nodeCount = state.result.confirmedNodes || 0;
    ui.exportButton.textContent = `导出 ${nodeCount} 个确认节点`;
    ui.exportOnlyButton.textContent = "导出已确认文件";
  }
}

function renderSystemState() {
  const busy = state.phase === "inspecting" || state.phase === "reading";
  switch (state.phase) {
    case "reading":
      setSystemState("读取文件 · 原文件只读", true);
      break;
    case "inspecting":
      setSystemState("检查中 · 请求结果隔离", true);
      break;
    case "confirmed":
      setSystemState("检查完成 · 隔离画布已确认", false);
      break;
    case "partial":
    case "error":
      setSystemState("检查待重试 · 成功明细已保留", false);
      break;
    default:
      setSystemState("本地隔离服务 · 就绪", false);
  }
}

function renderAll() {
  renderFileCard();
  renderChecks();
  renderFindings();
  renderSummary();
  renderChecksFootnote();
  renderAudit();
  renderExportState();
  renderSystemState();
  renderGate();
  applyMode();
}

function setMode(mode) {
  if (mode !== "preview" && mode !== "export") return;
  state.mode = mode;
  for (const input of modeInputs) {
    input.checked = input.value === mode;
  }
  applyMode();
}

function applyMode() {
  const confirmed = state.phase === "confirmed" && state.result && state.result.confirmed;
  if (state.mode === "preview" && confirmed) {
    ui.previewPanel.hidden = false;
    ui.exportOnlyPanel.hidden = true;
    ui.gatePanel.hidden = true;
    ensurePreviewFrame();
  } else if (state.mode === "export" && confirmed) {
    ui.previewPanel.hidden = true;
    ui.exportOnlyPanel.hidden = false;
    ui.gatePanel.hidden = true;
    clearPreviewFrame();
  } else {
    ui.previewPanel.hidden = true;
    ui.exportOnlyPanel.hidden = true;
  }
}

function mergeChecks(previous, incoming) {
  if (!Array.isArray(incoming)) return previous;
  const previousByKey = new Map(previous.map((check) => [check.key, check]));
  return CHECK_DEFS.map((definition) => {
    const oldCheck = previousByKey.get(definition.key);
    const fresh = incoming.find((check) => check.key === definition.key);
    if (!fresh) return oldCheck || {
      key: definition.key,
      label: definition.label,
      status: "failed",
      issueCount: 0,
      message: "检查结果缺失",
    };
    if (fresh.status === "failed" && oldCheck &&
      (oldCheck.status === "clear" || oldCheck.status === "remediated")) {
      return oldCheck;
    }
    return { ...definition, ...fresh, label: fresh.label || definition.label };
  });
}

function mergeFindings(previous, incoming) {
  const merged = new Map();
  for (const finding of [...previous, ...(Array.isArray(incoming) ? incoming : [])]) {
    const key = `${finding.category}\u0000${finding.title}\u0000${finding.detail}`;
    merged.set(key, finding);
  }
  return Array.from(merged.values()).slice(0, 120);
}

async function digestText(text) {
  const bytes = new TextEncoder().encode(text);
  if (globalThis.crypto && crypto.subtle && crypto.subtle.digest) {
    const digest = await crypto.subtle.digest("SHA-256", bytes);
    return Array.from(new Uint8Array(digest), (value) => value.toString(16).padStart(2, "0")).join("");
  }
  let first = 0x811c9dc5;
  let second = 0x9e3779b9;
  for (const value of bytes) {
    first = Math.imul(first ^ value, 0x01000193);
    second = Math.imul(second ^ value, 0x85ebca6b);
  }
  return `${(first >>> 0).toString(16).padStart(8, "0")}${(second >>> 0).toString(16).padStart(8, "0")}`;
}

function resetForUpload(upload) {
  state.upload = upload;
  state.result = null;
  state.findings = [];
  state.checks = CHECK_DEFS.map((entry) => ({
    key: entry.key,
    label: entry.label,
    status: "waiting",
    issueCount: 0,
    message: "等待安全检查",
  }));
  state.phase = "reading";
  state.error = "";
  state.retryCount = 0;
  state.lastReplayed = false;
  resetPreviewView();
  clearPreviewFrame();
  renderAll();
}

let selectionSequence = 0;

function validateSelectedFile(file) {
  if (!file) return "没有选择文件";
  if (!file.name || (!file.name.toLowerCase().endsWith(".svg") && file.type !== "image/svg+xml")) {
    return "只接受 .svg 或 image/svg+xml 文件";
  }
  if (file.size > MAX_UPLOAD) {
    return "SVG 超过 8 MB 限制";
  }
  return "";
}

async function readTextFile(file) {
  if (typeof file.text === "function") return file.text();
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => resolve(String(reader.result || ""));
    reader.onerror = () => reject(new Error("读取文件失败"));
    reader.readAsText(file);
  });
}

async function ingestFile(file) {
  const sequence = ++selectionSequence;
  const validation = validateSelectedFile(file);
  if (validation) {
    showToast(validation, true);
    ui.fileInput.value = "";
    return;
  }
  if (state.abortController) state.abortController.abort();
  let text;
  try {
    text = await readTextFile(file);
  } catch (error) {
    if (sequence === selectionSequence) showToast(error.message || "读取文件失败", true);
    return;
  }
  if (sequence !== selectionSequence) return;
  await ingestText(file.name, file.size, text, sequence);
  ui.fileInput.value = "";
}

async function ingestText(name, size, text, sequence) {
  if (!text || !text.trim()) {
    showToast("SVG 内容为空", true);
    return;
  }
  if (size > MAX_UPLOAD || text.length > MAX_UPLOAD) {
    showToast("SVG 超过 8 MB 限制", true);
    return;
  }
  const digest = await digestText(text);
  if (sequence !== selectionSequence) return;
  const source = Object.freeze({
    name: name || "upload.svg",
    size: Number(size) || new Blob([text]).size,
    text,
    key: `svg-v1:${digest}`,
    digest,
  });
  const upload = {
    id: `upload_${Date.now()}_${Math.random().toString(16).slice(2)}`,
    source,
    scanInFlight: false,
    scanToken: 0,
  };
  resetForUpload(upload);
  await runInspection(upload, false);
}

function isCurrentScan(upload, token) {
  return state.upload === upload && upload.scanToken === token;
}

async function runInspection(upload, isRetry) {
  if (!upload || state.upload !== upload || upload.scanInFlight) return;
  upload.scanInFlight = true;
  upload.scanToken += 1;
  const token = upload.scanToken;
  if (isRetry) {
    state.retryCount += 1;
    ui.retryState.textContent = `稳定幂等键 · 第 ${state.retryCount} 次重试进行中`;
  }

  state.phase = "inspecting";
  state.error = "";
  state.checks = state.checks.map((check) => {
    if (check.status === "clear" || check.status === "remediated") return check;
    return { ...check, status: "working", message: "正在核验" };
  });
  renderAll();

  const controller = new AbortController();
  state.abortController = controller;
  const timeout = window.setTimeout(() => controller.abort(), 30000);
  const body = new FormData();
  body.append("file", new Blob([upload.source.text], { type: "image/svg+xml" }), upload.source.name);
  body.append("key", upload.source.key);

  try {
    const response = await fetch("/api/inspect", {
      method: "POST",
      body,
      signal: controller.signal,
      credentials: "same-origin",
      headers: { Accept: "application/json" },
    });
    const replayed = response.headers.get("Idempotent-Replay") === "true";
    const payload = await response.json().catch(() => null);
    if (!response.ok) {
      const message = payload && payload.error && payload.error.message
        ? payload.error.message
        : `安全检查请求失败（HTTP ${response.status}）`;
      throw new Error(message);
    }
    if (!payload || !Array.isArray(payload.checks)) {
      throw new Error("安全检查返回格式无效");
    }
    if (!isCurrentScan(upload, token)) return;

    state.lastReplayed = replayed;
    state.result = payload;
    state.findings = mergeFindings(state.findings, payload.findings);
    state.checks = mergeChecks(state.checks, payload.checks);
    const requiredChecksPresent = CHECK_DEFS.every((definition) =>
      payload.checks.some((check) => check.key === definition.key &&
        check.status !== "failed" && check.status !== "waiting"));
    const complete = payload.confirmed === true && requiredChecksPresent &&
      payload.checks.every((check) => check.status !== "failed");
    if (complete && payload.sanitizedSvg) {
      state.phase = "confirmed";
      state.error = "";
      resetPreviewView();
      clearPreviewFrame();
    } else {
      state.phase = "partial";
      state.error = payload.error || "安全检查未全部完成；已成功的检查明细已保留。";
      clearPreviewFrame();
    }
    renderAll();
    if (state.phase === "confirmed") {
      showToast(state.checks.some((check) => check.issueCount > 0)
        ? "检查完成，风险项已移除；已生成隔离预览。"
        : "检查完成，未发现风险；已生成隔离预览。");
    }
  } catch (error) {
    if (!isCurrentScan(upload, token)) return;
    state.phase = "error";
    state.error = error.name === "AbortError" ? "安全检查请求超时或已中断" : (error.message || "安全检查请求失败");
    state.checks = state.checks.map((check) => check.status === "working"
      ? { ...check, status: "failed", message: "请求未完成，保留现有明细" }
      : check);
    clearPreviewFrame();
    renderAll();
    showToast(`${state.error}。成功明细已保留，可安全重试。`, true);
  } finally {
    window.clearTimeout(timeout);
    upload.scanInFlight = false;
    if (state.abortController === controller) state.abortController = null;
    if (isCurrentScan(upload, token)) renderGate();
  }
}

function retryInspection() {
  const upload = state.upload;
  if (!upload || upload.scanInFlight) return;
  if (state.phase !== "partial" && state.phase !== "error") return;
  runInspection(upload, true);
}

function buildIsolatedDocument(sanitizedSvg) {
  return `<!doctype html>
<html><head>
<meta charset="utf-8">
<meta http-equiv="Content-Security-Policy" content="default-src 'none'; script-src 'none'; style-src 'unsafe-inline'; img-src data:; font-src data:; connect-src 'none'; media-src 'none'; object-src 'none'; frame-src 'none'; form-action 'none'; base-uri 'none'">
<style>
html, body { width: 100%; height: 100%; margin: 0; overflow: hidden; background: transparent; }
body > svg { display: block !important; width: 100% !important; height: 100% !important; }
</style>
</head><body>${sanitizedSvg}</body></html>`;
}

function resetPreviewView() {
  state.view.zoom = 1;
  state.view.panX = 0;
  state.view.panY = 0;
}

function clearPreviewFrame() {
  ui.isolatedFrame.classList.remove("ready");
  ui.isolatedFrame.removeAttribute("srcdoc");
  delete ui.isolatedFrame.dataset.sanitizedHash;
}

function previewIsConfirmed() {
  return state.phase === "confirmed" &&
    state.result &&
    state.result.confirmed === true &&
    typeof state.result.sanitizedSvg === "string" &&
    state.result.sanitizedSvg.length > 0;
}

function ensurePreviewFrame() {
  if (state.mode !== "preview" || !previewIsConfirmed()) return;
  const data = state.result;
  if (ui.isolatedFrame.dataset.sanitizedHash !== data.sanitizedSha256) {
    ui.isolatedFrame.classList.remove("ready");
    ui.stageEmpty.hidden = true;
    ui.isolatedFrame.addEventListener("load", () => {
      window.requestAnimationFrame(() => {
        ui.isolatedFrame.classList.add("ready");
      });
    }, { once: true });
    ui.isolatedFrame.dataset.sanitizedHash = data.sanitizedSha256;
    ui.isolatedFrame.srcdoc = buildIsolatedDocument(data.sanitizedSvg);
  }
  ui.canvasTitle.textContent = "清洗后的确认画布";
  ui.canvasMeta.textContent = `逻辑画布 ${formatDimension(data.viewport.width)} × ${formatDimension(data.viewport.height)} · ${data.confirmedNodes || 0} 个确认节点`;
  computeCanvasFit();
  layoutCanvas();
  window.requestAnimationFrame(() => {
    computeCanvasFit();
    layoutCanvas();
  });
}

function formatDimension(value) {
  const number = Number(value);
  if (!Number.isFinite(number) || number <= 0) return "—";
  return Math.abs(number - Math.round(number)) < 0.01 ? String(Math.round(number)) : number.toFixed(1);
}

function computeCanvasFit() {
  const stageWidth = Math.max(1, ui.previewStage.clientWidth);
  const stageHeight = Math.max(1, ui.previewStage.clientHeight);
  state.view.stageWidth = stageWidth;
  state.view.stageHeight = stageHeight;
  const data = state.result;
  const ratioFromServer = data && data.viewport ? Number(data.viewport.aspectRatio) : 1;
  const width = data && data.viewport ? Number(data.viewport.width) : 1;
  const height = data && data.viewport ? Number(data.viewport.height) : 1;
  let ratio = ratioFromServer;
  if (!Number.isFinite(ratio) || ratio <= 0) ratio = width > 0 && height > 0 ? width / height : 1;
  if (!Number.isFinite(ratio) || ratio <= 0) ratio = 1;

  const availableWidth = Math.max(24, stageWidth - 56);
  const availableHeight = Math.max(24, stageHeight - 56);
  let fitWidth = availableWidth;
  let fitHeight = fitWidth / ratio;
  if (fitHeight > availableHeight) {
    fitHeight = availableHeight;
    fitWidth = fitHeight * ratio;
  }
  state.view.fitWidth = Math.max(1, fitWidth);
  state.view.fitHeight = Math.max(1, fitHeight);
  clampPan();
}

function canvasDimensions() {
  return {
    width: Math.max(1, state.view.fitWidth * state.view.zoom),
    height: Math.max(1, state.view.fitHeight * state.view.zoom),
  };
}

function clampPan() {
  const dimensions = canvasDimensions();
  const xLimit = Math.max(0, (dimensions.width - state.view.stageWidth) / 2);
  const yLimit = Math.max(0, (dimensions.height - state.view.stageHeight) / 2);
  state.view.panX = Math.max(-xLimit, Math.min(xLimit, state.view.panX));
  state.view.panY = Math.max(-yLimit, Math.min(yLimit, state.view.panY));
}

function layoutCanvas() {
  if (!previewIsConfirmed() || state.mode !== "preview") return;
  const dimensions = canvasDimensions();
  const left = (state.view.stageWidth - dimensions.width) / 2 + state.view.panX;
  const top = (state.view.stageHeight - dimensions.height) / 2 + state.view.panY;
  ui.isolatedFrame.style.width = `${dimensions.width}px`;
  ui.isolatedFrame.style.height = `${dimensions.height}px`;
  ui.isolatedFrame.style.left = `${left}px`;
  ui.isolatedFrame.style.top = `${top}px`;
  ui.zoomReadout.textContent = `${Math.round(state.view.zoom * 100)}%`;
  const data = state.result;
  ui.canvasLabel.textContent = `CANVAS ${Math.round(dimensions.width)} × ${Math.round(dimensions.height)}`;
  if (data) {
    ui.canvasMeta.textContent = `逻辑画布 ${formatDimension(data.viewport.width)} × ${formatDimension(data.viewport.height)} · ${data.confirmedNodes || 0} 个确认节点 · 显示 ${Math.round(dimensions.width)} × ${Math.round(dimensions.height)} px`;
  }
  ui.stageEmpty.hidden = true;
}

function zoomAround(nextZoom, anchorX, anchorY) {
  if (!previewIsConfirmed()) return;
  const oldZoom = state.view.zoom;
  const zoom = Math.max(0.3, Math.min(8, nextZoom));
  if (Math.abs(zoom - oldZoom) < 0.0001) return;
  const oldWidth = state.view.fitWidth * oldZoom;
  const oldHeight = state.view.fitHeight * oldZoom;
  const oldLeft = (state.view.stageWidth - oldWidth) / 2 + state.view.panX;
  const oldTop = (state.view.stageHeight - oldHeight) / 2 + state.view.panY;
  const normalizedX = (anchorX - oldLeft) / oldWidth;
  const normalizedY = (anchorY - oldTop) / oldHeight;
  const newWidth = state.view.fitWidth * zoom;
  const newHeight = state.view.fitHeight * zoom;
  state.view.zoom = zoom;
  state.view.panX = (anchorX - normalizedX * newWidth) - (state.view.stageWidth - newWidth) / 2;
  state.view.panY = (anchorY - normalizedY * newHeight) - (state.view.stageHeight - newHeight) / 2;
  clampPan();
  layoutCanvas();
}

function fitPreview() {
  resetPreviewView();
  computeCanvasFit();
  layoutCanvas();
}

function exportSanitized() {
  const data = state.result;
  if (!previewIsConfirmed() || !data.sanitizedSvg) {
    showToast("检查尚未确认，不能导出。", true);
    return;
  }
  const sourceName = state.upload ? state.upload.source.name : "graphic.svg";
  const baseName = sourceName.replace(/\.svg$/i, "").replace(/[\\/:*?"<>|]/g, "-").trim() || "graphic";
  const blob = new Blob([data.sanitizedSvg], { type: "image/svg+xml;charset=utf-8" });
  const url = URL.createObjectURL(blob);
  const anchor = document.createElement("a");
  anchor.href = url;
  anchor.download = `${baseName}-confirmed.svg`;
  anchor.rel = "noopener";
  document.body.append(anchor);
  anchor.click();
  anchor.remove();
  window.setTimeout(() => URL.revokeObjectURL(url), 1200);
  showToast(`已导出 ${data.confirmedNodes || 0} 个确认节点；原始节点与已移除内容均未包含。`);
}

async function loadSample(kind) {
  const sequence = ++selectionSequence;
  if (state.abortController) state.abortController.abort();
  const sample = kind === "malicious"
    ? { name: "risk-sample.svg", text: MALICIOUS_SAMPLE }
    : { name: "safe-sample.svg", text: SAFE_SAMPLE };
  await ingestText(sample.name, new Blob([sample.text]).size, sample.text, sequence);
}

function beginPan(event) {
  if (event.button !== 0 || !previewIsConfirmed()) return;
  event.currentTarget.setPointerCapture?.(event.pointerId);
  event.currentTarget.classList.add("panning");
  beginPan.drag = {
    pointerId: event.pointerId,
    x: event.clientX,
    y: event.clientY,
    panX: state.view.panX,
    panY: state.view.panY,
  };
}

function movePan(event) {
  const drag = beginPan.drag;
  if (!drag || drag.pointerId !== event.pointerId) return;
  state.view.panX = drag.panX + (event.clientX - drag.x);
  state.view.panY = drag.panY + (event.clientY - drag.y);
  clampPan();
  layoutCanvas();
}

function endPan(event) {
  const drag = beginPan.drag;
  if (!drag || drag.pointerId !== event.pointerId) return;
  event.currentTarget.classList.remove("panning");
  event.currentTarget.releasePointerCapture?.(event.pointerId);
  beginPan.drag = null;
}

function handleWheel(event) {
  if (!previewIsConfirmed()) return;
  event.preventDefault();
  const rect = ui.previewStage.getBoundingClientRect();
  const anchorX = event.clientX - rect.left;
  const anchorY = event.clientY - rect.top;
  const factor = Math.exp(-event.deltaY * 0.0014);
  zoomAround(state.view.zoom * factor, anchorX, anchorY);
}

function zoomByButton(factor) {
  zoomAround(
    state.view.zoom * factor,
    state.view.stageWidth / 2,
    state.view.stageHeight / 2,
  );
}

function updateClock() {
  const formatter = new Intl.DateTimeFormat("zh-CN", {
    hour: "2-digit",
    minute: "2-digit",
    second: "2-digit",
    hour12: false,
  });
  ui.clock.textContent = `本地会话 · ${formatter.format(new Date())}`;
}

ui.chooseButton.addEventListener("click", () => ui.fileInput.click());
ui.fileInput.addEventListener("change", () => {
  const file = ui.fileInput.files && ui.fileInput.files[0];
  if (file) ingestFile(file);
});
ui.maliciousSample.addEventListener("click", () => loadSample("malicious"));
ui.safeSample.addEventListener("click", () => loadSample("safe"));
ui.retryButton.addEventListener("click", retryInspection);
ui.exportButton.addEventListener("click", exportSanitized);
ui.exportOnlyButton.addEventListener("click", exportSanitized);
ui.zoomOut.addEventListener("click", () => zoomByButton(0.8));
ui.zoomIn.addEventListener("click", () => zoomByButton(1.25));
ui.fitView.addEventListener("click", fitPreview);
ui.resetPan.addEventListener("click", () => {
  state.view.panX = 0;
  state.view.panY = 0;
  clampPan();
  layoutCanvas();
});

for (const input of modeInputs) {
  input.addEventListener("change", () => {
    if (input.checked) {
      state.mode = input.value;
      renderGate();
      applyMode();
    }
  });
}

let dragDepth = 0;
for (const type of ["dragenter", "dragover"]) {
  ui.dropZone.addEventListener(type, (event) => {
    event.preventDefault();
    if (type === "dragenter") dragDepth += 1;
    event.dataTransfer.dropEffect = "copy";
    ui.dropZone.classList.add("dragging");
  });
}
for (const type of ["dragleave", "dragend"]) {
  ui.dropZone.addEventListener(type, (event) => {
    event.preventDefault();
    if (type === "dragleave") dragDepth = Math.max(0, dragDepth - 1);
    if (type === "dragend" || dragDepth === 0) ui.dropZone.classList.remove("dragging");
  });
}
ui.dropZone.addEventListener("drop", (event) => {
  event.preventDefault();
  dragDepth = 0;
  ui.dropZone.classList.remove("dragging");
  const file = event.dataTransfer.files && event.dataTransfer.files[0];
  if (file) ingestFile(file);
});

ui.previewStage.addEventListener("pointerdown", beginPan);
ui.previewStage.addEventListener("pointermove", movePan);
ui.previewStage.addEventListener("pointerup", endPan);
ui.previewStage.addEventListener("pointercancel", endPan);
ui.previewStage.addEventListener("wheel", handleWheel, { passive: false });

if ("ResizeObserver" in window) {
  const observer = new ResizeObserver(() => {
    if (!previewIsConfirmed() || state.mode !== "preview") return;
    computeCanvasFit();
    layoutCanvas();
  });
  observer.observe(ui.previewStage);
} else {
  window.addEventListener("resize", () => {
    if (!previewIsConfirmed() || state.mode !== "preview") return;
    computeCanvasFit();
    layoutCanvas();
  });
}

window.addEventListener("keydown", (event) => {
  if (!previewIsConfirmed() || state.mode !== "preview") return;
  if (event.target && /input|button|textarea/i.test(event.target.tagName)) return;
  if (event.key === "+" || event.key === "=") {
    event.preventDefault();
    zoomByButton(1.25);
  } else if (event.key === "-") {
    event.preventDefault();
    zoomByButton(0.8);
  } else if (event.key === "0") {
    event.preventDefault();
    fitPreview();
  }
});

renderAll();
updateClock();
window.setInterval(updateClock, 30000);
