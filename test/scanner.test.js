import test from "node:test";
import assert from "node:assert/strict";

import {
  scanHtml,
  scanCssText,
  summarizeDomains,
  domainOf,
  isRemote,
} from "../web/previewer/scanner.js";

test("识别 img/link/style 中的三类远程资源并去重", () => {
  const html = `
    <img src="https://img.example.com/a.png">
    <img src="https://img.example.com/a.png">
    <link rel="stylesheet" href="https://assets.example.net/app.css">
    <link rel="preload" as="font" href="https://fonts.example.org/x.woff2">
    <div style="background-image: url('https://cdn.example.com/bg.jpg')"></div>
    <style>
      @font-face { font-family: Custom; src: url(https://fonts.example.org/y.woff); }
      .box { background: url(https://cdn.example.com/bg2.png); }
    </style>
  `;
  const resources = scanHtml(html, "http://localhost/doc");
  const byUrl = new Map(resources.map((resource) => [resource.url, resource]));

  assert.equal(resources.length, 5);
  assert.equal(byUrl.get("https://img.example.com/a.png").type, "image");
  assert.equal(byUrl.get("https://fonts.example.org/x.woff2").type, "font");
  assert.equal(byUrl.get("https://fonts.example.org/y.woff").type, "font");
  assert.equal(byUrl.get("https://cdn.example.com/bg.jpg").type, "background");
  assert.equal(byUrl.get("https://cdn.example.com/bg2.png").type, "background");
});

test("data:/blob: 与相对路径不算远程资源", () => {
  const html = `
    <img src="data:image/png;base64,AAAA">
    <img src="/local.png">
    <div style="background: url(blob:https://localhost/x)"></div>
  `;
  assert.deepEqual(scanHtml(html, "http://localhost/doc"), []);
});

test("同一域名的不同资源类型分别分组", () => {
  const resources = scanHtml(`
    <img src="https://same.example/a.png">
    <link rel="preload" as="font" href="https://same.example/f.woff2">
    <div style="background-image:url(https://same.example/bg.jpg)"></div>
  `, "http://localhost/doc");
  const groups = summarizeDomains(resources);
  assert.deepEqual(groups.map((group) => group.type).sort(),
    ["background", "font", "image"]);
  assert.ok(groups.every((group) => group.domain === "same.example"));
});

test("scanCssText 按 @font-face 与 background 声明分类", () => {
  const css = `
    @font-face { font-family: X; src: url(https://f.example/x.woff2); }
    .a { background-image: url(https://b.example/a.jpg); }
    .b { cursor: url(https://i.example/c.png); }
  `;
  const refs = scanCssText(css, "http://localhost/");
  const types = Object.fromEntries(refs.map((ref) => [ref.url, ref.type]));
  assert.equal(types["https://f.example/x.woff2"], "font");
  assert.equal(types["https://b.example/a.jpg"], "background");
  assert.equal(types["https://i.example/c.png"], "image");
});

test("domainOf 与 isRemote 的边界处理", () => {
  assert.equal(domainOf("https://a.b.example/x"), "a.b.example");
  assert.equal(domainOf("not-a-url"), null);
  assert.equal(isRemote("https://a.example/x"), true);
  assert.equal(isRemote("data:text/plain,x"), false);
  assert.equal(isRemote("javascript:alert(1)"), false);
});
