import test from "node:test";
import assert from "node:assert/strict";

import { CATALOG } from "../web/js/catalog.js";
import {
  createSeedCase,
  evaluate,
  consistency,
  setArticleType,
  addAttachmentVersion,
  confirmDeclaration,
  submitSupplements,
  generateRequestList,
  requestPendingCleanup,
  confirmPendingCleanup,
  restorePending,
  submitCase,
  createStageSession,
  createTraceLog,
  guardCallback,
  WorkflowError,
} from "../web/js/workflow.js";

const pdf = (name, size = 100) => ({ file_name: name, size, mime: "application/pdf" });

test("初始清单按研究论文类型列出 4 个缺附件与 2 个待确认声明", () => {
  const c = createSeedCase();
  const cl = evaluate(c, CATALOG);
  assert.equal(cl.submittable, false);
  assert.deepEqual(cl.missing_attachment_slots, [
    "ethics_approval", "conflict_interest", "author_contribution", "data_file",
  ]);
  assert.deepEqual(cl.open_declarations, ["decl_author", "decl_data"]);
  assert.equal(cl.items.length, 11);
  assert.ok(cl.items.every((i) => i.testid.startsWith("check-")));
  assert.equal(consistency(c, CATALOG).ok, true);
});

test("补充一项后清单即时变化：缺附件计数下降且行状态更新", () => {
  const c = createSeedCase();
  addAttachmentVersion(c, CATALOG, "ethics_approval", pdf("ethics.pdf"), "林晓");
  const cl = evaluate(c, CATALOG);
  assert.deepEqual(cl.missing_attachment_slots, [
    "conflict_interest", "author_contribution", "data_file",
  ]);
  const row = cl.items.find((i) => i.id === "ethics_approval");
  assert.equal(row.satisfied, true);
  assert.equal(row.version_count, 1);
  // 早期确认的伦理声明因依赖新附件而变为 stale。
  assert.deepEqual(cl.stale_declarations, ["decl_ethics"]);
});

test("提交补充材料只重开依赖缺失附件的声明，其余保持确认且版本保留", () => {
  const c = createSeedCase();
  addAttachmentVersion(c, CATALOG, "ethics_approval", pdf("ethics.pdf"));
  addAttachmentVersion(c, CATALOG, "conflict_interest", pdf("coi.pdf"));

  const round = submitSupplements(c, CATALOG, { requestId: "r1" });
  assert.deepEqual(round.reopened, ["decl_ethics", "decl_conflict"]);
  assert.deepEqual(round.kept_confirmed, ["decl_originality"]);
  assert.equal(c.declarations.decl_ethics.state, "reopened");
  assert.equal(c.declarations.decl_conflict.state, "reopened");
  assert.equal(c.declarations.decl_originality.state, "confirmed");
  assert.equal(c.declarations.decl_ethics.reopen_count, 1);
  assert.equal(c.attachments.ethics_approval.versions.length, 1, "已上传内容保留");
  assert.equal(c.attachments.conflict_interest.versions[0].file_name, "coi.pdf");

  confirmDeclaration(c, CATALOG, "decl_ethics", "林晓");
  confirmDeclaration(c, CATALOG, "decl_conflict", "陈舟");
  const cl = evaluate(c, CATALOG);
  assert.deepEqual(cl.stale_declarations, []);
});

test("重复上传累积版本历史，不覆盖旧版本", () => {
  const c = createSeedCase();
  addAttachmentVersion(c, CATALOG, "manuscript", pdf("paper-v1.pdf"));
  addAttachmentVersion(c, CATALOG, "manuscript", pdf("paper-v2.pdf"));
  addAttachmentVersion(c, CATALOG, "manuscript", pdf("paper-v3.pdf"));
  const sa = c.attachments.manuscript;
  assert.equal(sa.versions.length, 4);
  assert.equal(sa.current_version, 4);
  assert.deepEqual(sa.versions.map((v) => v.file_name), [
    "manuscript-linxiao-v1.pdf", "paper-v1.pdf", "paper-v2.pdf", "paper-v3.pdf",
  ]);
});

test("切换文章类型后不可用附件进入待处理区且不被丢弃", () => {
  const c = createSeedCase();
  addAttachmentVersion(c, CATALOG, "ethics_approval", pdf("ethics.pdf"));
  const { moved } = setArticleType(c, CATALOG, "review", "sw");
  assert.deepEqual(moved, ["ethics_approval"]);
  assert.equal(c.article_type, "review");
  assert.ok(!c.attachments.ethics_approval);
  assert.equal(c.pending.length, 1);
  const p = c.pending[0];
  assert.equal(p.slot_id, "ethics_approval");
  assert.equal(p.reason, "type_changed");
  assert.equal(p.versions[0].file_name, "ethics.pdf");
  assert.ok(c.attachments.manuscript, "共享槽位保留");
  const rep = consistency(c, CATALOG);
  assert.equal(rep.ok, true);
  assert.ok(!rep.material_slot_ids.includes("ethics_approval"));
});

test("清空文章类型时全部附件进入待处理区（type_cleared）", () => {
  const c = createSeedCase();
  setArticleType(c, CATALOG, "");
  assert.equal(c.article_type, "");
  assert.equal(Object.keys(c.attachments).length, 0);
  assert.deepEqual(c.pending.map((p) => p.slot_id).sort(), ["cover_letter", "manuscript"]);
  assert.ok(c.pending.every((p) => p.reason === "type_cleared"));
  assert.equal(evaluate(c, CATALOG).has_type, false);
});

test("待处理区清理必须两步确认，未确认前条目与版本都在", () => {
  const c = createSeedCase();
  addAttachmentVersion(c, CATALOG, "ethics_approval", pdf("ethics.pdf"));
  setArticleType(c, CATALOG, "review");
  const pid = c.pending[0].id;

  assert.throws(() => confirmPendingCleanup(c, pid), (e) => e.code === "CONFIRMATION_REQUIRED");
  assert.equal(c.pending.length, 1);

  requestPendingCleanup(c, pid);
  assert.equal(c.pending[0].cleanup_requested, true);
  const removed = confirmPendingCleanup(c, pid);
  assert.equal(removed.resolve_action, "cleaned");
  assert.equal(c.pending.length, 0);
  assert.ok(c.events.some((e) => e.kind === "pending.cleaned"));
});

test("切回匹配类型后可恢复待处理附件且版本完整", () => {
  const c = createSeedCase();
  addAttachmentVersion(c, CATALOG, "ethics_approval", pdf("ethics.pdf"));
  setArticleType(c, CATALOG, "case_report");
  addAttachmentVersion(c, CATALOG, "patient_consent", pdf("consent.jpg"));
  setArticleType(c, CATALOG, "letter");
  const consent = c.pending.find((p) => p.slot_id === "patient_consent");
  assert.ok(consent);
  assert.throws(() => restorePending(c, CATALOG, consent.id), (e) => e.code === "SLOT_NOT_APPLICABLE");
  setArticleType(c, CATALOG, "case_report");
  restorePending(c, CATALOG, consent.id);
  const sa = c.attachments.patient_consent;
  assert.ok(sa);
  assert.equal(sa.versions[0].file_name, "consent.jpg");
  assert.equal(c.pending.some((p) => p.id === consent.id), false);
});

test("完整研究论文流程提交时清单与最终材料集合完全一致", () => {
  const c = createSeedCase();
  for (const [slot, name] of [
    ["ethics_approval", "ethics.pdf"],
    ["conflict_interest", "coi.pdf"],
    ["author_contribution", "contrib.docx"],
    ["data_file", "data.zip"],
  ]) addAttachmentVersion(c, CATALOG, slot, pdf(name));
  submitSupplements(c, CATALOG);
  for (const decl of ["decl_ethics", "decl_conflict", "decl_author", "decl_data"]) {
    confirmDeclaration(c, CATALOG, decl, "申请人");
  }
  const list = generateRequestList(c, CATALOG);
  assert.equal(list.items.length, 0);
  const cl = evaluate(c, CATALOG);
  assert.equal(cl.submittable, true);
  const rep = consistency(c, CATALOG);
  assert.equal(rep.ok, true);

  const sub = submitCase(c, CATALOG, "林晓");
  assert.equal(c.status, "submitted");
  assert.deepEqual(sub.manifest.materials.map((m) => m.slot_id), [
    "manuscript", "cover_letter", "ethics_approval", "conflict_interest",
    "author_contribution", "data_file",
  ]);
  assert.equal(sub.manifest.declarations.length, 5);
  // 清单中已满足的附件行与最终材料集合一一对应。
  const satisfiedRows = cl.items.filter((i) => i.kind === "attachment" && i.satisfied).map((i) => i.id);
  assert.deepEqual(satisfiedRows, sub.manifest.materials.map((m) => m.slot_id));
  assert.throws(() => addAttachmentVersion(c, CATALOG, "data_file", pdf("late.zip")),
    (e) => e.code === "CASE_SUBMITTED");
});

test("缺项时提交被拒绝并携带清单", () => {
  const c = createSeedCase();
  assert.throws(
    () => submitCase(c, CATALOG),
    (e) => e instanceof WorkflowError && e.code === "CHECKLIST_INCOMPLETE" && Boolean(e.extra.checklist),
  );
  assert.equal(c.status, "draft");
});

test("不属于当前类型的槽位上传被拒绝（隐藏字段不得写入）", () => {
  const c = createSeedCase();
  setArticleType(c, CATALOG, "review");
  assert.throws(
    () => addAttachmentVersion(c, CATALOG, "ethics_approval", pdf("ethics.pdf")),
    (e) => e.code === "SLOT_NOT_APPLICABLE",
  );
});

test("文件扩展名不符合 accept 规则被拒绝", () => {
  const c = createSeedCase();
  assert.throws(() => addAttachmentVersion(c, CATALOG, "data_file", pdf("data.exe")),
    (e) => e.code === "BAD_FILE_TYPE");
});

test("环节 epoch 守卫：关闭/重入后旧回调只能丢弃并留痕", () => {
  const session = createStageSession();
  const trace = createTraceLog();
  const tokenOnEnter = session.enter();
  assert.equal(tokenOnEnter, 1);
  const oldToken = session.token();

  let applied = false;
  // 模拟一个在旧环节发起、延迟返回的回调。
  const result = guardCallback(session, trace, oldToken, "延迟加载清单", () => { applied = true; return "ok"; });
  assert.equal(result, "ok");
  assert.equal(applied, true);

  // 用户关闭环节后重新进入：epoch 前进。
  session.close();
  session.enter();
  assert.equal(session.epoch(), 3);

  const staleResult = guardCallback(session, trace, oldToken, "上传完成回调", () => { applied = true; return "ok"; });
  assert.equal(staleResult, null, "过期回调不得应用状态");
  assert.equal(applied, true, "旧回调的副作用函数不得执行");
  assert.equal(trace.entries.length, 1);
  assert.equal(trace.entries[0].kind, "stale_callback");
  assert.equal(trace.entries[0].testid, "trace-stale");
  assert.match(trace.entries[0].detail, /上传完成回调/);

  // 新环节的新令牌回调正常执行。
  const newToken = session.token();
  const fresh = guardCallback(session, trace, newToken, "新环节回调", () => "fresh");
  assert.equal(fresh, "fresh");
  assert.equal(trace.entries.length, 1, "有效回调不留过期痕迹");
});

test("请求清单文本包含全部缺项并可作为补充材料请求", () => {
  const c = createSeedCase();
  const list = generateRequestList(c, CATALOG);
  assert.equal(list.items.length, 6); // 4 缺附件 + 2 待确认声明
  assert.match(list.text, /补充材料请求清单/);
  assert.match(list.text, /伦理审查批件/);
  assert.match(list.text, /作者贡献声明/);
});
