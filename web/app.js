const state = {
  plan: {
    id: "", releaseType: "standard", version: "1.2.0",
    triggerConditions: [{ id: "tc1", version: "1.2.0", condition: "" }],
    dataCompatibility: "", roles: [], verificationSteps: [{ id: "vs1", version: "1.2.0", action: "" }],
    communicationList: [], steps: [],
  },
};

const $ = (id) => document.getElementById(id);

async function api(path, opts = {}) {
  const res = await fetch(path, {
    headers: { "Content-Type": "application/json" }, ...opts,
  });
  const body = await res.json().catch(() => ({}));
  return { ok: res.ok, status: res.status, body };
}

async function loadTemplate(type) {
  const { body } = await api(`/api/template?type=${type}`);
  const existing = new Map(state.plan.steps.map((s) => [s.id, s]));
  // 切换发布类型：保留仍适用内容，新增步骤标记必须查看。
  state.plan.steps = body.steps.map((tpl) =>
    existing.has(tpl.id) ? existing.get(tpl.id) : { ...tpl, mustReview: true }
  );
  renderSteps();
}

function renderSteps() {
  const box = $("steps");
  box.innerHTML = "";
  state.plan.steps.forEach((s, i) => {
    const row = document.createElement("div");
    row.className = "row";
    row.innerHTML = `
      <span>${s.name}（${s.id}）</span>
      ${s.critical ? '<span class="badge critical">关键</span>' : ""}
      ${s.mustReview && !s.reviewed ? '<span class="badge review">待查看</span>' : ""}
      ${s.readOnly ? '<span class="badge readonly">只读</span>' : ""}
      <span class="badge">${s.status || "pending"}</span>`;
    if (s.mustReview && !s.reviewed) {
      const btn = document.createElement("button");
      btn.className = "ghost"; btn.textContent = "查看";
      btn.onclick = () => { s.reviewed = true; renderSteps(); };
      row.appendChild(btn);
    }
    const del = document.createElement("button");
    del.className = "danger"; del.textContent = "删除";
    del.onclick = () => { state.plan.steps.splice(i, 1); renderSteps(); };
    row.appendChild(del);
    box.appendChild(row);
  });
}

function renderAll() {
  renderList("triggerConditions", state.plan.triggerConditions,
    [["version", "版本"], ["condition", "触发条件"]]);
  renderList("verificationSteps", state.plan.verificationSteps,
    [["version", "版本"], ["action", "验证动作"]]);
  renderSteps();
}

function collectPlan() {
  const p = state.plan;
  p.releaseType = $("releaseType").value;
  p.version = $("version").value;
  p.dataCompatibility = $("dataCompatibility").value;
  p.roles = $("roles").value.split(",").map((s) => s.trim()).filter(Boolean);
  p.communicationList = $("communicationList").value.split(",").map((s) => s.trim()).filter(Boolean);
  return p;
}

function showIssues(issues) {
  const ul = $("issues");
  ul.innerHTML = "";
  (issues || []).forEach((i) => {
    const li = document.createElement("li");
    li.className = `issue ${i.blocking ? "blocking" : "warning"}`;
    li.textContent = `${i.blocking ? "[阻止]" : "[冲突]"} ${i.message}`;
    ul.appendChild(li);
  });
  if (!issues || issues.length === 0) {
    const li = document.createElement("li");
    li.className = "issue"; li.textContent = "一致性检查通过";
    ul.appendChild(li);
  }
}

async function refreshLogs() {
  const { body } = await api("/api/logs");
  $("logs").textContent = (body.logs || [])
    .map((l) => `${l.timestamp} ${l.action} 版本=${l.version} 步骤=${l.stepId || "-"} 筛选=${l.filters || "-"} ${l.error || ""}`)
    .join("\n");
}

async function save() {
  const p = collectPlan();
  const path = p.id ? `/api/plans/${p.id}?filters=${encodeURIComponent($("filters").value)}` : "/api/plans";
  const method = p.id ? "PUT" : "POST";
  const { ok, body } = await api(path, { method, body: JSON.stringify(p) });
  if (body.plan) Object.assign(state.plan, body.plan);
  if (!ok && body.issues) showIssues(body.issues);
  else showIssues(body.issues || []);
  renderAll();
  refreshLogs();
}

async function run() {
  if (!state.plan.id) await save();
  const q = new URLSearchParams({ failAt: $("failAt").value, filters: $("filters").value });
  const { ok, body } = await api(`/api/plans/${state.plan.id}/run?${q}`, { method: "POST" });
  if (body.plan) Object.assign(state.plan, body.plan);
  if (!ok) showIssues([{ blocking: true, message: body.error || "执行被拒绝" }]);
  renderAll();
  refreshLogs();
}

async function sample() {
  if (!state.plan.id) await save();
  const { body } = await api(`/api/plans/${state.plan.id}/sample`, { method: "POST" });
  showIssues([{ blocking: false, message: `空结果样例（可重试）: ${JSON.stringify(body)}` }]);
}

$("releaseType").onchange = (e) => loadTemplate(e.target.value);
$("addTrigger").onclick = () => {
  state.plan.triggerConditions.push({ id: `tc${Date.now()}`, version: $("version").value, condition: "" });
  renderAll();
};
$("addVerify").onclick = () => {
  state.plan.verificationSteps.push({ id: `vs${Date.now()}`, version: $("version").value, action: "" });
  renderAll();
};
$("save").onclick = save;
$("run").onclick = run;
$("sample").onclick = sample;

loadTemplate("standard").then(renderAll);

function renderList(id, items, fields, onChange) {
  const box = $(id);
  box.innerHTML = "";
  items.forEach((item, i) => {
    const row = document.createElement("div");
    row.className = "row";
    fields.forEach(([key, ph]) => {
      const input = document.createElement("input");
      input.placeholder = ph; input.value = item[key] || "";
      input.oninput = () => { item[key] = input.value; onChange && onChange(); };
      row.appendChild(input);
    });
    const del = document.createElement("button");
    del.className = "danger"; del.textContent = "删除";
    del.onclick = () => { items.splice(i, 1); renderAll(); };
    row.appendChild(del);
    box.appendChild(row);
  });
}
