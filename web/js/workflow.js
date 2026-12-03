// 出版物投稿受理工作流纯状态机：与 UI/网络解耦，可在 Node 中直接测试。
// 语义与 Go 端 internal/pub/engine.go、actions.go 保持一致：
//  - 按文章类型计算附件/声明缺项与可提交状态；
//  - 切换类型时不可用附件整体进入待处理区，版本保留，不静默丢弃；
//  - 补充材料轮次只重开“依赖附件在确认后才补充”的声明；
//  - 待处理区清理必须经过显式确认；
//  - 清单与最终材料集合同源，提交前做一致性校验；
//  - 环节重入使用 epoch 令牌，过期回调只能丢弃或留痕。

import { CATALOG, slotDef, typeDef } from "./catalog.js";

export class WorkflowError extends Error {
  constructor(code, message, extra = {}) {
    super(message);
    this.name = "WorkflowError";
    this.code = code;
    this.extra = extra;
  }
}

let clock = () => new Date().toISOString();
export function setClock(fn) { clock = fn; }
const now = () => clock();

function nextSeq(c) { c.seq += 1; return c.seq; }

function addEvent(c, kind, message, requestId = "") {
  const ev = { seq: nextSeq(c), at: now(), kind, message, request_id: requestId };
  c.events.push(ev);
  if (c.events.length > 300) c.events = c.events.slice(-300);
  c.updated_at = ev.at;
  return ev;
}

function bumpRevision(c) { c.revision += 1; }

function declState(c, declId) {
  if (!c.declarations[declId]) {
    c.declarations[declId] = {
      decl_id: declId, state: "open", confirmed_seq: 0, confirmed_at: "",
      confirmed_by: "", reopen_count: 0, reopen_reason: "", history: [],
    };
  }
  return c.declarations[declId];
}

function latestVersionSeq(c, slotId) {
  const sa = c.attachments[slotId];
  if (!sa || !sa.versions.length) return [0, false];
  return [sa.versions[sa.versions.length - 1].seq, true];
}

export function evaluate(c, catalog = CATALOG) {
  const cl = {
    article_type: c.article_type || "", type_label: "未选择文章类型", has_type: false,
    items: [], missing: [], missing_attachment_slots: [], open_declarations: [],
    stale_declarations: [], missing_count: 0, total_count: 0, ready_count: 0,
    submittable: false, generated_at: now(),
  };
  const t = typeDef(catalog, c.article_type);
  if (!t) return cl;
  cl.has_type = true;
  cl.article_type = t.id;
  cl.type_label = t.label;

  for (const sr of t.slots) {
    const sd = slotDef(catalog, sr.slot_id);
    const sa = c.attachments[sr.slot_id];
    const satisfied = Boolean(sa && sa.versions.length > 0);
    const item = {
      key: `attach:${sr.slot_id}`, kind: "attachment", id: sr.slot_id,
      label: sd ? sd.label : sr.slot_id, required: sr.required, satisfied,
      stale: false, state: "", detail: "", current_version: 0, version_count: 0,
      depends_on: [], missing_deps: [], testid: `check-attachment-${sr.slot_id}`,
    };
    if (sa && sa.versions.length) {
      item.current_version = sa.current_version;
      item.version_count = sa.versions.length;
      item.detail = `已上传 ${sa.versions.length} 个版本，当前 v${sa.current_version}`;
    } else if (sr.required) {
      item.detail = "缺少必需附件";
    } else {
      item.detail = "可选附件，尚未上传";
    }
    if (sr.required && !satisfied) {
      cl.missing_attachment_slots.push(sr.slot_id);
      cl.missing.push(item);
    }
    cl.items.push(item);
  }

  for (const dd of t.declarations) {
    const ds = c.declarations[dd.id];
    const state = ds ? ds.state : "open";
    const confirmedSeq = ds ? ds.confirmed_seq || 0 : 0;
    const missingDeps = [];
    let stale = false;
    for (const dep of dd.depends_on || []) {
      const [seq, present] = latestVersionSeq(c, dep);
      if (!present) missingDeps.push(dep);
      else if (state === "confirmed" && seq > confirmedSeq) stale = true;
    }
    const satisfied = state === "confirmed" && !stale;
    const item = {
      key: `decl:${dd.id}`, kind: "declaration", id: dd.id,
      label: dd.label, required: true, satisfied, stale, state,
      detail: declarationDetail(state, stale, missingDeps, ds ? ds.reopen_count : 0),
      current_version: 0, version_count: 0,
      depends_on: [...(dd.depends_on || [])], missing_deps: missingDeps,
      testid: `check-decl-${dd.id}`,
    };
    if (!satisfied) {
      cl.missing.push(item);
      if (stale) cl.stale_declarations.push(dd.id);
      else cl.open_declarations.push(dd.id);
    }
    cl.items.push(item);
  }

  cl.total_count = cl.items.length;
  cl.ready_count = cl.total_count - cl.missing.length;
  cl.missing_count = cl.missing.length;
  cl.submittable = cl.missing_attachment_slots.length === 0 &&
    cl.open_declarations.length === 0 && cl.stale_declarations.length === 0;
  return cl;
}

function declarationDetail(state, stale, missingDeps, reopenCount) {
  if (stale) return "依赖附件在确认后更新，需重新确认（提交补充材料后重开）";
  if (state === "reopened") {
    return reopenCount > 0 ? `补充材料后已重开（第 ${reopenCount} 次），请重新确认` : "已重开，请重新确认";
  }
  if (state === "confirmed" && missingDeps.length) return "已确认，但依赖附件尚缺";
  if (state === "confirmed") return "已确认";
  return "待确认声明";
}

export function buildManifest(c, catalog = CATALOG) {
  const manifest = { materials: [], declarations: [], pending_excluded: [] };
  const t = typeDef(catalog, c.article_type);
  if (!t) return manifest;
  for (const sr of t.slots) {
    const sa = c.attachments[sr.slot_id];
    if (!sa || !sa.versions.length) continue;
    const sd = slotDef(catalog, sr.slot_id);
    manifest.materials.push({
      slot_id: sa.slot_id, label: sd ? sd.label : sa.slot_id, required: sr.required,
      current_version: sa.current_version, version_count: sa.versions.length,
      versions: sa.versions.map((v) => ({ ...v })),
    });
  }
  for (const dd of t.declarations) {
    const ds = c.declarations[dd.id];
    if (ds && ds.state === "confirmed") manifest.declarations.push(dd.id);
  }
  for (const p of c.pending) manifest.pending_excluded.push(p.slot_id);
  return manifest;
}

export function consistency(c, catalog = CATALOG) {
  const rep = {
    ok: true, schema_attachment_ids: [], checklist_attachment_ids: [],
    material_slot_ids: [], manifest_slot_ids: [], pending_slot_ids: [], problems: [],
  };
  const t = typeDef(catalog, c.article_type);
  if (!t) return rep;
  for (const sr of t.slots) rep.schema_attachment_ids.push(sr.slot_id);
  const cl = evaluate(c, catalog);
  for (const it of cl.items) if (it.kind === "attachment") rep.checklist_attachment_ids.push(it.id);
  for (const m of buildManifest(c, catalog).materials) rep.material_slot_ids.push(m.slot_id);
  for (const p of c.pending) rep.pending_slot_ids.push(p.slot_id);
  if (rep.schema_attachment_ids.join(",") !== rep.checklist_attachment_ids.join(",")) {
    rep.problems.push("清单附件行与当前文章类型 schema 不一致");
  }
  const schemaSet = new Set(rep.schema_attachment_ids);
  for (const id of rep.material_slot_ids) if (!schemaSet.has(id)) rep.problems.push(`最终材料集合包含非当前类型附件: ${id}`);
  const pendingSet = new Set(rep.pending_slot_ids);
  for (const id of rep.material_slot_ids) if (pendingSet.has(id)) rep.problems.push(`待处理区附件泄漏进最终材料集合: ${id}`);
  for (const slotId of Object.keys(c.attachments)) if (!schemaSet.has(slotId)) rep.problems.push(`活动附件表存在隐藏槽位但未隔离: ${slotId}`);
  rep.ok = rep.problems.length === 0;
  return rep;
}

export function setArticleType(c, catalog, newType, requestId = "") {
  if (c.status === "submitted") throw new WorkflowError("CASE_SUBMITTED", "受理单已提交，不能修改文章类型");
  if (newType && !typeDef(catalog, newType)) throw new WorkflowError("UNKNOWN_ARTICLE_TYPE", `未知文章类型: ${newType}`);
  if (c.article_type === newType) return { moved: [] };
  const oldType = c.article_type;
  const oldDef = typeDef(catalog, oldType);
  const newDef = typeDef(catalog, newType);
  const allowed = new Set((newDef ? newDef.slots : []).map((s) => s.slot_id));
  const moved = [];
  for (const [slotId, sa] of Object.entries(c.attachments)) {
    if (allowed.has(slotId)) continue;
    const sd = slotDef(catalog, slotId);
    c.pending_seq += 1;
    c.pending.push({
      id: `pend-${c.pending_seq}`, slot_id: slotId, slot_label: sd ? sd.label : slotId,
      from_type: oldType, from_type_label: oldDef ? oldDef.label : "未选择",
      reason: newType === "" ? "type_cleared" : "type_changed",
      versions: sa.versions.map((v) => ({ ...v })),
      created_at: now(), cleanup_requested: false, cleanup_confirmed: false,
      cleaned_at: "", resolved_at: "", resolve_action: "",
    });
    moved.push(slotId);
    delete c.attachments[slotId];
  }
  c.article_type = newType;
  bumpRevision(c);
  addEvent(c, "type.changed",
    `文章类型 ${oldDef ? oldDef.label : "未选择"} → ${newDef ? newDef.label : "未选择"}；不可用附件进入待处理区: ${moved.join("、") || "无"}`,
    requestId);
  return { moved };
}

export function addAttachmentVersion(c, catalog, slotId, file, by = "申请人", requestId = "") {
  if (c.status === "submitted") throw new WorkflowError("CASE_SUBMITTED", "受理单已提交，不能补充附件");
  const t = typeDef(catalog, c.article_type);
  if (!t) throw new WorkflowError("NO_ARTICLE_TYPE", "请先选择文章类型");
  const req = t.slots.find((s) => s.slot_id === slotId);
  if (!req) throw new WorkflowError("SLOT_NOT_APPLICABLE", `附件槽位 ${slotId} 不属于当前文章类型`);
  const sd = slotDef(catalog, slotId);
  if (sd && sd.max_mb && file.size > sd.max_mb * 1024 * 1024) {
    throw new WorkflowError("FILE_TOO_LARGE", `${sd.label} 超过 ${sd.max_mb}MB 上限`);
  }
  const ext = (file.file_name || "").split(".").pop()?.toLowerCase() || "";
  const allowedExt = (sd.accept || "").replace(/\./g, "").split(",");
  if (sd.accept && !sd.accept.includes("*") && !allowedExt.includes(ext)) {
    throw new WorkflowError("BAD_FILE_TYPE", `文件 .${ext} 不在允许范围（${sd.accept}）`);
  }
  if (!c.attachments[slotId]) c.attachments[slotId] = { slot_id: slotId, current_version: 0, versions: [] };
  const sa = c.attachments[slotId];
  const versionNo = sa.versions.length + 1;
  const seq = nextSeq(c);
  const ver = {
    version: versionNo, seq, file_name: file.file_name, size: file.size || 0,
    mime: file.mime || "application/octet-stream", sha256: file.sha256 || `sha256-${slotId}-${versionNo}`,
    blob_path: file.blob_path || "", uploaded_at: now(), uploaded_by: by, note: file.note || "",
  };
  sa.versions.push(ver);
  sa.current_version = versionNo;
  bumpRevision(c);
  addEvent(c, "attachment.uploaded", `上传 ${sd.label} v${versionNo}（${ver.file_name}）`, requestId);
  return ver;
}

export function confirmDeclaration(c, catalog, declId, by = "申请人", requestId = "") {
  if (c.status === "submitted") throw new WorkflowError("CASE_SUBMITTED", "受理单已提交，不能修改声明");
  const t = typeDef(catalog, c.article_type);
  if (!t) throw new WorkflowError("NO_ARTICLE_TYPE", "请先选择文章类型");
  if (!t.declarations.some((d) => d.id === declId)) {
    throw new WorkflowError("DECL_NOT_APPLICABLE", `声明 ${declId} 不属于当前文章类型`);
  }
  const ds = declState(c, declId);
  if (ds.state === "confirmed") return ds;
  const seq = nextSeq(c);
  ds.state = "confirmed";
  ds.confirmed_seq = seq;
  ds.confirmed_at = now();
  ds.confirmed_by = by;
  ds.reopen_reason = "";
  ds.history.push({ seq, at: ds.confirmed_at, kind: "confirm", by });
  bumpRevision(c);
  addEvent(c, "declaration.confirmed", `确认声明 ${declId}`, requestId);
  return ds;
}

export function submitSupplements(c, catalog, opts = {}) {
  if (c.status === "submitted") throw new WorkflowError("CASE_SUBMITTED", "受理单已提交");
  const t = typeDef(catalog, c.article_type);
  if (!t) throw new WorkflowError("NO_ARTICLE_TYPE", "请先选择文章类型");
  const cutoff = c.rounds.length ? c.rounds[c.rounds.length - 1].cutoff_seq : 0;
  const addedSlots = [];
  for (const sr of t.slots) {
    const [seq, present] = latestVersionSeq(c, sr.slot_id);
    if (present && seq > cutoff) addedSlots.push(sr.slot_id);
  }
  const reopened = [];
  const kept = [];
  for (const dd of t.declarations) {
    const ds = c.declarations[dd.id];
    if (!ds || ds.state !== "confirmed") continue;
    const newDeps = [];
    for (const dep of dd.depends_on || []) {
      const [seq, present] = latestVersionSeq(c, dep);
      if (present && seq > ds.confirmed_seq) newDeps.push(dep);
    }
    if (!newDeps.length) { kept.push(dd.id); continue; }
    const seq = nextSeq(c);
    ds.state = "reopened";
    ds.reopen_count += 1;
    ds.reopen_reason = `补充材料更新了依赖附件 ${newDeps.join("、")}，声明需重新确认`;
    ds.history.push({ seq, at: now(), kind: "reopen", note: ds.reopen_reason });
    reopened.push(dd.id);
  }
  const seq = nextSeq(c);
  const round = {
    round: c.rounds.length + 1, at: now(), request_id: opts.requestId || "", note: opts.note || "",
    cutoff_seq: seq, added_slots: addedSlots, reopened, kept_confirmed: kept,
  };
  c.rounds.push(round);
  bumpRevision(c);
  addEvent(c, "supplement.submitted",
    `第 ${round.round} 轮补充材料已提交；重开声明: ${reopened.join("、") || "无"}；保持确认: ${kept.join("、") || "无"}`,
    opts.requestId || "");
  return round;
}

export function generateRequestList(c, catalog, requestId = "") {
  const cl = evaluate(c, catalog);
  const items = cl.missing.map((m) => ({
    key: m.key, kind: m.kind, id: m.id, label: m.label, required: m.required,
    reason: m.detail, testid: m.testid,
  }));
  const list = {
    no: c.request_lists.length + 1, generated_at: now(), request_id: requestId,
    article_type: c.article_type, items, text: renderRequestText(c, cl, items),
  };
  c.request_lists.push(list);
  bumpRevision(c);
  addEvent(c, "request_list.generated", `生成第 ${list.no} 版补充材料请求清单（${items.length} 项）`, requestId);
  return list;
}

function renderRequestText(c, cl, items) {
  const lines = [
    `出版物投稿受理 · 补充材料请求清单（第 ${c.request_lists.length + 1} 版）`,
    `受理单号：${c.id}　文章类型：${cl.type_label}`,
    `生成时间：${now()}`,
  ];
  if (!items.length) {
    lines.push("当前无缺项，材料与声明已齐备，可提交受理。");
    return lines.join("\n");
  }
  lines.push(`共 ${items.length} 项待补充/待确认：`);
  items.forEach((it, i) => {
    const kind = it.kind === "declaration" ? "声明" : "附件";
    lines.push(`${i + 1}. [${kind}·${it.required ? "必需" : "可选"}] ${it.label} —— ${it.reason}`);
  });
  return lines.join("\n");
}

export function requestPendingCleanup(c, pendingId) {
  const p = c.pending.find((x) => x.id === pendingId);
  if (!p) throw new WorkflowError("PENDING_NOT_FOUND", `待处理项不存在: ${pendingId}`);
  if (p.resolve_action) throw new WorkflowError("PENDING_RESOLVED", "该待处理项已处理");
  p.cleanup_requested = true;
  bumpRevision(c);
  addEvent(c, "pending.cleanup_requested", `用户请求清理待处理附件 ${p.id}（${p.slot_label}），等待二次确认`);
  return p;
}

export function confirmPendingCleanup(c, pendingId, requestId = "") {
  const p = c.pending.find((x) => x.id === pendingId);
  if (!p) throw new WorkflowError("PENDING_NOT_FOUND", `待处理项不存在: ${pendingId}`);
  if (p.resolve_action) throw new WorkflowError("PENDING_RESOLVED", "该待处理项已处理");
  if (!p.cleanup_requested) throw new WorkflowError("CONFIRMATION_REQUIRED", "清理不可用附件前必须经过用户确认");
  p.cleanup_confirmed = true;
  p.cleaned_at = now();
  p.resolved_at = p.cleaned_at;
  p.resolve_action = "cleaned";
  const summaries = p.versions.map((v) => `v${v.version}(${v.file_name})`);
  c.pending = c.pending.filter((x) => x.id !== p.id);
  bumpRevision(c);
  addEvent(c, "pending.cleaned", `用户确认清理待处理附件 ${p.id}（槽位 ${p.slot_label}，版本 ${summaries.join("、")}）；内容已删除并留痕`, requestId);
  return p;
}

export function restorePending(c, catalog, pendingId, requestId = "") {
  const p = c.pending.find((x) => x.id === pendingId);
  if (!p) throw new WorkflowError("PENDING_NOT_FOUND", `待处理项不存在: ${pendingId}`);
  const t = typeDef(catalog, c.article_type);
  if (!t) throw new WorkflowError("TYPE_NOT_SELECTED", "请先选择与该附件匹配的文章类型后再恢复");
  if (!t.slots.some((s) => s.slot_id === p.slot_id)) {
    throw new WorkflowError("SLOT_NOT_APPLICABLE", `槽位 ${p.slot_id} 不属于当前文章类型，无法恢复`);
  }
  if (!c.attachments[p.slot_id]) c.attachments[p.slot_id] = { slot_id: p.slot_id, current_version: 0, versions: [] };
  const sa = c.attachments[p.slot_id];
  for (const v of p.versions) {
    sa.versions.push({ ...v });
    sa.current_version = Math.max(sa.current_version, v.version);
  }
  c.pending = c.pending.filter((x) => x.id !== p.id);
  bumpRevision(c);
  addEvent(c, "pending.restored", `待处理附件 ${p.id}（${p.slot_label}）已恢复到当前类型材料集，保留 ${p.versions.length} 个版本`, requestId);
  return p;
}

export function submitCase(c, catalog, by = "申请人", requestId = "") {
  if (c.status === "submitted" && c.submission) return c.submission;
  const cl = evaluate(c, catalog);
  if (!cl.submittable) {
    throw new WorkflowError("CHECKLIST_INCOMPLETE", "清单仍有缺项或待重开声明，不能提交", { checklist: cl });
  }
  const rep = consistency(c, catalog);
  if (!rep.ok) throw new WorkflowError("MATERIAL_SET_INCONSISTENT", `清单与最终材料集合不一致: ${rep.problems.join("; ")}`, { consistency: rep });
  const manifest = buildManifest(c, catalog);
  const sub = {
    id: `SUB-${(c.id || "CASE").replace("PUB-", "")}-${c.request_lists.length + 1}`,
    submitted_at: now(), by, article_type: c.article_type, manifest,
    request_no: c.request_lists.length ? c.request_lists[c.request_lists.length - 1].no : 0,
  };
  c.submission = sub;
  c.status = "submitted";
  bumpRevision(c);
  addEvent(c, "submission.accepted", `受理提交成功 ${sub.id}；最终材料 ${manifest.materials.length} 项，声明 ${manifest.declarations.length} 项`, requestId);
  return sub;
}

// StageSession implements epoch-based stale-callback guarding for the
// publication stage. Closing or re-entering the stage bumps the epoch; any
// callback carrying an old token is stale and must be discarded or traced.
export function createStageSession() {
  let epoch = 0;
  return {
    enter() { epoch += 1; return epoch; },
    close() { epoch += 1; return epoch; },
    epoch: () => epoch,
    token() { return { epoch }; },
    isCurrent(token) { return Boolean(token) && token.epoch === epoch; },
  };
}

export function createTraceLog() {
  const entries = [];
  return {
    entries,
    record(kind, detail, extra = {}) {
      const entry = { id: `trace-${entries.length + 1}`, at: now(), kind, detail, ...extra };
      entries.push(entry);
      if (entries.length > 200) entries.shift();
      return entry;
    },
  };
}

// guardCallback runs fn only when token still belongs to the current stage
// epoch; otherwise records a stale-callback trace and returns null.
export function guardCallback(session, trace, token, label, fn) {
  if (session.isCurrent(token)) return fn();
  const entry = trace.record("stale_callback", `过期回调已丢弃：${label}（旧 epoch=${token?.epoch}，当前 epoch=${session.epoch()}）`, {
    testid: "trace-stale", label,
  });
  return null;
}

// createSeedCase mirrors the Go deterministic seed (PUB-2026-0035) so the
// Node tests exercise the same opening scenario as the server.
export function createSeedCase() {
  const iso = (m) => `2026-12-03T09:${String(m).padStart(2, "0")}:00+08:00`;
  const ver = (slot, file, version, seq, minute, by) => ({
    version, seq, file_name: file, size: 128 + version, mime: "application/pdf",
    sha256: `seed-${slot}-v${version}`, blob_path: `blobs/PUB-2026-0035/${slot}/v${version}-${file}`,
    uploaded_at: iso(minute), uploaded_by: by, note: "",
  });
  return {
    id: "PUB-2026-0035", source_id: "SRC-2026-0035",
    source: { id: "SRC-2026-0035", title: "面向城市交通的时空图神经网络预测研究", authors: ["林晓", "陈舟", "王澜"], deleted: false },
    source_deleted: false, title: "面向城市交通的时空图神经网络预测研究",
    article_type: "research", revision: 5, seq: 5, pending_seq: 0, status: "draft",
    attachments: {
      manuscript: { slot_id: "manuscript", current_version: 1, versions: [ver("manuscript", "manuscript-linxiao-v1.pdf", 1, 1, 10, "林晓")] },
      cover_letter: { slot_id: "cover_letter", current_version: 1, versions: [ver("cover_letter", "cover-letter-linxiao.pdf", 1, 2, 12, "林晓")] },
    },
    pending: [],
    declarations: {
      decl_originality: { decl_id: "decl_originality", state: "confirmed", confirmed_seq: 3, confirmed_at: iso(14), confirmed_by: "林晓", reopen_count: 0, reopen_reason: "", history: [{ seq: 3, at: iso(14), kind: "confirm", by: "林晓" }] },
      decl_ethics: { decl_id: "decl_ethics", state: "confirmed", confirmed_seq: 4, confirmed_at: iso(15), confirmed_by: "林晓", reopen_count: 0, reopen_reason: "", history: [{ seq: 4, at: iso(15), kind: "confirm", by: "林晓" }] },
      decl_conflict: { decl_id: "decl_conflict", state: "confirmed", confirmed_seq: 5, confirmed_at: iso(16), confirmed_by: "陈舟", reopen_count: 0, reopen_reason: "", history: [{ seq: 5, at: iso(16), kind: "confirm", by: "陈舟" }] },
      decl_author: { decl_id: "decl_author", state: "open", confirmed_seq: 0, history: [] },
      decl_data: { decl_id: "decl_data", state: "open", confirmed_seq: 0, history: [] },
    },
    rounds: [], request_lists: [], submission: null,
    events: [
      { seq: 1, at: iso(10), kind: "attachment.uploaded", message: "上传 manuscript v1" },
      { seq: 2, at: iso(12), kind: "attachment.uploaded", message: "上传 cover_letter v1" },
      { seq: 3, at: iso(14), kind: "declaration.confirmed", message: "确认 decl_originality" },
      { seq: 4, at: iso(15), kind: "declaration.confirmed", message: "确认 decl_ethics" },
      { seq: 5, at: iso(16), kind: "declaration.confirmed", message: "确认 decl_conflict" },
    ],
    stale_log: [], created_at: "2026-12-03T09:05:00+08:00", updated_at: iso(16),
  };
}
