// Integration test against the real Go data service. Skipped unless
// GATEWAY_BASE_URL points at a running instance.
import test from 'node:test';
import assert from 'node:assert/strict';

import { DataServiceClient, DataServiceError } from '../js/host/data-service-client.js';

const base = process.env.GATEWAY_BASE_URL;
test('client parses real service timeout and denial', { skip: !base }, async () => {
  const client = new DataServiceClient({
    endpoint: `${base}/api/v1/downloads/inspect`,
    timeoutMs: 3000,
  });

  const allowed = await client.inspect({
    requestId: `it-ok-${Date.now()}`,
    sandboxId: 'sbx',
    origin: 'null',
    filename: 'a.pdf',
    mime: 'application/pdf',
    size: 5,
    sha256: 'aa',
    expectedSha256: 'aa',
  });
  assert.equal(allowed.decision.allowed, true);

  await assert.rejects(
    client.inspect({
      requestId: `it-upstream-timeout-${Date.now()}`,
      sandboxId: 'sbx',
      origin: 'null',
      filename: 'a.pdf',
      mime: 'application/pdf',
      size: 5,
      sha256: 'aa',
      expectedSha256: 'aa',
    }),
    (error) =>
      error instanceof DataServiceError &&
      error.code === 'upstream_timeout' &&
      error.timeout === true &&
      error.upstream === 'simulated-scanner',
  );
});
