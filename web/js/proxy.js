// proxy.js — Go 请求代理的前端客户端：发送模式请求、回放记录、列出记录。
"use strict";

async function requestJSON(url, options) {
  const res = await fetch(url, {
    headers: { "Content-Type": "application/json" },
    ...options,
  });
  let data = null;
  try {
    data = await res.json();
  } catch {
    data = { error: `响应解析失败（HTTP ${res.status}）` };
  }
  return { ok: res.ok, status: res.status, data };
}

export function sendProxyRequest(mode, location) {
  return requestJSON("/api/proxy/request", {
    method: "POST",
    body: JSON.stringify({ mode, location }),
  });
}

export function replayProxyRecord(recordId) {
  return requestJSON("/api/proxy/replay", {
    method: "POST",
    body: JSON.stringify({ recordId }),
  });
}

export function listProxyRecords() {
  return requestJSON("/api/proxy/records");
}

// 比较两次代理核心结果是否同一结果（recordId 与哈希一致即回放等价）。
export function sameProxyCore(a, b) {
  if (!a || !b) return false;
  if (a.hash && b.hash) return a.hash === b.hash && a.recordId === b.recordId;
  return (
    a.mode === b.mode &&
    a.outcome === b.outcome &&
    a.status === b.status &&
    a.location === b.location &&
    a.body === b.body &&
    a.error === b.error
  );
}
