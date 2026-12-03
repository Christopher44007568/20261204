const flashEl = document.getElementById("flash");

function flash(message, ok = true) {
  flashEl.textContent = message;
  flashEl.className = "flash " + (ok ? "ok" : "err");
}

async function api(path, options = {}) {
  const res = await fetch(path, {
    headers: { "Content-Type": "application/json", ...(options.headers || {}) },
    ...options,
  });
  const data = await res.json().catch(() => ({}));
  if (!res.ok) throw new Error(data.error || res.statusText);
  return data;
}

function currentAppID() {
  return document.getElementById("app-id").value.trim();
}

function tag(text, kind) {
  return `<span class="tag ${kind}">${text}</span>`;
}

function renderVerdict(run) {
  const ev = run.evaluation;
  const el = document.getElementById("verdict");
  el.innerHTML = ev.eligible
    ? `<span class="verdict eligible">符合资格</span> <span class="muted">运行 ${run.id} · 规则集版本 ${ev.rule_set_version}</span>`
    : `<span class="verdict denied">不符合资格</span> <span class="muted">运行 ${run.id} · 规则集版本 ${ev.rule_set_version}</span>`;

  const box = (title, items, empty) =>
    `<div class="path-box"><b>${title}</b>${items.length ? items.map((x) => `<code>${x}</code>`).join(" ") : `<span class="muted">${empty}</span>`}</div>`;
  document.getElementById("path").innerHTML =
    box("通过", ev.decision_path.passed_rules, "无") +
    box("失败（全部列出）", ev.decision_path.failed_rules, "无") +
    box("例外覆盖", ev.decision_path.override_rules, "无") +
    box("重算 / 复用",
      [...ev.decision_path.recomputed_rules.map((r) => "重算:" + r), ...ev.decision_path.reused_rules.map((r) => "复用:" + r)],
      "无") +
    box("过期例外", ev.decision_path.expired_exceptions, "无") +
    box("规则更新待复核", ev.decision_path.stale_exceptions, "无");

  document.getElementById("rules-body").innerHTML = ev.results
    .map((r) => {
      let status;
      if (r.exception_id) status = tag("例外覆盖", "override");
      else if (r.passed) status = tag("通过", "pass");
      else status = tag("失败", "fail");
      return `<tr>
        <td><b>${r.rule_id}</b><div class="muted">${r.name}</div></td>
        <td>${r.category}</td>
        <td>v${r.rule_version}</td>
        <td>${r.depends_on.map((d) => `<code>${d}</code>`).join(" ")}</td>
        <td>${status}</td>
        <td>${r.message}${r.exception_note ? `<div class="muted">${r.exception_note}</div>` : ""}</td>
      </tr>`;
    })
    .join("");
}

async function renderRuns(appID) {
  const runs = await api(`/api/applications/${appID}/screenings`);
  document.getElementById("runs-body").innerHTML = runs
    .map((run) => {
      const label =
        run.run_status === "confirmed" ? tag("已确认", "pass")
        : run.run_status === "superseded_readonly" ? tag("只读存档", "readonly")
        : tag("草稿", "override");
      const confirmBtn = run.run_status === "draft"
        ? `<button onclick="confirmRun('${run.id}')">确认结论</button>`
        : `<button disabled>不可改写</button>`;
      return `<tr>
        <td><code>${run.id}</code></td><td>${run.action}</td><td>${label}</td>
        <td><code>${run.content_hash.slice(0, 12)}</code></td>
        <td class="muted">${run.created_at}</td><td>${confirmBtn}</td>
      </tr>`;
    })
    .join("");
  return runs;
}

async function renderExceptions(appID) {
  const list = await api(`/api/applications/${appID}/exceptions`);
  document.getElementById("exceptions-body").innerHTML = list
    .map((e) => `<tr>
      <td><code>${e.id}</code></td><td>${e.rule_id} v${e.rule_version}</td>
      <td>${e.approval_source} ${e.reference_no}<div class="muted">审批人 ${e.approver}</div></td>
      <td>${e.expires_at}</td><td>${e.status}</td><td class="muted">${e.recheck_note || ""}</td>
    </tr>`)
    .join("") || `<tr><td colspan="6" class="muted">暂无例外</td></tr>`;
}

async function renderProxy() {
  const records = await api("/api/proxy/records");
  document.getElementById("proxy-body").innerHTML = records
    .map((r) => `<tr>
      <td><code>${r.id.slice(0, 16)}</code></td><td>${r.method}</td><td>${r.upstream_path}</td>
      <td class="muted">${r.source.client_ip}<br>${r.source.user_agent || ""}</td>
      <td class="muted">${r.recorded_at}</td>
      <td><button class="ghost" onclick="replay('${r.id}')">回放</button></td>
    </tr>`)
    .join("") || `<tr><td colspan="6" class="muted">暂无代理记录</td></tr>`;
}

async function loadAll() {
  const appID = currentAppID();
  const runs = await renderRuns(appID);
  const latest = runs[0];
  if (latest) renderVerdict(latest);
  await renderExceptions(appID);
  await renderProxy();
}

window.confirmRun = async (runID) => {
  try {
    await api(`/api/screenings/${runID}/confirm`, { method: "POST" });
    flash("结论已确认并锁定，后续运行不会改写该结论。");
    await loadAll();
  } catch (err) {
    flash(err.message, false);
  }
};

window.replay = async (recordID) => {
  try {
    const ev = await api(`/api/proxy/records/${recordID}/replay`, { method: "POST" });
    flash(`已回放，上游返回状态码 ${ev.response_code || ev.error}`);
    await renderProxy();
  } catch (err) {
    flash(err.message, false);
  }
};

document.getElementById("app-form").addEventListener("submit", async (e) => {
  e.preventDefault();
  try {
    await loadAll();
  } catch (err) {
    flash(err.message, false);
  }
});

document.getElementById("run-btn").addEventListener("click", async () => {
  try {
    const run = await api(`/api/applications/${currentAppID()}/screenings`, {
      method: "POST",
      body: JSON.stringify({ action: "eligibility_screening" }),
    });
    flash(`新筛查运行 ${run.id} 已创建，此前同类运行转为只读记录。`);
    await loadAll();
  } catch (err) {
    flash(err.message, false);
  }
});

document.getElementById("patch-form").addEventListener("submit", async (e) => {
  e.preventDefault();
  const field = document.getElementById("patch-field").value;
  const raw = document.getElementById("patch-value").value;
  let value;
  if (["operating_years", "prior_grant_count"].includes(field)) value = Number.parseInt(raw, 10);
  else if (["self_funded_ratio", "registered_capital", "project_budget"].includes(field)) value = Number.parseFloat(raw);
  else value = raw;
  try {
    const data = await api(`/api/applications/${currentAppID()}/fields`, {
      method: "PATCH",
      body: JSON.stringify({ [field]: value }),
    });
    const ev = data.evaluation;
    flash(`字段 ${field} 已更新。重算: ${ev.decision_path.recomputed_rules.join(", ") || "无"}；复用: ${ev.decision_path.reused_rules.join(", ") || "无"}`);
    await loadAll();
  } catch (err) {
    flash(err.message, false);
  }
});

loadAll().catch((err) => flash(err.message, false));
