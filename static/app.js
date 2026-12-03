"use strict";

// ---------- 编辑器草稿（宿主侧持久化，运行失败不丢草稿/滚动/焦点） ----------
const editors = {
  html: document.getElementById("edHtml"),
  css: document.getElementById("edCss"),
  js: document.getElementById("edJs"),
};
const DRAFT_KEY = "demo-viewer-draft-v1";

function saveDraft() {
  try {
    localStorage.setItem(DRAFT_KEY, JSON.stringify({
      html: editors.html.value,
      css: editors.css.value,
      js: editors.js.value,
    }));
  } catch (_) { /* 宿主存储不可用时静默降级 */ }
}

function loadDraft() {
  let draft = null;
  try { draft = JSON.parse(localStorage.getItem(DRAFT_KEY)); } catch (_) { /* ignore */ }
  if (draft && (draft.html || draft.css || draft.js)) {
    editors.html.value = draft.html || "";
    editors.css.value = draft.css || "";
    editors.js.value = draft.js || "";
    return;
  }
  editors.html.value = "<h1>Hello</h1>\n<button id=\"b\">点我</button>";
  editors.css.value = "body { font-family: sans-serif; }";
  editors.js.value = "console.log('demo started');\ndocument.getElementById('b').onclick = () => console.warn('clicked');";
}
loadDraft();
for (const ed of Object.values(editors)) ed.addEventListener("input", saveDraft);

// ---------- 受限消息桥：只接受当前 iframe 实例、白名单类型、限长限量 ----------
const consoleLog = document.getElementById("consoleLog");
const MAX_ENTRIES = 500;
const MAX_ARG_LEN = 2000;
const LEVELS = new Set(["log", "info", "warn", "error"]);
let logCount = 0;

function appendLog(level, text) {
  if (logCount >= MAX_ENTRIES) return;
  logCount++;
  const li = document.createElement("li");
  li.className = level;
  li.textContent = `[${level}] ${text.slice(0, MAX_ARG_LEN)}`;
  consoleLog.appendChild(li);
  consoleLog.scrollTop = consoleLog.scrollHeight;
}

let currentIframe = null; // 每次运行都是全新实例

window.addEventListener("message", (event) => {
  // 过滤 1：必须来自当前活动的沙箱 iframe，拒绝其它任何来源
  if (!currentIframe || event.source !== currentIframe.contentWindow) return;
  const msg = event.data;
  // 过滤 2：必须符合受限桥协议结构
  if (!msg || typeof msg !== "object" || msg.__demoBridge !== 1) return;
  if (msg.type === "console" && LEVELS.has(msg.level) && Array.isArray(msg.args)) {
    appendLog(msg.level, msg.args.map(String).join(" "));
  } else if (msg.type === "error" && typeof msg.args?.[0] === "string") {
    appendLog("error", msg.args[0]);
  }
  // 其它类型一律丢弃
});

// ---------- 沙箱运行器 ----------
// 注入到演示文档内的控制台探针：序列化参数后经 postMessage 上报。
const BRIDGE_SOURCE = `(function(){
  function ser(v){ try { return typeof v === "string" ? v : JSON.stringify(v); } catch(e){ try { return String(v); } catch(_){ return "[unserializable]"; } } }
  function send(type, level, args){
    try { parent.postMessage({ __demoBridge: 1, type: type, level: level, args: [].map.call(args, ser) }, "*"); } catch(_){}
  }
  ["log","info","warn","error"].forEach(function(level){
    var orig = console[level] ? console[level].bind(console) : function(){};
    console[level] = function(){ send("console", level, arguments); orig.apply(null, arguments); };
  });
  window.addEventListener("error", function(ev){ send("error", "error", [ev.message + " @" + ev.lineno + ":" + ev.colno]); });
  window.addEventListener("unhandledrejection", function(ev){ send("error", "error", ["unhandled rejection: " + ser(ev.reason)]); });
})();`;

const previewHost = document.getElementById("previewHost");
const runStatus = document.getElementById("runStatus");
const runBtn = document.getElementById("runBtn");
const stopBtn = document.getElementById("stopBtn");

function buildSrcdoc() {
  // 防止用户 JS 中的 "</script>" 提前闭合脚本块
  const userJs = editors.js.value.replace(/<\/script/gi, "<\\/script");
  return "<!doctype html><html><head><meta charset=\"utf-8\"><style>" + editors.css.value +
    "</style></head><body>" + editors.html.value +
    "<script>" + BRIDGE_SOURCE + "</" + "script>" +
    "<script>try{" + userJs + "\n}catch(e){console.error('runtime: ' + (e && e.message));}</" + "script>" +
    "</body></html>";
}

function run() {
  stopPreview(); // 先释放旧实例，保证重新运行使用全新实例
  // sandbox 仅允许脚本：无 allow-same-origin →  opaque origin，
  // 演示代码无法访问宿主 DOM，也无法访问 localStorage。
  const iframe = document.createElement("iframe");
  iframe.setAttribute("sandbox", "allow-scripts");
  iframe.srcdoc = buildSrcdoc();
  previewHost.appendChild(iframe);
  currentIframe = iframe;
  runBtn.disabled = true;
  stopBtn.disabled = false;
  runStatus.textContent = "运行中（沙箱隔离）";
}

function stopPreview() {
  if (!currentIframe) return;
  // 销毁 iframe 即终止其中的无限循环并释放其全部资源；
  // 编辑器 DOM 不受影响，草稿/滚动/焦点保持原样。
  currentIframe.srcdoc = "about:blank";
  currentIframe.remove();
  currentIframe = null;
  runBtn.disabled = false;
  stopBtn.disabled = true;
  runStatus.textContent = "已停止，资源已释放";
}

runBtn.addEventListener("click", run);
stopBtn.addEventListener("click", stopPreview);
document.getElementById("clearConsole").addEventListener("click", () => {
  consoleLog.textContent = "";
  logCount = 0;
});

// ---------- Go 接口模拟器：约定字段输出 + 独立取消 ----------
const taskEvents = document.getElementById("taskEvents");
const stagedList = document.getElementById("stagedList");
const ownerInput = document.getElementById("ownerInput");
const startTaskBtn = document.getElementById("startTask");
const cancelTaskBtn = document.getElementById("cancelTask");
let eventSource = null;
let activeTaskId = null;

function appendTaskEvent(ev) {
  const li = document.createElement("li");
  li.className = ev.status;
  li.textContent = `#${ev.seq} [${ev.status}] ${ev.message} (task=${ev.task_id}, owner=${ev.owner}, ts=${ev.ts})`;
  taskEvents.appendChild(li);
  taskEvents.scrollTop = taskEvents.scrollHeight;
}

function closeEventStream() {
  if (eventSource) { eventSource.close(); eventSource = null; }
  activeTaskId = null;
  startTaskBtn.disabled = false;
  cancelTaskBtn.disabled = true;
}

startTaskBtn.addEventListener("click", async () => {
  closeEventStream();
  const res = await fetch("/api/tasks", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ owner: ownerInput.value.trim() || "anonymous" }),
  });
  const created = await res.json();
  activeTaskId = created.task_id;
  startTaskBtn.disabled = true;
  cancelTaskBtn.disabled = false;
  eventSource = new EventSource(`/api/tasks/${activeTaskId}/events`);
  eventSource.onmessage = (e) => {
    const ev = JSON.parse(e.data); // 约定字段：task_id/owner/seq/status/message/ts
    appendTaskEvent(ev);
    if (ev.status === "done" || ev.status === "cancelled") closeEventStream();
  };
  eventSource.onerror = () => closeEventStream();
});

// 取消任务后：把当前暂存在演示中的内容落库，并记录其所属对象（被取消的任务）。
cancelTaskBtn.addEventListener("click", async () => {
  if (!activeTaskId) return;
  const cancelledTask = activeTaskId;
  await fetch(`/api/tasks/${cancelledTask}/cancel`, { method: "POST" });
  await fetch("/api/stage", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({
      owner: cancelledTask, // 所属对象：被取消的任务
      reason: "task-cancelled",
      content: JSON.stringify({
        html: editors.html.value,
        css: editors.css.value,
        js: editors.js.value,
      }),
    }),
  });
  await refreshStaged();
});

async function refreshStaged() {
  const res = await fetch("/api/stage");
  const items = await res.json();
  stagedList.textContent = "";
  for (const item of items) {
    const li = document.createElement("li");
    li.textContent = `${item.id} ← owner=${item.owner} (${item.reason}, ts=${item.ts})`;
    stagedList.appendChild(li);
  }
}
refreshStaged();
