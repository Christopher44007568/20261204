(function () {
  "use strict";

  const CHANNEL = "isolated-gallery";
  const params = new URLSearchParams(window.location.search);
  const instanceId = params.get("instance") || "unknown";
  const generation = Number(params.get("generation") || "0");
  const declaredIdentity = params.get("identity") || "";
  const bootNonce = randomHex(8);
  const handlers = new Map();
  const timers = new Map();
  let timerSeq = 0;
  let disposed = false;
  let lastReportedAt = 0;
  let state = {
    status: "booting",
    permissions: [],
    allowedMessages: [],
    details: {},
  };

  function randomHex(bytes) {
    const arr = new Uint8Array(bytes);
    crypto.getRandomValues(arr);
    return Array.from(arr, (n) => n.toString(16).padStart(2, "0")).join("");
  }

  function envelope(kind, extra) {
    return Object.assign({
      channel: CHANNEL,
      v: 1,
      kind,
      instanceId,
      generation,
      identity: declaredIdentity,
      realmNonce: bootNonce,
    }, extra || {});
  }

  function post(kind, extra) {
    if (disposed) return false;
    try {
      parent.postMessage(envelope(kind, extra), "*");
      return true;
    } catch (error) {
      return false;
    }
  }

  function hasPermission(permission) {
    return state.permissions.indexOf(permission) !== -1;
  }

  function canMessage(type) {
    return state.allowedMessages.indexOf(type) !== -1;
  }

  function emit(type, payload) {
    if (disposed || state.status !== "active") return false;
    if (!canMessage(type)) {
      console.warn("[isolation] outbound message is not whitelisted:", type);
      return false;
    }
    post("event", {
      type,
      payload: payload === undefined ? null : payload,
      messageId: "pm_" + randomHex(6),
      emittedAt: Date.now(),
    });
    return true;
  }

  function notifyStatus() {
    const detail = {
      status: state.status,
      permissions: state.permissions.slice(),
      allowedMessages: state.allowedMessages.slice(),
      active: state.status === "active",
      realmNonce: bootNonce,
    };
    document.dispatchEvent(new CustomEvent("isolation:status", { detail }));
    const handler = handlers.get("__status");
    if (handler) safeCall(handler, detail);
  }

  function safeCall(fn, ...args) {
    if (typeof fn !== "function") return;
    try {
      const result = fn(...args);
      if (result && typeof result.catch === "function") {
        result.catch((error) => reportError(error));
      }
    } catch (error) {
      reportError(error);
    }
  }

  function reportError(error) {
    if (disposed) return;
    const info = error instanceof Error
      ? { name: error.name, message: error.message, stack: error.stack }
      : { name: "Error", message: String(error), stack: "" };
    if (info.message === "Script error." && state.details.lastError && Date.now() - lastReportedAt < 1500) {
      return;
    }
    state.details.lastError = info;
    lastReportedAt = Date.now();
    post("health", {
      severity: "error",
      message: info.message,
      stack: info.stack,
      realmNonce: bootNonce,
      at: Date.now(),
    });
  }

  function clearTimer(id) {
    const entry = timers.get(id);
    if (!entry) return false;
    if (entry.type === "interval") window.clearInterval(entry.token);
    else window.clearTimeout(entry.token);
    timers.delete(id);
    return true;
  }

  function clearTimers() {
    for (const id of Array.from(timers.keys())) clearTimer(id);
  }

  function on(type, fn) {
    if (typeof fn !== "function") throw new TypeError("handler must be a function");
    handlers.set(type, fn);
    return function off() {
      if (handlers.get(type) === fn) handlers.delete(type);
    };
  }

  function setTimer(type, fn, ms) {
    if (!hasPermission("timer")) {
      console.warn("[isolation] timer permission is not granted");
      return null;
    }
    const id = "timer_" + (++timerSeq);
    const token = type === "interval" ? window.setInterval(fn, ms) : window.setTimeout(function () {
      timers.delete(id);
      fn();
    }, ms);
    timers.set(id, { type, token });
    return id;
  }

  function init(payload) {
    state = {
      status: payload.status === "paused" ? "paused" : "active",
      permissions: Array.isArray(payload.permissions) ? payload.permissions.slice() : [],
      allowedMessages: Array.isArray(payload.allowedMessages) ? payload.allowedMessages.slice() : [],
      details: payload.context && typeof payload.context === "object" ? payload.context : {},
    };
    document.documentElement.dataset.paused = state.status === "paused" ? "true" : "false";
    notifyStatus();
    safeCall(handlers.get("init"), {
      permissions: state.permissions,
      allowedMessages: state.allowedMessages,
      context: state.details,
      realmNonce: bootNonce,
    });
    post("ack", { action: "init", status: state.status });
  }

  function runCommand(entry) {
    if (disposed || state.status !== "active") {
      post("ignored", { reason: "instance_inactive", type: entry.type });
      return;
    }
    if (!canMessage(entry.type)) {
      post("ignored", { reason: "message_not_whitelisted", type: entry.type });
      return;
    }
    const fn = handlers.get(entry.type);
    if (!fn) {
      post("ignored", { reason: "no_handler", type: entry.type });
      return;
    }
    safeCall(fn, entry.payload, { messageId: entry.messageId, type: entry.type });
  }

  function handleControl(action) {
    if (action === "pause") {
      state.status = "paused";
      clearTimers();
      document.documentElement.dataset.paused = "true";
      notifyStatus();
      safeCall(handlers.get("pause"));
    } else if (action === "resume") {
      if (disposed) return;
      state.status = "active";
      document.documentElement.dataset.paused = "false";
      notifyStatus();
      safeCall(handlers.get("resume"));
    } else if (action === "close") {
      const closeHandler = handlers.get("close");
      disposed = true;
      clearTimers();
      safeCall(closeHandler);
      handlers.clear();
      document.documentElement.dataset.closed = "true";
    }
  }

  window.addEventListener("message", function (event) {
    const data = event.data;
    if (!data || data.channel !== CHANNEL || disposed) return;
    if (data.instanceId !== instanceId || Number(data.generation) !== generation) return;
    if (event.source !== parent) return;
    if (data.kind === "init") init(data.payload || {});
    else if (data.kind === "command") runCommand(data.payload || {});
    else if (data.kind === "control") handleControl(data.action);
  });

  window.addEventListener("error", function (event) {
    reportError(event.error || new Error(event.message || "unknown error"));
  });

  window.addEventListener("unhandledrejection", function (event) {
    reportError(event.reason || new Error("unhandled rejection"));
  });

  document.addEventListener("DOMContentLoaded", function () {
    document.documentElement.dataset.realm = bootNonce;
  });

  window.addEventListener("load", function () {
    window.setTimeout(function () {
      post("ready", { bootNonce, url: window.location.pathname });
    }, 0);
  });

  window.IsolationBridge = {
    instanceId,
    generation,
    realmNonce: bootNonce,
    identity: declaredIdentity,
    on,
    emit,
    can: hasPermission,
    canMessage,
    isActive: function () { return !disposed && state.status === "active"; },
    getStatus: function () {
      return {
        status: state.status,
        permissions: state.permissions.slice(),
        allowedMessages: state.allowedMessages.slice(),
        realmNonce: bootNonce,
      };
    },
    every: function (fn, ms) { return setTimer("interval", fn, ms); },
    after: function (fn, ms) { return setTimer("timeout", fn, ms); },
    clearTimer,
    clearTimers,
    reportError,
    log: function (...args) {
      if (state.active !== false) console.info("[realm " + bootNonce + "]", ...args);
    },
  };
})();
