import { test } from 'node:test';
import assert from 'node:assert/strict';

import { ProtocolGuard, DECISION_REASONS } from '../assets/web/js/core/guard.mjs';
import {
  DEFAULT_REQUEST_SCHEMA_DOC,
  DEFAULT_RESPONSE_SCHEMA_DOC,
  STRICT_RESPONSE_SCHEMA_DOC_V2,
  makeResponseEnvelope,
} from '../assets/web/js/core/protocol.mjs';
import { parseSchemaText, checkSampleCompatibility, validateValue } from '../assets/web/js/core/schema.mjs';

function fakeClock(start = 1_000_000) {
  let now = start;
  return { now: () => now, advance: (ms) => { now += ms; return now; } };
}

function makeGuard(overrides = {}) {
  const clock = fakeClock();
  const guard = new ProtocolGuard({
    now: clock.now,
    requestIdFactory: (() => { let n = 0; return () => `req_${++n}`; })(),
    responseIdFactory: (() => { let n = 0; return () => `resp_${++n}`; })(),
    requestSchema: DEFAULT_REQUEST_SCHEMA_DOC.schema,
    responseSchema: DEFAULT_RESPONSE_SCHEMA_DOC.schema,
    ...overrides,
  });
  return { guard, clock };
}

function sendEcho(guard, payload = { text: 'hi' }, opts = {}) {
  const result = guard.send({ messageType: 'rpc.echo', payload, timeoutMs: 1000, ...opts });
  assert.ok(result.ok, `send should succeed: ${JSON.stringify(result)}`);
  return result;
}

test('normal roundtrip accepts response and executes action once', () => {
  const { guard } = makeGuard();
  const actions = [];
  guard.on('action', (a) => actions.push(a));
  const sent = sendEcho(guard);
  const reply = makeResponseEnvelope(sent.envelope, { echo: 'hi', code: 0 }, { responseId: 'resp-1' });
  const result = guard.receive(reply);
  assert.equal(result.accepted, true);
  assert.equal(result.reason, DECISION_REASONS.ACCEPTED);
  assert.equal(actions.length, 1);
  assert.equal(actions[0].requestId, 'req_1');
  assert.equal(guard.executions.length, 1);
  assert.equal(guard.pending.size, 0);
  assert.equal(guard.terminal.get('req_1').status, 'completed');
});

test('out-of-order responses are isolated by request identity', () => {
  const { guard } = makeGuard();
  const a = sendEcho(guard, { text: 'A' }, { requestId: 'req-A' });
  const b = sendEcho(guard, { text: 'B' }, { requestId: 'req-B' });
  assert.equal(a.envelope.requestId, 'req-A');

  const replyB = makeResponseEnvelope(b.envelope, { echo: 'B-ok', code: 0 }, { responseId: 'resp-B' });
  const resB = guard.receive(replyB);
  assert.equal(resB.accepted, true);
  assert.equal(resB.action.payload.echo, 'B-ok');
  assert.ok(guard.pending.has('req-A'), 'A must stay pending after B completes');

  const replyA = makeResponseEnvelope(a.envelope, { echo: 'A-ok', code: 0 }, { responseId: 'resp-A' });
  const resA = guard.receive(replyA);
  assert.equal(resA.accepted, true);
  assert.equal(resA.action.payload.echo, 'A-ok');

  const echoes = guard.executions.map((e) => e.payload.echo).sort();
  assert.deepEqual(echoes, ['A-ok', 'B-ok']);

  // A second, different response for the already-completed A is stale/OoO and rejected.
  const staleA = makeResponseEnvelope(a.envelope, { echo: 'A-again', code: 0 }, { responseId: 'resp-A2' });
  const stale = guard.receive(staleA);
  assert.equal(stale.accepted, false);
  assert.equal(stale.reason, DECISION_REASONS.STALE_RESPONSE);
  assert.equal(guard.executions.length, 2, 'stale response must not execute action');
});

test('duplicate response is rejected and action never executes twice', () => {
  const { guard } = makeGuard();
  const sent = sendEcho(guard);
  const reply = makeResponseEnvelope(sent.envelope, { echo: 'dup', code: 0 }, { responseId: 'resp-DUP' });
  assert.equal(guard.receive(reply).accepted, true);
  const again = guard.receive({ ...reply });
  assert.equal(again.accepted, false);
  assert.equal(again.reason, DECISION_REASONS.DUPLICATE_RESPONSE);
  assert.equal(guard.duplicateRejections, 1);
  assert.equal(guard.executions.length, 1);
  assert.equal(guard.executions[0].responseId, 'resp-DUP');
  // A third replay keeps being rejected.
  assert.equal(guard.receive({ ...reply }).reason, DECISION_REASONS.DUPLICATE_RESPONSE);
  assert.equal(guard.executions.length, 1);
});

test('timeout expires request; late response rejected; resend mints new identity', () => {
  const { guard, clock } = makeGuard();
  const timeouts = [];
  guard.on('timeout', (t) => timeouts.push(t));
  const sent = sendEcho(guard, { text: 'slow' }, { timeoutMs: 500 });
  assert.equal(guard.pending.size, 1);

  clock.advance(499);
  assert.deepEqual(guard.tick(), []);
  assert.ok(guard.pending.has('req_1'));

  clock.advance(1);
  const expired = guard.tick();
  assert.equal(expired.length, 1);
  assert.equal(timeouts.length, 1);
  assert.equal(guard.terminal.get('req_1').status, 'timed-out');

  const late = makeResponseEnvelope(sent.envelope, { echo: 'late', code: 0 }, { responseId: 'resp-late' });
  const lateResult = guard.receive(late);
  assert.equal(lateResult.accepted, false);
  assert.equal(lateResult.reason, DECISION_REASONS.EXPIRED_REQUEST);
  assert.equal(guard.executions.length, 0);

  const resent = guard.resend('req_1', { timeoutMs: 1000 });
  assert.ok(resent.ok);
  assert.notEqual(resent.envelope.requestId, 'req_1', 'resend must create a new request id');
  assert.equal(resent.record.resentFrom, 'req_1');
  assert.ok(guard.pending.has(resent.envelope.requestId));

  const replyNew = makeResponseEnvelope(resent.envelope, { echo: 'new', code: 0 }, { responseId: 'resp-new' });
  const accepted = guard.receive(replyNew);
  assert.equal(accepted.accepted, true);
  assert.equal(guard.executions.length, 1);
  assert.equal(guard.executions[0].requestId, resent.envelope.requestId);

  // The old identity still rejects anything late.
  const oldLate = makeResponseEnvelope(sent.envelope, { echo: 'old', code: 0 }, { responseId: 'resp-old2' });
  assert.equal(guard.receive(oldLate).reason, DECISION_REASONS.EXPIRED_REQUEST);
});

test('response with unknown request identity is rejected', () => {
  const { guard } = makeGuard();
  const ghost = {
    protocol: 'ipb/v1', kind: 'response',
    requestId: 'req-ghost', responseId: 'resp-ghost',
    messageType: 'rpc.echo', schemaVersion: '1.0',
    payload: { echo: 'ghost', code: 0 }, respondedAt: 1,
  };
  const result = guard.receive(ghost);
  assert.equal(result.accepted, false);
  assert.equal(result.reason, DECISION_REASONS.UNKNOWN_REQUEST);
});

test('malformed envelope is rejected', () => {
  const { guard } = makeGuard();
  assert.equal(guard.receive(null).reason, DECISION_REASONS.BAD_ENVELOPE);
  assert.equal(guard.receive({ protocol: 'wrong' }).reason, DECISION_REASONS.BAD_ENVELOPE);
});

test('frontend permission gate blocks admin type for viewer role', () => {
  const { guard } = makeGuard({ role: 'viewer' });
  const denied = guard.send({ messageType: 'plugin.admin.reset', payload: {} });
  assert.equal(denied.ok, false);
  assert.equal(denied.reason, DECISION_REASONS.PERMISSION_DENIED);
  assert.equal(guard.pending.size, 0, 'denied request must not be registered');

  guard.setRole('admin');
  const allowed = guard.send({ messageType: 'plugin.admin.reset', payload: {} });
  assert.ok(allowed.ok);
  assert.equal(guard.pending.size, 1);
});

test('response violating current schema is rejected', () => {
  const { guard } = makeGuard({ responseSchema: STRICT_RESPONSE_SCHEMA_DOC_V2.schema });
  const sent = sendEcho(guard);
  const bad = makeResponseEnvelope(sent.envelope, { result: 'old-shape', ok: true }, { responseId: 'resp-bad' });
  const result = guard.receive(bad);
  assert.equal(result.accepted, false);
  assert.equal(result.reason, DECISION_REASONS.SCHEMA_VIOLATION);
  assert.ok(result.decision.errors.length >= 1);
  assert.ok(guard.pending.has('req_1'), 'schema-invalid response leaves request pending for timeout');
});

test('request payload failing request schema is blocked before transport', () => {
  const strictRequest = parseSchemaText(JSON.stringify({
    version: '2.0',
    schema: { type: 'object', required: ['text'], properties: { text: { type: 'string', minLength: 2 } } },
  })).schema;
  const { guard } = makeGuard({ requestSchema: strictRequest });
  const result = guard.send({ messageType: 'rpc.echo', payload: { text: 'x' } });
  assert.equal(result.ok, false);
  assert.equal(result.reason, DECISION_REASONS.REQUEST_SCHEMA_INVALID);
  assert.equal(guard.pending.size, 0);
});

test('schema compatibility flags legacy sample after upgrade and clears after restore', () => {
  const legacy = {
    id: 'legacy', direction: 'response', messageType: 'rpc.echo',
    capturedVersion: '0.9', payload: { result: '旧字段', ok: true },
  };
  const current = {
    requestSchema: DEFAULT_REQUEST_SCHEMA_DOC.schema,
    responseSchema: DEFAULT_RESPONSE_SCHEMA_DOC.schema,
  };
  assert.equal(checkSampleCompatibility(legacy, current).status, 'compatible');

  const upgraded = { ...current, responseSchema: STRICT_RESPONSE_SCHEMA_DOC_V2.schema };
  const check = checkSampleCompatibility(legacy, upgraded);
  assert.equal(check.status, 'incompatible');
  assert.ok(check.reasons.some((r) => r.includes('echo')));

  const modern = {
    id: 'modern', direction: 'response', messageType: 'rpc.echo',
    capturedVersion: '2.0', payload: { echo: '新', code: 0 },
  };
  assert.equal(checkSampleCompatibility(modern, upgraded).status, 'compatible');
  assert.equal(checkSampleCompatibility(modern, current).status, 'compatible');
});

test('validateValue reports type and required errors', () => {
  const schema = {
    type: 'object',
    required: ['name'],
    properties: { name: { type: 'string' }, count: { type: 'integer', minimum: 0 } },
    additionalProperties: false,
  };
  assert.deepEqual(validateValue(schema, { name: 'ok', count: 2 }), []);
  const errors = validateValue(schema, { count: -1, extra: 1 });
  const paths = errors.map((e) => e.path);
  assert.ok(paths.includes('$.name'));
  assert.ok(paths.includes('$.count'));
  assert.ok(paths.includes('$.extra'));
});

test('parseSchemaText rejects malformed documents', () => {
  assert.throws(() => parseSchemaText('{not json'));
  assert.throws(() => parseSchemaText(JSON.stringify({ type: 'array' })));
});
