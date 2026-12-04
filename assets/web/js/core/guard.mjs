// guard.mjs — frontend protocol adjudication state machine.
//
// This is the single authority for isolation and permission decisions in
// the bench. The Go service only supplies samples and timeout records;
// no decision is made server-side.
//
// Responsibilities:
//   - authorize outgoing message types against the current local role
//   - validate outgoing payloads and incoming responses against schemas
//   - correlate responses to pending requests by requestId (identity
//     isolation: out-of-order responses never cross-wire)
//   - expire pending requests after timeout; reject late responses
//   - deduplicate responses by responseId; accepted actions fire once
//   - resend after timeout creates a brand-new request identity

import {
  PROTOCOL_TAG,
  ROLE_LEVEL,
  MESSAGE_PERMISSIONS,
  DEFAULT_TIMEOUT_MS,
  createIdFactory,
  makeRequestEnvelope,
} from './protocol.mjs';
import { validateValue } from './schema.mjs';

export const DECISION_REASONS = Object.freeze({
  ACCEPTED: 'accepted',
  BAD_ENVELOPE: 'bad-envelope',
  SCHEMA_VIOLATION: 'schema-violation',
  DUPLICATE_RESPONSE: 'duplicate-response',
  EXPIRED_REQUEST: 'expired-request',
  STALE_RESPONSE: 'stale-response',
  UNKNOWN_REQUEST: 'unknown-request',
  PERMISSION_DENIED: 'permission-denied',
  REQUEST_SCHEMA_INVALID: 'request-schema-invalid',
});

export class ProtocolGuard {
  constructor(options = {}) {
    this.clock = options.now ?? (() => Date.now());
    this.requestIdFactory = options.requestIdFactory ?? createIdFactory('req');
    this.responseIdFactory = options.responseIdFactory ?? createIdFactory('resp');
    this.role = options.role ?? 'operator';
    this.schemaVersion = options.schemaVersion ?? '1.0';
    this.requestSchema = options.requestSchema ?? null;
    this.responseSchema = options.responseSchema ?? null;
    this.defaultTimeoutMs = options.defaultTimeoutMs ?? DEFAULT_TIMEOUT_MS;
    this.enforceRequestSchema = options.enforceRequestSchema ?? true;

    // requestId -> live pending record
    this.pending = new Map();
    // requestId -> terminal record (completed | timed-out)
    this.terminal = new Map();
    // responseId -> { requestId, at } for every accepted response
    this.appliedResponses = new Map();
    // accepted action executions (one per accepted response)
    this.executions = [];
    this.duplicateRejections = 0;
    this.timeoutCount = 0;

    this.listeners = new Map();
  }

  on(event, fn) {
    if (!this.listeners.has(event)) this.listeners.set(event, new Set());
    this.listeners.get(event).add(fn);
    return () => this.off(event, fn);
  }

  off(event, fn) {
    this.listeners.get(event)?.delete(fn);
  }

  emit(event, detail) {
    for (const fn of this.listeners.get(event) ?? []) {
      try {
        fn(detail);
      } catch (err) {
        // Listener errors must never break adjudication.
        console.error(`[guard] listener for ${event} failed`, err);
      }
    }
  }

  setRole(role) {
    if (!(role in ROLE_LEVEL)) throw new Error(`unknown role: ${role}`);
    this.role = role;
    this.emit('role', { role });
  }

  setSchemas({ version, requestSchema, responseSchema } = {}) {
    if (version) this.schemaVersion = version;
    if (requestSchema !== undefined) this.requestSchema = requestSchema;
    if (responseSchema !== undefined) this.responseSchema = responseSchema;
    this.emit('schema', { version: this.schemaVersion });
  }

  requiredRoleFor(messageType) {
    return MESSAGE_PERMISSIONS[messageType] ?? 'operator';
  }

  authorize(messageType, role = this.role) {
    const required = this.requiredRoleFor(messageType);
    return {
      allowed: ROLE_LEVEL[role] >= ROLE_LEVEL[required],
      requiredRole: required,
      role,
    };
  }

  // Create and register a request. Returns { ok, envelope, record } or
  // { ok:false, reason, errors }. The caller is responsible for transport.
  send(input) {
    const messageType = input.messageType;
    const payload = input.payload ?? {};
    const timeoutMs = input.timeoutMs ?? this.defaultTimeoutMs;
    const now = this.clock();

    const auth = this.authorize(messageType, input.role ?? this.role);
    if (!auth.allowed) {
      const detail = {
        direction: 'out',
        at: now,
        messageType,
        reason: DECISION_REASONS.PERMISSION_DENIED,
        requiredRole: auth.requiredRole,
        role: auth.role,
        message: `权限拒绝：${auth.role} 角色不能发起 ${messageType}（需要 ${auth.requiredRole}）`,
      };
      this.emit('decision', detail);
      return { ok: false, reason: DECISION_REASONS.PERMISSION_DENIED, auth };
    }

    if (this.enforceRequestSchema && this.requestSchema) {
      const errors = validateValue(this.requestSchema, payload);
      if (errors.length > 0) {
        const detail = {
          direction: 'out',
          at: now,
          messageType,
          reason: DECISION_REASONS.REQUEST_SCHEMA_INVALID,
          errors,
          message: `请求负载不符合当前请求 Schema：${errors[0].message}`,
        };
        this.emit('decision', detail);
        return { ok: false, reason: DECISION_REASONS.REQUEST_SCHEMA_INVALID, errors };
      }
    }

    const requestId = input.requestId ?? this.requestIdFactory();
    const envelope = makeRequestEnvelope({
      requestId,
      messageType,
      payload,
      schemaVersion: input.schemaVersion ?? this.schemaVersion,
      timeoutMs,
      now,
    });
    const record = {
      requestId,
      messageType,
      payload,
      schemaVersion: envelope.schemaVersion,
      sentAt: now,
      timeoutMs,
      deadline: now + timeoutMs,
      role: auth.role,
      requiredRole: auth.requiredRole,
      status: 'pending',
      resentFrom: input.resentFrom ?? null,
    };
    this.pending.set(requestId, record);
    this.emit('send', { envelope, record });
    this.emit('decision', {
      direction: 'out',
      at: now,
      requestId,
      messageType,
      reason: 'sent',
      message: `请求已登记并发出：${requestId}（${messageType}，超时 ${timeoutMs}ms）`,
    });
    return { ok: true, envelope, record };
  }

  // Adjudicate an incoming protocol message. Every response enters here
  // exactly once from the transport layer.
  receive(raw) {
    const at = this.clock();
    const envelope = raw && typeof raw === 'object' ? raw : null;

    if (!envelope || envelope.protocol !== PROTOCOL_TAG || envelope.kind !== 'response' ||
      typeof envelope.requestId !== 'string' || typeof envelope.responseId !== 'string') {
      const decision = {
        direction: 'in', at, reason: DECISION_REASONS.BAD_ENVELOPE,
        message: '拒绝：响应信封缺少协议标记或 requestId/responseId', raw: envelope,
      };
      this.emit('decision', decision);
      return { accepted: false, reason: DECISION_REASONS.BAD_ENVELOPE, decision };
    }

    const { requestId, responseId, messageType, payload } = envelope;

    if (this.responseSchema) {
      const errors = validateValue(this.responseSchema, payload ?? {});
      if (errors.length > 0) {
        const decision = {
          direction: 'in', at, requestId, responseId, messageType,
          reason: DECISION_REASONS.SCHEMA_VIOLATION, errors,
          message: `拒绝：响应负载不符合当前响应 Schema（${errors[0].path} ${errors[0].message}）`,
        };
        this.emit('decision', decision);
        return { accepted: false, reason: DECISION_REASONS.SCHEMA_VIOLATION, decision };
      }
    }

    // Duplicate detection takes precedence over identity matching: a
    // replayed responseId must never execute its action twice.
    if (this.appliedResponses.has(responseId)) {
      this.duplicateRejections += 1;
      const prior = this.appliedResponses.get(responseId);
      const decision = {
        direction: 'in', at, requestId, responseId, messageType,
        reason: DECISION_REASONS.DUPLICATE_RESPONSE, prior,
        message: `拒绝重复响应：responseId=${responseId} 已执行过（原请求 ${prior.requestId}），动作不再执行`,
      };
      this.emit('decision', decision);
      return { accepted: false, reason: DECISION_REASONS.DUPLICATE_RESPONSE, decision };
    }

    const pending = this.pending.get(requestId);
    if (pending) {
      this.pending.delete(requestId);
      const completed = { ...pending, status: 'completed', finishedAt: at, responseId };
      this.terminal.set(requestId, completed);
      this.appliedResponses.set(responseId, { requestId, at });
      const action = { requestId, responseId, messageType, payload, at };
      this.executions.push(action);
      const decision = {
        direction: 'in', at, requestId, responseId, messageType,
        reason: DECISION_REASONS.ACCEPTED, action,
        message: `接受响应：${responseId} 按身份匹配到 ${requestId}，动作执行一次`,
      };
      this.emit('decision', decision);
      this.emit('accepted', { envelope, record: completed, action });
      this.emit('action', action);
      return { accepted: true, reason: DECISION_REASONS.ACCEPTED, decision, record: completed, action };
    }

    const ended = this.terminal.get(requestId);
    if (ended && ended.status === 'timed-out') {
      const decision = {
        direction: 'in', at, requestId, responseId, messageType,
        reason: DECISION_REASONS.EXPIRED_REQUEST,
        message: `拒绝过期响应：请求 ${requestId} 已于 ${ended.deadline}ms 截止后超时，身份已失效`,
      };
      this.emit('decision', decision);
      return { accepted: false, reason: DECISION_REASONS.EXPIRED_REQUEST, decision };
    }
    if (ended && ended.status === 'completed') {
      const decision = {
        direction: 'in', at, requestId, responseId, messageType,
        reason: DECISION_REASONS.STALE_RESPONSE,
        message: `拒绝乱序/迟到响应：请求 ${requestId} 已完成（响应 ${ended.responseId}），不得再次应用`,
      };
      this.emit('decision', decision);
      return { accepted: false, reason: DECISION_REASONS.STALE_RESPONSE, decision };
    }

    const decision = {
      direction: 'in', at, requestId, responseId, messageType,
      reason: DECISION_REASONS.UNKNOWN_REQUEST,
      message: `拒绝无主响应：requestId=${requestId} 不在待处理/终态身份表中（按请求身份隔离，不串线）`,
    };
    this.emit('decision', decision);
    return { accepted: false, reason: DECISION_REASONS.UNKNOWN_REQUEST, decision };
  }

  // Advance the clock; expire timed-out pending requests.
  tick(now = this.clock()) {
    const timedOut = [];
    for (const [requestId, record] of [...this.pending.entries()]) {
      if (now >= record.deadline) {
        this.pending.delete(requestId);
        const expired = { ...record, status: 'timed-out', finishedAt: now };
        this.terminal.set(requestId, expired);
        this.timeoutCount += 1;
        const event = { requestId, record: expired, at: now };
        timedOut.push(event);
        this.emit('timeout', event);
        this.emit('decision', {
          direction: 'system', at: now, requestId, messageType: record.messageType,
          reason: 'timeout',
          message: `请求超时：${requestId}（${record.messageType}）超过 ${record.timeoutMs}ms 未收到响应`,
        });
      }
    }
    return timedOut;
  }

  // Resend a timed-out request under a NEW identity. The old request stays
  // in the terminal timed-out registry and any late response stays rejected.
  resend(requestId, overrides = {}) {
    const original = this.terminal.get(requestId) ?? this.pending.get(requestId);
    if (!original) {
      return { ok: false, reason: 'unknown-request', error: `找不到请求 ${requestId}` };
    }
    if (original.status === 'pending') {
      return { ok: false, reason: 'still-pending', error: `请求 ${requestId} 仍在等待，不能重发` };
    }
    const result = this.send({
      messageType: original.messageType,
      payload: original.payload,
      timeoutMs: overrides.timeoutMs ?? original.timeoutMs,
      role: overrides.role ?? original.role,
      schemaVersion: original.schemaVersion,
      resentFrom: requestId,
    });
    if (result.ok) {
      this.emit('resend', { oldRequestId: requestId, newRequestId: result.record.requestId, record: result.record });
    }
    return result;
  }

  hasLiveRequest(requestId) {
    return this.pending.has(requestId);
  }

  snapshot() {
    return {
      pending: [...this.pending.values()].map((r) => ({ ...r })),
      terminal: [...this.terminal.values()].map((r) => ({ ...r })),
      appliedCount: this.appliedResponses.size,
      executionCount: this.executions.length,
      duplicateRejections: this.duplicateRejections,
      timeoutCount: this.timeoutCount,
    };
  }
}
