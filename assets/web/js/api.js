const JSON_HEADERS = { "Content-Type": "application/json" };

export class ApiError extends Error {
  constructor(message, options) {
    super(message);
    this.name = "ApiError";
    this.status = options.status;
    this.code = options.code || "request_failed";
    this.fields = options.fields || null;
    this.requestId = options.requestId || "";
  }
}

export function clientRequestId(prefix = "cli") {
  const bytes = new Uint8Array(6);
  crypto.getRandomValues(bytes);
  return `req_${prefix}_${Array.from(bytes, (b) => b.toString(16).padStart(2, "0")).join("")}`;
}

async function parseResponse(response) {
  const text = await response.text();
  let data = null;
  if (text) {
    try {
      data = JSON.parse(text);
    } catch {
      data = null;
    }
  }
  return { text, data };
}

export async function api(path, options = {}) {
  const method = options.method || "GET";
  const headers = { Accept: "application/json", ...(options.headers || {}) };
  const init = { method, headers, signal: options.signal, cache: "no-store" };
  if (options.body !== undefined) {
    headers["Content-Type"] = JSON_HEADERS["Content-Type"];
    init.body = JSON.stringify(options.body);
  }
  let response;
  try {
    response = await fetch(path, init);
  } catch (error) {
    if (error.name === "AbortError") throw error;
    throw new ApiError("could not reach the gallery service", { code: "network_error" });
  }
  const { text, data } = await parseResponse(response);
  const requestId = response.headers.get("X-Request-ID") || (data && data.requestId) || "";
  if (!response.ok) {
    const detail = data && data.error ? data.error : {};
    throw new ApiError(detail.message || `request failed with ${response.status}`, {
      status: response.status,
      code: detail.code || `http_${response.status}`,
      fields: detail.fields || null,
      requestId: detail.requestId || requestId,
    });
  }
  if (!data) {
    throw new ApiError("service returned malformed JSON", {
      status: response.status, code: "malformed_json", requestId,
    });
  }
  return { data, text, status: response.status, requestId, headers: response.headers };
}

export async function probeFault(instanceId, mode, delayMs, options = {}) {
  const requestId = clientRequestId("fault");
  const started = performance.now();
  let response;
  try {
    response = await fetch(`/api/instances/${encodeURIComponent(instanceId)}/fault`, {
      method: "POST",
      headers: {
        "Content-Type": "application/json",
        Accept: "application/json",
        "X-Request-ID": requestId,
      },
      body: JSON.stringify({ mode, delayMs }),
      signal: options.signal,
      cache: "no-store",
    });
  } catch (error) {
    if (error.name === "AbortError") throw error;
    return {
      requestId, clientRequestId: requestId, ok: false, status: 0,
      networkError: error.message, elapsedMs: performance.now() - started,
      text: "", data: null, faultHeader: "", malformed: false,
    };
  }
  const { text, data } = await parseResponse(response);
  return {
    requestId: response.headers.get("X-Request-ID") || requestId,
    clientRequestId: requestId,
    ok: response.ok,
    status: response.status,
    statusText: response.statusText,
    text,
    data,
    faultHeader: response.headers.get("X-Gallery-Fault") || "",
    malformed: Boolean(text && data === null),
    elapsedMs: Math.round(performance.now() - started),
  };
}

export const GalleryApi = {
  health: () => api("/api/health"),
  plugins: () => api("/api/plugins"),
  instances: () => api("/api/instances"),
  instance: (id, signal) => api(`/api/instances/${encodeURIComponent(id)}`, { signal }),
  create: (body, signal) => api("/api/instances", { method: "POST", body, signal }),
  pause: (id, signal) => api(`/api/instances/${encodeURIComponent(id)}/pause`, { method: "POST", signal }),
  resume: (id, signal) => api(`/api/instances/${encodeURIComponent(id)}/resume`, { method: "POST", signal }),
  close: (id, signal) => api(`/api/instances/${encodeURIComponent(id)}/close`, { method: "POST", signal }),
  rebuild: (id, signal) => api(`/api/instances/${encodeURIComponent(id)}/rebuild`, { method: "POST", signal }),
  message: (id, type, payload, signal) => api(`/api/instances/${encodeURIComponent(id)}/messages`, {
    method: "POST", body: { type, payload }, signal,
  }),
  event: (id, type, payload, signal) => api(`/api/instances/${encodeURIComponent(id)}/events`, {
    method: "POST", body: { type, payload }, signal,
  }),
  evidence: (instanceId = "", limit = 100, signal) => api(
    `/api/evidence?limit=${limit}${instanceId ? `&instanceId=${encodeURIComponent(instanceId)}` : ""}`,
    { signal },
  ),
  recordIgnored: (instanceId, requestId, reason, signal) => api("/api/evidence/ignored", {
    method: "POST", body: { instanceId, requestId, reason }, signal,
  }),
  faults: () => api("/api/harness/faults"),
  reset: (seed) => api("/api/harness/reset", { method: "POST", body: { seed } }),
};
