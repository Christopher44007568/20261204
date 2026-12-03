import test from 'node:test';
import assert from 'node:assert/strict';

import { DownloadShim } from '../js/sandbox/download-shim.js';
import { FakeDocument } from './helpers/fake-dom.js';

function setup() {
  const document = new FakeDocument();
  const messages = [];
  const listeners = new Map();
  const originalUrl = globalThis.URL;

  const targetWindow = {
    postMessage(data) {
      messages.push(data);
    },
  };

  globalThis.document = document;
  globalThis.addEventListener = (type, fn) => {
    if (!listeners.has(type)) listeners.set(type, []);
    listeners.get(type).push(fn);
  };
  globalThis.removeEventListener = (type, fn) => {
    listeners.set(type, (listeners.get(type) || []).filter((entry) => entry !== fn));
  };
  globalThis.location = { origin: 'null' };

  const shim = new DownloadShim({
    sandboxId: 'sbx-a',
    targetWindow,
  });
  return {
    shim,
    document,
    messages,
    listeners,
    restore() {
      globalThis.URL = originalUrl;
      delete globalThis.document;
      delete globalThis.location;
    },
  };
}

test('createObjectURL returns a non-clickable pending token, never a blob: URL', () => {
  const env = setup();
  env.shim.install();
  const blob = new Blob(['hello'], { type: 'text/plain' });
  const token = URL.createObjectURL(blob);

  assert.ok(token.startsWith('pending-download:'));
  assert.ok(!token.startsWith('blob:'));
  assert.equal(env.shim.intercepted.size, 1);
  env.shim.uninstall();
  env.restore();
});

test('anchor click is intercepted and the Blob is posted for approval', async () => {
  const env = setup();
  env.shim.install();
  const blob = new Blob(['hello'], { type: 'text/plain' });
  const token = URL.createObjectURL(blob);

  const anchor = env.document.createElement('a');
  anchor.parentNode = env.document;
  anchor.download = 'hello.txt';
  anchor.href = token;
  let prevented = false;
  let resultPromise;
  const originalRequest = env.shim.requestDownload.bind(env.shim);
  env.shim.requestDownload = (...args) => {
    resultPromise = originalRequest(...args);
    return resultPromise;
  };
  const clickEvent = {
    type: 'click',
    target: anchor,
    preventDefault() {
      prevented = true;
    },
    stopPropagation() {},
  };

  anchor.dispatch(clickEvent);
  await new Promise((resolve) => setImmediate(resolve));

  assert.equal(prevented, true);
  assert.equal(env.messages.length, 1);
  const request = env.messages[0];
  assert.equal(request.type, 'sandbox:download-request');
  assert.equal(request.blob, blob);
  assert.equal(request.mime, 'text/plain');
  assert.ok(request.sha256.length === 64);

  env.listeners.get('message')[0]({
    data: {
      protocol: 'sandbox-download-gateway',
      type: 'host:download-response',
      requestId: request.requestId,
      approved: true,
      filename: 'hello.txt',
    },
  });
  const result = await resultPromise;
  assert.equal(result.approved, true);
  assert.equal(env.shim.intercepted.size, 0);
  env.shim.uninstall();
  env.restore();
});

test('uninstall restores URL API and rejects pending requests', async () => {
  const env = setup();
  const originalCreate = URL.createObjectURL;
  env.shim.install();
  assert.notEqual(URL.createObjectURL, originalCreate);

  const pending = env.shim.requestDownload(new Blob(['x']), { filename: 'x' });
  await new Promise((resolve) => setImmediate(resolve));
  env.shim.uninstall();
  assert.equal(URL.createObjectURL, originalCreate);
  await assert.rejects(pending, /uninstalled/);
  env.restore();
});
