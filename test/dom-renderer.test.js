import test from "node:test";
import assert from "node:assert/strict";

import { createDocument } from "./dom-shim.js";
import { DomRenderer } from "../web/previewer/dom-renderer.js";
import { PreviewProcessor, STATE } from "../web/previewer/processor.js";

const HTML = `
  <h2>标题</h2>
  <img src="https://img.example.com/a.png" width="10">
  <link rel="preload" as="font" href="https://fonts.example.org/f.woff2">
  <div style="background-image: url('https://cdn.example.net/bg.jpg')">区块</div>
  <style>
    @font-face { font-family: X; src: url(https://fonts.example.org/f.woff2); }
    .box { background: url(https://cdn.example.net/banner.png); }
  </style>
`;

function setup() {
  const doc = createDocument();
  const root = doc.createElement("div");
  doc.body.appendChild(root);
  const renderer = new DomRenderer(doc);
  const resources = renderer.prepare(root, HTML, "http://localhost/doc");
  const processor = new PreviewProcessor({
    documentId: "doc-1",
    resources,
    renderer,
    loader: async () => true,
  });
  processor.initialize();
  return { doc, root, renderer, resources, processor };
}

test("默认阻断后外部属性被移除，外部 URL 不出现在 style 文本中", () => {
  const { root, resources } = setup();
  const img = root.querySelector("img");
  assert.equal(img.hasAttribute("src"), false);
  assert.equal(img.dataset.ergOriginalSrc, "https://img.example.com/a.png");

  const link = root.querySelector("link");
  assert.equal(link.hasAttribute("href"), false);

  const div = root.querySelector("div");
  assert.equal(div.hasAttribute("style"), false);

  const style = root.querySelector("style");
  for (const resource of resources) {
    assert.equal(style.textContent.includes(resource.url), false,
      `${resource.url} 不应残留在 CSS 中`);
  }
  assert.match(style.textContent, /about:blank#erg-blocked/);
});

test("占位包含来源域名与资源类型", () => {
  const { root, resources } = setup();
  const placeholders = root.querySelectorAll(".erg-placeholder");
  assert.ok(placeholders.length >= 3);
  const domains = placeholders.map((node) =>
    node.querySelector(".erg-domain").textContent);
  const uniqueDomains = [...new Set(resources.map((resource) => resource.domain))];
  for (const domain of uniqueDomains) {
    assert.ok(domains.includes(domain));
  }
});

test("按域名+类型放行只还原匹配资源，其他类型仍阻断", () => {
  const { root, processor, resources } = setup();
  processor.allowDomainType("img.example.com", "image");

  const img = root.querySelector("img");
  assert.equal(img.getAttribute("src"), "https://img.example.com/a.png");

  const link = root.querySelector("link");
  assert.equal(link.hasAttribute("href"), false);
  const div = root.querySelector("div");
  assert.equal(div.hasAttribute("style"), false);

  const imageResource = resources.find((item) => item.type === "image");
  assert.equal(processor.getState(imageResource.id), STATE.OPEN);
});

test("取消放行关闭已打开入口并恢复占位", () => {
  const { root, processor } = setup();
  processor.allowDomainType("img.example.com", "image");
  processor.revokeDomainType("img.example.com", "image");

  const img = root.querySelector("img");
  assert.equal(img.hasAttribute("src"), false);
  assert.ok(root.querySelector('[data-erg-slot]'));
});

test("单次重载失败保留占位与来源，只叠加错误提示", async () => {
  const { root, processor, resources } = setup();
  const target = resources.find((item) => item.domain === "cdn.example.net");
  const failing = new PreviewProcessor({
    documentId: "doc-1",
    resources,
    renderer: processor.renderer,
    loader: async () => false,
  });
  failing.initialize();
  const result = await failing.reloadOne(target.id);
  assert.equal(result.ok, false);

  const placeholder = root.querySelector(`[data-erg-slot="${target.id}"] .erg-placeholder`);
  assert.ok(placeholder);
  assert.match(placeholder.innerHTML, /cdn\.example\.net/);
  assert.ok(placeholder.querySelector(".erg-error-note"));
});
