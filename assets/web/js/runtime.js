import { GalleryApi, probeFault } from "./api.js";

const CHANNEL = "isolated-gallery";
let runtimeSeq = 0;

function shortNonce() {
  const bytes = new Uint8Array(4);
  crypto.getRandomValues(bytes);
  return Array.from(bytes, (b) => b.toString(16).padStart(2, "0")).join("");
}

export class IsolatedRuntime {
  constructor(options) {
    this.instance = options.instance;
    this.plugin = options.plugin;
    this.callbacks = options.callbacks || {};
    this.instanceId = this.instance.id;
    this.generation = this.instance.generation;
    this.identity = this.instance.identity;
    this.permissions = new Set(this.instance.permissions || []);
    this.allowedMessages = new Set(this.instance.allowedMessages || []);
    this.status = this.instance.status || "active";
    this.disposed = false;
    this.ready = false;
    this.realmNonce = "";
    this.epoch = 0;
    this.sequence = ++runtimeSeq;
    this.eventCount = 0;
    this.delivered = 0;
    this.rejected = 0;
    this.ignoredReplies = 0;
    this.lastEvent = null;
    this.lastFault = null;
    this.errorInfo = null;
    this.container = null;
    this.iframe = null;
    this.pending = new Set();
    this.probes = new Set();
    this.windowAbort = new AbortController();
    this.onWindowMessage = this.handleWindowMessage.bind(this);
    this.onIframeLoad = this.handleIframeLoad.bind(this);
  }

  mount(container) {
    if (this.disposed) throw new Error("runtime is disposed");
    this.container = container;
    const iframe = document.createElement("iframe");
    iframe.className = "realm-frame";
    iframe.title = `${this.instance.label} isolated preview`;
    iframe.setAttribute("sandbox", "allow-scripts");
    iframe.setAttribute("referrerpolicy", "no-referrer");
    iframe.setAttribute("loading", "eager");
    iframe.dataset.instanceId = this.instanceId;
    iframe.dataset.generation = String(this.generation);
    iframe.src = `${this.plugin.entry}?instance=${encodeURIComponent(this.instanceId)}` +
      `&generation=${this.generation}&identity=${encodeURIComponent(this.identity)}` +
      `&runtime=${this.sequence}`;
    iframe.addEventListener("load", this.onIframeLoad);
    window.addEventListener("message", this.onWindowMessage, { signal: this.windowAbort.signal });
    this.iframe = iframe;
    container.appendChild(iframe);
    return this;
  }

  handleIframeLoad() {
    if (this.disposed) return;
    this.sendInit("iframe-load");
  }

  sendInit(reason) {
    this.post("init", {
      instanceId: this.instanceId,
      generation: this.generation,
      status: this.status,
      permissions: Array.from(this.permissions),
      allowedMessages: Array.from(this.allowedMessages),
      context: {
        label: this.instance.label,
        pluginId: this.plugin.id,
        identity: this.identity,
        reason,
      },
    });
  }

  post(kind, payload, extra = {}) {
    if (this.disposed || !this.iframe || !this.iframe.contentWindow) return false;
    this.iframe.contentWindow.postMessage({
      channel: CHANNEL,
      v: 1,
      kind,
      instanceId: this.instanceId,
      generation: this.generation,
      identity: this.identity,
      payload,
      ...extra,
    }, "*");
    return true;
  }

  handleWindowMessage(event) {
    if (this.disposed || !this.iframe || event.source !== this.iframe.contentWindow) return;
    const data = event.data;
    if (!data || data.channel !== CHANNEL) return;
    if (data.instanceId !== this.instanceId || Number(data.generation) !== this.generation) {
      this.rejected += 1;
      this.callbacks.onMessageRejected?.(this, {
        reason: "stale_runtime_identity", type: data.type || "", data,
      });
      return;
    }
    if (data.kind === "ready" || data.kind === "ack") {
      this.realmNonce = data.bootNonce || data.realmNonce || this.realmNonce;
      this.ready = true;
      this.sendInit("ready-" + shortNonce());
      this.callbacks.onReady?.(this, { realmNonce: this.realmNonce, data });
      return;
    }
    if (data.kind === "event") {
      this.receiveEvent(data);
      return;
    }
    if (data.kind === "health") {
      this.errorInfo = { message: data.message, stack: data.stack, at: data.at };
      this.callbacks.onRuntimeError?.(this, this.errorInfo);
      return;
    }
    if (data.kind === "ignored") {
      this.rejected += 1;
      this.callbacks.onMessageRejected?.(this, { reason: data.reason, type: data.type });
    }
  }

  receiveEvent(data) {
    const type = data.type || "";
    if (this.status !== "active") {
      this.rejected += 1;
      this.callbacks.onMessageRejected?.(this, { reason: "instance_paused", type });
      return;
    }
    if (!this.allowedMessages.has(type)) {
      this.rejected += 1;
      this.callbacks.onMessageRejected?.(this, { reason: "event_not_whitelisted", type });
      return;
    }
    this.eventCount += 1;
    this.lastEvent = { type, payload: data.payload, at: Date.now() };
    this.callbacks.onEvent?.(this, type, data.payload, data);
    this.reportEvent(type, data.payload);
  }

  reportEvent(type, payload) {
    const token = this.epoch;
    const controller = new AbortController();
    this.pending.add(controller);
    GalleryApi.event(this.instanceId, type, payload, controller.signal)
      .catch((error) => {
        if (error.name === "AbortError" || this.disposed) return;
        this.callbacks.onApiError?.(this, error, { phase: "event-report", type });
      })
      .finally(() => this.pending.delete(controller));
  }

  isCurrent(token) {
    return !this.disposed && this.epoch === token && this.status === "active";
  }

  async send(type, payload) {
    if (this.disposed) {
      return { ignored: true, reason: "runtime_disposed" };
    }
    if (this.status !== "active") {
      this.rejected += 1;
      this.callbacks.onMessageRejected?.(this, { reason: "instance_paused", type });
      return { ignored: true, reason: "instance_paused" };
    }
    if (!this.allowedMessages.has(type)) {
      this.rejected += 1;
      this.callbacks.onMessageRejected?.(this, { reason: "message_not_whitelisted", type });
      return { ignored: true, reason: "message_not_whitelisted" };
    }

    const token = this.epoch;
    const controller = new AbortController();
    this.pending.add(controller);
    let result;
    try {
      result = await GalleryApi.message(this.instanceId, type, payload, controller.signal);
    } catch (error) {
      if (error.name === "AbortError") return { ignored: true, reason: "runtime_lifecycle_changed" };
      this.callbacks.onGateError?.(this, error, { type });
      return { error, ignored: false };
    } finally {
      this.pending.delete(controller);
    }
    if (!this.isCurrent(token)) {
      const requestId = result.requestId || "";
      await this.recordStaleReply(requestId, "message gate response arrived after lifecycle change");
      return { ignored: true, reason: "stale_gate_response", requestId };
    }
    const messageId = `msg_${shortNonce()}`;
    this.post("command", {
      type, payload: payload === undefined ? null : payload, messageId,
      acceptedRequestId: result.requestId,
    }, { messageId });
    this.delivered += 1;
    this.callbacks.onDelivered?.(this, { type, payload, messageId, requestId: result.requestId });
    return { delivered: true, type, messageId, requestId: result.requestId, result };
  }

  async recordStaleReply(requestId, reason) {
    this.ignoredReplies += 1;
    const detail = { requestId, reason, instanceId: this.instanceId, at: Date.now() };
    this.callbacks.onStaleReply?.(this, detail);
    try {
      await GalleryApi.recordIgnored(this.instanceId, requestId, reason);
    } catch {
      // Evidence is best-effort; the client-side ignore counter remains authoritative.
    }
  }

  applyPaused(reason) {
    if (this.disposed) return;
    this.status = "paused";
    this.epoch += 1;
    this.abortPending();
    this.post("control", null, { action: "pause", reason });
    this.callbacks.onStatus?.(this, "paused", reason);
  }

  applyActive(reason) {
    if (this.disposed) return;
    this.status = "active";
    this.epoch += 1;
    this.post("control", null, { action: "resume", reason });
    this.callbacks.onStatus?.(this, "active", reason);
  }

  async pause() {
    const result = await GalleryApi.pause(this.instanceId);
    if (this.disposed) {
      await this.recordStaleReply(result.requestId, "pause response arrived after instance disposal");
      return { ignored: true, reason: "disposed_before_pause_response", requestId: result.requestId };
    }
    this.instance = result.data.instance;
    this.applyPaused("server-pause");
    return { ignored: false, instance: result.data.instance, requestId: result.requestId };
  }

  async resume() {
    const result = await GalleryApi.resume(this.instanceId);
    if (this.disposed) {
      await this.recordStaleReply(result.requestId, "resume response arrived after instance disposal");
      return { ignored: true, reason: "disposed_before_resume_response", requestId: result.requestId };
    }
    this.instance = result.data.instance;
    this.applyActive("server-resume");
    return { ignored: false, instance: result.data.instance, requestId: result.requestId };
  }

  abortPending() {
    for (const controller of this.pending) controller.abort();
    this.pending.clear();
  }

  async runFault(mode, delayMs = 0) {
    const controller = new AbortController();
    this.probes.add(controller);
    let result;
    try {
      result = await probeFault(this.instanceId, mode, delayMs, { signal: controller.signal });
    } catch (error) {
      if (error.name === "AbortError") return { ignored: true, reason: "probe_cancelled" };
      throw error;
    } finally {
      this.probes.delete(controller);
    }
    this.lastFault = result;
    if (this.disposed) {
      await this.recordStaleReply(result.requestId, "fault reply arrived after instance closed");
      result.ignored = true;
      return result;
    }
    this.callbacks.onFaultResult?.(this, result);
    return result;
  }

  dispose(reason = "closed") {
    if (this.disposed) return false;
    this.disposed = true;
    this.status = "closed";
    this.epoch += 1;
    this.ready = false;
    this.post("control", null, { action: "close", reason });
    this.abortPending();
    this.windowAbort.abort();
    if (this.iframe) {
      this.iframe.removeEventListener("load", this.onIframeLoad);
      this.iframe.setAttribute("src", "about:blank");
      this.iframe.remove();
      this.iframe = null;
    }
    this.container = null;
    this.callbacks.onDispose?.(this, { reason, instanceId: this.instanceId });
    return true;
  }
}
