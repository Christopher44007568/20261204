import test from "node:test";
import assert from "node:assert/strict";

import { PreviewProcessor, STATE } from "../web/previewer/processor.js";
import { PreviewSession, keyOf } from "../web/previewer/session.js";
import { FakeRenderer, controllableLoader } from "./fake-renderer.js";

const resources = [
  { id: "r1", url: "https://img.example/a.png", domain: "img.example", type: "image", context: "element" },
  { id: "r2", url: "https://img.example/b.png", domain: "img.example", type: "image", context: "element" },
  { id: "r3", url: "https://img.example/f.woff2", domain: "img.example", type: "font", context: "element" },
  { id: "r4", url: "https://cdn.example/bg.jpg", domain: "cdn.example", type: "background", context: "style-block" },
];

function createProcessor(loader) {
  const renderer = new FakeRenderer();
  const processor = new PreviewProcessor({
    documentId: "doc-1",
    resources,
    renderer,
    loader: loader || controllableLoader(),
  });
  processor.initialize();
  return { processor, renderer };
}

test("初始化默认阻断全部资源，只渲染占位", () => {
  const { processor, renderer } = createProcessor();
  assert.deepEqual(renderer.ids("block").sort(), ["r1", "r2", "r3", "r4"]);
  assert.equal(renderer.ids("open").length, 0);
  assert.ok(resources.every((resource) =>
    processor.getState(resource.id) === STATE.BLOCKED));
});

test("放行只影响该域名该类型的资源，其他类型仍阻断", () => {
  const { processor, renderer } = createProcessor();
  const changed = processor.allowDomainType("img.example", "image");
  assert.deepEqual(changed.sort(), ["r1", "r2"]);
  assert.deepEqual(renderer.ids("open").sort(), ["r1", "r2"]);
  assert.equal(processor.getState("r3"), STATE.BLOCKED);
  assert.equal(processor.getState("r4"), STATE.BLOCKED);
});

test("重复放行不产生重复处理", () => {
  const { processor, renderer } = createProcessor();
  processor.allowDomainType("img.example", "image");
  const second = processor.allowDomainType("img.example", "image");
  assert.deepEqual(second, []);
  assert.equal(renderer.ids("open").length, 2);
});

test("取消放行关闭已打开入口并恢复阻断", () => {
  const { processor, renderer } = createProcessor();
  processor.allowDomainType("img.example", "image");
  const closed = processor.revokeDomainType("img.example", "image");
  assert.deepEqual(closed.sort(), ["r1", "r2"]);
  assert.deepEqual(renderer.ids("close").sort(), ["r1", "r2"]);
  assert.equal(processor.getState("r1"), STATE.BLOCKED);
});

test("单次重载成功只更新目标占位，不写入放行集合", () => {
  const loader = controllableLoader();
  loader.setResult("r1", true);
  const { processor, renderer } = createProcessor(loader);

  return processor.reloadOne("r1").then((result) => {
    assert.equal(result.ok, true);
    assert.deepEqual(renderer.ids("open"), ["r1"]);
    assert.equal(renderer.calls.at(-1).oneOff, true);
    assert.equal(processor.session.isAllowed("https://img.example/a.png", "image"), false);
    assert.equal(processor.getState("r2"), STATE.BLOCKED);
    assert.deepEqual(loader.calls, ["r1"]);
  });
});

test("单次重载失败保留来源占位，只叠加错误，状态为 error", () => {
  const loader = controllableLoader();
  const { processor, renderer } = createProcessor(loader);

  return processor.reloadOne("r2").then((result) => {
    assert.equal(result.ok, false);
    assert.equal(processor.getState("r2"), STATE.ERROR);
    assert.deepEqual(renderer.ids("markError"), ["r2"]);
    // 没有 open 调用，占位与来源域名仍在
    assert.equal(renderer.ids("open").length, 0);
    const note = renderer.calls.find((call) => call.action === "markError");
    assert.equal(note.id, "r2");
  });
});

test("loader 抛异常同样视为失败且不擦除来源", () => {
  const throwingLoader = async () => {
    throw new Error("network down");
  };
  const { processor, renderer } = createProcessor(throwingLoader);
  return processor.reloadOne("r4").then((result) => {
    assert.equal(result.ok, false);
    assert.equal(result.error, "network down");
    assert.equal(processor.getState("r4"), STATE.ERROR);
    assert.deepEqual(renderer.ids("markError"), ["r4"]);
  });
});

test("取消放行会同时关闭单次重载打开的入口", () => {
  const loader = controllableLoader();
  loader.setResult("r4", true);
  const { processor } = createProcessor(loader);

  return processor.reloadOne("r4").then(() => {
    assert.equal(processor.getState("r4"), STATE.OPEN);
    const closed = processor.revokeDomainType("cdn.example", "background");
    assert.deepEqual(closed, ["r4"]);
    assert.equal(processor.getState("r4"), STATE.BLOCKED);
  });
});

test("不同文档的 Session 放行集合相互隔离", () => {
  const sessionA = new PreviewSession("doc-A");
  const sessionB = new PreviewSession("doc-B");
  sessionA.allow("img.example", "image", resources);
  assert.equal(sessionA.isAllowed("https://img.example/a.png", "image"), true);
  assert.equal(sessionB.isAllowed("https://img.example/a.png", "image"), false);
  assert.deepEqual(sessionB.snapshot(), []);
});

test("放行集合 key 由域名与类型共同决定", () => {
  const session = new PreviewSession("doc-A");
  session.allow("img.example", "image", resources);
  assert.equal(session.isAllowed("https://img.example/f.woff2", "font"), false);
  assert.equal(session.allowed.has(keyOf("img.example", "image")), true);
});
