// CSP 生成器 UI 逻辑：加载清单、渲染来源、生成策略、差异展示、确认与撤销。
(function () {
  "use strict";
  const Engine = window.PolicyEngine;

  const state = {
    manifest: null,
    selections: {}, // directive -> Set<value>
    level: "standard",
    confirmed: null, // 上一确认策略 { directives, text }
    history: [], // 确认策略快照栈，用于撤销收紧
    pendingLevel: null,
  };

  const $ = (id) => document.getElementById(id);

  // fetchWithRetry 带超时与重试的请求；CSP 接口延迟时会触发重试。
  async function fetchWithRetry(url, { timeoutMs = 1200, retries = 3 } = {}) {
    let lastError;
    for (let attempt = 1; attempt <= retries; attempt++) {
      const controller = new AbortController();
      const timer = setTimeout(() => controller.abort(), timeoutMs);
      try {
        const resp = await fetch(url, { signal: controller.signal });
        clearTimeout(timer);
        if (!resp.ok) throw new Error(`HTTP ${resp.status}`);
        return await resp.json();
      } catch (err) {
        clearTimeout(timer);
        lastError = err;
        setStatus(`接口延迟，第 ${attempt} 次请求超时，正在重试…`, "retrying");
        await new Promise((r) => setTimeout(r, 300 * attempt));
      }
    }
    throw lastError;
  }

  function setStatus(text, cls) {
    const el = $("api-status");
    el.textContent = text;
    el.className = `api-status ${cls || ""}`;
  }

  // levelAllows 判断某来源在指定严格程度下是否允许保留。
  function levelAllows(value, status, level) {
    if (status === "illegal") return false;
    if (level === "loose") return true;
    if (value === "*") return false;
    if (level === "standard") return true;
    // strict
    if (status === "unknown") return false;
    if (value === "'unsafe-inline'" || value === "'unsafe-eval'") return false;
    if (value === "data:" || value === "blob:") return false;
    if (value.includes("*.")) return false;
    return true;
  }

  function defaultSelections() {
    const sel = {};
    for (const dir of state.manifest.directives) {
      sel[dir.name] = new Set();
      for (const src of dir.sources) {
        const res = Engine.validateSource(src.value);
        if (src.status === "known" && res.ok && levelAllows(src.value, src.status, state.level)) {
          sel[dir.name].add(res.value);
        }
      }
    }
    return sel;
  }

  function currentSelectionsArray() {
    const out = {};
    for (const [name, set] of Object.entries(state.selections)) {
      out[name] = [...set];
    }
    return out;
  }

  function renderDirectives() {
    const host = $("directives");
    host.innerHTML = "";
    for (const dir of state.manifest.directives) {
      const box = document.createElement("div");
      box.className = "directive";
      box.innerHTML = `<h3>${dir.name}（${dir.label}）</h3>`;
      const seen = new Set();
      for (const src of dir.sources) {
        const res = Engine.validateSource(src.value);
        const illegal = src.status === "illegal" || !res.ok;
        const dup = seen.has(src.value.trim().toLowerCase());
        seen.add(src.value.trim().toLowerCase());
        const row = document.createElement("label");
        row.className = `source ${illegal ? "illegal" : ""} ${src.status === "unknown" ? "unknown" : ""}`;
        const checked = state.selections[dir.name] && state.selections[dir.name].has(src.value);
        row.innerHTML =
          `<input type="checkbox" ${illegal ? "disabled" : ""} ${checked ? "checked" : ""} />` +
          `<code>${src.value}</code>` +
          (illegal ? `<span class="tag illegal">非法：${src.reason || res.reason}</span>` : "") +
          (src.status === "unknown" ? `<span class="tag unknown">未知来源</span>` : "") +
          (dup ? `<span class="tag dup">重复</span>` : "");
        if (!illegal) {
          row.querySelector("input").addEventListener("change", (e) => {
            if (e.target.checked) state.selections[dir.name].add(src.value);
            else state.selections[dir.name].delete(src.value);
            refresh();
          });
        }
        box.appendChild(row);
      }
      host.appendChild(box);
    }
  }

  function renderDiff(diff) {
    const host = $("diff-output");
    if (!diff.length) {
      host.textContent = "无变化";
      return;
    }
    host.innerHTML = diff
      .map((d) => {
        const parts = [];
        if (d.added.length) parts.push(`<span class="added">+ ${d.added.join(" ")}</span>`);
        if (d.removed.length) parts.push(`<span class="removed">- ${d.removed.join(" ")}</span>`);
        return `<div><span class="dir-name">${d.directive}:</span> ${parts.join(" ")}</div>`;
      })
      .join("");
  }

  function renderIssues(issues) {
    const host = $("issues");
    host.innerHTML = "";
    for (const issue of issues) {
      const li = document.createElement("li");
      li.className = issue.level;
      li.textContent = issue.text;
      host.appendChild(li);
    }
    // 未知来源保留告警
    for (const dir of state.manifest.directives) {
      for (const src of dir.sources) {
        if (src.status === "unknown") {
          const li = document.createElement("li");
          li.className = "warn";
          li.textContent = `${dir.name}: 未知来源 ${src.value} 保留告警，请人工确认`;
          host.appendChild(li);
        }
      }
    }
  }

  // refresh 规则变化后重新生成策略并展示与上一确认策略的差异。
  function refresh() {
    const policy = Engine.buildPolicy(currentSelectionsArray());
    $("policy-output").textContent = policy.text || "（空策略）";
    const base = state.confirmed ? state.confirmed.directives : {};
    renderDiff(Engine.diffPolicies(base, policy.directives));
    renderIssues(policy.issues);
    $("confirm-btn").disabled = false;
    $("undo-btn").disabled = state.history.length === 0;
  }

  function confirmPolicy() {
    const policy = Engine.buildPolicy(currentSelectionsArray());
    if (state.confirmed) state.history.push(state.confirmed);
    state.confirmed = { directives: policy.directives, text: policy.text };
    refresh();
  }

  // undoTighten 撤销一次收紧：恢复上一确认策略及其来源选择。
  function undoTighten() {
    const prev = state.history.pop();
    if (!prev) return;
    state.confirmed = prev;
    for (const name of Object.keys(state.selections)) {
      state.selections[name] = new Set(prev.directives[name] || []);
    }
    renderDirectives();
    refresh();
  }

  // onLevelChange 切换严格程度：先展示差异，确认后才应用。
  function onLevelChange(nextLevel) {
    const candidate = {};
    for (const dir of state.manifest.directives) {
      candidate[dir.name] = [...state.selections[dir.name]].filter((v) => {
        const src = dir.sources.find((s) => s.value === v);
        return levelAllows(v, src ? src.status : "known", nextLevel);
      });
    }
    const candidatePolicy = Engine.buildPolicy(candidate);
    const base = state.confirmed ? state.confirmed.directives : {};
    renderDiff(Engine.diffPolicies(base, candidatePolicy.directives));
    state.pendingLevel = { level: nextLevel, candidate };
    $("pending-confirm").classList.remove("hidden");
  }

  function applyPendingLevel() {
    const pending = state.pendingLevel;
    if (!pending) return;
    state.level = pending.level;
    for (const [name, values] of Object.entries(pending.candidate)) {
      state.selections[name] = new Set(values);
    }
    state.pendingLevel = null;
    $("pending-confirm").classList.add("hidden");
    renderDirectives();
    refresh();
  }

  function cancelPendingLevel() {
    state.pendingLevel = null;
    $("pending-confirm").classList.add("hidden");
    document.querySelector(`input[name="level"][value="${state.level}"]`).checked = true;
    refresh();
  }

  async function init() {
    try {
      const health = await fetchWithRetry("/api/csp");
      setStatus(`数据模拟器已连接（第 ${health.hit} 次请求成功）`, "ok");
      state.manifest = await fetchWithRetry("/api/resources");
    } catch (err) {
      setStatus(`数据模拟器连接失败：${err.message}`, "fail");
      return;
    }
    state.selections = defaultSelections();
    renderDirectives();
    refresh();
    confirmPolicy(); // 初始策略作为首个确认基线

    document.querySelectorAll('input[name="level"]').forEach((radio) => {
      radio.addEventListener("change", (e) => onLevelChange(e.target.value));
    });
    $("confirm-btn").addEventListener("click", confirmPolicy);
    $("undo-btn").addEventListener("click", undoTighten);
    $("apply-level-btn").addEventListener("click", applyPendingLevel);
    $("cancel-level-btn").addEventListener("click", cancelPendingLevel);
  }

  init();
})();
