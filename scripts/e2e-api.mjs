#!/usr/bin/env node
// API 端到端验收：对正在运行的 pubintake Go 服务执行完整需求链路断言。
// 用法：BASE_URL=http://127.0.0.1:18035 node scripts/e2e-api.mjs
import assert from "node:assert/strict";

const BASE = process.env.BASE_URL || "http://127.0.0.1:18035";
let passed = 0;
const failures = [];

function check(name, fn) {
  try {
    fn();
    passed += 1;
    console.log(`  PASS  ${name}`);
  } catch (err) {
    failures.push({ name, err });
    console.error(`  FAIL  ${name}\n        ${err.message}`);
  }
}

async function req(method, path, body, headers = {}) {
  const res = await fetch(BASE + path, {
    method,
    headers: { "Content-Type": "application/json", ...headers },
    body: body ? JSON.stringify(body) : undefined,
  });
  const text = await res.text();
  let json = null;
  try { json = text ? JSON.parse(text) : null; } catch { json = { raw: text }; }
  return { status: res.status, headers: res.headers, json, text };
}

const b64 = (s) => Buffer.from(s, "utf8").toString("base64");
const unwrap = (p) => (p && p.case ? p.case : p);

async function upload(caseId, slot, fileName, content, reqId, baseRev = 0) {
  const r = await req("POST", `/api/cases/${caseId}/attachments`, {
    slot_id: slot, file_name: fileName, mime: "application/pdf",
    content_base64: b64(content), request_id: reqId, base_rev: baseRev,
  }, { "X-Request-Id": reqId });
  assert.equal(r.status, 200, `upload ${slot}: ${r.text}`);
  assert.equal(r.headers.get("x-request-id"), reqId);
  return r.json;
}

async function main() {
  console.log(`\n== 出版物投稿受理工作流 API E2E (${BASE}) ==`);

  const health = await req("GET", "/api/health");
  check("健康检查 200 且标识服务", () => {
    assert.equal(health.status, 200);
    assert.equal(health.json.service, "pubintake");
  });

  const index = await fetch(BASE + "/");
  const html = await index.text();
  check("页面由 Go 处理器内嵌提供且含工作流标题", () => {
    assert.equal(index.status, 200);
    assert.ok(html.includes("出版物投稿受理工作台"));
    assert.ok(html.includes("/js/app.js"));
  });

  const catalog = (await req("GET", "/api/catalog")).json;
  check("目录含 5 种文章类型与依赖声明", () => {
    assert.equal(catalog.types.length, 5);
    const research = catalog.types.find((t) => t.id === "research");
    assert.equal(research.slots.length, 6);
    assert.ok(research.declarations.some((d) => d.id === "decl_ethics" && d.depends_on.includes("ethics_approval")));
  });

  // ---- 种子案例 PUB-2026-0035：初始缺项清单 ----
  let c35 = unwrap((await req("GET", "/api/cases/PUB-2026-0035")).json);
  check("种子研究案例初始缺 4 个必需附件、2 个待确认声明，不可提交", () => {
    assert.equal(c35.article_type, "research");
    assert.deepEqual(c35.checklist.missing_attachment_slots,
      ["ethics_approval", "conflict_interest", "author_contribution", "data_file"]);
    assert.deepEqual(c35.checklist.open_declarations, ["decl_author", "decl_data"]);
    assert.equal(c35.checklist.submittable, false);
    assert.equal(c35.checklist.items.length, 11);
    assert.ok(c35.checklist.items.every((i) => i.testid.startsWith("check-")));
    assert.equal(c35.consistency.ok, true);
  });

  // ---- 补充一项：清单与状态即时更新 ----
  let up = await upload("PUB-2026-0035", "ethics_approval", "ethics-e2e.pdf", "ethics-bytes", "e2e-up-eth");
  c35 = up.case;
  check("补充伦理批件后缺附件降为 3 项且该行 satisfied", () => {
    assert.deepEqual(c35.checklist.missing_attachment_slots,
      ["conflict_interest", "author_contribution", "data_file"]);
    const row = c35.checklist.items.find((i) => i.id === "ethics_approval");
    assert.equal(row.satisfied, true);
    assert.equal(row.version_count, 1);
    assert.equal(c35.attachments.ethics_approval.versions[0].file_name, "ethics-e2e.pdf");
  });

  await upload("PUB-2026-0035", "conflict_interest", "coi-e2e.pdf", "coi-bytes", "e2e-up-coi");
  const sup = await req("POST", "/api/cases/PUB-2026-0035/supplement", { request_id: "e2e-sup-1", note: "E2E 首轮补充" });
  check("提交补充材料只重开依赖新附件的声明", () => {
    assert.equal(sup.status, 200, sup.text);
    assert.deepEqual(sup.json.round.reopened, ["decl_ethics", "decl_conflict"]);
    assert.deepEqual(sup.json.round.kept_confirmed, ["decl_originality"]);
    c35 = sup.json.case;
    assert.equal(c35.declarations.decl_ethics.state, "reopened");
    assert.equal(c35.declarations.decl_conflict.state, "reopened");
    assert.equal(c35.declarations.decl_originality.state, "confirmed");
    assert.equal(c35.attachments.ethics_approval.versions.length, 1, "已上传版本保留");
  });

  for (const decl of ["decl_ethics", "decl_conflict"]) {
    const r = await req("POST", `/api/cases/PUB-2026-0035/declarations/${decl}/confirm`,
      { by: "林晓", request_id: `e2e-cf-${decl}` });
    assert.equal(r.status, 200, `confirm ${decl}: ${r.text}`);
    c35 = unwrap(r.json);
  }
  check("重确认后 stale 声明清零", () => {
    assert.deepEqual(c35.checklist.stale_declarations, []);
    assert.equal(c35.declarations.decl_ethics.state, "confirmed");
  });

  // ---- 切换类型：不可用附件进待处理区，清理需二次确认 ----
  const sw = await req("POST", "/api/cases/PUB-2026-0035/type",
    { article_type: "review", request_id: "e2e-sw-review" });
  check("研究→综述：伦理批件进入待处理区且版本保留", () => {
    assert.equal(sw.status, 200, sw.text);
    c35 = unwrap(sw.json);
    assert.equal(c35.article_type, "review");
    assert.equal(c35.pending.length, 1);
    assert.equal(c35.pending[0].slot_id, "ethics_approval");
    assert.equal(c35.pending[0].versions[0].file_name, "ethics-e2e.pdf");
    assert.ok(c35.attachments.manuscript && c35.attachments.cover_letter && c35.attachments.conflict_interest);
    assert.equal(c35.consistency.ok, true);
  });
  const pid = c35.pending[0].id;

  const directClean = await req("POST", `/api/cases/PUB-2026-0035/pending/${pid}/cleanup`,
    { confirm: true, request_id: "e2e-clean-direct" });
  check("未经确认步骤直接清理被拒绝 CONFIRMATION_REQUIRED", () => {
    assert.equal(directClean.status, 409);
    assert.equal(directClean.json.error.code, "CONFIRMATION_REQUIRED");
  });
  const askClean = await req("POST", `/api/cases/PUB-2026-0035/pending/${pid}/cleanup`,
    { confirm: false, request_id: "e2e-clean-ask" });
  check("第一步仅请求确认，条目仍在", () => {
    assert.equal(askClean.status, 200);
    assert.equal(askClean.json.awaiting_confirmation, true);
    assert.equal(unwrap(askClean.json).pending.length, 1);
  });
  const doClean = await req("POST", `/api/cases/PUB-2026-0035/pending/${pid}/cleanup`,
    { confirm: true, request_id: "e2e-clean-ok" });
  check("用户确认后清理完成并留审计事件", () => {
    assert.equal(doClean.status, 200, doClean.text);
    c35 = unwrap(doClean.json);
    assert.equal(c35.pending.length, 0);
    assert.ok(c35.events.some((e) => e.kind === "pending.cleaned"));
  });

  // 综述材料此刻齐备 → 提交成功，清单与最终材料集合一致。
  const submitReview = await req("POST", "/api/cases/PUB-2026-0035/submit",
    { by: "林晓", request_id: "e2e-submit-review" });
  check("综述路径齐备后提交成功，manifest 与清单一致且不含待处理项", () => {
    assert.equal(submitReview.status, 200, submitReview.text);
    c35 = submitReview.json.case;
    assert.equal(c35.status, "submitted");
    const slots = c35.submission.manifest.materials.map((m) => m.slot_id);
    assert.deepEqual(slots, ["manuscript", "cover_letter", "conflict_interest"]);
    assert.deepEqual(c35.submission.manifest.declarations.sort(), ["decl_conflict", "decl_originality"]);
    assert.deepEqual(c35.submission.manifest.pending_excluded, []);
  });

  // ---- 全新研究案例：完整链路 + 清单/材料集合一致性 ----
  const created = await req("POST", "/api/cases", { source_id: "SRC-2026-0035", article_type: "research", by: "E2E", request_id: "e2e-create" });
  check("可从源对象新建受理单并快照标题", () => {
    assert.equal(created.status, 201, created.text);
    assert.equal(created.json.title, "面向城市交通的时空图神经网络预测研究");
    assert.equal(created.json.source.id, "SRC-2026-0035");
  });
  const cid = created.json.id;
  for (const [slot, name] of [
    ["manuscript", "full-manuscript.pdf"],
    ["cover_letter", "full-cover.pdf"],
    ["ethics_approval", "full-ethics.pdf"],
    ["conflict_interest", "full-coi.pdf"],
    ["author_contribution", "full-author.docx"],
    ["data_file", "full-data.zip"],
  ]) {
    await upload(cid, slot, name, `content-${slot}`, `e2e-full-${slot}`);
  }
  await req("POST", `/api/cases/${cid}/supplement`, { request_id: "e2e-full-sup" });
  for (const decl of ["decl_originality", "decl_ethics", "decl_conflict", "decl_author", "decl_data"]) {
    // 全新案例声明均为 open；直接确认即可（无早期确认，不会触发重开）。
    const r = await req("POST", `/api/cases/${cid}/declarations/${decl}/confirm`, { request_id: `e2e-full-cf-${decl}` });
    assert.equal(r.status, 200, `confirm ${decl}: ${r.text}`);
  }
  const list = await req("POST", `/api/cases/${cid}/request-list`, { request_id: "e2e-rlist" });
  check("完整研究案例生成的请求清单为 0 项且可提交", () => {
    assert.equal(list.status, 200);
    assert.equal(list.json.request_list.items.length, 0);
    const view = unwrap(list.json);
    assert.equal(view.checklist.submittable, true);
    assert.equal(view.consistency.ok, true);
  });
  const fullSubmit = await req("POST", `/api/cases/${cid}/submit`, { by: "林晓", request_id: "e2e-full-submit" });
  check("完整研究论文提交成功，清单已满足附件行与 manifest 完全一致", () => {
    assert.equal(fullSubmit.status, 200, fullSubmit.text);
    const view = fullSubmit.json.case;
    const manifestSlots = view.submission.manifest.materials.map((m) => m.slot_id);
    const checklistOK = view.checklist.items
      .filter((i) => i.kind === "attachment" && i.satisfied)
      .map((i) => i.id);
    assert.deepEqual(checklistOK, manifestSlots);
    assert.equal(manifestSlots.length, 6);
    assert.equal(view.submission.manifest.declarations.length, 5);
  });

  // ---- 源对象删除：出版物环节看到的必须是保存结果 ----
  const delSrc = await req("DELETE", "/api/sources/SRC-2026-0035");
  check("删除源对象返回 200 并关联受理单", () => {
    assert.equal(delSrc.status, 200, delSrc.text);
    assert.ok(delSrc.json.linked_cases.includes(cid));
    assert.ok(delSrc.json.linked_cases.includes("PUB-2026-0035"));
  });
  const afterDel = unwrap((await req("GET", `/api/cases/${cid}`)).json);
  check("源删除后出版物环节仍展示已保存的提交结果", () => {
    assert.equal(afterDel.source_deleted, true);
    assert.equal(afterDel.source.deleted, true);
    assert.equal(afterDel.status, "submitted");
    assert.ok(afterDel.submission.id.startsWith("SUB-"));
    assert.equal(afterDel.submission.manifest.materials.length, 6);
    assert.equal(afterDel.title, "面向城市交通的时空图神经网络预测研究");
  });

  // ---- 过期版本回调：只能丢弃或留痕 ----
  const stale = await req("POST", "/api/cases/PUB-2026-0036/declarations/decl_originality/confirm",
    { base_rev: 999, request_id: "e2e-stale" }, { "X-Request-Id": "e2e-stale" });
  check("基于过期 revision 的回调返回 409 并标记 discarded-logged", () => {
    assert.equal(stale.status, 409);
    assert.equal(stale.headers.get("x-stale-callback"), "discarded-logged");
    assert.equal(stale.json.error.code, "STALE_REVISION");
  });
  const c36 = unwrap((await req("GET", "/api/cases/PUB-2026-0036")).json);
  check("过期回调未应用，且服务端 stale_log 留痕", () => {
    assert.equal(c36.declarations.decl_originality.state, "open");
    assert.ok(c36.stale_log.some((e) => e.kind === "stale_revision" && e.request_id === "e2e-stale"));
  });

  // ---- 并发请求隔离输出 ----
  const n = 16;
  const results = await Promise.all(Array.from({ length: n }, (_, i) =>
    upload("PUB-2026-0036", "manuscript", `conc-${String(i).padStart(2, "0")}.pdf`, `c${i}`, `e2e-conc-${i}`)));
  check("16 个并发上传全部成功且请求 ID 隔离回显", () => {
    assert.equal(results.length, n);
    assert.ok(results.every((r) => r && r.case));
  });
  const c36Final = unwrap((await req("GET", "/api/cases/PUB-2026-0036")).json);
  check("并发串行化后版本总数恰好为 16（无丢失/无交错）", () => {
    const c36b = c36Final;
    assert.equal(c36b.attachments.manuscript.versions.length, n);
    assert.equal(c36b.attachments.manuscript.current_version, n);
  });
  const trace = (await req("GET", `/api/debug/requests?limit=200`)).json.requests;
  check("每个并发请求都有独立的隔离日志记录", () => {
    const byId = new Map(trace.map((r) => [r.id, r]));
    for (let i = 0; i < n; i++) {
      const rec = byId.get(`e2e-conc-${i}`);
      assert.ok(rec, `trace missing e2e-conc-${i}`);
      assert.equal(rec.status, 200);
      assert.ok(rec.lines.length >= 2, "per-request lines isolated");
      assert.ok(rec.lines.some((l) => l.includes("/attachments")));
    }
  });

  console.log(`\n${passed} checks passed, ${failures.length} failed`);
  if (failures.length) {
    process.exitCode = 1;
  }
}

main().catch((err) => {
  console.error("E2E crashed:", err);
  process.exit(1);
});
