// 共享存储（localStorage，跨标签页）与每轮会话状态（sessionStorage，关闭即销毁）。

import { SAMPLE_DATASETS } from "./data.js";

const SHARED_KEY = "release-check:shared";
const SESSION_KEY = "release-check:session";

// ---------- 共享存储：所有标签页看到的同一份已提交状态 ----------

function defaultShared() {
  const datasets = {};
  for (const d of SAMPLE_DATASETS) {
    datasets[d.id] = {
      revision: 1,
      committed: { ...d.draft, citations: [...d.draft.citations] },
      status: d.status,
      history: d.history.map((h) => ({ ...h })),
      citationRecords: d.citationRecords.map((c) => ({ ...c })),
      conflicts: [],
    };
  }
  return { datasets };
}

export function loadShared() {
  try {
    const raw = localStorage.getItem(SHARED_KEY);
    if (raw) return JSON.parse(raw);
  } catch (_) { /* 损坏时重建 */ }
  const fresh = defaultShared();
  saveShared(fresh);
  return fresh;
}

export function saveShared(shared) {
  localStorage.setItem(SHARED_KEY, JSON.stringify(shared));
}

export function resetShared() {
  localStorage.removeItem(SHARED_KEY);
  return loadShared();
}

// ---------- 会话状态：每轮进入界面创建，关闭/退出时销毁 ----------

export function tabId() {
  let id = sessionStorage.getItem("release-check:tab-id");
  if (!id) {
    id = "tab-" + Math.random().toString(36).slice(2, 10);
    sessionStorage.setItem("release-check:tab-id", id);
  }
  return id;
}

// 进入数据集发布检查界面：开启新一轮，生成专属状态。
export function beginRound(datasetId) {
  const shared = loadShared();
  const ds = shared.datasets[datasetId];
  const round = {
    roundId: "round-" + Math.random().toString(36).slice(2, 10),
    tabId: tabId(),
    datasetId,
    openedAt: new Date().toISOString(),
    baseRevision: ds.revision,
    baseDraft: JSON.parse(JSON.stringify(ds.committed)),
    confirmations: null, // 由调用方用 initialConfirmations() 填充
  };
  sessionStorage.setItem(SESSION_KEY, JSON.stringify(round));
  return round;
}

export function loadRound() {
  try {
    const raw = sessionStorage.getItem(SESSION_KEY);
    return raw ? JSON.parse(raw) : null;
  } catch (_) {
    return null;
  }
}

export function saveRound(round) {
  sessionStorage.setItem(SESSION_KEY, JSON.stringify(round));
}

// 销毁本轮专属状态：关闭标签页或退出检查界面时调用。
export function destroyRound() {
  sessionStorage.removeItem(SESSION_KEY);
}
