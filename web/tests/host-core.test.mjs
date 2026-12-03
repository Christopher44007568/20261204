import test from 'node:test';
import assert from 'node:assert/strict';
import { HostCore, InstanceState, TerminateReason } from '../host-core.js';

const manifest = (over = {}) => ({
  id: 'clock',
  version: '1.0.0',
  allowedMessages: ['ready', 'data:request'],
  resources: ['api:data'],
  lifecycle: { loadTimeoutMs: 3000, heartbeatIntervalMs: 1000, heartbeatTimeoutMs: 2500 },
  ...over,
});

const ORIGIN = 'http://localhost:8081';

function makeHost(events = []) {
  let n = 0;
  return new HostCore({
    idGen: () => `inst-${++n}`,
    tokenGen: () => `tok-${n}-${Math.random().toString(36).slice(2)}`,
    onEvent: (e) => events.push(e),
  });
}

test('undeclared message terminates the instance', () => {
  const host = makeHost();
  const { instanceId, token } = host.createInstance(manifest());
  const r = host.validateMessage({
    instanceId, token, origin: ORIGIN, expectedOrigin: ORIGIN, type: 'evil:exfil',
  });
  assert.equal(r.ok, false);
  assert.equal(r.reason, TerminateReason.UNDECLARED_MESSAGE);
  assert.equal(host.get(instanceId).state, InstanceState.TERMINATED);
});

test('forged origin terminates the instance', () => {
  const host = makeHost();
  const { instanceId, token } = host.createInstance(manifest());
  const r = host.validateMessage({
    instanceId, token, origin: 'http://evil.example', expectedOrigin: ORIGIN, type: 'ready',
  });
  assert.equal(r.ok, false);
  assert.equal(r.reason, TerminateReason.FORGED_ORIGIN);
  assert.equal(host.get(instanceId).state, InstanceState.TERMINATED);
});

test('declared message from correct origin passes', () => {
  const host = makeHost();
  const { instanceId, token } = host.createInstance(manifest());
  const r = host.validateMessage({
    instanceId, token, origin: ORIGIN, expectedOrigin: ORIGIN, type: 'data:request',
  });
  assert.equal(r.ok, true);
  assert.equal(host.aliveCount(), 1);
});

test('unload leaves no timers or listeners behind', () => {
  const host = makeHost();
  const { instanceId } = host.createInstance(manifest());
  let cleared = 0, removed = 0;
  host.trackTimer(instanceId, { clear: () => cleared++ });
  host.trackTimer(instanceId, { clear: () => cleared++ });
  host.trackListener(instanceId, { remove: () => removed++ });
  host.unload(instanceId);
  assert.equal(cleared, 2);
  assert.equal(removed, 1);
  assert.equal(host.hasLeaks(instanceId), false);
  assert.equal(host.get(instanceId).state, InstanceState.UNLOADED);
});

test('restart creates new instance; late events from old one are dropped', () => {
  const events = [];
  const host = makeHost(events);
  const m = manifest();
  const first = host.createInstance(m);
  host.markReady(first.instanceId, first.token);
  const second = host.createInstance(m); // restart
  assert.notEqual(first.instanceId, second.instanceId);
  assert.notEqual(first.token, second.token);
  assert.equal(host.get(first.instanceId).state, InstanceState.TERMINATED);
  // Late event carrying the OLD token must not touch the new instance.
  const late = host.validateMessage({
    instanceId: first.instanceId, token: first.token,
    origin: ORIGIN, expectedOrigin: ORIGIN, type: 'data:request',
  });
  assert.equal(late.ok, false);
  assert.equal(late.action, 'drop');
  assert.equal(host.get(second.instanceId).state, InstanceState.LOADING);
  // Old token cannot regain permissions on the new instance either.
  const confused = host.validateMessage({
    instanceId: second.instanceId, token: first.token,
    origin: ORIGIN, expectedOrigin: ORIGIN, type: 'data:request',
  });
  assert.equal(confused.ok, false);
  assert.equal(confused.reason, 'stale-token');
  assert.equal(host.get(second.instanceId).state, InstanceState.LOADING);
});

test('terminating one instance leaves others working', () => {
  const host = makeHost();
  const a = host.createInstance(manifest({ id: 'a' }));
  const b = host.createInstance(manifest({ id: 'b' }));
  host.terminate(a.instanceId, TerminateReason.CRASHED);
  assert.equal(host.get(a.instanceId).state, InstanceState.TERMINATED);
  const r = host.validateMessage({
    instanceId: b.instanceId, token: b.token,
    origin: ORIGIN, expectedOrigin: ORIGIN, type: 'ready',
  });
  assert.equal(r.ok, true);
  assert.equal(host.aliveCount(), 1);
});

test('undeclared resource is refused', () => {
  const host = makeHost();
  const { instanceId, token } = host.createInstance(manifest());
  assert.equal(host.canUseResource(instanceId, token, 'api:data'), true);
  assert.equal(host.canUseResource(instanceId, token, 'api:admin'), false);
});

test('events carry plugin id and manifest version for traceability', () => {
  const events = [];
  const host = makeHost(events);
  const { instanceId } = host.createInstance(manifest({ version: '2.3.4' }));
  host.terminate(instanceId, TerminateReason.LOAD_TIMEOUT);
  assert.equal(events[0].kind, 'load');
  assert.equal(events[0].manifestVersion, '2.3.4');
  assert.equal(events[1].kind, TerminateReason.LOAD_TIMEOUT);
  assert.equal(events[1].pluginId, 'clock');
});
