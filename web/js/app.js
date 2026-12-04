// app.js — URL 跳转策略验证器的界面装配与交互（DOM 渲染 + 事件）。
// 所有来自 URL 的文本一律用 textContent 渲染为纯文本/代码，阻止结果不产生任何可点击链接。
"use strict";

import { PolicyStore } from "./store.js";
import {
  VERDICT_META,
  orderedRules,
  evaluateSample,
  parseURLText,
  sampleImportPackage,
} from "./policy.js";
import { sendProxyRequest, replayProxyRecord, listProxyRecords, sameProxyCore } from "./proxy.js";

const $ = (sel, root = document) => root.querySelector(sel);
const $$ = (sel, root = document) => Array.from(root.querySelectorAll(sel));

function h(tag, props = {}, ...children) {
  const node = document.createElement(tag);
  for (const [key, value] of Object.entries(props)) {
    if (value === null || value === undefined || value === false) continue;
    if (key === "class") node.className = value;
    else if (key === "text") node.textContent = value;
    else if (key === "dataset") Object.assign(node.dataset, value);
    else if (key.startsWith("on") && typeof value === "function") {
      node.addEventListener(key.slice(2).toLowerCase(), value);
    } else if (key === "html") node.innerHTML = value;
    else node.setAttribute(key, value === true ? "" : String(value));
  }
  for (const child of children.flat()) {
    if (child === null || child === undefined || child === false) continue;
    node.appendChild(typeof child === "string" || typeof child === "number" ? document.createTextNode(String(child)) : child);
  }
  return node;
}

function verdictBadge(verdict, extra = "") {
  const meta = VERDICT_META[verdict] || VERDICT_META.allow;
  return h("span", { class: `badge ${verdict} ${extra}`, dataset: { verdict }, text: meta.label });
}

function formatTime(iso) {
  if (!iso) return "";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  return d.toLocaleTimeString("zh-CN", { hour12: false }) + "." + String(d.getMilliseconds()).padStart(3, "0");
}

function describeMatch(m) {
  const user = m.userinfoMode === "none" ? "无用户信息"
    : m.userinfoMode === "present" ? "任意用户信息"
    : m.userinfo ? `用户=${m.userinfo}` : "用户任意";
  return `协议 ${m.scheme || "*"} · 主机 ${m.host || "*"} · 端口 ${m.port || "*"} · ${user} · 路径 ${m.path || "*"}`;
}

const store = new PolicyStore();
const state = {
  selectedId: store.samples.find((s) => s.id === "s-admin-overlap")?.id || store.samples[0].id,
  transient: null, // 立即验证的临时结果
  lastProxy: null,
};

let feedbackTimer = null;
function showFeedback(message, type = "info") {
  const box = $("#feedback");
  box.textContent = message;
  box.className = "feedback" + (type === "error" ? " error" : type === "success" ? " success" : "");
  box.hidden = false;
  clearTimeout(feedbackTimer);
  if (type !== "error") feedbackTimer = setTimeout(() => { box.hidden = true; }, 9000);
}

// ---------- 样例列表（视图 A） ----------
function renderSamples() {
  const list = $("#sampleList");
  list.innerHTML = "";
  for (const sample of store.samples) {
    const result = store.results[sample.id];
    const decision = store.effectiveDecision(sample.id);
    const batchState = store.batch.states[sample.id];
    const row = h("li", {
      class: "sample-row" + (sample.id === state.selectedId && !state.transient ? " selected" : ""),
      dataset: { sampleId: sample.id },
      role: "button", tabindex: "0",
    });
    const head = h("div", { class: "row-head" },
      h("span", { class: "label", text: sample.label }),
      verdictBadge(decision?.verdict || result?.final.verdict || "allow"),
    );
    row.appendChild(head);
    row.appendChild(h("code", { class: "url-text", text: result?.normalized?.canonical || "" }));
    const meta = h("div", { class: "row-meta" });
    if (decision?.locked) meta.appendChild(h("span", { class: "badge locked", text: "已确认" }));
    meta.appendChild(h("span", { class: "hint", style: "margin:0", text: `命中 ${result?.hits.length || 0} 条规则` }));
    if (batchState === "processing") meta.appendChild(h("span", { class: "proc-tag", text: "处理中…" }));
    if (batchState === "done") meta.appendChild(h("span", { class: "proc-tag", text: "本次已处理" }));
    if (batchState === "canceled") meta.appendChild(h("span", { class: "proc-tag canceled", text: "已取消·留依据" }));
    row.appendChild(meta);
    list.appendChild(row);
  }
}

$("#sampleList").addEventListener("click", (ev) => {
  const row = ev.target.closest(".sample-row");
  if (!row) return;
  state.transient = null;
  state.selectedId = row.dataset.sampleId;
  renderAll();
});
$("#sampleList").addEventListener("keydown", (ev) => {
  if (ev.key !== "Enter" && ev.key !== " ") return;
  const row = ev.target.closest(".sample-row");
  if (row) { ev.preventDefault(); row.click(); }
});

// ---------- 验证详情：规范化 + 命中顺序 + 最终结果 ----------
function renderDetail() {
  const host = $("#resultDetail");
  host.innerHTML = "";
  const result = state.transient?.result || store.results[state.selectedId];
  const sample = state.transient ? state.transient.sample : store.samples.find((s) => s.id === state.selectedId);
  if (!result || !sample) {
    host.appendChild(h("p", { class: "hint", text: "在左侧选择一个样例，或在上方输入 URL 后点击「立即验证」。" }));
    return;
  }

  const decision = state.transient ? null : store.effectiveDecision(sample.id);
  const meta = result.normalized;

  const head = h("div", { class: "detail-head" },
    h("strong", { style: "font-size:15px", text: sample.label }),
    h("span", { class: "hint", style: "margin:0", text: `裁决策略：${result.strategy === "strict" ? "阻止优先" : "命中顺序"}` }),
  );
  host.appendChild(head);

  // 最终结果盒：始终展示规则引擎对当前规则集的判定。
  const finalBox = h("div", { class: `final-box ${result.final.verdict}`, dataset: { finalVerdict: result.final.verdict } });
  finalBox.appendChild(h("span", { class: "verdict-big", text: VERDICT_META[result.final.verdict].label }));
  finalBox.appendChild(h("div", { class: "reason", text: "最终结果：" + result.final.reason }));
  host.appendChild(finalBox);

  if (result.strategy === "order" && result.strict.verdict !== result.final.verdict) {
    host.appendChild(h("p", {
      class: "hint",
      text: `重叠提示：若切换为「阻止优先（严格裁决）」，最终结果将是「${VERDICT_META[result.strict.verdict].label}」（${result.strict.ruleName || "默认"}）。`,
    }));
  }

  // 已确认选择（同步不可反向改写）。
  if (decision?.locked) {
    const stale = store.choiceBasisStale(sample.id);
    const lockBox = h("div", { class: "final-box", style: "background:var(--lock-bg);border-color:#d2a8ff" });
    lockBox.appendChild(h("span", { class: "badge locked", text: "已确认选择 · 锁定" }));
    lockBox.appendChild(h("div", { class: "reason", text: `确认判定为「${VERDICT_META[decision.verdict].label}」，依据规则：${decision.ruleName || "默认"}${stale ? "（该依据规则已停用或删除，选择仍保留，可重新确认）" : ""}。同步视图不会反向改写此选择。` }));
    const unlock = h("button", { type: "button", class: "btn", dataset: { action: "unconfirm" }, text: "解除确认" });
    lockBox.appendChild(unlock);
    host.appendChild(lockBox);
  }

  // 规范化结果（纯文本，不可点击）。
  const normBox = h("div", { class: "norm-box" });
  normBox.appendChild(h("div", { class: "hint", style: "margin:0 0 4px", text: "规范化后（先规范化再匹配）：" }));
  normBox.appendChild(h("code", { class: "canonical", dataset: { normalizedUrl: meta.canonical }, text: meta.canonical }));
  const chipRow = h("div");
  const chips = meta.notes.length ? meta.notes : ["已是规范形式，无需归一"];
  for (const note of chips) chipRow.appendChild(h("span", { class: "chip", text: note }));
  normBox.appendChild(chipRow);
  const parts = h("dl", { class: "proxy-result", style: "margin-top:8px" });
  for (const [k, v] of [["协议", meta.scheme || "(空)"], ["主机", meta.host || "(空)"], ["端口", meta.effectivePort || "(默认)"], ["用户信息", meta.userinfo || "(无)"], ["路径", meta.pathname]]) {
    parts.appendChild(h("dt", { text: k }));
    parts.appendChild(h("dd", { text: String(v) }));
  }
  normBox.appendChild(parts);
  host.appendChild(normBox);

  // 命中顺序。
  host.appendChild(h("h3", { style: "font-size:14px;margin:12px 0 2px", text: `命中顺序（${result.hits.length} 条规则命中，按评估先后排列）` }));
  const ol = h("ol", { id: "hitOrder", class: "hit-order", dataset: { hitOrder: "true" } });
  if (result.hits.length === 0) {
    ol.appendChild(h("li", { class: "hint", style: "list-style:none", text: "没有规则命中该 URL。" }));
  }
  result.hits.forEach((hit, index) => {
    const deciding = hit.ruleId === result.final.ruleId;
    const item = h("li", {
      class: "hit-item" + (deciding ? " deciding" : ""),
      dataset: { ruleId: hit.ruleId, action: hit.action, hitIndex: String(index) },
    });
    const top = h("div", { class: "hit-top" });
    top.appendChild(h("span", { class: "hit-index", text: String(index + 1) }));
    top.appendChild(h("span", { class: "hit-name", text: hit.ruleName }));
    top.appendChild(verdictBadge(hit.action));
    if (deciding) top.appendChild(h("span", { class: "decide-tag", text: "生效规则" }));
    if (!state.transient) {
      top.appendChild(h("button", {
        type: "button", class: "icon-btn", dataset: { action: "confirm-hit", ruleId: hit.ruleId },
        text: "采用此判定",
      }));
    }
    item.appendChild(top);
    const checks = h("div", { class: "hit-checks" });
    for (const c of hit.checks) {
      checks.appendChild(h("span", { class: c.ok ? "ok" : "no", text: `✓ ${c.field === "userinfo" ? "用户信息" : c.field === "scheme" ? "协议" : c.field === "host" ? "主机" : c.field === "port" ? "端口" : "路径"}：${c.actual}` }));
    }
    item.appendChild(checks);
    ol.appendChild(item);
  });
  host.appendChild(ol);

  // 操作区。
  if (!state.transient) {
    const actions = h("div", { class: "btn-row" });
    actions.appendChild(h("button", { type: "button", class: "btn primary", dataset: { action: "confirm-final" }, text: "确认最终判定" }));
    if (decision?.locked) {
      actions.appendChild(h("button", { type: "button", class: "btn", dataset: { action: "unconfirm" }, text: "解除已确认选择" }));
    }
    host.appendChild(actions);
  } else {
    const actions = h("div", { class: "btn-row" });
    actions.appendChild(h("button", { type: "button", class: "btn primary", dataset: { action: "add-transient" }, text: "加入样例列表" }));
    actions.appendChild(h("button", { type: "button", class: "btn ghost", style: "border-color:var(--border-strong);color:var(--text)", dataset: { action: "clear-transient" }, text: "清除临时验证" }));
    host.appendChild(actions);
  }
}

$("#resultDetail").addEventListener("click", (ev) => {
  const btn = ev.target.closest("button[data-action]");
  if (!btn) return;
  const action = btn.dataset.action;
  if (action === "confirm-final") {
    store.confirmChoice(state.selectedId);
    showFeedback("已确认当前最终判定；同步两个视图时该选择不会被反向改写。", "success");
    renderAll();
  } else if (action === "confirm-hit") {
    store.confirmChoice(state.selectedId, { ruleId: btn.dataset.ruleId });
    const choice = store.choices[state.selectedId];
    showFeedback(`已确认采用命中规则「${choice.ruleName}」的「${VERDICT_META[choice.verdict].label}」判定。`, "success");
    renderAll();
  } else if (action === "unconfirm") {
    store.unconfirm(state.selectedId);
    showFeedback("已解除确认，恢复为规则引擎的自动判定。");
    renderAll();
  } else if (action === "add-transient") {
    const input = state.transient.sample.input;
    const sample = store.addSampleFromInput(input, `自定义样例 ${store.samples.length}`);
    state.transient = null;
    state.selectedId = sample.id;
    renderAll();
    showFeedback(`已加入样例列表并完成验证：${sample.label}。`, "success");
  } else if (action === "clear-transient") {
    state.transient = null;
    renderAll();
  }
});

// ---------- 规则配置列表 ----------
function renderRules() {
  const list = $("#ruleList");
  list.innerHTML = "";
  const rules = orderedRules(store.rules);
  rules.forEach((rule, index) => {
    const enabled = rule.enabled !== false;
    const row = h("li", { class: "rule-row" + (enabled ? "" : " disabled"), dataset: { ruleId: rule.id } });
    const head = h("div", { class: "rule-head" },
      h("span", { class: "order-no", title: "评估顺序（优先级升序）", text: String(index + 1) }),
      h("span", { class: "rule-name", text: rule.name }),
      verdictBadge(rule.action),
    );
    row.appendChild(head);
    row.appendChild(h("div", { class: "rule-match", text: describeMatch(rule.match || {}) }));
    if (rule.note) row.appendChild(h("p", { class: "hint", style: "margin:4px 0 0", text: rule.note }));

    const tools = h("div", { class: "rule-tools" });
    const toggleLabel = h("label", { class: "switch" });
    const checkbox = h("input", { type: "checkbox", dataset: { toggleRule: rule.id } });
    checkbox.checked = enabled;
    toggleLabel.append(
      checkbox,
      h("span", { class: "switch-state", text: enabled ? "启用中" : "已停用" }),
    );
    tools.appendChild(toggleLabel);
    tools.appendChild(h("button", { type: "button", class: "icon-btn", dataset: { ruleAction: "up", ruleId: rule.id }, title: "提前命中", text: "↑ 上移" }));
    tools.appendChild(h("button", { type: "button", class: "icon-btn", dataset: { ruleAction: "down", ruleId: rule.id }, title: "延后命中", text: "↓ 下移" }));
    tools.appendChild(h("button", { type: "button", class: "icon-btn", dataset: { ruleAction: "edit", ruleId: rule.id }, text: "编辑" }));
    tools.appendChild(h("button", { type: "button", class: "icon-btn", dataset: { ruleAction: "delete", ruleId: rule.id }, text: "删除" }));
    row.appendChild(tools);
    list.appendChild(row);
  });
}

$("#ruleList").addEventListener("change", (ev) => {
  const checkbox = ev.target.closest("input[data-toggle-rule]");
  if (!checkbox) return;
  const id = checkbox.dataset.toggleRule;
  const summary = store.toggleRule(id, checkbox.checked);
  renderRecomputeNotice(summary);
  // 原地更新规则行，避免替换正在操作的复选框；只重渲染受影响的视图。
  const row = checkbox.closest(".rule-row");
  if (row) {
    row.classList.toggle("disabled", !checkbox.checked);
    const stateLabel = row.querySelector(".switch-state");
    if (stateLabel) stateLabel.textContent = checkbox.checked ? "启用中" : "已停用";
  }
  renderSamples();
  renderDetail();
  renderMirror();
  const verdictText = summary.changes
    .filter((c) => c.changed)
    .map((c) => `${c.label}：${VERDICT_META[c.before]?.label || c.before} → ${VERDICT_META[c.after]?.label || c.after}`)
    .join("；");
  showFeedback(
    `规则「${summary.ruleName}」已${checkbox.checked ? "启用" : "禁用"}：只重算 ${summary.affectedIds.length}/${summary.totalSamples} 个受影响样例。` +
    (verdictText ? ` 判定变化：${verdictText}` : " 受影响样例判定未变。"),
  );
});

$("#ruleList").addEventListener("click", (ev) => {
  const btn = ev.target.closest("button[data-rule-action]");
  if (!btn) return;
  const { ruleAction: action, ruleId } = btn.dataset;
  if (action === "up") { store.moveRule(ruleId, -1); renderAll(); }
  else if (action === "down") { store.moveRule(ruleId, 1); renderAll(); }
  else if (action === "edit") openRuleDialog(ruleId);
  else if (action === "delete") {
    const rule = store.ruleById(ruleId);
    if (rule && window.confirm(`确认删除规则「${rule.name}」？`)) {
      store.deleteRule(ruleId);
      renderAll();
      showFeedback(`已删除规则「${rule.name}」并重新计算全部样例。`);
    }
  }
});

function renderRecomputeNotice(summary) {
  const box = $("#recomputeNotice");
  box.innerHTML = "";
  if (!summary) { box.hidden = true; return; }
  box.hidden = false;
  box.appendChild(h("strong", { text: `增量重算范围：${summary.affectedIds.length}/${summary.totalSamples} 个受影响样例（规则「${summary.ruleName}」${summary.enabled ? "启用" : "禁用"}）` }));
  if (summary.changes.length) {
    const line = h("div", { style: "margin-top:4px" });
    for (const change of summary.changes) {
      line.appendChild(h("span", {
        class: "chip",
        text: `${change.label} ${VERDICT_META[change.before]?.label || "—"}→${VERDICT_META[change.after]?.label || "—"}${change.changed ? "（变化）" : ""}`,
      }));
    }
    box.appendChild(line);
  } else {
    box.appendChild(h("div", { style: "margin-top:4px", text: "没有样例命中过该规则，无需重算任何样例。" }));
  }
}

$("#strategySelect").addEventListener("change", (ev) => {
  store.setStrategy(ev.target.value);
  renderAll();
});
$("#defaultActionSelect").addEventListener("change", (ev) => {
  store.setDefaultAction(ev.target.value);
  renderAll();
  showFeedback(`未命中任何规则时的默认动作已设为「${VERDICT_META[ev.target.value].label}」，全部样例已重算。`);
});

// ---------- 规则编辑对话框 ----------
const ruleDialog = $("#ruleDialog");
const userinfoInput = $("#rdUserinfo");
const userinfoModeSelect = $("#rdUserinfoMode");
userinfoModeSelect.addEventListener("change", () => {
  userinfoInput.disabled = userinfoModeSelect.value !== "exact";
});

function openRuleDialog(id) {
  const rule = id ? store.ruleById(id) : null;
  $("#ruleDialogTitle").textContent = rule ? "编辑规则" : "新增规则";
  $("#rdEditId").value = rule?.id || "";
  $("#rdName").value = rule?.name || "";
  $("#rdAction").value = rule?.action || "allow";
  $("#rdPriority").value = rule?.priority ?? 100;
  $("#rdScheme").value = rule?.match?.scheme || "*";
  $("#rdHost").value = rule?.match?.host || "*";
  $("#rdPort").value = rule?.match?.port || "*";
  $("#rdUserinfoMode").value = rule?.match?.userinfoMode || "any";
  $("#rdUserinfo").value = rule?.match?.userinfo || "";
  userinfoInput.disabled = $("#rdUserinfoMode").value !== "exact";
  $("#rdPath").value = rule?.match?.path || "*";
  $("#rdEnabled").checked = rule ? rule.enabled !== false : true;
  $("#rdNote").value = rule?.note || "";
  ruleDialog.showModal();
  $("#rdName").focus();
}
$("#addRule").addEventListener("click", () => openRuleDialog(null));
$("#rdCancel").addEventListener("click", () => ruleDialog.close());
$("#ruleForm").addEventListener("submit", (ev) => {
  ev.preventDefault();
  const name = $("#rdName").value.trim();
  if (!name) { showFeedback("请填写规则名称。", "error"); return; }
  const data = {
    id: $("#rdEditId").value || undefined,
    name,
    action: $("#rdAction").value,
    priority: Number($("#rdPriority").value) || 100,
    enabled: $("#rdEnabled").checked,
    note: $("#rdNote").value.trim(),
    match: {
      scheme: $("#rdScheme").value.trim() || "*",
      host: $("#rdHost").value.trim() || "*",
      port: $("#rdPort").value.trim() || "*",
      userinfoMode: userinfoModeSelect.value,
      userinfo: userinfoInput.value.trim(),
      path: $("#rdPath").value.trim() || "*",
    },
  };
  store.upsertRule(data);
  ruleDialog.close();
  renderAll();
  showFeedback(`规则「${name}」已保存，全部样例按新规则集重新验证。`, "success");
});

// ---------- 样例输入表单 ----------
function readFormInput() {
  const full = $("#fullUrl").value.trim();
  if (full) {
    const parsed = parseURLText(full);
    if (!parsed) return { error: "无法解析完整 URL，请检查协议与主机。" };
    $("#inScheme").value = parsed.scheme || "";
    $("#inHost").value = parsed.host || "";
    $("#inPort").value = parsed.port || "";
    $("#inUserinfo").value = parsed.userinfo || "";
    $("#inPath").value = parsed.path || "/";
    return { input: parsed };
  }
  const input = {
    scheme: $("#inScheme").value.trim(),
    host: $("#inHost").value.trim(),
    port: $("#inPort").value.trim(),
    userinfo: $("#inUserinfo").value.trim(),
    path: $("#inPath").value.trim() || "/",
  };
  if (!input.host && !input.scheme) return { error: "请至少填写主机，或粘贴完整跳转 URL。" };
  return { input };
}

$("#validateInput").addEventListener("click", () => {
  const read = readFormInput();
  if (read.error) { showFeedback(read.error, "error"); return; }
  const result = evaluateSample(
    { id: "__transient__", label: "当前输入", input: read.input },
    store.rules, store.strategy, store.defaultAction,
  );
  state.transient = { sample: { id: "__transient__", label: "当前输入", input: read.input }, result };
  renderDetail();
  $("#detailCard").scrollIntoView({ behavior: "smooth", block: "nearest" });
});

$("#addSample").addEventListener("click", () => {
  const read = readFormInput();
  if (read.error) { showFeedback(read.error, "error"); return; }
  const sample = store.addSampleFromInput(read.input, `自定义样例 ${store.samples.length}`);
  state.transient = null;
  state.selectedId = sample.id;
  $("#fullUrl").value = "";
  renderAll();
  const verdict = store.results[sample.id].final.verdict;
  showFeedback(`样例「${sample.label}」已添加，验证结果：${VERDICT_META[verdict].label}。`, "success");
});

$("#inputCard").addEventListener("keydown", (ev) => {
  if (ev.key === "Enter" && ev.target.tagName === "INPUT") {
    ev.preventDefault();
    $("#validateInput").click();
  }
});

// ---------- 视图 B 同步镜像 ----------
function renderMirror() {
  const list = $("#mirrorList");
  list.innerHTML = "";
  for (const sample of store.samples) {
    const item = store.viewB.items[sample.id];
    if (!item) continue;
    const row = h("li", { class: "mirror-row", dataset: { sampleId: sample.id }, role: "button", tabindex: "0" });
    const head = h("div", { class: "row-head" },
      h("span", { class: "label", text: sample.label }),
      h("span", { style: "display:flex;gap:4px;align-items:center" },
        verdictBadge(item.verdict),
        item.locked ? h("span", { class: "badge locked", text: "已确认" }) : null,
      ),
    );
    row.appendChild(head);
    const stale = item.locked && store.choiceBasisStale(sample.id);
    row.appendChild(h("div", {
      class: "meta",
      text: `依据：${item.ruleName || "未命中默认"} · ${item.locked ? "确认选择已锁定，同步不改写" : "来自视图 A 最新响应"} · ${formatTime(item.syncedAt)}${stale ? " · 依据规则已停用/删除" : ""}`,
    }));
    list.appendChild(row);
  }
  $("#syncMeta").textContent = store.viewB.syncCount === 0
    ? `基线已就绪 · ${store.samples.length} 条响应待同步`
    : `上次同步 ${formatTime(store.viewB.syncedAt)} · 第 ${store.viewB.syncCount} 次`;
}

function syncTwoViews() {
  const entry = store.syncViews();
  renderAll();
  showFeedback(
    `同步完成：${entry.updated.length} 条按视图 A 最新响应更新；${entry.preserved.length} 条已确认选择保持不变；` +
    `${entry.oldCount} 条旧响应已归入「跳转策略验证历史区」。`,
    "success",
  );
}
$("#syncViews").addEventListener("click", syncTwoViews);

$("#mirrorList").addEventListener("click", (ev) => {
  const row = ev.target.closest(".mirror-row");
  if (!row) return;
  state.transient = null;
  state.selectedId = row.dataset.sampleId;
  renderAll();
  $("#detailCard").scrollIntoView({ behavior: "smooth", block: "nearest" });
});

// ---------- 历史区（旧响应归档 + 取消留痕 + 导入事件） ----------
const HIST_KIND_LABEL = { sync: "视图同步·旧响应", cancel: "取消留痕", import: "规则导入" };

function renderHistory() {
  const list = $("#historyList");
  list.innerHTML = "";
  if (!store.history.length) {
    list.appendChild(h("li", { class: "hint", text: "暂无历史：点击「同步两个视图」后，被替换的旧响应会归档到这里。" }));
    return;
  }
  for (const entry of store.history) {
    const details = h("details");
    const summary = h("summary");
    summary.appendChild(h("span", { class: "badge neutral", text: HIST_KIND_LABEL[entry.kind] || entry.kind }));
    summary.appendChild(h("span", { text: entry.title }));
    summary.appendChild(h("span", { class: "hist-at", text: formatTime(entry.at) }));
    details.appendChild(summary);
    details.appendChild(buildHistorySnapshot(entry));
    list.appendChild(h("li", { class: "history-entry", dataset: { historyId: entry.id } }, details));
  }
}

function buildHistorySnapshot(entry) {
  const wrap = h("div", { class: "history-snapshot" });
  if (entry.kind === "sync") {
    const table = h("table", { class: "snap-table" });
    table.appendChild(h("thead", {}, h("tr", {},
      h("th", { text: "样例" }), h("th", { text: "旧判定" }), h("th", { text: "依据规则" }), h("th", { text: "状态" }))));
    const tbody = h("tbody");
    const items = Object.values(entry.snapshot || {});
    if (!items.length) tbody.appendChild(h("tr", {}, h("td", { colspan: "4", text: "（无旧响应）" })));
    for (const item of items) {
      const tr = h("tr");
      tr.appendChild(h("td", { text: item.label || item.sampleId }));
      const tdVerdict = h("td");
      tdVerdict.appendChild(verdictBadge(item.verdict));
      tr.appendChild(tdVerdict);
      tr.appendChild(h("td", { text: item.ruleName || "默认" }));
      tr.appendChild(h("td", { text: item.locked ? "已确认（未被改写）" : "自动响应" }));
      tbody.appendChild(tr);
    }
    table.appendChild(tbody);
    wrap.appendChild(table);
  } else if (entry.kind === "cancel" && entry.basis?.items) {
    const table = h("table", { class: "snap-table" });
    table.appendChild(h("thead", {}, h("tr", {},
      h("th", { text: "对象" }), h("th", { text: "处理状态" }), h("th", { text: "判定" }), h("th", { text: "规范化 URL 依据" }))));
    const tbody = h("tbody");
    for (const item of entry.basis.items) {
      const tr = h("tr");
      tr.appendChild(h("td", { text: item.label }));
      tr.appendChild(h("td", { text: { done: "已处理", canceled: "已取消", waiting: "未处理" }[item.state] || item.state }));
      const tdV = h("td");
      if (item.verdict) tdV.appendChild(verdictBadge(item.verdict));
      else tdV.appendChild(document.createTextNode("—"));
      tr.appendChild(tdV);
      tr.appendChild(h("td", {}, h("code", { text: item.canonical || "(无)" })));
      tbody.appendChild(tr);
    }
    table.appendChild(tbody);
    wrap.appendChild(table);
  } else if (entry.kind === "import") {
    wrap.appendChild(h("p", {
      class: "hint", style: "margin:4px 0",
      text: `新增 ${entry.added || 0} 条；覆盖 ${entry.overwritten || 0} 条；跳过 ${entry.skipped || 0} 条。`,
    }));
  }
  return wrap;
}

// ---------- 批量验证 + 取消保留依据 ----------
const BATCH_STEP_MS = 260;
const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));

function updateBatchUI() {
  const batch = store.batch;
  $("#runBatch").disabled = batch.running;
  $("#cancelBatch").disabled = !batch.running;
  const pct = batch.total ? Math.round((batch.done / batch.total) * 100) : 0;
  $("#batchBar").style.width = pct + "%";
  const statusText = { idle: "空闲", running: `处理中：${batch.done}/${batch.total}`, canceled: "已取消（依据已保留）", done: "全部完成" }[batch.status] || batch.status;
  $("#batchStatus").textContent = statusText;
  $("#batchProgressText").textContent = batch.running
    ? `正在处理：${batch.currentId ? store.samples.find((s) => s.id === batch.currentId)?.label || batch.currentId : "…"}（${batch.done}/${batch.total}）。可点击「取消处理」。`
    : `共 ${batch.total} 个样例。处理过程中可取消，取消后保留每个对象的状态依据。`;
}

$("#runBatch").addEventListener("click", async () => {
  if (store.batch.running) return;
  store.beginBatch();
  state.cancelRequested = false;
  renderAll();
  for (const sample of store.samples) {
    if (store.batch.cancelled) break;
    store.markProcessing(sample.id);
    updateBatchUI();
    renderSamples();
    await sleep(BATCH_STEP_MS);
    if (store.batch.cancelled) {
      store.markCurrentCanceled(sample.id);
      break;
    }
    store.processOne(sample.id);
    renderAll();
    updateBatchUI();
  }
  const summary = store.finishBatch();
  renderAll();
  renderCancelBasis();
  updateBatchUI();
  if (summary.canceled) {
    showFeedback(`处理已取消：已完成 ${summary.basis.processed}/${store.samples.length} 个对象；全部对象的状态依据保留在下方「取消处理 · 状态依据保留」区与历史区。`, "error");
    const panel = $("#cancelBasisPanel");
    panel.hidden = false;
    panel.scrollIntoView({ behavior: "smooth", block: "start" });
  } else {
    showFeedback(`批量验证完成：${store.samples.length} 个样例全部处理。`, "success");
  }
});

$("#cancelBatch").addEventListener("click", () => {
  store.requestCancel();
  $("#batchStatus").textContent = "正在取消…";
});

function renderCancelBasis() {
  const panel = $("#cancelBasisPanel");
  const basis = store.cancelBasis;
  if (!basis) { panel.hidden = true; return; }
  panel.hidden = false;
  $("#cancelBasisSummary").textContent =
    `取消时间 ${formatTime(basis.at)}；本次已处理 ${basis.processed}/${basis.items.length} 个对象。以下为每个对象保留的状态依据（输入组件、规范化 URL、判定与命中规则）：`;
  const list = $("#cancelBasisList");
  list.innerHTML = "";
  const stateLabel = { done: ["已处理 · 保留结果依据", "done"], canceled: ["已取消 · 保留当前依据", "canceled"], waiting: ["未处理 · 保留原状态", "waiting"] };
  for (const item of basis.items) {
    const [label, cls] = stateLabel[item.state] || [item.state, "waiting"];
    const card = h("li", { class: "basis-item" });
    card.appendChild(h("div", {},
      h("span", { class: `state ${cls}`, text: label }),
      document.createTextNode(` · ${item.label}`),
    ));
    if (item.verdict) card.appendChild(h("div", { style: "margin-top:4px" }, verdictBadge(item.verdict)));
    card.appendChild(h("code", { text: item.canonical || "(无规范化 URL)" }));
    card.appendChild(h("div", { class: "hint", style: "margin:2px 0 0", text: item.basis }));
    list.appendChild(card);
  }
}

// ---------- Go 请求代理面板 ----------
const OUTCOME_LABEL = { success: "成功", timeout: "超时", offline: "离线" };
const outcomeBadgeClass = (outcome) =>
  outcome === "success" ? "allow" : outcome === "timeout" ? "warn" : "block";

function renderProxyResult(res) {
  const box = $("#proxyResult");
  box.innerHTML = "";
  if (!res) { box.appendChild(h("p", { class: "hint", text: "尚未发送请求。" })); return; }
  const dl = h("dl");
  const rows = [
    ["记录 ID", res.recordId || "—"],
    ["接口模式", res.mode || "—"],
    ["结果", `${res.outcome || "—"}（${OUTCOME_LABEL[res.outcome] || res.outcome}）`],
    ["HTTP 状态", String(res.status ?? "—")],
    ["耗时", `${res.elapsedMs ?? 0} ms`],
    ["时间", formatTime(res.at)],
    ["结果哈希", res.hash || "—"],
  ];
  if (res.location) rows.push(["跳转 Location（纯文本）", res.location]);
  if (res.error) rows.push(["错误", res.error]);
  if (res.body) rows.push(["上游响应体", res.body]);
  if (res.replayed) rows.push(["回放标记", `回放于 ${formatTime(res.replayedAt)}`]);
  for (const [key, value] of rows) {
    dl.appendChild(h("dt", { text: key }));
    dl.appendChild(h("dd", { text: String(value) }));
  }
  box.appendChild(dl);

  // 成功代理返回的 302 Location 直接进入策略引擎验证（阻止时同样只显示文本）。
  state.proxyEval = null;
  state.proxyInput = null;
  if (res.outcome === "success" && res.location) {
    const parsed = parseURLText(res.location);
    if (parsed) {
      const result = evaluateSample(
        { id: "__proxy__", label: "代理回流", input: parsed },
        store.rules, store.strategy, store.defaultAction,
      );
      state.proxyEval = result;
      state.proxyInput = parsed;
      const line = h("div", { class: "btn-row", style: "margin-top:8px" });
      line.appendChild(h("span", { class: "hint", style: "margin:0", text: "代理回流 URL 策略验证：" }));
      line.appendChild(verdictBadge(result.final.verdict));
      line.appendChild(h("span", {
        class: "hint", style: "margin:0",
        text: `命中 ${result.hits.length} 条：${result.hits.map((x) => x.ruleName).join("、") || "无"}；最终「${VERDICT_META[result.final.verdict].label}」`,
      }));
      line.appendChild(h("button", { type: "button", class: "icon-btn", dataset: { action: "view-proxy-detail" }, text: "在详情查看命中顺序" }));
      box.appendChild(line);
    }
  }
}

function renderReplayCompare(original, replay) {
  const cmp = $("#replayCompare");
  const same = sameProxyCore(original, replay);
  cmp.hidden = false;
  cmp.className = "replay-compare " + (same ? "match" : "mismatch");
  cmp.textContent = same
    ? `回放同一结果 ✓：核心结果与首次完全一致（recordId=${replay.recordId}，哈希 ${replay.hash}）。`
    : "回放结果与首次记录不一致，请检查 Go 代理记录。";
  return same;
}

async function loadProxyRecords() {
  const ul = $("#proxyRecords");
  ul.innerHTML = "";
  const resp = await listProxyRecords();
  if (!resp.ok) {
    ul.appendChild(h("li", { class: "hint", text: "代理记录不可用：Go 服务未启动或接口异常。" }));
    return;
  }
  const records = resp.data.records || [];
  if (!records.length) {
    ul.appendChild(h("li", { class: "hint", text: "暂无代理记录，发送一次请求后可在此回放。" }));
    return;
  }
  for (const rec of records.slice(0, 8)) {
    const li = h("li", { class: "record-item" });
    li.appendChild(h("span", { class: `badge ${outcomeBadgeClass(rec.outcome)}`, text: OUTCOME_LABEL[rec.outcome] || rec.outcome }));
    li.appendChild(h("span", { class: "rec-id", text: `${rec.recordId} · ${formatTime(rec.at)}` }));
    li.appendChild(h("button", { type: "button", class: "icon-btn", dataset: { replayRecord: rec.recordId }, text: "回放" }));
    ul.appendChild(li);
  }
}

$("#proxySend").addEventListener("click", async () => {
  const mode = $("#proxyMode").value;
  const location = $("#proxyLocation").value.trim();
  const btn = $("#proxySend");
  btn.disabled = true;
  $("#replayCompare").hidden = true;
  $("#proxyResult").innerHTML = "";
  $("#proxyResult").appendChild(h("p", { class: "hint", text: "Go 代理请求中…（超时模式约 0.9 秒返回）" }));
  try {
    const resp = await sendProxyRequest(mode, location);
    if (!resp.ok) {
      renderProxyResult(resp.data);
      showFeedback(`代理请求失败：${resp.data?.error || resp.status}`, "error");
    } else {
      state.lastProxy = resp.data;
      renderProxyResult(resp.data);
      $("#proxyReplay").disabled = false;
      const ok = resp.data.outcome === "success";
      showFeedback(
        `Go 代理切换到「${OUTCOME_LABEL[resp.data.outcome]}」：HTTP ${resp.data.status}，${resp.data.elapsedMs}ms，记录 ${resp.data.recordId}。`,
        ok ? "success" : "error",
      );
    }
    await loadProxyRecords();
  } catch (err) {
    $("#proxyResult").innerHTML = "";
    $("#proxyResult").appendChild(h("p", {
      class: "hint", style: "color:var(--block)",
      text: "无法连接 Go 请求代理：请在仓库根目录运行 `go run ./server`（默认 http://127.0.0.1:8791）。",
    }));
    showFeedback("代理连接失败：" + err.message, "error");
  } finally {
    btn.disabled = false;
  }
});

$("#proxyReplay").addEventListener("click", async () => {
  const target = state.lastProxy;
  if (!target) return;
  const resp = await replayProxyRecord(target.recordId);
  if (!resp.ok) { showFeedback("回放失败：" + (resp.data?.error || resp.status), "error"); return; }
  renderProxyResult(resp.data);
  const same = renderReplayCompare(target, resp.data);
  showFeedback(same ? "回放完成：与首次结果完全一致。" : "回放结果不一致。", same ? "success" : "error");
  await loadProxyRecords();
});

$("#proxyRecords").addEventListener("click", async (ev) => {
  const btn = ev.target.closest("button[data-replay-record]");
  if (!btn) return;
  const recordId = btn.dataset.replayRecord;
  const resp = await replayProxyRecord(recordId);
  if (!resp.ok) { showFeedback("回放失败：" + (resp.data?.error || resp.status), "error"); return; }
  const listResp = await listProxyRecords();
  const original = (listResp.data.records || []).find((r) => r.recordId === recordId) || resp.data;
  state.lastProxy = original;
  $("#proxyReplay").disabled = false;
  renderProxyResult(resp.data);
  const same = renderReplayCompare(original, resp.data);
  showFeedback(same ? `记录 ${recordId} 回放一致。` : `记录 ${recordId} 回放不一致。`, same ? "success" : "error");
});

$("#proxyResult").addEventListener("click", (ev) => {
  const btn = ev.target.closest('button[data-action="view-proxy-detail"]');
  if (!btn || !state.proxyEval) return;
  state.transient = {
    sample: { id: "__proxy__", label: "代理回流跳转", input: state.proxyInput || {} },
    result: state.proxyEval,
  };
  renderDetail();
  $("#detailCard").scrollIntoView({ behavior: "smooth", block: "nearest" });
});

// ---------- 总渲染与启动 ----------
function renderAll() {
  renderSamples();
  renderRules();
  renderDetail();
  renderMirror();
  renderHistory();
  updateBatchUI();
  renderCancelBasis();
}

renderAll();
loadProxyRecords();

// ---------- 规则导入：冲突逐项确认 ----------
const importDialog = $("#importDialog");

function conflictSide(title, rule) {
  const side = h("div", { class: "conflict-side" });
  const line = h("div", { style: "display:flex;align-items:center;gap:6px;flex-wrap:wrap" });
  line.appendChild(verdictBadge(rule.action));
  line.appendChild(document.createTextNode(`${rule.name}（优先级 ${rule.priority}）`));
  side.appendChild(h("h4", { text: title }));
  side.appendChild(line);
  side.appendChild(h("code", { text: describeMatch(rule.match || {}) }));
  return side;
}

function renderImportStatus() {
  const plan = store.importPlan;
  const status = $("#importPlanStatus");
  if (!plan) { status.textContent = ""; return; }
  const progress = store.importProgress();
  status.style.color = plan.invalid.length ? "var(--warn)" : "var(--muted)";
  status.textContent =
    `解析完成：全新规则 ${plan.fresh.length} 条；冲突 ${plan.conflicts.length} 条；无效 ${plan.invalid.length} 条。` +
    `冲突确认进度：${progress.confirmed}/${progress.total}（冲突需逐项确认后才能导入）。`;
}

function renderConflictList() {
  const list = $("#conflictList");
  list.innerHTML = "";
  const plan = store.importPlan;
  if (!plan) return;
  if (!plan.conflicts.length) {
    list.appendChild(h("p", { class: "hint", text: "没有与现有规则冲突的项，可直接执行导入。" }));
  }
  for (const conflict of plan.conflicts) {
    const row = h("div", {
      class: "conflict-row" + (conflict.confirmed ? " confirmed" : ""),
      dataset: { conflictKey: conflict.key },
    });
    row.appendChild(h("div", {},
      h("strong", { text: `冲突项：${conflict.incoming.name}` }),
      h("span", { class: "hint", style: "margin-left:8px", text: `命中原因：${conflict.reasons.join("；")}` }),
    ));
    const compare = h("div", { class: "conflict-compare" });
    compare.appendChild(conflictSide("现有规则", conflict.existing));
    compare.appendChild(conflictSide("导入规则", conflict.incoming));
    row.appendChild(compare);

    const actions = h("div", { class: "conflict-actions" });
    const radioName = `conflict-res-${conflict.key.replace(/[^a-zA-Z0-9_-]/g, "_")}`;
    for (const [value, label] of [["overwrite", "覆盖现有规则"], ["skip", "保留现有（跳过导入）"]]) {
      const labelEl = h("label");
      const radio = h("input", { type: "radio", name: radioName, value, dataset: { resolution: conflict.key } });
      radio.checked = conflict.resolution === value;
      labelEl.append(radio, document.createTextNode(label));
      actions.appendChild(labelEl);
    }
    actions.appendChild(h("button", {
      type: "button", class: "btn", dataset: { confirmConflict: conflict.key },
      text: conflict.confirmed ? "已确认 ✓" : "确认此项",
    }));
    actions.appendChild(h("span", {
      class: `conflict-state ${conflict.confirmed ? "ok" : "pending"}`,
      text: conflict.confirmed
        ? `已逐项确认：${conflict.resolution === "overwrite" ? "覆盖导入" : "保留现有"}`
        : "待逐项确认",
    }));
    row.appendChild(actions);
    list.appendChild(row);
  }
}

function updateImportCommit() {
  const plan = store.importPlan;
  const progress = store.importProgress();
  $("#commitImport").disabled = !(plan && progress.confirmed === progress.total);
  renderImportStatus();
}

function parseImportPlan() {
  const raw = $("#importText").value;
  const status = $("#importPlanStatus");
  const plan = store.buildImportPlan(raw);
  $("#conflictList").innerHTML = "";
  if (plan.error) {
    store.cancelImport();
    status.style.color = "var(--block)";
    status.textContent = "解析失败：" + plan.error;
    $("#commitImport").disabled = true;
    return;
  }
  renderConflictList();
  updateImportCommit();
}

$("#importRules").addEventListener("click", () => {
  importDialog.showModal();
  if (!$("#importText").value) {
    $("#importPlanStatus").textContent = "可粘贴规则 JSON，或点击「载入示例冲突包」体验逐项确认。";
  }
});
$("#cancelImport").addEventListener("click", () => importDialog.close());
importDialog.addEventListener("close", () => store.cancelImport());
$("#loadImportSample").addEventListener("click", () => {
  $("#importText").value = JSON.stringify(sampleImportPackage(), null, 2);
  parseImportPlan();
});
$("#importFile").addEventListener("change", (ev) => {
  const file = ev.target.files?.[0];
  if (!file) return;
  const reader = new FileReader();
  reader.onload = () => {
    $("#importText").value = String(reader.result || "");
    parseImportPlan();
  };
  reader.readAsText(file);
});
$("#parseImport").addEventListener("click", parseImportPlan);

$("#conflictList").addEventListener("change", (ev) => {
  const radio = ev.target.closest("input[data-resolution]");
  if (!radio) return;
  store.setConflictResolution(radio.dataset.resolution, radio.value);
  // 选择处理方式会使该项的“已确认”失效；原地更新状态，保留被点击的单选框。
  const row = radio.closest(".conflict-row");
  if (row) {
    row.classList.remove("confirmed");
    const state = row.querySelector(".conflict-state");
    if (state) {
      state.className = "conflict-state pending";
      state.textContent = "待逐项确认";
    }
    const confirmBtn = row.querySelector("button[data-confirm-conflict]");
    if (confirmBtn) confirmBtn.textContent = "确认此项";
  }
  updateImportCommit();
});

$("#conflictList").addEventListener("click", (ev) => {
  const btn = ev.target.closest("button[data-confirm-conflict]");
  if (!btn) return;
  try {
    store.confirmConflict(btn.dataset.confirmConflict);
    renderConflictList();
    updateImportCommit();
    showFeedback("该冲突项已逐项确认。");
  } catch (err) {
    showFeedback(err.message, "error");
  }
});

$("#commitImport").addEventListener("click", () => {
  try {
    const result = store.commitImport();
    importDialog.close();
    renderAll();
    showFeedback(
      `规则导入完成：新增 ${result.added} 条，覆盖 ${result.overwritten} 条，跳过 ${result.skipped} 条；已重算全部样例并写入历史区。`,
      "success",
    );
  } catch (err) {
    showFeedback(err.message, "error");
  }
});

// ---------- 导出 / 重置 ----------
$("#exportRules").addEventListener("click", () => {
  const payload = { exportedAt: new Date().toISOString(), rules: store.rules };
  const blob = new Blob([JSON.stringify(payload, null, 2)], { type: "application/json" });
  const url = URL.createObjectURL(blob);
  const anchor = document.createElement("a");
  anchor.href = url;
  anchor.download = "redirect-policy-rules.json";
  document.body.appendChild(anchor);
  anchor.click();
  anchor.remove();
  URL.revokeObjectURL(url);
  showFeedback("已导出当前规则集 JSON（不含任何跳转链接导航）。", "success");
});

$("#resetDemo").addEventListener("click", () => {
  if (window.confirm("重置为内置演示数据？当前规则调整、确认选择与历史将被清空。")) {
    window.location.reload();
  }
});
