// 策略中心真实浏览器端到端自检（可选，需 Playwright 与已启动的 Go 服务）。
// 运行：先 `go run .`（默认 :18088），再 `node test/e2e.mjs`
// 可用 BASE_URL / CHROME_BIN 覆盖。
let chromium;
try {
  ({ chromium } = await import("playwright"));
} catch {
  ({ chromium } = await import("/home/hj/pwtest/node_modules/playwright-core/index.mjs"));
}

const BASE = process.env.BASE_URL || "http://127.0.0.1:18088/";
const CHROME = process.env.CHROME_BIN ||
  "/home/hj/.cache/ms-playwright/chromium-1255/chrome-linux64/chrome";

const results = [];
function check(name, cond, extra = "") {
  results.push({ name, ok: Boolean(cond) });
  console.log(`${cond ? "PASS" : "FAIL"} - ${name}${extra ? " :: " + extra : ""}`);
}

// 预检：服务未启动时优雅跳过（核心测试以 go test 与 test/smoke.js 为准）。
try {
  const health = await fetch(BASE + "api/health", { signal: AbortSignal.timeout(2000) });
  if (!health.ok) throw new Error("health status " + health.status);
} catch (e) {
  console.log(`SKIP - 未检测到 ${BASE} 上的策略中心服务（${e.message}）。请先运行 \`go run .\`。`);
  process.exit(0);
}

const browser = await chromium.launch({
  executablePath: CHROME,
  headless: true,
  args: ["--no-sandbox", "--disable-dev-shm-usage", "--disable-gpu"],
});
const context = await browser.newContext({ viewport: { width: 1440, height: 980 } });
const page = await context.newPage();
const jsErrors = [];
const unexpectedConsoleErrors = [];
page.on("pageerror", (e) => jsErrors.push("PAGEERROR: " + e.message));
page.on("console", (m) => {
  if (m.type() !== "error") return;
  const text = m.text();
  // 步骤 4 故意注入的 500 故障会被浏览器记为资源加载错误，属预期。
  if (/status of 500/.test(text) || /SIMULATED_FAILURE/.test(text)) return;
  unexpectedConsoleErrors.push("CONSOLE: " + text);
});
const externalRequests = [];
page.on("request", (req) => {
  const u = req.url();
  if (/^https?:\/\//.test(u) && !u.startsWith(BASE)) externalRequests.push(u);
});

try {
  await page.goto(BASE, { waitUntil: "domcontentloaded" });
  await page.waitForSelector("#embedList .embed-card", { timeout: 8000 });
  await page.waitForTimeout(900); // 等待 650ms 健康/引导与渲染稳定

  // 1. 初始结构与四类嵌入编号。
  const cardIds = await page.locator("#embedList .embed-card").evaluateAll((ns) => ns.map((n) => n.dataset.embedId));
  check("渲染 5 个嵌入卡片", cardIds.length === 5, cardIds.join(","));
  check("覆盖四类嵌入编号", ["EMB-001", "EMB-002", "EMB-003", "EMB-004", "EMB-005"].every((id) => cardIds.includes(id)));
  check("EMB-005 来源冲突初始即静态占位",
    await page.getAttribute("#card-EMB-005", "data-state") === "placeholder");
  for (const id of ["EMB-001", "EMB-002", "EMB-003", "EMB-004"]) {
    check(`${id} 初始执行中`, await page.getAttribute(`#card-${id}`, "data-state") === "active");
  }
  const conflictText = await page.locator("#conflictSummary").innerText();
  check("冲突摘要定位 EMB-005", conflictText.includes("EMB-005") && conflictText.includes("SOURCE_NOT_ALLOWED") === false ? conflictText.includes("EMB-005") : conflictText.includes("EMB-005"));
  check("页面加载无外部网络请求", externalRequests.length === 0, externalRequests.join(","));

  // 2. 冲突定位按钮滚动并高亮卡片。
  await page.locator("#conflictSummary .conflict-row .btn-locate").first().click();
  await page.waitForSelector("#card-EMB-005.flash", { timeout: 3000 });
  check("定位按钮为 EMB-005 卡片加 flash", true);

  // 3. 关闭 EMB-004 执行权限：先静止再占位，且只影响该卡片。
  await page.uncheck('#card-EMB-004 input[data-perm="execute"]');
  await page.click('#card-EMB-004 button.btn-save');
  await page.waitForSelector('#card-EMB-004[data-state="freezing"]', { timeout: 4000 });
  check("关闭权限后先进入静止中", true);
  await page.waitForFunction(() => document.querySelector("#card-EMB-004")?.dataset.state === "placeholder", null, { timeout: 5000 });
  const placeholderText = await page.locator("#card-EMB-004 .static-placeholder").innerText();
  check("静止后替换为 EMB-004 独立降级文本占位", placeholderText.includes("协作看板已降级"));
  check("无关 EMB-001 仍执行中", await page.getAttribute("#card-EMB-001", "data-state") === "active");
  const firstEntry = page.locator("#resultList .result-entry").first();
  await firstEntry.waitFor({ state: "visible" });
  check("首条结果为独立成功记录", await firstEntry.getAttribute("class").then((c) => c.includes("status-success")));
  check("成功条目列出 EMB-004", (await firstEntry.innerText()).includes("EMB-004"));
  check("台账出现 1 条副作用", await page.locator("#effectLedger .ledger-item").count() === 1);

  // 4. 故障注入 -> 失败条目独立；切回正常后重试产生新条目且复用 actionId。
  await page.selectOption("#simMode", "fail");
  await page.click('#card-EMB-002 button.btn-save');
  await page.waitForSelector("#resultList .result-entry.status-failed", { timeout: 5000 });
  const entries = page.locator("#resultList .result-entry");
  check("失败动作生成独立失败条目", await entries.count() === 2);
  check("首条成功记录状态未被覆盖", (await firstEntry.getAttribute("class")).includes("status-success"));
  const failedActionId = await page.locator("#resultList .result-entry.status-failed").first().getAttribute("data-action-id");
  await page.selectOption("#simMode", "ok");
  await page.click("#resultList .result-entry.status-failed .retry-btn");
  await page.waitForFunction((aid) => {
    const els = [...document.querySelectorAll("#resultList .result-entry")];
    const last = els[els.length - 1];
    return last && last.classList.contains("status-success") && last.dataset.actionId === aid && last.dataset.attempt === "2";
  }, failedActionId, { timeout: 6000 });
  check("重试条目复用同一 actionId 且尝试序号=2", true);
  check("原失败条目保持失败态", await page.locator("#resultList .result-entry.status-failed").count() >= 1);
  check("EMB-002 台账副作用仅一条",
    await page.locator("#effectLedger .ledger-item", { hasText: "EMB-002" }).count() === 1);

  // 5. 导入样例：整表替换、开关来自导入文档、隔离横幅出现。
  await page.click("#loadImportSampleBtn");
  await page.waitForSelector("#card-EMB-203", { timeout: 6000 });
  await page.waitForTimeout(400);
  const importedIds = await page.locator("#embedList .embed-card").evaluateAll((ns) => ns.map((n) => n.dataset.embedId));
  check("导入后仅含 EMB-201/202/203", importedIds.length === 3 && ["EMB-201", "EMB-202", "EMB-203"].every((id) => importedIds.includes(id)), importedIds.join(","));
  check("导入文档 iframe 开关同步为关闭", await page.isChecked("#iframeSwitch") === false);
  const banner = await page.locator("#isolationBanner").innerText();
  check("隔离横幅声明未继承宿主旧权限", banner.includes("未继承宿主旧权限") && banner.includes("宿主"));
  check("导入 EMB-203 按自带开关静态占位", await page.getAttribute("#card-EMB-203", "data-state") === "placeholder");
  check("导入 EMB-202 自带 execute=false 静态", await page.getAttribute("#card-EMB-202", "data-state") === "placeholder");
  check("导入结果条目定位 EMB-203 冲突", (await page.locator("#resultList .result-entry").last().innerText()).includes("EMB-203"));
  check("导入全程无外部请求", externalRequests.length === 0, externalRequests.join(","));

  // 6. 刷新回到种子，修正 EMB-005 来源冲突 -> 恢复执行，冲突清零。
  await page.reload({ waitUntil: "domcontentloaded" });
  await page.waitForSelector("#embedList .embed-card", { timeout: 8000 });
  await page.fill('#card-EMB-005 textarea[data-field="sources"]', "https://stats.thirdparty.example.org");
  await page.click('#card-EMB-005 button.btn-save');
  await page.waitForFunction(() => document.querySelector("#card-EMB-005")?.dataset.state === "active", null, { timeout: 6000 });
  await page.waitForFunction(() => document.querySelector("#conflictSummary .conflict-ok"), null, { timeout: 3000 });
  check("修正来源后 EMB-005 恢复执行且冲突摘要清零", true);

  // 7. 文档级关闭 iframe：EMB-004 两阶段降级，非 iframe 不受影响。
  await page.uncheck("#iframeSwitch");
  await page.waitForSelector('#card-EMB-004[data-state="freezing"]', { timeout: 5000 });
  await page.waitForFunction(() => document.querySelector("#card-EMB-004")?.dataset.state === "placeholder", null, { timeout: 5000 });
  check("文档关闭 iframe 后 EMB-004 静止→占位", true);
  check("EMB-001 视频嵌入不受 iframe 开关影响", await page.getAttribute("#card-EMB-001", "data-state") === "active");
  check("EMB-002 代码嵌入不受 iframe 开关影响", await page.getAttribute("#card-EMB-002", "data-state") === "active");
  const switchEntry = await page.locator("#resultList .result-entry").last().innerText();
  check("开关操作结果定位 iframe 编号 EMB-004/EMB-005", switchEntry.includes("EMB-004") && switchEntry.includes("EMB-005"));
  check("最终仍无外部请求", externalRequests.length === 0, externalRequests.join(","));

  await page.screenshot({ path: "/tmp/pc-e2e-final.png", fullPage: true });
  check("浏览器无未捕获 JS 异常", jsErrors.length === 0, jsErrors.slice(0, 3).join(" | "));
  check("无意外控制台错误（预期的注入 500 已过滤）", unexpectedConsoleErrors.length === 0, unexpectedConsoleErrors.slice(0, 3).join(" | "));
} catch (e) {
  check("E2E 异常: " + e.message, false, e.stack?.split("\n")[1] || "");
  await page.screenshot({ path: "/tmp/pc-e2e-error.png", fullPage: true }).catch(() => {});
} finally {
  await browser.close();
}

const failed = results.filter((r) => !r.ok);
console.log(`\n${results.length - failed.length}/${results.length} 项通过`);
process.exit(failed.length ? 1 : 0);
