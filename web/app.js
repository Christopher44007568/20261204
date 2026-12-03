// 页面编排层：负责调用 Go 样例接口、渲染 DOM，并把关键判定委托给 compliance.js 纯逻辑。
(function () {
  const $ = (selector) => document.querySelector(selector);
  const PHASE_TITLES = { demand: "需求环节", contract: "采购合同环节", accept: "验收环节" };
  const PHASE_ORDER = ["demand", "contract", "accept"];

  const state = {
    category: "goods",
    amount: 100000,
    evaluation: null,
    answers: {},
    viewed: new Set(),
    newRequired: new Set(),
    collapsed: new Set(),
    previousRequired: [],
    contract: null,
    filters: {
      A: new Set(["synced", "pending_review", "draft", "rejected"]),
      B: new Set(["synced", "pending_review", "draft", "rejected"]),
    },
  };

  async function api(path, options = {}) {
    const response = await fetch(path, {
      headers: { "Content-Type": "application/json" },
      ...options,
    });
    const payload = await response.json();
    if (!response.ok) {
      throw new Error(payload.error || `接口 ${response.status} 异常`);
    }
    return payload;
  }

  function setMessage(id, text, kind) {
    const node = $(id);
    node.textContent = text || "";
    node.className = kind ? `message ${kind}` : "message";
  }

  async function evaluate() {
    state.category = $("#category").value;
    state.amount = Number($("#amount").value) || 0;
    const payload = await api("/api/rules/evaluate", {
      method: "POST",
      body: JSON.stringify({
        category: state.category,
        amount: state.amount,
        answers: state.answers,
      }),
    });

    // 风险分支变化：新必填项即使在折叠环节也必须进入导航摘要，因此单独标记。
    const added = Compliance.diffRequiredIds(state.previousRequired, payload.requiredIds);
    added.forEach((id) => state.newRequired.add(id));
    state.previousRequired = payload.requiredIds;
    state.evaluation = payload;
    renderQuestionnaire();
  }

  function mergedItems() {
    return state.evaluation.items.map((item) => ({
      ...item,
      answer: state.answers[item.id],
    }));
  }

  function renderQuestionnaire() {
    const evalResult = state.evaluation;
    $("#base-level").textContent = `${evalResult.baseLevel}（${levelLabel(evalResult.baseLevel)}）`;
    $("#risk-score").textContent = `${evalResult.riskScore} 分`;
    $("#risk-level").textContent = `${evalResult.riskLevel}（${evalResult.riskLabel}）`;
    const banner = $("#risk-banner");
    banner.className = `risk-banner level-L${evalResult.riskLevel}`;

    renderNavSummary();

    const phasesNode = $("#phases");
    phasesNode.innerHTML = "";
    const items = mergedItems();
    PHASE_ORDER.forEach((phase) => {
      const phaseItems = items.filter((item) => item.phase === phase && item.visible);
      if (phaseItems.length === 0) {
        return;
      }
      phasesNode.appendChild(renderPhase(phase, phaseItems));
    });
  }

  function levelLabel(level) {
    return { 1: "低风险", 2: "中风险", 3: "高风险" }[level] || "未知";
  }

  function renderNavSummary() {
    const summary = Compliance.buildNavSummary(mergedItems(), Array.from(state.viewed));
    const node = $("#nav-summary");
    node.innerHTML = "";
    if (summary.length === 0) {
      node.innerHTML = '<span class="nav-chip done">当前分支暂无必填项</span>';
      return;
    }
    summary.forEach((entry) => {
      const chip = document.createElement("span");
      chip.className = `nav-chip ${entry.viewed && entry.answered && !entry.missingExplain ? "done" : entry.viewed ? "missing" : "unviewed"}`;
      const isNew = state.newRequired.has(entry.id) ? " · 新必填" : "";
      chip.textContent = `${PHASE_TITLES[entry.phase]} / ${entry.title}${entry.viewed ? "" : " · 未查看"}${isNew}`;
      chip.title = "点击定位到该必填项";
      chip.addEventListener("click", () => focusItem(entry.id, entry.phase));
      node.appendChild(chip);
    });
  }

  function renderPhase(phase, phaseItems) {
    const section = document.createElement("div");
    section.className = `phase ${state.collapsed.has(phase) ? "collapsed" : ""}`;

    const header = document.createElement("div");
    header.className = "phase-header";
    const unviewedCount = phaseItems.filter((item) => !state.viewed.has(item.id)).length;
    const newCount = phaseItems.filter((item) => state.newRequired.has(item.id)).length;
    header.innerHTML = `<span>${PHASE_TITLES[phase]}</span><span>${newCount ? '<span class="badge-new">新必填 ' + newCount + "</span>" : ""} ${unviewedCount ? "未查看 " + unviewedCount : ""}</span>`;
    header.addEventListener("click", () => {
      if (state.collapsed.has(phase)) {
        state.collapsed.delete(phase);
      } else {
        state.collapsed.add(phase);
      }
      renderQuestionnaire();
    });

    const body = document.createElement("div");
    body.className = "phase-body";
    phaseItems.forEach((item) => body.appendChild(renderItem(item)));

    section.appendChild(header);
    section.appendChild(body);
    return section;
  }

  function renderItem(item) {
    const card = document.createElement("div");
    card.className = `item-card ${state.viewed.has(item.id) ? "" : "unviewed"}`;
    card.id = `item-${item.id}`;
    const answer = state.answers[item.id] || { value: "", explain: "" };
    card.innerHTML = `
      <h4>${item.id} · ${item.title}</h4>
      <div class="item-meta">
        <span class="tag required">必填</span>
        <span class="tag ${state.viewed.has(item.id) ? "viewed" : ""}">${state.viewed.has(item.id) ? "已查看" : "未查看"}</span>
        ${item.requiresExplain ? '<span class="tag explain">需附加说明</span>' : ""}
        ${state.newRequired.has(item.id) ? '<span class="tag explain">新必填</span>' : ""}
        <span class="tag">风险分 ${item.score}</span>
      </div>
      <input type="text" data-role="value" placeholder="填写结论，例如：已核对/符合" value="${escapeHTML(answer.value)}" />
      ${item.requiresExplain ? `<div class="explain-block"><label>${escapeHTML(item.explainLabel)}</label><textarea rows="2" data-role="explain" placeholder="该项被风险分支触发，必须补充说明">${escapeHTML(answer.explain || "")}</textarea></div>` : ""}
    `;

    const markViewed = () => {
      if (state.viewed.has(item.id)) {
        return;
      }
      // 只做轻量 DOM 更新，避免全量重渲染导致正在输入的控件失焦。
      state.viewed.add(item.id);
      state.newRequired.delete(item.id);
      card.classList.remove("unviewed");
      const viewedTag = card.querySelector(".tag:not(.required):not(.explain)");
      if (viewedTag) {
        viewedTag.classList.add("viewed");
        viewedTag.textContent = "已查看";
      }
      const newTag = Array.from(card.querySelectorAll(".tag")).find((tag) => tag.textContent === "新必填");
      newTag?.remove();
      renderNavSummary();
    };
    card.addEventListener("focusin", markViewed);
    card.addEventListener("click", markViewed);

    card.querySelector('[data-role="value"]').addEventListener("input", (event) => {
      saveAnswer(item.id, { value: event.target.value, explain: state.answers[item.id]?.explain || "" });
    });
    const explainNode = card.querySelector('[data-role="explain"]');
    if (explainNode) {
      explainNode.addEventListener("input", (event) => {
        const current = state.answers[item.id] || { value: "" };
        saveAnswer(item.id, { value: current.value, explain: event.target.value });
      });
    }
    return card;
  }

  function saveAnswer(id, answer) {
    // 已填写的兼容说明持续保留：仅按 ID 合并，风险分支切换不会清空历史作答。
    state.answers[id] = answer;
    renderNavSummary();
  }

  function escapeHTML(text) {
    return String(text ?? "").replace(/[&<>"']/g, (char) => ({
      "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;",
    }[char]));
  }

  function focusItem(id, phase) {
    state.collapsed.delete(phase);
    renderQuestionnaire();
    state.viewed.add(id);
    state.newRequired.delete(id);
    renderQuestionnaire();
    document.getElementById(`item-${id}`)?.scrollIntoView({ behavior: "smooth", block: "center" });
  }
  function focusItem(id, phase) {
    state.collapsed.delete(phase);
    renderQuestionnaire();
    state.viewed.add(id);
    state.newRequired.delete(id);
    renderQuestionnaire();
    document.getElementById(`item-${id}`)?.scrollIntoView({ behavior: "smooth", block: "center" });
  }

  async function handleJump() {
    const target = Compliance.nextJumpTarget(
      mergedItems(),
      Array.from(state.viewed),
      Array.from(state.collapsed),
    );
    if (!target) {
      setMessage("#questionnaire-message", "所有必填项均已查看，没有可跳过的控制项。", "ok");
      return;
    }
    if (target.expandPhase) {
      state.collapsed.delete(target.expandPhase);
    }
    focusItem(target.id, target.phase);
    setMessage("#questionnaire-message", `已定位未查看必填项：${target.id}。折叠项已自动展开，无法被批量跳转忽略。`, "info");
  }

  async function handleBatchFill() {
    // 批量操作只处理当前可见且符合规则的项；隐藏项与已填写项（含兼容说明）跳过。
    const result = Compliance.batchFillVisible(mergedItems(), state.answers);
    Object.assign(state.answers, result.updated);
    setMessage(
      "#questionnaire-message",
      `批量填写 ${result.processed.length} 项；跳过 ${result.skipped.length} 项（隐藏、选填或已有作答，兼容说明已保留）。`,
      "info",
    );
    await evaluate();
  }

  async function handleSubmit() {
    const local = Compliance.validateSubmission(mergedItems(), Array.from(state.viewed));
    if (!local.allowed) {
      const reasons = [];
      if (local.unviewed.length) reasons.push(`未查看必填项：${local.unviewed.join("、")}`);
      if (local.missing.length) reasons.push(`未作答必填项：${local.missing.join("、")}`);
      if (local.missingExplain.length) reasons.push(`缺少附加说明：${local.missingExplain.join("、")}`);
      setMessage("#questionnaire-message", `提交被拦截：${reasons.join("；")}。跳过查看不能直接提交。`, "error");
      if (local.unviewed.length) {
        focusItem(local.unviewed[0], phaseOf(local.unviewed[0]));
      }
      return;
    }

    const serverResult = await api("/api/rules/submit", {
      method: "POST",
      body: JSON.stringify({
        category: state.category,
        amount: state.amount,
        answers: state.answers,
      }),
    });
    if (!serverResult.allowed) {
      setMessage("#questionnaire-message", `服务端复核未通过：${serverResult.reasons.join("；")}`, "error");
      return;
    }
    setMessage("#questionnaire-message", `问卷已提交，最终风险分支 ${serverResult.riskLevel}。`, "ok");
  }

  function phaseOf(id) {
    const found = state.evaluation.items.find((item) => item.id === id);
    return found ? found.phase : "demand";
  }

  async function loadBusinessKeys() {
    const payload = await api("/api/contracts/business-keys");
    const select = $("#business-key");
    select.innerHTML = "";
    payload.businessKeys.forEach((key) => {
      const option = document.createElement("option");
      option.value = key;
      option.textContent = key;
      select.appendChild(option);
    });
  }

  async function loadContract() {
    const key = $("#business-key").value;
    state.contract = await api(`/api/contracts/${encodeURIComponent(key)}`);
    await loadCheckpoints();
    renderContract();
  }

  async function loadCheckpoints() {
    const key = $("#business-key").value;
    const payload = await api(`/api/contracts/${encodeURIComponent(key)}/checkpoints`);
    const select = $("#checkpoint-select");
    select.innerHTML = "";
    payload.checkpoints.forEach((checkpoint) => {
      const option = document.createElement("option");
      option.value = checkpoint.id;
      option.textContent = `${checkpoint.id} · ${checkpoint.note || "检查点"}`;
      select.appendChild(option);
    });
  }

  function renderContract() {
    const record = state.contract;
    const stats = record.stats;
    $("#contract-status").innerHTML = `
      <div><strong>${escapeHTML(record.title)}</strong>（供应商：${escapeHTML(record.supplier)}）</div>
      <div>记录状态：<span class="status-${record.status}">${escapeHTML(record.statusLabel)}</span></div>
      <div class="stats-row">
        <span class="stat-pill">总计 ${stats.total}</span>
        <span class="stat-pill synced">已同步 ${stats.synced}</span>
        <span class="stat-pill pending">待审草稿 ${stats.pendingReview}</span>
        <span class="stat-pill">草稿 ${stats.draft}</span>
        <span class="stat-pill">已驳回 ${stats.rejected}</span>
      </div>
      <div class="message info">待审草稿不计入“已同步”；回退检查点后统计按快照重算。</div>
    `;
    renderFilterBar("A");
    renderFilterBar("B");
    renderView("A", "#view-a");
    renderView("B", "#view-b");
  }

  function renderFilterBar(viewName) {
    const statuses = [
      ["synced", "已同步"],
      ["pending_review", "待审草稿"],
      ["draft", "草稿"],
      ["rejected", "已驳回"],
    ];
    const bar = $(`#filter-bar-${viewName.toLowerCase()}`);
    bar.innerHTML = "";
    statuses.forEach(([value, label]) => {
      const wrap = document.createElement("label");
      const checkbox = document.createElement("input");
      checkbox.type = "checkbox";
      checkbox.checked = state.filters[viewName].has(value);
      checkbox.addEventListener("change", () => {
        if (checkbox.checked) {
          state.filters[viewName].add(value);
        } else {
          state.filters[viewName].delete(value);
        }
        renderView(viewName, `#view-${viewName.toLowerCase()}`);
      });
      wrap.appendChild(checkbox);
      wrap.appendChild(document.createTextNode(label));
      bar.appendChild(wrap);
    });
  }

  function renderView(viewName, selector) {
    // 两个视图共用同一份底层合同数据；过滤只隐藏当前视图的可见项。
    const view = Compliance.filterContractLines(
      state.contract.lines,
      Array.from(state.filters[viewName]),
    );
    const node = $(selector);
    node.innerHTML = `<div class="message info">可见 ${view.visible.length} / ${view.totalCount}，隐藏 ${view.hiddenCount} 行（底层数据不变）</div>`;
    view.visible.forEach((line) => node.appendChild(renderLine(line)));
  }

  function renderLine(line) {
    const row = document.createElement("div");
    row.className = "line-row";
    const statusOptions = [
      ["draft", "草稿"],
      ["pending_review", "待审草稿"],
      ["synced", "已同步"],
      ["rejected", "已驳回"],
    ];
    row.innerHTML = `
      <div><strong>${escapeHTML(line.id)}</strong> · ${escapeHTML(line.title)}</div>
      <div>金额：¥${Number(line.amount).toLocaleString("zh-CN")} · 类别：${escapeHTML(line.category)}</div>
      <div>当前状态：<span class="status-${line.status}">${escapeHTML(line.statusLabel)}</span>${line.synced ? "（计入已同步）" : "（不计入已同步）"}</div>
    `;
    const select = document.createElement("select");
    statusOptions.forEach(([value, label]) => {
      const option = document.createElement("option");
      option.value = value;
      option.textContent = label;
      if (value === line.status) {
        option.selected = true;
      }
      select.appendChild(option);
    });
    select.addEventListener("change", async () => {
      await api(`/api/contracts/${encodeURIComponent(state.contract.businessKey)}/lines/${encodeURIComponent(line.id)}/status`, {
        method: "POST",
        body: JSON.stringify({ status: select.value }),
      });
      setMessage("#contract-message", `合同行 ${line.id} 状态已更新，同步统计已重算。`, "ok");
      await loadContract();
    });
    row.appendChild(select);
    return row;
  }

  async function handleCreateCheckpoint() {
    const key = $("#business-key").value;
    const checkpoint = await api(`/api/contracts/${encodeURIComponent(key)}/checkpoints`, {
      method: "POST",
      body: JSON.stringify({ note: `界面检查点 ${new Date().toLocaleString("zh-CN")}` }),
    });
    setMessage("#contract-message", `已创建检查点 ${checkpoint.id}，保存当前 ${checkpoint.snapshot.length} 行快照。`, "ok");
    await loadCheckpoints();
  }

  async function handleRollback() {
    const key = $("#business-key").value;
    const checkpointID = $("#checkpoint-select").value;
    if (!checkpointID) {
      setMessage("#contract-message", "没有可回退的检查点。", "error");
      return;
    }
    const result = await api(`/api/contracts/${encodeURIComponent(key)}/rollback/${encodeURIComponent(checkpointID)}`, {
      method: "POST",
      body: JSON.stringify({}),
    });
    state.contract = result.record;
    renderContract();
    setMessage(
      "#contract-message",
      `已回退到 ${checkpointID}：恢复 ${result.restoredLineCount} 行，已同步 ${result.stats.synced}、待审草稿 ${result.stats.pendingReview}，待审草稿未计作已同步。`,
      "ok",
    );
  }

  function bindEvents() {
    $("#category").addEventListener("change", evaluate);
    $("#amount").addEventListener("change", evaluate);
    $("#btn-jump").addEventListener("click", handleJump);
    $("#btn-batch-fill").addEventListener("click", handleBatchFill);
    $("#btn-submit").addEventListener("click", handleSubmit);
    $("#business-key").addEventListener("change", loadContract);
    $("#btn-checkpoint").addEventListener("click", handleCreateCheckpoint);
    $("#btn-rollback").addEventListener("click", handleRollback);
  }

  async function init() {
    bindEvents();
    await Promise.all([evaluate(), loadBusinessKeys()]);
    await loadContract();
  }

  init().catch((error) => {
    setMessage("#questionnaire-message", error.message, "error");
  });
})();
