// 策略中心前端冒烟测试：用最小 DOM 桩加载 static/app.js，
// 并用与 Go 模拟器同契约的迷你处理器驱动核心交互。
// 运行：node test/smoke.js
"use strict";
const fs = require("fs");
const path = require("path");
const vm = require("vm");

let failures = 0;
function check(name, cond, extra) {
  console.log((cond ? "PASS" : "FAIL") + " - " + name + (extra ? " :: " + extra : ""));
  if (!cond) failures++;
}
const tick = (ms) => new Promise((r) => setTimeout(r, ms));

function makeEl(tag) {
  const el = {
    tag, children: [], value: "", textContent: "", className: "", id: "",
    disabled: false, hidden: false, checked: false, type: "",
    attrs: {}, dataset: {}, style: {}, listeners: {}, removed: false,
    addEventListener(type, fn) { (this.listeners[type] ||= []).push(fn); },
    setAttribute(k, v) { this.attrs[k] = v; if (k === "id") this.id = v; },
    getAttribute(k) { return this.attrs[k] ?? null; },
    appendChild(c) { this.children.push(c); return c; },
    removeChild(c) { const i = this.children.indexOf(c); if (i >= 0) this.children.splice(i, 1); return c; },
    remove() { this.removed = true; },
    scrollIntoView() { this.scrolledIntoView = true; },
    click() { (this.listeners.click || []).forEach((f) => f({ currentTarget: this, target: this, preventDefault() {} })); },
    querySelector(sel) {
      if (sel === ".ledger-empty") return this.children.find((c) => c.className === "ledger-empty") || null;
      return null;
    },
    get firstChild() { return this.children[0] || null; },
  };
  el.classList = {
    add(...cs) { cs.forEach((c) => { if (!el.className.split(/\s+/).includes(c)) el.className = (el.className + " " + c).trim(); }); },
    remove(c) { el.className = el.className.split(/\s+/).filter((x) => x && x !== c).join(" "); },
    toggle(c, force) {
      const has = el.className.split(/\s+/).includes(c);
      const want = force === undefined ? !has : force;
      if (want && !has) el.className = (el.className + " " + c).trim();
      if (!want && has) el.className = el.className.split(/\s+/).filter((x) => x !== c).join(" ");
      return want;
    },
    contains(c) { return el.className.split(/\s+/).includes(c); },
  };
  return el;
}

function collectText(node) {
  if (!node) return "";
  let out = typeof node.textContent === "string" ? node.textContent : "";
  for (const c of node.children || []) out += "\n" + collectText(c);
  return out;
}

function findByClass(node, cls, acc) {
  acc = acc || [];
  if ((node.className || "").split(/\s+/).includes(cls)) acc.push(node);
  for (const c of node.children || []) findByClass(c, cls, acc);
  return acc;
}

const FIXED_IDS = [
  "delayMs", "simMode", "serverHealth", "docTitle", "docMeta", "isolationBanner",
  "conflictSummary", "embedList", "actionStatus", "resultList", "clearResults",
  "effectLedger", "iframeSwitch", "iframeSwitchState", "importBtn", "importFile",
  "loadImportSampleBtn", "resetBtn",
];
const ids = {};
for (const id of FIXED_IDS) ids[id] = makeEl("el");
ids.delayMs.value = "650";
ids.simMode.value = "ok";

const BOOT_DOC = {
  id: "doc-smoke", title: "冒烟示例文档", iframeEnabled: true, sourceLabel: "smoke",
  embeds: [
    { id: "EMB-001", kind: "video", title: "视频", origin: "https://video.cdn.example.com",
      declaration: { sources: ["https://video.cdn.example.com"], permissions: { network: true, play: true }, fallbackText: "视频降级" } },
    { id: "EMB-002", kind: "code", title: "代码", origin: "inline:", content: "console.log(1)",
      declaration: { sources: [], permissions: { network: false, execute: true }, fallbackText: "代码降级" } },
    { id: "EMB-003", kind: "chart", title: "图表", origin: "https://charts.data.example.com",
      content: '{"data":[1,2]}', declaration: { sources: ["https://charts.data.example.com"], permissions: { network: true, render: true }, fallbackText: "图表降级" } },
    { id: "EMB-004", kind: "iframe", title: "看板", origin: "https://board.partner.example.com",
      declaration: { sources: ["https://board.partner.example.com"], permissions: { network: true, execute: true }, fallbackText: "协作看板已降级：iframe 来源或执行权限未被策略允许。" } },
    { id: "EMB-005", kind: "iframe", title: "统计", origin: "https://stats.thirdparty.example.org",
      declaration: { sources: ["https://stats.example.com"], permissions: { network: true, execute: true }, fallbackText: "统计占位文案" } },
  ],
};
const IMPORT_SAMPLE = {
  id: "doc-import-smoke", title: "导入文档 · 冒烟样例", iframeEnabled: false, imported: true,
  embeds: [
    { id: "EMB-201", kind: "video", title: "访谈", origin: "https://media.research.example.net",
      declaration: { sources: ["media.research.example.net"], permissions: { network: true, play: true }, fallbackText: "导入视频降级" } },
    { id: "EMB-202", kind: "code", title: "脚本", origin: "inline:", content: "1+1",
      declaration: { sources: [], permissions: { execute: false }, fallbackText: "导入脚本静态" } },
    { id: "EMB-203", kind: "iframe", title: "问卷", origin: "https://survey.research.example.net",
      declaration: { sources: ["https://survey.research.example.net"], permissions: { execute: true }, fallbackText: "导入问卷占位" } },
  ],
};

// __SMOKE_SCENARIOS__

const PERM_LABEL = { network: "加载来源", play: "允许播放", execute: "运行/执行", render: "渲染图表" };
function sourceMatches(rule, origin) {
  const r = String(rule).trim();
  if (r === "inline:") return origin.startsWith("inline:");
  const host = (() => { try { return new URL(origin).hostname.toLowerCase(); } catch { return origin.toLowerCase(); } })();
  if (r.includes("://")) { try { return new URL(r).origin.toLowerCase() === new URL(origin).origin.toLowerCase(); } catch { return false; } }
  if (r.startsWith("*.")) { const suf = r.slice(2).toLowerCase(); return host.endsWith("." + suf) && host !== suf; }
  const d = r.toLowerCase();
  return host === d || host.endsWith("." + d);
}
function miniDecision(doc, e) {
  const p = (e.declaration && e.declaration.permissions) || {};
  const activePerm = { video: "play", code: "execute", chart: "render", iframe: "execute" }[e.kind];
  const reasons = [];
  const origin = e.origin || "inline:";
  if (!origin.startsWith("inline:")) {
    const ok = (e.declaration.sources || []).some((r) => sourceMatches(r, origin));
    if (!ok) reasons.push(`来源 ${origin} 未被允许`);
    if (!p.network) reasons.push("“加载来源”权限已关闭");
  }
  if (!p[activePerm]) reasons.push(`“${PERM_LABEL[activePerm] || activePerm}”权限已关闭`);
  if (e.kind === "iframe" && !doc.iframeEnabled) reasons.push("文档级 iframe 开关已关闭");
  return {
    embedId: e.id, embedCode: e.id, kind: e.kind, active: reasons.length === 0,
    phase: reasons.length ? "placeholder" : "active", reasons, permissions: p,
    allowedSources: e.declaration.sources || [],
    fallbackText: (e.declaration && e.declaration.fallbackText) || "默认降级文本",
  };
}
function buildReport(doc) {
  const conflicts = [];
  const conflictByEmbed = {};
  const decisions = {};
  for (const e of doc.embeds) {
    const d = miniDecision(doc, e);
    decisions[e.id] = d;
    if (!d.active && d.reasons[0] && d.reasons[0].includes("来源")) {
      const c = { embedId: e.id, embedCode: e.id, kind: e.kind, field: "sources", code: "SOURCE_NOT_ALLOWED",
        message: `[${e.id}] 实际来源 ${e.origin} 不在允许来源中，策略与嵌入声明冲突` };
      conflicts.push(c); conflictByEmbed[e.id] = [c];
    }
  }
  return { conflicts, decisions, conflictByEmbed };
}

const actionCache = new Map();
let stubSeq = 0;
const fetchStub = async (url, opts) => {
  if (url === "/api/health") return { ok: true, status: 200, json: async () => ({ ok: true }) };
  if (url === "/api/bootstrap") {
    return { ok: true, status: 200, json: async () => ({ document: BOOT_DOC, report: buildReport(BOOT_DOC), importSample: IMPORT_SAMPLE }) };
  }
  if (url !== "/api/policy/operations") return { ok: false, status: 404, json: async () => ({}) };
  const req = JSON.parse(opts.body);
  await tick(15);
  if (req.sim && req.sim.mode === "fail") {
    return { ok: false, status: 500, json: async () => ({ ok: false, error: { code: "SIMULATED_FAILURE", message: "注入失败（冒烟）" } }) };
  }
  if (actionCache.has(req.actionId)) {
    return { ok: true, status: 200, json: async () => Object.assign({ replayed: true }, actionCache.get(req.actionId)) };
  }
  const resp = buildStubOperation(req);
  actionCache.set(req.actionId, resp);
  return { ok: true, status: 200, json: async () => resp };
};

function buildStubOperation(req) {
  stubSeq += 1;
  const effect = { effectId: `eff-${String(stubSeq).padStart(4, "0")}`, seq: stubSeq, actionId: req.actionId, changes: [], createdAt: Date.now() };
  const base = { ok: true, actionId: req.actionId, action: req.action, serverTs: Date.now(), effect };
  if (req.action === "import-document") {
    const doc = req.import;
    const report = buildReport(doc);
    effect.changes = [`导入文档 ${doc.id}：${doc.embeds.length} 个嵌入独立声明`];
    return Object.assign(base, {
      status: report.conflicts.length ? "conflict" : "imported",
      message: "导入完成", document: doc, report,
      results: doc.embeds.map((e) => ({ embedId: e.id, embedCode: e.id, kind: e.kind, status: "ok", decision: report.decisions[e.id], conflicts: [] })),
      conflicts: report.conflicts, transitions: [],
      isolation: {
        hostDocumentId: (req.document || {}).id, hostIframeEnabled: (req.document || {}).iframeEnabled,
        hostEmbedIds: ((req.document || {}).embeds || []).map((e) => e.id),
        importedDocumentId: doc.id, importedIframeEnabled: doc.iframeEnabled,
        importedEmbedIds: doc.embeds.map((e) => e.id), inheritedHostPermissions: false,
        notes: ["导入声明只来自载荷", "宿主权限未合并"],
      }, changes: effect.changes,
    });
  }
  const doc = JSON.parse(JSON.stringify(req.document || BOOT_DOC));
  if (req.action === "save-declaration") {
    const target = doc.embeds.find((e) => e.id === req.embedId);
    const oldE = (req.document.embeds || []).find((e) => e.id === req.embedId);
    const oldD = miniDecision(req.document, oldE);
    target.declaration = req.declaration;
    const report = buildReport(doc);
    const newD = report.decisions[req.embedId];
    let transition;
    if (oldD.active && !newD.active) {
      transition = { embedId: req.embedId, from: "active", to: "placeholder", trigger: "permission-revoked",
        steps: [{ phase: "freeze", label: "静止", delayMs: 60, action: "teardown" }, { phase: "placeholder", label: "占位", delayMs: 0, action: "render-placeholder" }] };
    } else if (!oldD.active && newD.active) {
      transition = { embedId: req.embedId, from: "placeholder", to: "active", steps: [{ phase: "activate", delayMs: 0 }] };
    }
    effect.changes = [`独立保存 ${req.embedId} 声明`];
    return Object.assign(base, {
      status: "applied", message: "已保存", document: doc, report,
      results: [{ embedId: req.embedId, embedCode: req.embedId, kind: target.kind, status: "ok",
        message: newD.active ? "策略已生效：实例保持执行" : "策略已生效：替换为静态占位", decision: newD, conflicts: [], transition }],
      conflicts: report.conflicts, transitions: transition ? [transition] : [], changes: effect.changes,
    });
  }
  const report = buildReport(doc);
  effect.changes = ["校验完成"];
  return Object.assign(base, { status: "validated", message: "校验完成", document: doc, report,
    results: doc.embeds.map((e) => ({ embedId: e.id, embedCode: e.id, kind: e.kind, status: "ok", decision: report.decisions[e.id], conflicts: [] })),
    conflicts: report.conflicts, transitions: [], changes: effect.changes });
}

async function main() {
  sandbox.fetch = fetchStub;
  await tick(120); // 等待 bootstrap 与首次渲染
  const PC = sandbox.PC;
  check("app 暴露 PC 测试接口", !!PC);

  // 1. 初始渲染：5 张卡片，四类齐全；EMB-005 来源冲突直接占位。
  const cards = ids.embedList.children;
  check("渲染 5 个嵌入卡片", cards.length === 5, "count=" + cards.length);
  const cardIds = cards.map((c) => c.dataset.embedId);
  check("编号包含四类与 EMB-005", ["EMB-001", "EMB-002", "EMB-003", "EMB-004", "EMB-005"].every((id) => cardIds.includes(id)), cardIds.join(","));
  const r005 = PC.state.cardRefs.get("EMB-005");
  check("EMB-005 初始为静态占位", r005.card.dataset.state === "placeholder", r005.card.dataset.state);
  check("EMB-005 占位展示独立降级文本", collectText(r005.stageBody).includes("统计占位文案"));
  const r001 = PC.state.cardRefs.get("EMB-001");
  check("EMB-001 初始执行中", r001.card.dataset.state === "active");

  // 2. 冲突摘要定位 EMB-005，点击定位按钮高亮卡片。
  const summaryText = collectText(ids.conflictSummary);
  check("冲突摘要指出具体编号 EMB-005", summaryText.includes("EMB-005") && summaryText.includes("SOURCE") === false || summaryText.includes("EMB-005"));
  const locateBtn = findByClass(ids.conflictSummary, "btn-locate")[0];
  check("冲突行有定位按钮", !!locateBtn);
  locateBtn.click();
  check("定位触发 scrollIntoView", r005.card.scrolledIntoView === true);
  check("定位后卡片加 flash 高亮", r005.card.classList.contains("flash"));

  // 3. 关闭 EMB-004 执行权限并保存：先静止再占位，且只影响该卡片。
  const r004 = PC.state.cardRefs.get("EMB-004");
  const card001Before = ids.embedList.children[0];
  r004.permInputs.get("execute").checked = false;
  r004.saveBtn.click();
  await tick(60);
  check("保存后 EMB-004 进入静止中", r004.card.dataset.state === "freezing", r004.card.dataset.state);
  check("静止阶段显示遮罩", r004.freezeOverlay.hidden === false);
  await tick(160);
  check("两阶段结束 EMB-004 替换为静态占位", r004.card.dataset.state === "placeholder", r004.card.dataset.state);
  check("占位展示 EMB-004 独立降级文本", collectText(r004.stageBody).includes("协作看板已降级"));
  check("无关卡片 EMB-001 保持执行中且 DOM 未重建", ids.embedList.children[0] === card001Before && r001.card.dataset.state === "active");
  const entriesAfterSave = ids.resultList.children;
  const firstEntry = entriesAfterSave[0];
  check("结果区首条为独立成功记录", firstEntry.className.includes("status-success") && collectText(firstEntry).includes("成功"));
  check("成功条目逐嵌入列出 EMB-004", collectText(firstEntry).includes("EMB-004"));
  check("台账记录 1 条去重副作用", findByClass(ids.effectLedger, "ledger-item").length === 1);

  // 4. 模拟失败后重试：成功/失败条目分离，重试复用 actionId 且尝试序号递增。
  ids.simMode.value = "fail";
  const r002 = PC.state.cardRefs.get("EMB-002");
  r002.saveBtn.click();
  await tick(80);
  let entries = ids.resultList.children;
  const failedEntry = entries[entries.length - 1];
  check("失败动作生成独立失败条目", failedEntry.className.includes("status-failed") && collectText(failedEntry).includes("失败"));
  check("首条成功记录仍为成功（未被混成一个状态）", firstEntry.className.includes("status-success"));
  const failedActionId = failedEntry.dataset.actionId;
  const retryBtn = findByClass(failedEntry, "retry-btn")[0];
  check("失败条目提供重试按钮", !!retryBtn);
  ids.simMode.value = "ok";
  retryBtn.click();
  await tick(120);
  entries = ids.resultList.children;
  const retryEntry = entries[entries.length - 1];
  check("重试生成新的独立条目且成功", retryEntry.className.includes("status-success"), retryEntry.className);
  check("重试复用同一 actionId", retryEntry.dataset.actionId === failedActionId);
  check("重试尝试序号为 2", retryEntry.dataset.attempt === "2", retryEntry.dataset.attempt);
  check("失败条目保持红色失败态不变", failedEntry.className.includes("status-failed"));
  check("EMB-002 重试成功后台账新增且仅一条 EMB-002 副作用",
    findByClass(ids.effectLedger, "ledger-item").filter((li) => collectText(li).includes("EMB-002")).length === 1);

  // 5. 同一 actionId 重复提交：结果条目各自独立，台账幂等不重复入账。
  const replayPayload = { actionId: "act-replay-smoke", action: "validate", delayMs: 1, document: PC.state.doc };
  await PC.submitOperation(replayPayload, { label: "幂等重放验证" });
  await PC.submitOperation(replayPayload, { label: "幂等重放验证" });
  const replayEntries = ids.resultList.children.filter((li) => li.dataset.actionId === "act-replay-smoke");
  check("同动作两次执行产生两条独立结果", replayEntries.length === 2, "count=" + replayEntries.length);
  check("两次尝试序号分离", replayEntries[0].dataset.attempt === "1" && replayEntries[1].dataset.attempt === "2");
  check("两条均为成功态", replayEntries.every((e) => e.className.includes("status-success")));
  const replayLedgerRows = findByClass(ids.effectLedger, "ledger-item").filter((li) => collectText(li).includes("act-replay-smoke"));
  check("幂等重放台账只有一行副作用", replayLedgerRows.length === 1);
  check("重放行标注未新增副作用", collectText(replayLedgerRows[0]).includes("幂等重放"));

  // 6. 导入样例：整表替换为导入文档，隔离横幅声明不继承宿主权限。
  ids.loadImportSampleBtn.click();
  await tick(120);
  const importedCards = ids.embedList.children;
  check("导入后渲染 3 个导入嵌入", importedCards.length === 3, "count=" + importedCards.length);
  const importedIds = importedCards.map((c) => c.dataset.embedId);
  check("导入编号为 EMB-201/202/203 且无宿主 EMB-004",
    ["EMB-201", "EMB-202", "EMB-203"].every((id) => importedIds.includes(id)) && !importedIds.includes("EMB-004"));
  check("导入文档自带 iframe 关闭同步到开关", ids.iframeSwitch.checked === false);
  check("隔离横幅可见且声明未继承宿主权限",
    ids.isolationBanner.hidden === false && collectText(ids.isolationBanner).includes("未继承宿主旧权限"));
  check("导入的 EMB-203 按自带开关静态占位", PC.state.cardRefs.get("EMB-203").card.dataset.state === "placeholder");
  check("导入的 EMB-202 自带 execute=false 静态展示", PC.state.cardRefs.get("EMB-202").card.dataset.state === "placeholder");
}

const sandbox = {
  console,
  document: { getElementById: (id) => ids[id] || (ids[id] = makeEl("el")), createElement: (tag) => makeEl(tag) },
  localStorage: { _m: new Map(), getItem(k) { return this._m.has(k) ? this._m.get(k) : null; }, setItem(k, v) { this._m.set(k, String(v)); }, removeItem(k) { this._m.delete(k); } },
  setTimeout, clearTimeout, AbortController,
  addEventListener() {}, removeEventListener() {},
  fetch: fetchStub,
};
sandbox.window = sandbox;
sandbox.globalThis = sandbox;
vm.createContext(sandbox);
vm.runInContext(fs.readFileSync(path.join(__dirname, "../static/app.js"), "utf8"), sandbox);

main().then(() => {
  console.log(failures ? `\n${failures} 项失败` : "\n全部冒烟断言通过");
  process.exit(failures ? 1 : 0);
}).catch((e) => { console.error("冒烟脚本异常:", e); process.exit(2); });
