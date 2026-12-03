// 审查会签意见汇总前端主逻辑。
(function () {
  const STATUS_META = {
    pending: { label: "待处理", cls: "badge-pending" },
    supplement: { label: "待补充", cls: "badge-supplement" },
    conflict: { label: "分歧", cls: "badge-conflict" },
    resolved: { label: "已解决", cls: "badge-resolved" },
    rejected: { label: "未通过", cls: "badge-rejected" },
  };
  const DECISION_META = {
    approve: "同意",
    reject: "不同意",
    supplement: "待补充",
  };

  const state = {
    reviewers: [],
    items: [],
    summary: null,
    selectedId: null,
    detail: null,
    // 目标切换世代：每次切换递增，过期响应不得渲染到当前目标。
    detailGeneration: 0,
    // 每个审查项保留独立的进行中操作，切换目标不打断另一目标的操作。
    busy: new Map(),
  };

  const $ = (id) => document.getElementById(id);
  const esc = (s) => String(s ?? "").replace(/[&<>"']/g, (c) =>
    ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));

  function toast(message, kind = "", onRetry) {
    const el = $("toast");
    el.className = "toast " + kind;
    el.innerHTML = esc(message) +
      (onRetry ? '<span class="retry" id="toastRetry">重试</span>' : "");
    el.hidden = false;
    if (onRetry) {
      $("toastRetry").onclick = async () => {
        el.hidden = true;
        await onRetry();
      };
    }
    clearTimeout(toast._t);
    toast._t = setTimeout(() => { el.hidden = true; }, onRetry ? 8000 : 3500);
  }

  async function withRetry(fn) {
    try {
      return await fn({
        onRetry: (err) => new Promise((resolve) => {
          toast(`${err.message}（点击重试，或先把接口链路切回成功）`, err.kind, () => {
            resolve(true);
          });
          // 用户点击之外不自动重试，避免离线时反复打接口。
          setTimeout(() => resolve(false), 9000);
        }),
      });
    } catch (err) {
      toast(err.message, "error");
      throw err;
    }
  }

  // ---------- 数据加载 ----------

  async function loadList() {
    const data = await Api.get("/api/items");
    state.items = data.items || [];
    state.summary = data.summary;
    state.reviewers = data.reviewers || [];
    renderSummary();
    renderItemList();
  }

  async function selectItem(id) {
    state.selectedId = id;
    const gen = ++state.detailGeneration;
    renderItemList();
    $("emptyHint").hidden = true;
    $("detailBody").hidden = false;
    try {
      const data = await Api.get(`/api/items/${encodeURIComponent(id)}`);
      // 用户已快速切换到其它目标：本响应只更新缓存，不渲染。
      if (gen !== state.detailGeneration || state.selectedId !== id) return;
      state.detail = data;
      renderDetail();
    } catch (err) {
      if (gen === state.detailGeneration) toast(err.message, "error");
    }
  }

  // ---------- 渲染：汇总与列表 ----------

  function renderSummary() {
    const s = state.summary;
    const cards = $("summaryCards");
    if (!s) { cards.innerHTML = ""; return; }
    const order = ["conflict", "supplement", "resolved", "pending", "rejected"];
    cards.innerHTML = order.map((key) => {
      const meta = STATUS_META[key];
      return `<div class="stat-card" data-jump="${key}">
        <div class="num">${s.counts[key] || 0}</div>
        <div class="label">${meta.label}</div>
      </div>`;
    }).join("") + `<div class="stat-card" data-jump="__passed">
        <div class="num">${s.passed}/${s.total}</div>
        <div class="label">通过 / 总数</div>
      </div>`;
    cards.querySelectorAll(".stat-card").forEach((card) => {
      card.onclick = () => jumpToGroup(card.dataset.jump);
    });
  }

  function jumpToGroup(group) {
    if (group === "__passed") group = "resolved";
    const target = state.items.find((it) => {
      const sum = state.summary.groups[group] || [];
      return sum.some((x) => x.itemId === it.id);
    });
    if (target) selectItem(target.id);
  }

  function renderItemList() {
    const ul = $("itemList");
    ul.innerHTML = state.items.map((it) => {
      const group = itemGroup(it.id);
      const meta = STATUS_META[group] || STATUS_META.pending;
      return `<li class="${it.id === state.selectedId ? "active" : ""}" data-id="${esc(it.id)}">
        <div class="row1">
          <span class="id">${esc(it.id)}</span>
          <span class="badge ${meta.cls}">${meta.label}</span>
        </div>
        <div class="sub">${esc(it.title)}${it.closed ? " · 已关闭" : ""}</div>
      </li>`;
    }).join("");
    ul.querySelectorAll("li").forEach((li) => {
      li.onclick = () => selectItem(li.dataset.id);
    });
  }

  function itemGroup(id) {
    if (!state.summary) return "pending";
    for (const [group, list] of Object.entries(state.summary.groups)) {
      if (list.some((x) => x.itemId === id)) return group;
    }
    return "pending";
  }

  // ---------- 渲染：详情 ----------

  function renderDetail() {
    const { item, summary } = state.detail;
    const meta = STATUS_META[summary.status] || STATUS_META.pending;
    $("itemTitle").textContent = `${item.id} · ${item.title}`;
    $("itemMeta").textContent =
      `有效意见 ${summary.effectiveCount}/${summary.reviewerCount} · 同意 ${summary.approveCount}
       · 不同意 ${summary.rejectCount} · 待补充 ${summary.supplementCount} · 撤回 ${summary.withdrawnCount}`;
    $("itemContent").textContent = item.content || "（无详细内容）";
    $("itemStatusBadge").className = "badge " + meta.cls;
    $("itemStatusBadge").textContent = meta.label + (summary.passed ? " · 通过" : "");

    const closedBtn = $("toggleClosedBtn");
    closedBtn.textContent = item.closed ? "重新打开会签" : "关闭会签";
    closedBtn.className = "btn " + (item.closed ? "btn-ghost" : "btn-secondary");

    renderConflicts(summary);
    renderOpinions(item);
    renderSupplements(item);
    renderHistory(item);
  }

  function renderConflicts(summary) {
    const box = $("conflictBox");
    if (!summary.conflicts || summary.conflicts.length === 0) {
      box.hidden = true;
      return;
    }
    box.hidden = false;
    box.innerHTML = "<h4>存在分歧的意见对（并列展示）</h4>" +
      summary.conflicts.map((c) => `
        <div class="conflict-pair">
          <span>${esc(c.reviewerA)}：${DECISION_META[c.decisionA]}</span>
          <span class="vs">VS</span>
          <span>${esc(c.reviewerB)}：${DECISION_META[c.decisionB]}</span>
        </div>`).join("");
  }

  function renderOpinions(item) {
    const grid = $("opinionGrid");
    const reviewerNames = state.reviewers.length ? state.reviewers : Object.keys(item.opinions);
    grid.innerHTML = reviewerNames.map((name) => {
      const op = item.opinions[name] || { versions: [], current: null };
      const cur = op.current;
      const withdrawn = cur && cur.withdrawn;
      const decision = cur ? cur.decision : "";
      const busy = state.busy.has(item.id + ":" + name);
      const body = item.closed
        ? `<div class="closed-mask">会签已关闭，原始意见只读保留，不能新增或修改</div>`
        : `
        <select data-role="decision" ${busy ? "disabled" : ""}>
          <option value="" ${!decision ? "selected" : ""}>请选择结论</option>
          ${Object.entries(DECISION_META).map(([v, label]) =>
            `<option value="${v}" ${decision === v ? "selected" : ""}>${label}</option>`).join("")}
        </select>
        <input data-role="comment" placeholder="意见说明" value="${esc(cur ? cur.comment : "")}" ${busy ? "disabled" : ""}>
        <div class="actions">
          <button class="btn" data-act="save" ${busy ? "disabled" : ""}>${busy ? "提交中…" : "提交意见"}</button>
          <button class="btn btn-danger" data-act="withdraw"
            ${withdrawn || !cur || busy ? "disabled" : ""}>撤回</button>
        </div>`;
      return `<div class="opinion-card">
        <h4><span>${esc(name)}</span>${withdrawn ? '<span class="withdrawn-tag">已撤回</span>' : ""}</h4>
        <div class="comment">${esc(cur ? cur.comment : "尚未发表意见")}</div>
        ${body}
      </div>`;
    }).join("");

    grid.querySelectorAll(".opinion-card").forEach((card, idx) => {
      const reviewer = reviewerNames[idx];
      card.querySelector('[data-act="save"]')?.addEventListener("click", () =>
        saveOpinion(item, reviewer, card));
      card.querySelector('[data-act="withdraw"]')?.addEventListener("click", () =>
        withdrawOpinion(item, reviewer));
    });
  }

  function renderSupplements(item) {
    const ul = $("supplementList");
    ul.innerHTML = (item.supplements || []).map((n) => `
      <li><strong>${esc(n.author || "匿名")}</strong>：${esc(n.content)}
        <div class="sub">${new Date(n.createdAt).toLocaleString()} · 仅作用于 ${esc(n.targetId)}</div>
      </li>`).join("") || '<li class="sub">暂无补充说明</li>';
    $("suppBtn").disabled = item.closed;
    $("suppAuthor").disabled = item.closed;
    $("suppContent").disabled = item.closed;
  }

  function renderHistory(item) {
    const versionRows = [];
    state.reviewers.forEach((name) => {
      const op = item.opinions[name];
      if (!op) return;
      op.versions.forEach((v) => {
        versionRows.push({ at: v.createdAt, html:
          `<strong>${esc(v.reviewer)}</strong> 第 ${v.seq} 版：${DECISION_META[v.decision]}
           ${v.withdrawn ? '<span class="withdrawn-tag">（该版本已撤回，历史保留）</span>' : ""}
           <div>${esc(v.comment || "")}</div>` });
      });
    });
    versionRows.sort((a, b) => new Date(a.at) - new Date(b.at));
    $("historyVersions").innerHTML = versionRows.map((r) =>
      `<div class="history-row">${r.html}<div class="meta">${new Date(r.at).toLocaleString()}</div></div>`
    ).join("") || '<div class="sub">暂无意见版本</div>';

    $("historyEvents").innerHTML = (item.events || []).map((e) =>
      `<div class="history-row"><strong>${esc(e.kind)}</strong> · ${esc(e.actor || "")}
       <div>${esc(e.detail || "")}</div>
       <div class="meta">${new Date(e.createdAt).toLocaleString()}</div></div>`
    ).join("") || '<div class="sub">暂无条目事件</div>';
  }

  // ---------- 写操作：更新后重算汇总 ----------

  async function refreshAfterMutation(itemId) {
    await loadList();
    if (state.selectedId === itemId) {
      // 仍停留在原目标：直接用最新详情重渲染；世代不变，不受切换影响。
      const gen = state.detailGeneration;
      const data = await Api.get(`/api/items/${encodeURIComponent(itemId)}`);
      if (gen === state.detailGeneration && state.selectedId === itemId) {
        state.detail = data;
        renderDetail();
      }
    }
  }

  async function saveOpinion(item, reviewer, card) {
    const decision = card.querySelector('[data-role="decision"]').value;
    const comment = card.querySelector('[data-role="comment"]').value.trim();
    if (!decision) { toast("请先选择结论", "warn"); return; }
    const busyKey = item.id + ":" + reviewer;
    state.busy.set(busyKey, true);
    renderOpinions(item);
    try {
      await withRetry((opts) => Api.put(
        `/api/items/${encodeURIComponent(item.id)}/opinions/${encodeURIComponent(reviewer)}`,
        { decision, comment }, opts));
      toast("意见已更新，汇总已同步重算");
      await refreshAfterMutation(item.id);
    } catch (_) {
      // 错误提示已在 withRetry 中处理；恢复按钮可继续编辑。
    } finally {
      state.busy.delete(busyKey);
      if (state.selectedId === item.id && state.detail) renderOpinions(state.detail.item);
    }
  }

  async function withdrawOpinion(item, reviewer) {
    const reason = window.prompt(`撤回 ${reviewer} 的当前同意（历史保留，通过状态将失效），可填写原因：`, "");
    if (reason === null) return;
    const busyKey = item.id + ":" + reviewer;
    state.busy.set(busyKey, true);
    renderOpinions(item);
    try {
      await withRetry((opts) => Api.post(
        `/api/items/${encodeURIComponent(item.id)}/opinions/${encodeURIComponent(reviewer)}/withdraw`,
        { reason }, opts));
      toast("已撤回：历史保留，该项不再维持通过状态", "warn");
      await refreshAfterMutation(item.id);
    } catch (_) {
      // 保留当前编辑态，用户可重试。
    } finally {
      state.busy.delete(busyKey);
      if (state.selectedId === item.id && state.detail) renderOpinions(state.detail.item);
    }
  }

  async function submitSupplement() {
    if (!state.detail) return;
    const item = state.detail.item;
    const author = $("suppAuthor").value.trim();
    const content = $("suppContent").value.trim();
    if (!content) { toast("补充内容不能为空", "warn"); return; }
    const noteId = (crypto.randomUUID ? crypto.randomUUID() : "n-" + Date.now());
    try {
      await withRetry((opts) => Api.post(
        `/api/items/${encodeURIComponent(item.id)}/supplements`,
        { noteId, author: author || "匿名用户", content }, opts));
      $("suppAuthor").value = "";
      $("suppContent").value = "";
      toast("补充说明已附加到目标条目");
      await refreshAfterMutation(item.id);
    } catch (_) { /* 见 toast */ }
  }

  async function toggleClosed() {
    if (!state.detail) return;
    const item = state.detail.item;
    const next = !item.closed;
    const confirmMsg = next
      ? "关闭会签后将不能新增或修改意见，原始意见仍完整保留。确认关闭？"
      : "重新打开该会签？";
    if (!window.confirm(confirmMsg)) return;
    try {
      await withRetry((opts) => Api.put(
        `/api/items/${encodeURIComponent(item.id)}/closed`,
        { closed: next, actor: "当前用户" }, opts));
      toast(next ? "会签已关闭，原始意见保留且只读" : "会签已重新打开");
      await refreshAfterMutation(item.id);
    } catch (_) { /* 见 toast */ }
  }

  async function createItem() {
    const id = $("newItemId").value.trim();
    const title = $("newItemTitle").value.trim();
    if (!id || !title) { toast("编号和标题不能为空", "warn"); return; }
    try {
      await withRetry((opts) => Api.post("/api/items", { id, title, content: "" }, opts));
      $("newItemId").value = "";
      $("newItemTitle").value = "";
      await loadList();
      selectItem(id);
      toast("审查项已创建");
    } catch (err) {
      if (err.status === 409) toast("编号已存在", "error");
    }
  }

  // ---------- 模式切换与前后台 ----------

  async function syncMode() {
    const data = await Api.get("/api/mode");
    applyMode(data.mode);
  }

  function applyMode(mode) {
    $("modeSelect").value = mode;
    const badge = $("modeBadge");
    const meta = {
      success: ["成功", "badge-success"],
      offline: ["离线", "badge-offline"],
      timeout: ["超时", "badge-timeout"],
    }[mode] || ["成功", "badge-success"];
    badge.textContent = meta[0];
    badge.className = "badge " + meta[1];
  }

  async function switchMode(mode) {
    // 模式控制接口不受离线/超时中间件影响，始终可切回成功。
    await Api.put("/api/mode", { mode });
    applyMode(mode);
    toast(`接口已切换到：${mode === "success" ? "成功" : mode === "offline" ? "离线" : "超时"}`);
    await loadList().catch(() => {});
    if (state.selectedId) selectItem(state.selectedId);
  }

  function bindEvents() {
    $("createBtn").onclick = createItem;
    $("suppBtn").onclick = submitSupplement;
    $("toggleClosedBtn").onclick = toggleClosed;
    $("modeSelect").onchange = (e) => switchMode(e.target.value);
    document.querySelectorAll(".history-tabs .tab").forEach((tab) => {
      tab.onclick = () => {
        document.querySelectorAll(".history-tabs .tab").forEach((t) => t.classList.remove("active"));
        tab.classList.add("active");
        $("historyVersions").hidden = tab.dataset.tab !== "versions";
        $("historyEvents").hidden = tab.dataset.tab !== "events";
      };
    });

    // 回到前台：重新拉取汇总与当前目标；写请求的去重由幂等键保证。
    document.addEventListener("visibilitychange", () => {
      if (document.visibilityState !== "visible") return;
      loadList().catch((err) => toast(err.message, "error"));
      if (state.selectedId) {
        const gen = ++state.detailGeneration;
        Api.get(`/api/items/${encodeURIComponent(state.selectedId)}`)
          .then((data) => {
            if (gen === state.detailGeneration) {
              state.detail = data;
              renderDetail();
            }
          })
          .catch(() => {});
      }
    });
  }

  async function init() {
    bindEvents();
    try {
      await syncMode();
      await loadList();
      if (state.items.length) selectItem(state.items[0].id);
    } catch (err) {
      toast("初始化失败：" + err.message, "error");
    }
  }

  document.addEventListener("DOMContentLoaded", init);
})();
