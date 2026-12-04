import test from "node:test";
import assert from "node:assert/strict";

import { createDocument } from "./dom-shim.js";
import { DomRenderer } from "../web/previewer/dom-renderer.js";
import { PreviewProcessor, STATE } from "../web/previewer/processor.js";
import { DOCUMENTS } from "../web/documents.js";

function mount(documentDef) {
  const doc = createDocument();
  const root = doc.createElement("div");
  doc.body.appendChild(root);
  const renderer = new DomRenderer(doc);
  const resources = renderer.prepare(root, documentDef.html, "http://localhost/doc");
  const processor = new PreviewProcessor({
    documentId: documentDef.id,
    resources,
    renderer,
    loader: async () => true,
  });
  processor.initialize();
  return { doc, root, renderer, resources, processor };
}

test("切换文档后旧放行规则不会影响新文档", () => {
  const alpha = mount(DOCUMENTS[0]);
  alpha.processor.allowDomainType("img.example.com", "image");
  assert.equal(
    alpha.processor.session.isAllowed("https://img.example.com/hero.png", "image"),
    true);

  const beta = mount(DOCUMENTS[1]);
  assert.ok(beta.processor.documentId !== alpha.processor.documentId);
  assert.deepEqual(beta.processor.session.snapshot(), []);
  assert.ok(beta.resources.every((resource) =>
    beta.processor.getState(resource.id) === STATE.BLOCKED));
});

test("同域名下图片与字体放行互不影响", () => {
  const { processor, resources } = mount(DOCUMENTS[0]);
  processor.allowDomainType("fonts.example.org", "font");

  const font = resources.find((item) => item.type === "font");
  const image = resources.find((item) => item.type === "image");
  assert.equal(processor.getState(font.id), STATE.OPEN);
  assert.equal(processor.getState(image.id), STATE.BLOCKED);

  processor.revokeDomainType("fonts.example.org", "font");
  assert.equal(processor.getState(font.id), STATE.BLOCKED);
});

test("规则变更只重新处理受影响资源", () => {
  const { processor, renderer, resources } = mount(DOCUMENTS[0]);
  const before = renderer.calls ? renderer.calls.length : 0;
  const changed = processor.allowDomainType("cdn.example.net", "background");

  const affected = resources.filter((item) =>
    item.domain === "cdn.example.net" && item.type === "background");
  assert.deepEqual(changed.sort(), affected.map((item) => item.id).sort());
  const untouched = resources.filter((item) => !changed.includes(item.id));
  assert.ok(untouched.every((item) =>
    processor.getState(item.id) === STATE.BLOCKED));
  assert.equal(before, 0);
});
