"use strict";

const CAPS = ["file:pick", "download", "toast"];
const frame = document.getElementById("frame");

const state = {
  sandbox: null,
  token: null,
  pending: null,
};

async function api(path, options = {}) {
  const res = await fetch(path, {
    headers: { "Content-Type": "application/json" },
    ...options,
    body: options.body ? JSON.stringify(options.body) : undefined,
  });
  const data = await res.json().catch(() => ({}));
  if (!res.ok) throw Object.assign(new Error(data.error || res.statusText), { status: res.status });
  return data;
}

const $ = (id) => document.getElementById(id);

function setButtons() {
  const open = !!state.sandbox && state.sandbox.state === "open";
  $("btn-open").disabled = open;
  $("btn-rebuild").disabled = !open;
  $("btn-close").disabled = !open;
}

async function issueToken(sandboxId) {
  return api("/api/tokens", { method: "POST", body: { sandboxId, capabilities: CAPS } });
}

async function openSandbox() {
  state.sandbox = await api("/api/sandboxes", { method: "POST" });
  state.token = await issueToken(state.sandbox.id);
  frame.src = "/component.html";
  setButtons();
  renderMeta();
  refreshHistory();
}

async function rebuild() {
  if (!state.sandbox) return;
  state.sandbox = await api(`/api/sandboxes/${state.sandbox.id}/rebuild`, { method: "POST" });
  state.token = await issueToken(state.sandbox.id);
  state.pending = null;
  frame.src = "/component.html";
  setButtons();
  renderMeta();
  renderApproval();
  refreshHistory();
}

async function closeSandbox() {
  if (!state.sandbox) return;
  state.sandbox = await api(`/api/sandboxes/${state.sandbox.id}/close`, { method: "POST" });
  state.token = null;
  state.pending = null;
  frame.src = "about:blank";
  setButtons();
  renderMeta();
  renderApproval();
  refreshHistory();
}

function renderMeta() {
  $("m-sandbox").textContent = state.sandbox
    ? `${state.sandbox.id}（${state.sandbox.state}）` : "—";
  $("m-instance").textContent = state.sandbox ? state.sandbox.instanceId : "—";
  $("m-token").textContent = state.token ? state.token.id : "—";
  $("m-expiry").textContent = state.token
    ? `${state.token.expiresAt}（TTL 60s）` : "—";
  refreshGrants();
}

async function refreshGrants() {
  if (!state.sandbox) { $("m-grants").textContent = "—"; return; }
  const data = await api(`/api/permissions/grants?instanceId=${state.sandbox.instanceId}`);
  $("m-grants").textContent = data.capabilities.length ? data.capabilities.join(", ") : "（暂无）";
}

function renderApproval() {
  const box = $("approval");
  if (!state.pending) {
    box.className = "approval empty";
    box.textContent = "暂无待审批申请";
    return;
  }
  const p = state.pending;
  box.className = "approval";
  box.innerHTML = "";
  const text = document.createElement("div");
  text.textContent = `组件申请 ${p.capability}：${p.reason || "（无说明）"} · 请求 ${p.requestId}`;
  const actions = document.createElement("div");
  actions.className = "actions";
  const grant = document.createElement("button");
  grant.textContent = "授权";
  const deny = document.createElement("button");
  deny.textContent = "拒绝（不影响其他能力）";
  deny.className = "danger";
  grant.onclick = () => decide(true);
  deny.onclick = () => decide(false);
  actions.append(grant, deny);
  box.append(text, actions);
}

async function decide(approved) {
  const p = state.pending;
  try {
    if (approved) {
      await api(`/api/permissions/requests/${p.requestId}/grant`, { method: "POST" });
    } else {
      await api(`/api/permissions/requests/${p.requestId}/deny`, {
        method: "POST", body: { reason: "user declined" },
      });
    }
    p.source.postMessage({ type: "permission:result", nonce: p.nonce, approved }, location.origin);
  } catch (err) {
    p.source.postMessage({ type: "permission:result", nonce: p.nonce, approved: false, error: err.message }, location.origin);
  }
  state.pending = null;
  renderApproval();
  refreshHistory();
}

async function refreshHistory() {
  const rows = await api("/api/permissions/history");
  const tbody = $("history");
  tbody.innerHTML = "";
  for (const r of rows) {
    const tr = document.createElement("tr");
    tr.innerHTML =
      `<td>${r.id}</td><td>${r.capability}</td>` +
      `<td><span class="pill ${r.status}">${r.status}</span></td>` +
      `<td>${r.resourceId || "—"}</td><td>${r.reason || ""}</td>`;
    tbody.append(tr);
  }
  refreshGrants();
}

window.addEventListener("message", async (event) => {
  if (event.origin !== location.origin || !frame.contentWindow || event.source !== frame.contentWindow) return;
  const msg = event.data || {};
  if (msg.type === "component:ready" && state.token) {
    frame.contentWindow.postMessage({ type: "host:token", token: state.token }, location.origin);
    return;
  }
  if (msg.type === "permission:request") {
    if (!state.token) { replyDenied(event.source, msg.nonce, "sandbox closed"); return; }
    try {
      const req = await api("/api/permissions/requests", {
        method: "POST",
        body: { tokenId: state.token.id, capability: msg.capability, reason: msg.reason },
      });
      state.pending = { requestId: req.id, capability: msg.capability, reason: msg.reason, nonce: msg.nonce, source: event.source };
      renderApproval();
    } catch (err) {
      replyDenied(event.source, msg.nonce, err.message);
      refreshHistory();
    }
  }
});

function replyDenied(source, nonce, error) {
  source.postMessage({ type: "permission:result", nonce, approved: false, error }, location.origin);
}

$("btn-open").onclick = openSandbox;
$("btn-rebuild").onclick = rebuild;
$("btn-close").onclick = closeSandbox;
setButtons();
setInterval(() => { refreshHistory(); if (typeof refreshGroupView === "function") refreshGroupView(); }, 2000);
