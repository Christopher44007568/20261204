#!/usr/bin/env node
// Playwright 页面验收：驱动真实浏览器走通 HTML→Markdown 安全转换器，
// 断言选择暂存/不被接口改变、源码与预览同步、丢弃原因清单、
// 链接与代码语义隔离、重复转换不加倍转义、取消恢复原始 HTML。
// 用法：node scripts/ui-e2e.mjs（自动构建并启动 Go 服务；也可用 BASE_URL 指向已运行服务）
import fs from "node:fs";
import path from "node:path";
import { createRequire } from "node:module";
import { startServer, createChecks, REPO_ROOT } from "./lib-server.mjs";

const require = createRequire(import.meta.url);
function loadPlaywright() {
  const candidates = [
    "playwright-core",
    "/home/hj/pwtest/node_modules/playwright-core",
    "/home/hj/tmp-diff-e2e/node_modules/playwright-core",
    path.join(REPO_ROOT, "test", "node_modules", "playwright-core"),
  ];
  let lastErr;
  for (const candidate of candidates) {
    try {
      const mod = require(candidate);
      if (mod?.chromium) return mod;
    } catch (err) { lastErr = err; }
  }
  throw new Error(`无法加载 playwright-core: ${lastErr?.message}`);
}
const { chromium } = loadPlaywright();

const CHROME_CANDIDATES = [
  process.env.CHROME_PATH,
  "/home/hj/.cache/ms-playwright/chromium-1255/chrome-linux64/chrome",
  "/home/hj/.cache/ms-playwright/chromium-1234/chrome-linux64/chrome",
  "/home/hj/.cache/ms-playwright/chromium-1169/chrome-linux/chrome",
].filter(Boolean);
const executablePath = CHROME_CANDIDATES.find((p) => fs.existsSync(p));

const SHOT_DIR = path.join(REPO_ROOT, "artifacts", "screenshots");
fs.mkdirSync(SHOT_DIR, { recursive: true });

async function waitBusyFalse(page, timeout = 20000) {
  await page.waitForFunction(() => window.__h2m && window.__h2m.getState().busy === false, null, { timeout });
  await page.waitForTimeout(80);
}

async function main() {
  const checks = createChecks();
  let server;
  const base = process.env.BASE_URL || "";
  if (!base) {
    server = await startServer();
    console.log(`[ui-e2e] 服务器已启动 ${server.base}，chrome=${executablePath || "playwright-default"}`);
  }
  const origin = base || server.base;

  const browser = await chromium.launch({
    executablePath,
    headless: true,
    args: ["--no-sandbox", "--disable-dev-shm-usage", "--force-color-profile=srgb"],
  });

  const pageErrors = [];
  const consoleErrors = [];
  const page = await browser.newPage({ viewport: { width: 1440, height: 1100 } });
  page.on("pageerror", (err) => pageErrors.push(String(err)));
  page.on("console", (msg) => { if (msg.type() === "error") consoleErrors.push(msg.text()); });

  try {
    await page.goto(`${origin}/`, { waitUntil: "networkidle" });
    await page.waitForFunction(() => document.getElementById("engine-badge")?.classList.contains("is-ok"), null, { timeout: 10000 });
    checks.check("页面加载且 Go 接口桩健康", (await page.title()).includes("Markdown"));

    // 载入安全边界陷阱全集（新一轮数据进入前的选择暂存由 loadSample 触发）。
    await page.click('[data-testid="sample-boundary"]');
    await page.waitForTimeout(100);
    const initialLen = await page.evaluate(() => document.getElementById("html-input").value.length);
    checks.check("边界样例已载入输入框", initialLen > 500, `len=${initialLen}`);

    // 在 HTML 输入框中选定一段文本，验证转换往返不改变页面选择。
    await page.evaluate(() => {
      const el = document.getElementById("html-input");
      el.focus();
      el.setSelectionRange(12, 28);
    });
    const selBefore = await page.evaluate(() => {
      const el = document.getElementById("html-input");
      return { start: el.selectionStart, end: el.selectionEnd };
    });

    await page.click('[data-testid="convert-btn"]');
    await waitBusyFalse(page);

    const state = await page.evaluate(() => window.__h2m.getState());
    checks.check("转换成功且一致性校验通过", state.hasResult && state.consistency.ok === true,
      JSON.stringify(state.consistency.checks?.filter((c) => !c.ok) || []));
    const badge = await page.textContent('[data-testid="consistency-badge"]');
    checks.check("一致性徽标显示语义一致", badge.includes("语义一致"), badge);

    const selAfter = await page.evaluate(() => {
      const el = document.getElementById("html-input");
      return { start: el.selectionStart, end: el.selectionEnd, valueLen: el.value.length };
    });
    checks.check("Go 转换往返后输入框选区保持不变", selAfter.start === selBefore.start && selAfter.end === selBefore.end,
      `before=${JSON.stringify(selBefore)} after=${JSON.stringify({ start: selAfter.start, end: selAfter.end })}`);
    checks.check("转换前暂存的选择范围正确", state.selectionStash && state.selectionStash.start === 12 && state.selectionStash.end === 28,
      JSON.stringify(state.selectionStash));
    checks.check("HTML 输入内容未被转换流程改写", selAfter.valueLen === initialLen);

    // 源码与预览在同一次成功后共同更新且语义对应。
    const md1 = await page.inputValue('[data-testid="md-source"]');
    const previewText = await page.textContent('[data-testid="preview"]');
    checks.check("Markdown 源码包含边界标题", md1.includes("# 边界"));
    checks.check("预览渲染同一标题文本", previewText.includes("边界") && previewText.includes("用例"));
    checks.check("预览包含表格与代码块", await page.locator("#preview table").count() === 1 && await page.locator("#preview pre").count() === 1);

    // 丢弃原因清单。
    const droppedCount = Number((await page.textContent('[data-testid="dropped-count"]'))?.trim() || "0");
    checks.check("丢弃节点计数为 9（脚本/样式/元数据/危险链接/像素/隐藏×2/框架/title）", droppedCount === 9, `count=${droppedCount}`);
    const itemCount = await page.locator('#dropped-list .drop-item').count();
    checks.check("清单渲染 10 条记录（9 节点 + 1 属性净化）", itemCount === 10, `items=${itemCount}`);
    const codes = await page.locator("#dropped-list .reason-code").allTextContents();
    for (const code of ["dangerous-script", "unsafe-url-scheme", "tracking-pixel-size", "invisible-display-none", "dangerous-frame"]) {
      checks.check(`清单含原因码 ${code}`, codes.includes(code));
    }
    await page.click('[data-filter="dangerous"]');
    await page.waitForTimeout(50);
    const dangerousVisible = await page.locator('#dropped-list .drop-item:not([hidden])').count();
    const allDangerous = await page.evaluate(() =>
      [...document.querySelectorAll('#dropped-list .drop-item:not([hidden])')].every((li) => li.dataset.category === "dangerous"));
    checks.check("危险筛选只显示危险节点（4 条）", dangerousVisible === 4 && allDangerous, `visible=${dangerousVisible}`);
    await page.click('[data-filter="tracking"]');
    const trackingVisible = await page.locator('#dropped-list .drop-item:not([hidden])').count();
    checks.check("跟踪/不可见筛选显示 3 条", trackingVisible === 3, `visible=${trackingVisible}`);
    await page.click('[data-filter="all"]');

    // 链接与代码语义不混淆。
    const preText = await page.textContent("#preview pre");
    checks.check("代码块内的链接/加粗文本保持字面量", preText.includes("[y](z)") && preText.includes("**bold**"), preText.slice(0, 160));
    checks.check("代码块内没有渲染出锚点", await page.locator("#preview pre a").count() === 0);
    const codeInLink = await page.locator('#preview table a[href="https://e.com"] code').textContent();
    checks.check("链接文本中的代码仍为行内代码", codeInLink.trim() === "fn()", codeInLink);
    const pipeCode = await page.locator("#preview table td code").first().textContent();
    checks.check("表格代码中的管道保持字面量", pipeCode.trim() === "x|y", pipeCode);
    const jsLeak = await page.evaluate(() => document.getElementById("preview").innerHTML.includes("javascript:"));
    checks.check("预览 HTML 不含 javascript: 链接", !jsLeak);

    // 恢复按钮在成功后可用。
    checks.check("恢复原始 HTML 按钮已启用", await page.isDisabled('[data-testid="restore-btn"]') === false);
    await page.screenshot({ path: path.join(SHOT_DIR, "ui-success.png"), fullPage: true });

    // 再次转换同一结果：源码逐字节不变，不加倍转义。
    await page.click('[data-testid="convert-btn"]');
    await waitBusyFalse(page);
    const md2 = await page.inputValue('[data-testid="md-source"]');
    checks.check("同一输入再次转换 Markdown 完全一致（无加倍转义）", md2 === md1);
    checks.check("Markdown 中无双重实体", !md2.includes("&amp;amp;"));
    await page.screenshot({ path: path.join(SHOT_DIR, "ui-reconvert.png"), fullPage: true });
  } finally {
    await page.close();
  }

  // 第二场景：长作业下的取消恢复（独立浏览器上下文）。
  await runCancelScenario(origin, checks, browser, SHOT_DIR);

  await browser.close();
  server?.stop();

  const summary = {
    at: new Date().toISOString(),
    total: checks.results.length,
    failed: checks.failed().map((r) => r.name),
    pageErrors,
    consoleErrors: consoleErrors.slice(0, 20),
  };
  fs.writeFileSync(path.join(REPO_ROOT, "artifacts", "ui-e2e-summary.json"), JSON.stringify(summary, null, 2));
  if (pageErrors.length) {
    console.error("[ui-e2e] 页面未捕获异常:", pageErrors);
  }
  if (checks.failed().length || pageErrors.length) {
    console.error(`\n[ui-e2e] ${checks.failed().length} 项断言失败 / ${pageErrors.length} 个页面异常`);
    process.exitCode = 1;
  } else {
    console.log(`\n[ui-e2e] 全部 ${checks.results.length} 项通过，截图见 artifacts/screenshots/`);
  }
}

export async function runCancelScenario(origin, checks, browser, shotDir) {
  const pageErrors = [];
  const page = await browser.newPage({ viewport: { width: 1440, height: 1000 } });
  page.on("pageerror", (err) => pageErrors.push(String(err)));
  try {
    await page.goto(`${origin}/?delayMs=1800`, { waitUntil: "networkidle" });
    await page.waitForFunction(() => document.getElementById("engine-badge")?.classList.contains("is-ok"), null, { timeout: 10000 });

    // 先成功转换一次，得到既有源码/预览。
    await page.click('[data-testid="convert-btn"]');
    await waitBusyFalse(page, 20000);
    const mdBefore = await page.inputValue('[data-testid="md-source"]');
    checks.check("取消场景：首次转换成功", mdBefore.includes("# 安全转换产品发布"));

    await page.evaluate(() => {
      const el = document.getElementById("html-input");
      el.focus();
      el.setSelectionRange(5, 20);
    });
    const htmlBefore = await page.inputValue('[data-testid="html-input"]');

    // 发起第二次转换并在长延迟作业期间取消。
    await page.click('[data-testid="convert-btn"]');
    await page.waitForSelector('[data-testid="cancel-btn"]:not([hidden])', { timeout: 5000 });
    await page.waitForTimeout(200);
    await page.click('[data-testid="cancel-btn"]');
    await page.waitForFunction(() => window.__h2m.getState().busy === false, null, { timeout: 8000 });
    await page.waitForTimeout(150);

    const status = await page.textContent('[data-testid="status-text"]');
    checks.check("取消后状态提示恢复原始 HTML", status.includes("已取消") && status.includes("恢复"), status);
    const badge = await page.textContent('[data-testid="consistency-badge"]');
    checks.check("取消后徽标提示已恢复", badge.includes("已取消"), badge);
    const htmlAfter = await page.inputValue('[data-testid="html-input"]');
    checks.check("取消后 HTML 输入恢复为转换前内容", htmlAfter === htmlBefore);
    const sel = await page.evaluate(() => {
      const el = document.getElementById("html-input");
      return { start: el.selectionStart, end: el.selectionEnd };
    });
    checks.check("取消后选区恢复到暂存范围", sel.start === 5 && sel.end === 20, JSON.stringify(sel));
    const mdAfter = await page.inputValue('[data-testid="md-source"]');
    checks.check("取消不覆盖上一次成功的 Markdown 源码", mdAfter === mdBefore);
    await page.screenshot({ path: path.join(shotDir, "ui-cancel-restored.png"), fullPage: true });
    checks.check("取消场景无页面异常", pageErrors.length === 0, pageErrors.join(" | "));
  } finally {
    await page.close();
  }
}

main().catch((err) => {
  console.error("[ui-e2e] 运行异常:", err);
  process.exit(1);
});
