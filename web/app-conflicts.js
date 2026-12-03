"use strict";

function renderConflicts() {
  const open = state.conflicts.filter((c) => !c.resolved);
  if (open.length === 0) {
    $("conflict-list").innerHTML = '<p class="muted">没有阻塞发布的冲突。</p>';
    return;
  }
  const tpl = $("conflict-template");
  $("conflict-list").innerHTML = "";
  open.forEach((conflict) => {
    const node = tpl.content.firstElementChild.cloneNode(true);
    node.querySelector(".conflict-meta").textContent =
      `${conflict.id} · 版本 ${conflict.editionId} · 段落 ${conflict.paragraphId} · ${conflict.correctionIds.length} 个待发布更正`;
    node.querySelector(".conflict-records").innerHTML = conflict.correctionIds
      .map((id) => {
        const c = state.corrections.find((item) => item.id === id);
        if (!c) return "";
        return `<p class="muted">${esc(c.id)}：${esc(c.correctText)}</p>`;
      })
      .join("");
    const select = node.querySelector(".keep-select");
    select.innerHTML = conflict.correctionIds
      .map((id) => `<option value="${esc(id)}">${esc(id)}</option>`)
      .join("");
    node.querySelector(".merge-btn").addEventListener("click", async () => {
      const keepId = select.value;
      const kept = state.corrections.find((c) => c.id === keepId);
      try {
        await api("/api/conflicts/merge", {
          method: "POST",
          body: {
            conflictId: conflict.id,
            keepId,
            channelIds: kept.channelIds,
            errorType: kept.errorType,
            correctText: node.querySelector(".merge-text").value || kept.correctText,
            plan: node.querySelector(".merge-plan").value || kept.plan,
          },
        });
        await refreshAll();
      } catch (err) {
        alert(err.message);
      }
    });
    $("conflict-list").appendChild(node);
  });
}

function renderReleases() {
  if (state.releases.length === 0) {
    $("release-list").innerHTML = '<p class="muted">尚未生成发布包。</p>';
    return;
  }
  $("release-list").innerHTML = state.releases
    .map((pkg) => `
      <div class="card">
        <div class="card-head">
          <span class="card-id">${esc(pkg.id)}</span>
          <span class="badge">渠道 ${esc(pkg.channelId)}</span>
        </div>
        <p class="muted">生成时间：${new Date(pkg.generatedAt).toLocaleString("zh-CN")}</p>
        ${pkg.items.map((item) => `
          <p>${esc(item.correctionId)} · ${esc(item.paragraphId)} · ${errorTypeLabel(item.errorType)}</p>
          <p class="muted">${esc(item.correctText)}</p>
        `).join("")}
      </div>`)
    .join("");
}

function renderCheckpoints() {
  if (state.checkpoints.length === 0) {
    $("checkpoint-list").innerHTML = '<p class="muted">暂无检查点。</p>';
    return;
  }
  $("checkpoint-list").innerHTML = state.checkpoints
    .map((cp) => `
      <div class="card">
        <div class="card-head">
          <span class="card-id">${esc(cp.id)}</span>
          <span class="muted">${esc(cp.label)}</span>
        </div>
        <div class="actions">
          <button data-rollback="${esc(cp.id)}">回滚到此检查点</button>
        </div>
      </div>`)
    .join("");
  $("checkpoint-list").querySelectorAll("button[data-rollback]").forEach((btn) => {
    btn.addEventListener("click", async () => {
      if (!confirm("回滚将恢复检查点中的更正、冲突、发布包和暂存内容，确认继续？")) return;
      try {
        const summary = await api(`/api/checkpoints/${encodeURIComponent(btn.dataset.rollback)}/rollback`, {
          method: "POST",
          body: {},
        });
        setHint(`已回滚：更正 ${summary.corrections} 条、暂存 ${summary.drafts} 份。`, "success");
        resetForm();
        await refreshAll();
      } catch (err) {
        alert(err.message);
      }
    });
  });
}

$("boundary-btn").addEventListener("click", runBoundaryComparison);

async function runBoundaryComparison() {
  const payload = await api("/api/boundary-data");
  const results = [];
  for (const testCase of payload.cases) {
    let status = 0;
    let message = "";
    try {
      await api("/api/corrections", { method: "POST", body: testCase.input });
      status = 200;
    } catch (err) {
      message = err.message;
      status = err.status || 500;
    }
    const pass = status === testCase.expect;
    results.push({ testCase, pass, status, message });
  }
  $("boundary-result").innerHTML = results
    .map((r) => `
      <div class="card">
        <p class="${r.pass ? "boundary-pass" : "boundary-fail"}">
          ${r.pass ? "通过" : "失败"} · ${esc(r.testCase.id)}
          （期望 ${r.testCase.expect}，实际 ${r.status}）
        </p>
        <p class="muted">${esc(r.testCase.note)}${r.message ? "：" + esc(r.message) : ""}</p>
      </div>`)
    .join("");
}

loadReference().then(refreshAll).catch((err) => {
  $("form-hint").textContent = "初始化失败：" + err.message;
  $("form-hint").className = "hint error";
});
