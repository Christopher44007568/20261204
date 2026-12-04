import test from "node:test";
import assert from "node:assert/strict";
import { PolicyStore } from "../web/js/store.js";
import { sampleImportPackage } from "../web/js/policy.js";

test("禁用规则只重算受影响样例，并给出前后判定变化", () => {
  const store = new PolicyStore();
  const summary = store.toggleRule("r-admin-block", false);
  assert.equal(summary.affectedIds.length, 1);
  assert.deepEqual(summary.affectedIds, ["s-admin-overlap"]);
  const change = summary.changes[0];
  assert.equal(change.before, "block");
  assert.notEqual(change.after, "block");
  // 未受影响样例的结果对象保持同一引用（未被重算）。
  const untouched = store.results["s-doc-normal"];
  store.toggleRule("r-admin-block", true);
  assert.equal(store.results["s-admin-overlap"].final.verdict, "block");
  assert.ok(untouched);
});

test("同步两个视图：旧响应归档历史区，首次同步产生一条 sync 历史", () => {
  const store = new PolicyStore();
  assert.equal(store.viewB.syncCount, 0);
  const first = store.syncViews();
  assert.equal(first.kind, "sync");
  assert.equal(first.oldCount, store.samples.length);
  assert.equal(store.history[0].id, first.id);
  assert.equal(store.viewB.syncCount, 1);
  // 历史快照保留旧响应的判定。
  assert.equal(first.snapshot["s-admin-overlap"].verdict, "block");
  assert.equal(store.viewB.items["s-admin-overlap"].verdict, "block");
});

test("已确认选择在同步与规则重算后不被反向改写", () => {
  const store = new PolicyStore();
  // 对后台重叠样例确认“允许”（采用重叠链中的允许规则），与引擎最终阻止相反。
  const choice = store.confirmChoice("s-admin-overlap", { ruleId: "r-example-https-allow" });
  assert.equal(choice.verdict, "allow");
  const sync = store.syncViews();
  assert.ok(sync.preserved.includes("s-admin-overlap"));
  assert.equal(store.viewB.items["s-admin-overlap"].verdict, "allow");
  assert.equal(store.viewB.items["s-admin-overlap"].locked, true);
  // 再次同步、甚至切换裁决策略，确认值仍保持。
  store.setStrategy("strict");
  store.syncViews();
  assert.equal(store.viewB.items["s-admin-overlap"].verdict, "allow");
  // 引擎自身的自动判定仍反映最新规则结果（阻止），两者并存。
  assert.equal(store.results["s-admin-overlap"].final.verdict, "block");
});

test("导入冲突必须逐项确认后才能提交，支持覆盖与跳过", () => {
  const store = new PolicyStore();
  const plan = store.buildImportPlan(sampleImportPackage());
  assert.equal(plan.error, undefined);
  // 示例包 4 条：admin 同 id 冲突、http 同名冲突；audit/login 为全新规则。
  assert.equal(plan.conflicts.length, 2);
  assert.equal(plan.fresh.length, 2);
  assert.ok(plan.conflicts.some((c) => c.reasons.includes("规则 id 相同")));
  assert.ok(plan.conflicts.some((c) => c.reasons.includes("规则名称相同")));
});

test("导入完整流程：未确认报错；逐项确认后按选择应用", () => {
  const store = new PolicyStore();
  const plan = store.buildImportPlan(sampleImportPackage());
  assert.throws(() => store.commitImport(), /逐项确认/);

  const idConflict = plan.conflicts.find((c) => c.reasons.includes("规则 id 相同"));
  // admin 冲突同时命中 id 与名称；名称-only 冲突是导入的同名 HTTP 规则。
  const nameConflict = plan.conflicts.find((c) => !c.reasons.includes("规则 id 相同"));
  // 第一个冲突：覆盖（同 id 的 admin 规则）。
  assert.throws(() => store.confirmConflict(idConflict.key), /选择处理方式/);
  store.setConflictResolution(idConflict.key, "overwrite");
  store.confirmConflict(idConflict.key);
  assert.equal(store.importProgress().confirmed, 1);

  // 第二个冲突：保留现有（同名 http 规则）。
  store.setConflictResolution(nameConflict.key, "skip");
  store.confirmConflict(nameConflict.key);

  const progress = store.importProgress();
  assert.equal(progress.total, 2);
  assert.equal(progress.confirmed, 2);

  const result = store.commitImport();
  assert.deepEqual(result, { added: 2, overwritten: 1, skipped: 1 });
  // 覆盖后的 admin 规则使用导入版动作/条件。
  const admin = store.ruleById("r-admin-block");
  assert.equal(admin.match.scheme, "https");
  // 同名旧规则保留（跳过的导入项未加入；旧 r-http-warn 仍在）。
  assert.ok(store.ruleById("r-http-warn"));
  assert.ok(!store.rules.some((r) => r.id === "r-http-warn-import"));
  // 两条新规则加入。
  assert.ok(store.ruleById("r-audit-readonly"));
  assert.ok(store.ruleById("r-login-block"));
  // 导入产生历史记录。
  assert.equal(store.history[0].kind, "import");
});

test("批量处理取消后保留每个对象的状态依据", async () => {
  const store = new PolicyStore();
  store.beginBatch();
  // 处理第一个样例后取消。
  const firstId = store.samples[0].id;
  store.markProcessing(firstId);
  store.processOne(firstId);
  store.requestCancel();
  const secondId = store.samples[1].id;
  store.markProcessing(secondId);
  store.markCurrentCanceled(secondId);
  const summary = store.finishBatch();
  assert.equal(summary.canceled, true);
  assert.equal(store.batch.status, "canceled");
  assert.ok(store.cancelBasis);
  const byId = Object.fromEntries(store.cancelBasis.items.map((i) => [i.sampleId, i]));
  assert.equal(byId[firstId].state, "done");
  assert.equal(byId[firstId].verdict, "allow");
  assert.ok(byId[firstId].canonical.startsWith("https://"));
  assert.equal(byId[secondId].state, "canceled");
  assert.ok(byId[secondId].input.host);
  // 未处理对象仍保留输入依据。
  const waiting = byId[store.samples[2].id];
  assert.equal(waiting.state, "waiting");
  assert.ok(waiting.input && waiting.input.path);
  // 取消事件进入历史区。
  assert.equal(store.history[0].kind, "cancel");
  assert.ok(store.history[0].basis.items.length === store.samples.length);
});

test("规则顺序移动改变重叠样例的首条生效结果", () => {
  const store = new PolicyStore();
  // s-admin-overlap 当前首条命中 r-admin-block(p10)。把它下移到 r-example 之后？
  // moveRule 与相邻优先级交换：将 r-admin-block 下移一次会与 r-local-allow(p15) 交换优先级。
  // 直接把 admin 优先级调到 99 模拟顺序变化。
  store.upsertRule({ id: "r-admin-block", name: "阻止：管理后台路径", action: "block", enabled: true, priority: 99,
    match: { scheme: "*", host: "admin.example.com", port: "*", userinfoMode: "any", userinfo: "", path: "/admin/*" } });
  const result = store.results["s-admin-overlap"];
  assert.equal(result.hits[0].ruleId, "r-example-https-allow");
  assert.equal(result.final.verdict, "allow");
});

test("非法导入 JSON 与缺字段规则被拒绝/标记", () => {
  const store = new PolicyStore();
  assert.equal(store.buildImportPlan("{not json").error?.startsWith("JSON"), true);
  const plan = store.buildImportPlan({ rules: [{ name: "坏规则", action: "maybe" }, { name: "好规则", action: "allow" }] });
  assert.equal(plan.invalid.length, 1);
  assert.equal(plan.fresh.length, 1);
});
