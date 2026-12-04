#!/usr/bin/env node
// API 端到端验收：启动 Go 接口桩，断言转换契约、丢弃原因、
// 链接/代码语义隔离、重复转换不加倍转义、作业成功与取消。
// 用法：node scripts/e2e-api.mjs（或 BASE_URL=http://127.0.0.1:18017 node scripts/e2e-api.mjs）
import fs from "node:fs";
import path from "node:path";
import { startServer, createChecks, REPO_ROOT } from "./lib-server.mjs";

const FIXTURE = `<!DOCTYPE html><html><head><title>接口验收</title>
<script>alert(1)</script><style>a{}</style><meta charset="utf-8"><base href="https://b.example/">
</head><body>
<h1>接口 <em>验收</em></h1>
<p><a href="https://example.com/p">安全链接</a> <a href="javascript:alert(1)">危险链接文本</a> <code>c|d</code></p>
<ul><li>一</li><li>二<ul><li>嵌套</li></ul></li></ul>
<ol start="2"><li>甲</li><li>乙</li></ol>
<table><thead><tr><th>列A</th><th>列B</th></tr></thead>
<tbody><tr><td>1</td><td><code>x|y</code></td></tr></tbody></table>
<pre><code class="language-go">const s = "&lt;a href=\\"x\\"&gt;not link&lt;/a&gt; [z](y) **b**"
println(s)</code></pre>
<blockquote>引文</blockquote><hr><img src="/a.png" alt="图">
<div style="display:none">track</div>
<img src="https://t.example/p.gif" width="1" height="1" alt="">
<iframe src="https://f.example"></iframe>
<p onclick="x()">事件</p>
</body></html>`;

const ESCAPE_FIXTURE = `<p>A &amp; B &lt; C</p><p>*x* _y_ [z] \`q\` a\\b</p><p># 标题误判</p>`;

async function post(base, url, body, init = {}) {
  const resp = await fetch(base + url, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
    ...init,
  });
  const json = await resp.json().catch(() => null);
  return { status: resp.status, json };
}

async function main() {
  const checks = createChecks();
  let server;
  const base = process.env.BASE_URL || "";
  if (!base) {
    server = await startServer();
    console.log(`[e2e-api] 服务器已启动 ${server.base}`);
  }
  const origin = base || server.base;

  try {
    const health = await fetch(`${origin}/api/health`).then((r) => r.json());
    checks.check("health 返回 ok 与引擎标识", health.ok === true && /html2md-go-stub/.test(health.engine), JSON.stringify(health));

    const samples = await fetch(`${origin}/api/samples`).then((r) => r.json());
    checks.check("samples 返回至少 2 个样例", Array.isArray(samples.samples) && samples.samples.length >= 2);

    const conv = await post(origin, "/api/convert", { html: FIXTURE });
    checks.check("POST /api/convert 返回 200", conv.status === 200, `status=${conv.status}`);
    const r = conv.json;
    checks.check("响应结构包含 markdown/dropped/sanitizations/stats/fingerprint",
      r && typeof r.markdown === "string" && Array.isArray(r.dropped) && Array.isArray(r.sanitizations) && r.stats && r.fingerprint);

    const md = r.markdown || "";
    checks.check("映射标题/强调", md.includes("# 接口 *验收*"));
    checks.check("映射安全链接", md.includes("[安全链接](https://example.com/p)"));
    checks.check("危险协议不进入 Markdown", !md.includes("javascript:") && md.includes("危险链接文本"));
    checks.check("映射嵌套列表", md.includes("- 二\n  - 嵌套"));
    checks.check("有序列表 start=2", md.includes("2. 甲") && md.includes("3. 乙"));
    checks.check("映射 GFM 表格与代码内管道", md.includes("| 列A | 列B |") && md.includes("| 1 | `x|y` |"));
    checks.check("代码块保持字面量且不映射链接", md.includes("```go") && md.includes("[z](y)") && md.includes("not link") && !md.includes("[not link]"));
    checks.check("映射引用/分隔线/图片", md.includes("> 引文") && md.includes("\n---\n") && md.includes("![图](/a.png)"));
    checks.check("事件属性不泄漏", !md.includes("onclick") && !md.includes("x()"));

    const codes = new Set(r.dropped.map((d) => d.reasonCode));
    for (const code of ["dangerous-script", "dangerous-head-meta", "non-content-style", "unsafe-url-scheme", "invisible-display-none", "tracking-pixel-size", "dangerous-frame"]) {
      checks.check(`丢弃原因包含 ${code}`, codes.has(code));
    }
    checks.check("每条丢弃记录都有 id/reason/path/tag", r.dropped.every((d) => d.id && d.reasonCode && d.reason && d.path && d.tag));
    checks.check("保留 onclick 属性净化记录", r.sanitizations.some((s) => s.reasonCode === "removed-event-handler" && s.attribute === "onclick"));
    checks.check("stats.droppedNodes 与记录一致", r.stats.droppedNodes === r.dropped.length);
    checks.check("链接计数只含安全链接", r.stats.links === 1, `links=${r.stats.links}`);
    checks.check("代码块计数为 1", r.stats.codeBlocks === 1);

    // 重复转换同一输入：结果逐字节一致，且不加倍转义。
    const again = await post(origin, "/api/convert", { html: FIXTURE });
    checks.check("同一输入再次转换结果完全一致", again.json.markdown === md);
    const esc1 = await post(origin, "/api/convert", { html: ESCAPE_FIXTURE });
    const esc2 = await post(origin, "/api/convert", { html: ESCAPE_FIXTURE });
    const emd = esc1.json.markdown;
    checks.check("转义夹具重复转换一致", esc2.json.markdown === emd);
    checks.check("无双重实体转义", !emd.includes("&amp;amp;") && !emd.includes("&lt;lt;"));
    checks.check("特殊字符单次转义", emd.includes("\\*x\\*") && emd.includes("\\_y\\_") && emd.includes("\\[z\\]"));
    checks.check("行首 # 被保护", emd.includes("\\# 标题误判") && esc1.json.stats.headings === 0);

    // 入参校验
    const empty = await post(origin, "/api/convert", { html: "   " });
    checks.check("空 HTML 返回 400 html_required", empty.status === 400 && empty.json.error === "html_required");
    const badJson = await fetch(`${origin}/api/convert`, { method: "POST", headers: { "Content-Type": "application/json" }, body: "{bad" });
    checks.check("非法 JSON 返回 400", badJson.status === 400);

    // 作业成功路径
    const job = await post(origin, "/api/convert/jobs", { html: "<h1>作业</h1>", delayMs: 20 });
    checks.check("创建作业返回 202 与 jobId", job.status === 202 && /^job_/.test(job.json.jobId));
    let doneSnap = null;
    for (let i = 0; i < 60; i += 1) {
      const resp = await fetch(`${origin}/api/convert/jobs/${job.json.jobId}`);
      doneSnap = await resp.json();
      if (["done", "error", "canceled"].includes(doneSnap.status)) break;
      await new Promise((r) => setTimeout(r, 50));
    }
    checks.check("作业轮询到 done 且带结果", doneSnap.status === "done" && doneSnap.result && doneSnap.result.markdown.includes("# 作业"));

    // 作业取消路径（长延迟，取消必须生效且不影响其它请求）
    const longJob = await post(origin, "/api/convert/jobs", { html: "<p>取消我</p>", delayMs: 1500 });
    const cancel = await post(origin, `/api/convert/jobs/${longJob.json.jobId}/cancel`, {});
    checks.check("取消接口返回 canceled", cancel.status === 200 && cancel.json.status === "canceled");
    let cancelSnap = null;
    for (let i = 0; i < 60; i += 1) {
      const resp = await fetch(`${origin}/api/convert/jobs/${longJob.json.jobId}`);
      cancelSnap = await resp.json();
      if (cancelSnap.status === "canceled") break;
      await new Promise((r) => setTimeout(r, 50));
    }
    checks.check("取消后作业终态为 canceled", cancelSnap.status === "canceled");
    const missing = await fetch(`${origin}/api/convert/jobs/job_does_not_exist`);
    checks.check("未知作业返回 404", missing.status === 404);

    const summary = {
      at: new Date().toISOString(),
      base: origin,
      total: checks.results.length,
      failed: checks.failed().map((r) => r.name),
      droppedCodes: [...codes],
    };
    fs.mkdirSync(path.join(REPO_ROOT, "artifacts"), { recursive: true });
    fs.writeFileSync(path.join(REPO_ROOT, "artifacts", "e2e-api-summary.json"), JSON.stringify(summary, null, 2));

    if (checks.failed().length) {
      console.error(`\n[e2e-api] ${checks.failed().length} 项失败`);
      process.exitCode = 1;
    } else {
      console.log(`\n[e2e-api] 全部 ${checks.results.length} 项通过`);
    }
  } finally {
    server?.stop();
  }
}

main().catch((err) => {
  console.error("[e2e-api] 运行异常:", err);
  process.exit(1);
});
