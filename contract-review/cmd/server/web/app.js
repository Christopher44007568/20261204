/* 合同受理审查工作台前端（原生 JS，无构建依赖） */
"use strict";

const api = {
  async call(method, url, body) {
    const opt = {
      method,
      headers: { "Content-Type": "application/json", "X-Actor": actor() },
    };
    if (body !== undefined) opt.body = JSON.stringify(body);
    const res = await fetch(url, opt);
    const data = await res.json().catch(() => ({}));
    if (!res.ok) throw new Error(data.error || `HTTP ${res.status}`);
    return data;
  },
  get(u) { return this.call("GET", u); },
  post(u, b) { return this.call("POST", u, b || {}); },
};

const STATUS_LABEL = {
  draft: "暂存草稿", in_review: "审查中", supplementing: "待补件",
  returned: "已退回", cancelled: "已取消(可续作)", terminated: "已终止(只读)",
  approved: "审查通过(只读)",
};
const STEP_LABEL = {
  pending: "待开始", open: "待审查", reopened: "补件重开", passed: "已通过",
  rejected: "已驳回", skipped: "未启用", suspended: "挂起待补",
};
const TYPE_LABEL = {
  purchase: "采购", sales: "销售", service: "服务", realestate: "不动产",
};
const PARTY_LABEL = {
  enterprise: "企业", government: "政府机关", individual: "自然人", foreign: "境外主体",
};

let currentTaskId = null;

const $ = (sel) => document.querySelector(sel);
const actor = () => $("#actor").value.trim() || "匿名";
const esc = (s) => String(s ?? "").replace(/[&<>"']/g,
  (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));
const fmtTime = (t) => t ? new Date(t).toLocaleString("zh-CN", { hour12: false }) : "";
const fmtAmount = (n) => "¥" + Number(n).toLocaleString("zh-CN");

function toast(msg, isErr) {
  const el = $("#toast");
  el.textContent = msg;
  el.className = "show" + (isErr ? " err" : "");
  setTimeout(() => { el.className = ""; }, 3200);
}

function switchTab(name) {
  document.querySelectorAll(".tab").forEach((b) =>
    b.classList.toggle("active", b.dataset.tab === name));
  document.querySelectorAll(".tab-panel").forEach((p) =>
    p.classList.toggle("active", p.id === "tab-" + name));
  if (name === "contracts") loadContracts();
  if (name === "archive") loadArchive();
}

document.querySelectorAll(".tab").forEach((b) =>
  b.addEventListener("click", () => switchTab(b.dataset.tab)));

function statusBadge(status) {
  return `<span class="badge b-${status}">${STATUS_LABEL[status] || status}</span>`;
}
function stepBadge(status) {
  return `<span class="step-status s-${status}">${STEP_LABEL[status] || status}</span>`;
}

/* ---------- 场景中心 ---------- */
async function loadScenarios() {
  const list = await api.get("/api/scenarios");
  $("#scenario-list").innerHTML = list.map((sc) => `
    <div class="card">
      <h3>${esc(sc.title)}</h3>
      <div class="boundary">边界：${esc(sc.boundary)}</div>
      <p>${esc(sc.description)}</p>
      <div class="meta">
        ${TYPE_LABEL[sc.input.type]} · ${fmtAmount(sc.input.amount)} ·
        对方：${esc(sc.input.counterparty)}（${PARTY_LABEL[sc.input.counterpartyType]}）
      </div>
      <div class="card-actions">
        <button class="btn secondary" onclick="previewScenario('${sc.key}')">预览规则路径</button>
        <button class="btn" onclick="playScenario('${sc.key}')">▶ 一键演练</button>
      </div>
    </div>`).join("");
}

async function previewScenario(key) {
  const { scenario, rule } = await api.get("/api/scenarios/" + key);
  const mats = rule.materials.map((m) => `
    <tr><td>${esc(m.name)}</td><td>${m.missingLevel === "blocking" ? "阻断" : "补正"}</td>
    <td class="path-tag">${m.dependsSteps.join(", ")}</td></tr>`).join("");
  const steps = rule.steps.filter((s) => s.active).map((s, i) => `
    <tr><td>${i + 1}</td><td>${esc(s.name)}</td>
    <td>${s.manual ? "人工结论" : "系统步骤"}</td>
    <td class="path-tag">${(s.dependsMats || []).join(", ") || "—"}</td></tr>`).join("");
  $("#scenario-preview").classList.remove("hidden");
  $("#scenario-preview").innerHTML = `
    <h3>${esc(scenario.title)} — 规则预览</h3>
    <dl class="kv">
      <dt>金额档位</dt><dd>${esc(rule.amountTier)}</dd>
      <dt>审查路径键</dt><dd class="path-tag">${esc(rule.pathKey)}</dd>
    </dl>
    <div class="layout-2col">
      <div><h4>所需材料（${rule.materials.length}）</h4>
        <table><thead><tr><th>材料</th><th>缺失级别</th><th>缺失影响步骤</th></tr></thead>
        <tbody>${mats}</tbody></table></div>
      <div><h4>审查步骤（${rule.steps.filter((s) => s.active).length}）</h4>
        <table><thead><tr><th>#</th><th>步骤</th><th>类型</th><th>依赖材料</th></tr></thead>
        <tbody>${steps}</tbody></table></div>
    </div>`;
  $("#scenario-preview").scrollIntoView({ behavior: "smooth" });
}

async function playScenario(key) {
  try {
    const { task } = await api.post(`/api/scenarios/${key}/play`);
    toast(`场景演练完成：任务 ${task.id}（v${task.version}），状态 ${STATUS_LABEL[task.status]}`);
    await openTask(task.id);
    switchTab("workbench");
  } catch (e) {
    toast(e.message, true);
  }
}

/* ---------- 通用弹窗 ---------- */
function modal(title, bodyHTML, onMount) {
  const root = $("#modal-root");
  root.innerHTML = `
    <div class="modal-mask" onclick="if(event.target===this)closeModal()">
      <div class="modal">
        <h3>${esc(title)}</h3>
        <div class="modal-body">${bodyHTML}</div>
        <div class="modal-actions">
          <button class="btn ghost" onclick="closeModal()">取消</button>
          <button class="btn" id="modal-ok">确定</button>
        </div>
      </div>
    </div>`;
  if (onMount) onMount();
}
function closeModal() { $("#modal-root").innerHTML = ""; }

/* ---------- 合同与版本 ---------- */
async function loadContracts() {
  const views = await api.get("/api/contracts");
  if (!views.length) {
    $("#contract-list").innerHTML = `<div class="empty">暂无合同，请在场景中心演练或手工新建</div>`;
    return;
  }
  $("#contract-list").innerHTML = `<table><thead><tr>
    <th>合同编号</th><th>名称</th><th>类型</th><th>金额</th><th>对方主体</th>
    <th>受理版本</th><th>当前状态</th><th>操作</th></tr></thead><tbody>
    ${views.map((v) => {
      const c = v.contract;
      const current = v.tasks[v.tasks.length - 1];
      const versions = v.tasks.map((t) =>
        `<span class="version-chip" onclick="openTask('${t.id}')">v${t.version} · ${STATUS_LABEL[t.status]}</span>`
      ).join(" ");
      const reaccept = current && current.readOnly
        ? `<button class="btn secondary" onclick='openReaccept(${JSON.stringify(c.id)})'>重新受理(新版本)</button>` : "";
      return `<tr>
        <td>${esc(c.code)}</td><td>${esc(c.name)}</td>
        <td>${TYPE_LABEL[c.type]}</td><td>${fmtAmount(c.amount)}</td>
        <td>${esc(c.counterparty)}<br><span class="meta">${PARTY_LABEL[c.counterpartyType]}</span></td>
        <td>${versions}</td><td>${current ? statusBadge(current.status) : "—"}</td>
        <td style="white-space:nowrap">
          <button class="btn" onclick="openTask('${current ? current.id : ""}')">打开任务</button>
          ${reaccept}
        </tr>`;
    }).join("")}
  </tbody></table>`;
}

$("#btn-new-contract").addEventListener("click", () => {
  modal("手工新建合同受理", `
    <div class="form-grid">
      <div style="grid-column:1/3"><label>合同名称</label><input id="f-name" type="text" value="通用业务合同"></div>
      <div><label>合同类型</label><select id="f-type">
        ${Object.entries(TYPE_LABEL).map(([k, v]) => `<option value="${k}">${v}</option>`).join("")}
      </select></div>
      <div><label>金额（元）</label><input id="f-amount" type="number" value="800000"></div>
      <div><label>对方名称</label><input id="f-party" type="text" value="某某有限公司"></div>
      <div><label>对方主体类型</label><select id="f-party-type">
        ${Object.entries(PARTY_LABEL).map(([k, v]) => `<option value="${k}">${v}</option>`).join("")}
      </select></div>
    </div>`, () => {
    $("#modal-ok").onclick = async () => {
      try {
        const { task } = await api.post("/api/contracts", {
          name: $("#f-name").value, type: $("#f-type").value,
          amount: Number($("#f-amount").value),
          counterparty: $("#f-party").value, counterpartyType: $("#f-party-type").value,
        });
        closeModal();
        toast(`已建立暂存任务 ${task.id}`);
        await openTask(task.id);
        switchTab("workbench");
      } catch (e) { toast(e.message, true); }
    };
  });
});

async function openReaccept(contractId) {
  const view = await api.get("/api/contracts/" + contractId);
  const c = view.contract;
  modal(`重新受理：${c.code}（建立新版本）`, `
    <p class="hint">旧版本保持只读可查；若金额或主体变化导致路径变化，旧人工结论将要求重新确认。</p>
    <div class="form-grid">
      <div><label>合同类型</label><select id="r-type">
        ${Object.entries(TYPE_LABEL).map(([k, v]) =>
          `<option value="${k}" ${k === c.type ? "selected" : ""}>${v}</option>`).join("")}
      </select></div>
      <div><label>金额（元）</label><input id="r-amount" type="number" value="${c.amount}"></div>
      <div><label>对方名称</label><input id="r-party" type="text" value="${esc(c.counterparty)}"></div>
      <div><label>对方主体类型</label><select id="r-party-type">
        ${Object.entries(PARTY_LABEL).map(([k, v]) =>
          `<option value="${k}" ${k === c.counterpartyType ? "selected" : ""}>${v}</option>`).join("")}
      </select></div>
    </div>`, () => {
    $("#modal-ok").onclick = async () => {
      try {
        const { task } = await api.post(`/api/contracts/${contractId}/reaccept`, {
          type: $("#r-type").value, amount: Number($("#r-amount").value),
          counterparty: $("#r-party").value, counterpartyType: $("#r-party-type").value,
        });
        closeModal();
        toast(`新版本 v${task.version} 已建立（任务 ${task.id}）`);
        await openTask(task.id);
        switchTab("workbench");
      } catch (e) { toast(e.message, true); }
    };
  });
}

/* ---------- 审查工作台 ---------- */
async function openTask(taskId) {
  if (!taskId) return;
  currentTaskId = taskId;
  await renderWorkbench();
}

async function renderWorkbench() {
  if (!currentTaskId) return;
  const task = await api.get("/api/tasks/" + currentTaskId);
  $("#workbench-empty").classList.add("hidden");
  $("#workbench").classList.remove("hidden");

  const readOnlyBanner = task.readOnly
    ? `<div class="readonly-banner">🔒 该任务为只读归档（${STATUS_LABEL[task.status]}），所有内容可查看但不可变更；如需继续请对合同发起“重新受理”建立新版本。</div>`
    : "";
  const mats = task.materials.map((m) => `
    <div class="mat-row ${m.submitted ? "" : "missing"}">
      <div>
        <label>
          <input type="checkbox" class="mat-check" value="${m.code}"
            ${m.submitted ? "disabled checked" : ""} ${task.readOnly ? "disabled" : ""}>
          <strong>${esc(m.name)}</strong>
          <span class="meta">（${m.missingLevel === "blocking" ? "阻断材料" : "补正材料"}；影响步骤：${m.dependsSteps.join("、")}）</span>
        </label>
        ${m.submitted ? `<div class="meta">已提交${m.fileName ? "：" + esc(m.fileName) : ""} ${fmtTime(m.submittedAt)}</div>` : ""}
      </div>
      <div>${m.submitted ? '<span class="check">✓ 已交</span>' : '<span class="cross">✗ 缺失</span>'}</div>
    </div>`).join("");

  const steps = task.steps.filter((s) => s.active).map((s) => {
    const canReview = !task.readOnly && task.status === "in_review" &&
      (s.status === "open" || s.status === "reopened");
    const reconfirm = s.pathChanged ? '<span class="reconfirm-flag">路径变化·需重新确认</span>' : "";
    const reviewBtns = canReview ? `
      <div class="card-actions">
        <button class="btn" onclick="review('${s.code}','pass')">通过</button>
        <button class="btn ghost" onclick="review('${s.code}','suspend')">挂起待补</button>
        <button class="btn danger" onclick="review('${s.code}','reject')">驳回</button>
      </div>` : "";
    return `<div class="step-row">
      <div><strong>${esc(s.name)}</strong>${reconfirm}
        <div class="meta">${s.manual ? "人工结论" : "系统步骤"}
          ${s.reviewer ? " · " + esc(s.reviewer) + " " + fmtTime(s.reviewedAt) : ""}
          ${s.comment ? " · " + esc(s.comment) : ""}</div></div>
      <div>${stepBadge(s.status)}</div>
      ${reviewBtns}
    </div>`;
  }).join("");

  $("#workbench").innerHTML = `
    ${readOnlyBanner}
    <div class="panel">
      <h3>受理任务 ${task.id}
        <span>版本 v${task.version} ${statusBadge(task.status)}
        <span class="path-tag" style="margin-left:8px">路径：${esc(task.snapshot.type)}|${esc(task.snapshot.counterpartyType)}|${fmtAmount(task.snapshot.amount)}</span></span>
      </h3>
      <dl class="kv">
        <dt>来源</dt><dd>${esc(task.source)}</dd>
        <dt>合同快照</dt><dd>${TYPE_LABEL[task.snapshot.type]} · ${fmtAmount(task.snapshot.amount)} · ${PARTY_LABEL[task.snapshot.counterpartyType]}</dd>
      </dl>
      ${toolbar(task)}
    </div>
    <div class="layout-2col">
      <div class="panel"><h3>材料清单（${task.materials.filter((m) => m.submitted).length}/${task.materials.length}）</h3>
        ${mats}
        ${!task.readOnly ? `<button class="btn secondary" onclick="submitSelected()">提交勾选材料（补件只重开依赖步骤）</button>` : ""}
      </div>
      <div class="panel"><h3>审查步骤</h3>${steps}</div>
    </div>
    <div class="panel"><h3>操作历史（只追加，重复动作仅作查看）</h3>
      ${task.history.map((h) => `
        <div class="history-item ${h.duplicate ? "dup" : ""}">
          <strong>${esc(h.action)}</strong> · ${esc(h.actor)}
          ${h.duplicate ? '<span class="reconfirm-flag">重复动作</span>' : ""}
          <div>${esc(h.detail || "")}</div>
          <div class="time">${fmtTime(h.createdAt)}</div>
        </div>`).join("")}
    </div>`;
}

function toolbar(task) {
  if (task.readOnly) return "";
  const btns = [];
  if (task.status === "draft") btns.push(`<button class="btn" onclick="act('start')">启动审查</button>`);
  if (task.status === "in_review") {
    btns.push(`<button class="btn secondary" onclick="act('supplement')">发起补件</button>`);
    btns.push(`<button class="btn ghost" onclick="act('return')">退回业务方</button>`);
  }
  if (task.status === "supplementing")
    btns.push(`<button class="btn" onclick="act('supplement/resume')">补件完成·恢复审查</button>`);
  if (task.status === "returned")
    btns.push(`<button class="btn" onclick="act('reenter')">重新进入审查</button>`);
  if (task.status === "cancelled")
    btns.push(`<button class="btn" onclick="act('resume')">续作暂存任务</button>`);
  btns.push(`<button class="btn ghost" onclick="act('cancel')">取消（暂存可续作）</button>`);
  btns.push(`<button class="btn danger" onclick="act('terminate')">终止流程（转只读）</button>`);
  return `<div class="toolbar">${btns.join("")}</div>`;
}

async function act(path) {
  const commentable = ["supplement", "return", "cancel", "terminate"].includes(path);
  const doCall = async (comment) => {
    try {
      await api.post(`/api/tasks/${currentTaskId}/${path}`, { comment: comment || "" });
      closeModal();
      toast("操作成功，历史已记录");
      await renderWorkbench();
    } catch (e) { toast(e.message, true); }
  };
  if (!commentable) return doCall("");
  modal("操作说明", `<textarea id="m-comment" rows="3" placeholder="可填写备注（将写入历史）"></textarea>`,
    () => { $("#modal-ok").onclick = () => doCall($("#m-comment").value); });
}

async function submitSelected() {
  const codes = [...document.querySelectorAll(".mat-check:checked")].map((el) => el.value);
  if (!codes.length) return toast("请先勾选要提交的材料", true);
  try {
    const { task } = await api.post(`/api/tasks/${currentTaskId}/materials`,
      { codes, fileName: "线上提交材料.pdf" });
    toast("材料已提交；仅依赖缺失材料的审查步骤被重开，其他结论保留");
    await renderWorkbench();
  } catch (e) { toast(e.message, true); }
}

function review(stepCode, conclusion) {
  const title = { pass: "通过", suspend: "挂起待补", reject: "驳回" }[conclusion];
  modal(`审查结论：${title}`, `
    <textarea id="m-comment" rows="3" placeholder="审查意见（可选）"></textarea>`,
    () => {
      $("#modal-ok").onclick = async () => {
        try {
          await api.post(`/api/tasks/${currentTaskId}/review`,
            { stepCode, conclusion, comment: $("#m-comment").value });
          closeModal();
          toast("审查结论已保存");
          await renderWorkbench();
        } catch (e) { toast(e.message, true); }
      };
    });
}

/* ---------- 只读归档 ---------- */
async function loadArchive() {
  const views = await api.get("/api/contracts");
  const rows = [];
  views.forEach((v) => v.tasks.forEach((t) => {
    if (!t.readOnly) return;
    rows.push(`<tr>
      <td>${esc(v.contract.code)}</td><td>v${t.version}</td>
      <td>${esc(t.id)}</td><td>${statusBadge(t.status)}</td>
      <td>${fmtTime(t.terminatedAt)}</td>
      <td>${esc(t.source)}</td>
      <td><button class="btn secondary" onclick="openTask('${t.id}');switchTab('workbench')">只读查看</button></td>
    </tr>`);
  }));
  $("#archive-list").innerHTML = rows.length
    ? `<table><thead><tr><th>合同</th><th>版本</th><th>任务</th><th>状态</th><th>归档时间</th><th>来源</th><th>操作</th></tr></thead>
       <tbody>${rows.join("")}</tbody></table>`
    : `<div class="empty">暂无只读归档任务</div>`;
}

/* ---------- 初始化 ---------- */
(async function init() {
  try {
    await loadScenarios();
  } catch (e) {
    toast("初始化失败：" + e.message, true);
  }
})();
