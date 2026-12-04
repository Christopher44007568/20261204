"use strict";

/*
 * 编辑内容嵌入策略中心 —— 前端控制器。
 * 规则计算以 Go 模拟器（internal/policy）为权威；本文件负责：
 * 渲染逐嵌入声明表单、消费操作响应、执行“静止 -> 占位”两阶段动画、
 * 维护结果区逐条尝试记录与幂等副作用台账、导入隔离展示。
 */
(function () {
  const $ = (id) => document.getElementById(id);

  const KIND_LABEL = { video: "视频占位", code: "代码片段", chart: "图表组件", iframe: "iframe" };
  const PERM_CATALOG = {
    video: [
      { key: "network", label: "加载视频来源" },
      { key: "play", label: "允许播放" },
      { key: "autoplay", label: "自动播放" },
      { key: "fullscreen", label: "全屏播放" },
    ],
    code: [
      { key: "network", label: "加载外部依赖" },
      { key: "execute", label: "运行代码" },
    ],
    chart: [
      { key: "network", label: "加载图表资源" },
      { key: "render", label: "渲染图表" },
      { key: "data_fetch", label: "拉取图表数据" },
    ],
    iframe: [
      { key: "network", label: "加载嵌入来源" },
      { key: "execute", label: "执行嵌入脚本" },
      { key: "fullscreen", label: "全屏" },
      { key: "clipboard", label: "剪贴板" },
      { key: "popup", label: "弹窗" },
    ],
  };
  const ACTIVE_PERM = { video: "play", code: "execute", chart: "render", iframe: "execute" };
  const KIND_ICON = { video: "🎬", code: "</>", chart: "📊", iframe: "🖼️" };

  const FALLBACK_DOCUMENT = {
    id: "doc-fallback", title: "编辑内容嵌入策略 · 离线内置文档", iframeEnabled: true,
    sourceLabel: "内置兜底",
    embeds: [
      { id: "EMB-001", kind: "video", title: "产品发布会回放", origin: "https://video.cdn.example.com",
        declaration: { sources: ["https://video.cdn.example.com"], permissions: { network: true, play: true, fullscreen: true },
          fallbackText: "视频占位已降级：来源或播放权限未获允许。" } },
      { id: "EMB-002", kind: "code", title: "工具函数代码片段", origin: "inline:",
        content: "function add(a, b) { return a + b; }",
        declaration: { sources: [], permissions: { network: false, execute: true }, fallbackText: "代码片段已降级：运行权限未授予。" } },
      { id: "EMB-003", kind: "chart", title: "季度增长图表", origin: "https://charts.data.example.com",
        content: '{"type":"bar","data":[32,48,39,61]}',
        declaration: { sources: ["https://charts.data.example.com"], permissions: { network: true, render: true, data_fetch: true },
          fallbackText: "图表组件已降级：渲染或数据权限未获允许。" } },
      { id: "EMB-004", kind: "iframe", title: "协作看板嵌入", origin: "https://board.partner.example.com",
        declaration: { sources: ["https://board.partner.example.com"], permissions: { network: true, execute: true },
          fallbackText: "协作看板已降级：iframe 来源或执行权限未被允许。" } },
      { id: "EMB-005", kind: "iframe", title: "第三方统计面板", origin: "https://stats.thirdparty.example.org",
        declaration: { sources: ["https://stats.example.com"], permissions: { network: true, execute: true },
          fallbackText: "统计面板来源未获允许，已替换为静态占位。" } },
    ],
  };

  const state = {
    doc: null,
    report: { conflicts: [] },
    catalog: PERM_CATALOG,
    importSample: null,
    cardRefs: new Map(),   // embedId -> 卡片 DOM 引用
    timers: new Map(),     // embedId -> 阶段定时器
    attemptByAction: new Map(),
    effectIds: new Set(),
    ledgerRows: new Map(), // effectId -> 台账行
  };

  // ---------- DOM / 通用工具 ----------
  function el(tag, opts) {
    const node = document.createElement(tag);
    opts = opts || {};
    if (opts.className) node.className = opts.className;
    if (opts.text != null) node.textContent = opts.text;
    if (opts.html != null) node.innerHTML = opts.html;
    if (opts.attrs) {
      for (const k of Object.keys(opts.attrs)) node.setAttribute(k, opts.attrs[k]);
    }
    if (opts.dataset) {
      for (const k of Object.keys(opts.dataset)) node.dataset[k] = opts.dataset[k];
    }
    if (opts.checked != null) node.checked = opts.checked;
    if (opts.value != null) node.value = opts.value;
    if (opts.type) node.type = opts.type;
    if (opts.disabled != null) node.disabled = opts.disabled;
    if (opts.hidden != null) node.hidden = opts.hidden;
    if (opts.onClick) node.addEventListener("click", opts.onClick);
    if (opts.onChange) node.addEventListener("change", opts.onChange);
    if (opts.onInput) node.addEventListener("input", opts.onInput);
    return node;
  }

  function clearNode(node) {
    while (node && node.firstChild) node.removeChild(node.firstChild);
  }

  function newActionId() {
    return "act-" + Date.now().toString(36) + "-" + Math.random().toString(36).slice(2, 8);
  }

  function fmtTime(ms) {
    const d = new Date(ms || Date.now());
    const p = (n) => String(n).padStart(2, "0");
    return p(d.getHours()) + ":" + p(d.getMinutes()) + ":" + p(d.getSeconds());
  }

  function escapeAttr(s) {
    return String(s).replace(/[&<>"]/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" }[c]));
  }

  // ---------- 模拟器 API ----------
  async function fetchBootstrap() {
    const res = await fetch("/api/bootstrap");
    if (!res.ok) throw new Error("bootstrap HTTP " + res.status);
    return await res.json();
  }

  async function fetchHealth() {
    try {
      const ctrl = new AbortController();
      const timer = setTimeout(() => ctrl.abort(), 2500);
      const res = await fetch("/api/health", { signal: ctrl.signal });
      clearTimeout(timer);
      return res.ok;
    } catch (_) {
      return false;
    }
  }

  async function postOperation(payload) {
    const res = await fetch("/api/policy/operations", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(payload),
    });
    let data = null;
    try { data = await res.json(); } catch (_) { /* 非 JSON 错误体 */ }
    if (!res.ok) {
      const message = (data && data.error && data.error.message) || ("HTTP " + res.status);
      const err = new Error(message);
      err.code = (data && data.error && data.error.code) || "HTTP_ERROR";
      err.status = res.status;
      throw err;
    }
    return data;
  }

  function currentDelay() {
    const v = parseInt($("delayMs").value, 10);
    return Number.isFinite(v) ? Math.max(0, Math.min(4000, v)) : 650;
  }

  function currentSim() {
    return $("simMode").value === "fail" ? { mode: "fail" } : undefined;
  }

  function basePayload(action, extra) {
    return Object.assign({
      actionId: newActionId(),
      action: action,
      delayMs: currentDelay(),
      sim: currentSim(),
      document: state.doc,
    }, extra || {});
  }

  function findEmbed(id) {
    return (state.doc && state.doc.embeds || []).find((e) => e.id === id) || null;
  }

  // ---------- 冲突摘要与定位 ----------
  function renderConflictSummary() {
    const box = $("conflictSummary");
    clearNode(box);
    const conflicts = (state.report && state.report.conflicts) || [];
    const head = el("div", { className: "conflict-head" });
    head.appendChild(el("span", { text: "策略冲突定位（精确到嵌入编号）" }));
    if (conflicts.length) head.appendChild(el("span", { className: "count", text: String(conflicts.length) }));
    box.appendChild(head);
    if (!conflicts.length) {
      box.appendChild(el("div", {
        className: "conflict-ok",
        text: "✓ 当前文档全部嵌入的来源、权限与降级文本一致，无策略冲突。",
      }));
      return;
    }
    for (const c of conflicts) {
      const row = el("div", { className: "conflict-row", dataset: { embed: c.embedId } });
      row.appendChild(el("span", { className: "embed-pin", text: c.embedCode || c.embedId }));
      row.appendChild(el("span", {
        className: "conflict-msg",
        text: String(c.message || "").replace(/^\[[^\]]+\]\s*/, ""),
      }));
      row.appendChild(el("button", {
        className: "btn-locate", text: "定位嵌入",
        onClick: () => locateEmbed(c.embedId),
      }));
      box.appendChild(row);
    }
  }

  function locateEmbed(id) {
    const refs = state.cardRefs.get(id);
    const card = refs && refs.card;
    if (!card) return;
    if (typeof card.scrollIntoView === "function") {
      try { card.scrollIntoView({ behavior: "smooth", block: "center" }); } catch (_) { card.scrollIntoView(); }
    }
    card.classList.add("flash");
    setTimeout(() => card.classList.remove("flash"), 1800);
  }

  function renderDocHeader() {
    const doc = state.doc;
    $("docTitle").textContent = doc.title || "未命名文档";
    const meta = $("docMeta");
    clearNode(meta);
    meta.appendChild(el("span", { className: "chip", text: doc.id }));
    meta.appendChild(el("span", { className: "chip", text: `嵌入 ${doc.embeds.length} 个` }));
    meta.appendChild(el("span", { className: "chip", text: doc.sourceLabel || "当前文档" }));
    $("iframeSwitch").checked = !!doc.iframeEnabled;
    updateSwitchState(doc.iframeEnabled);
  }

  function updateSwitchState(on) {
    const node = $("iframeSwitchState");
    node.textContent = on ? "已开启" : "已关闭";
    node.className = "switch-state" + (on ? "" : " off");
  }

  function renderIsolation(report) {
    const banner = $("isolationBanner");
    if (!report) { banner.hidden = true; clearNode(banner); return; }
    clearNode(banner);
    banner.hidden = false;
    banner.className = "banner banner-isolation";
    banner.appendChild(el("strong", { text: "🔒 导入隔离生效：未继承宿主旧权限" }));
    banner.appendChild(el("div", {
      text: `导入文档自带 iframe 开关=${report.importedIframeEnabled ? "开启" : "关闭"}；宿主开关=${report.hostIframeEnabled ? "开启" : "关闭"}，宿主 ${report.hostEmbedIds.length} 个嵌入声明均未合并到导入文档。`,
    }));
    const ul = el("ul");
    for (const note of report.notes || []) ul.appendChild(el("li", { text: note }));
    banner.appendChild(ul);
  }

  // ---------- 嵌入卡片 ----------
  function renderAll() {
    renderDocHeader();
    renderConflictSummary();
    const list = $("embedList");
    clearNode(list);
    state.cardRefs.clear();
    for (const embed of state.doc.embeds) list.appendChild(buildCard(embed));
    renderIsolation(null);
  }

  function buildCard(embed) {
    const card = el("article", {
      className: "embed-card",
      attrs: { id: "card-" + embed.id },
      dataset: { embedId: embed.id, kind: embed.kind, state: "active" },
    });

    const head = el("div", { className: "card-head" });
    head.appendChild(el("span", { className: "embed-code", text: embed.id }));
    head.appendChild(el("span", { className: "kind-tag kind-" + embed.kind, text: KIND_LABEL[embed.kind] || embed.kind }));
    head.appendChild(el("span", { className: "embed-title", text: embed.title }));
    const badge = el("span", { className: "state-badge state-active", text: "执行中" });
    head.appendChild(badge);
    card.appendChild(head);

    const stage = el("div", { className: "stage" });
    const stageBody = el("div", { className: "stage-body" });
    stage.appendChild(stageBody);
    const freezeOverlay = el("div", { className: "freeze-overlay", hidden: true });
    freezeOverlay.appendChild(el("span", { className: "spin" }));
    freezeOverlay.appendChild(el("span", { text: "实例已静止，正在替换为静态占位…" }));
    stage.appendChild(freezeOverlay);
    card.appendChild(stage);

    const form = el("div", { className: "policy-form" });
    const sourceField = el("label", { className: "policy-field full" });
    sourceField.appendChild(el("span", { text: "允许来源（每行一个 origin / 域名 / *.域名）" }));
    const sourcesInput = el("textarea", {
      attrs: { "data-field": "sources", spellcheck: "false", rows: "2", placeholder: "https://example.com\n*.partner.example.com" },
      value: (embed.declaration.sources || []).join("\n"),
    });
    sourceField.appendChild(sourcesInput);
    form.appendChild(sourceField);

    const permField = el("fieldset", { className: "perm-grid" });
    permField.appendChild(el("legend", { text: "权限（随该嵌入声明独立保存）" }));
    const permItems = el("div", { className: "perm-items" });
    const permInputs = new Map();
    for (const spec of state.catalog[embed.kind] || PERM_CATALOG[embed.kind] || []) {
      const item = el("label", { className: "perm-item" });
      const cb = el("input", { type: "checkbox" });
      cb.checked = !!(embed.declaration.permissions && embed.declaration.permissions[spec.key]);
      cb.dataset.perm = spec.key;
      item.appendChild(cb);
      item.appendChild(document.createTextNode ? document.createTextNode(spec.label) : el("span", { text: spec.label }));
      permItems.appendChild(item);
      permInputs.set(spec.key, cb);
    }
    permField.appendChild(permItems);
    form.appendChild(permField);

    const fallbackField = el("label", { className: "policy-field full fallback" });
    fallbackField.appendChild(el("span", { text: "降级文本（策略阻断时展示给读者）" }));
    const fallbackInput = el("textarea", {
      attrs: { "data-field": "fallback", rows: "2", placeholder: "留空则使用该类型的默认降级文案" },
      value: embed.declaration.fallbackText || "",
    });
    fallbackField.appendChild(fallbackInput);
    form.appendChild(fallbackField);

    const actions = el("div", { className: "card-actions" });
    const saveBtn = el("button", {
      type: "button", className: "btn btn-save", text: "保存该嵌入声明",
      onClick: () => onSaveEmbed(embed.id),
    });
    const dirtyHint = el("span", { className: "dirty-hint" });
    actions.appendChild(saveBtn);
    actions.appendChild(dirtyHint);
    form.appendChild(actions);
    card.appendChild(form);

    const conflictsBox = el("div", { className: "card-conflicts" });
    card.appendChild(conflictsBox);

    const refs = {
      card, stage, stageBody, freezeOverlay, badge, sourcesInput, fallbackInput,
      permInputs, saveBtn, dirtyHint, conflictsBox, embed,
      runnerFrame: null, messageHandler: null, videoPoster: null,
    };
    state.cardRefs.set(embed.id, refs);

    const markDirty = () => { dirtyHint.textContent = "● 有未保存修改，保存后仅作用于 " + embed.id; };
    sourcesInput.addEventListener("input", markDirty);
    fallbackInput.addEventListener("input", markDirty);
    permInputs.forEach((cb) => cb.addEventListener("change", markDirty));

    const decision = state.report.decisions && state.report.decisions[embed.id];
    const initialConflicts = (state.report.conflictByEmbed || {})[embed.id] || [];
    renderConflictList(conflictsBox, initialConflicts);
    if (decision && !decision.active) {
      renderPlaceholder(refs, embed, decision);
      setCardState(refs, "placeholder");
    } else {
      renderStageActive(refs, embed, decision);
      setCardState(refs, "active");
    }
    return card;
  }

  function setCardState(refs, stateName, badgeText) {
    refs.card.dataset.state = stateName;
    refs.badge.className = "state-badge state-" + stateName;
    refs.badge.textContent = badgeText || { active: "执行中", freezing: "静止中", placeholder: "静态占位" }[stateName] || stateName;
  }

  function renderConflictList(box, conflicts) {
    clearNode(box);
    for (const c of conflicts || []) {
      const row = el("div", { className: "card-conflict" });
      row.appendChild(el("span", { text: "⚠️ " + (c.message || "") }));
      row.appendChild(el("button", {
        className: "btn-locate", text: "定位",
        onClick: () => locateEmbed(c.embedId || ""),
      }));
      box.appendChild(row);
    }
  }

  function readDeclaration(refs) {
    const sources = refs.sourcesInput.value
      .split("\n").map((s) => s.trim()).filter(Boolean)
      .filter((s, i, arr) => arr.indexOf(s) === i);
    const permissions = {};
    refs.permInputs.forEach((cb, key) => { permissions[key] = !!cb.checked; });
    return { sources, permissions, fallbackText: refs.fallbackInput.value.trim() };
  }

  // ---------- 舞台：活动实例（全部本地模拟，不发起外部请求） ----------
  function renderStageActive(refs, embed, decision) {
    clearNode(refs.stageBody);
    refs.freezeOverlay.hidden = true;
    teardownStageRuntime(refs);
    const host = el("div", { className: "stage-live" });
    if (embed.kind === "video") host.appendChild(buildVideoStage(refs, embed));
    else if (embed.kind === "code") host.appendChild(buildCodeStage(refs, embed));
    else if (embed.kind === "chart") host.appendChild(buildChartStage(embed));
    else host.appendChild(buildIframeStage(embed, decision));
    refs.stageBody.appendChild(host);
  }

  function buildVideoStage(refs, embed) {
    const wrap = el("div", { className: "mock-video" });
    const poster = el("div", { className: "video-poster", attrs: { role: "button", tabindex: "0", "aria-label": "播放视频占位（本地模拟）" } });
    poster.appendChild(el("span", { className: "play-triangle" }));
    const playState = el("div", { className: "play-state", text: "点击封面本地模拟播放（不发起网络请求）" });
    const toggle = () => {
      const playing = poster.classList.toggle("playing");
      playState.textContent = playing ? "▶ 播放中（本地模拟）" : "已暂停 · 静态封面";
    };
    poster.addEventListener("click", toggle);
    poster.addEventListener("keydown", (ev) => { if (ev.key === "Enter" || ev.key === " ") { ev.preventDefault(); toggle(); } });
    refs.videoPoster = poster;
    wrap.appendChild(poster);
    const info = el("div", { className: "video-info" });
    info.appendChild(el("div", { className: "origin-line", text: "来源：" + embed.origin }));
    info.appendChild(el("div", { className: "stage-note", text: embed.title + " · 视频占位实例" }));
    info.appendChild(playState);
    wrap.appendChild(info);
    return wrap;
  }

  function buildCodeStage(refs, embed) {
    const wrap = el("div", { className: "code-stage" });
    const pre = el("pre", { className: "code-view" });
    pre.appendChild(el("code", { text: embed.content || "// （空代码片段）" }));
    wrap.appendChild(pre);
    const side = el("div", { className: "code-side" });
    const output = el("pre", { className: "code-output", hidden: true });
    const runBtn = el("button", {
      type: "button", className: "btn btn-ghost", text: "▶ 运行代码",
      onClick: () => runCodeInSandbox(refs, embed, output, runBtn),
    });
    side.appendChild(runBtn);
    side.appendChild(output);
    wrap.appendChild(side);
    return wrap;
  }

  function runCodeInSandbox(refs, embed, output, runBtn) {
    output.hidden = false;
    output.textContent = "运行中…";
    runBtn.disabled = true;
    const runId = "run-" + Date.now() + "-" + Math.random().toString(36).slice(2, 6);
    const lines = [];
    const finish = () => { runBtn.disabled = false; };
    const onMessage = (event) => {
      const data = event.data;
      if (!data || data.__pcCodeBridge !== 1 || data.id !== runId) return;
      if (data.level === "done") {
        output.textContent = lines.length ? lines.join("\n") : "（运行完成，无输出）";
        window.removeEventListener("message", onMessage);
        refs.messageHandler = null;
        finish();
        return;
      }
      lines.push((data.level === "error" ? "✗ " : "› ") + data.text);
      output.textContent = lines.join("\n");
    };
    window.addEventListener("message", onMessage);
    refs.messageHandler = onMessage;
    const frame = document.createElement("iframe");
    frame.setAttribute("sandbox", "allow-scripts");
    frame.setAttribute("title", "代码片段沙箱");
    frame.style.width = "0";
    frame.style.height = "0";
    frame.style.border = "0";
    frame.srcdoc = buildCodeSrcdoc(runId, embed.content || "");
    refs.runnerFrame = frame;
    refs.stageBody.appendChild(frame);
  }

  function buildCodeSrcdoc(runId, code) {
    const safeCode = String(code).replace(/<\/script>/gi, "<\\/script>");
    return "<!doctype html><html><head><meta charset=\"utf-8\"></head><body><script>" +
      "var __send=function(level,args){try{parent.postMessage({__pcCodeBridge:1,id:" + JSON.stringify(runId) +
      ",level:level,text:Array.prototype.map.call(args,function(a){return typeof a==='object'?JSON.stringify(a):String(a);}).join(' ')},'*');}catch(e){}};" +
      "console.log=function(){__send('log',arguments);};console.error=function(){__send('error',arguments);};" +
      "window.onerror=function(m){__send('error',[''+m]);};" +
      "try{ (function(){\n" + safeCode + "\n})(); }catch(err){ __send('error',[String(err && err.stack || err)]); }" +
      "__send('done',[]);" +
      "<\/script></body></html>";
  }

  function buildChartStage(embed) {
    const wrap = el("div", { className: "chart-stage" });
    let spec = { labels: ["A", "B", "C", "D"], data: [10, 20, 30, 40] };
    try { const parsed = JSON.parse(embed.content || "{}"); if (Array.isArray(parsed.data)) spec = parsed; } catch (_) { /* 用默认 */ }
    const data = Array.isArray(spec.data) && spec.data.length ? spec.data : [10, 20, 30, 40];
    const labelNames = Array.isArray(spec.labels) && spec.labels.length ? spec.labels : data.map((_, i) => "L" + (i + 1));
    const max = Math.max.apply(null, data.concat([1]));
    const bars = el("div", { className: "chart-bars" });
    data.forEach((v, i) => {
      const col = el("div", { className: "chart-bar-col" });
      const bar = el("div", { className: "chart-bar", attrs: { title: `${labelNames[i] || i}: ${v}` } });
      bar.style.height = Math.round((v / max) * 88) + "px";
      bar.style.animationDelay = i * 90 + "ms";
      col.appendChild(bar);
      col.appendChild(el("span", { className: "stage-note", text: String(v) }));
      bars.appendChild(col);
    });
    const labelsNode = el("div", { className: "chart-labels" });
    labelNames.forEach((l) => labelsNode.appendChild(el("span", { text: l })));
    const plot = el("div", { className: "chart-plot" });
    plot.appendChild(bars);
    plot.appendChild(labelsNode);
    wrap.appendChild(plot);
    wrap.appendChild(el("div", { className: "chart-summary", text: "本地 CSS 渲染：" + labelNames.join("、") + "；图表数据按声明来源策略管控，页面不发起外部请求。" }));
    return wrap;
  }

  function buildIframeStage(embed, decision) {
    const frame = el("div", { className: "mock-frame" });
    const bar = el("div", { className: "mock-frame-bar" });
    ["#ef4444", "#f59e0b", "#22c55e"].forEach((c) => bar.appendChild(el("span", { className: "mock-dot", attrs: { style: "background:" + c } })));
    bar.appendChild(el("span", { className: "mock-frame-url", text: embed.origin + (embed.src ? embed.src.replace(embed.origin, "") : "") }));
    frame.appendChild(bar);
    const body = el("div", { className: "mock-frame-body" });
    const col1 = el("div", { className: "mock-board-col" });
    col1.appendChild(el("h4", { text: embed.title + "（本地模拟）" }));
    col1.appendChild(el("div", { className: "mock-board-card", text: "嵌入编号 " + embed.id }));
    col1.appendChild(el("div", { className: "mock-board-card", text: "允许来源：" + embed.origin }));
    const col2 = el("div", { className: "mock-board-col" });
    col2.appendChild(el("h4", { text: "生效权限" }));
    const perms = (decision && decision.permissions) || (embed.declaration.permissions || {});
    for (const spec of PERM_CATALOG.iframe) {
      col2.appendChild(el("div", {
        className: "mock-board-card",
        text: (perms[spec.key] ? "✓ " : "✕ ") + spec.label,
      }));
    }
    body.appendChild(col1);
    body.appendChild(col2);
    frame.appendChild(body);
    return frame;
  }

  function renderPlaceholder(refs, embed, decision) {
    clearNode(refs.stageBody);
    refs.freezeOverlay.hidden = true;
    teardownStageRuntime(refs);
    const box = el("div", { className: "static-placeholder", dataset: { placeholderFor: embed.id } });
    box.appendChild(el("span", { className: "placeholder-icon", text: KIND_ICON[embed.kind] || "🧩" }));
    const body = el("div", { className: "placeholder-body" });
    const title = el("div", { className: "placeholder-title" });
    title.appendChild(el("span", { className: "placeholder-code", text: embed.id }));
    title.appendChild(el("span", { text: embed.title + " · 静态占位" }));
    body.appendChild(title);
    const fallback = (decision && decision.fallbackText) || embed.declaration.fallbackText || "";
    body.appendChild(el("div", { className: "placeholder-fallback", text: fallback || "该嵌入已按策略降级为静态占位。" }));
    const reasons = (decision && decision.reasons) || [];
    if (reasons.length) {
      const ul = el("ul", { className: "placeholder-reasons" });
      reasons.forEach((r) => ul.appendChild(el("li", { text: r })));
      body.appendChild(ul);
    }
    body.appendChild(el("div", { className: "stage-note", text: "实例已停止执行；修改该嵌入的来源/权限并保存后，仅 " + embed.id + " 会重新评估。" }));
    box.appendChild(body);
    refs.stageBody.appendChild(box);
  }

  function teardownStageRuntime(refs) {
    if (refs.runnerFrame) {
      try { refs.runnerFrame.remove(); } catch (_) { /* 桩环境无 remove 时忽略 */ }
      refs.runnerFrame = null;
    }
    if (refs.messageHandler && typeof window !== "undefined" && window.removeEventListener) {
      window.removeEventListener("message", refs.messageHandler);
    }
    refs.messageHandler = null;
    if (refs.videoPoster) refs.videoPoster.classList.remove("playing");
    refs.videoPoster = null;
  }
  // ---------- 结果区：每次尝试独立成条，成功/失败不合并 ----------
  function setActionStatus(text, kind) {
    const node = $("actionStatus");
    node.textContent = text;
    node.className = "action-status" + (kind ? " " + kind : "");
  }

  function createResultEntry(actionId, attempt, label) {
    const li = el("li", { className: "result-entry status-pending", dataset: { actionId, attempt: String(attempt) } });
    const head = el("div", { className: "entry-head" });
    const badge = el("span", { className: "entry-badge", text: "进行中" });
    const labelNode = el("span", { className: "entry-label", text: label });
    const meta = el("span", {
      className: "entry-meta",
      text: actionId.slice(0, 16) + " · 第 " + attempt + " 次尝试 · " + fmtTime(),
    });
    head.appendChild(badge);
    head.appendChild(labelNode);
    head.appendChild(meta);
    li.appendChild(head);
    const body = el("div", { className: "entry-body" });
    li.appendChild(body);
    $("resultList").appendChild(li);
    return { li, badge, body, head, meta };
  }

  function statusLabel(resp) {
    return { applied: "成功", conflict: "策略冲突", imported: "导入完成", validated: "校验完成" }[resp.status] || "完成";
  }

  function finalizeSuccess(entry, resp) {
    const conflict = resp.status === "conflict";
    entry.li.className = "result-entry status-" + (conflict ? "conflict" : "success");
    entry.badge.textContent = statusLabel(resp);
    if (resp.replayed) entry.head.appendChild(el("span", { className: "entry-replay", text: "幂等重放" }));
    entry.body.appendChild(el("p", { className: "entry-msg", text: resp.message || "" }));
    const items = resp.results || [];
    if (items.length) {
      const box = el("div", { className: "entry-items" });
      for (const item of items) {
        const row = el("div", {
          className: "item-row is-" + (item.status === "conflict" ? "conflict" : "ok"),
          dataset: { embed: item.embedId },
        });
        row.appendChild(el("span", { className: "item-code", text: item.embedCode || item.embedId }));
        row.appendChild(el("span", {
          className: "item-status-tag",
          text: item.status === "conflict" ? "冲突" : "已应用",
        }));
        row.appendChild(el("span", { className: "item-text", text: item.message || "" }));
        if (item.status === "conflict") {
          row.appendChild(el("button", { className: "btn-locate", text: "定位", onClick: () => locateEmbed(item.embedId) }));
        }
        box.appendChild(row);
      }
      entry.body.appendChild(box);
    }
  }

  function finalizeFailure(entry, err, payload, opts) {
    entry.li.className = "result-entry status-failed";
    entry.badge.textContent = "失败";
    entry.body.appendChild(el("p", { className: "entry-error", text: "错误：" + (err.message || String(err)) + (err.code ? "（" + err.code + "）" : "") }));
    const retryBtn = el("button", {
      type: "button", className: "retry-btn",
      text: "重试（复用同一 actionId，不产生重复副作用）",
    });
    retryBtn.addEventListener("click", () => {
      retryBtn.disabled = true;
      retryEntry(payload, opts);
    });
    entry.body.appendChild(retryBtn);
  }

  function retryEntry(payload, opts) {
    const retryPayload = Object.assign({}, payload, {
      delayMs: currentDelay(),
      sim: currentSim(),
      document: state.doc,
    });
    submitOperation(retryPayload, { label: (opts && opts.label) || "重试策略操作", button: null, onError: opts && opts.onError });
  }

  async function submitOperation(payload, opts) {
    opts = opts || {};
    if (!payload.actionId) payload.actionId = newActionId();
    const actionId = payload.actionId;
    const attempt = (state.attemptByAction.get(actionId) || 0) + 1;
    state.attemptByAction.set(actionId, attempt);
    const entry = createResultEntry(actionId, attempt, opts.label || payload.action);
    setActionStatus("请求中：" + (opts.label || payload.action) + "（第 " + attempt + " 次尝试，模拟延迟 " + payload.delayMs + "ms）", "pending");
    if (opts.button) opts.button.disabled = true;
    try {
      const resp = await postOperation(payload);
      finalizeSuccess(entry, resp);
      applyResponse(resp);
      setActionStatus(
        "最近操作：" + (opts.label || payload.action) + " → " + statusLabel(resp) + (resp.replayed ? "（幂等重放，无新副作用）" : ""),
        resp.status === "conflict" ? "conflict" : "success"
      );
    } catch (err) {
      finalizeFailure(entry, err, payload, opts);
      setActionStatus("最近操作：" + (opts.label || payload.action) + " → 失败：" + err.message + "（结果区保留失败记录，可重试）", "failed");
      if (typeof opts.onError === "function") opts.onError(err);
    } finally {
      if (opts.button) opts.button.disabled = false;
    }
  }

  function appendLocalFailureEntry(label, message) {
    const actionId = newActionId();
    const entry = createResultEntry(actionId, 1, label);
    entry.li.className = "result-entry status-failed";
    entry.badge.textContent = "失败";
    entry.body.appendChild(el("p", { className: "entry-error", text: "错误：" + message }));
    setActionStatus("最近操作：" + label + " → 失败：" + message, "failed");
  }

  // ---------- 响应应用：只更新相关卡片，导入/重置才整表重渲染 ----------
  function applyResponse(resp) {
    if (resp.effect) addLedgerEffect(resp.effect, resp.replayed);

    if (resp.action === "import-document" || resp.action === "reset") {
      state.doc = resp.document;
      state.report = resp.report || { conflicts: resp.conflicts || [] };
      renderAll();
      if (resp.action === "import-document") renderIsolation(resp.isolation);
      return;
    }

    if (resp.document) state.doc = resp.document;
    if (resp.report) state.report = resp.report;
    renderConflictSummary();

    const sw = $("iframeSwitch");
    if (sw && state.doc) {
      sw.checked = !!state.doc.iframeEnabled;
      updateSwitchState(state.doc.iframeEnabled);
    }

    for (const [id, refs] of state.cardRefs) {
      const cs = (state.report.conflictByEmbed || {})[id] || [];
      renderConflictList(refs.conflictsBox, cs);
      refs.embed = findEmbed(id) || refs.embed;
    }
    for (const item of resp.results || []) {
      const refs = state.cardRefs.get(item.embedId);
      if (!refs) continue;
      renderConflictList(refs.conflictsBox, item.conflicts || []);
      runTransition(refs, item);
    }
  }

  function runTransition(refs, item) {
    const id = item.embedId;
    if (state.timers.has(id)) {
      clearTimeout(state.timers.get(id));
      state.timers.delete(id);
    }
    const embed = findEmbed(id) || refs.embed;
    const tr = item.transition;
    const decision = item.decision;
    if (tr && tr.to === "placeholder") {
      setCardState(refs, "freezing");
      teardownStageRuntime(refs);
      refs.stage.classList.add("is-freezing");
      refs.freezeOverlay.hidden = false;
      const freezeStep = (tr.steps || []).find((s) => s.phase === "freeze") || { delayMs: 550 };
      const timer = setTimeout(() => {
        state.timers.delete(id);
        refs.stage.classList.remove("is-freezing");
        refs.freezeOverlay.hidden = true;
        renderPlaceholder(refs, embed, decision);
        setCardState(refs, "placeholder");
      }, Math.max(0, freezeStep.delayMs | 0));
      state.timers.set(id, timer);
    } else if (tr && tr.to === "active") {
      renderStageActive(refs, embed, decision);
      setCardState(refs, "active");
    } else if (decision) {
      if (decision.active) renderStageActive(refs, embed, decision);
      else renderPlaceholder(refs, embed, decision);
      setCardState(refs, decision.active ? "active" : "placeholder");
    }
  }

  // ---------- 副作用台账：effectId 去重，重试只标注重放 ----------
  function addLedgerEffect(effect, replayed) {
    if (!effect || !effect.effectId) return;
    const existing = state.ledgerRows.get(effect.effectId);
    if (existing) {
      existing.replayCount += 1;
      existing.replayNote.hidden = false;
      existing.replayNote.textContent = "重试幂等重放 ×" + existing.replayCount + "：未新增任何副作用";
      return;
    }
    state.effectIds.add(effect.effectId);
    const ledger = $("effectLedger");
    const empty = ledger.querySelector ? ledger.querySelector(".ledger-empty") : null;
    if (empty) empty.remove();
    const li = el("li", { className: "ledger-item" });
    li.appendChild(el("span", { className: "ledger-seq", text: "#" + effect.seq }));
    li.appendChild(el("span", {
      className: "ledger-changes",
      text: (effect.changes || []).join("；") || "策略操作生效",
    }));
    li.appendChild(el("span", {
      className: "ledger-meta",
      text: effect.effectId + " · " + effect.actionId + " · " + fmtTime(effect.createdAt),
    }));
    const replayNote = el("span", { className: "ledger-replay-note", hidden: true });
    li.appendChild(replayNote);
    ledger.appendChild(li);
    state.ledgerRows.set(effect.effectId, { li, replayNote, replayCount: replayed ? 1 : 0 });
  }

  // ---------- 动作绑定 ----------
  function onSaveEmbed(embedId) {
    const refs = state.cardRefs.get(embedId);
    if (!refs) return;
    const declaration = readDeclaration(refs);
    const payload = basePayload("save-declaration", { embedId, declaration });
    submitOperation(payload, {
      label: "保存 " + embedId + " 声明（来源/权限/降级文本）",
      button: refs.saveBtn,
    }).then(() => {
      refs.dirtyHint.textContent = "";
    });
  }

  function onSwitchToggle() {
    const enabled = $("iframeSwitch").checked;
    const payload = basePayload("set-iframe-switch", { iframeEnabled: enabled });
    submitOperation(payload, {
      label: enabled ? "开启文档级 iframe 开关" : "关闭文档级 iframe 开关",
      button: $("iframeSwitch"),
      onError: () => {
        $("iframeSwitch").checked = !!state.doc.iframeEnabled;
        updateSwitchState(state.doc.iframeEnabled);
      },
    });
  }

  const FALLBACK_IMPORT_SAMPLE = {
    id: "doc-import-fallback", title: "导入文档 · 外部调研简报（离线兜底）", iframeEnabled: false, imported: true,
    embeds: [
      { id: "EMB-201", kind: "video", title: "调研访谈视频", origin: "https://media.research.example.net",
        declaration: { sources: ["media.research.example.net"], permissions: { network: true, play: true }, fallbackText: "访谈视频降级文本。" } },
      { id: "EMB-202", kind: "code", title: "数据清洗脚本", origin: "inline:", content: "const rows=[1,2,3];",
        declaration: { sources: [], permissions: { execute: false }, fallbackText: "导入脚本未声明运行权限。" } },
      { id: "EMB-203", kind: "iframe", title: "调研问卷 iframe", origin: "https://survey.research.example.net",
        declaration: { sources: ["https://survey.research.example.net"], permissions: { execute: true }, fallbackText: "导入文档关闭 iframe 总开关。" } },
    ],
  };

  function onLoadSample() {
    const sample = state.importSample || FALLBACK_IMPORT_SAMPLE;
    const payload = basePayload("import-document", { import: sample });
    submitOperation(payload, {
      label: "载入导入样例（独立声明，不继承宿主权限）",
      button: $("loadImportSampleBtn"),
    });
  }

  function onImportFile(ev) {
    const input = ev.target;
    const file = input.files && input.files[0];
    if (!file) return;
    const reader = new FileReader();
    reader.onload = () => {
      let parsed;
      try { parsed = JSON.parse(String(reader.result)); }
      catch (e) { appendLocalFailureEntry("导入文档 " + file.name, "JSON 解析失败：" + e.message); return; }
      const payload = basePayload("import-document", { import: parsed });
      submitOperation(payload, { label: "导入文档 " + file.name, button: null });
    };
    reader.onerror = () => appendLocalFailureEntry("导入文档 " + file.name, "文件读取失败");
    reader.readAsText(file);
    input.value = "";
  }

  function onReset() {
    const payload = basePayload("reset");
    submitOperation(payload, { label: "重置为内置示例文档", button: $("resetBtn") });
  }

  function bindStaticControls() {
    $("iframeSwitch").addEventListener("change", onSwitchToggle);
    $("importBtn").addEventListener("click", () => $("importFile").click());
    $("importFile").addEventListener("change", onImportFile);
    $("loadImportSampleBtn").addEventListener("click", onLoadSample);
    $("resetBtn").addEventListener("click", onReset);
    $("clearResults").addEventListener("click", () => {
      clearNode($("resultList"));
      setActionStatus("结果区已清空（副作用台账保留）", "");
    });
  }

  async function init() {
    bindStaticControls();
    const healthOk = await fetchHealth();
    const health = $("serverHealth");
    health.textContent = healthOk ? "● Go 模拟器已连接（请求级延迟/故障）" : "● 模拟器未连接：请在仓库根目录运行 go run .";
    health.className = "health " + (healthOk ? "ok" : "bad");

    let boot = null;
    try { boot = await fetchBootstrap(); } catch (_) { boot = null; }
    if (boot && boot.document) {
      state.doc = boot.document;
      state.report = boot.report || { conflicts: [] };
      if (boot.catalog) {
        // Go Catalog() 形状为 { kind: { label, permissions, fallback } }，
        // 前端表单需要 { kind: [PermSpec,...] }，这里做一次归一化。
        const normalized = {};
        for (const kind of Object.keys(PERM_CATALOG)) {
          const c = boot.catalog[kind];
          normalized[kind] = Array.isArray(c) ? c
            : (c && Array.isArray(c.permissions) ? c.permissions : PERM_CATALOG[kind]);
        }
        state.catalog = normalized;
      }
      state.importSample = boot.importSample || null;
    } else {
      state.doc = FALLBACK_DOCUMENT;
      state.report = { conflicts: [] };
    }
    renderAll();
    $("effectLedger").appendChild(el("li", { className: "ledger-empty", text: "尚无生效操作：保存策略后，这里按动作记录去重后的副作用。" }));

    if (typeof window !== "undefined") {
      window.PC = {
        state, submitOperation, locateEmbed, renderAll, newActionId,
        readDeclaration, onSaveEmbed,
      };
    }
  }

  init();
})();
