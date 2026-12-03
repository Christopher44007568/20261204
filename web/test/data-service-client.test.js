import test from 'node:test';
import assert from 'node:assert/strict';

import { DataServiceClient, DataServiceError } from '../js/host/data-service-client.js';

const metadata = {
  requestId: 'r1',
  sandboxId: 'sbx-a',
  origin: 'null',
  filename: 'a.pdf',
  mime: 'application/pdf',
  size: 10,
  sha256: 'abc',
};

test('inspect returns the parsed service response', async () => {
  const fetchImpl = async () =>
    new Response(JSON.stringify({ ok: true, decision: { allowed: true } }), {
      status: 200,
      headers: { 'Content-Type': 'application/json' },
    });
  const client = new DataServiceClient({ fetchImpl });
  const result = await client.inspect(metadata);
  assert.equal(result.decision.allowed, true);
});

test('service failure envelope is rethrown with timeout diagnostics', async () => {
  const fetchImpl = async () =>
    new Response(
      JSON.stringify({
        ok: false,
        code: 'upstream_timeout',
        message: 'scanner timed out',
        timeout: true,
        upstream: 'simulated-scanner',
        retryable: true,
        elapsedMs: 500,
      }),
      { status: 504, headers: { 'Content-Type': 'application/json' } },
    );
  const client = new DataServiceClient({ fetchImpl });
  await assert.rejects(
    client.inspect(metadata),
    (error) =>
      error instanceof DataServiceError &&
      error.code === 'upstream_timeout' &&
      error.timeout === true &&
      error.upstream === 'simulated-scanner' &&
      error.retryable === true,
  );
});

test('aborted fetch is reported as a client timeout', async () => {
  const fetchImpl = async (_url, init) =>
    new Promise((_, reject) => {
      init.signal.addEventListener('abort', () =>
        reject(Object.assign(new Error('aborted'), { name: 'AbortError' })),
      );
    });
  const client = new DataServiceClient({ fetchImpl, timeoutMs: 20 });
  await assert.rejects(
    client.inspect(metadata),
    (error) => error.code === 'client_timeout' && error.timeout === true,
  );
});
