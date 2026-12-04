// protocol.mjs — protocol constants, default schemas and envelope factories.

export const PROTOCOL_TAG = 'ipb/v1';
export const CHANNEL = 'ipb-protocol';
export const CONTROL_CHANNEL = 'ipb-control';

// Role hierarchy used by the frontend permission gate. The Go service never
// evaluates these rules.
export const ROLE_LEVEL = { viewer: 1, operator: 2, admin: 3 };
export const ROLE_LABELS = { viewer: '访客 viewer', operator: '操作员 operator', admin: '管理员 admin' };

// Message types and the minimum role required to initiate them.
export const MESSAGE_PERMISSIONS = {
  'ping': 'viewer',
  'plugin.info': 'viewer',
  'session.sync': 'operator',
  'rpc.echo': 'operator',
  'plugin.admin.reset': 'admin',
};

export const MESSAGE_TYPE_LABELS = {
  'ping': 'ping 连通探测',
  'plugin.info': 'plugin.info 插件元数据',
  'session.sync': 'session.sync 会话同步',
  'rpc.echo': 'rpc.echo 回显调用',
  'plugin.admin.reset': 'plugin.admin.reset 管理重置',
};

// Default request payload schema (protocol v1.0). Kept permissive so the
// seeded samples all pass; users can tighten it in the editor.
export const DEFAULT_REQUEST_SCHEMA_DOC = {
  version: '1.0',
  schema: {
    type: 'object',
    required: [],
    properties: {
      nonce: { type: 'string', description: 'ping 随机串' },
      text: { type: 'string', description: 'echo 文本' },
      sessionId: { type: 'string', description: '会话标识' },
      cursor: { type: 'number', description: '同步游标' },
      force: { type: 'boolean', description: '是否强制' },
    },
    additionalProperties: true,
  },
};

// Default response payload schema (protocol v1.0).
export const DEFAULT_RESPONSE_SCHEMA_DOC = {
  version: '1.0',
  schema: {
    type: 'object',
    required: [],
    properties: {
      pong: { type: 'boolean' },
      nonce: { type: 'string' },
      name: { type: 'string' },
      version: { type: 'string' },
      capabilities: { type: 'array', items: { type: 'string' } },
      echo: { type: 'string' },
      code: { type: 'number' },
      result: { type: 'string' },
      ok: { type: 'boolean' },
      sessionId: { type: 'string' },
      cursor: { type: 'number' },
      synced: { type: 'boolean' },
    },
    additionalProperties: true,
  },
};

// Strict response schema for the built-in "protocol upgrade to v2" demo.
// The legacy v0.9 sample ({ result, ok }) fails its required fields.
export const STRICT_RESPONSE_SCHEMA_DOC_V2 = {
  version: '2.0',
  schema: {
    type: 'object',
    required: ['echo', 'code'],
    properties: {
      echo: { type: 'string', minLength: 1 },
      code: { type: 'integer', minimum: 0 },
    },
    additionalProperties: false,
  },
};

export const DEFAULT_TIMEOUT_MS = 1500;

export function createIdFactory(prefix, start = 0) {
  let seq = start;
  return () => {
    seq += 1;
    const rand = Math.random().toString(36).slice(2, 6);
    return `${prefix}_${String(seq).padStart(4, '0')}_${rand}`;
  };
}

export function makeRequestEnvelope({ requestId, messageType, payload, schemaVersion, timeoutMs, now }) {
  return {
    channel: CHANNEL,
    protocol: PROTOCOL_TAG,
    kind: 'request',
    requestId,
    messageType,
    schemaVersion: schemaVersion ?? '1.0',
    payload: payload ?? {},
    sentAt: now ?? Date.now(),
    timeoutMs: timeoutMs ?? DEFAULT_TIMEOUT_MS,
  };
}

export function makeResponseEnvelope(request, payload, { responseId, now, responseIdFactory } = {}) {
  const id = responseId ?? (responseIdFactory ? responseIdFactory() : createIdFactory('resp')());
  return {
    channel: CHANNEL,
    protocol: PROTOCOL_TAG,
    kind: 'response',
    requestId: request.requestId,
    responseId: id,
    messageType: request.messageType,
    schemaVersion: request.schemaVersion,
    payload: payload ?? {},
    respondedAt: now ?? Date.now(),
  };
}

// Scripted scenario metadata used by the UI and the runner.
export const SCENARIOS = [
  {
    id: 'normal-roundtrip',
    title: '正常往返',
    summary: '请求经沙箱 iframe 往返，响应按身份匹配并执行一次动作。',
  },
  {
    id: 'out-of-order',
    title: '乱序响应隔离',
    summary: 'A、B 两个请求并发，B 响应先到、A 响应后到；按 requestId 隔离，错位/重复身份响应被拒绝。',
  },
  {
    id: 'duplicate-response',
    title: '重复响应幂等',
    summary: '同一 responseId 的响应投递两次：首次执行，第二次判为重复并拒绝，动作只执行一次。',
  },
  {
    id: 'timeout-resend',
    title: '超时与重发',
    summary: '请求超时后进入过期状态；迟到响应被拒绝；重新发送生成全新 requestId。',
  },
  {
    id: 'permission-unknown',
    title: '权限判定与未知身份',
    summary: 'viewer 角色发起 admin 类型消息被前端权限门禁拦截；无身份响应按 unknown-request 拒绝。',
  },
];
