import test from 'node:test';
import assert from 'node:assert/strict';

import { ObjectUrlRegistry } from '../js/host/url-registry.js';
import { FakeTimers, FakeUrlApi } from './helpers/fake-dom.js';

function blob(size = 10) {
  return new Blob([new Uint8Array(size)], { type: 'application/pdf' });
}

test('mint returns the same URL on repeat calls and tracks it', () => {
  const urlApi = new FakeUrlApi();
  const registry = new ObjectUrlRegistry({ urlApi, timers: new FakeTimers() });

  const first = registry.mint('r1', blob(), 'sbx-a');
  const second = registry.mint('r1', blob(), 'sbx-a');
  assert.equal(first, second);
  assert.equal(urlApi.created.length, 1);
  assert.equal(registry.activeCount(), 1);
});

test('revoke releases one URL and clears its timer', () => {
  const urlApi = new FakeUrlApi();
  const timers = new FakeTimers();
  const registry = new ObjectUrlRegistry({ urlApi, timers });
  const url = registry.mint('r1', blob(), 'sbx-a');
  registry.revoke('r1');
  assert.deepEqual(urlApi.revoked, [url]);
  assert.equal(registry.activeCount(), 0);
});

test('revokeSandbox releases only that target and revokeAll clears everything', () => {
  const urlApi = new FakeUrlApi();
  const registry = new ObjectUrlRegistry({ urlApi, timers: new FakeTimers() });
  registry.mint('r1', blob(), 'sbx-a');
  registry.mint('r2', blob(), 'sbx-a');
  registry.mint('r3', blob(), 'sbx-b');

  assert.equal(registry.revokeSandbox('sbx-a'), 2);
  assert.equal(registry.activeCount(), 1);
  assert.equal(registry.revokeAll(), 1);
  assert.equal(registry.activeCount(), 0);
});

test('auto-revoke timer eventually releases the URL', () => {
  const urlApi = new FakeUrlApi();
  const timers = new FakeTimers();
  const registry = new ObjectUrlRegistry({ urlApi, timers, autoRevokeMs: 100 });
  registry.mint('r1', blob(), 'sbx-a');
  timers.runAll();
  assert.equal(registry.activeCount(), 0);
  assert.equal(urlApi.revoked.length, 1);
});
