// render.mjs — DOM rendering for the bench, samples, compatibility and
// timeout panels. All functions are side-effect free apart from writing
// the supplied container elements.

import { formatTime, formatDateTime } from './state.mjs';

export function escapeHtml(value) {
  return String(value ?? '')
    .replaceAll('&', '&amp;')
    .replaceAll('<', '&lt;')
    .replaceAll('>', '&gt;')
    .replaceAll('"', '&quot;')
    .replaceAll("'", '&#39;');
}

const REASON_META = {
  accepted: { label: '已接受', cls: 'badge-ok' },
  sent: { label: '已发送', cls: 'badge-info' },
  timeout: { label: '超时', cls: 'badge-warn' },
  'duplicate-response': { label: '重复响应已拒绝', cls: 'badge-bad' },
  'expired-request': { label: '过期请求已拒绝', cls: 'badge-bad' },
  'stale-response': { label: '乱序响应已拒绝', cls: 'badge-bad' },
  'unknown-request': { label: '未知身份已拒绝', cls: 'badge-bad' },
  'permission-denied': { label: '权限拒绝', cls: 'badge-bad' },
  'schema-violation': { label: 'Schema 不符已拒绝', cls: 'badge-bad' },
  'request-schema-invalid': { label: '请求 Schema 无效', cls: 'badge-bad' },
  'bad-envelope': { label: '信封非法', cls: 'badge-bad' },
};

export function reasonBadge(reason) {
  const meta = REASON_META[reason] ?? { label: reason, cls: 'badge-gray' };
  return `<span class="badge ${meta.cls}">${escapeHtml(meta.label)}</span>`;
}

export function appendLogLine(container, entry) {
  const line = document.createElement('div');
  const cls = entry.tone ? `log-line ${entry.tone}` : 'log-line';
  line.className = cls;
  const dirLabel = { out: '发送', in: '接收', sys: '系统' }[entry.direction] ?? '日志';
  line.innerHTML = `<span class="log-time">${formatTime(entry.at)}</span>` +
    `<span class="log-dir ${entry.direction}">${dirLabel}</span>` +
    `<span class="log-msg">${escapeHtml(entry.message)}</span>`;
  container.appendChild(line);
  while (container.children.length > 300) container.removeChild(container.firstChild);
  container.scrollTop = container.scrollHeight;
}

export function renderPending(tbody, guard, now) {
  const snap = guard.snapshot();
  const rows = [...snap.pending.map((r) => ({ ...r, live: true })),
    ...snap.terminal.slice(-12).reverse().map((r) => ({ ...r, live: false }))];
  if (rows.length === 0) {
    tbody.innerHTML = '<tr><td colspan="6" class="empty-cell">暂无请求；发送一条本地模拟消息开始。</td></tr>';
    return;
  }
  tbody.innerHTML = rows.map((r) => {
    const remaining = Math.max(0, r.deadline - now);
    const ratio = r.status === 'pending' ? Math.min(1, remaining / r.timeoutMs) : 0;
    const urgent = r.status === 'pending' && remaining < r.timeoutMs * 0.35;
    let statusBadge;
    let action = '';
    let countdown;
    if (r.status === 'pending') {
      statusBadge = '<span class="badge badge-info">等待响应</span>';
      countdown = `<div class="countdown ${urgent ? 'urgent' : ''}">${(remaining / 1000).toFixed(2)}s
        <div class="countdown-bar ${urgent ? 'urgent' : ''}"><i style="width:${(ratio * 100).toFixed(0)}%"></i></div></div>`;
    } else if (r.status === 'timed-out') {
      statusBadge = '<span class="badge badge-warn">已超时 · 身份过期</span>';
      countdown = '<span class="countdown">—</span>';
      action = `<button class="btn btn-primary btn-sm" data-resend="${escapeHtml(r.requestId)}">重新发送（新请求）</button>`;
    } else {
      statusBadge = `<span class="badge badge-ok">已完成${r.responseId ? ` · ${escapeHtml(r.responseId)}` : ''}</span>`;
      countdown = '<span class="countdown">—</span>';
    }
    const chain = r.resentFrom
      ? `<span class="badge badge-brand">重发自 ${escapeHtml(r.resentFrom)}</span>`
      : '<span class="badge badge-gray">原始身份</span>';
    return `<tr>
      <td class="mono">${escapeHtml(r.requestId)}</td>
      <td>${escapeHtml(r.messageType)}<br><span class="badge badge-gray">需 ${escapeHtml(r.requiredRole ?? 'operator')}</span></td>
      <td>${chain}</td>
      <td>${countdown}</td>
      <td>${statusBadge}</td>
      <td>${action}</td>
    </tr>`;
  }).join('');
  const tag = document.getElementById('pendingCountTag');
  if (tag) tag.textContent = `${snap.pending.length} 个活动请求 · ${snap.terminal.length} 个终态`;
}

export function renderActions(ul, actions) {
  if (actions.length === 0) {
    ul.innerHTML = '<li class="empty">尚无已执行动作；被接受的响应才会触发动作。</li>';
    return;
  }
  ul.innerHTML = actions.slice(-40).reverse().map((a) => `
    <li>
      <div class="action-head">
        <span>▶ 执行动作 · ${escapeHtml(a.messageType)}</span>
        <span class="run-meta">${formatTime(a.at)}</span>
      </div>
      <div class="run-meta mono">requestId=${escapeHtml(a.requestId)} · responseId=${escapeHtml(a.responseId)}</div>
      <div class="action-payload">${escapeHtml(JSON.stringify(a.payload))}</div>
    </li>`).join('');
}

export function renderSamples(tbody, samples, sourceLabel) {
  if (!samples.length) {
    tbody.innerHTML = '<tr><td colspan="6" class="empty-cell">暂无样例。</td></tr>';
    return;
  }
  tbody.innerHTML = samples.map((s) => `
    <tr>
      <td class="mono">${escapeHtml(s.id)}</td>
      <td>${escapeHtml(s.name)}<br><span class="run-meta">${escapeHtml(s.note ?? '')}</span></td>
      <td>${s.direction === 'request' ? '<span class="badge badge-info">request</span>' : '<span class="badge badge-brand">response</span>'}</td>
      <td class="mono">${escapeHtml(s.messageType)}</td>
      <td class="mono">${escapeHtml(s.capturedVersion)}</td>
      <td class="mono">${escapeHtml(JSON.stringify(s.payload))}</td>
    </tr>`).join('');
  const tag = document.getElementById('samplesSourceTag');
  if (tag) tag.textContent = sourceLabel;
}

export function renderCompatibility(tbody, rows) {
  if (!rows.length) {
    tbody.innerHTML = '<tr><td colspan="6" class="empty-cell">暂无样例可检查。</td></tr>';
    return;
  }
  tbody.innerHTML = rows.map((row) => {
    const result = row.compat;
    const badge = result.status === 'compatible'
      ? '<span class="badge badge-ok">兼容</span>'
      : result.status === 'incompatible'
        ? '<span class="badge badge-bad">不兼容</span>'
        : '<span class="badge badge-gray">未检查</span>';
    const reasons = result.status === 'incompatible'
      ? `<ul class="reason-list">${result.reasons.map((r) => `<li>${escapeHtml(r)}</li>`).join('')}</ul>`
      : `<span class="run-meta">${escapeHtml(result.reasons[0] ?? '')}</span>`;
    return `<tr>
      <td>${escapeHtml(row.sample.name)}<br><span class="run-meta mono">${escapeHtml(row.sample.id)}</span></td>
      <td>${row.sample.direction === 'request' ? '请求' : '响应'} · <span class="mono">${escapeHtml(row.sample.messageType)}</span></td>
      <td class="mono">${escapeHtml(row.sample.capturedVersion)}</td>
      <td>${badge}</td>
      <td>${reasons}</td>
      <td><button class="btn btn-sm" data-load-sample="${escapeHtml(row.sample.id)}">载入发送器</button></td>
    </tr>`;
  }).join('');
}

export function renderGoTimeouts(tbody, records) {
  if (!records.length) {
    tbody.innerHTML = '<tr><td colspan="6" class="empty-cell">Go 服务未返回超时记录。</td></tr>';
    return;
  }
  tbody.innerHTML = records.map((r) => `
    <tr>
      <td class="mono">${escapeHtml(r.id)}</td>
      <td class="mono">${escapeHtml(r.requestId)}</td>
      <td>${escapeHtml(r.messageType)}</td>
      <td class="mono">${escapeHtml(r.sentAt)}</td>
      <td class="mono">${r.timeoutMs} ms</td>
      <td>${escapeHtml(r.detail)}</td>
    </tr>`).join('');
}

export function renderLiveTimeouts(tbody, records) {
  if (!records.length) {
    tbody.innerHTML = '<tr><td colspan="5" class="empty-cell">暂无实时超时；运行「超时与重发」场景或发送 hang 类请求后出现。</td></tr>';
    return;
  }
  tbody.innerHTML = records.slice().reverse().map((r) => `
    <tr>
      <td class="mono">${formatTime(r.at)}</td>
      <td class="mono">${escapeHtml(r.requestId)}</td>
      <td>${escapeHtml(r.messageType)}</td>
      <td class="mono">${r.timeoutMs} ms</td>
      <td><span class="badge badge-warn">身份过期 · 迟到响应将被拒绝</span></td>
    </tr>`).join('');
}

export function renderSchemaHistory(ul, history) {
  if (!history.length) {
    ul.innerHTML = '<li class="empty">尚未应用过 Schema 版本。</li>';
    return;
  }
  ul.innerHTML = history.slice().reverse().map((h) => `
    <li><span class="hv">${escapeHtml(h.version)}</span>
      <span>${escapeHtml(h.note ?? '应用 Schema')}</span>
      <span class="run-meta" style="margin-left:auto">${formatDateTime(h.at)}</span></li>`).join('');
}
