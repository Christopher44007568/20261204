import { test } from "node:test";
import assert from "node:assert/strict";
import {
  CHECKS, initialConfirmations, applyFieldChanges, diffFields,
  mergeDrafts, applyResolutions, canPublish, withdrawDataset,
} from "../web/rules.js";

const baseDraft = {
  source: "国家气象观测站",
  license: "CC-BY-4.0",
  sensitivity: "internal",
  version: 3,
  citations: ["doi:10.1000/meteo-2020"],
};

function allConfirmed() {
  const c = initialConfirmations();
  for (const k of Object.keys(c)) c[k] = { status: "confirmed", confirmedAt: "t0" };
  return c;
}

test("五项检查独立跟踪五个字段", () => {
  assert.equal(CHECKS.length, 5);
  const deps = CHECKS.map((c) => c.dependsOn).flat().sort();
  assert.deepEqual(deps, ["citations", "license", "sensitivity", "source", "version"]);
});

test("来源变化只让来源检查失效，其他确认保留", () => {
  const { confirmations, invalidated, kept } = applyFieldChanges(allConfirmed(), ["source"]);
  assert.deepEqual(invalidated, ["source-check"]);
  assert.equal(confirmations["source-check"].status, "invalidated");
  assert.equal(confirmations["license-check"].status, "confirmed");
  assert.equal(confirmations["sensitivity-check"].status, "confirmed");
  assert.equal(confirmations["version-check"].status, "confirmed");
  assert.equal(confirmations["citation-check"].status, "confirmed");
  assert.equal(kept.length, 4);
});

test("许可与敏感级别同时变化只影响对应两项检查", () => {
  const { confirmations, invalidated, kept } = applyFieldChanges(allConfirmed(), ["license", "sensitivity"]);
  assert.deepEqual(invalidated.sort(), ["license-check", "sensitivity-check"]);
  assert.equal(confirmations["source-check"].status, "confirmed");
  assert.equal(confirmations["version-check"].status, "confirmed");
  assert.equal(kept.length, 3);
});

test("diffFields 识别变化字段", () => {
  const draft = { ...baseDraft, version: 4, license: "MIT" };
  assert.deepEqual(diffFields(baseDraft, draft).sort(), ["license", "version"]);
});

test("两个标签页同时更新版本形成可解释的字段级冲突", () => {
  const mine = { ...baseDraft, version: 4 };
  const theirs = { ...baseDraft, version: 5 };
  const { conflicts } = mergeDrafts(baseDraft, mine, theirs);
  assert.equal(conflicts.length, 1);
  const c = conflicts[0];
  assert.equal(c.field, "version");
  assert.equal(c.base, 3);
  assert.equal(c.mine, 4);
  assert.equal(c.theirs, 5);
  assert.match(c.explanation, /两个标签页同时修改了「版本」/);
});

test("不同字段的并发修改自动合并，不产生冲突", () => {
  const mine = { ...baseDraft, version: 4 };
  const theirs = { ...baseDraft, license: "MIT" };
  const { merged, conflicts } = mergeDrafts(baseDraft, mine, theirs);
  assert.equal(conflicts.length, 0);
  assert.equal(merged.version, 4);
  assert.equal(merged.license, "MIT");
});

test("冲突必须逐字段选定后才能应用", () => {
  const mine = { ...baseDraft, version: 4 };
  const theirs = { ...baseDraft, version: 5 };
  const { merged, conflicts } = mergeDrafts(baseDraft, mine, theirs);
  assert.throws(() => applyResolutions(merged, conflicts, {}), /尚未选定/);
  const final = applyResolutions(merged, conflicts, { version: "mine" });
  assert.equal(final.version, 4);
  const final2 = applyResolutions(merged, conflicts, { version: "theirs" });
  assert.equal(final2.version, 5);
});

test("发布门禁：未解决冲突、未确认检查、已撤回均阻塞", () => {
  const confirmed = allConfirmed();
  assert.equal(canPublish(confirmed, [], "published").ok, true);
  assert.equal(canPublish(confirmed, [{ field: "version" }], "published").ok, false);
  assert.equal(canPublish(initialConfirmations(), [], "published").ok, false);
  assert.equal(canPublish(confirmed, [], "withdrawn").ok, false);
});

test("撤回发布保留历史包与引用记录", () => {
  const ds = {
    status: "published",
    history: [{ version: 1, packageUri: "pkg://ds-001/v1" }],
    citations: ["doi:10.1000/meteo-2020"],
  };
  const after = withdrawDataset(ds);
  assert.equal(after.status, "withdrawn");
  assert.equal(after.history.length, 1);
  assert.deepEqual(after.citations, ds.citations);
  assert.throws(() => withdrawDataset({ history: [] }), /无需撤回/);
});

test("版本检查规则：必须大于已发布最大版本", () => {
  const check = CHECKS.find((c) => c.id === "version-check");
  assert.equal(check.run({ version: 2 }, { maxPublishedVersion: 2 }).ok, false);
  assert.equal(check.run({ version: 3 }, { maxPublishedVersion: 2 }).ok, true);
});
