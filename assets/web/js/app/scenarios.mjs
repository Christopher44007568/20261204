// scenarios.mjs — scripted test operations. Each scenario drives the real
// guard + sandboxed iframe transport through the same public APIs used by
// manual interaction, and returns structured checks for the run record.

import { CHANNEL, PROTOCOL_TAG, makeResponseEnvelope } from '../core/protocol.mjs';

export const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));

export async function waitFor(predicate, timeoutMs = 3000, intervalMs = 40) {
  const deadline = Date.now() + timeoutMs;
  while (Date.now() < deadline) {
    const value = predicate();
    if (value) return value;
    await sleep(intervalMs);
  }
  return predicate();
}

function attachTrace(guard) {
  const decisions = [];
  const timeouts = [];
  const offDecision = guard.on('decision', (d) => decisions.push(d));
  const offTimeout = guard.on('timeout', (t) => timeouts.push(t));
  return {
    decisions,
    timeouts,
    detach() { offDecision(); offTimeout(); },
    findDecision(predicate) {
      for (let i = decisions.length - 1; i >= 0; i -= 1) {
        if (predicate(decisions[i])) return decisions[i];
      }
      return null;
    },
  };
}

function newChecks() {
  const checks = [];
  return {
    checks,
    check(name, ok, detail = '') {
      checks.push({ name, ok: Boolean(ok), detail: String(detail ?? '') });
    },
  };
}

async function scenarioNormal(h) {
  const { guard } = h;
  const { checks, check } = newChecks();
  const tr = attachTrace(guard);
  try {
    h.setRole('operator');
    h.resetPeer();
    await h.setBehavior('normal', 60);
    await sleep(120);

    const sent = guard.send({ messageType: 'rpc.echo', payload: { text: '协议自检' }, timeoutMs: 2000 });
    check('请求通过前端权限与 Schema 校验并登记身份', sent.ok, sent.ok ? sent.envelope.requestId : JSON.stringify(sent));
    if (sent.ok) h.send(sent.envelope);

    const decision = await waitFor(() => tr.findDecision((d) => d.requestId === sent.envelope?.requestId && d.reason === 'accepted'));
    check('请求经沙箱 iframe 往返后被接受', Boolean(decision), decision?.message ?? '超时未收到接受裁决');

    const actions = guard.executions.filter((e) => e.requestId === sent.envelope?.requestId);
    check('被接受响应恰好执行一次动作', actions.length === 1, actions.map((a) => a.responseId).join(','));
    check('响应负载正确回显', actions[0]?.payload?.echo === '协议自检', JSON.stringify(actions[0]?.payload ?? {}));
  } finally {
    tr.detach();
  }
  return { checks };
}

async function scenarioOutOfOrder(h) {
  const { guard } = h;
  const { checks, check } = newChecks();
  const tr = attachTrace(guard);
  try {
    h.setRole('operator');
    h.resetPeer();
    await h.setBehavior('manual');
    await sleep(120);

    const a = guard.send({ messageType: 'ping', payload: { nonce: 'A' }, timeoutMs: 5000, requestId: 'scn2-A' });
    const b = guard.send({ messageType: 'rpc.echo', payload: { text: 'B' }, timeoutMs: 5000, requestId: 'scn2-B' });
    check('两个并发请求获得各自身份', a.ok && b.ok && a.envelope.requestId !== b.envelope.requestId);
    h.send(a.envelope);
    h.send(b.envelope);
    await sleep(120);

    const replyB = makeResponseEnvelope(b.envelope, { echo: 'B 响应', code: 0 }, { responseId: 'scn2-resp-B' });
    h.emit(replyB);
    const dB = await waitFor(() => tr.findDecision((d) => d.responseId === 'scn2-resp-B' && d.reason === 'accepted'));
    check('先到的 B 响应按身份匹配 B', dB?.requestId === 'scn2-B', dB?.message ?? '未匹配 B');
    check('B 完成后 A 仍保持待处理', guard.pending.has('scn2-A'));

    const replyA = makeResponseEnvelope(a.envelope, { pong: true, nonce: 'A' }, { responseId: 'scn2-resp-A' });
    h.emit(replyA);
    const dA = await waitFor(() => tr.findDecision((d) => d.responseId === 'scn2-resp-A' && d.reason === 'accepted'));
    check('后到的 A 响应按身份匹配 A（乱序不串线）', dA?.requestId === 'scn2-A', dA?.message ?? '未匹配 A');

    const pairActions = guard.executions.filter((e) => ['scn2-A', 'scn2-B'].includes(e.requestId));
    const bAction = pairActions.find((e) => e.requestId === 'scn2-B');
    const aAction = pairActions.find((e) => e.requestId === 'scn2-A');
    check('两个身份各执行一次且负载互不串用',
      pairActions.length === 2 && bAction?.payload?.echo === 'B 响应' && aAction?.payload?.pong === true,
      JSON.stringify(pairActions.map((e) => [e.requestId, e.payload])));

    const staleA = makeResponseEnvelope(a.envelope, { pong: true, nonce: 'A-again' }, { responseId: 'scn2-resp-A2' });
    h.emit(staleA);
    const dStale = await waitFor(() => tr.findDecision((d) => d.responseId === 'scn2-resp-A2'));
    check('已完成身份的错位/乱序响应被拒绝', dStale?.reason === 'stale-response', dStale?.message ?? '未裁决');
    check('被拒绝的乱序响应不再次执行动作', guard.executions.filter((e) => e.requestId === 'scn2-A').length === 1);
  } finally {
    tr.detach();
  }
  return { checks };
}

async function scenarioDuplicate(h) {
  const { guard } = h;
  const { checks, check } = newChecks();
  const tr = attachTrace(guard);
  try {
    h.setRole('operator');
    h.resetPeer();
    await h.setBehavior('manual');
    await sleep(120);

    const c = guard.send({ messageType: 'rpc.echo', payload: { text: 'dup' }, timeoutMs: 5000, requestId: 'scn3-C' });
    check('重复场景请求已发送', c.ok);
    h.send(c.envelope);
    await sleep(100);

    const reply = makeResponseEnvelope(c.envelope, { echo: 'dup-ok', code: 0 }, { responseId: 'scn3-DUP' });
    h.emit(reply);
    const first = await waitFor(() => tr.findDecision((d) => d.responseId === 'scn3-DUP' && d.reason === 'accepted'));
    check('首次响应被接受并执行', Boolean(first), first?.message ?? '首次响应未接受');

    h.emit({ ...reply });
    const dup = await waitFor(() => tr.findDecision((d) => d.responseId === 'scn3-DUP' && d.reason === 'duplicate-response'));
    check('同一 responseId 的重复投递被拒绝', Boolean(dup), dup?.message ?? '重复响应未被识别');
    check('重复响应没有再次执行动作', guard.executions.filter((e) => e.responseId === 'scn3-DUP').length === 1);
    check('本场景恰好记录一次重复拒绝', tr.decisions.filter((d) => d.reason === 'duplicate-response').length === 1);
  } finally {
    tr.detach();
  }
  return { checks };
}

async function scenarioTimeoutResend(h) {
  const { guard } = h;
  const { checks, check } = newChecks();
  const tr = attachTrace(guard);
  try {
    h.setRole('operator');
    h.resetPeer();
    await h.setBehavior('hang');
    await sleep(150);

    const d = guard.send({ messageType: 'rpc.echo', payload: { text: 'will-timeout' }, timeoutMs: 600, requestId: 'scn4-D' });
    check('超时场景请求已登记（600ms）', d.ok);
    h.send(d.envelope);

    const expired = await waitFor(() => guard.terminal.get('scn4-D')?.status === 'timed-out', 2500);
    check('截止时间后请求被标记超时/过期', Boolean(expired));
    check('产生超时事件并进入实时超时记录', tr.timeouts.some((t) => t.requestId === 'scn4-D'));

    const late = makeResponseEnvelope(d.envelope, { echo: 'late', code: 0 }, { responseId: 'scn4-late' });
    h.emit(late);
    const dLate = await waitFor(() => tr.findDecision((x) => x.responseId === 'scn4-late'));
    check('过期请求的迟到响应被拒绝（expired-request）', dLate?.reason === 'expired-request', dLate?.message ?? '迟到响应未裁决');
    check('迟到响应未执行动作', !guard.executions.some((e) => e.requestId === 'scn4-D'));

    await h.setBehavior('normal', 50);
    await sleep(150);
    const resent = guard.resend('scn4-D', { timeoutMs: 2000 });
    check('超时后重新发送被允许', resent.ok, JSON.stringify(resent).slice(0, 160));
    check('重发生成全新 requestId 并保留来源链',
      resent.ok && resent.envelope.requestId !== 'scn4-D' && resent.record.resentFrom === 'scn4-D',
      resent.ok ? `${resent.envelope.requestId} <- ${resent.record.resentFrom}` : '重发失败');
    if (resent.ok) h.send(resent.envelope);

    const dNew = await waitFor(() => tr.findDecision((x) => x.requestId === resent.envelope?.requestId && x.reason === 'accepted'), 3000);
    check('新身份请求正常完成并执行动作', Boolean(dNew), dNew?.message ?? '新请求未完成');
    check('新身份动作存在且旧身份仍无动作',
      guard.executions.some((e) => e.requestId === resent.envelope?.requestId) &&
      !guard.executions.some((e) => e.requestId === 'scn4-D'));

    const oldLate2 = makeResponseEnvelope(d.envelope, { echo: 'old2', code: 0 }, { responseId: 'scn4-old2' });
    h.emit(oldLate2);
    const dOld2 = await waitFor(() => tr.findDecision((x) => x.responseId === 'scn4-old2'));
    check('旧请求身份保持过期，后续响应仍被拒绝', dOld2?.reason === 'expired-request', dOld2?.message ?? '旧身份未拒绝');
  } finally {
    tr.detach();
  }
  return { checks };
}

async function scenarioPermissionUnknown(h) {
  const { guard } = h;
  const { checks, check } = newChecks();
  const tr = attachTrace(guard);
  try {
    h.setRole('viewer');
    h.resetPeer();
    await h.setBehavior('manual');
    await sleep(120);

    const before = h.sentEnvelopes.length;
    const denied = guard.send({ messageType: 'plugin.admin.reset', payload: {} });
    check('viewer 发起 admin 类型被前端权限门禁拒绝', !denied.ok && denied.reason === 'permission-denied', JSON.stringify(denied));
    check('被权限拒绝的消息不进入 iframe 传输', h.sentEnvelopes.length === before);
    check('被拒绝请求不登记待处理身份', guard.snapshot().pending.length === 0);

    h.setRole('operator');

    const ghost = {
      channel: CHANNEL,
      protocol: PROTOCOL_TAG,
      kind: 'response',
      requestId: 'scn5-ghost',
      responseId: 'scn5-ghost-resp',
      messageType: 'ping',
      schemaVersion: '1.0',
      payload: { pong: true, nonce: 'ghost' },
      respondedAt: Date.now(),
    };
    h.emit(ghost);
    const dGhost = await waitFor(() => tr.findDecision((d) => d.responseId === 'scn5-ghost-resp'));
    check('无请求身份的响应按 unknown-request 拒绝（隔离不串线）', dGhost?.reason === 'unknown-request', dGhost?.message ?? '幽灵响应未裁决');
  } finally {
    tr.detach();
  }
  return { checks };
}

const SCENARIO_RUNNERS = {
  'normal-roundtrip': scenarioNormal,
  'out-of-order': scenarioOutOfOrder,
  'duplicate-response': scenarioDuplicate,
  'timeout-resend': scenarioTimeoutResend,
  'permission-unknown': scenarioPermissionUnknown,
};

export async function executeScenario(scenarioId, harness) {
  const runner = SCENARIO_RUNNERS[scenarioId];
  if (!runner) throw new Error(`未知场景：${scenarioId}`);
  return runner(harness);
}
