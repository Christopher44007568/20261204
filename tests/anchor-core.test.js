const test = require("node:test");
const assert = require("node:assert/strict");
const core = require("../internal/webassets/web/app/anchor-core.js");

const PAGE_TEXT =
  "本系统采用模块化设计，每个模块只负责单一职责，模块之间通过稳定的接口通信。清晰的边界让团队可以独立演进而不互相阻塞。";

test("上下文完整匹配优先于纯引文匹配", () => {
  const quote = "每个模块只负责单一职责";
  const prefix = "本系统采用模块化设计，";
  const suffix = "，模块之间通过稳定的接口通信。";
  const result = core.locateWithContext(PAGE_TEXT, quote, prefix, suffix);
  assert.ok(result);
  assert.equal(result.strategy, "prefix-suffix");
  assert.equal(PAGE_TEXT.slice(result.start, result.end), quote);
});

test("结构改变后仅靠前缀也能重新定位", () => {
  const quote = "每个模块只负责单一职责";
  const result = core.locateWithContext(PAGE_TEXT, quote, "本系统采用模块化设计，", "");
  assert.ok(result);
  assert.equal(result.strategy, "prefix");
  assert.equal(PAGE_TEXT.slice(result.start, result.end), quote);
});

test("引文消失时返回 null，用于标记失效但保留摘录", () => {
  const result = core.locateWithContext(PAGE_TEXT, "完全不存在的旧版本文本", "旧前缀", "旧后缀");
  assert.equal(result, null);
  assert.equal(core.isRelocatable(PAGE_TEXT, {
    text: "完全不存在的旧版本文本",
    locator: { prefix: "旧前缀", suffix: "旧后缀" },
  }), false);
});

test("可重新定位判定在改版文本上成立", () => {
  const excerpt = {
    text: "每个模块只负责单一职责",
    locator: { prefix: "本系统采用模块化设计，", suffix: "，模块之间" },
  };
  assert.equal(core.isRelocatable(PAGE_TEXT, excerpt), true);
});

test("同名页面的锚点键包含来源身份，不会混用", () => {
  const alpha = { id: "ex-1", sourceId: "handbook/alpha" };
  const beta = { id: "ex-1", sourceId: "handbook/beta" };
  assert.notEqual(core.anchorKey(alpha), core.anchorKey(beta));
  const excerpts = [
    { id: "a1", sourceId: "handbook/alpha", text: "alpha 内容" },
    { id: "b1", sourceId: "handbook/beta", text: "beta 内容" },
  ];
  assert.deepEqual(core.filterBySource(excerpts, "handbook/beta").map((e) => e.id), ["b1"]);
});

test("纯文本导出剥离脚本与标签并转义尖括号", () => {
  const lines = core.excerptToPlainLines({
    status: "active",
    sourceTitle: "产品手册",
    titlePath: "产品手册 > 概览",
    sourceId: "handbook/alpha",
    sourcePath: "/sources/handbook/alpha/index.html",
    text: "安全文本<script>alert(1)</script><b>加粗</b> <裸>",
    note: "",
  }, 0).join("\n");
  assert.ok(!/script/i.test(lines));
  assert.ok(!lines.includes("<"));
  assert.ok(!lines.includes(">"));
  assert.ok(lines.includes("安全文本"));
  assert.ok(lines.includes("加粗"));
});

test("上下文裁剪保留靠近引文的尾部", () => {
  const longPrefix = "x".repeat(80) + "紧贴引文";
  const clipped = core.clipContext(longPrefix);
  assert.equal(clipped.length, core.CONTEXT_LIMIT);
  assert.ok(clipped.endsWith("紧贴引文"));
});
