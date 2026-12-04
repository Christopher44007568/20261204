// fixtures.mjs — tiny offline fallback used only if the Go data service
// cannot be reached. The real bench loads these from the Go endpoints and
// tags their source as "Go 服务".

export const FALLBACK_SAMPLES = [
  { id: 'fb-ping-req', name: 'ping 请求（兜底）', direction: 'request', messageType: 'ping', capturedVersion: '1.0', payload: { nonce: 'fallback-1' }, note: '内置兜底样例' },
  { id: 'fb-echo-req', name: 'rpc.echo 请求（兜底）', direction: 'request', messageType: 'rpc.echo', capturedVersion: '1.0', payload: { text: '兜底你好' }, note: '内置兜底样例' },
  { id: 'fb-echo-resp', name: 'rpc.echo 响应（兜底）', direction: 'response', messageType: 'rpc.echo', capturedVersion: '1.0', payload: { echo: '兜底你好', code: 0 }, note: '内置兜底样例' },
  { id: 'fb-echo-legacy', name: 'rpc.echo 响应（旧协议 v0.9）', direction: 'response', messageType: 'rpc.echo', capturedVersion: '0.9', payload: { result: '旧字段', ok: true }, note: '旧形状，升级严格 Schema 后不兼容' },
];

export const FALLBACK_TIMEOUT_RECORDS = [
  { id: 'fb-to-1', requestId: 'req-fb-0001', messageType: 'rpc.echo', sentAt: '2026-12-04T01:12:30Z', timeoutMs: 1500, outcome: 'timeout', detail: '兜底超时记录：插件挂起' },
];
