// plugin-sdk.js — tiny client runtime for plugins inside the host.
// Handles handshake, heartbeat pong, config updates and typed messages.
(function () {
  let token = null;
  let instanceId = null;
  const handlers = { init: null, config: null, response: null };

  function post(msg) {
    parent.postMessage(Object.assign({ instanceId, token }, msg), '*');
  }

  window.addEventListener('message', (e) => {
    const d = e.data || {};
    switch (d.kind) {
      case 'host:init':
        token = d.token;
        instanceId = d.instanceId;
        window.__pluginToken = token; // exposed for the forged-origin demo
        post({ kind: 'plugin:ready' });
        if (handlers.init) handlers.init(d.config || {});
        break;
      case 'host:ping':
        if (!window.__dead) post({ kind: 'plugin:pong' });
        break;
      case 'host:config':
        if (handlers.config) handlers.config(d.config || {});
        break;
      case 'host:response':
        if (handlers.response) handlers.response(d);
        break;
    }
  });

  window.PluginSDK = {
    onInit: (fn) => { handlers.init = fn; },
    onConfig: (fn) => { handlers.config = fn; },
    onResponse: (fn) => { handlers.response = fn; },
    send: (type, payload) => post({ kind: 'plugin:message', type, payload }),
    // raw bypasses the SDK envelope; used by rogue demo plugins.
    raw: (msg) => parent.postMessage(msg, '*'),
    stopHeartbeat: () => { window.__dead = true; },
  };

  // Announce ourselves so the host can deliver host:init.
  parent.postMessage({ kind: 'plugin:hello' }, '*');
})();
