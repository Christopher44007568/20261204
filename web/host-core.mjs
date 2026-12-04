// host-core.mjs — framework-free reader state machine.
// Pure logic with no DOM access so it can be unit-tested with `node --test`
// and reused by the browser glue (host.js).

export const READER_MESSAGE_PREFIX = "__reader";
export const HOST_MESSAGE_PREFIX = "__readerHost";

/** Per-page scroll memory plus generic position memory. */
export function createScrollMemory() {
  const positions = new Map();
  return {
    set(pageId, y, max = 0) {
      const prev = positions.get(pageId) || {};
      const top = Math.max(0, Math.round(Number(y) || 0));
      const extent = Math.max(0, Math.round(Number(max) || 0));
      positions.set(pageId, {
        y: top,
        max: extent,
        ratio: extent > 0 ? Math.min(1, top / extent) : (top > 0 ? 1 : 0),
        updatedAt: Date.now(),
      });
      return positions.get(pageId);
    },
    get(pageId) {
      return positions.get(pageId) || { y: 0, max: 0, ratio: 0 };
    },
    getAll() {
      return Object.fromEntries(positions);
    },
    hydrate(map) {
      if (!map || typeof map !== "object") return;
      for (const [id, v] of Object.entries(map)) {
        if (v && typeof v.y === "number") positions.set(id, v);
      }
    },
    clear() {
      positions.clear();
    },
  };
}

/** Monotonic navigation epoch guard: stale async results are rejected. */
export function createNavGuard() {
  let epoch = 0;
  let currentPageId = null;
  return {
    begin(pageId) {
      epoch += 1;
      currentPageId = pageId;
      return epoch;
    },
    get epoch() {
      return epoch;
    },
    get currentPageId() {
      return currentPageId;
    },
    isCurrent(token) {
      return token === epoch;
    },
  };
}

/**
 * Classify a link URL observed inside the isolated frame.
 * @param {string} rawUrl absolute URL (bridge resolves relative links)
 * @param {{origin:string, pages:Array<{id:string,logical:string}>}} ctx
 */
export function classifyLink(rawUrl, ctx) {
  let url;
  try {
    url = new URL(rawUrl);
  } catch {
    return { kind: "invalid", url: String(rawUrl) };
  }
  const httpish = url.protocol === "http:" || url.protocol === "https:";
  if (!httpish) {
    return { kind: "unsupported-protocol", url: url.href, protocol: url.protocol };
  }
  const origin = ctx.origin;
  if (url.origin !== origin) {
    return { kind: "external", url: url.href, host: url.hostname };
  }
  const pageByLogical = new Map((ctx.pages || []).map((p) => [p.logical, p.id]));
  if (url.pathname.startsWith("/__pack/page/")) {
    const id = decodeURIComponent(url.pathname.slice("/__pack/page/".length)).split("/")[0];
    if (pageByID(ctx.pages, id)) return { kind: "page", pageId: id, url: url.href };
    return { kind: "unknown-page", pageId: id, url: url.href };
  }
  if (url.pathname.startsWith("/__pack/m/")) {
    const logical = decodeURIComponent(url.pathname.slice("/__pack/m/".length)).replace(/^\/+/, "");
    const pageId = pageByLogical.get(logical) || pageByLogical.get(stripIndex(logical));
    if (pageId) return { kind: "page", pageId, logical, url: url.href };
    return { kind: "mapped-resource", logical, url: url.href };
  }
  // Same origin but outside the pack mapping namespace (host UI / API).
  return { kind: "boundary", url: url.href, pathname: url.pathname };
}

function pageByID(pages, id) {
  return (pages || []).some((p) => p.id === id);
}

function stripIndex(logical) {
  return logical.replace(/\/index\.html?$/i, "/");
}

/** Compare the local mapping verdict with the late response-service verdict. */
export function reconcileResults(local, late) {
  if (!local || !late) {
    return { state: "pending", agreed: false, reasons: {} };
  }
  const localBad = local.status === "missing" || local.status === "unavailable";
  const lateBad = late.status === "missing" || late.status === "unavailable";
  const agreed = local.status === late.status && localBad === lateBad;
  return {
    state: agreed ? "agreed" : "conflict",
    agreed,
    reasons: { local: local.reason || "", late: late.reason || "" },
    summary: agreed
      ? "两处结果一致"
      : "两处结果不一致：已并列展示各自原因，阅读器不自动选择或覆盖",
  };
}

/**
 * Result coordinator tied to navigation epochs. The local mapping result is
 * immediate; the response-service result may arrive late. A late result for
 * an old epoch is dropped and never touches the current comparison.
 */
export function createResultCoordinator() {
  let epoch = 0;
  let pageId = null;
  let local = null;
  let late = null;
  let comparison = null;
  const dropped = [];

  function evaluate() {
    comparison = reconcileResults(local, late);
    return { accepted: true, epoch, pageId, comparison, local, late };
  }

  return {
    start(nextPageId) {
      epoch += 1;
      pageId = nextPageId;
      local = null;
      late = null;
      comparison = null;
      return epoch;
    },
    setLocal(token, result) {
      if (token !== epoch) return { accepted: false, reason: "stale-epoch", epoch, token };
      local = result;
      return evaluate();
    },
    receiveLate(token, result) {
      if (token !== epoch) {
        const entry = { at: new Date().toISOString(), token, current: epoch, pageId: result?.pageId || null };
        dropped.push(entry);
        return { accepted: false, dropped: true, reason: "stale-epoch", ...entry };
      }
      late = result;
      return evaluate();
    },
    get state() {
      return { epoch, pageId, local, late, comparison, dropped: [...dropped] };
    },
  };
}

/** Bounded event log shared by the UI and tests. */
export function createEventLog(capacity = 300) {
  const entries = [];
  let seq = 0;
  return {
    add(level, type, message, data = null) {
      seq += 1;
      const entry = { seq, time: new Date().toISOString(), level, type, message, data };
      entries.push(entry);
      if (entries.length > capacity) entries.shift();
      return entry;
    },
    list() {
      return [...entries];
    },
    clear() {
      entries.length = 0;
    },
  };
}

/** FIFO queue of external-link confirmation requests. */
export function createExternalQueue() {
  const queue = [];
  return {
    enqueue(req) {
      queue.push({ ...req, queuedAt: Date.now(), status: "pending" });
      return queue.length;
    },
    peek() {
      return queue[0] || null;
    },
    resolve(decision) {
      const head = queue.shift();
      if (head) head.status = decision; // confirmed | canceled
      return head || null;
    },
    pendingCount() {
      return queue.filter((q) => q.status === "pending").length;
    },
    all() {
      return [...queue];
    },
  };
}

/** Safe host-origin persistence; content frames never share this storage. */
export function createPrefs(storage, key = "reader.host.prefs.v1") {
  let cache = {};
  let available = false;
  try {
    if (storage && typeof storage.getItem === "function") {
      const raw = storage.getItem(key);
      if (raw) cache = JSON.parse(raw);
      available = true;
    }
  } catch {
    available = false;
    cache = {};
  }
  return {
    get(keyName, fallback = null) {
      return keyName in cache ? cache[keyName] : fallback;
    },
    set(keyName, value) {
      cache[keyName] = value;
      if (!available) return false;
      try {
        storage.setItem(key, JSON.stringify(cache));
        return true;
      } catch {
        return false;
      }
    },
    all() {
      return { ...cache };
    },
    storageAvailable() {
      return available;
    },
  };
}

/** Throttle helper for scroll reports. */
export function throttle(fn, waitMs) {
  let last = 0;
  let timer = null;
  let lastArgs = null;
  return function throttled(...args) {
    lastArgs = args;
    const now = Date.now();
    const remaining = waitMs - (now - last);
    if (remaining <= 0) {
      last = now;
      fn(...args);
    } else if (!timer) {
      timer = setTimeout(() => {
        last = Date.now();
        timer = null;
        fn(...lastArgs);
      }, remaining);
    }
  };
}
