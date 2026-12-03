// 数据集发布检查界面：主逻辑。
import {
  CHECKS, FIELDS, FIELD_LABELS, ALLOWED_LICENSES, SENSITIVITY_LEVELS,
  initialConfirmations, applyFieldChanges, diffFields,
  mergeDrafts, applyResolutions, canPublish,
} from "./rules.js";
import { SAMPLE_DATASETS, maxPublishedVersion } from "./data.js";
import {
  loadShared, saveShared, resetShared,
  beginRound, loadRound, saveRound, destroyRound, tabId,
} from "./store.js";
import { fetchVersion } from "./api.js";

const $ = (sel) => document.querySelector(sel);
const el = (tag, cls, text) => {
  const n = document.createElement(tag);
  if (cls) n.className = cls;
  if (text !== undefined) n.textContent = text;
  return n;
};

const state = {
  datasetId: null,
  round: null,          // 本轮会话状态（sessionStorage）
  draft: null,          // 工作草稿
  lastApplied: null,    // 上次应用失效传播时的草稿快照
  shared: null,         // 共享存储快照
  remoteVersion: null,  // 数据模拟器最近一次响应
  log: [],
};

function logLine(msg) {
  const line = `[${new Date().toLocaleTimeString()}] ${msg}`;
  state.log.unshift(line);
  const box = $("#log");
  box.innerHTML = "";
  state.log.slice(0, 30).forEach((l) => box.appendChild(el("div", "log-line", l)));
}

function meta(datasetId) {
  return SAMPLE_DATASETS.find((d) => d.id === datasetId);
}

// ---------- 进入 / 退出 ----------

function enter(datasetId) {
  state.datasetId = datasetId;
  state.shared = loadShared();
  state.round = beginRound(datasetId);
  state.round.confirmations = initialConfirmations();
  saveRound(state.round);
  const committed = state.shared.datasets[datasetId].committed;
  state.draft = JSON.parse(JSON.stringify(committed));
  state.lastApplied = JSON.parse(JSON.stringify(committed));
  state.remoteVersion = null;
  logLine(`进入数据集发布检查界面，开启 ${state.round.roundId}（基线修订 r${state.round.baseRevision}）`);
  render();
}

function exit() {
  if (state.round) {
    logLine(`退出界面，销毁 ${state.round.roundId} 的专属状态（确认进度随之清除）`);
    destroyRound();
  }
  state.datasetId = null;
  state.round = null;
  state.draft = null;
  render();
}

// 关闭标签页 / 刷新时销毁本轮专属状态。
window.addEventListener("pagehide", () => destroyRound());

// 其他标签页写入共享存储时同步刷新（冲突、历史包等）。
window.addEventListener("storage", (e) => {
  if (e.key && e.key.startsWith("release-check:shared") && state.datasetId) {
    state.shared = loadShared();
    logLine("检测到另一标签页的共享状态更新，已刷新");
    render();
  }
});

// ---------- 编辑与失效传播 ----------

function applyEdits() {
  const changed = diffFields(state.lastApplied, state.draft);
  if (changed.length === 0) {
    logLine("草稿没有变化");
    return;
  }
  const result = applyFieldChanges(state.round.confirmations, changed);
  const { invalidated, kept } = result;
  state.round.confirmations = result.confirmations;
  saveRound(state.round);
  state.lastApplied = JSON.parse(JSON.stringify(state.draft));
  const names = changed.map((f) => FIELD_LABELS[f]).join("、");
  const inv = invalidated.map((id) => CHECKS.find((c) => c.id === id).title);
  const kep = kept.map((id) => CHECKS.find((c) => c.id === id).title);
  logLine(`字段变化：${names} → 失效检查：${inv.length ? inv.join("、") : "无"}；保留确认：${kep.length ? kep.join("、") : "无"}`);
  render();
}

// ---------- 检查与确认 ----------

async function runCheck(checkId) {
  const check = CHECKS.find((c) => c.id === checkId);
  const ds = state.shared.datasets[state.datasetId];
  const context = { maxPublishedVersion: maxPublishedVersion({ history: ds.history }) };
  if (checkId === "version-check") {
    const resp = await fetchVersion(state.datasetId, Number(state.draft.version));
    state.remoteVersion = resp;
    context.remoteVersion = resp;
    if (resp.requestId) {
      logLine(`数据模拟器响应 requestId=${resp.requestId}（身份${resp.identityPreserved ? "已保留" : "未保留"}）`);
    }
  }
  const result = check.run(state.draft, context);
  state.round.confirmations[checkId] = result.ok
    ? { status: "passed", problems: [] }
    : { status: "failed", problems: result.problems };
  saveRound(state.round);
  logLine(`运行「${check.title}」：${result.ok ? "通过" : "未通过 - " + result.problems.join("；")}`);
  render();
}

function confirmCheck(checkId) {
  const cur = state.round.confirmations[checkId];
  if (cur?.status !== "passed") return;
  state.round.confirmations[checkId] = { status: "confirmed", confirmedAt: new Date().toISOString() };
  saveRound(state.round);
  const check = CHECKS.find((c) => c.id === checkId);
  logLine(`已确认「${check.title}」`);
  render();
}

// ---------- 保存（含多标签页冲突检测） ----------

function saveDraft() {
  const shared = loadShared();
  const ds = shared.datasets[state.datasetId];
  if (ds.revision === state.round.baseRevision) {
    ds.committed = JSON.parse(JSON.stringify(state.draft));
    ds.revision += 1;
    commitCleanup(ds);
    saveShared(shared);
    state.shared = shared;
    rebaseRound(ds);
    logLine(`已保存草稿（r${ds.revision}），无冲突`);
  } else {
    const { merged, conflicts } = mergeDrafts(state.round.baseDraft, state.draft, ds.committed);
    if (conflicts.length > 0) {
      ds.conflicts = conflicts.map((c) => ({ ...c, roundId: state.round.roundId, tabId: tabId() }));
      ds.pendingMerged = merged;
      saveShared(shared);
      state.shared = shared;
      logLine(`检测到 ${conflicts.length} 个字段级冲突，发布已阻塞，等待选定解决方案`);
    } else {
      ds.committed = merged;
      ds.revision += 1;
      commitCleanup(ds);
      saveShared(shared);
      state.shared = shared;
      rebaseRound(ds);
      logLine(`另一标签页已先行提交，本页修改自动合并（r${ds.revision}）`);
    }
  }
  render();
}

function commitCleanup(ds) {
  ds.conflicts = [];
  delete ds.pendingMerged;
}

function rebaseRound(ds) {
  state.round.baseRevision = ds.revision;
  state.round.baseDraft = JSON.parse(JSON.stringify(ds.committed));
  saveRound(state.round);
}

// ---------- 冲突解决 / 发布 / 撤回 ----------

function resolveConflicts() {
  const shared = loadShared();
  const ds = shared.datasets[state.datasetId];
  const conflicts = ds.conflicts || [];
  if (conflicts.length === 0) return;
  const resolutions = {};
  for (const c of conflicts) {
    const picked = document.querySelector(`input[name="resolve-${c.field}"]:checked`);
    if (!picked) {
      logLine(`字段「${c.label}」尚未选定，无法解决冲突`);
      return;
    }
    resolutions[c.field] = picked.value;
  }
  const final = applyResolutions(ds.pendingMerged, conflicts, resolutions);
  ds.committed = final;
  ds.revision += 1;
  commitCleanup(ds);
  saveShared(shared);
  state.shared = shared;
  state.draft = JSON.parse(JSON.stringify(final));
  state.lastApplied = JSON.parse(JSON.stringify(final));
  rebaseRound(ds);
  logLine(`冲突已解决并提交（r${ds.revision}），可以重新运行检查并发布`);
  render();
}

function publish() {
  const shared = loadShared();
  const ds = shared.datasets[state.datasetId];
  const gate = canPublish(state.round.confirmations, ds.conflicts, ds.status);
  if (!gate.ok) {
    logLine(`发布被拒绝：${gate.reason}`);
    render();
    return;
  }
  if (JSON.stringify(ds.committed) !== JSON.stringify(state.lastApplied)) {
    logLine("存在未保存的草稿修改，请先保存");
    render();
    return;
  }
  const version = Number(ds.committed.version);
  ds.history.push({
    version,
    packageUri: `pkg://${state.datasetId}/v${version}`,
    publishedAt: new Date().toISOString(),
  });
  ds.status = "published";
  saveShared(shared);
  state.shared = shared;
  logLine(`已发布 v${version}，历史包现存 ${ds.history.length} 个`);
  render();
}

function withdraw() {
  const shared = loadShared();
  const ds = shared.datasets[state.datasetId];
  if (ds.history.length === 0) {
    logLine("没有已发布的历史包，无需撤回");
    return;
  }
  ds.status = "withdrawn"; // 仅改状态：历史包与引用记录全部保留
  saveShared(shared);
  state.shared = shared;
  logLine(`已撤回发布；历史包 ${ds.history.length} 个与引用记录 ${ds.citationRecords.length} 条均保留`);
  render();
}

// 模拟另一标签页：基于当前共享修订修改版本号并提交，用于演示字段级冲突。
function simulateOtherTab() {
  const shared = loadShared();
  const ds = shared.datasets[state.datasetId];
  const other = JSON.parse(JSON.stringify(ds.committed));
  other.version = Number(other.version) + 10;
  ds.committed = other;
  ds.revision += 1;
  saveShared(shared);
  state.shared = loadShared();
  logLine(`另一标签页（模拟）已将版本改为 v${other.version} 并提交（r${ds.revision}）`);
  render();
}

function resetAll() {
  state.shared = resetShared();
  if (state.datasetId) {
    const committed = state.shared.datasets[state.datasetId].committed;
    state.draft = JSON.parse(JSON.stringify(committed));
    state.lastApplied = JSON.parse(JSON.stringify(committed));
    state.round = beginRound(state.datasetId);
    state.round.confirmations = initialConfirmations();
    saveRound(state.round);
  }
  logLine("共享数据已重置为样例数据");
  render();
}

// ---------- 渲染 ----------

const STATUS_LABELS = {
  pending: "待运行",
  passed: "已通过待确认",
  confirmed: "已确认",
  failed: "未通过",
  invalidated: "已失效（需重新确认）",
};

function render() {
  const app = $("#app");
  app.innerHTML = "";
  if (!state.datasetId) {
    renderPicker(app);
    return;
  }
  const ds = state.shared.datasets[state.datasetId];
  const info = meta(state.datasetId);
  const header = el("div", "panel");
  header.appendChild(el("h2", null, `${info.name}（${info.id}）`));
  const badge = el("span", `badge ${ds.status}`, ds.status === "withdrawn" ? "已撤回发布" : "已发布");
  header.appendChild(badge);
  header.appendChild(el("div", "muted",
    `轮次 ${state.round.roundId} ｜ 标签页 ${state.round.tabId} ｜ 基线 r${state.round.baseRevision} ｜ 共享修订 r${ds.revision}`));
  const exitBtn = el("button", "secondary", "关闭检查（销毁本轮状态）");
  exitBtn.onclick = exit;
  header.appendChild(exitBtn);
  app.appendChild(header);

  app.appendChild(renderEditor());
  app.appendChild(renderChecks());
  if ((ds.conflicts || []).length > 0) app.appendChild(renderConflicts(ds));
  app.appendChild(renderActions(ds));
  app.appendChild(renderHistory(ds));
}

function renderPicker(app) {
  const panel = el("div", "panel");
  panel.appendChild(el("h2", null, "选择数据集进入发布检查"));
  for (const d of SAMPLE_DATASETS) {
    const btn = el("button", null, `${d.name}（${d.id}）`);
    btn.onclick = () => enter(d.id);
    panel.appendChild(btn);
  }
  const resetBtn = el("button", "secondary", "重置共享数据");
  resetBtn.onclick = resetAll;
  panel.appendChild(resetBtn);
  app.appendChild(panel);
}

function renderEditor() {
  const panel = el("div", "panel");
  panel.appendChild(el("h3", null, "草稿编辑"));
  const d = state.draft;

  panel.appendChild(fieldRow("来源", input("text", d.source, (v) => (d.source = v))));
  const lic = el("select");
  for (const l of ALLOWED_LICENSES) lic.appendChild(new Option(l, l, false, d.license === l));
  lic.onchange = () => (d.license = lic.value);
  panel.appendChild(fieldRow("许可", lic));
  const sen = el("select");
  for (const s of SENSITIVITY_LEVELS) sen.appendChild(new Option(s, s, false, d.sensitivity === s));
  sen.onchange = () => (d.sensitivity = sen.value);
  panel.appendChild(fieldRow("敏感级别", sen));
  panel.appendChild(fieldRow("版本", input("number", d.version, (v) => (d.version = Number(v)))));
  panel.appendChild(fieldRow("引用依赖（每行一个 DOI）",
    textarea(d.citations.join("\n"), (v) => (d.citations = v.split("\n").map((s) => s.trim()).filter(Boolean)))));

  const applyBtn = el("button", null, "应用修改（触发失效传播）");
  applyBtn.onclick = applyEdits;
  const saveBtn = el("button", null, "保存草稿（检测冲突）");
  saveBtn.onclick = saveDraft;
  const simBtn = el("button", "secondary", "模拟另一标签页修改版本");
  simBtn.onclick = simulateOtherTab;
  panel.appendChild(row([applyBtn, saveBtn, simBtn]));
  return panel;
}

function fieldRow(label, control) {
  const r = el("div", "field-row");
  r.appendChild(el("label", null, label));
  r.appendChild(control);
  return r;
}

function input(type, value, onchange) {
  const n = el("input");
  n.type = type;
  n.value = value;
  n.oninput = () => onchange(n.value);
  return n;
}

function textarea(value, onchange) {
  const n = el("textarea");
  n.rows = 3;
  n.value = value;
  n.oninput = () => onchange(n.value);
  return n;
}

function row(children) {
  const r = el("div", "btn-row");
  children.forEach((c) => r.appendChild(c));
  return r;
}

function renderChecks() {
  const panel = el("div", "panel");
  panel.appendChild(el("h3", null, "发布检查（五项独立确认）"));
  for (const check of CHECKS) {
    const st = state.round.confirmations[check.id] || { status: "pending" };
    const line = el("div", `check ${st.status}`);
    line.appendChild(el("span", "check-title", check.title));
    line.appendChild(el("span", "muted", `依赖字段：${check.dependsOn.map((f) => FIELD_LABELS[f]).join("、")}`));
    line.appendChild(el("span", `status ${st.status}`, STATUS_LABELS[st.status]));
    const runBtn = el("button", "small", "运行");
    runBtn.onclick = () => runCheck(check.id);
    line.appendChild(runBtn);
    const confirmBtn = el("button", "small", "确认");
    confirmBtn.disabled = st.status !== "passed";
    confirmBtn.onclick = () => confirmCheck(check.id);
    line.appendChild(confirmBtn);
    if (st.problems?.length) line.appendChild(el("div", "problems", st.problems.join("；")));
    panel.appendChild(line);
  }
  if (state.remoteVersion) {
    const rv = state.remoteVersion;
    panel.appendChild(el("div", "muted",
      `数据模拟器：requestId=${rv.requestId}，身份${rv.identityPreserved ? "已保留" : "未保留"}` +
      (rv.ok ? `，返回 v${rv.data.version} 结构化数据` : `，错误：${rv.error}`)));
  }
  return panel;
}

function renderConflicts(ds) {
  const panel = el("div", "panel conflict");
  panel.appendChild(el("h3", null, "字段级冲突（解决前不能发布）"));
  for (const c of ds.conflicts) {
    const box = el("div", "conflict-item");
    box.appendChild(el("div", null, c.explanation));
    box.appendChild(el("div", "muted", `来源轮次 ${c.roundId} ｜ 标签页 ${c.tabId}`));
    const mine = radio(`resolve-${c.field}`, "mine", `采用本标签页：${fmtVal(c.mine)}`);
    const theirs = radio(`resolve-${c.field}`, "theirs", `采用另一标签页：${fmtVal(c.theirs)}`);
    box.appendChild(mine);
    box.appendChild(theirs);
    panel.appendChild(box);
  }
  const btn = el("button", null, "提交解决方案");
  btn.onclick = resolveConflicts;
  panel.appendChild(btn);
  return panel;
}

function radio(name, value, label) {
  const wrap = el("label", "radio");
  const r = el("input");
  r.type = "radio";
  r.name = name;
  r.value = value;
  wrap.appendChild(r);
  wrap.appendChild(document.createTextNode(label));
  return wrap;
}

function fmtVal(v) {
  return Array.isArray(v) ? `[${v.join(", ")}]` : JSON.stringify(v);
}

function renderActions(ds) {
  const panel = el("div", "panel");
  panel.appendChild(el("h3", null, "发布操作"));
  const gate = canPublish(state.round.confirmations, ds.conflicts, ds.status);
  panel.appendChild(el("div", "muted", gate.ok ? "发布门禁：通过" : `发布门禁：${gate.reason}`));
  const pubBtn = el("button", null, "发布");
  pubBtn.disabled = !gate.ok;
  pubBtn.onclick = publish;
  const wdBtn = el("button", "danger", "撤回发布（保留历史包与引用记录）");
  wdBtn.onclick = withdraw;
  panel.appendChild(row([pubBtn, wdBtn]));
  return panel;
}

function renderHistory(ds) {
  const panel = el("div", "panel");
  panel.appendChild(el("h3", null, "历史包（撤回不删除）"));
  if (ds.history.length === 0) panel.appendChild(el("div", "muted", "暂无"));
  for (const h of ds.history) {
    panel.appendChild(el("div", null, `v${h.version} ｜ ${h.packageUri} ｜ ${h.publishedAt}`));
  }
  panel.appendChild(el("h3", null, "引用记录（撤回不删除）"));
  for (const c of ds.citationRecords) {
    panel.appendChild(el("div", null, `${c.doi} ｜ ${c.title}`));
  }
  return panel;
}

// ---------- 启动 ----------

$("#reset-all").onclick = resetAll;
render();
