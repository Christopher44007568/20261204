// console.js — wiring for the Go response-service test console
// (fault rules, tabs, event/audit refresh, polling).

const $ = (id) => document.getElementById(id);
let deps = null;
let autoAudit = true;
let pollTimer = null;

function escapeHtml(s) {
  return String(s ?? "").replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));
}

async function apiPost(path, body) {
  const res = await fetch(path, {
    method: "POST", headers: { "Content-Type": "application/json" },
    body: body ? JSON.stringify(body) : "{}",
  });
  const data = await res.json().catch(() => ({}));
  if (!res.ok) throw new Error(data?.error?.reason || `HTTP ${res.status}`);
  return data;
}

function currentPageId() {
  return deps?.getCurrentPage?.() || null;
}

function resolveTarget(raw) {
  if (raw === "custom") return $("faultTargetCustom").value.trim();
  if (raw.includes("__CURRENT__")) {
    const pid = currentPageId();
    if (!pid) return null;
    return raw.replace("__CURRENT__", pid);
  }
  return raw;
}

async function refreshFaultConfig() {
  try {
    const cfg = await fetch("/__api/fault", { cache: "no-store" }).then((r) => r.json());
    const ul = $("faultRuleList");
    if (!cfg.rules || cfg.rules.length === 0) {
      ul.innerHTML = '<li class="muted">无活跃规则（默认全部健康）</li>';
      return;
    }
    ul.innerHTML = cfg.rules.map((r) => `<li>
      <span class="r-target">${escapeHtml(r.target)}</span>
      <span class="r-status">→ ${r.status}</span>
      <span>times=${r.times === 0 ? "∞" : r.times} / remaining=${r.remaining < 0 ? "∞" : r.remaining}</span>
      <span>delay=${r.delayMs || 0}ms</span>
      <span class="r-rem">${escapeHtml(r.reason || "")}</span>
    </li>`).join("");
  } catch (err) {
    $("faultRuleList").innerHTML = `<li class="muted">配置读取失败：${escapeHtml(err.message)}</li>`;
  }
}

async function applyRule(rule, { replace = true } = {}) {
  if (!rule.target) {
    alert("请先在阅读区打开一个页面，或填写自定义 target（如 page:quickstart）");
    return;
  }
  try {
    if (replace) await apiPost("/__api/fault/arm", { rules: [rule] });
    else await apiPost("/__api/fault/add", { rule });
    await refreshFaultConfig();
    deps?.events?.add?.("ok", "fault-applied", `故障规则已${replace ? "武装" : "追加"}：${rule.target} → ${rule.status}（times=${rule.times}，delay=${rule.delayMs}ms）`);
  } catch (err) {
    deps?.events?.add?.("error", "fault-apply", err.message);
    alert("故障配置失败：" + err.message);
  }
}

function readFormRule() {
  const target = resolveTarget($("faultTargetSelect").value);
  return {
    target,
    status: Number($("faultStatus").value) || 503,
    times: Number($("faultTimes").value) || 0,
    delayMs: Number($("faultDelay").value) || 0,
    reason: $("faultReason").value.trim(),
  };
}

function bindTabs() {
  document.querySelectorAll(".console-tabs .tab").forEach((tab) => {
    tab.addEventListener("click", () => {
      document.querySelectorAll(".console-tabs .tab").forEach((t) => t.classList.toggle("active", t === tab));
      const name = tab.dataset.tab;
      document.querySelectorAll(".tab-pane").forEach((pane) => {
        pane.hidden = pane.dataset.pane !== name;
      });
      if (name === "events") deps?.refreshEvents?.();
      if (name === "audit") deps?.refreshAudit?.();
    });
  });
}

function bindFaultControls() {
  $("faultTargetSelect").addEventListener("change", () => {
    $("faultTargetCustom").hidden = $("faultTargetSelect").value !== "custom";
  });
  $("applyFaultBtn").addEventListener("click", () => applyRule(readFormRule()));
  $("refreshFaultBtn").addEventListener("click", refreshFaultConfig);
  $("resetFaultBtn").addEventListener("click", async () => {
    await apiPost("/__api/fault/reset");
    await refreshFaultConfig();
    deps?.events?.add?.("info", "fault-reset", "故障脚本已重置，全部响应恢复健康");
  });
  $("replayFaultBtn").addEventListener("click", async () => {
    try {
      const data = await apiPost("/__api/fault/replay");
      await refreshFaultConfig();
      deps?.events?.add?.("ok", "fault-replay", `脚本已重放（${data.replayedSteps} 步）`);
    } catch (err) {
      alert("重放失败：" + err.message);
    }
  });
  $("demoMismatchBtn").addEventListener("click", () => deps?.runLateDemo?.());
  document.querySelectorAll("[data-quick]").forEach((btn) => {
    btn.addEventListener("click", () => {
      const parts = btn.dataset.quick.split(":");
      const kind = parts[0];
      const cur = parts[1] || "";
      const status = Number(parts[2]) || 503;
      const times = Number(parts[3] ?? 1);
      const delayMs = Number(parts[4] ?? 0);
      const target = `${kind}:${cur}`.replace("__CURRENT__", currentPageId() || "");
      if (!target || target.endsWith(":")) {
        alert("请先打开一个页面，再使用针对当前页的快捷故障");
        return;
      }
      const reason = `快捷注入失败响应：${target} → ${status}（重复测试用）`;
      $("faultTargetSelect").value = target.includes("late:") ? "late:__CURRENT__" : "page:__CURRENT__";
      $("faultStatus").value = status;
      $("faultTimes").value = times;
      $("faultDelay").value = delayMs;
      $("faultReason").value = reason;
      applyRule({ target, status, times, delayMs, reason });
    });
  });
  $("auditAutoBtn").addEventListener("click", () => {
    autoAudit = !autoAudit;
    $("auditAutoBtn").textContent = `自动刷新：${autoAudit ? "开" : "关"}`;
  });
}

function startPolling() {
  if (pollTimer) clearInterval(pollTimer);
  pollTimer = setInterval(() => {
    const consoleEl = $("testConsole");
    if (!consoleEl || consoleEl.hidden) return;
    const auditPane = document.querySelector('.tab-pane[data-pane="audit"]');
    const eventsPane = document.querySelector('.tab-pane[data-pane="events"]');
    if (autoAudit && auditPane && !auditPane.hidden) deps?.refreshAudit?.();
    if (eventsPane && !eventsPane.hidden) deps?.refreshEvents?.();
  }, 2000);
}

export function refreshAll() {
  refreshFaultConfig();
  deps?.refreshEvents?.();
  deps?.refreshAudit?.();
}

export function wireConsole(dependencies) {
  deps = dependencies;
  bindTabs();
  bindFaultControls();
  startPolling();
  refreshFaultConfig();
}

wireConsole.refreshAll = refreshAll;
