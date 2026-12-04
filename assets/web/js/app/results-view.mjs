// results-view.mjs — the "current conclusion" hero and the filterable run
// history. The hero is always derived from the most recently CONFIRMED
// conclusion (falling back to the latest finished run), independent of the
// active filters, so changing/resetting filters never lets old cards occupy
// the current-view conclusion.

import { escapeHtml } from './render.mjs';
import { formatDateTime, verdictOf } from './state.mjs';

function verdictBadge(run) {
  const verdict = verdictOf(run);
  if (verdict === 'pass') return '<span class="badge badge-ok">通过</span>';
  if (verdict === 'fail') return '<span class="badge badge-bad">未通过</span>';
  return '<span class="badge badge-warn">运行中</span>';
}

export function latestConfirmedRun(runs, confirmedId) {
  if (confirmedId) {
    const confirmed = runs.find((r) => r.id === confirmedId && r.status !== 'running');
    if (confirmed) return confirmed;
  }
  const confirmedRuns = runs
    .filter((r) => r.confirmedAt && r.status !== 'running')
    .sort((a, b) => b.confirmedAt - a.confirmedAt);
  return confirmedRuns[0] ?? null;
}

export function latestFinishedRun(runs) {
  return runs
    .filter((r) => r.status !== 'running')
    .sort((a, b) => (b.finishedAt ?? b.startedAt) - (a.finishedAt ?? a.startedAt))[0] ?? null;
}

export function renderConclusionHero(hero, runs, confirmedId) {
  const confirmed = latestConfirmedRun(runs, confirmedId);
  const latest = latestFinishedRun(runs);
  const heroRun = confirmed ?? latest;
  if (!heroRun) {
    hero.className = 'conclusion-hero verdict-pending';
    hero.innerHTML = `
      <div class="hero-kicker">插件消息协议测试 · 当前结论</div>
      <div class="hero-verdict">尚未产生测试结论</div>
      <div class="hero-title">在「协议测试台」运行任一场景，完成后可在此确认结论。</div>
      <div class="hero-meta"><span>规则：乱序 / 过期 / 重复响应必须被拒绝</span><span>重发生成新请求身份</span></div>`;
    return;
  }
  const verdict = verdictOf(heroRun);
  hero.className = `conclusion-hero verdict-${verdict === 'running' ? 'pending' : verdict}`;
  const isConfirmed = Boolean(heroRun.confirmedAt) && (confirmed?.id === heroRun.id || heroRun.confirmedAt);
  const kicker = isConfirmed
    ? `当前生效结论 · 最近确认 ${formatDateTime(heroRun.confirmedAt)}`
    : '最新测试结论 · 待确认（确认后成为当前视图唯一权威结论）';
  const passCount = heroRun.checks.filter((c) => c.ok).length;
  const checkChips = heroRun.checks.slice(0, 8).map((c) =>
    `<span class="check-chip ${c.ok ? 'ok' : 'no'}">${c.ok ? '✓' : '✗'} ${escapeHtml(c.name)}</span>`).join('');
  hero.innerHTML = `
    <div class="hero-top">
      <span class="hero-kicker">${escapeHtml(kicker)}</span>
      ${verdictBadge(heroRun)}
    </div>
    <div class="hero-verdict">${verdict === 'pass' ? '结论：协议行为符合预期' : verdict === 'fail' ? '结论：存在未通过的协议行为' : '场景运行中…'}</div>
    <div class="hero-title">${escapeHtml(heroRun.title)} · ${escapeHtml(heroRun.summary ?? '')}</div>
    <div class="hero-meta">
      <span>run=${escapeHtml(heroRun.id)}</span>
      <span>完成 ${formatDateTime(heroRun.finishedAt ?? heroRun.startedAt)}</span>
      <span>检查项 ${passCount}/${heroRun.checks.length} 通过</span>
    </div>
    <div class="hero-checks">${checkChips}</div>
    <div class="hero-actions">
      ${isConfirmed
        ? `<button class="btn solid" data-hero-action="go-bench">回到测试台继续操作</button>
           <span class="badge" style="background:rgba(255,255,255,.2);color:#fff">已按最近确认结论锁定当前视图</span>`
        : `<button class="btn solid" data-hero-action="confirm" data-run-id="${escapeHtml(heroRun.id)}">确认该结论（作为当前权威结论）</button>
           <button class="btn" data-hero-action="go-bench">回到测试台</button>`}
    </div>`;
}

export function filterRuns(runs, filters) {
  const keyword = (filters.keyword ?? '').trim().toLowerCase();
  return runs
    .filter((r) => {
      if (filters.verdict !== 'all') {
        const v = verdictOf(r);
        if (filters.verdict === 'pass' && v !== 'pass') return false;
        if (filters.verdict === 'fail' && v !== 'fail') return false;
      }
      if (filters.scenario !== 'all' && r.scenarioId !== filters.scenario) return false;
      if (keyword) {
        const hay = `${r.title} ${r.id} ${r.summary} ${r.checks.map((c) => `${c.name} ${c.detail}`).join(' ')} ${r.timeline.map((t) => t.text).join(' ')}`.toLowerCase();
        if (!hay.includes(keyword)) return false;
      }
      return true;
    })
    .sort((a, b) => (b.startedAt ?? 0) - (a.startedAt ?? 0));
}

export function renderRunsList(listEl, runs, filters, selectedId, confirmedId) {
  const visible = filterRuns(runs, filters);
  if (visible.length === 0) {
    listEl.innerHTML = `<div class="run-card"><p class="empty" style="margin:0">没有符合当前过滤条件的测试结果。点击「重置过滤 · 恢复完整视图」查看全部历史。</p></div>`;
    return visible;
  }
  listEl.innerHTML = visible.map((r) => {
    const verdict = verdictOf(r);
    const passCount = r.checks.filter((c) => c.ok).length;
    const isConfirmed = confirmedId === r.id || Boolean(r.confirmedAt);
    const chips = r.checks.map((c) =>
      `<span class="check-chip ${c.ok ? 'ok' : 'no'}" title="${escapeHtml(c.detail)}">${c.ok ? '✓' : '✗'} ${escapeHtml(c.name)}</span>`).join('');
    const timeline = r.timeline.slice(-60).map((t) =>
      `<div class="tl-line ${t.tone === 'reject' ? 'tl-reject' : t.tone === 'accept' ? 'tl-accept' : ''}">${escapeHtml(t.time)} ${escapeHtml(t.text)}</div>`).join('');
    return `
    <article class="run-card ${r.id === selectedId ? 'selected' : ''}" data-run-card="${escapeHtml(r.id)}">
      <div class="run-head">
        ${verdictBadge(r)}
        <span class="run-title">${escapeHtml(r.title)}</span>
        ${isConfirmed ? '<span class="badge badge-brand">★ 最近确认结论</span>' : ''}
        <span class="run-spacer"></span>
        <span class="run-meta">${formatDateTime(r.startedAt)}</span>
      </div>
      <div class="run-checks">${chips || '<span class="run-meta">运行中…</span>'}</div>
      <div class="run-detail">
        <details>
          <summary>查看裁决时间线（${r.timeline.length} 条）</summary>
          <div class="timeline">${timeline || '<div class="tl-line">暂无时间线</div>'}</div>
        </details>
        <div class="run-actions">
          ${r.status === 'running'
            ? '<span class="badge badge-warn">场景执行中…</span>'
            : isConfirmed
              ? '<button class="btn btn-sm" data-run-action="confirm" data-run-id="' + escapeHtml(r.id) + '">重新确认此结论</button>'
              : '<button class="btn btn-primary btn-sm" data-run-action="confirm" data-run-id="' + escapeHtml(r.id) + '">确认结论</button>'}
          <button class="btn btn-ghost btn-sm" data-run-action="locate" data-run-id="${escapeHtml(r.id)}">定位详情</button>
        </div>
      </div>
    </article>`;
  }).join('');
  return visible;
}
