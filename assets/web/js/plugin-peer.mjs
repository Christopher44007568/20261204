// plugin-peer.mjs — the simulated plugin running INSIDE the sandboxed
// iframe (bench-plugin.html). It only talks to its parent window via
// postMessage; it never performs network access. The host bench drives
// scripted behavior through the control channel and observes every
// protocol decision in its frontend guard.

import { CHANNEL, CONTROL_CHANNEL, PROTOCOL_TAG, makeResponseEnvelope, createIdFactory } from './core/protocol.mjs';

const responseIdFactory = createIdFactory('resp');
const stats = { received: 0, sent: 0, emitted: 0, lastRequestId: null, lastMessageType: null };
let behavior = { mode: 'normal', delayMs: 80 };
let timers = new Set();

function postControl(message) {
  try {
    window.parent.postMessage({ channel: CONTROL_CHANNEL, ...message }, '*');
  } catch (err) {
    // parent may be gone; ignore
  }
}

function postStats(extra = {}) {
  postControl({ control: 'peer-stats', stats: { ...stats }, behavior: { ...behavior }, ...extra });
}

function buildPayload(request) {
  const payload = request.payload ?? {};
  switch (request.messageType) {
    case 'ping':
      return { pong: true, nonce: payload.nonce ?? null };
    case 'plugin.info':
      return {
        name: 'bench-plugin',
        version: '1.0.0',
        capabilities: ['ping', 'plugin.info', 'rpc.echo', 'session.sync', 'plugin.admin.reset'],
      };
    case 'rpc.echo':
      return { echo: typeof payload.text === 'string' ? payload.text : String(payload.text ?? ''), code: 0 };
    case 'session.sync':
      return { sessionId: payload.sessionId ?? 'local-session', cursor: (Number(payload.cursor) || 0) + 1, synced: true };
    case 'plugin.admin.reset':
      return { reset: true, code: 0 };
    default:
      return { ok: true, message: `unknown type ${request.messageType}` };
  }
}

function sendResponse(request) {
  const response = makeResponseEnvelope(request, buildPayload(request), { responseIdFactory });
  stats.sent += 1;
  stats.lastRequestId = request.requestId;
  stats.lastMessageType = request.messageType;
  window.parent.postMessage(response, '*');
  postStats({ lastAction: 'auto-response' });
}

function handleProtocolRequest(message) {
  stats.received += 1;
  stats.lastRequestId = message.requestId;
  stats.lastMessageType = message.messageType;
  postStats({ lastAction: 'request-received' });

  if (behavior.mode === 'hang' || behavior.mode === 'manual') {
    // hang: no response -> host timeout; manual: host emits scripted replies.
    return;
  }
  const delay = behavior.mode === 'delay' ? behavior.delayMs : Math.max(0, behavior.delayMs || 0);
  const timer = setTimeout(() => {
    timers.delete(timer);
    sendResponse(message);
  }, delay);
  timers.add(timer);
}

window.addEventListener('message', (event) => {
  // Only accept commands from our direct parent window. The iframe is
  // sandboxed without allow-same-origin, so its origin is opaque and all
  // traffic is confined to this local page pair.
  if (event.source !== window.parent) return;
  const data = event.data;
  if (!data || typeof data !== 'object') return;

  if (data.channel === CHANNEL && data.kind === 'request' && data.protocol === PROTOCOL_TAG) {
    handleProtocolRequest(data);
    return;
  }

  if (data.channel === CONTROL_CHANNEL) {
    if (data.control === 'set-behavior' && data.behavior) {
      behavior = { ...behavior, ...data.behavior };
      postStats({ lastAction: `behavior=${behavior.mode}` });
    } else if (data.control === 'emit' && data.message) {
      // Emit a host-crafted protocol envelope as if the plugin sent it.
      stats.emitted += 1;
      stats.lastRequestId = data.message.requestId ?? stats.lastRequestId;
      window.parent.postMessage(data.message, '*');
      postStats({ lastAction: 'scripted-emit' });
    } else if (data.control === 'reset-counters') {
      for (const t of timers) clearTimeout(t);
      timers.clear();
      stats.received = 0; stats.sent = 0; stats.emitted = 0;
      stats.lastRequestId = null; stats.lastMessageType = null;
      postStats({ lastAction: 'counters-reset' });
    } else if (data.control === 'ping-peer') {
      postStats({ lastAction: 'ping' });
    }
  }
});

// The peer page renders its own compact status; the parent also mirrors it.
function renderPeerBadge() {
  const el = document.getElementById('peer-status');
  if (!el) return;
  el.textContent = `插件就绪 · 已收 ${stats.received} · 已回 ${stats.sent} · 脚本发出 ${stats.emitted} · 模式 ${behavior.mode}`;
}
setInterval(renderPeerBadge, 500);

postControl({ control: 'peer-ready', at: Date.now() });
postStats();
renderPeerBadge();
