import {
  createState,
  switchType,
  withdrawSwitch,
  confirmSwitch,
  setField,
  setStep,
  addHistoryNote,
  buildPayload,
  restoreFromRecovery,
  discardRecovery,
  hydrateRecord,
  isReadOnlyRecord,
  objectKey,
  branch,
} from "./state.js";

const $ = (id) => document.getElementById(id);
const elements = {};
let state;

async function boot() {
  const response = await fetch("/api/config");
  const config = await response.json();
  state = createState(config);
  cacheElements();
  bindEvents();
  renderAll();
  await refreshRecords();
}

function cacheElements() {
  for (const id of [
    "typeTabs", "switchBanner", "commonFields", "branchFields", "evidenceFields",
    "branchLegend", "stepList", "historyNotes", "noteInput", "addNoteBtn",
    "formMessage", "submitBtn", "simulateFail", "recoveryArea",
    "payloadPreview", "recordList", "ecrForm",
  ]) {
    elements[id] = $(id);
  }
}

function bindEvents() {
  elements.typeTabs.addEventListener("click", (event) => {
    const button = event.target.closest("button[data-type]");
    if (button) switchBranch(button.dataset.type);
  });
  elements.switchBanner.addEventListener("click", (event) => {
    if (event.target.dataset.action === "withdraw") {
      withdrawSwitch(state);
      renderAll();
      message("已撤回类型切换，原字段与确认步骤状态已恢复。", "info");
    }
    if (event.target.dataset.action === "confirm") {
      confirmSwitch(state);
      renderAll();
    }
  });
  elements.ecrForm.addEventListener("input", handleInput);
  elements.ecrForm.addEventListener("change", handleChange);
  elements.ecrForm.addEventListener("submit", handleSubmit);
  elements.addNoteBtn.addEventListener("click", () => {
    const content = elements.noteInput.value.trim();
    if (!content) return;
    addHistoryNote(state, content);
    elements.noteInput.value = "";
    renderAll();
  });
  elements.recoveryArea.addEventListener("click", handleRecoveryClick);
  elements.recordList.addEventListener("click", handleRecordClick);
}

function switchBranch(nextType) {
  if (nextType === state.changeType) return;
  switchType(state, nextType);
  renderAll();
  const from = branchName(state.pendingSwitch.from);
  const to = branchName(nextType);
  message(`已从「${from}」切换到「${to}」：兼容字段保留，不兼容字段已移入可恢复区。`, "info");
}

function branchName(type) {
  return branch(state.config, type).name;
}

function handleInput(event) {
  const key = event.target.dataset.field;
  if (key) {
    setField(state, key, event.target.value);
    renderLight();
  }
}

function handleChange(event) {
  if (event.target.dataset.field) {
    setField(state, event.target.dataset.field, event.target.value);
    renderAll();
  }
  if (event.target.dataset.step) {
    setStep(state, event.target.dataset.step, event.target.value);
    renderAll();
  }
}

function handleRecoveryClick(event) {
  const button = event.target.closest("button[data-action]");
  if (!button) return;
  const { action, type, key } = button.dataset;
  if (action === "restore") {
    if (restoreFromRecovery(state, type, key)) {
      message(`字段「${key}」已还原到当前表单。`, "ok");
    } else {
      message(`字段「${key}」与当前类型不兼容，切回「${branchName(type)}」后自动还原。`, "err");
    }
  }
  if (action === "discard") {
    discardRecovery(state, type, key);
  }
  renderAll();
}

function handleRecordClick(event) {
  const button = event.target.closest("button[data-record]");
  if (!button) return;
  const record = state.records.find((item) => item.id === button.dataset.record);
  if (!record) return;
  if (isReadOnlyRecord(state, record)) {
    message("该记录属于其他变更对象，已只读冻结，当前编辑不会中断。", "err");
    return;
  }
  hydrateRecord(state, record);
  renderAll();
  message(`已载入记录 ${record.id}（版本 ${record.version}）继续编辑。`, "info");
}

function renderAll() {
  renderTabs();
  renderBanner();
  renderFields();
  renderSteps();
  renderNotes();
  renderRecovery();
  renderPayload();
  renderRecords();
}

// 输入时只刷新载荷预览与来源徽标，避免输入焦点被重渲染打断。
function renderLight() {
  renderPayload();
}

function message(text, kind) {
  elements.formMessage.textContent = text;
  elements.formMessage.className = `form-message ${kind}`;
}

export { boot, switchBranch };

function renderTabs() {
  elements.typeTabs.innerHTML = state.config.types
    .map((item) => `<button type="button" data-type="${item.type}"
      class="${item.type === state.changeType ? "active" : ""}">
      ${item.name}</button>`)
    .join("");
}

function renderBanner() {
  const pending = state.pendingSwitch;
  if (!pending) {
    elements.switchBanner.classList.add("hidden");
    elements.switchBanner.innerHTML = "";
    return;
  }
  elements.switchBanner.classList.remove("hidden");
  elements.switchBanner.innerHTML = `
    <span>类型切换待确认：${branchName(pending.from)} → ${branchName(pending.to)}。
      撤回可恢复原步骤状态；在新路径编辑即视为确认。</span>
    <span>
      <button type="button" data-action="withdraw">撤回切换</button>
      <button type="button" data-action="confirm">确认切换</button>
    </span>`;
}

function renderFields() {
  const current = branch(state.config, state.changeType);
  elements.branchLegend.textContent = `分支问题 · ${current.name}：${current.description}`;
  elements.commonFields.innerHTML = state.config.commonFields.map(fieldHtml).join("");
  elements.branchFields.innerHTML = current.fields.map(fieldHtml).join("");
  elements.evidenceFields.innerHTML = current.evidence
    .map((field) => fieldHtml({ ...field, type: "text",
      help: field.help || "填写证据文件名 / 编号，标记已上传" }))
    .join("");
}

function fieldHtml(field) {
  const value = state.active[field.key] ?? "";
  const source = state.provenance[field.key];
  const sourceBadge = source
    ? `<span class="source-badge" title="来源类型：${branchName(source.sourceType)} ·
        ${source.author} · ${new Date(source.at).toLocaleString()}">
        来源：${branchName(source.sourceType)}</span>`
    : "";
  const help = field.help ? `<span class="help">${field.help}</span>` : "";
  const req = field.required ? `<span class="req">*</span>` : "";
  const base = `data-field="${field.key}" value="${escapeHtml(value)}"`;
  let control;
  if (field.type === "textarea") {
    control = `<textarea data-field="${field.key}">${escapeHtml(value)}</textarea>`;
  } else if (field.type === "select") {
    control = `<select data-field="${field.key}">
      <option value="">请选择</option>
      ${field.options.map((option) => `<option ${option === value ? "selected" : ""}>
        ${option}</option>`).join("")}</select>`;
  } else {
    control = `<input type="${field.type}" ${base} />`;
  }
  return `<div class="field">
    <label>${field.label} ${req} ${sourceBadge}</label>
    ${control}${help}</div>`;
}

function renderSteps() {
  const current = branch(state.config, state.changeType);
  elements.stepList.innerHTML = current.steps
    .map((step) => {
      const status = state.steps[step.key] || "pending";
      const options = [
        ["pending", "待处理"], ["doing", "进行中"], ["done", "已完成"],
      ].map(([value, label]) =>
        `<option value="${value}" ${value === status ? "selected" : ""}>${label}</option>`)
        .join("");
      return `<li class="${status === "done" ? "done" : ""}">
        ${step.label}
        <select data-step="${step.key}">${options}</select>
      </li>`;
    })
    .join("");
}

function renderNotes() {
  if (state.historyNotes.length === 0) {
    elements.historyNotes.innerHTML = `<p class="empty">暂无备注</p>`;
    return;
  }
  elements.historyNotes.innerHTML = state.historyNotes
    .map((note) => `<div class="note"><span class="meta">
      ${new Date(note.at).toLocaleString()} · ${escapeHtml(note.author)}</span>
      ${escapeHtml(note.content)}</div>`)
    .join("");
}

function renderRecovery() {
  const groups = Object.entries(state.recovery).filter(([, entries]) => entries.length > 0);
  if (groups.length === 0) {
    elements.recoveryArea.innerHTML = `<p class="empty">恢复区为空</p>`;
    return;
  }
  elements.recoveryArea.innerHTML = groups
    .map(([type, entries]) => `<div class="recovery-group">
      <h3>${branchName(type)} 的字段（${entries.length}）</h3>
      ${entries.map((entry) => `<div class="recovery-item">
        <strong>${escapeHtml(entry.key)}</strong> = ${escapeHtml(String(entry.value))}
        <div class="row">
          <button type="button" data-action="restore" data-type="${type}"
            data-key="${escapeHtml(entry.key)}">尝试还原</button>
          <button type="button" data-action="discard" data-type="${type}"
            data-key="${escapeHtml(entry.key)}">丢弃</button>
        </div></div>`).join("")}
    </div>`)
    .join("");
}

function renderPayload() {
  elements.payloadPreview.textContent = JSON.stringify(buildPayload(state), null, 2);
}

function renderRecords() {
  const records = state.records || [];
  if (records.length === 0) {
    elements.recordList.innerHTML = `<p class="empty">暂无提交记录</p>`;
    return;
  }
  elements.recordList.innerHTML = records
    .map((record) => {
      const readOnly = isReadOnlyRecord(state, record);
      return `<div class="record-card ${readOnly ? "readonly" : ""}">
        <div class="title">${escapeHtml(record.fields.title || record.id)}
          <span class="tag ${readOnly ? "readonly-tag" : "editable-tag"}">
            ${readOnly ? "只读（对象已切换）" : "可编辑"}</span>
        </div>
        <div>类型：${branchName(record.changeType)} · 版本 v${record.version}</div>
        <div>对象键：${escapeHtml(record.objectKey)} <br />当前键：${escapeHtml(objectKey(state))}</div>
        <div class="row">
          <button type="button" data-record="${record.id}">
            ${readOnly ? "查看（只读）" : "载入编辑"}</button>
        </div>
      </div>`;
    })
    .join("");
}

async function handleSubmit(event) {
  event.preventDefault();
  const payload = buildPayload(state);
  if (state.editContext.recordId) {
    payload.id = state.editContext.recordId;
    payload.baseVersion = state.editContext.baseVersion;
  }
  const idempotencyKey = state.editContext.idempotencyKey ||
    `idem-${Date.now()}-${Math.random().toString(16).slice(2)}`;
  state.editContext.idempotencyKey = idempotencyKey;
  const headers = { "Content-Type": "application/json", "X-Idempotency-Key": idempotencyKey };
  if (elements.simulateFail.checked) headers["X-Simulate-Fail"] = "2";

  elements.submitBtn.disabled = true;
  try {
    const result = await submitWithRetry(payload, headers, idempotencyKey);
    state.editContext.recordId = result.id;
    state.editContext.baseVersion = result.version;
    message(`提交成功：${result.id}，当前版本 v${result.version}。`, "ok");
    await refreshRecords();
  } catch (error) {
    // 失败时不清空状态：当前路径字段与历史备注原样保留，等待用户重试。
    message(`${error.message} 当前表单与备注已保留，可直接再次提交。`, "err");
  } finally {
    elements.submitBtn.disabled = false;
  }
}

async function submitWithRetry(payload, headers, idempotencyKey) {
  const maxAttempts = 4;
  let lastError;
  for (let attempt = 1; attempt <= maxAttempts; attempt += 1) {
    const url = payload.id ? `/api/records/${payload.id}` : "/api/records";
    const method = payload.id ? "PUT" : "POST";
    const response = await fetch(url, {
      method,
      headers,
      body: JSON.stringify(payload),
    });
    if (response.ok) return response.json();
    if (response.status === 409) {
      const fresh = await fetch(`/api/records/${payload.id}`).then((res) => res.json());
      payload.baseVersion = fresh.version;
      state.editContext.baseVersion = fresh.version;
      lastError = new Error(`版本冲突，已对齐服务端 v${fresh.version} 后重试。`);
      continue;
    }
    lastError = new Error(`第 ${attempt} 次提交失败（HTTP ${response.status}，幂等键 ${idempotencyKey}）。`);
    if (response.status >= 400 && response.status < 500) break;
    await delay(400);
  }
  throw lastError;
}

async function refreshRecords() {
  state.records = await fetch("/api/records").then((response) => response.json());
  if (elements.recordList) renderRecords();
}

function delay(ms) {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

function escapeHtml(value) {
  return String(value ?? "").replace(/[&<>"']/g, (char) => (
    { "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[char]
  ));
}

boot().catch((error) => {
  const target = document.getElementById("formMessage");
  if (target) target.textContent = `初始化失败：${error.message}`;
});
