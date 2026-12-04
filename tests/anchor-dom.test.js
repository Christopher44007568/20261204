const test = require("node:test");
const assert = require("node:assert/strict");
const { makeDocument, addSection } = require("./fake-dom.js");

const core = require("../internal/webassets/web/app/anchor-core.js");
const dom = require("../internal/webassets/web/app/anchor-dom.js");

function buildV1Doc() {
  const doc = makeDocument();
  addSection(doc, "第一章 概览", [
    "本系统采用模块化设计，每个模块只负责单一职责，模块之间通过稳定的接口通信。",
    "安装过程分为环境检查、依赖获取和配置初始化三个步骤。",
  ]);
  addSection(doc, "第二章 安全约定", [
    "所有外部输入都必须经过校验与转义后才能进入持久层。",
  ]);
  return doc;
}

function firstParagraphTextNode(doc) {
  return doc.body.childNodes[0].childNodes[1].childNodes[0];
}

test("XPath 生成与解析可往返", () => {
  const doc = buildV1Doc();
  const textNode = firstParagraphTextNode(doc);
  const path = dom.getNodePath(textNode);
  assert.match(path, /\/html\/body\/section\[1\]\/p\[1\]\/text\(\)\[1\]/);
  assert.equal(dom.resolveNode(doc, path), textNode);
});

test("序列化选区得到引文、上下文与 XPath", () => {
  const doc = buildV1Doc();
  const textNode = firstParagraphTextNode(doc);
  const range = doc.createRange();
  const full = textNode.textContent;
  const start = full.indexOf("每个模块");
  range.setStart(textNode, start);
  range.setEnd(textNode, start + "每个模块只负责单一职责".length);

  const locator = dom.serializeRange(doc, range);
  assert.equal(locator.quote, "每个模块只负责单一职责");
  assert.ok(locator.prefix.includes("本系统采用模块化设计"));
  assert.ok(locator.suffix.startsWith("，模块之间"));
  assert.match(locator.startXPath, /text\(\)\[1\]/);

  const restored = dom.resolveByXPath(doc, locator);
  assert.ok(restored);
  assert.equal(restored.toString(), "每个模块只负责单一职责");
});

test("标题路径沿 h2/h1 结构生成", () => {
  const doc = buildV1Doc();
  const textNode = firstParagraphTextNode(doc);
  const titlePath = dom.buildTitlePath(doc, textNode);
  assert.equal(titlePath, "产品手册 > 第一章 概览");
});

test("XPath 失效后按上下文在改版文档中重新定位", () => {
  const v1 = buildV1Doc();
  const textNode = firstParagraphTextNode(v1);
  const range = v1.createRange();
  const start = textNode.textContent.indexOf("每个模块");
  range.setStart(textNode, start);
  range.setEnd(textNode, start + "每个模块只负责单一职责".length);
  const locator = dom.serializeRange(v1, range);

  // 模拟 v2：标签由 section/p 改为 div，XPath 已不适用，但文本与上下文保留。
  const v2 = makeDocument();
  const wrapper = v2.createElement("div");
  const para = v2.createElement("div");
  para.appendChild(new (require("./fake-dom.js").FakeText)(
    "本系统采用模块化设计，每个模块只负责单一职责，模块之间通过稳定的接口通信。", v2));
  wrapper.appendChild(para);
  v2.body.appendChild(wrapper);

  const excerpt = {
    id: "ex-1",
    text: "每个模块只负责单一职责",
    locator,
  };
  const result = dom.relocate(v2, excerpt);
  assert.ok(result, "上下文重定位应当成功");
  assert.notEqual(result.strategy, "xpath");
  assert.equal(result.range.toString(), "每个模块只负责单一职责");
});

test("引文在 v3 中消失时 relocate 返回 null，用于标记失效且保留摘录", () => {
  const v1 = buildV1Doc();
  const textNode = firstParagraphTextNode(v1);
  const range = v1.createRange();
  const start = textNode.textContent.indexOf("每个模块");
  range.setStart(textNode, start);
  range.setEnd(textNode, start + "每个模块只负责单一职责".length);
  const locator = dom.serializeRange(v1, range);

  const v3 = makeDocument();
  addSection(v3, "概览", [
    "新版平台改为服务网格架构，控制面与数据面分离。",
  ]);
  const result = dom.relocate(v3, {
    id: "ex-1",
    text: "每个模块只负责单一职责",
    locator,
  });
  assert.equal(result, null);
  // 摘录对象本身不被删除，仅状态由上层改为 stale。
  assert.equal(core.isRelocatable(
    v3.body.childNodes.map ? "新版平台改为服务网格架构，控制面与数据面分离。" : "",
    { text: "每个模块只负责单一职责", locator }
  ), false);
});

test("高亮包裹可重复调用且不嵌套", () => {
  const doc = buildV1Doc();
  const textNode = firstParagraphTextNode(doc);
  const range = doc.createRange();
  range.setStart(textNode, 0);
  range.setEnd(textNode, 4);
  const mark = dom.highlightRange(doc, range, "ex-9");
  assert.ok(mark);
  assert.equal(mark.dataset.excerptId, "ex-9");
  // 第二次直接跳过，不产生嵌套 mark。
  const again = dom.highlightRange(doc, range, "ex-9");
  assert.equal(again, null);
  assert.equal(doc.querySelectorAll("mark[data-excerpt-id=\"ex-9\"]").length, 1);
});
