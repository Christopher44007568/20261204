import test from 'node:test';
import assert from 'node:assert/strict';

import { DownloadGateway } from '../js/host/download-gateway.js';
import { DataServiceClient } from '../js/host/data-service-client.js';
import { ApprovalUi } from '../js/host/approval-ui.js';
import { ObjectUrlRegistry } from '../js/host/url-registry.js';
import { FakeDocument, FakeTimers, FakeUrlApi } from './helpers/fake-dom.js';

class FakeWindow {
  constructor() {
    this.listeners = new Map();
    this.Blob = Blob;
  }

  addEventListener(type, fn) {
    if (!this.listeners.has(type)) this.listeners.set(type, []);
    this.listeners.get(type).push(fn);
  }

  removeEventListener(type, fn) {
    this.listeners.set(
      type,
      (this.listeners.get(type) || []).filter((entry) => entry !== fn),
    );
  }

  emit(event) {
    for (const fn of this.listeners.get('message') || []) fn(event);
  }
}

class FakeFrame {
  constructor() {
    this.sent = [];
    this.contentWindow = {
      postMessage: (data) => this.sent.push(data),
    };
  }
}

function fakeService({ allowed = true, error = null } = {}) {
  return {
    async inspect() {
      if (error) throw Object.assign(new Error(error.message), error);
      return {
        ok: true,
        decision: {
          allowed,
          reason: allowed ? 'policy_ok' : 'policy_denied',
          violations: allowed ? undefined : [{ code: 'mime_not_allowed' }],
        },
      };
    },
  };
}

function requestEvent(frame, overrides = {}) {
  const blob = new Blob(['payload'], { type: 'application/pdf' });
  return {
    origin: 'null',
    source: frame.contentWindow,
    data: {
      protocol: 'sandbox-download-gateway',
      version: 1,
      type: 'sandbox:download-request',
      requestId: 'r1',
      sandboxId: 'sbx-a',
      origin: 'null',
      filename: 'a.pdf',
      mime: 'application/pdf',
      size: blob.size,
      sha256: 'hash-a',
      blob,
      ...overrides,
    },
  };
}

function buildGateway({ service, window: hostWindow } = {}) {
  const frame = new FakeFrame();
  const document = new FakeDocument();
  const urlApi = new FakeUrlApi();
  const timers = new FakeTimers();
  const ui = new ApprovalUi({
    container: document.root,
    document,
    anchorFactory: () => document.createElement('a'),
  });
  const registry = new ObjectUrlRegistry({ urlApi, timers });
  const gateway = new DownloadGateway({
    dataService: service || fakeService(),
    approvalUi: ui,
    urlRegistry: registry,
    hostWindow,
  });
  gateway.start();
  gateway.registerSandbox({ sandboxId: 'sbx-a', frame, expectedOrigin: 'null' });
  return { gateway, frame, ui, urlApi, registry, document };
}

test('approved download mints a controlled URL only after the user allows it', async () => {
  const hostWindow = new FakeWindow();
  const env = buildGateway({ window: hostWindow });
  const frame = env.frame;

  hostWindow.emit(requestEvent(frame));
  await waitFor(() => env.gateway.store.get('r1')?.status === 'awaiting_approval');
  const record = env.gateway.store.get('r1');
  assert.equal(env.urlApi.created.length, 0, 'no object URL before approval');

  env.ui.resolvePrompt(record.requestId, { decision: 'allow' });
  await waitFor(() => env.gateway.store.get('r1').status === 'approved');

  assert.equal(env.urlApi.created.length, 1);
  const response = frame.sent.find((msg) => msg.requestId === 'r1');
  assert.equal(response.approved, true);
});

test('blocked download creates no object URL and reports denial to the sandbox', async () => {
  const hostWindow = new FakeWindow();
  const env = buildGateway({ window: hostWindow });
  hostWindow.emit(requestEvent(env.frame));
  await waitFor(() => env.gateway.store.get('r1')?.status === 'awaiting_approval');
  const record = env.gateway.store.get('r1');

  env.ui.resolvePrompt(record.requestId, { decision: 'block' });
  await waitFor(() => env.gateway.store.get('r1').status === 'blocked');

  assert.equal(env.urlApi.created.length, 0);
  const response = env.frame.sent.find((msg) => msg.requestId === 'r1');
  assert.equal(response.approved, false);
  assert.equal(response.code, 'user_blocked');
});

test('repeated approval of the same content yields exactly one download action', async () => {
  const hostWindow = new FakeWindow();
  const env = buildGateway({ window: hostWindow });
  hostWindow.emit(requestEvent(env.frame));
  await waitFor(() => env.gateway.store.get('r1')?.status === 'awaiting_approval');
  let record = env.gateway.store.get('r1');
  env.ui.resolvePrompt(record.requestId, { decision: 'allow' });
  await waitFor(() => env.gateway.store.get('r1').downloadActionTaken === true);

  hostWindow.emit(requestEvent(env.frame, { requestId: 'r2' }));
  await waitFor(() => env.gateway.store.get('r1').duplicates.includes('r2'));

  record = env.gateway.store.get('r1');
  assert.equal(record.downloadActionTaken, true);
  assert.equal(env.urlApi.created.length, 1);
  const duplicateResponse = env.frame.sent.find((msg) => msg.requestId === 'r2');
  assert.equal(duplicateResponse.approved, false);
  assert.equal(duplicateResponse.code, 'duplicate_suppressed');
});

test('service failure is stored with diagnostics and never reaches approval', async () => {
  const hostWindow = new FakeWindow();
  const service = fakeService({
    error: { code: 'upstream_timeout', message: 'timed out', timeout: true, upstream: 'scanner' },
  });
  const env = buildGateway({ service, window: hostWindow });
  hostWindow.emit(requestEvent(env.frame));
  await waitFor(() => env.gateway.store.get('r1')?.status === 'failed');

  assert.equal(env.urlApi.created.length, 0);
  const record = env.gateway.store.get('r1');
  assert.equal(record.failure.code, 'upstream_timeout');
  assert.equal(record.failure.timeout, true);
});

test('closing the sandbox revokes every URL and removes the message listener on destroy', async () => {
  const hostWindow = new FakeWindow();
  const env = buildGateway({ window: hostWindow });
  hostWindow.emit(requestEvent(env.frame));
  await waitFor(() => env.gateway.store.get('r1')?.status === 'awaiting_approval');
  const record = env.gateway.store.get('r1');
  env.ui.resolvePrompt(record.requestId, { decision: 'allow' });
  await waitFor(() => env.urlApi.created.length === 1);

  const approvedRecord = env.gateway.store.get('r1');
  assert.equal(approvedRecord.downloadActionTaken, true);
  const result = env.gateway.closeSandbox('sbx-a');
  assert.equal(result.revoked, 1);
  assert.equal(env.registry.activeCount(), 0);
  assert.equal(env.gateway.sandboxes.size, 0);

  const revokedTotal = env.gateway.destroy();
  assert.equal(revokedTotal, 0);
  assert.equal(hostWindow.listeners.get('message').length, 0);
});

test('messages from unknown sources are rejected without creating records', () => {
  const hostWindow = new FakeWindow();
  const env = buildGateway({ window: hostWindow });
  const rogueFrame = new FakeFrame();
  hostWindow.emit(requestEvent(rogueFrame));
  assert.equal(env.gateway.store.records.size, 0);
});

function waitFor(predicate, timeoutMs = 1000) {
  const started = Date.now();
  return new Promise((resolve, reject) => {
    (function poll() {
      let value;
      try {
        value = predicate();
      } catch (error) {
        reject(error);
        return;
      }
      if (value) {
        resolve(value === true ? undefined : value);
      } else if (Date.now() - started > timeoutMs) {
        reject(new Error('condition timed out'));
      } else {
        setImmediate(poll);
      }
    })();
  });
}
