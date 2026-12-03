import { api, unwrapView, ApiError } from "./api.js";
import { stageHTML } from "./render.js";
import { createStageSession, createTraceLog, guardCallback } from "./workflow.js";

const stageEl = document.getElementById("stage");
const closedEl = document.getElementById("stage-closed");
const toastEl = document.getElementById("toast");
const epochEl = document.querySelector('[data-testid="stage-epoch"]');

const session = createStageSession();
const trace = createTraceLog();

const initialCase = new URLSearchParams(location.search).get("case") || "PUB-2026-0035";
const state = {
  caseId: initialCase,
  catalog: null,
  view: null,
  caseList: [],
  traceEntries: trace.entries,
  dismissedConfirm: new Set(),
  busy: false,
  stageOpen: true,
};

let toastTimer = null;
function toast(message, kind = "info") {
  toastEl.textContent = message;
  toastEl.className = `toast show ${kind}`;
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => { toastEl.className = "toast"; }, 4200);
}

function updateEpoch() {
  if (epochEl) epochEl.textContent = `出版物环节会话 epoch=${session.epoch()}`;
}

function render() {
  if (!state.view || !state.catalog) return;
  stageEl.innerHTML = stageHTML(state);
  updateEpoch();
}

async function loadCase() {
  const view = await api.getCase(state.caseId);
  state.view = view;
  return view;
}

// Runs an action with the current stage epoch token. A response that arrives
// after close/re-enter belongs to an old callback: it is discarded and
// recorded in the trace panel instead of mutating the new view.
async function guarded(label, fn) {
  const token = session.token();
  const result = await fn();
  if (!session.isCurrent(token)) {
    guardCallback(session, trace, token, label, () => {});
    render();
    return null;
  }
  return result;
}

function adoptError(err) {
  if (err instanceof ApiError) {
    if (err.code === "STALE_REVISION" && err.body && err.body.case) {
      state.view = err.body.case;
      render();
      toast("请求基于过期版本，已丢弃旧回调并刷新为服务端保存结果", "warn");
      return;
    }
    toast(`${err.code}: ${err.message}`, "error");
    if (err.body && err.body.checklist && state.view) {
      state.view.checklist = err.body.checklist;
      if (err.body.consistency) state.view.consistency = err.body.consistency;
      render();
    }
  } else {
    toast(err.message || String(err), "error");
  }
}

async function boot() {
  session.enter();
  try {
    const [catalog, list] = await Promise.all([api.catalog(), api.listCases()]);
    state.catalog = catalog;
    state.caseList = (list.cases || []).map((c) => ({ id: c.id, title: c.title }));
    if (!state.caseList.some((c) => c.id === state.caseId) && state.caseList.length) {
      state.caseId = state.caseList[0].id;
    }
    await loadCase();
    bindEvents();
    render();
    updateEpoch();
  } catch (err) {
    toast(`启动失败：${err.message}`, "error");
  }
}

function closeStage() {
  session.close();
  state.stageOpen = false;
  stageEl.classList.add("hidden");
  closedEl.classList.remove("hidden");
  updateEpoch();
}

async function reenterStage() {
  session.enter();
  state.stageOpen = true;
  closedEl.classList.add("hidden");
  stageEl.classList.remove("hidden");
  try {
    await loadCase();
    render();
    toast("已重新进入出版物环节，展示的是服务端保存结果", "ok");
  } catch (err) {
    adoptError(err);
  }
  updateEpoch();
}

function bindEvents() {
  document.addEventListener("click", onDocumentClick);
  document.addEventListener("change", onDocumentChange);
}

async function onDocumentClick(event) {
  const el = event.target.closest("[data-action]");
  if (!el) return;
  const action = el.dataset.action;
  if (action === "reenter-stage") return reenterStage();
  if (action === "close-stage") return closeStage();
  if (!state.view) return;
  const cid = state.view.id;
  const rev = state.view.revision;

  try {
    switch (action) {
      case "new-case": {
        const view = unwrapView(await api.createCase({ article_type: "" }));
        state.caseId = view.id;
        state.view = view;
        state.caseList = [{ id: view.id, title: view.title || "未命名投稿" }, ...state.caseList];
        history.replaceState(null, "", `?case=${encodeURIComponent(view.id)}`);
        render();
        toast("已新建空白受理单，请选择文章类型", "ok");
        break;
      }
      case "delete-source": {
        const sourceId = state.view.source_id;
        await guarded("删除源对象", () => api.deleteSource(sourceId));
        await loadCase();
        render();
        toast(`源对象 ${sourceId} 已删除；页面仍展示已保存的受理结果`, "warn");
        break;
      }
      case "confirm-decl": {
        const declId = el.dataset.decl;
        const view = unwrapView(await guarded(`确认声明 ${declId}`, () => api.confirmDecl(cid, declId, rev, "页面用户")));
        if (view) { state.view = view; render(); toast(`声明 ${declId} 已确认，清单即时更新`, "ok"); }
        break;
      }
      case "generate-request": {
        const payload = await guarded("生成请求清单", () => api.generateRequestList(cid, rev));
        if (!payload) break;
        state.view = unwrapView(payload);
        render();
        const n = state.view.request_lists.at(-1)?.items.length ?? 0;
        toast(`已生成补充材料请求清单（${n} 项）`, n ? "info" : "ok");
        break;
      }
      case "submit-supplement": {
        const payload = await guarded("提交补充材料", () => api.supplement(cid, rev, "页面提交补充材料"));
        if (!payload) break;
        state.view = unwrapView(payload);
        render();
        const round = payload.round || state.view.rounds.at(-1);
        toast(`补充轮次已提交；重开声明：${(round?.reopened || []).join("、") || "无"}`, "ok");
        document.querySelector('[data-testid="last-round"]')?.scrollIntoView({ behavior: "smooth", block: "center" });
        break;
      }
      case "submit-case": {
        const payload = await guarded("提交受理", () => api.submit(cid, rev, "页面用户"));
        if (!payload) break;
        state.view = unwrapView(payload);
        render();
        toast(`受理提交成功：${payload.submission?.id || state.view.submission?.id}`, "ok");
        document.querySelector('[data-testid="submission-success"]')?.scrollIntoView({ behavior: "smooth", block: "center" });
        break;
      }
      case "upload-click": {
        const slot = el.dataset.slot;
        const input = document.querySelector(`[data-testid="upload-input-${slot}"]`);
        if (input) input.click();
        break;
      }
      case "cleanup-request": {
        const pid = el.dataset.pid;
        const payload = await guarded("请求清理待处理项", () => api.cleanupPending(cid, pid, false, rev));
        if (!payload) break;
        state.view = unwrapView(payload);
        state.dismissedConfirm.delete(pid);
        render();
        toast("已进入二次确认：请确认后才会清理该待处理附件", "warn");
        break;
      }
      case "cleanup-cancel": {
        state.dismissedConfirm.add(el.dataset.pid);
        render();
        break;
      }
      case "cleanup-confirm": {
        const pid = el.dataset.pid;
        const payload = await guarded("确认清理待处理项", () => api.cleanupPending(cid, pid, true, rev));
        if (!payload) break;
        state.view = unwrapView(payload);
        state.dismissedConfirm.delete(pid);
        render();
        toast("待处理附件已按用户确认清理，审计事件已留痕", "ok");
        break;
      }
      case "restore-pending": {
        const pid = el.dataset.pid;
        const payload = await guarded("恢复待处理附件", () => api.restorePending(cid, pid, rev));
        if (!payload) break;
        state.view = unwrapView(payload);
        render();
        toast("待处理附件已恢复到当前类型材料集，版本保留", "ok");
        break;
      }
      case "simulate-stale":
        simulateStaleCallback();
        break;
      default:
        break;
    }
  } catch (err) {
    adoptError(err);
  }
}

async function onDocumentChange(event) {
  const target = event.target;
  if (target.matches('select[data-action="case-select"]')) {
    state.caseId = target.value;
    history.replaceState(null, "", `?case=${encodeURIComponent(state.caseId)}`);
    try {
      await loadCase();
      state.dismissedConfirm.clear();
      render();
    } catch (err) {
      adoptError(err);
    }
    return;
  }
  if (target.matches('select[data-action="select-type"]')) {
    const nextType = target.value;
    const token = session.token();
    try {
      const view = unwrapView(await api.setType(state.view.id, nextType, state.view.revision));
      if (!session.isCurrent(token)) {
        guardCallback(session, trace, token, "切换文章类型回调", () => {});
        render();
        return;
      }
      state.view = view;
      state.dismissedConfirm.clear();
      render();
      const moved = view.pending?.length || 0;
      toast(moved ? `类型已切换；${moved} 组不可用附件进入待处理区，版本保留` : "文章类型已切换，清单即时更新", moved ? "warn" : "ok");
    } catch (err) {
      adoptError(err);
      render();
    }
    return;
  }
  if (target.matches('input[type="file"][data-slot]')) {
    const slot = target.dataset.slot;
    const file = target.files && target.files[0];
    if (!file) return;
    const token = session.token();
    toast(`正在上传 ${file.name} …`);
    try {
      const payload = await api.uploadFile(state.view.id, slot, file, state.view.revision, "页面用户");
      if (!session.isCurrent(token)) {
        guardCallback(session, trace, token, `上传 ${file.name} 完成回调`, () => {});
        render();
        return;
      }
      state.view = unwrapView(payload);
      render();
      const ver = payload.version;
      toast(`已补充 ${file.name}${ver ? `（v${ver.version}）` : ""}，清单与可提交状态已即时更新`, "ok");
    } catch (err) {
      adoptError(err);
    } finally {
      target.value = "";
    }
  }
}

// 本地测试用：安排一个 1.5s 后才落地的回调。若期间关闭并重新进入环节，
// 该回调携带旧 epoch 令牌，只会被丢弃并写入留痕面板。
function simulateStaleCallback() {
  const token = session.token();
  const label = "模拟延迟回调(1.5s)";
  toast("已安排延迟回调；请立即“关闭出版物环节”再“重新进入”，观察过期回调被丢弃留痕", "info");
  setTimeout(() => {
    const applied = guardCallback(session, trace, token, label, () => {
      trace.record("callback_valid", `${label} 在当前环节 epoch=${session.epoch()} 正常应用`);
    });
    render();
    if (applied) toast("延迟回调在当前环节正常应用", "ok");
  }, 1500);
}

boot();
