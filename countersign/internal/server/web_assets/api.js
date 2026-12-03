// API 封装：统一超时、离线/超时错误提示、幂等键与本地重试。
(function () {
  const REQUEST_TIMEOUT_MS = 2500;

  // 同一幂等键的在途请求共享一个 Promise，
  // 快速重复点击或回到前台重新投递时只会发出一次网络请求。
  const inflight = new Map();

  function newIdempotencyKey() {
    if (window.crypto && crypto.randomUUID) {
      return crypto.randomUUID();
    }
    return "k-" + Date.now() + "-" + Math.random().toString(16).slice(2);
  }

  class ApiError extends Error {
    constructor(message, kind, status, retryContext) {
      super(message);
      this.kind = kind; // offline | timeout | http | network
      this.status = status;
      this.retryContext = retryContext;
    }
  }

  async function request(method, path, body, options = {}) {
    const key = options.idempotencyKey ||
      (method === "GET" ? "" : newIdempotencyKey());

      const doFetch = async () => {
      const controller = new AbortController();
      const timer = setTimeout(() => controller.abort(), REQUEST_TIMEOUT_MS);
      try {
        const headers = { "Content-Type": "application/json" };
        if (key) headers["Idempotency-Key"] = key;
        const resp = await fetch(path, {
          method,
          headers,
          body: body ? JSON.stringify(body) : undefined,
          signal: controller.signal,
        });
        const data = await resp.json().catch(() => ({}));
        if (!resp.ok) {
          const kind = resp.status === 503 ? "offline" : "http";
          throw new ApiError(data.message || `请求失败（${resp.status}）`, kind, resp.status,
            { method, path, body, key });
        }
        return data;
      } catch (err) {
        if (err instanceof ApiError) throw err;
        if (err.name === "AbortError") {
          throw new ApiError("请求超时，可在链路恢复后重试", "timeout", 0,
            { method, path, body, key });
        }
        throw new ApiError("网络异常，可在链路恢复后重试", "network", 0,
          { method, path, body, key });
      } finally {
        clearTimeout(timer);
      }
    };

    if (!key) return doFetch();

    // 写请求合并：同键在途时复用同一个 Promise，杜绝重复投递。
    if (inflight.has(key)) return inflight.get(key);
    const promise = doFetch().finally(() => inflight.delete(key));
    inflight.set(key, promise);
    return promise;
  }

  // 带本地重试的请求：离线/超时/网络错误时由调用方决定是否重试，
  // 重试沿用同一个幂等键，后端因此只保留一份结果。
  async function requestWithRetry(method, path, body, opts) {
    const ctx = { ...(opts || {}) };
    // 首次调用就固化幂等键，保证离线/超时后的每次重试都落到同一份结果上。
    if (!ctx.idempotencyKey) ctx.idempotencyKey = newIdempotencyKey();
    try {
      return await request(method, path, body, ctx);
    } catch (err) {
      if (ctx.onRetry) {
        const retry = await ctx.onRetry(err);
        if (retry) {
          return requestWithRetry(method, path, body, {
            ...ctx,
            idempotencyKey: ctx.idempotencyKey,
          });
        }
      }
      throw err;
    }
  }

  window.Api = {
    get: (path, opts) => request("GET", path, null, opts),
    post: (path, body, opts) => requestWithRetry("POST", path, body, opts),
    put: (path, body, opts) => requestWithRetry("PUT", path, body, opts),
    ApiError,
  };
})();
