// Optional browser acceptance test for the iframe protocol bench.
//
// Prerequisites:
//   1. Start the server:  go run .   (serves http://127.0.0.1:18014)
//   2. Install Playwright: npm i -D playwright && npx playwright install chromium
//      (or set PLAYWRIGHT_MODULE to a directory containing playwright)
//   3. Run:  node tests/e2e-scenarios.cjs
//
// Environment overrides: BENCH_URL, CHROME_PATH.
'use strict';

const path = require('node:path');

function loadPlaywright() {
  const candidates = [
    process.env.PLAYWRIGHT_MODULE && path.join(process.env.PLAYWRIGHT_MODULE, 'playwright'),
    'playwright',
    'playwright-core',
    '/home/hj/pwtest/node_modules/playwright',
    '/home/hj/tmp-diff-e2e/node_modules/playwright-core',
  ].filter(Boolean);
  let lastError;
  for (const candidate of candidates) {
    try {
      return require(candidate);
    } catch (err) {
      lastError = err;
    }
  }
  throw new Error(`无法加载 playwright/playwright-core：${lastError?.message ?? lastError}`);
}

const { chromium } = loadPlaywright();
const BASE = process.env.BENCH_URL || 'http://127.0.0.1:18014/';
const CHROME = process.env.CHROME_PATH || undefined;

const failures = [];
function check(name, cond, detail = '') {
  console.log(`${cond ? 'PASS' : 'FAIL'}  ${name}${detail ? `  — ${detail}` : ''}`);
  if (!cond) failures.push(`${name} ${detail}`);
}

(async () => {
  const browser = await chromium.launch({
    headless: true,
    ...(CHROME ? { executablePath: CHROME } : {}),
    args: ['--no-sandbox', '--disable-dev-shm-usage'],
  });
  const page = await browser.newPage({ viewport: { width: 1440, height: 1000 } });
  const external = [];
  const pageErrors = [];
  page.on('request', (req) => {
    const host = new URL(req.url()).host;
    if (host && !host.startsWith('127.0.0.1:') && !host.startsWith('localhost:')) external.push(req.url());
  });
  page.on('pageerror', (err) => pageErrors.push(String(err)));

  // waitForFunction(fn, options) convenience wrapper.
  const wff = (fn, ms = 30000) => page.waitForFunction(fn, null, { timeout: ms });

  await page.goto(BASE, { waitUntil: 'networkidle' });
  await wff(() => document.getElementById('serviceStatus').textContent.includes('Go 数据服务在线'));

  await page.click('#btnRunAll');
  await wff(() => document.getElementById('scenarioStatus').textContent.includes('全部场景执行完毕'), 90000);
  const cards = await page.$$eval('[data-run-card]', (els) => els.map((el) => ({
    title: el.querySelector('.run-title')?.textContent?.trim() || '',
    verdict: el.querySelector('.run-head .badge')?.textContent?.trim() || '',
    ok: el.querySelectorAll('.check-chip.ok').length,
    all: el.querySelectorAll('.check-chip').length,
  })));
  check('五个场景全部生成结果', cards.length === 5, `got ${cards.length}`);
  for (const c of cards) check(`场景通过：${c.title}`, c.verdict === '通过' && c.ok === c.all && c.all >= 2, `${c.verdict} ${c.ok}/${c.all}`);

  await page.click('#conclusionHero [data-hero-action="confirm"]');
  await wff(() => document.querySelector('#conclusionHero')?.textContent.includes('当前生效结论 · 最近确认'));
  await page.selectOption('#filterVerdict', 'fail');
  await wff(() => document.querySelector('#runsList')?.textContent.includes('没有符合当前过滤条件'));
  const hero = await page.locator('#conclusionHero').textContent();
  check('过滤为空时英雄区仍显示最近确认结论', hero.includes('当前生效结论 · 最近确认') && hero.includes('协议行为符合预期'));
  await page.click('#btnResetFilters');
  await wff(() => document.querySelectorAll('[data-run-card]').length === 5);
  check('重置过滤恢复完整列表', (await page.locator('#filterStateText').textContent()).includes('显示 5 / 5'));
  const firstDetails = page.locator('[data-run-card] details').first();
  await firstDetails.locator('summary').click();
  await page.waitForTimeout(250);
  check('裁决时间线可展开且不会被列表重渲染关闭', await firstDetails.evaluate((d) => d.open === true));

  await page.click('.nav-item[data-view="schema"]');
  await page.click('#btnLoadStrictV2');
  await wff(() => document.getElementById('compatSummary').textContent.includes('不兼容 4'));
  const legacy = await page.$$eval('#compatBody tr', (trs) => {
    const tr = trs.find((t) => t.textContent.includes('旧协议 v0.9'));
    return tr ? tr.querySelector('.badge')?.textContent?.trim() : null;
  });
  check('旧 v0.9 样例在严格 v2 下不兼容', legacy === '不兼容', legacy);
  await page.click('#btnLoadDefaultSchema');
  await wff(() => {
    const t = document.getElementById('compatSummary').textContent;
    return t.includes('兼容 9') && t.includes('不兼容 0');
  });

  check('无外部网络请求', external.length === 0, external.slice(0, 3).join(','));
  check('无页面异常', pageErrors.length === 0, pageErrors.slice(0, 2).join(' | '));

  await browser.close();
  if (failures.length) { console.error(`\nE2E FAILED: ${failures.length}`); process.exit(1); }
  console.log('\nE2E ALL CHECKS PASSED');
})().catch((err) => { console.error('E2E HARNESS ERROR', err); process.exit(2); });
