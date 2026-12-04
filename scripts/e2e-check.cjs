/* E2E verification for the offline HTML content-package reader.
 * Spawns the Go server binary (build first via scripts/run-e2e.sh) and drives
 * Chromium through every requirement. Uses the Playwright install under
 * /home/hj/pwtest when present. Writes screenshots + JSON report to test-results/.
 */
"use strict";
const { spawn } = require("child_process");
const fs = require("fs");
const path = require("path");

const REPO = path.resolve(__dirname, "..");
const OUT = path.join(REPO, "test-results");
fs.mkdirSync(OUT, { recursive: true });
const HOST = "127.0.0.1";
const PORT = Number(process.env.READER_E2E_PORT || 18116);
const BASE = `http://${HOST}:${PORT}`;
const BIN = process.env.READER_E2E_BIN || "/tmp/reader-e2e-server";
const CHROME = process.env.CHROME_BIN || "/home/hj/.cache/ms-playwright/chromium-1255/chrome-linux64/chrome";

let chromium;
try {
  ({ chromium } = require(process.env.PLAYWRIGHT_MODULE || "/home/hj/pwtest/node_modules/playwright"));
} catch (err) {
  ({ chromium } = require("playwright"));
}

const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const results = [];
let failures = 0;
function check(name, cond, detail = "") {
  const ok = Boolean(cond);
  if (!ok) failures += 1;
  results.push({ name, ok, detail: String(detail).slice(0, 500) });
  console.log(`${ok ? "PASS" : "FAIL"}  ${name}${detail ? "  :: " + detail : ""}`);
}

async function waitForHealth(retries = 60) {
  for (let i = 0; i < retries; i += 1) {
    try {
      const r = await fetch(`${BASE}/__api/health`);
      if (r.ok) return true;
    } catch { /* server starting */ }
    await sleep(250);
  }
  throw new Error("server health timeout");
}

function startServer() {
  const log = [];
  const srv = spawn(BIN, ["-addr", `${HOST}:${PORT}`, "-pack", path.join(REPO, "pack"), "-late-delay", "200"], {
    cwd: REPO, stdio: ["ignore", "pipe", "pipe"],
  });
  srv.stdout.on("data", (d) => log.push(d.toString()));
  srv.stderr.on("data", (d) => log.push(d.toString()));
  srv.on("exit", (code) => log.push(`[server exit ${code}]`));
  return { srv, log };
}

async function frameFor(page, re, timeoutMs = 8000) {
  const deadline = Date.now() + timeoutMs;
  while (Date.now() < deadline) {
    const f = page.frames().find((f) => re.test(f.url()));
    if (f) return f;
    await sleep(100);
  }
  throw new Error(`frame not found: ${re}`);
}

async function api(pathname, opts = {}) {
  const r = await fetch(`${BASE}${pathname}`, { headers: { "Content-Type": "application/json" }, ...opts });
  let body = null;
  try { body = await r.json(); } catch { /* no json */ }
  return { status: r.status, body };
}

async function shot(page, name) {
  try { await page.screenshot({ path: path.join(OUT, `${name}.png`) }); } catch { /* screenshot best effort */ }
}

async function main() {
  const { srv, log } = startServer();
  let browser;
  const pageErrors = [];
  const expectedConsole = [];
  try {
    await waitForHealth();
    browser = await chromium.launch({ executablePath: CHROME, headless: true, args: ["--no-sandbox", "--disable-dev-shm-usage"] });
    const context = await browser.newContext({ viewport: { width: 1440, height: 900 } });
    await context.addInitScript(() => {
      window.__openedUrls = [];
      window.open = function (url) { window.__openedUrls.push(String(url)); return null; };
    });
    const page = await context.newPage();
    page.on("pageerror", (e) => {
      const msg = String(e.message || e);
      if (!msg.includes("simulated content-page crash")) pageErrors.push(msg);
    });
    page.on("console", (m) => {
      if (m.type() !== "error") return;
      const text = m.text();
      // Expected evidence from the deliberate boundary/fault scenarios.
      const expectedNoise = [
        "Content Security Policy", "Unsafe attempt to initiate navigation",
        "Fetch API cannot load", "Failed to load resource",
      ];
      if (expectedNoise.some((s) => text.includes(s))) {
        expectedConsole.push(text.slice(0, 240));
        return;
      }
      pageErrors.push("console: " + text);
    });

    const run = async (name, fn) => {
      try { await fn(); }
      catch (err) {
        failures += 1;
        results.push({ name: `${name} (threw)`, ok: false, detail: String(err && err.stack || err).slice(0, 900) });
        console.error(`SCENARIO ERROR [${name}]`, err && err.message ? err.message : err);
        await shot(page, `error-${name}`).catch(() => {});
      }
    };
    await run("catalog", () => scenarioCatalog(page));
    await run("scroll-restore", () => scenarioScrollRestore(page));
    await run("external-confirm", () => scenarioExternalConfirm(page));
    await run("missing-stays", () => scenarioMissingStays(page));
    await run("fault-stays", () => scenarioFaultStays(page));
    await run("boundary-lab", () => scenarioBoundaryLab(page));
    await run("late-conflict", () => scenarioLateConflict(page));
    await run("stale-late", () => scenarioStaleLateDropped(page));
    await run("console-ui", () => scenarioConsoleUi(page));

    await shot(page, "final");
  } catch (err) {
    failures += 1;
    results.push({ name: "E2E harness exception", ok: false, detail: String(err && err.stack || err) });
    console.error("HARNESS ERROR", err);
  } finally {
    if (browser) await browser.close().catch(() => {});
    srv.kill("SIGTERM");
    await sleep(300);
    fs.writeFileSync(path.join(OUT, "e2e-report.json"), JSON.stringify({
      base: BASE, at: new Date().toISOString(), failures, results, pageErrors, expectedConsole: expectedConsole.slice(-40), serverLogTail: log.join("").slice(-3000),
    }, null, 2));
    console.log(`\n${results.length - failures}/${results.length} checks passed; ${failures} failure(s)`);
    if (pageErrors.length) console.log("PAGE ERRORS:\n" + pageErrors.slice(0, 10).join("\n"));
    process.exit(failures === 0 ? 0 : 1);
  }
}

async function scenarioCatalog(page) {
  await page.goto(`${BASE}/`, { waitUntil: "domcontentloaded" });
  await page.waitForFunction(() => Boolean(window.__READER__), null, { timeout: 8000 });
  await page.waitForSelector("#tocList .toc-item", { timeout: 8000 });
  const count = await page.locator("#tocList .toc-item").count();
  check("目录渲染 6 个内容包页面", count === 6, `count=${count}`);
  const title = await page.textContent(".brand-text h1");
  check("宿主标题正确", title.includes("离线内容包阅读器"), title.trim());
  const meta = await page.textContent("#packMeta");
  check("清单元信息展示包名与版本", meta.includes("reader-handbook") && meta.includes("v1.2.0"), meta.trim());
  const toolbarHidden = await page.locator("#readerToolbar").isHidden();
  check("目录视图下阅读工具栏保持隐藏", toolbarHidden);

  await page.locator('#tocList .toc-item[data-page-id="home"]').click();
  await page.waitForSelector("#readerView:not([hidden])", { timeout: 5000 });
  const frame = await frameFor(page, /__pack\/page\/home/);
  await frame.waitForLoadState("domcontentloaded");
  await page.waitForFunction(() => document.getElementById("readerFrame").dataset.pageId === "home", null, { timeout: 5000 });
  const bridge = await frame.evaluate(() => Boolean(window.__READER_BRIDGE__));
  check("隔离帧注入桥接并就绪", bridge === true);
  const sandbox = await page.getAttribute("#readerFrame", "sandbox");
  check("iframe 仅授予 allow-scripts 最小沙箱", sandbox === "allow-scripts", `sandbox="${sandbox}"`);
  const frameDocTitle = await frame.title();
  check("隔离帧展示映射后的首页", frameDocTitle.includes("首页"), frameDocTitle);
  const cssLoaded = await frame.evaluate(() => {
    const link = document.querySelector('link[rel="stylesheet"]');
    return link ? link.sheet !== null : false;
  });
  check("映射 CSS 在隔离帧内生效", cssLoaded === true);
  await shot(page, "01-home-reader");
}

async function scenarioScrollRestore(page) {
  const home = await frameFor(page, /__pack\/page\/home/);
  await home.evaluate(() => window.scrollTo(0, 700));
  await sleep(500);
  const homeY = await page.evaluate(() => window.__READER__.getState().scroll.home?.y);
  check("桥接上报首页滚动位置到宿主", Math.abs(homeY - 700) <= 40, `homeY=${homeY}`);

  await page.locator('#tocList .toc-item[data-page-id="quickstart"]').click();
  const qs = await frameFor(page, /__pack\/page\/quickstart/);
  await qs.waitForLoadState("domcontentloaded");
  await sleep(1000); // let the host's restore-to-saved(0) settle before synthetic scroll
  await qs.evaluate(() => window.scrollTo(0, 520));
  await sleep(500);
  const qsY = await page.evaluate(() => window.__READER__.getState().scroll.quickstart?.y);
  check("第二页滚动位置独立记忆", Math.abs(qsY - 520) <= 40, `qsY=${qsY}`);

  await page.click("#backToTocBtn");
  await page.waitForSelector("#tocLanding:not([hidden])", { timeout: 3000 });
  const mode = await page.evaluate(() => window.__READER__.getState().mode);
  check("返回目录切换到目录视图", mode === "toc", mode);

  await page.locator('.page-card[data-page-id="home"]').click();
  const home2 = await frameFor(page, /__pack\/page\/home/);
  await home2.waitForLoadState("domcontentloaded");
  await sleep(900);
  const restored = await home2.evaluate(() => Math.round(window.scrollY));
  check("再次进入首页滚动位置恢复到 ~700", Math.abs(restored - 700) <= 80, `restored=${restored}`);
  const pct = await page.locator('.page-card[data-page-id="home"] .card-pct').textContent();
  check("目录卡片显示阅读进度", /已读/.test(pct), pct.trim());
  const bar = await page.evaluate(() => {
    const el = document.querySelector('#tocList .toc-item[data-page-id="home"] .toc-progress i');
    return { inline: el ? el.style.width : null, computed: el ? getComputedStyle(el).width : null };
  });
  check("进度条按记忆比例渲染宽度", Boolean(bar.inline && bar.inline.includes("%") && bar.computed && bar.computed !== "0px"), JSON.stringify(bar));
}

async function scenarioExternalConfirm(page) {
  const home = await frameFor(page, /__pack\/page\/home/);
  await home.locator('a[href*="offline-reader-handbook"]').first().click();
  await page.waitForSelector("#extModal:not([hidden])", { timeout: 4000 });
  const urlShown = await page.textContent("#extUrl");
  check("外部链接只生成待确认提示并显示 URL", urlShown.includes("https://example.com/offline-reader-handbook"), urlShown.trim());
  await page.click("#extCancelBtn");
  await page.waitForSelector("#extModal", { state: "hidden", timeout: 3000 });
  const openedAfterCancel = await page.evaluate(() => window.__openedUrls.length);
  const topUrl = page.url();
  check("取消外部链接后不打开且留在宿主页", openedAfterCancel === 0 && topUrl === `${BASE}/`, `opened=${openedAfterCancel} url=${topUrl}`);

  await home.locator('a[href*="offline-reader-handbook"]').first().click();
  await page.waitForSelector("#extModal:not([hidden])", { timeout: 4000 });
  await page.click("#extConfirmBtn");
  await page.waitForSelector("#extModal", { state: "hidden", timeout: 3000 });
  const opened = await page.evaluate(() => window.__openedUrls);
  check("确认后由宿主在新标签页打开外部链接", opened.some((u) => u.includes("example.com/offline-reader-handbook")), JSON.stringify(opened));
  const events = await page.evaluate(() => window.__READER__.getState().events.map((e) => e.type));
  check("外部确认/取消写入宿主事件日志", events.includes("external-pending") && events.includes("external-confirmed") && events.includes("external-canceled"), events.join(","));
}

async function scenarioMissingStays(page) {
  await page.locator('#tocList .toc-item[data-page-id="missing"]').click();
  await page.waitForSelector("#noticeBanner:not([hidden])", { timeout: 5000 });
  const text = await page.textContent("#noticeText");
  const title = await page.textContent("#noticeTitle");
  check("缺失资源显示失败原因横幅", /不存在|缺失|404/.test(text), text.slice(0, 160));
  check("横幅标题指向缺失页面", title.includes("缺失映射资源"), title);
  const pid = await page.evaluate(() => document.getElementById("readerFrame").dataset.pageId);
  check("发现缺失资源时停在当前页（iframe 未切换）", pid === "home", `framePage=${pid}`);
  const failedStatus = await page.getAttribute('#tocList .toc-item[data-page-id="missing"]', "data-status");
  check("目录项标记失败状态", failedStatus === "failed", failedStatus);
  const ev = await page.evaluate(() => window.__READER__.getState().events.map((e) => e.type + "|" + e.message));
  check("事件日志记录 nav-blocked", ev.some((s) => s.startsWith("nav-blocked")), ev.find((s) => s.includes("blocked")) || "");
  await shot(page, "02-missing-stays");
}

async function scenarioFaultStays(page) {
  const arm = await api("/__api/fault/arm", { method: "POST", body: JSON.stringify({ rules: [{ target: "page:quickstart", status: 503, reason: "E2E injected quickstart failure 503", times: 1 }] }) });
  check("Go 响应服务可武装失败响应", arm.status === 200 && arm.body.ok === true, `status=${arm.status}`);
  await page.locator('#tocList .toc-item[data-page-id="quickstart"]').click();
  await page.waitForSelector("#noticeBanner:not([hidden])", { timeout: 5000 });
  const text = await page.textContent("#noticeText");
  check("注入 503 后导航被阻止并展示响应原因", text.includes("E2E injected quickstart failure"), text.slice(0, 160));
  const pid = await page.evaluate(() => document.getElementById("readerFrame").dataset.pageId);
  check("故障响应下仍停在原页面", pid === "home", `framePage=${pid}`);
  await api("/__api/fault/reset", { method: "POST", body: "{}" });
  await page.locator('#tocList .toc-item[data-page-id="quickstart"]').click();
  const qs = await frameFor(page, /__pack\/page\/quickstart/);
  await qs.waitForLoadState("domcontentloaded");
  await page.waitForSelector('#resultCompare[data-state="agreed"]', { timeout: 6000 });
  check("重置故障后 quickstart 可正常打开且两处结果一致", true);
}

async function scenarioBoundaryLab(page) {
  await page.locator('#tocList .toc-item[data-page-id="security"]').click();
  const lab = await frameFor(page, /__pack\/page\/security/);
  await lab.waitForLoadState("domcontentloaded");
  await lab.waitForSelector("#lab-log", { timeout: 5000 });

  await lab.locator("#lab-top").click();
  await sleep(700);
  await lab.locator("#lab-storage").click();
  await sleep(400);
  await lab.locator("#lab-unmapped").click();
  await sleep(1400);
  await lab.locator("#lab-external-fetch").click();
  await sleep(900);
  await lab.locator("#lab-external-img").click();
  await sleep(1600);
  await lab.locator("#lab-crash").click();
  await sleep(900);

  const topUrl = page.url();
  check("内容页跳出边界被阻止（顶层地址不变）", topUrl === `${BASE}/`, topUrl);

  const events = await page.evaluate(() => window.__READER__.getState().events.map((e) => `${e.type}|${e.message}`));
  check("宿主记录 boundary-blocked 越界事件", events.some((s) => s.startsWith("boundary-blocked|")), events.find((s) => s.includes("boundary")) || "");
  check("内容页崩溃上报 content-error 且宿主继续运行", events.some((s) => s.startsWith("content-error|")), events.find((s) => s.includes("content-error")) || "");
  check("宿主存储完整性校验事件存在", events.some((s) => s.startsWith("storage-check|")), "");

  const pwned = await page.evaluate(() => localStorage.getItem("reader.host.pwned"));
  check("内容页无法污染宿主 localStorage", pwned === null, `pwned=${pwned}`);

  const audit = await api("/__api/audit");
  const denies = (audit.body?.events || []).filter((e) => e.kind === "mapping-deny" && String(e.target).includes("secret/outside.txt"));
  check("网关审计记录未映射路径拒绝", denies.length > 0, `denies=${denies.length}`);
  await shot(page, "03-boundary-lab");
}

async function scenarioLateConflict(page) {
  await page.locator('#tocList .toc-item[data-page-id="late"]').click();
  const lateFrame = await frameFor(page, /__pack\/page\/late/);
  await lateFrame.waitForLoadState("domcontentloaded");
  await page.waitForSelector('#resultCompare[data-state="agreed"]', { timeout: 9000 });
  check("默认健康时两处结果一致", true);

  await page.click("#lateDemoBtn");
  await page.waitForSelector('#resultCompare[data-state="conflict"]', { timeout: 9000 });
  const state = await page.getAttribute("#resultCompare", "data-state");
  check("迟到不一致到达后对照区进入 conflict", state === "conflict", state);
  const localReason = (await page.textContent("#localReason")) || "";
  const lateReason = (await page.textContent("#lateReason")) || "";
  check("左侧并列展示本地映射原因", localReason.includes("映射命中"), localReason.slice(0, 120));
  check("右侧并列展示迟到结果原因", lateReason.includes("不一致") || lateReason.includes("503"), lateReason.slice(0, 160));
  const localVisible = await page.locator('[data-result-card="local"]').isVisible();
  const lateVisible = await page.locator('[data-result-card="late"]').isVisible();
  check("两张结果卡片并列可见", localVisible && lateVisible, `local=${localVisible} late=${lateVisible}`);
  const verdict = (await page.textContent("#compareVerdict")) || "";
  check("对照结论声明并列展示且不自动覆盖", verdict.includes("并列展示"), verdict.trim());
  const badge = (await page.textContent("#compareBadge")) || "";
  check("对照徽章显示不一致", badge.includes("不一致"), badge.trim());
  await page.locator("#resultCompare").screenshot({ path: path.join(OUT, "04-late-conflict.png") }).catch(() => {});
  await shot(page, "04-late-conflict-full");
}

async function scenarioStaleLateDropped(page) {
  await page.locator('#tocList .toc-item[data-page-id="home"]').click();
  await frameFor(page, /__pack\/page\/home/);
  await sleep(300);
  await api("/__api/fault/arm", {
    method: "POST",
    body: JSON.stringify({ rules: [{ target: "late:late", status: 503, reason: "E2E stale late result", times: 1, delayMs: 2500 }] }),
  });
  await page.locator('#tocList .toc-item[data-page-id="late"]').click();
  await frameFor(page, /__pack\/page\/late/);
  await sleep(700);
  await page.locator('#tocList .toc-item[data-page-id="home"]').click();
  await frameFor(page, /__pack\/page\/home/);
  await sleep(3200);

  const events = await page.evaluate(() => window.__READER__.getState().events.map((e) => `${e.type}|${e.message}`));
  check("迟到结果在页面切换后到达被丢弃并记录", events.some((s) => s.startsWith("late-dropped|")), events.find((s) => s.includes("late-dropped")) || "");
  await page.waitForSelector('#resultCompare[data-state="agreed"]', { timeout: 5000 });
  const cmpState = await page.getAttribute("#resultCompare", "data-state");
  check("当前页对照不受旧迟到结果污染", cmpState === "agreed", cmpState);
  await api("/__api/fault/reset", { method: "POST", body: "{}" });
  await shot(page, "05-stale-dropped");
}

async function scenarioConsoleUi(page) {
  await page.click("#toggleConsoleBtn");
  await page.waitForSelector("#testConsole:not([hidden])", { timeout: 3000 });
  check("测试控制台可展开", true);
  await page.click('.console-tabs .tab[data-tab="audit"]');
  await page.waitForSelector("#auditLog li", { timeout: 5000 });
  const auditItems = await page.locator("#auditLog li").count();
  check("网关审计面板列出事件", auditItems > 0, `items=${auditItems}`);
  await page.click('.console-tabs .tab[data-tab="events"]');
  await sleep(300);
  const eventItems = await page.locator("#eventLog li").count();
  check("宿主事件面板列出事件", eventItems > 0, `items=${eventItems}`);
  await page.click("#consoleCloseBtn");
  await page.waitForSelector("#testConsole", { state: "hidden", timeout: 3000 });
  check("测试控制台可收起", true);
}

if (require.main === module) main();
module.exports = { check, results };
