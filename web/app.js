"use strict";

const state = {
  reference: { editions: [], paragraphs: [], channels: [] },
  corrections: [],
  conflicts: [],
  releases: [],
  drafts: [],
  checkpoints: [],
  logs: [],
  editingId: null,
  formBaseline: null,
};

const $ = (id) => document.getElementById(id);

async function api(path, options = {}) {
  const headers = { "Content-Type": "application/json" };
  headers["X-Entry-Point"] = $("entry-point").value;
  const res = await fetch(path, {
    headers,
    ...options,
    body: options.body ? JSON.stringify(options.body) : undefined,
  });
  const payload = await res.json();
  if (!res.ok || payload.ok === false) {
    const err = new Error(payload.error || `HTTP ${res.status}`);
    err.status = res.status;
    throw err;
  }
  return payload.data;
}

function setHint(message, kind = "") {
  const hint = $("form-hint");
  hint.textContent = message;
  hint.className = "hint " + kind;
}

function esc(value) {
  return String(value ?? "").replace(/[&<>"']/g, (ch) => ({
    "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;",
  }[ch]));
}

function statusLabel(status) {
  return {
    draft: "草稿",
    pending: "待发布",
    merged: "已合并",
    withdrawn: "已撤回",
    published: "已发布",
  }[status] || status;
}

function errorTypeLabel(type) {
  return {
    typo: "文字错误",
    factual: "事实性错误",
    attribution: "署名错误",
    formatting: "格式错误",
    omission: "遗漏",
  }[type] || type;
}

async function loadReference() {
  state.reference = await api("/api/reference");
  const editionSelect = $("edition-id");
  editionSelect.innerHTML = state.reference.editions
    .map((e) => `<option value="${esc(e.id)}">${esc(e.title)} ${esc(e.version)}</option>`)
    .join("");
  renderParagraphOptions();
  $("channel-options").innerHTML = state.reference.channels
    .map((c) => `
      <div class="channel-option">
        <input type="checkbox" name="channels" id="ch-${esc(c.id)}" value="${esc(c.id)}" />
        <label for="ch-${esc(c.id)}">${esc(c.name)}</label>
      </div>`)
    .join("");
  captureBaseline();
}

function renderParagraphOptions() {
  const editionId = $("edition-id").value;
  const paragraphs = state.reference.paragraphs
    .filter((p) => p.editionId === editionId);
  $("paragraph-id").innerHTML = paragraphs
    .map((p) => `<option value="${esc(p.id)}">#${p.sequence} ${esc(p.text)}</option>`)
    .join("");
}

function readForm() {
  return {
    editionId: $("edition-id").value,
    paragraphId: $("paragraph-id").value,
    channelIds: [...document.querySelectorAll('input[name="channels"]:checked')].map((el) => el.value),
    errorType: $("error-type").value,
    correctText: $("correct-text").value,
    plan: $("plan").value,
  };
}

function writeForm(data) {
  $("edition-id").value = data.editionId;
  renderParagraphOptions();
  $("paragraph-id").value = data.paragraphId;
  document.querySelectorAll('input[name="channels"]').forEach((el) => {
    el.checked = data.channelIds.includes(el.value);
  });
  $("error-type").value = data.errorType;
  $("correct-text").value = data.correctText;
  $("plan").value = data.plan;
}

function resetForm() {
  state.editingId = null;
  $("editing-id").value = "";
  $("correction-form").reset();
  renderParagraphOptions();
  $("form-title").textContent = "新建更正申请";
  $("submit-btn").textContent = "提交申请";
  setHint("");
  captureBaseline();
}

function captureBaseline() {
  state.formBaseline = JSON.stringify(readForm());
}

$("edition-id").addEventListener("change", () => {
  renderParagraphOptions();
});

$("cancel-btn").addEventListener("click", () => {
  if (state.editingId) {
    const original = state.corrections.find((c) => c.id === state.editingId);
    if (original) {
      writeForm({
        editionId: original.editionId,
        paragraphId: original.paragraphId,
        channelIds: original.channelIds,
        errorType: original.errorType,
        correctText: original.correctText,
        plan: original.plan,
      });
      setHint("已取消编辑，选择恢复为该更正的原始内容。", "success");
      captureBaseline();
      return;
    }
  }
  if (state.formBaseline) {
    writeForm(JSON.parse(state.formBaseline));
    setHint("已取消操作，恢复原选择。", "success");
  }
});
