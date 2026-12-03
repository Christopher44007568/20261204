// app.js — 列表/预览/同步视图/导入重放的主逻辑。
"use strict";

const state = {
  emails: [],          // { ...Email, confirmed, legacy }
  activeIframe: null,  // 当前沙箱 iframe，关闭预览时释放
  activeEmailId: null,
};

const $ = (sel) => document.querySelector(sel);

function simulateQuery() {
  const v = $("#simulate").value;
  return v ? `?simulate=${v}` : "";
}

function showFeedback(msg, isError) {
  const box = $("#feedback");
  box.textContent = msg;
  box.classList.toggle("error", !!isError);
  box.hidden = false;
}
function clearFeedback() { $("#feedback").hidden = true; }

// ---------- 列表加载（空结果 / 错误反馈） ----------
async function loadEmails() {
  clearFeedback();
  try {
    const res = await fetch("/api/emails" + simulateQuery());
    if (!res.ok) throw new Error((await res.json()).error || res.statusText);
    const list = await res.json();
    if (!Array.isArray(list) || list.length === 0) {
      state.emails = [];
      renderViews();
      showFeedback("模拟器返回空结果：没有可显示的邮件。");
      return;
    }
    state.emails = list.map((e) => ({ ...e, confirmed: true, legacy: false }));
    renderViews();
  } catch (err) {
    state.emails = [];
    renderViews();
    showFeedback("加载失败：" + err.message, true);
  }
}

// ---------- 两个视图的渲染与同步 ----------
function recordMatches(rec, cond) {
  if (!cond) return true;
  const hay = `${rec.subject} ${rec.from} ${rec.folder}`.toLowerCase();
  return hay.includes(cond.toLowerCase());
}

function renderViews() {
  const cond = $("#filter").value.trim();
  for (const [ul, compact] of [[$("#emailList"), false], [$("#mirrorList"), true]]) {
    ul.innerHTML = "";
    for (const rec of state.emails) {
      const li = document.createElement("li");
      li.dataset.id = rec.id;
      // 同步视图：只隐藏不符合条件的记录，不删除数据。
      if (!recordMatches(rec, cond)) li.classList.add("hidden-by-filter");
      const subject = document.createElement("span");
      subject.className = "subject";
      subject.textContent = rec.subject;
      li.appendChild(subject);
      const meta = document.createElement("span");
      meta.className = "meta";
      meta.textContent = `${rec.from} · ${rec.folder} · ${rec.date}`;
      li.appendChild(meta);
      if (rec.legacy) {
        const badge = document.createElement("span");
        // 提交回执到达前保持“未确认”。
        badge.className = "badge " + (rec.confirmed ? "confirmed" : "unconfirmed");
        badge.textContent = rec.confirmed ? "已确认" : "未确认";
        li.appendChild(badge);
      }
      if (!compact) li.addEventListener("click", () => openPreview(rec.id));
      ul.appendChild(li);
    }
  }
}

$("#syncViews").addEventListener("click", renderViews);
$("#filter").addEventListener("input", renderViews);

// ---------- 沙箱预览 ----------
async function openPreview(id) {
  closePreview(); // 先释放旧沙箱资源
  clearFeedback();
  try {
    const res = await fetch(`/api/emails/${encodeURIComponent(id)}`);
    if (!res.ok) throw new Error((await res.json()).error || res.statusText);
    const detail = await res.json();

    // 渲染前：先让模拟器对资源 URL 分类（缺资源 vs 策略阻断）。
    const attrURLs = [...detail.html.matchAll(/(?:src|href)\s*=\s*["']?([^"'\s>]+)/gi)].map((m) => m[1]);
    const cssURLs = [...detail.html.matchAll(/url\(\s*["']?([^"')]+)/gi)].map((m) => m[1]);
    const urls = [...new Set([...attrURLs, ...cssURLs])]
      .filter((u) => /^https?:\/\//i.test(u) || u.startsWith("/"));
    const check = await fetch("/api/resources/check", {
      method: "POST", headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ urls }),
    });
    const { verdicts } = await check.json();

    const { srcdoc, blocked } = sanitizeEmail(detail.html, verdicts);
    renderBlockedPanel(blocked);

    // sandbox 不带 allow-same-origin：opaque origin，无法访问宿主存储。
    const iframe = document.createElement("iframe");
    iframe.setAttribute("sandbox", "allow-scripts");
    iframe.setAttribute("referrerpolicy", "no-referrer");
    iframe.srcdoc = srcdoc;
    const host = $("#sandboxHost");
    host.innerHTML = "";
    host.appendChild(iframe);
    state.activeIframe = iframe;
    state.activeEmailId = id;
    $("#closePreview").disabled = false;
  } catch (err) {
    showFeedback("预览失败：" + err.message, true);
  }
}

function renderBlockedPanel(blocked) {
  const panel = $("#blockedPanel");
  const ul = $("#blockedList");
  ul.innerHTML = "";
  if (!blocked.length) { panel.hidden = true; return; }
  panel.hidden = false;
  const labels = {
    blocked: ["策略阻断", "blocked"],
    missing: ["缺资源", "missing"],
    policy: ["危险结构已移除", "blocked"],
  };
  for (const item of blocked) {
    const li = document.createElement("li");
    const [text, cls] = labels[item.reason] || labels.blocked;
    li.innerHTML = "";
    const tag = document.createElement("span");
    tag.className = "tag " + cls;
    tag.textContent = `[${text}]`;
    li.appendChild(tag);
    li.appendChild(document.createTextNode(` ${item.kind}: ${item.url}`));
    ul.appendChild(li);
  }
}

// 关闭预览：释放全部沙箱资源。
function closePreview() {
  if (state.activeIframe) {
    state.activeIframe.srcdoc = "";
    state.activeIframe.remove();
    state.activeIframe = null;
  }
  state.activeEmailId = null;
  $("#sandboxHost").innerHTML = '<p class="hint">从列表选择一封邮件进行沙箱预览。</p>';
  $("#blockedPanel").hidden = true;
  $("#blockedList").innerHTML = "";
  $("#closePreview").disabled = true;
}
$("#closePreview").addEventListener("click", closePreview);

// ---------- 链接点击：只显示目标摘要，不导航 ----------
window.addEventListener("message", async (ev) => {
  if (!state.activeIframe || ev.source !== state.activeIframe.contentWindow) return;
  if (!ev.data || ev.data.type !== "mail-link-click") return;
  const dlg = $("#linkDialog");
  const dl = $("#linkSummary");
  dl.innerHTML = "<dt>状态</dt><dd>正在获取摘要…</dd>";
  dlg.showModal();
  try {
    const res = await fetch("/api/links/summary?url=" + encodeURIComponent(ev.data.url));
    if (!res.ok) throw new Error((await res.json()).error || res.statusText);
    const s = await res.json();
    dl.innerHTML = "";
    for (const [k, v] of [["目标", s.url], ["标题", s.title], ["评估", s.verdict], ["说明", s.note]]) {
      const dt = document.createElement("dt"); dt.textContent = k;
      const dd = document.createElement("dd"); dd.textContent = v;
      dl.append(dt, dd);
    }
  } catch (err) {
    dl.innerHTML = "";
    const dt = document.createElement("dt"); dt.textContent = "错误";
    const dd = document.createElement("dd"); dd.textContent = err.message;
    dl.append(dt, dd);
  }
});

// ---------- 导入 / 重放：回执到达前保持未确认 ----------
async function importRecords(kind) {
  clearFeedback();
  const stamp = Date.now();
  const fresh = [1, 2].map((n) => ({
    id: `${kind}-${stamp}-${n}`,
    from: kind === "import" ? "legacy@old.archive" : "replay@ops.log",
    subject: kind === "import" ? `导入的旧邮件 #${n}` : `重放的历史操作 #${n}`,
    date: new Date().toISOString(),
    folder: kind === "import" ? "archive" : "replay",
    confirmed: false, // 未确认：等待提交回执
    legacy: true,
  }));
  state.emails = state.emails.concat(fresh);
  renderViews();
  showFeedback("已暂存 " + fresh.length + " 条记录，等待提交回执…");
  try {
    const res = await fetch("/api/commit", {
      method: "POST", headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ ids: fresh.map((r) => r.id) }),
    });
    if (!res.ok) throw new Error((await res.json()).error || res.statusText);
    const { receipts } = await res.json();
    for (const rec of state.emails) {
      if (receipts[rec.id]) rec.confirmed = true; // 回执到达，转为已确认
    }
    renderViews();
    showFeedback("提交回执已到达，记录已确认。");
  } catch (err) {
    showFeedback("提交失败，记录保持未确认：" + err.message, true);
  }
}
$("#importLegacy").addEventListener("click", () => importRecords("import"));
$("#replayOps").addEventListener("click", () => importRecords("replay"));
$("#reload").addEventListener("click", loadEmails);

loadEmails();
