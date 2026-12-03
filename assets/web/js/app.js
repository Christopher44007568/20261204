import { GalleryApi } from "./api.js";
import { IsolatedRuntime } from "./runtime.js";
import {
  defaultPayload, escapeHTML, pluginById, pretty, shortId, shortRequest,
  sleep, timeAgo, truncate,
} from "./utils.js";

const state = {
  plugins: [],
  instances: [],
  runtimes: new Map(),
  cards: new Map(),
  faults: [],
  selectedFault: "http_503",
  selectedFilter: "all",
  evidence: [],
  labBusy: false,
  booted: false,
  lastDefaultLabel: "",
  ignoredTotal: 0,
};

const el = {};
const selectors = {
  serviceChip: "#service-chip",
  serviceText: "#service-text",
  refreshBtn: "#refresh-btn",
  newInstanceBtn: "#new-instance-btn",
  gallery: "#gallery-grid",
  empty: "#gallery-empty",
  instanceCount: "#instance-count",
  metricActive: "#metric-active",
  metricMessages: "#metric-messages",
  metricEvents: "#metric-events",
  metricIgnored: "#metric-ignored",
  faultInstance: "#fault-instance",
  faultModes: "#fault-modes",
  faultDelay: "#fault-delay",
  runFaultBtn: "#run-fault-btn",
  raceBtn: "#race-btn",
  faultOutput: "#fault-output",
  consoleState: "#console-state",
  refreshEvidence: "#refresh-evidence",
  evidenceInstance: "#evidence-instance",
  evidenceList: "#evidence-list",
  createDialog: "#create-dialog",
  createForm: "#create-form",
  createSubmit: "#create-submit",
  pluginPicker: "#plugin-picker",
  instanceLabel: "#instance-label",
  permissionList: "#permission-list",
  messageList: "#message-list",
  formError: "#form-error",
  toastStack: "#toast-stack",
  footerVersion: "#footer-version",
};

function cacheElements() {
  for (const [key, selector] of Object.entries(selectors)) {
    el[key] = document.querySelector(selector);
  }
}

function toast(message, type = "info", ttl = 3600) {
  if (!el.toastStack) return;
  const node = document.createElement("div");
  node.className = `toast toast-${type}`;
  node.innerHTML = `<span class="toast-dot"></span><div><strong></strong><small></small></div>`;
  node.querySelector("strong").textContent = type === "error" ? "Rejected" : type === "warn" ? "Attention" : "Gallery";
  node.querySelector("small").textContent = message;
  el.toastStack.appendChild(node);
  while (el.toastStack.children.length > 4) el.toastStack.firstElementChild.remove();
  window.setTimeout(() => {
    node.classList.add("leaving");
    window.setTimeout(() => node.remove(), 240);
  }, ttl);
}

function setService(online, detail = "") {
  if (!el.serviceChip) return;
  el.serviceChip.dataset.state = online ? "online" : "offline";
  el.serviceText.textContent = online ? "Go handler online" : "Go handler offline";
  el.footerVersion.textContent = online ? "API v1 · isolation ready" : detail || "service unavailable";
}

function updateMetrics() {
  const live = Array.from(state.runtimes.values()).filter((runtime) => !runtime.disposed);
  const active = live.filter((runtime) => runtime.status === "active").length;
  const messages = live.reduce((sum, runtime) => sum + runtime.delivered, 0);
  const events = live.reduce((sum, runtime) => sum + runtime.eventCount, 0);
  const ignored = state.ignoredTotal;
  el.metricActive.textContent = String(active);
  el.metricMessages.textContent = String(messages);
  el.metricEvents.textContent = String(events);
  el.metricIgnored.textContent = String(ignored);
  el.instanceCount.textContent = `${live.length} instance${live.length === 1 ? "" : "s"}`;
}

function statusText(runtime) {
  if (!runtime || runtime.disposed) return "closed";
  if (runtime.status === "paused") return "paused";
  if (runtime.errorInfo) return "error";
  return "active";
}

function updateCardStatus(instanceId) {
  const card = state.cards.get(instanceId);
  const runtime = state.runtimes.get(instanceId);
  if (!card || !runtime) return;
  const status = statusText(runtime);
  card.dataset.status = status;
  const pill = card.querySelector("[data-status-pill]");
  if (pill) {
    pill.dataset.status = status;
    pill.innerHTML = `<i></i>${escapeHTML(status)}`;
  }
  const toggle = card.querySelector('[data-action="toggle"]');
  if (toggle) toggle.textContent = runtime.status === "paused" ? "Resume" : "Pause";
  applyFilter();
}

function applyFilter() {
  let visible = 0;
  for (const card of state.cards.values()) {
    const match = state.selectedFilter === "all" || card.dataset.status === state.selectedFilter;
    card.hidden = !match;
    if (match) visible += 1;
  }
  el.gallery.querySelectorAll(".realm-card").forEach((card) => {
    if (!state.cards.has(card.dataset.instanceId)) card.remove();
  });
  if (state.cards.size === 0) {
    el.gallery.innerHTML = `
      <div class="empty-state">
        <span class="empty-glyph">∅</span>
        <strong>No realms in this gallery</strong>
        <small>Create a new isolated instance to begin.</small>
      </div>`;
  } else if (visible === 0) {
    el.gallery.dataset.emptyFilter = "true";
  } else {
    delete el.gallery.dataset.emptyFilter;
  }
  updateMetrics();
}

function messageOptions(instance, plugin) {
  if (!plugin) return [];
  return plugin.messages.filter((message) => {
    if (message.direction !== "in") return false;
    if (!instance.allowedMessages.includes(message.type)) return false;
    return !message.permission || instance.permissions.includes(message.permission);
  });
}

function cardMarkup(instance, plugin) {
  const accent = plugin ? plugin.accent : "#8fa0bb";
  const label = escapeHTML(instance.label);
  const pluginName = escapeHTML(plugin ? plugin.name : instance.pluginId);
  const icon = escapeHTML(plugin ? plugin.icon : "??");
  const status = instance.status === "paused" ? "paused" : "active";
  const granted = instance.permissions.map((permission) => {
    const spec = plugin && plugin.permissions.find((item) => item.id === permission);
    return `<span class="chip perm" title="${escapeHTML(spec ? spec.description : permission)}">${escapeHTML(spec ? spec.label : permission)}</span>`;
  }).join("") || `<span class="chip muted">no grants</span>`;
  const inbound = messageOptions(instance, plugin);
  const options = inbound.map((message) => (
    `<option value="${escapeHTML(message.type)}">${escapeHTML(message.label)} · ${escapeHTML(message.type)}</option>`
  )).join("");
  const commandBar = inbound.length
    ? `<select data-message-select class="mini-select" aria-label="Allowed inbound message">${options}</select>
       <button class="mini-btn" data-action="send">Send</button>`
    : `<span class="no-command">No inbound type fits this privilege envelope.</span>`;
  return `
    <article class="realm-card" data-instance-id="${escapeHTML(instance.id)}" data-status="${status}" data-plugin="${escapeHTML(instance.pluginId)}">
      <header class="card-head">
        <span class="plugin-glyph" style="--accent:${escapeHTML(accent)}">${icon}</span>
        <div class="card-title">
          <h3>${label}</h3>
          <p>${pluginName} <span class="muted-code">#${escapeHTML(shortId(instance.id))}</span></p>
        </div>
        <span class="status-pill" data-status-pill data-status="${status}"><i></i>${status}</span>
      </header>
      <div class="frame-wrap">
        <div class="frame-slot"></div>
        <span class="frame-tag">sandbox=allow-scripts</span>
      </div>
      <div class="realm-readout">
        <div><span>realm nonce</span><code data-realm>handshake…</code></div>
        <div><span>identity</span><code title="${escapeHTML(instance.identity)}">${escapeHTML(shortId(instance.identity, 12))}</code></div>
        <div><span>events</span><strong data-event-count>0</strong></div>
        <div><span>ignored</span><strong data-ignored>0</strong></div>
      </div>
      <div class="card-config">
        <div class="config-line"><span>grants</span><div class="chips">${granted}</div></div>
        <div class="config-line"><span>allowlist</span><div class="chips">
          <span class="chip allow" title="${escapeHTML(instance.allowedMessages.join(', '))}">${instance.allowedMessages.length} message types</span>
          <span class="chip generation">G${instance.generation}</span>
        </div></div>
      </div>
      <div class="command-bar">${commandBar}</div>
      <div class="card-bottom">
        <div class="card-actions">
          <button class="mini-btn" data-action="toggle">${status === "paused" ? "Resume" : "Pause"}</button>
          <button class="mini-btn" data-action="rebuild">Rebuild</button>
          <button class="mini-btn danger" data-action="close">Close</button>
        </div>
        <ol class="event-feed" data-feed><li><span>awaiting realm handshake</span></li></ol>
      </div>
    </article>`;
}

function pushFeed(instanceId, text, tone = "") {
  const card = state.cards.get(instanceId);
  if (!card) return;
  const feed = card.querySelector("[data-feed]");
  if (!feed) return;
  const item = document.createElement("li");
  if (tone) item.dataset.tone = tone;
  const time = document.createElement("time");
  time.textContent = new Date().toLocaleTimeString([], { hour: "2-digit", minute: "2-digit", second: "2-digit" });
  const span = document.createElement("span");
  span.textContent = text;
  item.append(time, span);
  feed.prepend(item);
  while (feed.children.length > 4) feed.lastElementChild.remove();
}

function updateRuntimeReadout(runtime) {
  const card = state.cards.get(runtime.instanceId);
  if (!card) return;
  if (runtime.realmNonce) {
    card.querySelector("[data-realm]").textContent = runtime.realmNonce;
  }
  card.querySelector("[data-event-count]").textContent = String(runtime.eventCount);
  card.querySelector("[data-ignored]").textContent = String(runtime.ignoredReplies);
  updateMetrics();
}

function runtimeCallbacks() {
  return {
    onReady(runtime, info) {
      pushFeed(runtime.instanceId, `realm ${info.realmNonce.slice(0, 10)} ready`, "ok");
      updateRuntimeReadout(runtime);
      updateCardStatus(runtime.instanceId);
    },
    onEvent(runtime, type, payload) {
      if (type === "chaos:state" && payload && payload.mode !== "error") {
        runtime.errorInfo = null;
      }
      pushFeed(runtime.instanceId, `event ${type}`, "event");
      updateRuntimeReadout(runtime);
      updateCardStatus(runtime.instanceId);
      scheduleEvidenceRefresh();
    },
    onMessageRejected(runtime, info) {
      pushFeed(runtime.instanceId, `rejected ${info.type || "message"} · ${info.reason}`, "warn");
    },
    onRuntimeError(runtime, info) {
      runtime.errorInfo = info;
      pushFeed(runtime.instanceId, `isolated fault: ${info.message}`, "error");
      updateCardStatus(runtime.instanceId);
      if (state.cards.has(runtime.instanceId)) {
        toast(`A plugin error is contained in ${runtime.instance.label}. Other realms are untouched.`, "warn", 4500);
      }
    },
    onStatus(runtime, status) {
      pushFeed(runtime.instanceId, status === "paused" ? "paused · config retained" : "resumed · realm retained", `status-${status}`);
      updateCardStatus(runtime.instanceId);
    },
    onDelivered(runtime, info) {
      pushFeed(runtime.instanceId, `→ ${info.type} · ${shortRequest(info.requestId)}`, "delivered");
      updateRuntimeReadout(runtime);
      scheduleEvidenceRefresh();
    },
    onGateError(runtime, error, info) {
      pushFeed(runtime.instanceId, `${error.code} · ${info.type}`, "error");
      if (error.status === 409) runtime.applyPaused("server-conflict");
      toast(`${error.code}: ${error.message}`, "error");
    },
    onApiError(runtime, error, info) {
      if (!runtime.disposed) {
        pushFeed(runtime.instanceId, `${info.phase}: ${error.message}`, "error");
      }
    },
    onStaleReply(runtime, detail) {
      state.ignoredTotal += 1;
      updateRuntimeReadout(runtime);
      pushFeed(runtime.instanceId, `late reply ignored · ${shortRequest(detail.requestId)}`, "stale");
      setConsole(`late reply ignored for ${shortId(runtime.instanceId)}`, "ignored");
      toast("Late reply discarded after disposal and written to evidence.", "warn", 5000);
      scheduleEvidenceRefresh();
    },
    onFaultResult(runtime, result) {
      renderFaultResult(runtime, result);
    },
    onDispose(runtime, info) {
      pushFeed(runtime.instanceId, `disposed · ${info.reason}`);
      updateMetrics();
    },
  };
}

function addInstance(instance, options = {}) {
  if (state.runtimes.has(instance.id)) {
    const existing = state.runtimes.get(instance.id);
    existing.instance = instance;
    if (instance.status === "paused" && existing.status !== "paused") existing.applyPaused("server-state");
    if (instance.status === "active" && existing.status === "paused") existing.applyActive("server-state");
    updateCardStatus(instance.id);
    return existing;
  }
  const plugin = pluginById(state.plugins, instance.pluginId);
  if (!plugin) {
    toast(`Unknown plugin manifest: ${instance.pluginId}`, "error");
    return null;
  }
  const runtime = new IsolatedRuntime({
    instance, plugin, callbacks: runtimeCallbacks(),
  });
  state.runtimes.set(instance.id, runtime);
  const card = document.createElement("div");
  card.innerHTML = cardMarkup(instance, plugin).trim();
  const realmCard = card.firstElementChild;
  state.cards.set(instance.id, realmCard);
  el.gallery.querySelectorAll(".empty-state").forEach((node) => node.remove());
  if (options.index !== undefined && options.index < el.gallery.children.length) {
    el.gallery.insertBefore(realmCard, el.gallery.children[options.index]);
  } else {
    el.gallery.appendChild(realmCard);
  }
  runtime.mount(realmCard.querySelector(".frame-slot"));
  return runtime;
}

function removeCard(instanceId) {
  const card = state.cards.get(instanceId);
  if (card) card.remove();
  state.cards.delete(instanceId);
  applyFilter();
}

function indexOfInstance(instanceId) {
  return state.instances.findIndex((item) => item.id === instanceId);
}

async function closeInstance(instanceId, reason = "user-close") {
  const runtime = state.runtimes.get(instanceId);
  const label = runtime ? runtime.instance.label : shortId(instanceId);
  if (runtime) runtime.dispose(reason);
  state.runtimes.delete(instanceId);
  removeCard(instanceId);
  state.instances = state.instances.filter((instance) => instance.id !== instanceId);
  try {
    const result = await GalleryApi.close(instanceId);
    if (!result.data.closed) throw new Error("server did not confirm close");
    toast(`${label} closed · event listeners and temporary resources released.`, "info");
    return result.data;
  } catch (error) {
    toast(`Close on ${label}: ${error.message}`, "error");
    throw error;
  } finally {
    syncSelectors();
    updateMetrics();
  }
}

async function pauseInstance(instanceId) {
  const runtime = state.runtimes.get(instanceId);
  if (!runtime) return;
  try {
    const outcome = await runtime.pause();
    if (outcome.ignored) {
      toast("Pause reply ignored: the instance was already disposed.", "warn");
      return;
    }
    const instance = outcome.instance;
    runtime.instance = instance;
    updateCardStatus(instanceId);
    toast(`${instance.label} paused · configuration remains intact.`, "info");
    scheduleEvidenceRefresh();
  } catch (error) {
    toast(`Pause failed: ${error.message}`, "error");
  }
}

async function resumeInstance(instanceId) {
  const runtime = state.runtimes.get(instanceId);
  if (!runtime) return;
  try {
    const outcome = await runtime.resume();
    if (outcome.ignored) {
      toast("Resume reply ignored: the instance was already disposed.", "warn");
      return;
    }
    const instance = outcome.instance;
    runtime.instance = instance;
    updateCardStatus(instanceId);
    toast(`${instance.label} resumed · same realm identity retained.`, "info");
    scheduleEvidenceRefresh();
  } catch (error) {
    toast(`Resume failed: ${error.message}`, "error");
  }
}

async function rebuildInstance(instanceId) {
  const runtime = state.runtimes.get(instanceId);
  if (!runtime) return;
  const index = indexOfInstance(instanceId);
  try {
    const result = await GalleryApi.rebuild(instanceId);
    const fresh = result.data.instance;
    const previousIdentity = runtime.identity;
    if (runtime.disposed || !state.runtimes.has(instanceId)) {
      await runtime.recordStaleReply(result.requestId, "rebuild response arrived after instance disposal");
      try {
        await GalleryApi.close(fresh.id);
      } catch {
        // The late reply is still ignored even if orphan cleanup fails.
      }
      syncSelectors();
      scheduleEvidenceRefresh();
      return { ignored: true, instance: fresh, requestId: result.requestId };
    }
    runtime.dispose("rebuilt");
    state.runtimes.delete(instanceId);
    removeCard(instanceId);
    state.instances = state.instances.filter((instance) => instance.id !== instanceId);
    const insertAt = Math.max(0, Math.min(index, el.gallery.children.length));
    state.instances.splice(insertAt, 0, fresh);
    addInstance(fresh, { index: insertAt });
    toast(
      `${fresh.label} rebuilt · G${fresh.generation} · ${result.data.sameConfiguration ? "permissions preserved" : "configuration drift detected"}`,
      result.data.sameConfiguration ? "info" : "error", 5000,
    );
    pushFeed(fresh.id, `new identity ${shortId(fresh.identity)} · old ${shortId(previousIdentity)} disposed`, "ok");
    syncSelectors();
    updateMetrics();
    scheduleEvidenceRefresh();
    return {
      instance: fresh,
      previousId: result.data.previousId,
      previousIdentity,
      sameConfiguration: result.data.sameConfiguration,
    };
  } catch (error) {
    if (runtime.disposed) {
      if (error.requestId) {
        await runtime.recordStaleReply(error.requestId, "rebuild failure arrived after instance disposal");
      }
      return { ignored: true, reason: "disposed_before_rebuild_error" };
    }
    toast(`Rebuild failed: ${error.message}`, "error");
    return null;
  }
}

async function sendToInstance(instanceId, type, payload) {
  const runtime = state.runtimes.get(instanceId);
  if (!runtime) return null;
  const result = await runtime.send(type, payload);
  if (result && result.ignored) {
    toast(`Message not delivered: ${result.reason}`, "warn");
  }
  updateMetrics();
  return result;
}

function bindGalleryEvents() {
  el.gallery.addEventListener("click", async (event) => {
    const button = event.target.closest("[data-action]");
    if (!button) return;
    const card = button.closest(".realm-card");
    if (!card) return;
    const instanceId = card.dataset.instanceId;
    const runtime = state.runtimes.get(instanceId);
    if (!runtime) return;
    const action = button.dataset.action;
    if (action === "toggle") {
      button.disabled = true;
      try {
        if (runtime.status === "paused") await resumeInstance(instanceId);
        else await pauseInstance(instanceId);
      } finally {
        button.disabled = false;
      }
      return;
    }
    if (action === "rebuild") {
      button.disabled = true;
      try {
        await rebuildInstance(instanceId);
      } finally {
        button.disabled = false;
      }
      return;
    }
    if (action === "close") {
      button.disabled = true;
      try {
        await closeInstance(instanceId);
      } catch {
        button.disabled = false;
      }
      return;
    }
    if (action === "send") {
      const select = card.querySelector("[data-message-select]");
      const type = select ? select.value : "";
      if (!type) {
        toast("This realm has no allowed inbound command.", "warn");
        return;
      }
      button.disabled = true;
      try {
        await sendToInstance(instanceId, type, defaultPayload(type, runtime.instance));
      } finally {
        button.disabled = false;
      }
    }
  });

  document.querySelectorAll("[data-filter]").forEach((button) => {
    button.addEventListener("click", () => {
      document.querySelectorAll("[data-filter]").forEach((item) => item.classList.remove("is-active"));
      button.classList.add("is-active");
      state.selectedFilter = button.dataset.filter;
      applyFilter();
    });
  });

  el.refreshBtn.addEventListener("click", async () => {
    el.refreshBtn.disabled = true;
    try {
      await reconcileInstances();
      toast("Gallery reconciled with the Go registry.");
    } catch (error) {
      toast(`Refresh failed: ${error.message}`, "error");
    } finally {
      el.refreshBtn.disabled = false;
    }
  });

  el.newInstanceBtn.addEventListener("click", openCreateDialog);
}

function syncSelectors() {
  const faultValue = el.faultInstance.value;
  const evidenceValue = el.evidenceInstance.value;
  el.faultInstance.innerHTML = "";
  el.evidenceInstance.innerHTML = `<option value="">All instances</option>`;
  for (const instance of state.instances) {
    const option = document.createElement("option");
    option.value = instance.id;
    option.textContent = `${instance.label} · ${shortId(instance.id, 8)}`;
    el.faultInstance.appendChild(option.cloneNode(true));
    el.evidenceInstance.appendChild(option);
  }
  if (state.instances.some((instance) => instance.id === faultValue)) {
    el.faultInstance.value = faultValue;
  }
  if (state.instances.some((instance) => instance.id === evidenceValue)) {
    el.evidenceInstance.value = evidenceValue;
  }
  const hasInstances = state.instances.length > 0;
  el.faultInstance.disabled = !hasInstances;
  el.runFaultBtn.disabled = !hasInstances || state.labBusy;
  el.raceBtn.disabled = !hasInstances || state.labBusy;
}

function clearGallery() {
  for (const runtime of state.runtimes.values()) runtime.dispose("replace-gallery");
  state.runtimes.clear();
  state.cards.clear();
  state.instances = [];
  el.gallery.innerHTML = "";
}

async function loadInitial() {
  const results = await Promise.allSettled([
    GalleryApi.plugins(), GalleryApi.health(), GalleryApi.faults(), GalleryApi.instances(),
  ]);
  const [pluginsResult, healthResult, faultsResult, instancesResult] = results;
  if (pluginsResult.status === "rejected") {
    throw pluginsResult.reason;
  }
  state.plugins = pluginsResult.value.data.plugins;
  if (faultsResult.status === "fulfilled") {
    state.faults = faultsResult.value.data.faults;
    renderFaultModes();
  }
  setService(healthResult.status === "fulfilled", healthResult.status === "rejected" ? "health check failed" : "");
  if (instancesResult.status === "rejected") throw instancesResult.reason;
  const list = instancesResult.value.data.instances || [];
  el.gallery.innerHTML = "";
  state.instances = list;
  for (const instance of list) addInstance(instance);
  state.booted = true;
  applyFilter();
  syncSelectors();
  await refreshEvidence();
}

async function reconcileInstances() {
  const result = await GalleryApi.instances();
  const serverList = result.data.instances || [];
  const serverIds = new Set(serverList.map((instance) => instance.id));
  for (const runtime of Array.from(state.runtimes.values())) {
    if (!serverIds.has(runtime.instanceId)) {
      runtime.dispose("missing-from-registry");
      state.runtimes.delete(runtime.instanceId);
      removeCard(runtime.instanceId);
    }
  }
  const ordered = [];
  for (const instance of serverList) {
    ordered.push(instance);
    const runtime = state.runtimes.get(instance.id);
    if (runtime) {
      runtime.instance = instance;
      if (instance.status === "paused" && runtime.status !== "paused") runtime.applyPaused("registry-refresh");
      if (instance.status === "active" && runtime.status === "paused") runtime.applyActive("registry-refresh");
      updateCardStatus(instance.id);
    } else {
      addInstance(instance);
    }
  }
  state.instances = ordered;
  try {
    const health = await GalleryApi.health();
    setService(true, `${health.data.instances} registered`);
  } catch {
    setService(false, "health check failed");
  }
  applyFilter();
  syncSelectors();
  await refreshEvidence();
}

function renderPluginPicker() {
  el.pluginPicker.innerHTML = state.plugins.map((plugin) => `
    <label class="plugin-option" data-plugin-option="${escapeHTML(plugin.id)}">
      <input type="radio" name="plugin-choice" value="${escapeHTML(plugin.id)}">
      <span class="plugin-glyph" style="--accent:${escapeHTML(plugin.accent)}">${escapeHTML(plugin.icon)}</span>
      <span class="plugin-option-copy"><strong>${escapeHTML(plugin.name)}</strong><small>${escapeHTML(plugin.tagline)}</small></span>
    </label>
  `).join("");
}

function setChecked(container, attribute, values) {
  container.querySelectorAll(`[data-${attribute}]`).forEach((input) => {
    input.checked = values.includes(input.dataset[attribute]);
  });
}

function selectCreatePlugin(pluginId) {
  const plugin = pluginById(state.plugins, pluginId) || state.plugins[0];
  if (!plugin) return;
  state.createPluginId = plugin.id;
  el.pluginPicker.querySelectorAll("[data-plugin-option]").forEach((node) => {
    node.dataset.active = node.dataset.pluginOption === plugin.id ? "true" : "false";
    const radio = node.querySelector("input");
    radio.checked = node.dataset.pluginOption === plugin.id;
  });
  const nextDefault = plugin.name;
  if (!el.instanceLabel.value.trim() || el.instanceLabel.value === state.lastDefaultLabel) {
    el.instanceLabel.value = nextDefault;
  }
  state.lastDefaultLabel = nextDefault;
  el.permissionList.innerHTML = plugin.permissions.map((permission) => `
    <label class="check-row">
      <input type="checkbox" data-permission="${escapeHTML(permission.id)}">
      <span><strong>${escapeHTML(permission.label)}</strong><small>${escapeHTML(permission.description)}</small></span>
    </label>
  `).join("");
  el.messageList.innerHTML = plugin.messages.map((message) => {
    const permissionText = message.permission
      ? `requires ${message.permission}`
      : message.direction === "out" ? "outbound event" : "no permission";
    return `
      <label class="check-row message-row" data-message-row="${escapeHTML(message.type)}">
        <input type="checkbox" data-message="${escapeHTML(message.type)}"
          data-direction="${escapeHTML(message.direction)}"
          data-message-permission="${escapeHTML(message.permission)}">
        <span>
          <strong><span class="direction-tag" data-direction="${message.direction}">${message.direction}</span>${escapeHTML(message.type)}</strong>
          <small>${escapeHTML(message.label)} · ${escapeHTML(permissionText)}</small>
        </span>
      </label>`;
  }).join("");
  setChecked(el.permissionList, "permission", plugin.defaultPermissions);
  setChecked(el.messageList, "message", plugin.defaultAllowedMessages);
  syncMessageAvailability();
}

function syncMessageAvailability() {
  const granted = new Set(
    Array.from(el.permissionList.querySelectorAll("[data-permission]"))
      .filter((input) => input.checked)
      .map((input) => input.dataset.permission),
  );
  el.messageList.querySelectorAll("[data-message]").forEach((input) => {
    const permission = input.dataset.messagePermission;
    const allowed = !permission || granted.has(permission);
    input.disabled = !allowed;
    if (!allowed) input.checked = false;
    input.closest("[data-message-row]").dataset.disabled = allowed ? "false" : "true";
  });
}

function openCreateDialog() {
  if (!state.plugins.length) {
    toast("Plugin manifests are not loaded yet.", "error");
    return;
  }
  renderPluginPicker();
  el.instanceLabel.value = "";
  state.lastDefaultLabel = "";
  el.formError.textContent = "";
  selectCreatePlugin(state.createPluginId || state.plugins[0].id);
  el.createDialog.showModal();
  window.setTimeout(() => el.instanceLabel.focus(), 30);
}

function bindCreateDialog() {
  el.pluginPicker.addEventListener("change", (event) => {
    if (event.target.name === "plugin-choice") selectCreatePlugin(event.target.value);
  });
  el.permissionList.addEventListener("change", (event) => {
    if (event.target.matches("[data-permission]")) syncMessageAvailability();
  });
  el.createDialog.querySelectorAll("[data-close-dialog]").forEach((button) => {
    button.addEventListener("click", () => el.createDialog.close());
  });
  el.createDialog.addEventListener("click", (event) => {
    if (event.target === el.createDialog) el.createDialog.close();
  });
  el.createForm.addEventListener("submit", async (event) => {
    event.preventDefault();
    const plugin = pluginById(state.plugins, state.createPluginId);
    if (!plugin) return;
    const permissions = Array.from(el.permissionList.querySelectorAll("[data-permission]"))
      .filter((input) => input.checked).map((input) => input.dataset.permission);
    const allowedMessages = Array.from(el.messageList.querySelectorAll("[data-message]"))
      .filter((input) => input.checked).map((input) => input.dataset.message);
    el.formError.textContent = "";
    if (allowedMessages.length === 0) {
      el.formError.textContent = "Select at least one message type for this realm.";
      return;
    }
    for (const input of el.messageList.querySelectorAll("[data-message]")) {
      if (!input.checked) continue;
      const required = input.dataset.messagePermission;
      if (required && !permissions.includes(required)) {
        el.formError.textContent = `${input.dataset.message} requires the ${required} permission.`;
        return;
      }
    }
    el.createSubmit.disabled = true;
    el.createSubmit.textContent = "Creating…";
    try {
      const result = await GalleryApi.create({
        pluginId: plugin.id,
        label: el.instanceLabel.value.trim() || plugin.name,
        permissions,
        allowedMessages,
      });
      const instance = result.data.instance;
      state.instances.push(instance);
      addInstance(instance);
      applyFilter();
      syncSelectors();
      el.createDialog.close();
      toast(`${instance.label} created · ${instance.identity} with a fresh privilege envelope.`, "info", 4200);
      scheduleEvidenceRefresh();
    } catch (error) {
      const fields = error.fields ? Object.values(error.fields).join(" · ") : "";
      el.formError.textContent = `${error.message}${fields ? " — " + fields : ""}`;
    } finally {
      el.createSubmit.disabled = false;
      el.createSubmit.textContent = "Create realm";
    }
  });
}

function setConsole(text, stateLabel = "idle") {
  el.faultOutput.textContent = text;
  el.consoleState.textContent = stateLabel;
}

function renderFaultModes() {
  el.faultModes.innerHTML = "";
  for (const fault of state.faults) {
    const button = document.createElement("button");
    button.type = "button";
    button.className = "fault-mode";
    button.dataset.mode = fault.id;
    button.dataset.active = fault.id === state.selectedFault ? "true" : "false";
    button.innerHTML = `
      <strong>${escapeHTML(fault.label)}</strong>
      <span>${escapeHTML(fault.description)}</span>
      <code>HTTP ${fault.httpStatus}${fault.recovered ? " · recovered" : ""}</code>`;
    el.faultModes.appendChild(button);
  }
}

function renderFaultResult(runtime, result) {
  const status = result.status === 0 ? "network error" : `HTTP ${result.status}`;
  const lines = [
    `${runtime ? runtime.instance.label : "realm"} · ${result.faultHeader || "fault"}`,
    `requestId  ${result.requestId || "(none)"}`,
    `status     ${status}`,
    `elapsed    ${result.elapsedMs}ms`,
    `malformed  ${result.malformed ? "yes · intentionally invalid JSON" : "no"}`,
    result.ignored ? "ignored    YES · reply arrived after disposal" : "ignored    no",
    "",
    "body:",
    result.text ? truncate(result.text, 900) : "(empty body)",
  ];
  setConsole(lines.join("\n"), result.ignored ? "ignored" : result.ok ? "complete" : "abnormal path");
  if (result.ignored) {
    toast("Delayed reply ignored after close; audit evidence recorded.", "warn", 5200);
  }
  scheduleEvidenceRefresh();
}

function currentLabRuntime() {
  return state.runtimes.get(el.faultInstance.value) || null;
}

function setLabBusy(value) {
  state.labBusy = value;
  syncSelectors();
}

async function runSelectedFault() {
  if (state.labBusy) return null;
  const runtime = currentLabRuntime();
  if (!runtime) {
    toast("Choose an active instance for the fault laboratory.", "warn");
    return null;
  }
  const mode = state.selectedFault;
  const delay = Math.max(0, Math.min(8000, Number(el.faultDelay.value) || 0));
  setLabBusy(true);
  setConsole(`dispatching ${mode} to ${runtime.instance.label}…`, "running");
  try {
    const result = await runtime.runFault(mode, mode === "delay_ok" ? Math.max(delay, 200) : delay);
    if (!result) return null;
    renderFaultResult(runtime, result);
    return result;
  } catch (error) {
    setConsole(`${error.name}: ${error.message}`, "error");
    toast(`Fault call failed: ${error.message}`, "error");
    return null;
  } finally {
    setLabBusy(false);
  }
}

async function demoCloseRace(targetId = "") {
  if (state.labBusy) return null;
  const runtime = state.runtimes.get(targetId) || currentLabRuntime();
  if (!runtime) {
    toast("The close-race demo needs a live instance.", "warn");
    return null;
  }
  const delay = Math.max(900, Math.min(8000, Number(el.faultDelay.value) || 1600));
  setLabBusy(true);
  setConsole(`armed delayed ${delay}ms reply on ${runtime.instance.label}\nclosing the realm before the handler returns…`, "race");
  const probe = runtime.runFault("delay_ok", delay);
  await sleep(260);
  let result = null;
  try {
    await closeInstance(runtime.instanceId, "close-race");
    result = await probe;
    renderFaultResult(runtime, result);
    await sleep(120);
    await refreshEvidence();
    if (result && result.ignored) {
      toast("Close-race proven: late Go reply was discarded and ignored evidence recorded.", "info", 6000);
    } else {
      toast("Race demo finished, but the reply was not marked ignored.", "warn", 5000);
    }
  } catch (error) {
    setConsole(`close-race failed: ${error.message}`, "error");
    toast(`Close-race failed: ${error.message}`, "error");
  } finally {
    setLabBusy(false);
  }
  return result;
}

function bindLab() {
  el.faultModes.addEventListener("click", (event) => {
    const button = event.target.closest("[data-mode]");
    if (!button) return;
    state.selectedFault = button.dataset.mode;
    el.faultModes.querySelectorAll("[data-mode]").forEach((node) => {
      node.dataset.active = node.dataset.mode === state.selectedFault ? "true" : "false";
    });
  });
  el.runFaultBtn.addEventListener("click", runSelectedFault);
  el.raceBtn.addEventListener("click", () => demoCloseRace());
  el.refreshEvidence.addEventListener("click", () => refreshEvidence(true));
  el.evidenceInstance.addEventListener("change", () => refreshEvidence(true));
  el.faultInstance.addEventListener("change", () => {
    const runtime = currentLabRuntime();
    if (runtime) setConsole(`target: ${runtime.instance.label}\nidentity: ${runtime.identity}`, "idle");
  });
}

let evidenceTimer = null;
let evidenceInFlight = false;

function evidenceSeverity(evidence) {
  if (evidence.kind === "stale_reply_ignored") return "stale";
  if (evidence.kind === "fault" || evidence.kind === "panic") return "fault";
  if ((evidence.status || 0) >= 500) return "error";
  if ((evidence.status || 0) >= 400) return "warn";
  return "ok";
}

function evidenceTitle(evidence) {
  if (evidence.kind === "http") return `${evidence.method || "GET"} ${evidence.path || "/"}`;
  if (evidence.kind === "fault") return `FAULT ${evidence.fault || "unknown"}${evidence.status ? " · " + evidence.status : ""}`;
  if (evidence.kind === "panic") return `PANIC RECOVERED · ${evidence.detail || ""}`;
  if (evidence.kind === "stale_reply_ignored") return "LATE REPLY IGNORED";
  return evidence.kind;
}

function renderEvidence() {
  if (!state.evidence.length) {
    el.evidenceList.innerHTML = `<li class="evidence-empty">No evidence yet. Run a fault or send a message.</li>`;
    return;
  }
  el.evidenceList.innerHTML = state.evidence.map((evidence) => {
    const severity = evidenceSeverity(evidence);
    const kind = evidence.kind === "stale_reply_ignored" ? "ignored"
      : evidence.kind === "http" ? "request" : evidence.kind;
    const meta = [
      evidence.instanceId ? shortId(evidence.instanceId, 8) : "",
      evidence.status ? `status ${evidence.status}` : "",
      evidence.latencyMs !== undefined && evidence.latencyMs !== null ? `${evidence.latencyMs}ms` : "",
    ].filter(Boolean).join(" · ");
    return `
      <li class="evidence-item" data-severity="${severity}">
        <div class="evidence-top">
          <span class="evidence-kind">${escapeHTML(kind)}</span>
          <time>${escapeHTML(timeAgo(evidence.time))}</time>
        </div>
        <strong>${escapeHTML(evidenceTitle(evidence))}</strong>
        <div class="evidence-meta">
          <code title="${escapeHTML(evidence.requestId)}">${escapeHTML(shortRequest(evidence.requestId))}</code>
          <span>${escapeHTML(meta)}</span>
        </div>
        ${evidence.detail ? `<p>${escapeHTML(truncate(evidence.detail, 130))}</p>` : ""}
      </li>`;
  }).join("");
}

async function refreshEvidence(manual = false) {
  if (evidenceInFlight) return;
  evidenceInFlight = true;
  const instanceId = el.evidenceInstance.value;
  try {
    const result = await GalleryApi.evidence(instanceId, 100);
    state.evidence = result.data.evidence || [];
    renderEvidence();
  } catch (error) {
    if (manual) toast(`Evidence refresh failed: ${error.message}`, "error");
  } finally {
    evidenceInFlight = false;
  }
}

function scheduleEvidenceRefresh() {
  if (evidenceTimer) window.clearTimeout(evidenceTimer);
  evidenceTimer = window.setTimeout(() => {
    evidenceTimer = null;
    refreshEvidence(false);
  }, 800);
}

function exposeDebugApi() {
  window.__galleryLab = {
    snapshot() {
      const runtimes = Array.from(state.runtimes.values()).map((runtime) => ({
        instanceId: runtime.instanceId,
        label: runtime.instance.label,
        pluginId: runtime.plugin.id,
        identity: runtime.identity,
        generation: runtime.generation,
        status: runtime.status,
        ready: runtime.ready,
        realmNonce: runtime.realmNonce,
        events: runtime.eventCount,
        delivered: runtime.delivered,
        rejected: runtime.rejected,
        ignoredReplies: runtime.ignoredReplies,
        error: runtime.errorInfo ? runtime.errorInfo.message : null,
        disposed: runtime.disposed,
        permissions: Array.from(runtime.permissions),
        allowedMessages: Array.from(runtime.allowedMessages),
      }));
      return {
        booted: state.booted,
        pluginCount: state.plugins.length,
        instances: state.instances.map((instance) => ({ ...instance })),
        runtimes,
        ignoredReplies: state.ignoredTotal,
      };
    },
    instance(id) {
      const runtime = state.runtimes.get(id);
      if (!runtime) return null;
      return {
        id: runtime.instanceId,
        identity: runtime.identity,
        realmNonce: runtime.realmNonce,
        status: runtime.status,
        ready: runtime.ready,
        permissions: Array.from(runtime.permissions),
        allowedMessages: Array.from(runtime.allowedMessages),
        ignoredReplies: runtime.ignoredReplies,
        error: runtime.errorInfo ? runtime.errorInfo.message : null,
      };
    },
    async waitReady(id, timeoutMs = 5000) {
      const started = performance.now();
      while (performance.now() - started < timeoutMs) {
        const runtime = state.runtimes.get(id);
        if (runtime && runtime.ready) return this.instance(id);
        if (!runtime || runtime.disposed) return null;
        await sleep(100);
      }
      return null;
    },
    async create(options) {
      const result = await GalleryApi.create(options);
      const instance = result.data.instance;
      state.instances.push(instance);
      addInstance(instance);
      applyFilter();
      syncSelectors();
      return instance;
    },
    send(id, type, payload) {
      return sendToInstance(id, type, payload);
    },
    pause(id) {
      return pauseInstance(id);
    },
    resume(id) {
      return resumeInstance(id);
    },
    rebuild(id) {
      return rebuildInstance(id);
    },
    close(id, reason) {
      return closeInstance(id, reason || "debug-close");
    },
    async fault(id, mode, delayMs) {
      const runtime = state.runtimes.get(id);
      if (!runtime) throw new Error("runtime not found");
      return runtime.runFault(mode, delayMs);
    },
    closeRace(id) {
      return demoCloseRace(id);
    },
    async evidence(instanceId = "", limit = 100) {
      const result = await GalleryApi.evidence(instanceId, limit);
      return result.data.evidence;
    },
    refreshEvidence() {
      return refreshEvidence(true);
    },
    plugins() {
      return state.plugins.map((plugin) => ({ ...plugin }));
    },
  };
}

async function boot() {
  cacheElements();
  bindGalleryEvents();
  bindCreateDialog();
  bindLab();
  exposeDebugApi();
  try {
    await loadInitial();
  } catch (error) {
    setService(false, "gallery load failed");
    el.gallery.innerHTML = `
      <div class="empty-state error-state">
        <span class="empty-glyph">!</span>
        <strong>Gallery failed to load</strong>
        <small>${escapeHTML(error.message || "Go handler unavailable")}</small>
      </div>`;
    toast(`Boot failed: ${error.message}`, "error", 6000);
  }
  window.setInterval(() => {
    if (!document.hidden) refreshEvidence(false);
  }, 6000);
}

boot();
