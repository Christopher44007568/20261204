import test from "node:test";
import assert from "node:assert/strict";
import {
  normalizeInput,
  parseURLText,
  removeDotSegments,
  evaluateSample,
  evaluateAll,
  findAffectedSamples,
  seedRules,
  seedSamples,
  sampleImportPackage,
  hostMatches,
  portMatches,
  pathMatches,
} from "../web/js/policy.js";

test("规范化：大小写、默认端口、末尾点、点段归一后语义等价", () => {
  const a = normalizeInput({
    scheme: "https", host: "Example.COM", port: "443", userinfo: "", path: "/a/b/../c",
  });
  const b = normalizeInput({
    scheme: "HTTPS", host: "EXAMPLE.COM.", port: "443", userinfo: "", path: "/a/./c",
  });
  assert.equal(a.canonical, "https://example.com/a/c");
  assert.equal(b.canonical, "https://example.com/a/c");
  assert.equal(a.effectivePort, "443");
  assert.equal(b.effectivePort, "443");
});

test("规范化不变量：等价写法的最终判定与命中顺序完全一致", () => {
  const rules = seedRules();
  const samples = seedSamples();
  const pair = [samples[0], samples[1]];
  const ra = evaluateSample(pair[0], rules, "order");
  const rb = evaluateSample(pair[1], rules, "order");
  assert.equal(ra.normalized.canonical, rb.normalized.canonical);
  assert.equal(ra.final.verdict, rb.final.verdict);
  assert.deepEqual(ra.hits.map((h) => h.ruleId), rb.hits.map((h) => h.ruleId));
  assert.equal(ra.final.verdict, "allow");
});

test("完整 URL 文本拆分与组件输入一致", () => {
  const fromText = parseURLText("https://User@Docs.Example.COM:443/Guide?x=1");
  const norm = normalizeInput(fromText);
  assert.equal(norm.scheme, "https");
  assert.equal(norm.host, "docs.example.com");
  assert.equal(norm.userinfo, "User");
  assert.equal(norm.pathname, "/Guide");
  assert.equal(norm.query, "?x=1");
  assert.equal(norm.canonical, "https://User@docs.example.com/Guide?x=1");
});

test("点段算法覆盖 RFC 样例", () => {
  assert.equal(removeDotSegments("/a/b/c/./../../g"), "/a/g");
  assert.equal(removeDotSegments("/a/./b/../c"), "/a/c");
  assert.equal(removeDotSegments("/a/../"), "/");
  assert.equal(removeDotSegments("/"), "/");
});

test("规则组件匹配：主机通配、端口区间与默认端口还原、路径前缀", () => {
  const norm = normalizeInput({ scheme: "https", host: "admin.example.com", port: "", path: "/admin/users" });
  assert.ok(hostMatches("*.example.com", norm.host));
  assert.ok(hostMatches("example.com", "example.com"));
  assert.ok(!hostMatches("*.example.com", "evil.com"));
  assert.ok(portMatches("443", norm));
  assert.ok(portMatches("8000-8099", normalizeInput({ scheme: "http", host: "x", port: "8080", path: "/" })));
  assert.ok(pathMatches("/admin/*", "/admin/users"));
  assert.ok(!pathMatches("/admin/*", "/dashboard"));
  assert.ok(pathMatches("/static/*.js", "/static/app.js"));
});

test("重叠规则：命中顺序按优先级收集，顺序策略首条生效", () => {
  const rules = seedRules();
  const sample = seedSamples()[2]; // admin 重叠：r-admin-block(p10) 与 r-example-https-allow(p30)
  const r = evaluateSample(sample, rules, "order");
  assert.deepEqual(r.hits.map((h) => h.ruleId), ["r-admin-block", "r-example-https-allow"]);
  assert.equal(r.hits[0].action, "block");
  assert.equal(r.final.verdict, "block");
  assert.equal(r.final.ruleId, "r-admin-block");
  assert.equal(r.strict.verdict, "block");
});

test("重叠规则：strict 策略下阻止优先于允许", () => {
  const rules = [
    { id: "a", name: "允许一切", enabled: true, action: "allow", priority: 10, match: { scheme: "*", host: "*", port: "*", userinfoMode: "any", userinfo: "", path: "*" } },
    { id: "b", name: "阻止某路径", enabled: true, action: "block", priority: 99, match: { scheme: "*", host: "*", port: "*", userinfoMode: "any", userinfo: "", path: "/x*" } },
  ];
  const sample = { id: "x", input: { scheme: "https", host: "h", port: "", userinfo: "", path: "/x" } };
  const order = evaluateSample(sample, rules, "order");
  assert.equal(order.final.ruleId, "a");
  const strict = evaluateSample(sample, rules, "strict");
  assert.equal(strict.final.verdict, "block");
  assert.equal(strict.final.ruleId, "b");
});

test("危险用户信息重叠时阻止规则在顺序中最先生效", () => {
  const r = evaluateSample(seedSamples()[4], seedRules(), "order");
  assert.equal(r.hits[0].ruleId, "r-danger-user");
  assert.equal(r.final.verdict, "block");
});

test("停用规则后只有命中过该规则的样例属于受影响集合", () => {
  const rules = seedRules();
  const samples = seedSamples();
  const results = evaluateAll(samples, rules);
  const target = rules.find((r) => r.id === "r-admin-block");
  const affected = findAffectedSamples(samples, target, results, false);
  assert.deepEqual(affected.map((s) => s.id), ["s-admin-overlap"]);

  const httpRule = rules.find((r) => r.id === "r-http-warn");
  const httpAffected = findAffectedSamples(samples, httpRule, results, false)
    .map((s) => s.id).sort();
  // 所有明文 http 样例都会命中 HTTP 警告规则（含 localhost 与旧归档域名）。
  assert.deepEqual(httpAffected, [
    "s-archive-disabled-rule",
    "s-http-plain",
    "s-local-proxy",
  ]);
});

test("启用原本停用的归档规则时，受影响样例按实际匹配计算", () => {
  const rules = seedRules();
  const samples = seedSamples();
  const results = evaluateAll(samples, rules);
  const archive = rules.find((r) => r.id === "r-old-archive-warn");
  const affected = findAffectedSamples(samples, archive, results, true);
  assert.deepEqual(affected.map((s) => s.id), ["s-archive-disabled-rule"]);
});

test("无规则命中时使用可配置默认动作", () => {
  const sample = { id: "z", input: { scheme: "https", host: "unknown.test", port: "", userinfo: "", path: "/" } };
  assert.equal(evaluateSample(sample, [], "order", "allow").final.verdict, "allow");
  assert.equal(evaluateSample(sample, [], "order", "block").final.verdict, "block");
});

test("导入示例包包含冲突与新增规则", () => {
  const pkg = sampleImportPackage();
  assert.equal(pkg.rules.length, 4);
  const existing = seedRules();
  const idConflicts = pkg.rules.filter((r) => existing.some((e) => e.id === r.id));
  const nameConflicts = pkg.rules.filter(
    (r) => !existing.some((e) => e.id === r.id) && existing.some((e) => e.name === r.name),
  );
  assert.equal(idConflicts.length, 1);
  assert.equal(nameConflicts.length, 1);
});
