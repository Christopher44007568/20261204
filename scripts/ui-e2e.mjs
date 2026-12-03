#!/usr/bin/env node
// Playwright 页面验收：驱动真实浏览器走通出版物受理全链路，
// 断言 testid 状态、即时更新、补充重开、过期回调留痕、源删除后保存结果、
// 待处理区二次确认清理与提交清单一致性，并输出关键截图供页面比较。
// 用法：BASE_URL=http://127.0.0.1:18036 node scripts/ui-e2e.mjs
import assert from "node:assert/strict";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { createRequire } from "node:module";

const require = createRequire(import.meta.url);
function loadPlaywright() {
  const candidates = [
    "playwright-core",
    "/home/hj/tmp-diff-e2e/node_modules/playwright-core",
    "/home/hj/pwtest/node_modules/playwright-core",
    "/home/hj/userfeedback2/uid5-0028/node_modules/playwright-core",
  ];
  let lastErr;
  for (const candidate of candidates) {
    try {
      const mod = require(candidate);
      if (mod && mod.chromium) return mod;
    } catch (err) {
      lastErr = err;
    }
  }
  throw new Error(`无法加载 playwright-core: ${lastErr && lastErr.message}`);
}
const { chromium } = loadPlaywright();

const BASE = process.env.BASE_URL || "http://127.0.0.1:18036";
const REPO_ROOT = path.resolve(path.dirname(new URL(import.meta.url).pathname), "..");
const SHOT_DIR = path.join(REPO_ROOT, "artifacts", "screenshots");
fs.mkdirSync(SHOT_DIR, { recursive: true });

const CHROME_CANDIDATES = [
  process.env.CHROME_PATH,
  "/home/hj/.cache/ms-playwright/chromium-1255/chrome-linux64/chrome",
  "/home/hj/.cache/ms-playwright/chromium-1234/chrome-linux64/chrome",
].filter(Boolean);
const executablePath = CHROME_CANDIDATES.find((p) => fs.existsSync(p)) || undefined;

const results = [];
function check(name, cond, extra = "") {
  results.push({ name, ok: Boolean(cond) });
  console.log(`${cond ? "PASS" : "FAIL"}  ${name}${extra ? ` — ${extra}` : ""}`);
}

const browser = await chromium.launch({
  executablePath,
  headless: true,
  args: ["--no-sandbox", "--disable-dev-shm-usage", "--force-color-profile=srgb"],
});
const page = await browser.newPage({ viewport: { width: 1440, height: 1000 } });
const consoleErrors = [];
page.on("console", (msg) => { if (msg.type() === "error") consoleErrors.push(msg.text()); });
page.on("pageerror", (err) => consoleErrors.push(`pageerror: ${err.message}`));

const tempFiles = [];
function makePdf(name, content) {
  const p = path.join(os.tmpdir(), `pubui-${Date.now()}-${name}`);
  fs.writeFileSync(p, `%PDF-1.4\n${content}\n`);
  tempFiles.push(p);
  return p;
}

try {
  await page.goto(`${BASE}/?case=PUB-2026-0035`, { waitUntil: "networkidle", timeout: 15000 });
  await page.waitForSelector('[data-testid="publication-stage"] [data-testid="article-type-select"]', { timeout: 10000 });
  await page.waitForFunction(() => document.querySelector('[data-testid="case-id"]')?.textContent?.includes("PUB-2026-0035"));

  // 初始状态
  check("初始案例号与文章类型", await page.textContent('[data-testid="case-id"]').then((t) => t.includes("PUB-2026-0035")));
  check("初始缺必需附件 4 项", (await page.textContent('[data-testid="missing-attachment-count"]')).trim() === "4");
  check("初始清单缺项总数 6", (await page.textContent('[data-testid="missing-count"]')).trim() === "6");
  const flag0 = await page.getAttribute('[data-testid="submittable-flag"]', "data-state");
  check("初始不可提交（data-state=blocked）", flag0 === "blocked", flag0);
  check("提交按钮初始禁用", await page.isDisabled('[data-testid="submit-btn"]'));
  await page.screenshot({ path: path.join(SHOT_DIR, "01-initial.png"), fullPage: true });

  // 案例切换器可切到第二张受理单再切回
  await page.selectOption('[data-testid="case-select"]', "PUB-2026-0036");
  await page.waitForFunction(() => document.querySelector('[data-testid="case-id"]')?.textContent?.includes("PUB-2026-0036"));
  check("案例切换到 PUB-2026-0036 且类型为读者来信",
    (await page.inputValue('[data-testid="article-type-select"]')) === "letter");
  await page.selectOption('[data-testid="case-select"]', "PUB-2026-0035");
  await page.waitForFunction(() => document.querySelector('[data-testid="case-id"]')?.textContent?.includes("PUB-2026-0035"));

  // 上传两个缺失附件（真实文件选择），清单即时更新
  const ethicsFile = makePdf("ethics-ui.pdf", "ethics ui bytes");
  const coiFile = makePdf("coi-ui.pdf", "coi ui bytes");
  await page.setInputFiles('[data-testid="upload-input-ethics_approval"]', ethicsFile);
  await page.waitForFunction(() => document.querySelector('[data-testid="slot-status-ethics_approval"]')?.textContent?.includes("已上传"));
  check("补充伦理批件后缺附件计数 4→3", (await page.textContent('[data-testid="missing-attachment-count"]')).trim() === "3");
  check("伦理声明行变为需重新确认（stale）",
    (await page.textContent('[data-testid="decl-state-decl_ethics"]')).includes("重新确认"));

  await page.setInputFiles('[data-testid="upload-input-conflict_interest"]', coiFile);
  await page.waitForFunction(() => document.querySelector('[data-testid="slot-status-conflict_interest"]')?.textContent?.includes("已上传"));
  check("补充利益冲突表后缺附件计数 3→2", (await page.textContent('[data-testid="missing-attachment-count"]')).trim() === "2");
  check("利益冲突声明行变为需重新确认（stale）",
    (await page.textContent('[data-testid="decl-state-decl_conflict"]')).includes("重新确认"));
  await page.screenshot({ path: path.join(SHOT_DIR, "02-uploaded.png"), fullPage: true });

  // 提交补充材料：只重开依赖缺失附件的声明
  await page.click('[data-testid="submit-supplement-btn"]');
  await page.waitForFunction(() => /重开 decl_ethics/.test(document.querySelector('[data-testid="last-round"]')?.textContent || ""));
  check("补充轮次记录重开 decl_ethics/decl_conflict",
    (await page.textContent('[data-testid="last-round"]')).includes("decl_conflict"));
  check("decl_ethics 行状态 reopened",
    (await page.getAttribute('[data-testid="decl-row-decl_ethics"]', "data-state")) === "reopened");
  check("decl_conflict 行状态 reopened",
    (await page.getAttribute('[data-testid="decl-row-decl_conflict"]', "data-state")) === "reopened");
  check("无依赖的原创声明保持 confirmed 且按钮禁用",
    (await page.getAttribute('[data-testid="decl-row-decl_originality"]', "data-state")) === "confirmed"
    && await page.isDisabled('[data-testid="decl-confirm-decl_originality"]'));
  await page.screenshot({ path: path.join(SHOT_DIR, "03-supplement-reopen.png"), fullPage: true });

  // 重新确认两条被重开的声明
  await page.click('[data-testid="decl-confirm-decl_ethics"]');
  await page.waitForFunction(() => document.querySelector('[data-testid="decl-state-decl_ethics"]')?.textContent?.includes("已确认"));
  await page.click('[data-testid="decl-confirm-decl_conflict"]');
  await page.waitForFunction(() => document.querySelector('[data-testid="decl-state-decl_conflict"]')?.textContent?.includes("已确认"));
  check("两条声明重新确认后徽章为已确认",
    (await page.textContent('[data-testid="decl-state-decl_ethics"]')).includes("已确认")
    && (await page.textContent('[data-testid="decl-state-decl_conflict"]')).includes("已确认"));

  // 过期回调：安排延迟回调 → 关闭环节 → 重新进入 → 旧回调丢弃并留痕
  await page.click('[data-testid="dev-stale-callback"]');
  await page.waitForTimeout(150);
  await page.click('[data-testid="close-stage"]');
  await page.waitForSelector('[data-testid="stage-closed"]:not(.hidden)', { timeout: 5000 });
  check("关闭后显示环节关闭屏", await page.isVisible('[data-testid="reenter-stage"]'));
  await page.click('[data-testid="reenter-stage"]');
  await page.waitForSelector('[data-testid="publication-stage"]', { timeout: 5000 });
  await page.waitForFunction(() => document.querySelector('[data-testid="case-id"]')?.textContent?.includes("PUB-2026-0035"));
  await page.waitForTimeout(2100); // 超过 1.5s 延迟回调
  const staleTraces = await page.locator('[data-testid="trace-stale"]').count();
  check("旧 epoch 延迟回调被丢弃并在留痕面板记录", staleTraces >= 1, `stale traces=${staleTraces}`);
  const staleText = await page.locator('[data-testid="trace-stale"]').first().textContent();
  check("留痕内容指向模拟延迟回调", staleText.includes("模拟延迟回调"), staleText.slice(0, 80));
  const epochText = await page.textContent('[data-testid="stage-epoch"]');
  check("会话 epoch 已前进", /epoch=[23]/.test(epochText), epochText);
  await page.screenshot({ path: path.join(SHOT_DIR, "04-stale-trace.png"), fullPage: true });

  // 源对象删除：页面必须就是保存结果；刷新重进依然如此
  await page.click('[data-testid="dev-delete-source"]');
  await page.waitForSelector('[data-testid="source-deleted-banner"]', { timeout: 8000 });
  check("源删除后出现保存结果横幅",
    (await page.textContent('[data-testid="source-deleted-banner"]')).includes("已保存的受理结果"));
  const titleBeforeReload = await page.textContent('[data-testid="case-title"]');
  await page.reload({ waitUntil: "networkidle" });
  await page.waitForSelector('[data-testid="source-deleted-banner"]', { timeout: 10000 });
  check("刷新/重进后源删除横幅仍在（持久化保存结果）", true);
  check("刷新后标题与保存一致", (await page.textContent('[data-testid="case-title"]')) === titleBeforeReload);
  check("刷新后种子稿件版本仍在",
    (await page.textContent('[data-testid="version-list-manuscript"]')).includes("manuscript-linxiao-v1.pdf"));
  check("刷新后补充的伦理附件版本仍在",
    (await page.textContent('[data-testid="version-list-ethics_approval"]')).includes("ethics-ui.pdf"));
  await page.screenshot({ path: path.join(SHOT_DIR, "05-source-deleted-reload.png"), fullPage: true });

  // 切到综述：伦理批件不再适用 → 待处理区；其余材料齐备 → 可提交
  await page.selectOption('[data-testid="article-type-select"]', "review");
  await page.waitForSelector('[data-testid="pending-item-pend-1"]', { timeout: 8000 });
  check("切换综述后伦理附件进入待处理区",
    (await page.textContent('[data-testid="pending-item-pend-1"]')).includes("ethics_approval"));
  await page.waitForFunction(() => document.querySelector('[data-testid="submittable-flag"]')?.getAttribute("data-state") === "ready");
  check("综述路径材料齐备后即时变为可提交",
    (await page.getAttribute('[data-testid="submittable-flag"]', "data-state")) === "ready");
  check("提交按钮已启用", await page.isEnabled('[data-testid="submit-btn"]'));
  await page.screenshot({ path: path.join(SHOT_DIR, "06-review-pending-ready.png"), fullPage: true });

  // 待处理区两步确认清理
  await page.click('[data-testid="pending-cleanup-pend-1"]');
  await page.waitForSelector('[data-testid="pending-cleanup-confirm-pend-1"]', { timeout: 5000 });
  check("点击清理后出现二次确认", await page.isVisible('[data-testid="pending-cleanup-confirm-pend-1"]'));
  await page.click('[data-testid="pending-cleanup-confirm-pend-1"]');
  await page.waitForSelector('[data-testid="pending-empty"]', { timeout: 8000 });
  check("确认清理后待处理区为空", (await page.locator('[data-testid="pending-item-pend-1"]').count()) === 0);

  // 提交成功：清单与最终材料集合一致
  await page.click('[data-testid="submit-btn"]');
  await page.waitForSelector('[data-testid="submission-success"]', { timeout: 10000 });
  const subId = await page.textContent('[data-testid="submission-id"]');
  check("提交成功并生成受理编号", /SUB-/.test(subId), subId);
  const manifestText = await page.textContent('[data-testid="manifest-list"]');
  check("最终材料含 manuscript/cover/conflict",
    manifestText.includes("稿件正文") && manifestText.includes("投稿信") && manifestText.includes("利益冲突"));
  check("最终材料不含已隔离清理的 ethics", !manifestText.includes("伦理审查批件"));
  check("提交后提交按钮禁用", await page.isDisabled('[data-testid="submit-btn"]'));
  await page.screenshot({ path: path.join(SHOT_DIR, "07-submitted.png"), fullPage: true });

  check("浏览器无 console/page 错误", consoleErrors.length === 0, consoleErrors.slice(0, 5).join(" | "));
} catch (err) {
  check("UI 流程未抛异常", false, String(err && err.stack ? err.stack.split("\n").slice(0, 3).join(" ") : err));
  await page.screenshot({ path: path.join(SHOT_DIR, "error.png"), fullPage: true }).catch(() => {});
} finally {
  await browser.close();
  for (const f of tempFiles) fs.rmSync(f, { force: true });
}

const failed = results.filter((r) => !r.ok);
console.log(`\n${results.length - failed.length}/${results.length} UI checks passed; screenshots in ${SHOT_DIR}`);
process.exit(failed.length ? 1 : 0);
