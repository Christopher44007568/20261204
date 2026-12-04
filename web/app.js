'use strict';

const CAPS = ['clipboard', 'download', 'storage', 'message'];
const CAP_LABEL = { clipboard: '剪贴板', download: '下载', storage: '存储', message: '消息' };
const SOURCE_LABEL = {
  default: '默认', inherited: '继承', explicit: '显式覆盖', undeclared: '未声明',
};
const KIND_LABEL = {
  inherited_grant: '继承授权',
  imported_grant: '导入来源',
  runtime_incident: '运行异常',
};
const FAULT_LABEL = {
  ok: '正常调用',
  timeout_once: '首次超时 → 重放成功',
  timeout_always: '持续超时（重放后仍失败）',
  error: '插件异常',
};

const state = {
  matrix: null,
  cells: new Map(),
  plugins: [],
  selectedPlugin: 'exporter',
  selectedCap: 'download',
  selectedReview: null,
  reviewFilter: 'open',
  reviews: [],
  tab: 'matrix',
  flashKey: null,
  flashTimer: null,
  bc: null,
  frameReady: false,
  callLog: [],
  msgLog: [],
};

const $ = (sel) => document.querySelector(sel);
const $$ = (sel) => Array.from(document.querySelectorAll(sel));

function esc(v) {
  return String(v ?? '').replace(/[&<>"']/g, (ch) => ({
    '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;',
  })[ch]);
}

async function api(path, options = {}) {
  const opts = { headers: {}, ...options };
  if (opts.body && typeof opts.body !== 'string') {
    opts.headers['Content-Type'] = 'application/json';
    opts.body = JSON.stringify(opts.body);
  }
  const res = await fetch(path, opts);
  const text = await res.text();
  let data = null;
  try { data = text ? JSON.parse(text) : null; } catch { data = { raw: text }; }
  if (!res.ok) {
    const reason = data?.error || data?.reason || `HTTP ${res.status}`;
    const err = new Error(reason);
    err.status = res.status;
    err.data = data;
    throw err;
  }
  return data;
}

function toast(message, type = 'info', timeout = 3600) {
  const host = $('#toastHost');
  const el = document.createElement('div');
  el.className = `toast ${type}`;
  el.textContent = message;
  host.appendChild(el);
  setTimeout(() => {
    el.style.opacity = '0';
    el.style.transition = 'opacity .25s';
    setTimeout(() => el.remove(), 280);
  }, timeout);
}

// ---------- hash routing: every matrix cell / review item has a stable locator
function parseHash() {
  const h = location.hash.replace(/^#\/?/, '');
  const parts = h.split('/').filter(Boolean);
  if (parts[0] === 'matrix' && parts.length >= 3) {
    return { tab: 'matrix', plugin: parts[1], cap: parts[2] };
  }
  if (parts[0] === 'review' && parts.length >= 2) {
    return { tab: 'reviews', review: decodeURIComponent(parts[1]) };
  }
  if (parts[0] === 'reviews') return { tab: 'reviews' };
  return { tab: 'matrix' };
}

function goHash(hash) {
  if (location.hash === hash) {
    applyRoute();
  } else {
    location.hash = hash;
  }
}

async function applyRoute() {
  const route = parseHash();
  switchTab(route.tab, { silent: true });
  if (route.plugin && route.cap) {
    selectCell(route.plugin, route.cap, { flash: true, writeHash: false });
    return;
  }
  if (route.tab === 'reviews') {
    try { await loadReviews(); } catch (err) { toast(`未处理项加载失败：${err.message}`, 'error'); }
  }
  if (route.review) {
    state.selectedReview = route.review;
    renderReviews();
    renderReviewDetail();
  }
}

window.addEventListener('hashchange', () => { applyRoute(); });

function switchTab(name, { silent = false } = {}) {
  state.tab = name;
  $$('.tab').forEach((b) => b.classList.toggle('active', b.dataset.tab === name));
  $$('.tab-panel').forEach((p) => p.classList.toggle('active', p.id === `tab-${name}`));
  if (!silent && name === 'reviews') {
    loadReviews().catch((err) => toast(`未处理项加载失败：${err.message}`, 'error', 6000));
  }
  if (name === 'runtime') {
    sendFrameInit();
  }
}

// ---------- data loading
async function loadMatrix() {
  const data = await api('/api/matrix');
  state.matrix = data;
  state.plugins = data.plugins;
  state.cells = new Map(data.cells.map((c) => [`${c.pluginId}:${c.capability}`, c]));
  $('#revBadge').textContent = `rev ${data.revision}`;
  $('#reviewCount').textContent = data.openReviewItems;
  $('#reviewCount').classList.toggle('zero', data.openReviewItems === 0);
  renderRail();
  renderHostStrip();
  renderMatrix();
  renderDetail();
  pushSyncToFrame();
  return data;
}

async function loadReviews() {
  const data = await api('/api/review-items?status=all');
  state.reviews = data.items;
  const open = state.reviews.filter((r) => r.status === 'open').length;
  $('#reviewCount').textContent = open;
  $('#reviewCount').classList.toggle('zero', open === 0);
  renderReviews();
  renderReviewDetail();
}

async function refreshFromServer() {
  try {
    const st = await api('/api/state');
    $('#connStatus').classList.add('ok');
    $('#connStatus').classList.remove('bad');
    $('#connText').textContent = '本地 API 已连接';
    if (!state.matrix || st.revision !== state.matrix.revision) {
      await loadMatrix();
      if (state.tab === 'reviews') await loadReviews();
    } else {
      $('#reviewCount').textContent = st.openReviewItems;
      $('#reviewCount').classList.toggle('zero', st.openReviewItems === 0);
    }
  } catch (err) {
    $('#connStatus').classList.add('bad');
    $('#connStatus').classList.remove('ok');
    $('#connText').textContent = 'API 不可用';
  }
}

// Cross-entry sync: other tabs/widgets notify via BroadcastChannel; polling
// covers environments without BroadcastChannel.
function setupSync() {
  setInterval(refreshFromServer, 2000);
  window.addEventListener('focus', refreshFromServer);
  if ('BroadcastChannel' in window) {
    state.bc = new BroadcastChannel('perm-matrix-sync');
    state.bc.onmessage = (ev) => {
      if (ev.data?.type === 'changed') refreshFromServer();
    };
  }
}

function notifyOtherEntries() {
  if (state.bc) state.bc.postMessage({ type: 'changed', at: Date.now() });
}

function cellOf(pid, cap) {
  return state.cells.get(`${pid}:${cap}`) || null;
}

function sourceTag(src) {
  return `<span class="src-tag ${esc(src)}">${esc(SOURCE_LABEL[src] || src)}</span>`;
}

function statePill(cell) {
  if (!cell.declared) return `<span class="state-pill undeclared">● 不放行</span>`;
  return cell.effective === 'allow'
    ? `<span class="state-pill allow">● 允许</span>`
    : `<span class="state-pill deny">● 拒绝</span>`;
}

function entryDot(cell) {
  if (!cell.declared) return `<span class="entry-dot lock"></span>入口未声明`;
  if (cell.effective === 'allow') return `<span class="entry-dot live"></span>入口可用`;
  return `<span class="entry-dot dead"></span>入口已失效`;
}

function renderHostStrip() {
  const host = state.matrix?.host;
  if (!host) return;
  $('#hostStrip').innerHTML =
    `<span>宿主 <b>${esc(host.name)}</b> 自身具备：</span>` +
    host.capabilities.map((c) => `<span class="host-cap">${esc(CAP_LABEL[c] || c)} · ${esc(c)}</span>`).join('') +
    `<span style="margin-left:auto;color:var(--explicit)">宿主能力不会自动放行插件未声明的能力</span>`;
}

function renderRail() {
  const rail = $('#pluginRail');
  rail.innerHTML = state.plugins.map((p) => {
    const active = p.id === state.selectedPlugin ? 'active' : '';
    const declaredChips = p.declared
      .map((c) => `<span class="cap-chip">${esc(CAP_LABEL[c] || c)}</span>`).join('');
    return `
      <button class="plugin-card ${active}" data-plugin="${esc(p.id)}" type="button">
        <div class="p-name">${esc(p.name)} <span style="color:var(--muted);font-weight:500">v${esc(p.version)}</span></div>
        <div class="p-meta">${esc(p.id)} · ${esc(p.buildId)}</div>
        <div class="p-desc">${esc(p.description)}</div>
        <div class="cap-chips">${declaredChips || '<span class="cap-chip">无声明</span>'}</div>
        <div class="p-actions">
          <span class="btn sm" data-open-entry="${esc(p.id)}">打开 iframe 入口</span>
          <span class="btn sm danger" data-rebuild="${esc(p.id)}">重建</span>
        </div>
      </button>`;
  }).join('');
}

function renderMatrix() {
  const body = $('#matrixBody');
  body.innerHTML = state.plugins.map((p) => {
    const rowSelected = p.id === state.selectedPlugin ? 'row-selected' : '';
    const tds = CAPS.map((cap) => renderCell(p.id, cap)).join('');
    const profile = p.profile
      ? `<div class="pc-profile">继承策略：${esc(p.profile)}</div>`
      : `<div class="pc-profile" style="color:var(--muted)">无继承策略组</div>`;
    return `
      <tr class="${rowSelected}" data-row="${esc(p.id)}">
        <td class="plugin-cell">
          <div class="pc-name" data-select-plugin="${esc(p.id)}">${esc(p.name)}</div>
          <div class="pc-build">${esc(p.buildId)} · gen${p.generation}</div>
          ${profile}
        </td>
        ${tds}
      </tr>`;
  }).join('');

  if (state.flashKey) {
    const [pid, cap] = state.flashKey.split(':');
    const el = document.querySelector(`.cell[data-cell="${pid}:${cap}"]`);
    if (el) {
      el.classList.add('flash-target');
      el.scrollIntoView({ behavior: 'smooth', block: 'center' });
      clearTimeout(state.flashTimer);
      state.flashTimer = setTimeout(() => {
        el.classList.remove('flash-target');
        state.flashKey = null;
      }, 1800);
    }
  }
}

function renderCell(pid, cap) {
  const cell = cellOf(pid, cap);
  if (!cell) return '<td></td>';
  const key = `${pid}:${cap}`;
  const selected = state.selectedPlugin === pid && state.selectedCap === cap ? 'selected' : '';
  const locked = !cell.declared ? 'locked' : '';
  let controls = '';
  if (!cell.declared) {
    controls = `<div class="cell-controls"><span class="btn sm" disabled style="flex:1;justify-content:center">清单未声明，不可配置</span></div>`;
  } else {
    const ovDecision = cell.override?.decision || '';
    controls = `
      <div class="cell-controls">
        <div class="seg">
          <button type="button" data-act="allow" data-cell="${key}" class="${ovDecision === 'allow' ? 'on-allow' : ''}" title="写入显式允许覆盖">允许</button>
          <button type="button" data-act="revoke" data-cell="${key}" class="${ovDecision === 'deny' ? 'on-deny' : ''}" title="撤回权限，入口立即失效">撤回</button>
        </div>
        ${cell.override ? `<button type="button" class="cell-clear" data-act="clear" data-cell="${key}" title="清除显式覆盖，回到继承/默认">×</button>` : ''}
      </div>`;
  }
  return `
    <td>
      <div class="cell ${selected} ${locked}" data-cell="${key}" role="button" tabindex="0"
           aria-label="${esc(cell.pluginName)} ${esc(cell.capabilityLabel)} 矩阵单元格">
        <div class="cell-top">${statePill(cell)}${sourceTag(cell.source)}</div>
        <div class="cell-ref" title="${esc(cell.sourceRef)}">${esc(cell.sourceRef)}</div>
        <div class="cell-entry-state">${entryDot(cell)}</div>
        ${controls}
      </div>
    </td>`;
}

function layerRow(title, decision, ref, winner, extra = '') {
  if (!decision) {
    return `<div class="layer"><div class="layer-head"><span>${title}</span><span style="color:var(--muted);font-size:11.5px">无规则</span></div>${extra}</div>`;
  }
  const cls = decision === 'allow' ? 'allow' : 'deny';
  return `
    <div class="layer ${winner ? 'winner' : ''}">
      <div class="layer-head">
        <span>${title} ${winner ? '<span class="src-tag explicit" style="margin-left:4px">生效中</span>' : ''}</span>
        <span class="l-decision ${cls}">${decision === 'allow' ? '允许' : '拒绝'}</span>
      </div>
      <div class="layer-ref">${esc(ref)}</div>
      ${extra}
    </div>`;
}

function renderDetail() {
  const panel = $('#detailPanel');
  const cell = cellOf(state.selectedPlugin, state.selectedCap);
  if (!cell) {
    panel.innerHTML = `<div class="detail-empty">从矩阵选择一个单元格，<br/>查看默认 / 继承 / 显式覆盖三层来源，<br/>并对权限调用做超时重放演练。</div>`;
    return;
  }
  const ov = cell.override;
  const layers = [
    layerRow('① 系统默认', cell.layers.default.decision, cell.layers.default.sourceRef, cell.source === 'default'),
    cell.layers.inherited
      ? layerRow('② 继承（策略组/宿主）', cell.layers.inherited.decision, cell.layers.inherited.sourceRef, cell.source === 'inherited',
          `<div class="layer-ref">策略组：${esc(cell.layers.inherited.profile || '')}</div>`)
      : layerRow('② 继承（策略组/宿主）', '', '', false, `<div class="layer-ref">该插件未绑定继承策略，且策略未定义此能力</div>`),
    ov
      ? layerRow('③ 显式覆盖', ov.decision, `${ov.origin}${ov.batchId ? ' · ' + ov.batchId : ''}`, cell.source === 'explicit',
          `<div class="layer-ref">更新于 ${new Date(ov.updatedAt).toLocaleString('zh-CN')}${ov.reason ? ' · ' + esc(ov.reason) : ''}</div>`)
      : layerRow('③ 显式覆盖', '', '', false, `<div class="layer-ref">无用户/导入显式规则</div>`),
  ].join('');

  const canConfigure = cell.declared;
  panel.innerHTML = `
    <h3>${esc(cell.pluginName)} · ${esc(cell.capabilityLabel)}</h3>
    <div class="d-sub">${esc(cell.pluginId)} · ${esc(cell.buildId)}</div>
    <div class="d-verdict">${statePill(cell)}${sourceTag(cell.source)}</div>
    <div class="d-reason">${esc(cell.reason || '—')}</div>
    <div class="layer-cascade">${layers}</div>
    <div class="d-actions">
      <button class="btn primary sm" type="button" data-detail-act="allow" ${canConfigure ? '' : 'disabled'}>显式允许</button>
      <button class="btn danger sm" type="button" data-detail-act="revoke" ${canConfigure ? '' : 'disabled'}>撤回权限</button>
      <button class="btn sm" type="button" data-detail-act="clear" ${ov ? '' : 'disabled'}>清除覆盖</button>
      <button class="btn sm" type="button" data-detail-act="locate-hash">复制定位链接</button>
    </div>
    <div class="invoke-box">
      <h4>本地 API 调用演练（超时重放一次）</h4>
      <div class="field">
        <label for="faultSelect">故障场景</label>
        <select id="faultSelect">
          ${Object.entries(FAULT_LABEL).map(([v, l]) => `<option value="${v}">${esc(l)}</option>`).join('')}
        </select>
      </div>
      <button class="btn primary" id="invokeBtn" type="button" style="width:100%;justify-content:center">
        调用 ${esc(cell.capabilityLabel)} 能力
      </button>
      <div id="invokeResult" class="invoke-result" style="display:none"></div>
    </div>`;
  $('#invokeBtn').addEventListener('click', () => runDetailInvoke(cell));
  panel.querySelectorAll('[data-detail-act]').forEach((btn) => {
    btn.addEventListener('click', () => detailAction(btn.dataset.detailAct, cell));
  });
}

function selectCell(pid, cap, { flash = false, writeHash = true } = {}) {
  state.selectedPlugin = pid;
  if (cap && CAPS.includes(cap)) state.selectedCap = cap;
  if (flash) state.flashKey = `${pid}:${state.selectedCap}`;
  if (writeHash) {
    const hash = `#/matrix/${pid}/${state.selectedCap}`;
    if (location.hash !== hash) history.replaceState(null, '', hash);
  }
  if (state.tab !== 'matrix') switchTab('matrix');
  renderRail();
  renderMatrix();
  renderDetail();
  sendFrameInit();
}

// ---------- permission actions
async function applyDecision(pid, cap, decision) {
  const url = `/api/plugins/${encodeURIComponent(pid)}/permissions/${cap}`;
  const data = await api(url, { method: 'PUT', body: { decision } });
  await afterMutation(`已${decision === 'allow' ? '显式允许' : '撤回（显式拒绝）'} ${CAP_LABEL[cap]}：${data.cell.sourceLabel} → ${data.cell.effective === 'allow' ? '允许' : '拒绝'}`);
}

async function revokePermission(pid, cap) {
  const data = await api(`/api/plugins/${encodeURIComponent(pid)}/permissions/${cap}/revoke`, { method: 'POST' });
  await afterMutation(`已撤回「${CAP_LABEL[cap]}」，插件对应入口立即失效`);
  return data;
}

async function clearOverride(pid, cap) {
  await api(`/api/plugins/${encodeURIComponent(pid)}/permissions/${cap}`, { method: 'DELETE' });
  await afterMutation('已清除显式覆盖，单元格回到继承/默认来源');
}

async function afterMutation(message) {
  await loadMatrix();
  await loadReviews();
  notifyOtherEntries();
  toast(message, 'success');
}

async function rebuildPlugin(pid) {
  const p = state.plugins.find((x) => x.id === pid);
  const ok = window.confirm(
    `重建插件「${p?.name || pid}」将生成全新权限身份（build）。\n旧构建的显式授权不会被继承，仅归档保留。是否继续？`,
  );
  if (!ok) return;
  try {
    const data = await api(`/api/plugins/${encodeURIComponent(pid)}/rebuild`, { method: 'POST' });
    await loadMatrix();
    notifyOtherEntries();
    toast(`重建完成：新构建 ${data.plugin.buildId}，归档旧授权 ${data.archivedOverrides} 条（不继承）`, 'warn', 5200);
    if (state.selectedPlugin === pid) sendFrameInit();
  } catch (err) {
    toast(`重建失败：${err.message}`, 'error');
  }
}

function detailAction(act, cell) {
  if (act === 'allow') applyDecision(cell.pluginId, cell.capability, 'allow').catch((e) => toast(e.message, 'error'));
  if (act === 'revoke') revokePermission(cell.pluginId, cell.capability).catch((e) => toast(e.message, 'error'));
  if (act === 'clear') clearOverride(cell.pluginId, cell.capability).catch((e) => toast(e.message, 'error'));
  if (act === 'locate-hash') {
    const url = `${location.origin}${location.pathname}#/matrix/${cell.pluginId}/${cell.capability}`;
    navigator.clipboard?.writeText(url).then(
      () => toast('定位链接已复制，可在任意入口打开并重新定位该单元格', 'success'),
      () => toast(url, 'info', 6000),
    );
  }
}

// ---------- export / import
async function exportConfig() {
  try {
    const res = await fetch('/api/config/export');
    if (!res.ok) throw new Error(`导出失败 HTTP ${res.status}`);
    const blob = await res.blob();
    const stamp = new Date().toISOString().replace(/[:.]/g, '').slice(0, 15);
    const a = document.createElement('a');
    a.href = URL.createObjectURL(blob);
    a.download = `plugin-permissions-${stamp}.json`;
    document.body.appendChild(a);
    a.click();
    a.remove();
    setTimeout(() => URL.revokeObjectURL(a.href), 4000);
    toast('权限配置已导出（包含默认/继承/显式来源分层与评审项）', 'success', 4600);
  } catch (err) {
    toast(err.message, 'error');
  }
}

async function importConfig(file) {
  try {
    const text = await file.text();
    const data = await api('/api/config/import', { method: 'POST', body: text });
    await loadMatrix();
    await loadReviews();
    notifyOtherEntries();
    showImportReport(data.report);
    toast(`导入完成：恢复显式规则 ${data.report.overridesSaved} 条，来源已保留`, 'success', 5000);
  } catch (err) {
    toast(`导入失败：${err.message}`, 'error', 6000);
  } finally {
    $('#importFile').value = '';
  }
}

function showImportReport(r) {
  const sourceChips = Object.entries(r.preservedSources || {})
    .map(([src, n]) => `<span class="src-tag ${esc(src)}">${esc(SOURCE_LABEL[src] || src)} × ${n}</span>`)
    .join('');
  $('#reportBody').innerHTML = `
    <p>导入批次 <code>${esc(r.batchId)}</code> 已写入本地 API。配置中的策略分层与显式规则均按原来源恢复。</p>
    <div class="report-grid">
      <div class="report-stat"><b>${r.pluginsMatched}</b><span>匹配当前插件</span></div>
      <div class="report-stat"><b>${r.pluginsCreated}</b><span>新注册插件</span></div>
      <div class="report-stat"><b>${r.overridesSaved}</b><span>恢复显式覆盖</span></div>
      <div class="report-stat"><b>${r.reviewItemsOpened}</b><span>新增待复核项</span></div>
    </div>
    <h3 style="font-size:13px;margin:14px 0 6px">导入后矩阵来源分布（来源保留）</h3>
    <div class="report-sources">${sourceChips}</div>
    ${r.warnings?.length ? `<ul class="warn-list">${r.warnings.map((w) => `<li>${esc(w)}</li>`).join('')}</ul>` : '<p style="color:var(--allow)">无告警：未声明能力未被自动放行。</p>'}
    <div style="margin-top:16px;text-align:right"><button class="btn primary" id="reportOk" type="button">查看矩阵</button></div>`;
  $('#reportModal').classList.remove('hidden');
  $('#reportOk').addEventListener('click', () => {
    $('#reportModal').classList.add('hidden');
    switchTab('matrix');
  });
}

// ---------- invoke rehearsal (detail panel)
async function runDetailInvoke(cell) {
  const btn = $('#invokeBtn');
  const out = $('#invokeResult');
  const fault = $('#faultSelect').value;
  btn.disabled = true;
  btn.innerHTML = '<span class="spin"></span> 调用中…';
  out.style.display = 'block';
  out.className = 'invoke-result';
  out.textContent = '请求已发送至 Go 本地 API（超时 120ms/次，超时将重放一次）…';
  const started = performance.now();
  try {
    const resp = await api(`/api/plugins/${encodeURIComponent(cell.pluginId)}/capabilities/${cell.capability}/invoke`, {
      method: 'POST',
      body: { fault },
    });
    renderInvokeResult(out, resp);
    addCallLog({
      pid: cell.pluginId, cap: cell.capability, fault, resp,
      at: new Date(), via: '矩阵演练',
    });
    await loadReviews();
    if (!resp.ok) await loadMatrix();
  } catch (err) {
    const resp = err.data || { error: { code: 'network', reason: err.message } };
    renderInvokeResult(out, resp);
    addCallLog({ pid: cell.pluginId, cap: cell.capability, fault, resp, at: new Date(), via: '矩阵演练' });
    await loadReviews();
  } finally {
    btn.disabled = false;
    btn.textContent = `调用 ${CAP_LABEL[cell.capability]} 能力`;
    console.debug('invoke elapsed ms', Math.round(performance.now() - started));
  }
}

function renderInvokeResult(out, resp) {
  if (resp.ok) {
    out.className = 'invoke-result ok';
    out.innerHTML = `
      <div class="kv">
        <b>结果</b><span>成功（来源：${esc(SOURCE_LABEL[resp.source] || resp.source)}）</span>
        <b>尝试次数</b><span>${resp.attempts}${resp.replayed ? '（已重放一次）' : ''}</span>
        <b>耗时</b><span>${resp.durationMs} ms</span>
        <b>返回</b><span>${esc(JSON.stringify(resp.result, null, 0))}</span>
      </div>`;
  } else {
    const e = resp.error || resp;
    out.className = 'invoke-result err';
    out.innerHTML = `
      <div class="kv">
        <b>错误码</b><span>${esc(e.code || 'unknown')}</span>
        <b>原因</b><span>${esc(e.reason || '未知异常')}</span>
        ${e.lastError ? `<b>底层错误</b><span>${esc(e.lastError)}</span>` : ''}
        <b>尝试次数</b><span>${e.attempts ?? 0}（策略：${esc(e.replayPolicy || '—')}）</span>
        ${e.source ? `<b>权限来源</b><span>${esc(SOURCE_LABEL[e.source] || e.source)} · ${esc(e.sourceRef || '')}</span>` : ''}
      </div>`;
  }
}

function addCallLog(entry) {
  state.callLog.unshift(entry);
  state.callLog = state.callLog.slice(0, 30);
  renderCallLog();
}

function renderCallLog() {
  const box = $('#callLog');
  if (!state.callLog.length) {
    box.innerHTML = '<div class="log-empty">暂无调用</div>';
    return;
  }
  box.innerHTML = state.callLog.map((e) => {
    const ok = e.resp?.ok;
    const err = e.resp?.error;
    const time = e.at.toLocaleTimeString('zh-CN', { hour12: false });
    const meta = ok
      ? `attempts=${e.resp.attempts}${e.resp.replayed ? ' · replayed' : ''} · ${e.resp.durationMs}ms · ${FAULT_LABEL[e.fault] || e.fault}`
      : `code=${esc(err?.code || '?')} · attempts=${err?.attempts ?? '?'} · ${esc(FAULT_LABEL[e.fault] || e.fault)}<br/>${esc(err?.reason || '')}`;
    return `<div class="log-entry ${ok ? 'ok' : 'err'}">
      <div class="log-title"><span class="log-time">${time}</span>${esc(e.pid)}/${esc(e.cap)} · ${esc(e.via)}</div>
      <div class="log-meta">${meta}</div>
    </div>`;
  }).join('');
}

function addMsgLog(entry) {
  state.msgLog.unshift(entry);
  state.msgLog = state.msgLog.slice(0, 30);
  const box = $('#msgLog');
  box.innerHTML = state.msgLog.map((e) => `
    <div class="log-entry ok">
      <div class="log-title"><span class="log-time">${e.at.toLocaleTimeString('zh-CN', { hour12: false })}</span>${esc(e.plugin)} → 宿主消息</div>
      <div class="log-meta">${esc(JSON.stringify(e.data || {}))}</div>
    </div>`).join('');
}

// ---------- review queue (parallel entries, relocatable items)
function filteredReviews() {
  if (state.reviewFilter === 'all') return state.reviews;
  return state.reviews.filter((r) => r.status === 'open');
}

function renderReviews() {
  const list = $('#reviewList');
  const items = filteredReviews();
  if (!items.length) {
    list.innerHTML = `<div class="review-item" style="cursor:default;text-align:center;color:var(--muted)">没有${state.reviewFilter === 'open' ? '待处理' : ''}权限项</div>`;
    return;
  }
  list.innerHTML = items.map((r) => {
    const active = r.id === state.selectedReview ? 'active' : '';
    const closed = r.status !== 'open' ? 'resolved' : '';
    const statusLabel = { open: '待处理', resolved: '已处理', dismissed: '已忽略' }[r.status];
    return `
      <div class="review-item ${active} ${closed}" data-review="${esc(r.id)}" role="button" tabindex="0">
        <div class="ri-top">
          <span class="status-pill ${r.status}">${statusLabel}</span>
          <span class="kind-tag">${esc(KIND_LABEL[r.kind] || r.kind)}</span>
          ${sourceTag(r.source)}
        </div>
        <div class="ri-title">${esc(r.title)}</div>
        <div class="ri-detail">${esc(r.detail)}</div>
        <span class="ri-loc">⌖ ${esc(r.locator)}</span>
        <div class="ri-actions">
          <button class="btn sm primary" type="button" data-review-act="locate" data-id="${esc(r.id)}">定位到矩阵</button>
          ${r.status === 'open' ? `
            <button class="btn sm" type="button" data-review-act="allow" data-id="${esc(r.id)}">显式允许</button>
            <button class="btn sm danger" type="button" data-review-act="deny" data-id="${esc(r.id)}">撤回</button>
            <button class="btn sm ghost" type="button" data-review-act="dismiss" data-id="${esc(r.id)}">忽略</button>`
          : `<span class="kind-tag">处理结果：${esc(r.resolution || '')}</span>`}
        </div>
      </div>`;
  }).join('');
}

function renderReviewDetail() {
  const box = $('#reviewDetail');
  const r = state.reviews.find((x) => x.id === state.selectedReview);
  if (!r) {
    box.className = 'review-detail empty';
    box.innerHTML = '<p>选择左侧未处理项，查看来源与稳定定位符。<br/>不同入口（矩阵、队列、深链接、其他标签页）处理的是同一项，<br/>都可通过定位符重新回到对应插件 × 能力单元格。</p>';
    return;
  }
  box.className = 'review-detail';
  const statusLabel = { open: '待处理', resolved: '已处理', dismissed: '已忽略' }[r.status];
  box.innerHTML = `
    <div class="rd-head">
      <h2>${esc(r.title)}</h2>
      <span class="status-pill ${r.status}">${statusLabel}</span>
      ${sourceTag(r.source)}
      <span class="kind-tag">${esc(KIND_LABEL[r.kind] || r.kind)}</span>
    </div>
    <p style="color:var(--muted);line-height:1.7">${esc(r.detail)}</p>
    <dl class="rd-grid">
      <dt>事项 ID</dt><dd><code>${esc(r.id)}</code></dd>
      <dt>插件</dt><dd>${esc(r.pluginId)}（${esc(r.buildId)}）</dd>
      <dt>能力</dt><dd>${esc(CAP_LABEL[r.capability] || r.capability)} · <code>${esc(r.capability)}</code></dd>
      <dt>来源</dt><dd>${esc(SOURCE_LABEL[r.source] || r.source)} · <code>${esc(r.sourceRef)}</code></dd>
      <dt>版本</dt><dd>v${r.version} · 更新于 ${new Date(r.updatedAt).toLocaleString('zh-CN')}</dd>
      ${r.resolution ? `<dt>处理结果</dt><dd>${esc(r.resolution)}</dd>` : ''}
    </dl>
    <div class="rd-locator-box">
      定位符：${esc(r.locator)}<br/>
      深链接：${esc(`${location.origin}${location.pathname}#/review/${encodeURIComponent(r.id)}`)}
    </div>
    <div class="rd-actions">
      <button class="btn primary" type="button" id="rdLocate">⌖ 在矩阵中定位并高亮</button>
      ${r.status === 'open' ? `
        <button class="btn" type="button" id="rdAllow">确认显式允许</button>
        <button class="btn danger" type="button" id="rdDeny">撤回该权限</button>
        <button class="btn ghost" type="button" id="rdDismiss">忽略此项</button>` : ''}
    </div>`;
  $('#rdLocate').addEventListener('click', () => locateReview(r.id));
  if (r.status === 'open') {
    $('#rdAllow').addEventListener('click', () => resolveReview(r.id, 'allow'));
    $('#rdDeny').addEventListener('click', () => resolveReview(r.id, 'deny'));
    $('#rdDismiss').addEventListener('click', () => dismissReview(r.id));
  }
}

async function locateReview(id) {
  let item = state.reviews.find((r) => r.id === id);
  try {
    const data = await api(`/api/locate?itemId=${encodeURIComponent(id)}`);
    item = data.item || item;
  } catch { /* fall back to local */ }
  if (!item) return;
  state.selectedReview = id;
  renderReviews();
  renderReviewDetail();
  goHash(`#/matrix/${item.pluginId}/${item.capability}`);
}

async function resolveReview(id, decision) {
  try {
    await api(`/api/review-items/${encodeURIComponent(id)}/resolve`, {
      method: 'POST', body: { decision },
    });
    await loadMatrix();
    await loadReviews();
    notifyOtherEntries();
    toast(`已处理该项并写入显式${decision === 'allow' ? '允许' : '拒绝（撤回）'}`, 'success');
  } catch (err) {
    toast(`处理失败：${err.message}`, 'error');
  }
}

async function dismissReview(id) {
  try {
    await api(`/api/review-items/${encodeURIComponent(id)}/dismiss`, { method: 'POST' });
    await loadReviews();
    notifyOtherEntries();
    toast('已忽略该未处理项', 'info');
  } catch (err) {
    toast(`操作失败：${err.message}`, 'error');
  }
}

// ---------- iframe bridge: the sandboxed plugin frame is the entry runtime
const frame = () => $('#pluginFrame');

function framePost(msg) {
  const f = frame();
  if (f?.contentWindow) f.contentWindow.postMessage(msg, '*');
}

function sendFrameInit() {
  const pid = state.selectedPlugin;
  const p = state.plugins.find((x) => x.id === pid);
  if (!p || !state.matrix) return;
  const cells = CAPS.map((cap) => cellOf(pid, cap)).filter(Boolean);
  $('#iframePluginName').textContent = p.name;
  $('#iframeBuild').textContent = `${p.id} · ${p.buildId} · gen${p.generation}`;
  framePost({ source: 'host', type: 'host:init', plugin: p, cells });
}

function pushSyncToFrame() {
  if (!state.matrix) return;
  const pid = state.selectedPlugin;
  const sync = {};
  for (const cap of CAPS) {
    const c = cellOf(pid, cap);
    if (c) sync[cap] = { effective: c.effective, source: c.source, sourceLabel: c.sourceLabel, reason: c.reason, declared: c.declared };
  }
  framePost({ source: 'host', type: 'host:sync', pluginId: pid, cells: sync });
}

function triggerBrowserDownload(url, filename) {
  const a = document.createElement('a');
  a.href = url;
  a.download = filename || '';
  a.rel = 'noopener';
  document.body.appendChild(a);
  a.click();
  a.remove();
}

function setupFrameBridge() {
  const f = frame();
  f.addEventListener('load', () => { state.frameReady = true; });
  window.addEventListener('message', async (event) => {
    if (event.source !== f.contentWindow) return;
    const msg = event.data;
    if (!msg || msg.source !== 'plugin-frame') return;
    if (msg.type === 'plugin:ready') {
      state.frameReady = true;
      sendFrameInit();
      return;
    }
    if (msg.type === 'plugin:invoke') {
      const { reqId, cap, payload, fault } = msg;
      try {
        const resp = await api(`/api/plugins/${encodeURIComponent(msg.pluginId)}/capabilities/${cap}/invoke`, {
          method: 'POST',
          body: { payload: payload || {}, fault: fault || 'ok' },
        });
        framePost({ source: 'host', type: 'host:invoke-result', reqId, resp });
        addCallLog({ pid: msg.pluginId, cap, fault: fault || 'ok', resp, at: new Date(), via: 'iframe 入口' });
        if (resp.ok) {
          if (cap === 'download' && resp.result?.downloadUrl) {
            triggerBrowserDownload(resp.result.downloadUrl, resp.result.filename);
          }
          if (cap === 'message') addMsgLog({ plugin: msg.pluginId, data: payload || {}, at: new Date() });
        }
        await loadReviews();
        if (!resp.ok) await loadMatrix();
      } catch (err) {
        const resp = err.data || { ok: false, error: { code: 'network', reason: err.message, attempts: 0, replayPolicy: 'replay-once-on-timeout' } };
        framePost({ source: 'host', type: 'host:invoke-result', reqId, resp });
        addCallLog({ pid: msg.pluginId, cap, fault: fault || 'ok', resp, at: new Date(), via: 'iframe 入口' });
        await loadReviews();
      }
    }
  });
}

// ---------- global event wiring
function bindEvents() {
  $$('.tab').forEach((btn) => btn.addEventListener('click', () => switchTab(btn.dataset.tab)));

  $$('.chip-filter').forEach((btn) => btn.addEventListener('click', () => {
    state.reviewFilter = btn.dataset.status;
    $$('.chip-filter').forEach((b) => b.classList.toggle('active', b === btn));
    renderReviews();
  }));

  $('#exportBtn').addEventListener('click', exportConfig);
  $('#importFile').addEventListener('change', (e) => {
    const file = e.target.files && e.target.files[0];
    if (file) importConfig(file);
  });
  $('#reportClose').addEventListener('click', () => $('#reportModal').classList.add('hidden'));
  $('#reportModal').addEventListener('click', (e) => {
    if (e.target === $('#reportModal')) $('#reportModal').classList.add('hidden');
  });

  document.addEventListener('click', async (e) => {
    // Rail: open entry / rebuild actions (inside plugin cards).
    const openEntry = e.target.closest('[data-open-entry]');
    if (openEntry) {
      e.stopPropagation();
      const pid = openEntry.dataset.openEntry;
      state.selectedPlugin = pid;
      const p = state.plugins.find((x) => x.id === pid);
      state.selectedCap = p?.declared[0] || 'message';
      renderRail(); renderMatrix(); renderDetail();
      switchTab('runtime');
      sendFrameInit();
      return;
    }
    const rebuildBtn = e.target.closest('[data-rebuild]');
    if (rebuildBtn) {
      e.stopPropagation();
      rebuildPlugin(rebuildBtn.dataset.rebuild);
      return;
    }
    const pluginName = e.target.closest('[data-select-plugin]');
    if (pluginName) {
      selectCell(pluginName.dataset.selectPlugin, state.selectedCap);
      return;
    }

    // Matrix cell action buttons.
    const actBtn = e.target.closest('[data-act]');
    if (actBtn) {
      e.stopPropagation();
      const [pid, cap] = actBtn.dataset.cell.split(':');
      state.selectedPlugin = pid;
      state.selectedCap = cap;
      try {
        if (actBtn.dataset.act === 'allow') await applyDecision(pid, cap, 'allow');
        if (actBtn.dataset.act === 'revoke') await revokePermission(pid, cap);
        if (actBtn.dataset.act === 'clear') await clearOverride(pid, cap);
      } catch (err) {
        toast(err.message, 'error');
      }
      return;
    }

    // Matrix cell selection.
    const cellEl = e.target.closest('.cell[data-cell]');
    if (cellEl) {
      const [pid, cap] = cellEl.dataset.cell.split(':');
      selectCell(pid, cap);
      return;
    }

    // Review queue action buttons.
    const reviewAct = e.target.closest('[data-review-act]');
    if (reviewAct) {
      e.stopPropagation();
      const id = reviewAct.dataset.id;
      const act = reviewAct.dataset.reviewAct;
      if (act === 'locate') locateReview(id);
      if (act === 'allow') resolveReview(id, 'allow');
      if (act === 'deny') resolveReview(id, 'deny');
      if (act === 'dismiss') dismissReview(id);
      return;
    }

    // Review item selection.
    const reviewEl = e.target.closest('.review-item[data-review]');
    if (reviewEl) {
      state.selectedReview = reviewEl.dataset.review;
      renderReviews();
      renderReviewDetail();
    }
  });

  // Keyboard activation for accessible cells / items.
  document.addEventListener('keydown', (e) => {
    if (e.key !== 'Enter' && e.key !== ' ') return;
    const cellEl = e.target.closest?.('.cell[data-cell]');
    if (cellEl) {
      e.preventDefault();
      const [pid, cap] = cellEl.dataset.cell.split(':');
      selectCell(pid, cap);
      return;
    }
    const reviewEl = e.target.closest?.('.review-item[data-review]');
    if (reviewEl && e.target === reviewEl) {
      e.preventDefault();
      state.selectedReview = reviewEl.dataset.review;
      renderReviews();
      renderReviewDetail();
    }
  });
}

async function init() {
  setupSync();
  setupFrameBridge();
  bindEvents();
  try {
    await refreshFromServer();
  } catch (err) {
    $('#connText').textContent = 'API 连接失败';
    toast('无法连接 Go 本地 API，请先运行服务（go run .）', 'error', 8000);
  }
  await applyRoute();
  if (!location.hash) {
    renderRail();
    renderMatrix();
    renderDetail();
  }
}

init();
