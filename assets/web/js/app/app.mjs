// app.mjs — bench bootstrap and DOM wiring. All adjudication is delegated
// to ProtocolGuard; this module only owns local state, transport and views.

import { ProtocolGuard } from '../core/guard.mjs';
import {
  CHANNEL, CONTROL_CHANNEL, ROLE_LABELS, MESSAGE_TYPE_LABELS, MESSAGE_PERMISSIONS,
  SCENARIOS, DEFAULT_REQUEST_SCHEMA_DOC, DEFAULT_RESPONSE_SCHEMA_DOC,
  STRICT_RESPONSE_SCHEMA_DOC_V2,
} from '../core/protocol.mjs';
import { parseSchemaText, checkSampleCompatibility, summarizeCompatibility } from '../core/schema.mjs';
import {
  STORAGE_KEYS, loadJSON, saveJSON, createRun, formatTime,
} from './state.mjs';
import { FALLBACK_SAMPLES, FALLBACK_TIMEOUT_RECORDS } from './fixtures.mjs';
import {
  escapeHtml, appendLogLine, renderPending, renderActions, renderSamples,
  renderCompatibility, renderGoTimeouts, renderLiveTimeouts, renderSchemaHistory,
} from './render.mjs';
import { renderConclusionHero, renderRunsList } from './results-view.mjs';
import { executeScenario, sleep } from './scenarios.mjs';

const $ = (id) => document.getElementById(id);
const pretty = (doc) => JSON.stringify(doc, null, 2);

// The protocol version is a single envelope-level label even when only one
// side's schema is upgraded. Pick the highest numeric version declared by
// either editor document (e.g. request stays 1.0 while response goes 2.0).
function versionRank(label) {
  const match = String(label ?? '').match(/(\d+)(?:\.(\d+))?(?:\.(\d+))?/);
  if (!match) return [-1, -1, -1];
  return [Number(match[1]), Number(match[2] ?? 0), Number(match[3] ?? 0)];
}
function pickProtocolVersion(reqVersion, resVersion, fallback) {
  const candidates = [reqVersion, resVersion].filter(Boolean);
  if (candidates.length === 0) return fallback;
  return candidates.map((v) => [v, versionRank(v)])
    .sort((a, b) => {
      for (let i = 0; i < 3; i += 1) {
        if (b[1][i] !== a[1][i]) return b[1][i] - a[1][i];
      }
      return 0;
    })[0][0];
}

const defaultSchemaState = () => ({
  version: DEFAULT_RESPONSE_SCHEMA_DOC.version,
  requestText: pretty(DEFAULT_REQUEST_SCHEMA_DOC),
  responseText: pretty(DEFAULT_RESPONSE_SCHEMA_DOC),
  history: [{ version: '1.0', at: Date.now(), note: '默认协议 v1.0（宽松负载 Schema）' }],
});

const persistedSchema = loadJSON(STORAGE_KEYS.schema, null);
const state = {
  role: loadJSON(STORAGE_KEYS.role, 'operator'),
  schema: persistedSchema && persistedSchema.requestText ? persistedSchema : defaultSchemaState(),
  goSamples: [],
  goRecords: [],
  customSamples: loadJSON(STORAGE_KEYS.customSamples, []),
  runs: loadJSON(STORAGE_KEYS.runs, []),
  confirmedId: loadJSON(STORAGE_KEYS.confirmed, null),
  filters: { verdict: 'all', scenario: 'all', keyword: '' },
  selectedRunId: null,
  actions: [],
  liveTimeouts: [],
  compatRows: [],
  busy: false,
};

function parseCurrentSchemas() {
  const req = parseSchemaText($('requestSchemaText').value, '请求 Schema');
  const res = parseSchemaText($('responseSchemaText').value, '响应 Schema');
  return { requestSchema: req.schema, responseSchema: res.schema, requestVersion: req.version, responseVersion: res.version };
}

let initialSchemas;
try {
  initialSchemas = parseSchemaText(state.schema.requestText, '请求 Schema');
  const resSchema = parseSchemaText(state.schema.responseText, '响应 Schema');
  initialSchemas = { requestSchema: initialSchemas.schema, responseSchema: resSchema.schema };
} catch {
  initialSchemas = { requestSchema: DEFAULT_REQUEST_SCHEMA_DOC.schema, responseSchema: DEFAULT_RESPONSE_SCHEMA_DOC.schema };
}

const guard = new ProtocolGuard({
  role: state.role,
  schemaVersion: state.schema.version,
  requestSchema: initialSchemas.requestSchema,
  responseSchema: initialSchemas.responseSchema,
});

const frame = $('benchFrame');
const sentEnvelopes = [];
const transport = {
  send(envelope) {
    sentEnvelopes.push(envelope);
    frame.contentWindow.postMessage(envelope, '*');
  },
  control(message) {
    frame.contentWindow.postMessage({ channel: CONTROL_CHANNEL, ...message }, '*');
  },
  emit(message) { this.control({ control: 'emit', message }); },
  setBehavior(mode, delayMs = 80) { this.control({ control: 'set-behavior', behavior: { mode, delayMs } }); },
  resetPeer() { this.control({ control: 'reset-counters' }); },
};

const harness = {
  guard,
  sentEnvelopes,
  send: (envelope) => transport.send(envelope),
  emit: (message) => transport.emit(message),
  setBehavior: (mode, delay) => transport.setBehavior(mode, delay),
  resetPeer: () => transport.resetPeer(),
  setRole(role) {
    state.role = role;
    $('roleSelect').value = role;
    guard.setRole(role);
    saveJSON(STORAGE_KEYS.role, role);
    updatePermissionHint();
  },
};

let activeRun = null;

function toast(message, kind = '') {
  const el = $('toast');
  el.textContent = message;
  el.className = `toast show ${kind === 'error' ? 'toast-error' : kind === 'ok' ? 'toast-ok' : ''}`;
  clearTimeout(toast._t);
  toast._t = setTimeout(() => { el.className = 'toast'; }, 3200);
}

function isRejectReason(reason) {
  return ['duplicate-response', 'expired-request', 'stale-response', 'unknown-request',
    'permission-denied', 'schema-violation', 'request-schema-invalid', 'bad-envelope'].includes(reason);
}

function toneForReason(reason) {
  if (reason === 'accepted') return 'accept';
  if (reason === 'timeout') return 'timeout';
  if (isRejectReason(reason)) return 'reject';
  return '';
}

guard.on('decision', (d) => {
  const at = d.at ?? Date.now();
  appendLogLine($('messageStream'), { at, direction: d.direction ?? 'sys', message: d.message ?? d.reason, tone: toneForReason(d.reason) });
  if (activeRun) {
    activeRun.timeline.push({ time: formatTime(at), text: d.message ?? d.reason, tone: toneForReason(d.reason) });
    if (d.requestId && !activeRun.requestIds.includes(d.requestId)) activeRun.requestIds.push(d.requestId);
  }
});

guard.on('action', (action) => {
  state.actions.push({ ...action, at: action.at ?? Date.now() });
  renderActions($('actionFeed'), state.actions);
});

guard.on('timeout', (event) => {
  state.liveTimeouts.push({ at: event.at, requestId: event.requestId, messageType: event.record.messageType, timeoutMs: event.record.timeoutMs });
  renderLiveTimeouts($('liveTimeoutBody'), state.liveTimeouts);
});

guard.on('resend', ({ oldRequestId, newRequestId }) => {
  toast(`超时重发已生成新请求：${newRequestId}（旧身份 ${oldRequestId} 保持过期）`, 'ok');
});

window.addEventListener('message', (event) => {
  if (event.source !== frame.contentWindow) return;
  const data = event.data;
  if (!data || typeof data !== 'object') return;
  if (data.channel === CONTROL_CHANNEL) {
    if (data.control === 'peer-ready' || data.control === 'peer-stats') {
      const s = data.stats ?? {};
      $('iframeStats').textContent =
        `iframe 插件状态：${data.behavior?.mode ?? 'normal'} 模式 · 已收 ${s.received ?? 0} · 自动回复 ${s.sent ?? 0} · 脚本发出 ${s.emitted ?? 0}` +
        (s.lastRequestId ? ` · 最近身份 ${s.lastRequestId}（${s.lastMessageType ?? ''}）` : '');
    }
    return;
  }
  if (data.channel === CHANNEL) guard.receive(data);
});
frame.addEventListener('load', () => transport.control({ control: 'ping-peer' }));
setInterval(() => transport.control({ control: 'ping-peer' }), 2000);

setInterval(() => {
  guard.tick();
  renderPending($('pendingBody'), guard, Date.now());
}, 200);

// ---------- view navigation ----------
function switchView(view) {
  document.querySelectorAll('.nav-item').forEach((btn) => btn.classList.toggle('active', btn.dataset.view === view));
  document.querySelectorAll('.view').forEach((section) => section.classList.toggle('active', section.dataset.view === view));
  if (view === 'results') renderResults();
  if (view === 'samples') runCompatibility();
}
document.querySelectorAll('.nav-item').forEach((btn) => {
  btn.addEventListener('click', () => switchView(btn.dataset.view));
});

// ---------- send form ----------
const PAYLOAD_EXAMPLES = {
  ping: { nonce: 'n-local-001' },
  'plugin.info': {},
  'rpc.echo': { text: '你好，本地插件' },
  'session.sync': { sessionId: 'sess-local', cursor: 7 },
  'plugin.admin.reset': { target: 'bench-plugin' },
};

function fillPayload() {
  const type = $('sendType').value;
  $('payloadInput').value = pretty(PAYLOAD_EXAMPLES[type] ?? {});
}

function updatePermissionHint() {
  const type = $('sendType').value;
  const auth = guard.authorize(type, state.role);
  $('permissionHint').innerHTML = auth.allowed
    ? `角色 <strong>${escapeHtml(ROLE_LABELS[state.role] ?? state.role)}</strong> 允许发起 <code>${escapeHtml(type)}</code>（要求 ${escapeHtml(auth.requiredRole)}）；判定在前端完成。`
    : `<span style="color:var(--bad)">角色 ${escapeHtml(state.role)} 无权发起 ${escapeHtml(type)}（需要 ${escapeHtml(auth.requiredRole)}），发送将被前端门禁拦截且不进入 iframe。</span>`;
}

function populateFormControls() {
  const typeSelect = $('sendType');
  for (const [type, label] of Object.entries(MESSAGE_TYPE_LABELS)) {
    const opt = document.createElement('option');
    opt.value = type;
    opt.textContent = `${label}（需 ${MESSAGE_PERMISSIONS[type] ?? 'operator'}）`;
    typeSelect.appendChild(opt);
  }
  typeSelect.value = 'rpc.echo';
  $('roleSelect').value = state.role;
  fillPayload();
  updatePermissionHint();
  typeSelect.addEventListener('change', () => { fillPayload(); updatePermissionHint(); });
  $('roleSelect').addEventListener('change', (e) => harness.setRole(e.target.value));
  $('btnFillPayload').addEventListener('click', fillPayload);

  $('btnSend').addEventListener('click', handleManualSend);
  $('btnSaveSample').addEventListener('click', saveCurrentAsSample);
  $('btnResetPeer').addEventListener('click', () => {
    transport.resetPeer();
    toast('已重置 iframe 插件计数与挂起定时器');
  });
  $('btnClearStream').addEventListener('click', () => { $('messageStream').innerHTML = ''; });
  $('btnClearActions').addEventListener('click', () => {
    state.actions = [];
    renderActions($('actionFeed'), state.actions);
  });
  $('btnClearLiveTimeouts').addEventListener('click', () => {
    state.liveTimeouts = [];
    renderLiveTimeouts($('liveTimeoutBody'), state.liveTimeouts);
  });
}

function readPayloadOrToast() {
  try {
    return { ok: true, value: JSON.parse($('payloadInput').value || '{}') };
  } catch (err) {
    toast(`payload 不是合法 JSON：${err.message}`, 'error');
    return { ok: false };
  }
}

function handleManualSend() {
  const parsed = readPayloadOrToast();
  if (!parsed.ok) return;
  const type = $('sendType').value;
  const timeoutMs = Math.max(100, Number($('timeoutMs').value) || 1500);
  // Manual sends target the normal simulated plugin: make sure a previous
  // scripted scenario (e.g. manual/hang mode) cannot swallow the reply.
  transport.setBehavior('normal', 80);
  const result = guard.send({ messageType: type, payload: parsed.value, timeoutMs });
  if (!result.ok) {
    toast(`前端门禁拒绝发送：${result.reason}`, 'error');
    return;
  }
  transport.send(result.envelope);
  toast(`已发送本地模拟请求 ${result.envelope.requestId}`, 'ok');
}

function saveCurrentAsSample() {
  const parsed = readPayloadOrToast();
  if (!parsed.ok) return;
  const type = $('sendType').value;
  const sample = {
    id: `custom-${Date.now().toString(36)}`,
    name: `自定义 ${type} 样例`,
    direction: 'request',
    messageType: type,
    capturedVersion: state.schema.version,
    payload: parsed.value,
    note: '用户在测试台保存的本地旧样例',
  };
  state.customSamples.push(sample);
  saveJSON(STORAGE_KEYS.customSamples, state.customSamples);
  runCompatibility();
  toast('已保存为旧样例，并加入当前 Schema 兼容性检查', 'ok');
}

// ---------- schema editor ----------
function initSchemaEditor() {
  $('requestSchemaText').value = state.schema.requestText;
  $('responseSchemaText').value = state.schema.responseText;
  renderSchemaHistory($('schemaHistory'), state.schema.history);
  $('btnApplySchema').addEventListener('click', () => applySchema('用户应用 Schema'));
  $('btnLoadDefaultSchema').addEventListener('click', () => {
    $('requestSchemaText').value = pretty(DEFAULT_REQUEST_SCHEMA_DOC);
    $('responseSchemaText').value = pretty(DEFAULT_RESPONSE_SCHEMA_DOC);
    applySchema('恢复默认协议 v1.0');
  });
  $('btnLoadStrictV2').addEventListener('click', () => {
    $('responseSchemaText').value = pretty(STRICT_RESPONSE_SCHEMA_DOC_V2);
    applySchema('协议升级演示：响应 Schema v2 收紧（必填 echo/code，禁止额外字段）');
  });
  $('btnRecheckCompat').addEventListener('click', () => { runCompatibility(); toast('已按当前 Schema 重新检查全部旧样例'); });
}

function applySchema(note) {
  let parsedReq;
  let parsedRes;
  try {
    parsedReq = parseSchemaText($('requestSchemaText').value, '请求 Schema');
    parsedRes = parseSchemaText($('responseSchemaText').value, '响应 Schema');
  } catch (err) {
    const status = $('schemaStatus');
    status.className = 'schema-status error';
    status.textContent = `Schema 应用失败：${err.message}`;
    toast(err.message, 'error');
    return false;
  }
  const version = pickProtocolVersion(parsedReq.version, parsedRes.version, `custom-${state.schema.history.length + 1}`);
  guard.setSchemas({ version, requestSchema: parsedReq.schema, responseSchema: parsedRes.schema });
  state.schema = {
    version,
    requestText: $('requestSchemaText').value,
    responseText: $('responseSchemaText').value,
    history: [...state.schema.history, { version, at: Date.now(), note }].slice(-30),
  };
  saveJSON(STORAGE_KEYS.schema, state.schema);
  renderSchemaHistory($('schemaHistory'), state.schema.history);
  const summary = runCompatibility();
  const status = $('schemaStatus');
  status.className = summary.incompatible > 0 ? 'schema-status error' : 'schema-status';
  status.textContent = `已应用协议版本 ${version}：${note}。兼容性检查 ${summary.compatible} 兼容 / ${summary.incompatible} 不兼容 / ${summary.unchecked} 未检查。`;
  toast(`Schema 已应用（${version}），旧样例兼容性结果已更新`, summary.incompatible > 0 ? '' : 'ok');
  return true;
}

// ---------- samples & compatibility ----------
function allSamples() {
  return [...state.goSamples, ...state.customSamples];
}

function runCompatibility() {
  const schemas = { requestSchema: guard.requestSchema, responseSchema: guard.responseSchema };
  state.compatRows = allSamples().map((sample) => ({ sample, compat: checkSampleCompatibility(sample, schemas) }));
  renderCompatibility($('compatBody'), state.compatRows);
  const summary = summarizeCompatibility(state.compatRows.map((r) => r.compat));
  $('compatSummary').innerHTML =
    `共 ${summary.total} 样例 · <span class="badge badge-ok">兼容 ${summary.compatible}</span> · ` +
    `<span class="badge badge-bad">不兼容 ${summary.incompatible}</span>`;
  return summary;
}

$('compatBody').addEventListener('click', (event) => {
  const btn = event.target.closest('[data-load-sample]');
  if (!btn) return;
  const sample = allSamples().find((s) => s.id === btn.dataset.loadSample);
  if (!sample) return;
  if (MESSAGE_TYPE_LABELS[sample.messageType]) {
    $('sendType').value = sample.messageType;
    updatePermissionHint();
  }
  $('payloadInput').value = pretty(sample.payload ?? {});
  switchView('bench');
  toast(`已载入样例「${sample.name}」到发送器`);
});

// ---------- Go data service ----------
function setServiceState(kind, text) {
  const pill = $('serviceStatus');
  pill.className = `service-pill service-${kind}`;
  pill.textContent = text;
}

async function loadGoData() {
  setServiceState('unknown', 'Go 数据服务连接中…');
  try {
    const [samplesRes, recordsRes] = await Promise.all([
      fetch('/api/protocol/samples', { cache: 'no-store' }),
      fetch('/api/protocol/timeout-records', { cache: 'no-store' }),
    ]);
    if (!samplesRes.ok || !recordsRes.ok) throw new Error('HTTP ' + samplesRes.status);
    const samplesBody = await samplesRes.json();
    const recordsBody = await recordsRes.json();
    state.goSamples = samplesBody.samples ?? [];
    state.goRecords = recordsBody.records ?? [];
    setServiceState('ok', `Go 数据服务在线 · 样例 ${state.goSamples.length} · 超时记录 ${state.goRecords.length}`);
  } catch {
    state.goSamples = FALLBACK_SAMPLES;
    state.goRecords = FALLBACK_TIMEOUT_RECORDS;
    setServiceState('bad', 'Go 服务未连接 · 使用内置兜底样例（请在仓库根目录运行 go run .）');
  }
  renderSamples($('samplesBody'), state.goSamples, 'GET /api/protocol/samples · Go 只读数据');
  renderGoTimeouts($('goTimeoutBody'), state.goRecords);
  runCompatibility();
}

// ---------- scenarios ----------
function buildScenarioButtons() {
  const wrap = $('scenarioButtons');
  wrap.innerHTML = SCENARIOS.map((s) =>
    `<button class="btn" data-scenario-id="${escapeHtml(s.id)}">${escapeHtml(s.title)}<small>${escapeHtml(s.summary)}</small></button>`).join('');
  wrap.addEventListener('click', (event) => {
    const btn = event.target.closest('[data-scenario-id]');
    if (btn) void startScenario(btn.dataset.scenarioId);
  });
  const filterSelect = $('filterScenario');
  for (const s of SCENARIOS) {
    const opt = document.createElement('option');
    opt.value = s.id;
    opt.textContent = s.title;
    filterSelect.appendChild(opt);
  }
}

function setScenarioBusy(busy, label) {
  state.busy = busy;
  $('btnRunAll').disabled = busy;
  document.querySelectorAll('[data-scenario-id]').forEach((b) => { b.disabled = busy; });
  if (label) $('scenarioStatus').textContent = label;
}

function persistRuns() {
  state.runs = state.runs.slice(0, 60);
  saveJSON(STORAGE_KEYS.runs, state.runs);
}

async function startScenario(scenarioId) {
  if (state.busy) { toast('已有场景正在执行，请等待完成'); return; }
  const scenario = SCENARIOS.find((s) => s.id === scenarioId);
  if (!scenario) return;
  const run = createRun(scenario);
  state.runs.unshift(run);
  state.selectedRunId = run.id;
  activeRun = run;
  persistRuns();
  renderResults();
  setScenarioBusy(true, `运行中：${scenario.title}…`);
  try {
    const result = await executeScenario(scenarioId, harness);
    run.checks = result.checks;
    run.status = run.checks.every((c) => c.ok) ? 'pass' : 'fail';
    run.finishedAt = Date.now();
    run.summary = `${run.status === 'pass' ? '全部检查通过' : '存在未通过检查'}（${run.checks.filter((c) => c.ok).length}/${run.checks.length}）`;
    toast(`场景「${scenario.title}」${run.status === 'pass' ? '通过' : '未通过'}`, run.status === 'pass' ? 'ok' : 'error');
  } catch (err) {
    run.checks = [{ name: '场景执行异常', ok: false, detail: err?.message ?? String(err) }];
    run.status = 'fail';
    run.finishedAt = Date.now();
    run.summary = '场景执行抛出异常';
    toast(`场景异常：${err?.message ?? err}`, 'error');
  } finally {
    activeRun = null;
    setScenarioBusy(false, `最近完成：${scenario.title} → ${run.status === 'pass' ? '通过' : '未通过'}（可在「测试结论与过滤」确认）`);
    persistRuns();
    renderResults();
  }
}

$('btnRunAll').addEventListener('click', async () => {
  if (state.busy) return;
  for (const scenario of SCENARIOS) {
    await startScenario(scenario.id);
    await sleep(350);
  }
  transport.setBehavior('normal', 80);
  $('scenarioStatus').textContent = '全部场景执行完毕；请到「测试结论与过滤」查看并确认最近结论。';
  switchView('results');
});

// ---------- results / filters / confirmation ----------
function renderResults() {
  renderConclusionHero($('conclusionHero'), state.runs, state.confirmedId);
  const visible = renderRunsList($('runsList'), state.runs, state.filters, state.selectedRunId, state.confirmedId);
  const f = state.filters;
  const filterParts = [
    `结论=${f.verdict === 'all' ? '全部' : f.verdict === 'pass' ? '通过' : '未通过'}`,
    `场景=${f.scenario === 'all' ? '全部操作' : SCENARIOS.find((s) => s.id === f.scenario)?.title ?? f.scenario}`,
    `关键词=${f.keyword.trim() || '无'}`,
  ];
  $('filterStateText').textContent = `当前过滤：${filterParts.join(' · ')} —— 列表显示 ${visible.length} / ${state.runs.length} 条；顶部当前结论不受过滤影响，始终以最近确认者为准。`;
}

$('filterVerdict').addEventListener('change', (e) => { state.filters.verdict = e.target.value; renderResults(); });
$('filterScenario').addEventListener('change', (e) => { state.filters.scenario = e.target.value; renderResults(); });
$('filterKeyword').addEventListener('input', (e) => { state.filters.keyword = e.target.value; renderResults(); });

$('btnResetFilters').addEventListener('click', () => {
  state.filters = { verdict: 'all', scenario: 'all', keyword: '' };
  $('filterVerdict').value = 'all';
  $('filterScenario').value = 'all';
  $('filterKeyword').value = '';
  renderResults();
  toast('过滤已重置，恢复完整视图；当前结论仍以最近确认的结论为准', 'ok');
});

function confirmRun(runId) {
  const run = state.runs.find((r) => r.id === runId);
  if (!run) return;
  if (run.status === 'running') { toast('该结论仍在运行中，完成后才能确认', 'error'); return; }
  run.confirmedAt = Date.now();
  state.confirmedId = run.id;
  saveJSON(STORAGE_KEYS.confirmed, run.id);
  persistRuns();
  renderResults();
  toast('已确认：当前视图以该插件消息协议测试结论为准', 'ok');
}

$('conclusionHero').addEventListener('click', (event) => {
  const btn = event.target.closest('[data-hero-action]');
  if (!btn) return;
  if (btn.dataset.heroAction === 'confirm') confirmRun(btn.dataset.runId);
  if (btn.dataset.heroAction === 'go-bench') switchView('bench');
});

$('runsList').addEventListener('click', (event) => {
  const actionBtn = event.target.closest('[data-run-action]');
  if (actionBtn) {
    if (actionBtn.dataset.runAction === 'confirm') confirmRun(actionBtn.dataset.runId);
    if (actionBtn.dataset.runAction === 'locate') {
      const id = actionBtn.dataset.runId;
      state.selectedRunId = id;
      renderResults();
      const card = $('runsList').querySelector(`[data-run-card="${CSS.escape(id)}"]`);
      if (card) {
        card.scrollIntoView({ behavior: 'smooth', block: 'center' });
        const details = card.querySelector('details');
        if (details) details.open = true;
      }
    }
    return;
  }
  const card = event.target.closest('[data-run-card]');
  if (card) {
    state.selectedRunId = card.dataset.runCard;
    // Toggle selection styles in place so an open <details> timeline is
    // not rebuilt/closed by a full list re-render.
    $('runsList').querySelectorAll('[data-run-card]').forEach((el) => {
      el.classList.toggle('selected', el.dataset.runCard === state.selectedRunId);
    });
  }
});

$('pendingBody').addEventListener('click', (event) => {
  const btn = event.target.closest('[data-resend]');
  if (!btn) return;
  const oldId = btn.dataset.resend;
  const result = guard.resend(oldId);
  if (!result.ok) { toast(`重发失败：${result.reason}`, 'error'); return; }
  transport.send(result.envelope);
});

// ---------- boot ----------
populateFormControls();
initSchemaEditor();
buildScenarioButtons();
renderResults();
renderPending($('pendingBody'), guard, Date.now());
renderActions($('actionFeed'), state.actions);
renderLiveTimeouts($('liveTimeoutBody'), state.liveTimeouts);
void loadGoData();
toast('测试台已就绪：所有消息均在本地沙箱模拟环境内流转');
