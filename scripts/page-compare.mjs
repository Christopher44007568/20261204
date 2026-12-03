#!/usr/bin/env node
// 页面比较辅助：并发请求 Go 处理器，按请求把输出落盘到 artifacts/compare/<request-id>，
// 验证同一份页面/状态在并发下输出一致，且每个请求拥有隔离的日志记录。
// 用法：BASE_URL=http://127.0.0.1:18035 node scripts/page-compare.mjs
import fs from "node:fs";
import path from "node:path";
import assert from "node:assert/strict";

const BASE = process.env.BASE_URL || "http://127.0.0.1:18035";
const CASE_ID = process.env.CASE_ID || "PUB-2026-0035";
const CONCURRENCY = Number(process.env.CONCURRENCY || 12);
const REPO_ROOT = path.resolve(path.dirname(new URL(import.meta.url).pathname), "..");
const OUT_DIR = path.join(REPO_ROOT, "artifacts", "compare");
fs.mkdirSync(OUT_DIR, { recursive: true });

function normJson(value) {
  if (value && typeof value === "object") {
    if (Array.isArray(value)) return value.map(normJson);
    const out = {};
    for (const [k, v] of Object.entries(value)) {
      // 每次计算的生成时间戳不参与页面一致性比较
      if (k === "generated_at") continue;
      out[k] = normJson(v);
    }
    return out;
  }
  return value;
}

async function oneRequest(kind, i) {
  const rid = `cmp-${kind}-${String(i).padStart(2, "0")}-${Math.random().toString(36).slice(2, 6)}`;
  const url = kind === "html" ? `${BASE}/` : `${BASE}/api/cases/${CASE_ID}`;
  const res = await fetch(url, { headers: { "X-Request-Id": rid } });
  const text = await res.text();
  const file = path.join(OUT_DIR, `${rid}.${kind === "html" ? "html" : "json"}`);
  fs.writeFileSync(file, kind === "json" ? JSON.stringify(JSON.parse(text), null, 2) : text);
  return { rid, kind, status: res.status, text, file };
}

async function main() {
  const tasks = [];
  for (let i = 0; i < CONCURRENCY; i++) {
    tasks.push(oneRequest("html", i));
    tasks.push(oneRequest("json", i));
  }
  const results = await Promise.all(tasks);

  const htmls = results.filter((r) => r.kind === "html");
  const jsons = results.filter((r) => r.kind === "json");
  const htmlBaseline = htmls[0].text;
  const htmlSame = htmls.every((r) => r.status === 200 && r.text === htmlBaseline);

  const jsonBaseline = JSON.stringify(normJson(JSON.parse(jsons[0].text)));
  const jsonSame = jsons.every((r) => r.status === 200 &&
    JSON.stringify(normJson(JSON.parse(r.text))) === jsonBaseline);

  const traceRes = await (await fetch(`${BASE}/api/debug/requests?limit=300`)).json();
  const traceById = new Map(traceRes.requests.map((r) => [r.id, r]));
  const isolated = results.every((r) => {
    const rec = traceById.get(r.rid);
    return rec && rec.status === r.status && Array.isArray(rec.lines) && rec.lines.length >= 2;
  });

  const summary = {
    base: BASE, case_id: CASE_ID, concurrency: CONCURRENCY,
    requests: results.length,
    html_byte_identical: htmlSame,
    json_normalized_identical: jsonSame,
    per_request_isolated_trace: isolated,
    outputs_dir: OUT_DIR,
    request_ids: results.map((r) => r.rid),
  };
  fs.writeFileSync(path.join(OUT_DIR, "summary.json"), JSON.stringify(summary, null, 2));
  console.log(JSON.stringify(summary, null, 2));

  assert.ok(htmlSame, "并发 GET / 输出必须逐字节一致");
  assert.ok(jsonSame, "并发 GET 案例快照（归一化时间戳）必须一致");
  assert.ok(isolated, "每个请求必须有独立的隔离日志记录");
  console.log(`\npage-compare PASS：${results.length} 个并发请求输出已按请求保存到 ${OUT_DIR}`);
}

main().catch((err) => {
  console.error("page-compare FAIL:", err);
  process.exit(1);
});
