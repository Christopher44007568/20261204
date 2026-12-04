import { DOCUMENTS } from "./documents.js";
import { summarizeDomains } from "./previewer/scanner.js";
import { PreviewProcessor, STATE } from "./previewer/processor.js";
import { DomRenderer } from "./previewer/dom-renderer.js";

const BASE = window.location.origin;

const state = {
  documentId: DOCUMENTS[0].id,
  processor: null,
  renderer: null,
  resources: [],
};

const frame = document.querySelector("#doc-frame");
const ruleList = document.querySelector("#rule-list");
const statusLine = document.querySelector("#status-line");
const docSelect = document.querySelector("#doc-select");

function setStatus(message) {
  statusLine.textContent = message;
}

// 通过 Go 响应服务验证单个资源是否可加载；失败时不抛出由处理器统一兜底。
async function controlledLoader(resource, { forceFail = false } = {}) {
  const params = new URLSearchParams({ url: resource.url });
  if (forceFail) {
    params.set("fail", "1");
  }
  const response = await fetch(`${BASE}/api/external-resource?${params}`);
  return response.ok;
}

function loadDocument(documentId) {
  const doc = DOCUMENTS.find((item) => item.id === documentId);
  if (!doc) {
    return;
  }
  state.documentId = doc.id;

  // 切换文档即新建渲染器与处理器：放行集合只对当前内容生效。
  const renderer = new DomRenderer(document);
  const resources = renderer.prepare(frame, doc.html, window.location.href);
  const processor = new PreviewProcessor({
    documentId: doc.id,
    resources,
    renderer,
    loader: (resource) => controlledLoader(resource),
  });
  processor.initialize();

  state.renderer = renderer;
  state.processor = processor;
  state.resources = resources;

  decoratePlaceholders(resources);
  renderRules();
  setStatus(`已加载 ${doc.title}：默认阻断 ${resources.length} 个远程资源。`);
}

function decoratePlaceholders(resources) {
  for (const resource of resources) {
    const slot = document.querySelector(`[data-erg-slot="${resource.id}"]`);
    if (!slot || slot.querySelector(".erg-reload")) {
      continue;
    }
    const reload = document.createElement("button");
    reload.className = "erg-reload";
    reload.textContent = "仅重载此资源";
    reload.addEventListener("click", () => reloadSingle(resource.id, false));
    slot.querySelector(".erg-placeholder").appendChild(reload);

    const failReload = document.createElement("button");
    failReload.className = "erg-reload";
    failReload.textContent = "模拟失败重载";
    failReload.addEventListener("click", () => reloadSingle(resource.id, true));
    slot.querySelector(".erg-placeholder").appendChild(failReload);
  }
}

async function reloadSingle(resourceId, forceFail) {
  const resource = state.resources.find((item) => item.id === resourceId);
  setStatus(`正在重载 ${resource.domain} 的单个${resource.type}资源…`);
  const result = await state.processor.reloadOne(resourceId, {
    loader: forceFail ? (item) => controlledLoader(item, { forceFail: true }) : undefined,
  });
  if (result.ok) {
    setStatus(`已打开 ${resource.url}，仅更新该占位，放行集合未变化。`);
  } else {
    setStatus(`重载失败：占位与来源 ${resource.domain} 已保留。`);
  }
  renderRules();
}

function renderRules() {
  ruleList.innerHTML = "";
  const groups = summarizeDomains(state.resources);
  if (groups.length === 0) {
    ruleList.innerHTML = `<p class="sub">当前文档没有远程资源。</p>`;
    return;
  }
  for (const group of groups) {
    const allowed = state.processor.session.isAllowed(
      `https://${group.domain}/`, group.type);
    const row = document.createElement("div");
    row.className = "rule-row";
    row.innerHTML = `
      <div class="meta">
        <div class="domain">${group.domain}</div>
        <div class="type">类型：${group.type} · ${group.count} 个</div>
      </div>
      <button class="${allowed ? "danger" : "primary"}">
        ${allowed ? "取消放行" : "放行"}
      </button>`;
    row.querySelector("button").addEventListener("click", () => {
      if (allowed) {
        const ids = state.processor.revokeDomainType(group.domain, group.type);
        setStatus(`已取消放行，关闭 ${ids.length} 个外部资源入口。`);
      } else {
        const ids = state.processor.allowDomainType(group.domain, group.type);
        setStatus(`已放行 ${group.domain} 的 ${group.type}：重新处理 ${ids.length} 个资源。`);
      }
      decoratePlaceholders(state.resources);
      renderRules();
    });
    ruleList.appendChild(row);
  }
}

docSelect.innerHTML = DOCUMENTS
  .map((doc) => `<option value="${doc.id}">${doc.title}</option>`).join("");
docSelect.addEventListener("change", (event) => loadDocument(event.target.value));

// ---- 后台新版本与回滚演示 ----
const recordKey = document.querySelector("#record-key");
const recordValue = document.querySelector("#record-value");
const recordOutput = document.querySelector("#record-output");

async function postJSON(path, body) {
  const response = await fetch(BASE + path, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
  });
  return response.json();
}

async function refreshRecords() {
  const response = await fetch(`${BASE}/api/version/records`);
  const payload = await response.json();
  recordOutput.innerHTML = payload.records.length
    ? payload.records.map((record) =>
        `<div><code>${record.key}</code> = ${record.value}
         <small>(${new Date(record.updatedAt).toLocaleTimeString()})</small></div>`).join("")
    : "<div>暂无记录</div>";
}

document.querySelector("#btn-save").addEventListener("click", async () => {
  await postJSON("/api/version/records", {
    key: recordKey.value || "doc-content",
    value: recordValue.value || "value",
  });
  await refreshRecords();
});

document.querySelector("#btn-checkpoint").addEventListener("click", async () => {
  const id = `cp-${Date.now()}`;
  await postJSON("/api/version/checkpoints", { id, note: "预览检查点" });
  setStatus(`已创建检查点 ${id}`);
});

document.querySelector("#btn-rollback").addEventListener("click", async () => {
  const checkpoints = await (await fetch(`${BASE}/api/version/checkpoints`)).json();
  const latest = checkpoints.checkpoints.at(-1);
  if (!latest) {
    setStatus("没有可回滚的检查点。");
    return;
  }
  const payload = await postJSON(`/api/version/rollback/${latest.id}`, {});
  const kept = payload.rollback.kept.map((record) => record.key).join(", ") || "无";
  setStatus(`已回滚到 ${latest.id}，保留的更新数据：${kept}`);
  await refreshRecords();
});

loadDocument(state.documentId);
refreshRecords();
