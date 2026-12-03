// host-core.js — pure plugin-host state machine, no DOM access.
// Enforces per-plugin manifests: allowed message types, origin checks,
// lifecycle (load/heartbeat timeouts), and full cleanup on unload.

export const InstanceState = Object.freeze({
  LOADING: 'loading',
  READY: 'ready',
  TERMINATED: 'terminated',
  UNLOADED: 'unloaded',
});

export const TerminateReason = Object.freeze({
  UNDECLARED_MESSAGE: 'undeclared-message',
  FORGED_ORIGIN: 'forged-origin',
  LOAD_TIMEOUT: 'load-timeout',
  HEARTBEAT_TIMEOUT: 'heartbeat-timeout',
  CRASHED: 'crashed',
  USER_UNLOAD: 'user-unload',
  USER_RESTART: 'user-restart',
});

let counter = 0;

function defaultIdGen() {
  counter += 1;
  const rand =
    globalThis.crypto?.randomUUID?.() ??
    `${Date.now().toString(36)}-${Math.random().toString(36).slice(2)}`;
  return `inst-${counter}-${rand}`;
}

export class HostCore {
  constructor({ idGen = defaultIdGen, tokenGen = defaultIdGen, onEvent = null } = {}) {
    this.idGen = idGen;
    this.tokenGen = tokenGen;
    this.onEvent = onEvent || (() => {});
    this.instances = new Map(); // instanceId -> record
  }

  // createInstance registers a fresh instance. A restart of the same
  // plugin yields a NEW instanceId + token; the old record is terminated
  // first so its late events can never touch the new instance.
  createInstance(manifest) {
    for (const rec of this.instances.values()) {
      if (
        rec.manifest.id === manifest.id &&
        (rec.state === InstanceState.LOADING || rec.state === InstanceState.READY)
      ) {
        this.terminate(rec.instanceId, TerminateReason.USER_RESTART);
      }
    }
    const instanceId = this.idGen();
    const rec = {
      instanceId,
      token: this.tokenGen(),
      manifest,
      state: InstanceState.LOADING,
      timers: new Set(),   // {clear: fn}
      listeners: new Set(), // {remove: fn}
      lastHeartbeat: 0,
    };
    this.instances.set(instanceId, rec);
    this.emit('load', rec, '');
    return { instanceId, token: rec.token };
  }

  emit(kind, rec, detail) {
    this.onEvent({
      kind,
      pluginId: rec.manifest.id,
      manifestVersion: rec.manifest.version,
      instanceId: rec.instanceId,
      detail,
    });
  }

  get(instanceId) {
    return this.instances.get(instanceId) || null;
  }

  isAlive(rec) {
    return rec && (rec.state === InstanceState.LOADING || rec.state === InstanceState.READY);
  }

  markReady(instanceId, token) {
    const rec = this.instances.get(instanceId);
    if (!this.isAlive(rec) || rec.token !== token) return false;
    rec.state = InstanceState.READY;
    return true;
  }

  // validateMessage gates every plugin -> host message.
  // Returns {ok:true} or {ok:false, action:'terminate'|'drop', reason}.
  validateMessage({ instanceId, token, origin, expectedOrigin, type }) {
    const rec = this.instances.get(instanceId);
    if (!this.isAlive(rec)) {
      return { ok: false, action: 'drop', reason: 'stale-instance' };
    }
    if (rec.token !== token) {
      // Late event from a previous generation: never applies to the new
      // instance and never restores old permissions.
      return { ok: false, action: 'drop', reason: 'stale-token' };
    }
    if (origin !== expectedOrigin) {
      this.terminate(instanceId, TerminateReason.FORGED_ORIGIN);
      return { ok: false, action: 'terminate', reason: TerminateReason.FORGED_ORIGIN };
    }
    if (!rec.manifest.allowedMessages.includes(type)) {
      this.terminate(instanceId, TerminateReason.UNDECLARED_MESSAGE);
      return { ok: false, action: 'terminate', reason: TerminateReason.UNDECLARED_MESSAGE };
    }
    return { ok: true };
  }

  noteHeartbeat(instanceId, token, at) {
    const rec = this.instances.get(instanceId);
    if (!this.isAlive(rec) || rec.token !== token) return false;
    rec.lastHeartbeat = at;
    return true;
  }

  // Resource gate: host only proxies resources declared in the manifest.
  canUseResource(instanceId, token, resource) {
    const rec = this.instances.get(instanceId);
    if (!this.isAlive(rec) || rec.token !== token) return false;
    return rec.manifest.resources.includes(resource);
  }

  trackTimer(instanceId, handle) {
    this.instances.get(instanceId)?.timers.add(handle);
  }

  trackListener(instanceId, handle) {
    this.instances.get(instanceId)?.listeners.add(handle);
  }

  // terminate tears down exactly one instance: every tracked timer and
  // listener is cleared so nothing leaks after unload.
  terminate(instanceId, reason) {
    const rec = this.instances.get(instanceId);
    if (!rec || rec.state === InstanceState.TERMINATED || rec.state === InstanceState.UNLOADED) {
      return false;
    }
    for (const t of rec.timers) t.clear();
    for (const l of rec.listeners) l.remove();
    rec.timers.clear();
    rec.listeners.clear();
    rec.state = InstanceState.TERMINATED;
    rec.token = null; // old permissions revoked permanently
    this.emit(reason, rec, reason);
    return true;
  }

  unload(instanceId) {
    const ok = this.terminate(instanceId, TerminateReason.USER_UNLOAD);
    const rec = this.instances.get(instanceId);
    if (ok && rec) rec.state = InstanceState.UNLOADED;
    return ok;
  }

  // hasLeaks reports leftover timers/listeners (must be false after unload).
  hasLeaks(instanceId) {
    const rec = this.instances.get(instanceId);
    return !!rec && (rec.timers.size > 0 || rec.listeners.size > 0);
  }

  aliveCount() {
    let n = 0;
    for (const rec of this.instances.values()) if (this.isAlive(rec)) n += 1;
    return n;
  }
}
