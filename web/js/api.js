// 浏览器端 API 客户端：所有请求带 X-Request-Id，错误统一为 ApiError。

let seq = 0;
export function newRequestId(prefix = "web") {
  seq += 1;
  return `${prefix}-${Date.now().toString(36)}-${seq}-${Math.random().toString(36).slice(2, 8)}`;
}

export class ApiError extends Error {
  constructor(status, code, message, body) {
    super(message || `请求失败 ${status}`);
    this.name = "ApiError";
    this.status = status;
    this.code = code || `HTTP_${status}`;
    this.body = body;
  }
}

async function request(method, path, options = {}) {
  const rid = newRequestId(options.prefix || "web");
  const headers = { "X-Request-Id": rid, ...(options.headers || {}) };
  let res;
  try {
    res = await fetch(path, { method, headers, body: options.body, signal: options.signal });
  } catch (err) {
    if (err.name === "AbortError") throw err;
    throw new ApiError(0, "NETWORK", `网络请求失败: ${err.message}`);
  }
  const text = await res.text();
  let json = null;
  try {
    json = text ? JSON.parse(text) : null;
  } catch {
    json = { raw: text };
  }
  if (!res.ok) {
    const e = (json && json.error) || {};
    throw new ApiError(res.status, e.code || `HTTP_${res.status}`, e.message || `请求失败（${res.status}）`, json);
  }
  return json;
}

const json = (obj) => ({ headers: { "Content-Type": "application/json" }, body: JSON.stringify(obj) });

export const api = {
  health: () => request("GET", "/api/health"),
  catalog: () => request("GET", "/api/catalog"),
  listCases: () => request("GET", "/api/cases"),
  listSources: () => request("GET", "/api/sources"),
  deleteSource: (sourceId) => request("DELETE", `/api/sources/${encodeURIComponent(sourceId)}`, { prefix: "srcdel" }),
  getCase: (caseId, signal) =>
    request("GET", `/api/cases/${encodeURIComponent(caseId)}`, { signal, prefix: "getcase" }),
  createCase: (payload) =>
    request("POST", "/api/cases", json({ ...payload, request_id: newRequestId("create") })),
  setType: (caseId, articleType, baseRev) =>
    request("POST", `/api/cases/${encodeURIComponent(caseId)}/type`,
      json({ article_type: articleType, base_rev: baseRev || 0, request_id: newRequestId("type") })),
  confirmDecl: (caseId, declId, baseRev, by) =>
    request("POST", `/api/cases/${encodeURIComponent(caseId)}/declarations/${encodeURIComponent(declId)}/confirm`,
      json({ base_rev: baseRev || 0, by: by || "申请人", request_id: newRequestId("decl") })),
  supplement: (caseId, baseRev, note) =>
    request("POST", `/api/cases/${encodeURIComponent(caseId)}/supplement`,
      json({ base_rev: baseRev || 0, note: note || "", request_id: newRequestId("sup") })),
  generateRequestList: (caseId, baseRev) =>
    request("POST", `/api/cases/${encodeURIComponent(caseId)}/request-list`,
      json({ base_rev: baseRev || 0, request_id: newRequestId("rlist") })),
  cleanupPending: (caseId, pendingId, confirm, baseRev) =>
    request("POST", `/api/cases/${encodeURIComponent(caseId)}/pending/${encodeURIComponent(pendingId)}/cleanup`,
      json({ confirm: Boolean(confirm), base_rev: baseRev || 0, request_id: newRequestId("clean") })),
  restorePending: (caseId, pendingId, baseRev) =>
    request("POST", `/api/cases/${encodeURIComponent(caseId)}/pending/${encodeURIComponent(pendingId)}/restore`,
      json({ base_rev: baseRev || 0, request_id: newRequestId("restore") })),
  submit: (caseId, baseRev, by) =>
    request("POST", `/api/cases/${encodeURIComponent(caseId)}/submit`,
      json({ base_rev: baseRev || 0, by: by || "申请人", request_id: newRequestId("submit") })),
  uploadJson: (caseId, payload) =>
    request("POST", `/api/cases/${encodeURIComponent(caseId)}/attachments`,
      json({ ...payload, request_id: payload.request_id || newRequestId("upjson") })),
  uploadFile: (caseId, slotId, file, baseRev, by) => {
    const form = new FormData();
    form.append("file", file);
    form.append("slot_id", slotId);
    form.append("base_rev", String(baseRev || 0));
    form.append("by", by || "申请人");
    form.append("note", "页面上传");
    form.append("request_id", newRequestId("upfile"));
    return request("POST", `/api/cases/${encodeURIComponent(caseId)}/attachments`, { body: form, prefix: "upload" });
  },
  debugRequests: (limit = 100) =>
    request("GET", `/api/debug/requests?limit=${limit}`, { prefix: "trace" }),
};

// 不同动作端点可能直接返回 View，也可能包一层 { case: View }。
export function unwrapView(payload) {
  return payload && payload.case ? payload.case : payload;
}
