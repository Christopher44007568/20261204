import test from 'node:test';
import assert from 'node:assert/strict';

import { ApprovalStore, DuplicateRequestError, LockedRecordError } from '../js/host/approval-store.js';
import { DECISIONS, RECORD_STATUS } from '../js/shared/protocol.js';

function metadata(overrides = {}) {
  return {
    requestId: 'r1',
    sandboxId: 'sbx-a',
    origin: 'null',
    filename: 'report.pdf',
    mime: 'application/pdf',
    size: 128,
    sha256: 'hash-1',
    ...overrides,
  };
}

test('register indexes content and tracks the full record lifecycle', () => {
  const store = new ApprovalStore();
  const record = store.register(metadata());
  assert.equal(record.status, RECORD_STATUS.QUEUED);

  store.transition('r1', RECORD_STATUS.CHECKING);
  store.transition('r1', RECORD_STATUS.AWAITING_APPROVAL);
  store.decide('r1', DECISIONS.ALLOW);
  assert.equal(store.get('r1').status, RECORD_STATUS.APPROVED);
});

test('duplicate content raises a DuplicateRequestError and is recorded once', () => {
  const store = new ApprovalStore();
  store.register(metadata());
  assert.throws(
    () => store.register(metadata({ requestId: 'r2' })),
    (error) => error instanceof DuplicateRequestError && error.originalRequestId === 'r1',
  );
  assert.deepEqual(store.get('r1').duplicates, ['r2']);
  assert.equal(store.listForTarget('sbx-a').length, 1);
});

test('a sealed target locks user edits while background status updates continue', () => {
  const store = new ApprovalStore();
  store.register(metadata());
  store.transition('r1', RECORD_STATUS.AWAITING_APPROVAL);
  store.sealTarget('sbx-a');

  assert.throws(
    () => store.decide('r1', DECISIONS.BLOCK),
    LockedRecordError,
  );
  const updated = store.appendStatus('r1', RECORD_STATUS.FAILED, {
    failure: { code: 'upstream_timeout' },
  });
  assert.equal(updated.status, RECORD_STATUS.FAILED);
  assert.equal(updated.locked, true);
});

test('purgeTarget removes records so a rebuilt sandbox starts clean', () => {
  const store = new ApprovalStore();
  store.register(metadata());
  store.register(metadata({ requestId: 'r3', sandboxId: 'sbx-b' }));
  const purged = store.purgeTarget('sbx-a');
  assert.equal(purged.length, 1);
  assert.equal(store.get('r1'), undefined);
  assert.equal(store.listForTarget('sbx-b').length, 1);

  // Content index was cleared, so the same content can be registered again.
  const reborn = store.register(metadata());
  assert.equal(reborn.requestId, 'r1');
});

test('an already resolved record cannot be decided twice', () => {
  const store = new ApprovalStore();
  store.register(metadata());
  store.transition('r1', RECORD_STATUS.AWAITING_APPROVAL);
  store.decide('r1', DECISIONS.BLOCK);
  assert.throws(() => store.decide('r1', DECISIONS.ALLOW));
});

test('rename records the final filename', () => {
  const store = new ApprovalStore();
  store.register(metadata());
  store.transition('r1', RECORD_STATUS.AWAITING_APPROVAL);
  store.decide('r1', DECISIONS.RENAME, { filename: 'new-name.pdf' });
  assert.equal(store.get('r1').status, RECORD_STATUS.RENAMED);
  assert.equal(store.get('r1').finalFilename, 'new-name.pdf');
});
