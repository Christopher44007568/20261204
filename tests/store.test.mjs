import { test, beforeEach } from "node:test";
import assert from "node:assert/strict";

// 浏览器存储的内存模拟，用于在 Node 中验证会话生命周期。
function memStorage() {
  const m = new Map();
  return {
    getItem: (k) => (m.has(k) ? m.get(k) : null),
    setItem: (k, v) => m.set(k, String(v)),
    removeItem: (k) => m.delete(k),
  };
}

beforeEach(() => {
  globalThis.localStorage = memStorage();
  globalThis.sessionStorage = memStorage();
});

const { loadShared, beginRound, loadRound, destroyRound, saveRound } = await import("../web/store.js");

test("共享存储由样例数据初始化", () => {
  const shared = loadShared();
  assert.ok(shared.datasets["ds-001"]);
  assert.equal(shared.datasets["ds-001"].revision, 1);
  assert.equal(shared.datasets["ds-001"].history.length, 2);
});

test("每轮进入生成专属状态，关闭即销毁，重进是新轮次", () => {
  const r1 = beginRound("ds-001");
  r1.confirmations = { "source-check": { status: "confirmed" } };
  saveRound(r1);
  assert.equal(loadRound().roundId, r1.roundId);
  assert.equal(loadRound().confirmations["source-check"].status, "confirmed");

  destroyRound(); // 关闭界面：专属状态销毁
  assert.equal(loadRound(), null);

  const r2 = beginRound("ds-001"); // 重新进入：新一轮，确认进度不残留
  assert.notEqual(r2.roundId, r1.roundId);
  assert.equal(r2.confirmations, null);
});

test("轮次记录基线修订用于冲突检测", () => {
  const shared = loadShared();
  shared.datasets["ds-001"].revision = 7;
  const { saveShared } = { saveShared: (s) => localStorage.setItem("release-check:shared", JSON.stringify(s)) };
  saveShared(shared);
  const round = beginRound("ds-001");
  assert.equal(round.baseRevision, 7);
});
