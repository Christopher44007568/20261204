// 纯渲染层：根据服务端 View（含 checklist）生成出版物环节 HTML。
// 所有关键节点带稳定 data-testid，供页面比较与 Playwright 验收使用。

export function esc(value) {
  return String(value == null ? "" : value)
    .replaceAll("&", "&amp;")
    .replaceAll("<", "&lt;")
    .replaceAll(">", "&gt;")
    .replaceAll('"', "&quot;")
    .replaceAll("'", "&#39;");
}

const REASON_TEXT = {
  type_changed: "切换文章类型后不可用",
  type_cleared: "清空文章类型后不可用",
  type_deleted: "文章类型配置删除后不可用",
};

function declBadge(item, ds) {
  if (item.stale) return { cls: "warn", text: "依赖材料已更新 · 需重新确认" };
  if (item.state === "reopened") return { cls: "warn", text: `已重开 · 待重新确认（第 ${ds?.reopen_count || 1} 次）` };
  if (item.state === "confirmed") return { cls: "ok", text: "已确认" };
  return { cls: "missing", text: "待确认" };
}

export function stageHTML(state) {
  const { view, catalog } = state;
  const cl = view.checklist;
  const type = catalog.types.find((t) => t.id === view.article_type) || null;
  const slotDef = (id) => catalog.slots.find((s) => s.id === id) || null;
  const busy = state.busy;
  const submitted = view.status === "submitted";
  const canSubmit = cl.submittable && !submitted && !busy;
  const lastRound = view.rounds && view.rounds.length ? view.rounds[view.rounds.length - 1] : null;
  const latestList = view.request_lists && view.request_lists.length ? view.request_lists[view.request_lists.length - 1] : null;
  const dismissed = state.dismissedConfirm;

  const caseOptions = (state.caseList || [])
    .map((c) => `<option value="${esc(c.id)}" ${c.id === view.id ? "selected" : ""}>${esc(c.id)} · ${esc((c.title || "").slice(0, 22))}</option>`)
    .join("");

  const attachmentRows = cl.items
    .filter((it) => it.kind === "attachment")
    .map((it) => {
      const sd = slotDef(it.id);
      const sa = view.attachments[it.id];
      const versions = sa ? sa.versions : [];
      const latest = versions[versions.length - 1];
      return `
      <div class="slot-row ${it.satisfied ? "is-ok" : "is-missing"}" data-testid="slot-row-${it.id}" data-slot="${esc(it.id)}">
        <div class="slot-head">
          <div class="slot-title">
            ${it.required ? '<span class="req" aria-hidden="true">*</span>' : '<span class="req-opt" aria-hidden="true">○</span>'}
            <span>${esc(it.label)}</span>
            <code class="slot-id">${esc(it.id)}</code>
          </div>
          <span class="state-badge ${it.satisfied ? "ok" : "missing"}" data-testid="slot-status-${it.id}">
            ${it.satisfied ? `已上传 v${it.current_version} · ${it.version_count} 个版本` : "缺失"}
          </span>
        </div>
        <p class="slot-hint">允许格式：${esc(sd ? sd.accept : "")}${sd && sd.hint ? `；${esc(sd.hint)}` : ""}${sd && sd.max_mb ? `；≤ ${sd.max_mb}MB` : ""}</p>
        <div class="slot-actions">
          <button type="button" class="btn" data-testid="upload-btn-${it.id}" data-action="upload-click" data-slot="${esc(it.id)}" ${submitted ? "disabled" : ""}>
            ${it.satisfied ? "上传新版本（保留历史）" : "上传附件"}
          </button>
          <input type="file" class="file-input" data-testid="upload-input-${it.id}" data-slot="${esc(it.id)}" accept="${esc(sd ? sd.accept : "")}" hidden />
          ${latest ? `<a class="btn tiny link" data-testid="download-${it.id}" href="/api/cases/${encodeURIComponent(view.id)}/attachments/${encodeURIComponent(it.id)}/download" target="_blank" rel="noopener">下载当前版本</a>` : ""}
        </div>
        <ul class="version-list" data-testid="version-list-${it.id}">
          ${versions.map((v) => `
            <li data-testid="version-${it.id}-v${v.version}">
              <b>v${v.version}</b> · ${esc(v.file_name)} · ${v.size} 字节 · ${esc(v.uploaded_at)} · ${esc(v.uploaded_by || "申请人")}${v.note ? ` · 备注：${esc(v.note)}` : ""}
            </li>`).join("")}
        </ul>
      </div>`;
    })
    .join("");

  const declarationRows = cl.items
    .filter((it) => it.kind === "declaration")
    .map((it) => {
      const def = type ? type.declarations.find((d) => d.id === it.id) : null;
      const ds = view.declarations[it.id];
      const badge = declBadge(it, ds);
      const confirmed = it.state === "confirmed" && !it.stale;
      const deps = (it.depends_on || []).map((d) => `<code>${esc(d)}</code>`).join(" ");
      const missingDeps = (it.missing_deps || []).map((d) => esc(slotDef(d) ? slotDef(d).label : d)).join("、");
      return `
      <div class="decl-row ${confirmed ? "is-confirmed" : ""}" data-testid="decl-row-${it.id}" data-decl="${esc(it.id)}" data-state="${esc(it.state)}">
        <div class="decl-head">
          <button type="button" class="checkbox-btn ${confirmed ? "checked" : ""}" data-testid="decl-confirm-${it.id}"
            data-action="confirm-decl" data-decl="${esc(it.id)}" aria-pressed="${confirmed}" ${confirmed || submitted ? "disabled" : ""}>
            ${confirmed ? "✓" : "○"}
          </button>
          <span class="decl-label">${esc(it.label)} <code>${esc(it.id)}</code></span>
          <span class="state-badge ${badge.cls}" data-testid="decl-state-${it.id}" data-state="${esc(it.state)}">${esc(badge.text)}</span>
        </div>
        <p class="decl-text">${esc(def ? def.text : "")}</p>
        <p class="decl-meta">
          ${deps ? `依赖附件：${deps}` : "无附件依赖"}
          ${missingDeps ? ` <span class="warn">｜依赖尚缺：${missingDeps}</span>` : ""}
          ${ds && ds.reopen_count ? `｜累计重开 ${ds.reopen_count} 次` : ""}
        </p>
      </div>`;
    })
    .join("");

  const pendingItems = (view.pending || [])
    .map((p) => {
      const showConfirm = p.cleanup_requested && !dismissed.has(p.id);
      return `
      <div class="pending-item" data-testid="pending-item-${esc(p.id)}" data-pid="${esc(p.id)}">
        <div class="pending-head">
          <strong>${esc(p.slot_label)}</strong> <code>${esc(p.slot_id)}</code>
          <span class="state-badge warn">来自「${esc(p.from_type_label)}」· ${esc(REASON_TEXT[p.reason] || p.reason)}</span>
        </div>
        <ul class="version-list">
          ${p.versions.map((v) => `<li data-testid="pending-version-${esc(p.id)}-v${v.version}">保留版本 v${v.version} · ${esc(v.file_name)} · ${v.size} 字节 · ${esc(v.uploaded_at)}</li>`).join("")}
        </ul>
        <div class="pending-actions">
          <button type="button" class="btn" data-testid="pending-restore-${esc(p.id)}" data-action="restore-pending" data-pid="${esc(p.id)}">恢复到当前类型</button>
          <button type="button" class="btn danger" data-testid="pending-cleanup-${esc(p.id)}" data-action="cleanup-request" data-pid="${esc(p.id)}">清理（需用户确认）</button>
          ${showConfirm ? `
          <span class="confirm-row" data-testid="pending-confirm-row-${esc(p.id)}">
            <span>确认清理该待处理项及其 ${p.versions.length} 个保留版本？清理后不可恢复，但审计事件会留痕。</span>
            <button type="button" class="btn danger" data-testid="pending-cleanup-confirm-${esc(p.id)}" data-action="cleanup-confirm" data-pid="${esc(p.id)}">确认清理</button>
            <button type="button" class="btn ghost" data-testid="pending-cleanup-cancel-${esc(p.id)}" data-action="cleanup-cancel" data-pid="${esc(p.id)}">取消</button>
          </span>` : ""}
        </div>
      </div>`;
    })
    .join("");

  const traceEntries = (state.traceEntries || [])
    .map((e) => `
      <li data-testid="trace-entry" class="${e.kind === "stale_callback" ? "stale" : ""}">
        ${e.kind === "stale_callback" ? `<span data-testid="trace-stale">⚠ ${esc(e.detail)}</span>` : esc(e.detail)}
      </li>`)
    .join("");
  const serverStale = (view.stale_log || [])
    .map((e) => `<li data-testid="server-stale-entry" class="stale">服务端丢弃留痕：${esc(e.detail)}${e.request_id ? ` <code>${esc(e.request_id)}</code>` : ""}</li>`)
    .join("");

  return `
  <section class="panel case-header">
    <div class="case-toolbar">
      <span class="badge case-id-badge" data-testid="case-id">${esc(view.id)}</span>
      <span class="status-pill ${submitted ? "done" : "draft"}" data-testid="case-status">${submitted ? "已受理提交" : "草稿进行中"}</span>
      <label class="case-switch">受理单
        <select data-testid="case-select" data-action="case-select">${caseOptions}</select>
      </label>
      <span class="spacer"></span>
      <button type="button" class="btn ghost" data-testid="new-case-btn" data-action="new-case">新建受理单</button>
      <button type="button" class="btn ghost" data-testid="close-stage" data-action="close-stage">关闭出版物环节</button>
    </div>
    <h1 class="case-title" data-testid="case-title">${esc(view.title || "未命名投稿")}</h1>
    <div class="source-line">
      <span class="source-chip ${view.source_deleted ? "deleted" : ""}" data-testid="source-chip">
        源对象 <code>${esc(view.source_id || "—")}</code> · ${view.source_deleted ? "已删除" : "源对象在线"}
      </span>
      ${view.source_deleted
        ? '<div class="banner warn" data-testid="source-deleted-banner">源对象已被删除：出版物环节展示的就是已保存的受理结果（文章类型、附件版本、声明与清单均为保存快照）。</div>'
        : '<button type="button" class="btn tiny danger-ghost" data-testid="dev-delete-source" data-action="delete-source">本地测试工具：删除源对象</button>'}
    </div>
  </section>

  <section class="panel type-panel">
    <h2>文章类型 <span class="hint">不同类型要求不同附件与声明；切换后不再适用的已传附件进入待处理区，不会被静默丢弃。</span></h2>
    <div class="type-row">
      <select data-testid="article-type-select" data-action="select-type" ${busy ? "disabled" : ""}>
        <option value="">未选择文章类型（仅暂存）</option>
        ${catalog.types.map((t) => `<option value="${esc(t.id)}" ${view.article_type === t.id ? "selected" : ""}>${esc(t.label)}</option>`).join("")}
      </select>
      <p class="type-desc" data-testid="type-description">${type ? esc(type.description) : "请选择文章类型，系统将按类型生成附件与声明要求并检查缺项。"}</p>
    </div>
  </section>

  <section class="panel summary-bar" data-testid="summary-bar">
    <div class="summary-stat"><span class="num" data-testid="missing-attachment-count">${cl.missing_attachment_slots.length}</span><span>缺必需附件</span></div>
    <div class="summary-stat"><span class="num" data-testid="open-decl-count">${cl.open_declarations.length + cl.stale_declarations.length}</span><span>待处理/待重开声明</span></div>
    <div class="summary-stat"><span class="num" data-testid="missing-count">${cl.missing_count}</span><span>清单缺项总数</span></div>
    <div class="submittable ${canSubmit ? "ok" : "no"}" data-testid="submittable-flag" data-state="${cl.submittable ? "ready" : "blocked"}">
      ${submitted ? "✓ 已提交" : cl.submittable ? "✓ 清单齐备，可提交受理" : "✗ 仍有缺项，暂不可提交"}
    </div>
    <button type="button" class="btn primary big" data-testid="submit-btn" data-action="submit-case" ${canSubmit ? "" : "disabled"}>提交受理</button>
  </section>

  <div class="grid-two">
    <section class="panel" data-testid="attachments-panel">
      <h2>附件材料 <span class="hint">按文章类型要求；每次上传都保留版本</span></h2>
      ${attachmentRows}
    </section>
    <section class="panel" data-testid="declarations-panel">
      <h2>投稿声明 <span class="hint">补充材料后仅重开依赖新附件的声明</span></h2>
      ${declarationRows}
    </section>
  </div>

  <section class="panel" data-testid="request-list-panel">
    <div class="panel-head">
      <h2>补充材料请求清单</h2>
      <div class="panel-actions">
        <button type="button" class="btn" data-testid="generate-request-btn" data-action="generate-request">生成 / 刷新清单</button>
        <button type="button" class="btn primary" data-testid="submit-supplement-btn" data-action="submit-supplement" ${submitted ? "disabled" : ""}>提交补充材料</button>
      </div>
    </div>
    <p class="last-round" data-testid="last-round">
      ${lastRound
        ? `第 ${lastRound.round} 轮补充已提交：重开 ${lastRound.reopened.length ? lastRound.reopened.join("、") : "无"}；保持确认 ${lastRound.kept_confirmed.length ? lastRound.kept_confirmed.join("、") : "无"}`
        : "尚未提交补充材料轮次；上传缺项后点击“提交补充材料”，系统只重开依赖缺失附件的声明。"}
    </p>
    <ul class="request-items" data-testid="request-items">
      ${latestList && latestList.items.length
        ? latestList.items.map((it) => `<li data-testid="request-item-${esc(it.id)}"><span class="kind-tag ${it.kind}">${it.kind === "declaration" ? "声明" : "附件"}</span> <b>${esc(it.label)}</b> —— ${esc(it.reason)}</li>`).join("")
        : '<li class="hint" data-testid="request-empty">当前清单无已生成条目；点击“生成 / 刷新清单”导出补充材料请求。</li>'}
    </ul>
    ${latestList ? `<pre class="request-text" data-testid="request-text">${esc(latestList.text)}</pre>` : ""}
  </section>

  <section class="panel pending-panel" data-testid="pending-panel">
    <h2>待处理区 <span class="hint">类型变化导致不可用的附件先隔离在此；只有你二次确认后才会清理</span></h2>
    ${pendingItems || '<p class="hint" data-testid="pending-empty">暂无待处理附件。</p>'}
  </section>

  <section class="panel" data-testid="submission-panel">
    <h2>提交结果与最终材料集合</h2>
    ${view.submission ? `
      <div class="success-box" data-testid="submission-success">
        <h3>✓ 受理提交成功</h3>
        <p>受理编号 <code data-testid="submission-id">${esc(view.submission.id)}</code> ｜ 提交时间 ${esc(view.submission.submitted_at)} ｜ 操作人 ${esc(view.submission.by || "申请人")}</p>
        <ul class="manifest-list" data-testid="manifest-list">
          ${view.submission.manifest.materials.map((m) => `<li data-testid="manifest-material-${esc(m.slot_id)}">附件：${esc(m.label)}（当前 v${m.current_version}，共 ${m.version_count} 版）</li>`).join("")}
          ${view.submission.manifest.declarations.map((d) => `<li data-testid="manifest-decl-${esc(d)}">声明：${esc(d)} 已确认</li>`).join("")}
        </ul>
      </div>`
      : '<p class="hint" data-testid="submission-empty">提交成功后，这里展示与提交前清单一致的最终材料集合。</p>'}
  </section>

  <div class="grid-two">
    <section class="panel trace-panel" data-testid="trace-panel">
      <div class="panel-head">
        <h2>回调与过期留痕</h2>
        <button type="button" class="btn tiny" data-testid="dev-stale-callback" data-action="simulate-stale">模拟过期回调（1.5 秒）</button>
      </div>
      <ul class="trace-list" data-testid="trace-list">
        ${traceEntries}${serverStale}
        ${(!state.traceEntries || !state.traceEntries.length) && !(view.stale_log || []).length ? '<li class="hint">关闭并重新进入环节后，旧回调只能被丢弃或记录在这里。</li>' : ""}
      </ul>
    </section>
    <section class="panel events-panel" data-testid="events-panel">
      <h2>受理过程审计</h2>
      <ul class="event-list">
        ${(view.events || []).slice(-14).reverse().map((e) => `<li data-testid="event-entry"><time>${esc(e.at)}</time> <b>${esc(e.kind)}</b> <span>${esc(e.message)}</span></li>`).join("")}
      </ul>
    </section>
  </div>`;
}
