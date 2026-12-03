"use strict";

$("correction-form").addEventListener("submit", async (event) => {
  event.preventDefault();
  const body = readForm();
  try {
    if (state.editingId) {
      await api(`/api/corrections/${encodeURIComponent(state.editingId)}`, {
        method: "PUT",
        body,
      });
      setHint("更正已修订。", "success");
    } else {
      await api("/api/corrections", { method: "POST", body });
      setHint("更正申请已提交，如与同段落待发布更正冲突将自动登记。", "success");
    }
    resetForm();
    await refreshAll();
  } catch (err) {
    setHint(err.message, "error");
  }
});

$("save-draft-btn").addEventListener("click", async () => {
  const body = readForm();
  const ownerType = state.editingId ? "correction" : "new-correction";
  const ownerId = state.editingId || "form-new";
  try {
    await api("/api/drafts", {
      method: "PUT",
      body: { ownerType, ownerId, ...body },
    });
    setHint("已暂存，并记录所属对象：" + ownerType + "/" + ownerId, "success");
    await refreshAll();
  } catch (err) {
    setHint(err.message, "error");
  }
});

$("refresh-btn").addEventListener("click", refreshAll);

$("generate-btn").addEventListener("click", async () => {
  try {
    const pkgs = await api("/api/releases/generate", { method: "POST", body: {} });
    setHint(`已生成 ${pkgs.length} 个按渠道独立发布包。`, "success");
    await refreshAll();
  } catch (err) {
    setHint(err.message, "error");
  }
});

$("checkpoint-btn").addEventListener("click", async () => {
  const label = "检查点 " + new Date().toLocaleString("zh-CN");
  try {
    await api("/api/checkpoints", { method: "POST", body: { label } });
    setHint("检查点已创建，暂存内容按所属对象一并快照。", "success");
    await refreshAll();
  } catch (err) {
    setHint(err.message, "error");
  }
});

async function refreshAll() {
  const [corrections, conflicts, releases, drafts, checkpoints, logs] = await Promise.all([
    api("/api/corrections"),
    api("/api/conflicts"),
    api("/api/releases"),
    api("/api/drafts"),
    api("/api/checkpoints"),
    api("/api/operations"),
  ]);
  state.corrections = corrections;
  state.conflicts = conflicts;
  state.releases = releases;
  state.drafts = drafts;
  state.checkpoints = checkpoints;
  state.logs = logs;
  renderCorrections();
  renderConflicts();
  renderReleases();
  renderDrafts();
  renderCheckpoints();
  renderLogs();
}

function renderCorrections() {
  const blockedParagraphs = new Set(
    state.conflicts.filter((c) => !c.resolved).map((c) => c.paragraphId),
  );
  $("correction-list").innerHTML = state.corrections
    .slice()
    .sort((a, b) => b.createdAt.localeCompare(a.createdAt))
    .map((c) => {
      const readonly = ["published", "merged", "withdrawn"].includes(c.status);
      const blocked = blockedParagraphs.has(c.paragraphId) && c.status === "pending";
      return `
        <div class="card ${readonly ? "readonly" : ""}">
          <div class="card-head">
            <span class="card-id">${esc(c.id)} · rev ${c.revision}</span>
            <span class="badge ${esc(c.status)}">${statusLabel(c.status)}</span>
          </div>
          <p>${esc(c.editionId)} / ${esc(c.paragraphId)} · ${errorTypeLabel(c.errorType)}</p>
          <p>渠道：${c.channelIds.map(esc).join("、")}${blocked ? ' <span class="badge blocked">冲突阻塞</span>' : ""}</p>
          <p>更正文本：${esc(c.correctText)}</p>
          <p class="muted">传播计划：${esc(c.plan)}</p>
          <div class="actions">
            ${c.status === "pending" ? `<button data-action="edit" data-id="${esc(c.id)}">编辑</button>` : ""}
            ${c.status === "pending" ? `<button data-action="withdraw" data-id="${esc(c.id)}">撤回</button>` : ""}
            ${c.status === "published" ? `<button data-action="followup" data-id="${esc(c.id)}">追加新更正</button>` : ""}
          </div>
        </div>`;
    })
    .join("");

  $("correction-list").querySelectorAll("button[data-action]").forEach((btn) => {
    btn.addEventListener("click", () => handleCorrectionAction(btn.dataset.action, btn.dataset.id));
  });
}

async function handleCorrectionAction(action, id) {
  const target = state.corrections.find((c) => c.id === id);
  if (action === "edit" && target) {
    state.editingId = id;
    $("editing-id").value = id;
    writeForm({
      editionId: target.editionId,
      paragraphId: target.paragraphId,
      channelIds: target.channelIds,
      errorType: target.errorType,
      correctText: target.correctText,
      plan: target.plan,
    });
    captureBaseline();
    $("form-title").textContent = "编辑更正 " + id;
    $("submit-btn").textContent = "保存修订";
    setHint("正在编辑，取消可恢复该更正的原始选择。");
    return;
  }
  if (action === "withdraw") {
    const reason = prompt("请输入撤回原因（可留空）：", "") ?? "";
    try {
      await api(`/api/corrections/${encodeURIComponent(id)}/withdraw`, {
        method: "POST",
        body: { reason },
      });
      await refreshAll();
    } catch (err) {
      alert(err.message);
    }
    return;
  }
  if (action === "followup" && target) {
    resetForm();
    writeForm({
      editionId: target.editionId,
      paragraphId: target.paragraphId,
      channelIds: target.channelIds,
      errorType: target.errorType,
      correctText: "",
      plan: "",
    });
    setHint("历史记录保持只读，请填写新的更正文本以追加新更正。");
  }
}

function renderDrafts() {
  $("draft-list").innerHTML = state.drafts
    .map((d) => `
      <div class="card">
        <p><strong>所属对象：</strong>${esc(d.ownerType)} / ${esc(d.ownerId)}</p>
        <p class="muted">${esc(d.editionId)} / ${esc(d.paragraphId)} · ${errorTypeLabel(d.errorType)}</p>
        <p>${esc(d.correctText)}</p>
      </div>`)
    .join("") || '<p class="muted">暂无暂存内容</p>';
}

function renderLogs() {
  $("operation-log").innerHTML = state.logs
    .slice()
    .reverse()
    .map((log) => `
      <div class="log-row log-${esc(log.entry)}">
        #${log.seq} [${esc(log.entry)}] ${esc(log.action)} → ${esc(log.targetId)}
        <span class="muted">${esc(log.detail)}</span>
      </div>`)
    .join("");
}
