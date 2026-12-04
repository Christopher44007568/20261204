/* 内容清洗前后差异审阅器：界面状态与交互。 */
"use strict";

const App = (() => {
  const TYPE_LABEL = {
    "removed-tag": "删除的标签",
    "rewritten-attr": "重写属性",
    "blocked-link": "被拦截链接",
  };

  const state = {
    baseVersion: null,
    originalHtml: "",
    session: null,
    filter: "all",
    selectedId: null,
    staged: false,
    stale: false,
    lastExport: null,
    resolvedCarry: new Map(),
  };

  const $ = (sel) => document.querySelector(sel);

  function showMessage(text, kind) {
    const el = $("#message");
    el.textContent = text;
    el.className = kind || "";
    if (!text) el.classList.add("hidden");
  }

  async function api(path, options) {
    const res = await fetch(path, options);
    const data = await res.json().catch(() => ({}));
    if (!res.ok) {
      const err = new Error(data.error || `HTTP ${res.status}`);
      err.status = res.status;
      err.data = data;
      throw err;
    }
    return data;
  }

  function newSession(html) {
    const session = Engine.sanitizeDocument(html);
    const restored = [];
    for (const d of session.diffs) {
      const carried = state.resolvedCarry.get(d.key);
      if (carried) {
        d.status = carried;
        if (carried === "restored") restored.push(d);
      }
    }
    // 重放恢复操作（父节点优先），重建与导出一致的工作树。
    restored.sort((a, b) => a.path.length - b.path.length)
      .forEach((d) => Engine.applyRestore(session, d));
    return session;
  }

  async function loadContent() {
    const data = await api("/api/content");
    state.baseVersion = data.version;
    state.originalHtml = data.html;
    state.session = newSession(data.html);
    state.staged = false;
    state.stale = false;
    state.selectedId = null;
    $("#version-label").textContent = `版本 v${data.version}`;
    $("#stale-banner").classList.add("hidden");
    renderAll();
  }

  function diffs() {
    return state.session ? state.session.diffs : [];
  }

  function findDiff(id) {
    return diffs().find((d) => d.id === id) || null;
  }

  // 进度统计始终基于完整数据集；筛选只影响显示，不影响数据归属。
  function renderProgress() {
    const all = diffs();
    const resolved = all.filter((d) => d.status !== "pending").length;
    const byType = Object.keys(TYPE_LABEL).map((t) => {
      const n = all.filter((d) => d.type === t).length;
      return `${TYPE_LABEL[t]} ${n}`;
    }).join(" · ");
    $("#progress").textContent =
      `完整数据集 ${all.length} 项，已解决 ${resolved} 项，剩余 ${all.length - resolved} 项（${byType}）`;
  }

  function renderDiffList() {
    const list = $("#diff-list");
    list.innerHTML = "";
    const visible = diffs().filter(
      (d) => state.filter === "all" || d.type === state.filter);
    for (const d of visible) {
      const li = document.createElement("li");
      li.dataset.id = d.id;
      if (d.id === state.selectedId) li.classList.add("selected");
      if (d.status !== "pending") li.classList.add("resolved");
      const statusText = d.status === "pending" ? "" :
        (d.status === "restored" ? "（已恢复）" : "（已接受）");
      li.innerHTML =
        `<span class="badge ${d.type}">${TYPE_LABEL[d.type]}</span>` +
        `<span>&lt;${d.tag}&gt;${statusText}</span>` +
        `<span class="reason"></span>` +
        `<span class="path"></span>`;
      li.querySelector(".reason").textContent = d.reason;
      li.querySelector(".path").textContent =
        `路径 ${d.path}（父 ${d.parentPath}）`;
      if (d.status === "pending") {
        const actions = document.createElement("div");
        actions.className = "actions";
        const accept = document.createElement("button");
        accept.textContent = "接受清洗";
        accept.onclick = (e) => { e.stopPropagation(); resolveDiff(d, "accepted"); };
        const restore = document.createElement("button");
        restore.textContent = "恢复原内容";
        restore.onclick = (e) => { e.stopPropagation(); resolveDiff(d, "restored"); };
        actions.append(accept, restore);
        li.appendChild(actions);
      }
      li.onclick = () => selectDiff(d.id);
      list.appendChild(li);
    }
  }

  function selectDiff(id) {
    state.selectedId = id;
    renderAll();
    const d = findDiff(id);
    if (d) scrollToMarks(d);
  }

  // 修复一个差异：接受清洗结果，或把原内容恢复到工作树。
  // 恢复后只重算该差异所在的相关子树，其余差异保持不动。
  function resolveDiff(d, how) {
    if (how === "restored") {
      if (!Engine.applyRestore(state.session, d)) {
        showMessage("恢复失败：找不到对应节点", "error");
        return;
      }
      d.status = "restored";
      const subtree = d.type === "removed-tag" ? d.path : d.path;
      Engine.recomputeSubtree(state.session, subtree);
    } else {
      d.status = "accepted";
    }
    state.staged = true;
    state.selectedId = d.id;
    showMessage("", "");
    renderAll();
  }

  // 结构树：展示工作树；被删除节点以幽灵形式挂在原父路径下，
  // 重写属性与被拦截链接标注在对应节点上。
  function renderTree() {
    const host = $("#tree-view");
    host.innerHTML = "";
    if (!state.session) return;
    const { workingRoot, pathMap } = state.session;
    const byPath = new Map();
    for (const d of diffs()) {
      if (!byPath.has(d.path)) byPath.set(d.path, []);
      byPath.get(d.path).push(d);
    }

    const build = (el, container) => {
      const path = pathMap.get(el) || "";
      const node = document.createElement("div");
      node.className = "tree-node";
      const tag = document.createElement("span");
      tag.className = "tag";
      tag.textContent = `<${el.tagName.toLowerCase()}>`;
      node.appendChild(tag);
      for (const attr of Array.from(el.attributes)) {
        const a = document.createElement("span");
        a.className = "attr";
        a.textContent = ` ${attr.name}="${attr.value}"`;
        node.appendChild(a);
      }
      for (const d of byPath.get(path) || []) {
        if (d.type === "removed-tag") continue;
        const why = document.createElement("span");
        why.className = "why";
        why.textContent = d.status === "pending"
          ? `⚠ ${d.reason}` : `✓ ${d.reason}`;
        node.appendChild(why);
        if (d.detail.attr) {
          const old = document.createElement("span");
          old.className = "attr old";
          old.textContent = ` ${d.detail.attr}="${d.detail.oldValue}"`;
          node.appendChild(old);
          if (d.detail.newValue) {
            const nw = document.createElement("span");
            nw.className = "attr new";
            nw.textContent = ` ${d.detail.attr}="${d.detail.newValue}"`;
            node.appendChild(nw);
          }
        }
      }
      if (path && (byPath.get(path) || []).some((d) => d.id === state.selectedId)) {
        node.classList.add("selected");
      }
      tag.onclick = () => {
        const ds = byPath.get(path);
        if (ds && ds.length) selectDiff(ds[0].id);
      };
      container.appendChild(node);
      // 幽灵节点：原树中在该父节点下被删除的子节点，按原路径顺序插入。
      const ghosts = diffs().filter(
        (d) => d.type === "removed-tag" && d.parentPath === path);
      const kids = Array.from(el.children).map((c) => ({
        el: c, ghost: false, path: pathMap.get(c) || "",
      }));
      for (const g of ghosts) {
        kids.push({ ghost: true, diff: g, path: g.path });
      }
      kids.sort((a, b) => Engine.comparePaths(a.path, b.path));
      for (const k of kids) {
        if (!k.ghost) {
          build(k.el, node);
        } else {
          node.appendChild(ghostNode(k.diff));
        }
      }
    };

    for (const child of Array.from(workingRoot.children)) {
      build(child, host);
    }
    for (const g of diffs().filter(
      (d) => d.type === "removed-tag" && d.parentPath === "/")) {
      host.appendChild(ghostNode(g));
    }
  }

  function ghostNode(d) {
    const node = document.createElement("div");
    node.className = "tree-node ghost";
    const tag = document.createElement("span");
    tag.className = "tag";
    tag.textContent = `<${d.tag}> （已删除）`;
    tag.onclick = () => selectDiff(d.id);
    const why = document.createElement("span");
    why.className = "why";
    why.textContent = d.reason;
    node.append(tag, why);
    if (d.id === state.selectedId) node.classList.add("selected");
    return node;
  }

  // 渲染预览：工作树内容 + 被删除节点以幽灵形式显示在原位置，
  // 用户查看被删除节点时仍能看到其上下文。
  function renderPreview() {
    const host = $("#preview");
    host.innerHTML = "";
    if (!state.session) return;
    const { workingRoot, originalRoot, pathMap } = state.session;
    const live = workingRoot.cloneNode(true);
    // 为安全起见，预览中移除一切脚本与事件（工作树本身已清洗，
    // 但恢复的原内容可能未清洗，这里仅做展示级隔离）。
    live.querySelectorAll("script,iframe,object,embed").forEach((n) => n.remove());
    live.querySelectorAll("*").forEach((n) => {
      for (const a of Array.from(n.attributes)) {
        if (a.name.toLowerCase().startsWith("on")) n.removeAttribute(a.name);
      }
    });
    // 标记有差异的节点。
    const markByPath = (path, cls) => {
      const el = Engine.locateWorking(workingRoot, pathMap, path);
      if (!el) return;
      const idx = Array.from(workingRoot.querySelectorAll("*")).indexOf(el);
      const cloneEls = live.querySelectorAll("*");
      if (idx >= 0 && cloneEls[idx]) cloneEls[idx].classList.add(cls);
    };
    for (const d of diffs()) {
      if (d.type !== "removed-tag" && d.status === "pending") {
        markByPath(d.path, "diff-mark");
      }
    }
    // 幽灵节点：把原树被删节点克隆到预览对应父节点中的原位置。
    const liveQueue = [[workingRoot, live]];
    while (liveQueue.length) {
      const [work, preview] = liveQueue.shift();
      const workPath = work === workingRoot ? "/" : pathMap.get(work);
      const ghosts = diffs().filter(
        (d) => d.type === "removed-tag" && d.parentPath === workPath);
      for (const g of ghosts) {
        const src = Engine.findOriginalByPath(originalRoot, g.path);
        if (!src) continue;
        const ghost = src.cloneNode(true);
        ghost.querySelectorAll("script").forEach((n) => n.remove());
        ghost.classList.add("ghost");
        ghost.dataset.diffId = g.id;
        ghost.addEventListener("click", (e) => {
          e.stopPropagation();
          selectDiff(g.id);
        });
        let anchor = null;
        const workKids = Array.from(work.children);
        const previewKids = Array.from(preview.children);
        for (let i = 0; i < workKids.length; i++) {
          const cp = pathMap.get(workKids[i]);
          if (cp && Engine.comparePaths(cp, g.path) > 0) {
            anchor = previewKids[i] || null;
            break;
          }
        }
        preview.insertBefore(ghost, anchor);
      }
      const workKids = Array.from(work.children);
      const previewKids = Array.from(preview.children)
        .filter((c) => !c.classList.contains("ghost"));
      for (let i = 0; i < workKids.length; i++) {
        if (previewKids[i]) liveQueue.push([workKids[i], previewKids[i]]);
      }
    }
    host.appendChild(live);
  }

  function scrollToMarks(d) {
    const host = $("#preview");
    host.querySelectorAll(".selected-mark").forEach(
      (n) => n.classList.remove("selected-mark"));
    const scrollTo = (el) => {
      if (el && el.scrollIntoView) {
        el.scrollIntoView({ block: "center", behavior: "smooth" });
      }
    };
    const ghost = host.querySelector(`[data-diff-id="${d.id}"]`);
    if (ghost) {
      ghost.classList.add("selected-mark");
      scrollTo(ghost);
      return;
    }
    const el = Engine.locateWorking(
      state.session.workingRoot, state.session.pathMap, d.path);
    if (el) {
      const all = state.session.workingRoot.querySelectorAll("*");
      const idx = Array.from(all).indexOf(el);
      const inPreview = host.querySelectorAll("*")[idx];
      if (inPreview) {
        inPreview.classList.add("selected-mark");
        scrollTo(inPreview);
      }
    }
  }

  // 导出安全内容：序列化当前工作树。
  function exportSafe() {
    if (!state.session) return;
    state.lastExport = Engine.exportHTML(state.session);
    $("#re-review-btn").disabled = false;
    showMessage(`已导出安全内容（${state.lastExport.length} 字符），可再次审阅`, "ok");
  }

  // 再次审阅导出内容：已解决项按稳定 key 带入，只显示剩余差异。
  function reReview() {
    if (state.lastExport == null) return;
    state.resolvedCarry = new Map(
      diffs().filter((d) => d.status !== "pending")
        .map((d) => [d.key, d.status]));
    state.session = newSession(state.originalHtml);
    state.selectedId = null;
    showMessage("已基于导出内容重新审阅，仅显示剩余差异", "ok");
    renderAll();
  }

  // 提交最终审阅。失败响应（含样例接口模拟失败）不改变页面选择与状态。
  async function submit() {
    if (!state.session) return;
    if (state.stale) {
      showMessage("后台已有新版本，本地暂存不能作为最终提交", "error");
      return;
    }
    const fail = $("#fail-mode").checked ? "?fail=1" : "";
    try {
      const data = await api(`/api/review/submit${fail}`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          baseVersion: state.baseVersion,
          html: Engine.exportHTML(state.session),
        }),
      });
      state.baseVersion = data.version;
      state.staged = false;
      state.resolvedCarry.clear();
      $("#version-label").textContent = `版本 v${data.version}`;
      showMessage("提交成功", "ok");
    } catch (err) {
      if (err.status === 409) {
        state.stale = true;
        $("#stale-banner").classList.remove("hidden");
        showMessage("提交被拒绝：版本已过期，本地暂存未提交", "error");
      } else {
        showMessage(`提交失败：${err.message}（页面选择保持不变）`, "error");
      }
      renderAll();
    }
  }

  // 取消审阅：丢弃工作树与暂存，原正文不变。
  function cancel() {
    state.staged = false;
    state.selectedId = null;
    state.resolvedCarry.clear();
    state.session = newSession(state.originalHtml);
    showMessage("已取消审阅，原正文未修改", "ok");
    renderAll();
  }

  async function pollVersion() {
    try {
      const data = await api("/api/version");
      if (state.baseVersion != null && data.version !== state.baseVersion) {
        if (!state.stale) {
          state.stale = true;
          $("#stale-banner").classList.remove("hidden");
          showMessage("检测到后台新版本，本地暂存不能作为最终提交", "error");
          renderAll();
        }
      }
    } catch { /* 轮询失败忽略 */ }
  }

  function renderAll() {
    renderProgress();
    renderDiffList();
    renderTree();
    renderPreview();
    $("#submit-btn").disabled = state.stale;
  }

  function init() {
    $("#filters").addEventListener("click", (e) => {
      const btn = e.target.closest("button[data-filter]");
      if (!btn) return;
      state.filter = btn.dataset.filter;
      document.querySelectorAll("#filters button").forEach(
        (b) => b.classList.toggle("active", b === btn));
      renderDiffList();
      renderProgress();
    });
    $("#export-btn").onclick = exportSafe;
    $("#re-review-btn").onclick = reReview;
    $("#submit-btn").onclick = submit;
    $("#cancel-btn").onclick = cancel;
    $("#reload-version").onclick = () => {
      state.resolvedCarry.clear();
      loadContent();
    };
    loadContent().catch((e) => showMessage(`加载失败：${e.message}`, "error"));
    setInterval(pollVersion, 3000);
  }

  document.addEventListener("DOMContentLoaded", init);
  return { state };
})();
