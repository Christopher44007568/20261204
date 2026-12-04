(function () {
  "use strict";

  const core = window.AnchorCore;
  const dom = window.AnchorDOM;

  let requestCounter = 0;
  function nextRequestId() {
    requestCounter += 1;
    return "req-" + Date.now().toString(36) + "-" + requestCounter;
  }

  /*
   * 带对账信息的 fetch：
   * - 每个请求携带 X-Request-Id，服务端原样回传
   * - 支持 AbortSignal，快速切换目标时中断进行中的请求
   * - 返回响应头中的延迟与请求 ID，便于前后端对账
   */
  async function request(path, options, signal) {
    const requestId = nextRequestId();
    const init = Object.assign({ headers: {} }, options || {});
    init.headers = Object.assign(
      { "Content-Type": "application/json", "X-Request-Id": requestId },
      init.headers
    );
    if (signal) init.signal = signal;
    const response = await fetch(path, init);
    const reconciliation = {
      requestId,
      echoedRequestId: response.headers.get("X-Request-Id"),
      serverDelayMs: Number(response.headers.get("X-Server-Delay-Ms") || 0),
      status: response.status,
    };
    if (response.status === 204) return { data: null, reconciliation };
    const data = await response.json();
    if (!response.ok) {
      const err = new Error(data.error || ("HTTP " + response.status));
      err.reconciliation = reconciliation;
      throw err;
    }
    return { data, reconciliation };
  }

  const state = {
    sources: [],
    currentSourceId: null,
    currentVersion: "v1",
    excerpts: [],
    // 当前展示版本的快照；切换中断时保留它，不清空。
    viewSnapshot: { sourceId: null, version: null, excerpts: [] },
    loadController: null,
    saveInFlight: 0,
    // 每次切换目标自增；旧代次的异步结果一律丢弃，防止慢响应覆盖新视图。
    generation: 0,
  };

  const els = {};
  document.addEventListener("DOMContentLoaded", init);

  async function init() {
    cacheElements();
    bindEvents();
    await loadSources();
    if (state.sources.length) {
      await switchTarget(state.sources[0].id, state.sources[0].versions[0]);
    }
  }

  function cacheElements() {
    [
      "sourceSelect", "versionSelect", "frame", "excerptList", "selectionToolbar",
      "toast", "confirmOverlay", "confirmMessage", "confirmDeleteBtn",
      "confirmCancelBtn", "exportJsonBtn", "exportTxtBtn", "saveNoteInput",
      "statusLine", "reloadFrameBtn",
    ].forEach((id) => {
      els[id] = document.getElementById(id);
    });
    els.frame.setAttribute("sandbox", "allow-scripts");
  }

  function bindEvents() {
    els.sourceSelect.addEventListener("change", () => {
      const source = state.sources.find((s) => s.id === els.sourceSelect.value);
      switchTarget(source.id, source.versions[0]);
    });
    els.versionSelect.addEventListener("change", () => {
      switchTarget(state.currentSourceId, els.versionSelect.value);
    });
    els.reloadFrameBtn.addEventListener("click", () => {
      switchTarget(state.currentSourceId, state.currentVersion);
    });
    els.exportJsonBtn.addEventListener("click", () => exportData("json"));
    els.exportTxtBtn.addEventListener("click", () => exportData("txt"));
    els.confirmCancelBtn.addEventListener("click", hideConfirm);
    els.confirmOverlay.addEventListener("click", (event) => {
      if (event.target === els.confirmOverlay) hideConfirm();
    });
    document.getElementById("saveExcerptBtn").addEventListener("click", saveSelection);
  }

  async function loadSources() {
    const { data } = await request("/api/sources");
    state.sources = data;
    els.sourceSelect.innerHTML = "";
    data.forEach((source) => {
      const option = document.createElement("option");
      option.value = source.id;
      option.textContent = source.title + "（" + source.id + "）";
      els.sourceSelect.appendChild(option);
    });
  }

  function sourceUrl(source, version) {
    const params = new URLSearchParams({ version });
    return source.path + "?" + params.toString();
  }

  /*
   * 快速切换目标：
   * - abort 上一轮加载请求，旧响应即使晚到也不会覆盖新视图
   * - iframe 直接导航，保留 state.viewSnapshot 直到新视图就绪，
   *   处理中断时界面仍展示完整的前一版本
   * - 保存中的写请求不中断（避免半截写入），完成后按来源重新对账
   */
  async function switchTarget(sourceId, version) {
    const source = state.sources.find((s) => s.id === sourceId);
    if (!source) return;
    if (state.loadController) state.loadController.abort();
    state.loadController = new AbortController();
    const controller = state.loadController;
    const generation = ++state.generation;

    state.currentSourceId = sourceId;
    state.currentVersion = version;
    els.sourceSelect.value = sourceId;
    renderVersionOptions(source, version);
    setStatus("正在加载 " + source.title + " · " + version + " …");

    try {
      const [excerptResult] = await Promise.all([
        request("/api/excerpts?sourceId=" + encodeURIComponent(sourceId), {
          method: "GET",
        }, controller.signal),
        loadFrame(source, version),
      ]);
      if (controller.signal.aborted || generation !== state.generation) return;
      state.excerpts = excerptResult.data;
      state.viewSnapshot = {
        sourceId,
        version,
        excerpts: excerptResult.data.map((item) => Object.assign({}, item)),
      };
      reconcileExcerpts();
      renderExcerptList();
      setStatus("已加载 " + source.title + " · " + version +
        "（服务端延迟 " + excerptResult.reconciliation.serverDelayMs + "ms，请求 " +
        excerptResult.reconciliation.echoedRequestId + "）");
    } catch (err) {
      if (err.name === "AbortError") {
        setStatus("已切换目标，旧请求中断；前一版本摘录保持不变。");
        return;
      }
      showToast("加载失败：" + err.message, "error");
      setStatus("加载失败，仍显示前一版本。");
    }
  }

  function renderVersionOptions(source, selected) {
    els.versionSelect.innerHTML = "";
    source.versions.forEach((version) => {
      const option = document.createElement("option");
      option.value = version;
      option.textContent = version;
      if (version === selected) option.selected = true;
      els.versionSelect.appendChild(option);
    });
  }

  function loadFrame(source, version) {
    return new Promise((resolve, reject) => {
      const frame = els.frame;
      const cleanup = () => {
        frame.removeEventListener("load", onLoad);
        frame.removeEventListener("error", onError);
      };
      const onLoad = () => {
        cleanup();
        bindFrameSelection(frame);
        resolve();
      };
      const onError = () => {
        cleanup();
        reject(new Error("隔离页面加载失败"));
      };
      frame.addEventListener("load", onLoad);
      frame.addEventListener("error", onError);
      frame.src = sourceUrl(source, version);
    });
  }

  function frameDoc() {
    return els.frame.contentDocument;
  }

  function setStatus(text) {
    els.statusLine.textContent = text;
  }

  function bindFrameSelection(frame) {
    const doc = frame.contentDocument;
    doc.addEventListener("mouseup", () => {
      setTimeout(() => positionToolbar(doc), 0);
    });
    doc.addEventListener("selectionchange", () => {
      const selection = doc.getSelection();
      if (!selection || selection.isCollapsed) hideToolbar();
    });
  }

  function positionToolbar(doc) {
    const selection = doc.getSelection();
    if (!selection || selection.isCollapsed || !selection.toString().trim()) {
      hideToolbar();
      return;
    }
    const rect = selection.getRangeAt(0).getBoundingClientRect();
    const frameRect = els.frame.getBoundingClientRect();
    els.selectionToolbar.style.display = "block";
    const top = window.scrollY + frameRect.top + rect.top - 44;
    const left = window.scrollX + frameRect.left + rect.left;
    els.selectionToolbar.style.top = Math.max(8, top) + "px";
    els.selectionToolbar.style.left = Math.max(8, left) + "px";
  }

  function hideToolbar() {
    els.selectionToolbar.style.display = "none";
  }

  async function saveSelection() {
    const doc = frameDoc();
    const selection = doc.getSelection();
    if (!selection || selection.isCollapsed) {
      showToast("请先在隔离页面中选择要摘录的文本。", "error");
      return;
    }
    const range = selection.getRangeAt(0);
    const text = core.normalizeText(range.toString());
    if (!text) return;
    const source = state.sources.find((s) => s.id === state.currentSourceId);
    const locator = dom.serializeRange(doc, range);
    const payload = {
      text,
      titlePath: dom.buildTitlePath(doc, range.startContainer),
      sourceId: source.id,
      sourcePath: source.path,
      sourceTitle: source.title,
      locator,
      note: core.normalizeText(els.saveNoteInput.value),
    };

    state.saveInFlight += 1;
    setStatus("正在保存摘录…（服务端延迟响应中）");
    const generation = state.generation;
    try {
      const { data: saved, reconciliation } = await request("/api/excerpts", {
        method: "POST",
        body: JSON.stringify(payload),
      });
      if (generation === state.generation && saved.sourceId === state.currentSourceId) {
        state.excerpts.push(saved);
        renderExcerptList();
        paintHighlight(saved);
      }
      showToast("已保存，请求 " + reconciliation.echoedRequestId +
        "，延迟 " + reconciliation.serverDelayMs + "ms");
      els.saveNoteInput.value = "";
      hideToolbar();
      selection.removeAllRanges();
    } catch (err) {
      showToast("保存失败：" + err.message, "error");
    } finally {
      state.saveInFlight -= 1;
    }
  }

  /*
   * 对当前页面的全部摘录做定位对账：
   * 能按 XPath 或上下文重新定位的保持 active 并高亮；
   * 无法定位时保留摘录内容，仅回写 stale 状态。
   */
  function reconcileExcerpts() {
    const doc = frameDoc();
    if (!doc) return;
    dom.clearHighlights(doc);
    const generation = state.generation;
    state.excerpts.forEach((excerpt) => {
      const result = dom.relocate(doc, excerpt);
      if (result) {
        if (excerpt.status === "stale") {
          patchStatus(excerpt.id, "active", generation);
          excerpt.status = "active";
        }
        dom.highlightRange(doc, result.range, excerpt.id);
      } else if (excerpt.status !== "stale") {
        excerpt.status = "stale";
        patchStatus(excerpt.id, "stale", generation);
      }
    });
  }

  async function patchStatus(id, status, generation) {
    try {
      await request("/api/excerpts/" + encodeURIComponent(id) + "/status", {
        method: "PATCH",
        body: JSON.stringify({ status }),
      });
      if (generation != null && generation !== state.generation) return;
    } catch (err) {
      if (generation != null && generation !== state.generation) return;
      showToast("状态同步失败：" + err.message, "error");
    }
  }

  function paintHighlight(excerpt) {
    const doc = frameDoc();
    const result = dom.relocate(doc, excerpt);
    if (result) dom.highlightRange(doc, result.range, excerpt.id);
  }

  function renderExcerptList() {
    els.excerptList.innerHTML = "";
    if (!state.excerpts.length) {
      const empty = document.createElement("p");
      empty.className = "empty";
      empty.textContent = "当前来源暂无摘录，在左侧页面选择文本即可保存。";
      els.excerptList.appendChild(empty);
      return;
    }
    state.excerpts.forEach((excerpt) => {
      const card = document.createElement("article");
      card.className = "excerpt-card" + (excerpt.status === "stale" ? " is-stale" : "");
      card.dataset.excerptId = excerpt.id;
      card.dataset.testid = "excerpt-card";

      const quote = document.createElement("blockquote");
      quote.textContent = excerpt.text;
      card.appendChild(quote);

      const meta = document.createElement("dl");
      meta.className = "meta";
      [
        ["标题路径", excerpt.titlePath],
        ["来源身份", excerpt.sourceId],
        ["来源路径", excerpt.sourcePath],
        ["状态", excerpt.status === "stale" ? "失效（引文在当前页面无法定位，内容已保留）" : "有效"],
      ].forEach(([label, value]) => {
        const term = document.createElement("dt");
        term.textContent = label;
        const detail = document.createElement("dd");
        detail.textContent = value;
        meta.appendChild(term);
        meta.appendChild(detail);
      });
      card.appendChild(meta);

      if (excerpt.note) {
        const note = document.createElement("p");
        note.className = "note";
        note.textContent = "笔记：" + excerpt.note;
        card.appendChild(note);
      }

      const actions = document.createElement("div");
      actions.className = "actions";
      const locateBtn = document.createElement("button");
      locateBtn.type = "button";
      locateBtn.textContent = "重新定位";
      locateBtn.addEventListener("click", () => {
        const result = dom.relocate(frameDoc(), excerpt);
        if (result) {
          if (excerpt.status === "stale") {
            excerpt.status = "active";
            patchStatus(excerpt.id, "active");
            renderExcerptList();
          }
          dom.highlightRange(frameDoc(), result.range, excerpt.id);
          showToast("已通过" + result.strategy + "策略重新定位。");
        } else {
          showToast("仍然无法定位，摘录保持失效状态。", "error");
        }
      });
      const deleteBtn = document.createElement("button");
      deleteBtn.type = "button";
      deleteBtn.className = "danger";
      deleteBtn.dataset.testid = "delete-excerpt";
      deleteBtn.textContent = "删除";
      deleteBtn.addEventListener("click", () => requestDelete(excerpt));
      actions.appendChild(locateBtn);
      actions.appendChild(deleteBtn);
      card.appendChild(actions);

      els.excerptList.appendChild(card);
    });
  }

  /*
   * 删除必须明确确认；失效摘录使用更强的确认文案，
   * 并要求勾选“我已知晓”后删除按钮才可用。
   */
  function requestDelete(excerpt) {
    const overlay = els.confirmOverlay;
    const isStale = excerpt.status === "stale";
    els.confirmMessage.innerHTML = "";
    const title = document.createElement("h3");
    title.textContent = isStale ? "确认删除失效摘录？" : "确认删除摘录？";
    const body = document.createElement("p");
    body.textContent = isStale
      ? "该摘录在当前页面已无法定位，但引文与来源信息仍完整保留。删除后不可恢复。"
      : "删除后该摘录及其定位信息将被移除，且不可恢复。";
    const quoteLine = document.createElement("blockquote");
    quoteLine.textContent = "「" + excerpt.text + "」";
    els.confirmMessage.appendChild(title);
    els.confirmMessage.appendChild(body);
    els.confirmMessage.appendChild(quoteLine);

    let ack = null;
    if (isStale) {
      ack = document.createElement("label");
      ack.className = "ack";
      const checkbox = document.createElement("input");
      checkbox.type = "checkbox";
      checkbox.dataset.testid = "stale-delete-ack";
      checkbox.addEventListener("change", () => {
        els.confirmDeleteBtn.disabled = !checkbox.checked;
      });
      ack.appendChild(checkbox);
      ack.appendChild(document.createTextNode(" 我已知晓这是失效摘录，确认永久删除。"));
      els.confirmMessage.appendChild(ack);
    }
    els.confirmDeleteBtn.disabled = Boolean(isStale);
    overlay.hidden = false;
    overlay.dataset.excerptId = excerpt.id;
    els.confirmDeleteBtn.onclick = async () => {
      try {
        await request("/api/excerpts/" + encodeURIComponent(excerpt.id), { method: "DELETE" });
        state.excerpts = state.excerpts.filter((item) => item.id !== excerpt.id);
        renderExcerptList();
        const doc = frameDoc();
        if (doc) {
          const mark = doc.querySelector('mark[data-excerpt-id="' + excerpt.id + '"]');
          if (mark) {
            const parent = mark.parentNode;
            while (mark.firstChild) parent.insertBefore(mark.firstChild, mark);
            parent.removeChild(mark);
          }
        }
        showToast("摘录已删除。");
      } catch (err) {
        showToast("删除失败：" + err.message, "error");
      } finally {
        hideConfirm();
      }
    };
  }

  function hideConfirm() {
    els.confirmOverlay.hidden = true;
    delete els.confirmOverlay.dataset.excerptId;
    els.confirmDeleteBtn.onclick = null;
  }

  async function exportData(kind) {
    const query = kind === "txt" ? "format=txt" : "";
    try {
      const response = await fetch("/api/export?" + query, { headers: { "X-Request-Id": nextRequestId() } });
      const blob = await response.blob();
      const url = URL.createObjectURL(blob);
      const link = document.createElement("a");
      link.href = url;
      link.download = kind === "txt" ? "excerpts.txt" : "excerpts.safe.json";
      document.body.appendChild(link);
      link.click();
      link.remove();
      URL.revokeObjectURL(url);
      showToast(kind === "txt" ? "纯文本导出已生成。" : "安全笔记 JSON 已生成（不含可执行 HTML）。");
    } catch (err) {
      showToast("导出失败：" + err.message, "error");
    }
  }

  let toastTimer = null;
  function showToast(message, level) {
    els.toast.textContent = message;
    els.toast.className = "toast" + (level === "error" ? " is-error" : "");
    if (toastTimer) clearTimeout(toastTimer);
    toastTimer = setTimeout(() => {
      els.toast.className = "toast";
    }, 3200);
  }
})();
