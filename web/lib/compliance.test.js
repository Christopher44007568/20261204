const test = require("node:test");
const assert = require("node:assert/strict");
const C = require("./compliance");

function item(overrides) {
  return {
    id: "X1",
    phase: "demand",
    title: "控制项",
    required: true,
    visible: true,
    requiresExplain: false,
    answer: undefined,
    ...overrides,
  };
}

test("diffRequiredIds 识别金额变化后新增的必填项", () => {
  const added = C.diffRequiredIds(["D01", "C01"], ["D01", "C01", "C05", "D05"]);
  assert.deepEqual(added, ["C05", "D05"]);
});

test("导航摘要包含折叠环节中的新必填项", () => {
  const items = [
    item({ id: "D01", phase: "demand" }),
    item({ id: "C05", phase: "contract", requiresExplain: true }),
  ];
  const summary = C.buildNavSummary(items, ["D01"]);
  assert.equal(summary.length, 2);
  const contractEntry = summary.find((entry) => entry.id === "C05");
  assert.equal(contractEntry.viewed, false);
  assert.equal(contractEntry.missingExplain, true);
});

test("金额升级产生的新必填项即使未查看也出现在导航摘要", () => {
  const previousRequired = ["D01", "C01", "C02", "A01", "A03"];
  const currentRequired = [
    "D01", "D03", "D04", "D05", "D06",
    "C01", "C02", "C03", "C05", "C06",
    "A01", "A03", "A04", "A05",
  ];
  const newIds = C.diffRequiredIds(previousRequired, currentRequired);
  const items = currentRequired.map((id, index) => item({
    id,
    phase: index < 5 ? "demand" : index < 10 ? "contract" : "accept",
  }));
  const summary = C.buildNavSummary(items, previousRequired);
  const summaryIds = summary.map((entry) => entry.id);
  for (const id of newIds) {
    assert.ok(summaryIds.includes(id), `新必填项 ${id} 必须出现在导航摘要`);
    const entry = summary.find((candidate) => candidate.id === id);
    assert.equal(entry.viewed, false, `新必填项 ${id} 初始应为未查看`);
  }
});

test("批量跳转优先命中未查看必填项并要求展开折叠环节", () => {
  const items = [
    item({ id: "D01", phase: "demand" }),
    item({ id: "C05", phase: "contract" }),
  ];
  const target = C.nextJumpTarget(items, ["D01"], ["contract"]);
  assert.deepEqual(target, { id: "C05", phase: "contract", expandPhase: "contract" });

  // 全部查看后，批量跳转没有可跳过的目标，无法绕开新必填项。
  assert.equal(C.nextJumpTarget(items, ["D01", "C05"], []), null);
});

test("未查看或缺少附加说明时不能提交，隐藏项不参与校验", () => {
  const items = [
    item({ id: "D01", answer: { value: "yes" } }),
    item({ id: "C05", requiresExplain: true, answer: { value: "yes", explain: "" } }),
    item({ id: "A05", visible: false, required: true, answer: undefined }),
  ];
  const result = C.validateSubmission(items, ["D01", "C05", "A05"]);
  assert.equal(result.allowed, false);
  assert.deepEqual(result.missingExplain, ["C05"]);
  assert.ok(!result.unviewed.includes("A05"));

  const complete = C.validateSubmission(
    [
      item({ id: "D01", answer: { value: "yes" } }),
      item({ id: "C05", requiresExplain: true, answer: { value: "yes", explain: "法务意见已附" } }),
    ],
    ["D01", "C05"],
  );
  assert.equal(complete.allowed, true);
});

test("批量操作只处理可见且未填写的合规项，兼容答案保留", () => {
  const items = [
    item({ id: "D01", answer: { value: "kept", explain: "历史兼容说明" } }),
    item({ id: "D03", requiresExplain: true }),
    item({ id: "X9", visible: false, required: true }),
  ];
  const result = C.batchFillVisible(items, {
    D01: { value: "kept", explain: "历史兼容说明" },
  });
  assert.deepEqual(result.processed, ["D03"]);
  assert.equal(result.updated.D03.explain.length > 0, true);
  assert.deepEqual(result.skipped.map((entry) => entry.id), ["D01", "X9"]);
  // 已填写的兼容说明不在批量更新结果中，调用方合并后自然保留。
  assert.equal(result.updated.D01, undefined);
});

test("合同过滤只隐藏可见行，不改动原始数据", () => {
  const lines = [
    { id: "L1", status: "synced" },
    { id: "L2", status: "pending_review" },
  ];
  const view = C.filterContractLines(lines, ["synced"]);
  assert.equal(view.visible.length, 1);
  assert.equal(view.hiddenCount, 1);
  assert.equal(lines.length, 2);
});

test("回退后同步统计不把待审草稿计作已同步", () => {
  const stats = C.summarizeContractStats([
    { status: "synced" },
    { status: "pending_review" },
    { status: "draft" },
    { status: "rejected" },
  ]);
  assert.deepEqual(stats, { total: 4, synced: 1, pendingReview: 1, draft: 1, rejected: 1 });
});
