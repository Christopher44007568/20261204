/* 引擎行为测试：在 jsdom 中运行 web/js/engine.js */
const fs = require("fs");
const path = require("path");
const { JSDOM } = require("jsdom");

const dom = new JSDOM("<!doctype html><html><body></body></html>");
global.DOMParser = dom.window.DOMParser;
global.Node = dom.window.Node;

const src = fs.readFileSync(
  path.join(__dirname, "..", "web", "js", "engine.js"), "utf8");
eval(src + "\n;globalThis.Engine = Engine;");

const SAMPLE = `<h1>周报</h1>
<p class="intro" style="color:red" onclick="hack()">本周进展 <b>良好</b></p>
<script>alert(1)</script>
<p>详情见 <a href="javascript:steal()">这个链接</a> 与 <a href="http://example.com/a">官网</a></p>
<iframe src="https://evil.example/x"></iframe>
<ul><li data-track="1">条目一</li><li>条目二</li></ul>
<img src="https://example.com/p.png" alt="图" onerror="boom()">
<p>结尾</p>`;

let failures = 0;
function check(name, cond) {
  console.log((cond ? "PASS" : "FAIL") + " " + name);
  if (!cond) failures++;
}

// 1. 全量清洗：差异类型齐全
const s = Engine.sanitizeDocument(SAMPLE);
const types = new Set(s.diffs.map((d) => d.type));
check("包含删除的标签", types.has("removed-tag"));
check("包含重写属性", types.has("rewritten-attr"));
check("包含被拦截链接", types.has("blocked-link"));

// 2. 稳定路径与父路径准确
const script = s.diffs.find((d) => d.tag === "script");
check("script 路径为 /script[1]", script.path === "/script[1]");
check("script 父路径为 /", script.parentPath === "/");
const iframe = s.diffs.find((d) => d.tag === "iframe");
check("iframe 路径为 /iframe[1]", iframe.path === "/iframe[1]");
const js = s.diffs.find((d) => d.type === "blocked-link");
check("拦截链接路径为 /p[2]/a[1]", js.path === "/p[2]/a[1]");
check("拦截链接父路径为 /p[2]", js.parentPath === "/p[2]");
const onclick = s.diffs.find((d) => d.detail.attr === "onclick");
check("onclick 归属 /p[1]", onclick.path === "/p[1]");
const upgraded = s.diffs.find((d) => d.detail.newValue === "https://example.com/a");
check("http 链接升级为 https", !!upgraded && upgraded.path === "/p[2]/a[2]");

// 3. 恢复被删节点：只重算相关子树，父路径保持准确
const before = s.diffs.length;
script.status = "restored";
check("恢复 script 成功", Engine.applyRestore(s, script));
Engine.recomputeSubtree(s, script.path);
const after = s.diffs.length;
check("恢复后差异数不增", after <= before);
const scriptStill = s.diffs.find((d) => d.key === script.key);
check("已解决状态在重算后保留", scriptStill && scriptStill.status === "restored");
const jsAfter = s.diffs.find((d) => d.type === "blocked-link");
check("重算后拦截链接路径仍准确", jsAfter.path === "/p[2]/a[1]");
const restoredEl = Engine.locateWorking(s.workingRoot, s.pathMap, "/script[1]");
check("工作树中可定位恢复的节点", !!restoredEl);

// 4. 导出安全内容后再次审阅：基于清洗前原文，带入已解决状态并重放恢复，
//    只剩未解决项待处理。
const exported = Engine.exportHTML(s);
check("导出内容包含恢复的 script", exported.includes("alert(1)"));
const carry = new Map(
  s.diffs.filter((d) => d.status !== "pending").map((d) => [d.key, d.status]));
const s2 = Engine.sanitizeDocument(SAMPLE);
const replay = [];
for (const d of s2.diffs) {
  if (carry.has(d.key)) {
    d.status = carry.get(d.key);
    if (d.status === "restored") replay.push(d);
  }
}
replay.sort((a, b) => a.path.length - b.path.length)
  .forEach((d) => Engine.applyRestore(s2, d));
const pending2 = s2.diffs.filter((d) => d.status === "pending");
const pending1 = s.diffs.filter((d) => d.status === "pending");
check("再次审阅剩余差异数一致", pending2.length === pending1.length);
check("再次审阅无已解决项残留",
  s2.diffs.filter((d) => d.status !== "pending").length === carry.size);
check("再次审阅工作树与导出一致",
  Engine.exportHTML(s2) === exported);

// 5. 路径比较顺序
check("comparePaths 排序正确",
  Engine.comparePaths("/p[1]", "/p[2]") < 0 &&
  Engine.comparePaths("/ul[1]/li[2]", "/ul[1]/li[1]") > 0);

process.exit(failures ? 1 : 0);
