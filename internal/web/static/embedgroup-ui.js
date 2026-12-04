"use strict";

const group = { runId: null, draftId: null, counter: 0 };

async function groupApi(path, options = {}) {
  const res = await fetch(path, {
    headers: { "Content-Type": "application/json" },
    ...options,
    body: options.body ? JSON.stringify(options.body) : undefined,
  });
  const data = await res.json().catch(() => ({}));
  if (!res.ok) {
    alert(`${res.status}: ${data.error || res.statusText}`);
    throw new Error(data.error || res.statusText);
  }
  return data;
}

async function startRun() {
  group.counter += 1;
  const run = await groupApi("/api/embed-group/runs", {
    method: "POST",
    body: { state: { label: `第 ${group.counter} 轮`, phase: "running" } },
  });
  group.runId = run.id;
  await refreshGroupView();
}

async function updateSharedState() {
  if (!group.runId) return alert("请先开始一轮");
  await groupApi(`/api/embed-group/runs/${group.runId}/state`, {
    method: "POST",
    body: { phase: "updated", at: new Date().toISOString() },
  });
  await refreshGroupView();
}

async function addCandidate() {
  if (!group.runId) return alert("请先开始一轮");
  await groupApi(`/api/embed-group/runs/${group.runId}/candidates`, {
    method: "POST",
    body: {
      requestId: "req_42",
      capability: "download",
      code: "E_IO",
      message: "下载写入失败（保留原请求身份）",
    },
  });
  await refreshGroupView();
}

async function createDraft() {
  const draft = await groupApi("/api/embed-group/drafts", {
    method: "POST",
    body: { ownerId: "owner_7", label: "嵌入组环节草稿", payload: "初始内容" },
  });
  group.draftId = draft.id;
  await refreshGroupView();
}

async function continueDraft(actorId) {
  if (!group.draftId) return alert("请先创建草稿");
  await groupApi(`/api/embed-group/drafts/${group.draftId}/continue`, {
    method: "POST",
    body: { actorId, payload: `由 ${actorId} 追加` },
  });
  await refreshGroupView();
}

async function refreshGroupView() {
  const view = await groupApi("/api/embed-group/views");
  $("ver-a").textContent = `v${view.version}`;
  $("ver-b").textContent = `v${view.version}`;
  $("view-a").textContent = JSON.stringify(view, null, 2);
  $("view-b").textContent = JSON.stringify(view, null, 2);
}

document.getElementById("btn-run").onclick = startRun;
document.getElementById("btn-state").onclick = updateSharedState;
document.getElementById("btn-candidate").onclick = addCandidate;
document.getElementById("btn-draft").onclick = createDraft;
document.getElementById("btn-continue-owner").onclick = () => continueDraft("owner_7");
document.getElementById("btn-continue-other").onclick = () => continueDraft("intruder_9");
refreshGroupView();
