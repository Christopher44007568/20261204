/* 页面级集成测试：jsdom 加载 index.html + engine.js + app.js，模拟样例接口。 */
const fs = require("fs");
const path = require("path");
const { JSDOM } = require("jsdom");

const root = path.join(__dirname, "..", "web");
const html = fs.readFileSync(path.join(root, "index.html"), "utf8");
const engineSrc = fs.readFileSync(path.join(root, "js", "engine.js"), "utf8");
const appSrc = fs.readFileSync(path.join(root, "js", "app.js"), "utf8");

const SAMPLE = `<h1>周报</h1>
<p class="intro" style="color:red" onclick="hack()">进展</p>
<script>alert(1)</script>
<p>见 <a href="javascript:steal()">链接</a></p>
<ul><li data-track="1">一</li></ul>`;

let version = 1;
let content = SAMPLE;

const dom = new JSDOM(html, { url: "http://localhost/", runScripts: "outside-only" });
const { window } = dom;

window.fetch = async (url, options = {}) => {
  const u = new URL(url, "http://localhost");
  const json = (code, obj) => ({
    ok: code >= 200 && code < 300,
    status: code,
    json: async () => obj,
  });
  if (u.pathname === "/api/content" && !options.method) {
    return json(200, { version, html: content });
  }
  if (u.pathname === "/api/version") return json(200, { version });
  if (u.pathname === "/api/review/submit") {
    const body = JSON.parse(options.body);
    if (u.searchParams.get("fail") === "1") {
      return json(500, { error: "simulated failure" });
    }
    if (body.baseVersion !== version) {
      return json(409, { error: "stale base version", version });
    }
    content = body.html;
    version++;
    return json(200, { version });
  }
  return json(404, { error: "not found" });
};

window.eval(engineSrc + "\n;window.Engine = Engine;");
window.eval(appSrc);
window.document.dispatchEvent(new window.Event("DOMContentLoaded"));

const $ = (sel) => window.document.querySelector(sel);
const $$ = (sel) => Array.from(window.document.querySelectorAll(sel));
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

let failures = 0;
function check(name, cond) {
  console.log((cond ? "PASS" : "FAIL") + " " + name);
  if (!cond) failures++;
}

(async () => {
  await sleep(50);

  // 加载后差异列表渲染完整数据集
  const total = $$("#diff-list li").length;
  check("初始差异 5 项", total === 5);
  check("进度基于完整数据集", $("#progress").textContent.includes("完整数据集 5 项"));

  // 结构树与预览包含幽灵节点（被删除的 script）
  check("结构树含被删幽灵节点", $$("#tree-view .ghost").length === 1);
  check("预览含被删幽灵节点及上下文", $$("#preview .ghost").length === 1);

  // 筛选：隐藏项仍属于完整数据集
  $('#filters button[data-filter="blocked-link"]').click();
  check("筛选后只显示拦截链接", $$("#diff-list li").length === 1);
  check("筛选后进度仍统计完整数据集", $("#progress").textContent.includes("完整数据集 5 项"));
  $('#filters button[data-filter="all"]').click();

  // 选中一个差异后提交失败：页面选择不变
  const first = $("#diff-list li");
  first.click();
  const selectedId = first.dataset.id;
  $("#fail-mode").checked = true;
  $("#submit-btn").click();
  await sleep(20);
  check("失败响应后选择不变", $("#diff-list li.selected").dataset.id === selectedId);
  check("失败提示可见", $("#message").textContent.includes("提交失败"));
  $("#fail-mode").checked = false;

  // 恢复被删除的 script：只重算相关子树
  const ghostItem = $$("#diff-list li").find(
    (li) => li.textContent.includes("script"));
  ghostItem.querySelectorAll("button")[1].click(); // 恢复原内容
  await sleep(20);
  check("恢复后该项标记已解决", $$("#diff-list li.resolved").length === 1);
  check("其余差异仍为待处理", $$("#diff-list li").length === 5);

  // 导出安全内容并再次审阅：只剩未解决项
  $("#export-btn").click();
  $("#re-review-btn").click();
  await sleep(20);
  check("再次审阅后剩余 4 项待处理",
    $("#progress").textContent.includes("剩余 4 项"));
  check("再次审阅已解决项带入",
    $$("#diff-list li.resolved").length === 1);

  // 取消审阅：原正文不变，状态重置
  $("#cancel-btn").click();
  await sleep(20);
  check("取消后回到 5 项待处理", $("#progress").textContent.includes("剩余 5 项"));
  check("取消后原正文不变", content === SAMPLE);

  // 后台发布新版本：本地暂存不得冒充最终提交
  $("#diff-list li").click();
  version++; // 模拟后台新版本
  await sleep(3100); // 等待轮询
  check("检测到新版本提示", !$("#stale-banner").classList.contains("hidden"));
  check("过期时提交按钮禁用", $("#submit-btn").disabled);

  // 加载新版本后恢复可提交
  $("#reload-version").click();
  await sleep(50);
  check("加载新版本后可提交", !$("#submit-btn").disabled);
  $("#submit-btn").click();
  await sleep(20);
  check("提交成功", $("#message").textContent.includes("提交成功"));

  process.exit(failures ? 1 : 0);
})().catch((e) => { console.error(e); process.exit(1); });
