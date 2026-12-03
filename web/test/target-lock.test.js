import test from 'node:test';
import assert from 'node:assert/strict';

import { DownloadGateway } from '../js/host/download-gateway.js';
import { ApprovalUi } from '../js/host/approval-ui.js';
import { ObjectUrlRegistry } from '../js/host/url-registry.js';
import { LockedRecordError } from '../js/host/approval-store.js';
import { FakeDocument, FakeTimers, FakeUrlApi } from './helpers/fake-dom.js';
import { requestEvent, FakeFrame, FakeWindow } from './gateway-fixtures.js';

function setup({ service } = {}) {
  const hostWindow = new FakeWindow();
  const frameA = new FakeFrame();
  const frameB = new FakeFrame();
  const document = new FakeDocument();
  const registry = new ObjectUrlRegistry({
    urlApi: new FakeUrlApi(),
    timers: new FakeTimers(),
  });
  const ui = new ApprovalUi({ container: document.root, document });
  const gateway = new DownloadGateway({
    dataService:
      service || {
        async inspect() {
          return { ok: true, decision: { allowed: true, reason: 'policy_ok' } };
        },
      },
    approvalUi: ui,
    urlRegistry: registry,
    hostWindow,
  });
  gateway.start();
  gateway.registerSandbox({ sandboxId: 'sbx-a', frame: frameA, expectedOrigin: 'null' });
  gateway.registerSandbox({ sandboxId: 'sbx-b', frame: frameB, expectedOrigin: 'null' });
  return { gateway, ui, frameA, frameB, hostWindow, registry };
}

function waitFor(predicate, timeoutMs = 1000) {
  const started = Date.now();
  return new Promise((resolve, reject) => {
    (function poll() {
      try {
        if (predicate()) return resolve();
      } catch (error) {
        return reject(error);
      }
      if (Date.now() - started > timeoutMs) return reject(new Error('timeout'));
      setImmediate(poll);
    })();
  });
}

test('switching targets locks prior records while the in-flight task completes', async () => {
  let resolveCheck;
  const service = {
    inspect() {
      return new Promise((resolve) => {
        resolveCheck = resolve;
      });
    },
  };
  const env = setup({ service });
  env.hostWindow.emit(requestEvent(env.frameA, { sandboxId: 'sbx-a' }));
  await waitFor(() => env.gateway.store.get('r1')?.status === 'checking');

  env.gateway.focusTarget('sbx-b');
  const record = env.gateway.store.get('r1');
  assert.equal(record.locked, true);
  assert.throws(
    () => env.gateway.store.decide('r1', 'block'),
    LockedRecordError,
  );

  // The background check keeps running and resolves after the switch.
  resolveCheck({ ok: true, decision: { allowed: true } });
  await waitFor(() => env.gateway.store.get('r1')?.status === 'awaiting_approval');
  assert.equal(env.gateway.store.get('r1').locked, true);

  // Even a programmatic decision on the locked record is refused, so no
  // download entry can be created for the sealed target.
  await assert.rejects(
    env.gateway._applyDecision(env.gateway.store.get('r1'), new Blob(['x']), {
      decision: 'allow',
    }),
    LockedRecordError,
  );
  assert.equal(env.registry.activeCount(), 0);
});

test('rename produces one download with the user-chosen filename', async () => {
  const env = setup();
  env.hostWindow.emit(requestEvent(env.frameA, { sandboxId: 'sbx-a' }));
  await waitFor(() => env.gateway.store.get('r1')?.status === 'awaiting_approval');

  env.ui.resolvePrompt('r1', { decision: 'rename', filename: 'renamed.pdf' });
  await waitFor(() => env.gateway.store.get('r1')?.status === 'renamed');

  const record = env.gateway.store.get('r1');
  assert.equal(record.finalFilename, 'renamed.pdf');
  assert.equal(record.downloadActionTaken, true);
  assert.equal(env.registry.activeCount(), 1);
});
