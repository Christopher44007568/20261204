import test from "node:test";
import assert from "node:assert/strict";

import {
  createState,
  switchType,
  withdrawSwitch,
  confirmSwitch,
  setField,
  setStep,
  addHistoryNote,
  buildPayload,
  restoreFromRecovery,
  hydrateRecord,
  isReadOnlyRecord,
  objectKey,
} from "../web/js/state.js";

function fixtureConfig() {
  const commonFields = [
    { key: "title", label: "标题", required: true },
    { key: "applicant", label: "申请人", required: true },
    { key: "changeObject", label: "变更对象", required: true },
    { key: "reason", label: "原因", required: true },
  ];
  const mk = (type, keys, stepKeys) => ({
    type,
    name: type,
    fieldKeys: () => new Set(keys),
    steps: stepKeys.map((key) => ({ key, label: key })),
  });
  return {
    commonFields,
    types: [
      mk("design", ["drawingNo", "evDrawing"], ["designReview"]),
      mk("process", ["newRoute", "evTrial"], ["processVerify"]),
      mk("material", ["oldMaterial", "evCompare"], ["sampleConfirm"]),
    ],
  };
}

function fillDesign(state) {
  setField(state, "title", "结构优化");
  setField(state, "applicant", "张三");
  setField(state, "changeObject", "P-1001");
  setField(state, "reason", "降本");
  setField(state, "drawingNo", "DWG-1");
  setField(state, "evDrawing", "图纸已上传");
  setStep(state, "designReview", "done");
}

test("三次切换后提交载荷只包含当前路径字段", () => {
  const state = createState(fixtureConfig());
  fillDesign(state);

  switchType(state, "process");
  setField(state, "newRoute", "新工艺");
  setField(state, "evTrial", "试产记录");

  switchType(state, "material");
  setField(state, "oldMaterial", "M-OLD");

  // 第三次切回 design：设计字段从恢复区自动还原，但提交仍只含 design 路径。
  switchType(state, "design");
  const payload = buildPayload(state);

  assert.equal(payload.changeType, "design");
  assert.ok(payload.fields.title, "兼容字段保留");
  assert.equal(payload.fields.drawingNo, "DWG-1", "切回后恢复区字段还原");
  assert.equal(payload.fields.evDrawing, "图纸已上传");
  assert.ok(!("newRoute" in payload.fields), "process 字段不得进入提交");
  assert.ok(!("evTrial" in payload.fields), "process 证据不得进入提交");
  assert.ok(!("oldMaterial" in payload.fields), "material 字段不得进入提交");
  assert.deepEqual(Object.keys(payload.steps), ["designReview"]);
});

test("不兼容字段进入可恢复区且不参与提交", () => {
  const state = createState(fixtureConfig());
  fillDesign(state);
  switchType(state, "process");

  assert.deepEqual((state.recovery.design || []).map((entry) => entry.key).sort(),
    ["drawingNo", "evDrawing"]);
  const payload = buildPayload(state);
  assert.ok(!("drawingNo" in payload.fields));

  assert.equal(restoreFromRecovery(state, "design", "drawingNo"), false,
    "drawingNo 与 process 不兼容，手动还原被拒绝");
  assert.ok((state.recovery.design || []).some((entry) => entry.key === "drawingNo"),
    "被拒绝的恢复条目仍然保留，无数据丢失");
  // drawingNo 不属于 process，即使保留在恢复区也不能进入当前提交。
  assert.ok(!("drawingNo" in buildPayload(state).fields));
});

test("撤回类型切换恢复原步骤状态", () => {
  const state = createState(fixtureConfig());
  fillDesign(state);
  switchType(state, "process");
  assert.equal(state.changeType, "process");
  assert.equal(state.steps.designReview, undefined);
  assert.equal(state.steps.processVerify, "pending");

  assert.ok(withdrawSwitch(state));
  assert.equal(state.changeType, "design");
  assert.equal(state.steps.designReview, "done", "撤回后原步骤状态恢复");
  assert.equal(state.steps.processVerify, undefined);
  assert.equal(state.active.drawingNo, "DWG-1");
  assert.equal(state.pendingSwitch, null);
});

test("确认切换或编辑后不可再撤回", () => {
  const state = createState(fixtureConfig());
  fillDesign(state);
  switchType(state, "process");
  confirmSwitch(state);
  assert.equal(withdrawSwitch(state), false);

  switchType(state, "material");
  setField(state, "oldMaterial", "M-1");
  assert.equal(withdrawSwitch(state), false, "新路径已有编辑，撤回失效");
});

test("共享字段变化显示来源", () => {
  const state = createState(fixtureConfig());
  fillDesign(state);
  switchType(state, "process");
  setField(state, "title", "工艺优化", "李四");

  const source = state.provenance.title;
  assert.equal(source.value, "工艺优化");
  assert.equal(source.sourceType, "process");
  assert.equal(source.author, "李四");
  assert.equal(state.active.title, "工艺优化", "兼容字段原值被同路径编辑覆盖");
});

test("提交失败时当前路径与历史备注均保留", () => {
  const state = createState(fixtureConfig());
  fillDesign(state);
  switchType(state, "process");
  setField(state, "newRoute", "新工艺路线");
  addHistoryNote(state, "首次提交，等待重试");
  addHistoryNote(state, "上游 503，保留备注重试");

  // 模拟请求失败：状态机不丢任何内存数据，重试沿用同一载荷。
  const retryPayload = buildPayload(state);
  assert.equal(retryPayload.fields.newRoute, "新工艺路线");
  assert.equal(retryPayload.historyNotes.length, 2);
  assert.ok(!("drawingNo" in retryPayload.fields));
});

test("切换变更对象后旧记录只读且操作不中断", () => {
  const state = createState(fixtureConfig());
  fillDesign(state);
  const oldRecord = {
    id: "ecr-1", version: 1, changeType: "design",
    objectKey: "design::P-1001", fields: { ...state.active },
    steps: { ...state.steps }, historyNotes: [],
  };

  setField(state, "changeObject", "P-2002");
  assert.equal(objectKey(state), "design::P-2002");
  assert.equal(isReadOnlyRecord(state, oldRecord), true);
  assert.equal(hydrateRecord(state, oldRecord), false, "只读记录不能载入编辑");
  assert.equal(state.active.changeObject, "P-2002", "当前草稿不受影响，操作不中断");

  const sameObject = { ...oldRecord, objectKey: objectKey(state) };
  assert.equal(isReadOnlyRecord(state, sameObject), false);
  assert.equal(hydrateRecord(state, sameObject), true);
  assert.equal(state.editContext.recordId, "ecr-1");
  assert.equal(state.editContext.baseVersion, 1);
});

test("恢复区按字段保留最新值，切回后还原最新内容", () => {
  const state = createState(fixtureConfig());
  fillDesign(state);
  switchType(state, "process");
  switchType(state, "design");
  assert.equal(state.active.drawingNo, "DWG-1");

  setField(state, "drawingNo", "DWG-1-REV2");
  switchType(state, "process");
  const entry = state.recovery.design.find((item) => item.key === "drawingNo");
  assert.equal(entry.value, "DWG-1-REV2", "再次切走时恢复区更新为最新值");

  switchType(state, "design");
  assert.equal(state.active.drawingNo, "DWG-1-REV2");
  assert.equal((state.recovery.design || []).length, 0);
});
