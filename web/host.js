// host.js — DOM glue around HostCore. Renders each plugin in a sandboxed
// iframe on a separate origin, enforces manifest + lifecycle, and reports
// trace events to the server so input source/version survive failures.
import { HostCore, InstanceState, TerminateReason } from '/host-core.js';

const PLUGIN_ORIGIN = `${location.protocol}//${location.hostname}:18092`;

const ui = {
  list: document.getElementById('plugin-list'),
  instances: document.getElementById('instances'),
  simMode: document.getElementById('sim-mode'),
  traceList: document.getElementById('trace-list'),
  locator: document.getElementById('failure-locator'),
  ctxObject: document.getElementById('ctx-object'),
  ctxConditions: document.getElementById('ctx-conditions'),
};

const manifests = new Map();
const frames = new Map(); // instanceId -> {iframe, card, logEl}

function currentContext() {
  return { object: ui.ctxObject.value, conditions: ui.ctxConditions.value };
}

async function postTrace(event) {
  try {
    await fetch('/api/trace', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ ...currentContext(), ...event }),
    });
  } catch { /* host must keep working even if trace POST fails */ }
  refreshTrace();
}

const core = new HostCore({
  onEvent: (e) => postTrace(e),
});

function log(instanceId, msg) {
  const f = frames.get(instanceId);
  if (!f) return;
  f.logEl.textContent += `[${new Date().toLocaleTimeString()}] ${msg}\n`;
  f.logEl.scrollTop = f.logEl.scrollHeight;
}

function setBadge(instanceId, state, text) {
  const f = frames.get(instanceId);
  if (!f) return;
  f.badge.className = `badge ${state}`;
  f.badge.textContent = text;
}

// --- instance lifecycle -------------------------------------------------

function loadPlugin(manifest) {
  const { instanceId, token } = core.createInstance(manifest);
  const card = buildCard(manifest, instanceId);
  const iframe = document.createElement('iframe');
  iframe.setAttribute('sandbox', 'allow-scripts allow-same-origin');
  iframe.src = `${PLUGIN_ORIGIN}/${manifest.id}/${manifest.entry}`;
  card.querySelector('.slot').replaceChildren(iframe);
  frames.set(instanceId, {
    iframe, card,
    badge: card.querySelector('.badge'),
    logEl: card.querySelector('.log'),
  });
  log(instanceId, `加载中 instance=${instanceId} version=${manifest.version}`);

  // Per-instance message listener; removed on terminate/unload.
  const onMessage = (e) => routeMessage(instanceId, e);
  window.addEventListener('message', onMessage);
  core.trackListener(instanceId, { remove: () => window.removeEventListener('message', onMessage) });

  // Load timeout: plugin must say hello+ready in time or it is terminated.
  const t = setTimeout(() => {
    log(instanceId, '加载超时，终止实例');
    terminateInstance(instanceId, TerminateReason.LOAD_TIMEOUT);
  }, manifest.lifecycle.loadTimeoutMs);
  core.trackTimer(instanceId, { clear: () => clearTimeout(t) });
  frames.get(instanceId).loadTimer = t;

  frames.get(instanceId).token = token;
}

function buildCard(manifest, instanceId) {
  const card = document.createElement('div');
  card.className = 'instance-card';
  card.dataset.instance = instanceId;
  card.dataset.plugin = manifest.id;
  card.innerHTML = `
    <header>
      <strong>${manifest.name}</strong>
      <span class="badge loading">loading</span>
      <span class="meta">v${manifest.version} · ${instanceId.slice(0, 18)}…</span>
      <span>
        <button data-act="restart">重启</button>
        <button data-act="unload">卸载</button>
      </span>
    </header>
    <div class="slot"></div>
    <div class="log"></div>`;
  card.querySelector('[data-act=restart]').onclick = () => restartPlugin(manifest.id);
  card.querySelector('[data-act=unload]').onclick = () => unloadInstance(instanceId);
  ui.instances.appendChild(card);
  return card;
}

function terminateInstance(instanceId, reason) {
  const f = frames.get(instanceId);
  if (!core.terminate(instanceId, reason)) return; // already torn down
  if (f) {
    f.iframe.remove(); // only the target instance is torn down
    setBadge(instanceId, 'terminated', `terminated: ${reason}`);
    log(instanceId, `已终止 (${reason})，监听器与定时器已清理`);
    showFailureLocator(instanceId, reason);
  }
}

// --- trace panel & failure locator ---------------------------------------

async function refreshTrace() {
  try {
    const res = await fetch('/api/trace?limit=30');
    const { events } = await res.json();
    ui.traceList.replaceChildren(
      ...(events || []).slice().reverse().map((e) => {
        const li = document.createElement('li');
        li.textContent = `#${e.seq} ${e.kind} ${e.pluginId}@${e.manifestVersion}` +
          (e.object ? ` obj=${e.object} cond=${e.conditions}` : '') +
          (e.detail ? ` (${e.detail})` : '');
        return li;
      }),
    );
  } catch { /* keep UI alive */ }
}

// After a failure, locate the input source and version that preceded it.
async function showFailureLocator(instanceId, reason) {
  try {
    const res = await fetch('/api/trace?limit=200');
    if (!res.ok) return;
    const { events } = await res.json();
    const mine = (events || []).filter((e) => e.instanceId === instanceId);
    const lastInput = [...mine].reverse().find((e) => e.kind === 'input') || mine[mine.length - 1];
    if (!lastInput) return;
    ui.locator.classList.remove('hidden');
    ui.locator.innerHTML =
      `<b>失败定位</b> 原因=${reason}<br>` +
      `插件=${lastInput.pluginId} 版本=${lastInput.manifestVersion}<br>` +
      `实例=${lastInput.instanceId}<br>` +
      `最近输入：对象=${lastInput.object || '-'} 条件=${lastInput.conditions || '-'}`;
  } catch { /* ignore */ }
}

// --- simulator mode -------------------------------------------------------

async function refreshMode() {
  try {
    const { mode } = await (await fetch('/api/mode')).json();
    ui.simMode.textContent = mode;
  } catch { ui.simMode.textContent = '不可达'; }
}

async function setMode(mode) {
  await fetch('/api/mode', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ mode }),
  });
  refreshMode();
}

// --- context broadcast -----------------------------------------------------

function applyContext() {
  const ctx = currentContext();
  for (const [instanceId, f] of frames) {
    const rec = core.get(instanceId);
    if (!rec || rec.state !== InstanceState.READY) continue;
    postTrace({ kind: 'input', pluginId: rec.manifest.id,
      manifestVersion: rec.manifest.version, instanceId,
      object: ctx.object, conditions: ctx.conditions, detail: 'context-change' });
    f.iframe.contentWindow?.postMessage({ kind: 'host:config', config: ctx }, PLUGIN_ORIGIN);
  }
}

// --- plugin list & boot ----------------------------------------------------

function renderPluginList(items) {
  ui.list.replaceChildren(...items.map((m) => {
    const li = document.createElement('li');
    const meta = `v${m.version} · 消息[${m.allowedMessages.join(', ')}] · 资源[${m.resources.join(', ')}]`;
    li.innerHTML = `<strong>${m.name}</strong><span class="meta">${meta}</span>`;
    const btn = document.createElement('button');
    btn.textContent = '加载';
    btn.onclick = () => loadPlugin(m);
    li.appendChild(btn);
    return li;
  }));
}

async function boot() {
  document.getElementById('mode-healthy').onclick = () => setMode('healthy');
  document.getElementById('mode-failing').onclick = () => setMode('failing');
  document.getElementById('ctx-apply').onclick = applyContext;
  document.getElementById('trace-refresh').onclick = refreshTrace;
  const { plugins } = await (await fetch('/api/plugins')).json();
  for (const m of plugins) manifests.set(m.id, m);
  renderPluginList(plugins);
  refreshMode();
  refreshTrace();
}

boot();

function unloadInstance(instanceId) {
  core.unload(instanceId);
  const f = frames.get(instanceId);
  if (f) {
    f.iframe.remove();
    f.card.remove();
    frames.delete(instanceId);
  }
}

function restartPlugin(pluginId) {
  const manifest = manifests.get(pluginId);
  // Old cards for this plugin are removed; createInstance() terminates the
  // old generation first, so late events can never reach the new instance.
  for (const [id, f] of frames) {
    if (f.card.dataset.plugin === pluginId) {
      f.iframe.remove();
      f.card.remove();
      frames.delete(id);
    }
  }
  loadPlugin(manifest);
}

// --- message routing ----------------------------------------------------

function findInstanceByToken(token) {
  if (!token) return null;
  for (const [id, f] of frames) {
    if (f.token === token) return id;
  }
  return null;
}

function routeMessage(instanceId, e) {
  const f = frames.get(instanceId);
  if (!f) return;
  const d = e.data || {};
  if (typeof d !== 'object' || !d.kind) return;

  // Source must be exactly this instance's iframe window.
  if (e.source !== f.iframe.contentWindow) return;

  if (d.kind === 'plugin:hello') {
    if (e.origin !== PLUGIN_ORIGIN) {
      terminateInstance(instanceId, TerminateReason.FORGED_ORIGIN);
      return;
    }
    f.iframe.contentWindow.postMessage(
      { kind: 'host:init', instanceId, token: f.token, config: currentContext() },
      PLUGIN_ORIGIN,
    );
    return;
  }

  // Protocol frames (ready/pong) need token + true origin, but are not
  // subject to the manifest's business-message allowlist.
  if (d.kind === 'plugin:ready' || d.kind === 'plugin:pong') {
    const rec = core.get(instanceId);
    if (!rec || rec.token !== d.token) return; // stale generation: drop
    if (e.origin !== PLUGIN_ORIGIN) {
      log(instanceId, '伪造来源，实例已隔离');
      teardownFrame(instanceId, TerminateReason.FORGED_ORIGIN);
      return;
    }
    if (d.kind === 'plugin:ready') {
      if (core.markReady(instanceId, d.token)) {
        clearTimeout(f.loadTimer); // loaded in time: cancel the load timeout
        setBadge(instanceId, 'ready', 'ready');
        log(instanceId, '就绪');
        startHeartbeat(instanceId);
      }
    } else {
      core.noteHeartbeat(instanceId, d.token, Date.now());
    }
    return;
  }

  // Business messages: full manifest validation (token, origin, allowlist).
  if (d.kind === 'plugin:message') {
    const v = core.validateMessage({
      instanceId,
      token: d.token,
      origin: e.origin,
      expectedOrigin: PLUGIN_ORIGIN,
      type: d.type,
    });
    if (!v.ok) {
      if (v.action === 'terminate') {
        log(instanceId, `违规：${v.reason}，实例已隔离`);
        teardownFrame(instanceId, v.reason);
      }
      return; // stale/dropped frames never reach the instance
    }
    handlePluginMessage(instanceId, d);
  }
}

// Messages whose source matches no live iframe: if the token belongs to a
// live instance, the frame is spoofing its origin -> isolate it.
window.addEventListener('message', (e) => {
  const d = e.data || {};
  if (typeof d !== 'object' || !d.kind || !String(d.kind).startsWith('plugin:')) return;
  for (const f of frames.values()) {
    if (e.source === f.iframe.contentWindow) return; // handled by instance listener
  }
  const id = findInstanceByToken(d.token);
  if (id) {
    log(id, `检测到伪造来源 (origin=${e.origin})，实例已隔离`);
    teardownFrame(id, TerminateReason.FORGED_ORIGIN);
  }
});

function teardownFrame(instanceId, reason) {
  terminateInstance(instanceId, reason);
}

// --- heartbeat (crash detection) ----------------------------------------

function startHeartbeat(instanceId) {
  const rec = core.get(instanceId);
  const f = frames.get(instanceId);
  if (!rec || !f) return;
  const { heartbeatIntervalMs, heartbeatTimeoutMs } = rec.manifest.lifecycle;
  core.noteHeartbeat(instanceId, f.token, Date.now());
  const interval = setInterval(() => {
    const r = core.get(instanceId);
    if (!r || r.state !== InstanceState.READY) return;
    if (Date.now() - r.lastHeartbeat > heartbeatTimeoutMs) {
      log(instanceId, '心跳超时（疑似崩溃），终止实例');
      terminateInstance(instanceId, TerminateReason.HEARTBEAT_TIMEOUT);
      return;
    }
    f.iframe.contentWindow?.postMessage({ kind: 'host:ping', instanceId }, PLUGIN_ORIGIN);
  }, heartbeatIntervalMs);
  core.trackTimer(instanceId, { clear: () => clearInterval(interval) });
}

// --- declared resource proxy ---------------------------------------------

async function handlePluginMessage(instanceId, d) {
  const f = frames.get(instanceId);
  if (!f) return;
  if (d.type === 'api:query') {
    if (!core.canUseResource(instanceId, d.token, 'api:data')) {
      log(instanceId, '未声明资源 api:data，拒绝');
      return;
    }
    const { object, conditions } = d.payload || {};
    await postTrace({ kind: 'input', pluginId: core.get(instanceId)?.manifest.id,
      manifestVersion: core.get(instanceId)?.manifest.version, instanceId,
      object, conditions, detail: 'api:query' });
    try {
      const res = await fetch(`/api/data?object=${encodeURIComponent(object)}&conditions=${encodeURIComponent(conditions)}`);
      const body = await res.json();
      f.iframe.contentWindow?.postMessage(
        { kind: 'host:response', reqId: d.payload.reqId, status: res.status, body }, PLUGIN_ORIGIN);
    } catch (err) {
      f.iframe.contentWindow?.postMessage(
        { kind: 'host:response', reqId: d.payload.reqId, status: 0, body: { error: String(err) } }, PLUGIN_ORIGIN);
    }
  }
}
