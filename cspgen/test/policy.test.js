const assert = require("node:assert");
const Engine = require("../static/policy.js");

// 非法来源：注释、大小写变体、危险协议、明文通配
assert.strictEqual(Engine.validateSource("https://cdn.example.com/* comment */").ok, false);
assert.strictEqual(Engine.validateSource("https://evil.example.net/'/**/'").ok, false);
assert.strictEqual(Engine.validateSource("HTTPS://CDN.EXAMPLE.COM").ok, false);
assert.strictEqual(Engine.validateSource("javascript:alert(1)").ok, false);
assert.strictEqual(Engine.validateSource("http://*").ok, false);
assert.strictEqual(Engine.validateSource("'SELF'").ok, false);

// 合法来源
assert.strictEqual(Engine.validateSource("'self'").ok, true);
assert.strictEqual(Engine.validateSource("https://cdn.example.com").ok, true);
assert.strictEqual(Engine.validateSource("data:").ok, true);
assert.strictEqual(Engine.validateSource("*").ok, true);
assert.strictEqual(Engine.validateSource("https://*.example.com").warning !== undefined, true);

// 合并去重但不扩大通配范围
const { merged, duplicates } = Engine.mergeSources([
  "https://a.example.com",
  "https://a.example.com",
  "https://b.example.com",
]);
assert.deepStrictEqual(merged, ["https://a.example.com", "https://b.example.com"]);
assert.strictEqual(duplicates.length, 1);
assert.ok(!merged.includes("https://*.example.com"), "去重不得合并为通配");

// 策略生成：非法来源被拦截，不进入策略
const policy = Engine.buildPolicy({
  "script-src": ["'self'", "https://cdn.example.com", "HTTPS://CDN.EXAMPLE.COM", "javascript:alert(1)"],
  "img-src": ["'self'", "'self'", "data:"],
});
assert.strictEqual(
  policy.text,
  "script-src 'self' https://cdn.example.com; img-src 'self' data:"
);
assert.ok(policy.issues.some((i) => i.level === "error" && i.text.includes("非法来源已拦截")));
assert.ok(policy.issues.some((i) => i.text.includes("重复来源")));

// 冲突检测：'none' 与其他来源冲突
const conflict = Engine.buildPolicy({ "script-src": ["'none'", "'self'"] });
assert.ok(conflict.issues.some((i) => i.level === "error" && i.text.includes("冲突")));

// 差异计算与撤销恢复
const before = Engine.buildPolicy({ "script-src": ["'self'", "https://cdn.example.com"] });
const after = Engine.buildPolicy({ "script-src": ["'self'"] });
const diff = Engine.diffPolicies(before.directives, after.directives);
assert.deepStrictEqual(diff, [
  { directive: "script-src", added: [], removed: ["https://cdn.example.com"] },
]);
// 撤销收紧：恢复上一确认策略的来源
const restored = Engine.buildPolicy({ "script-src": [...before.directives["script-src"]] });
assert.strictEqual(restored.text, before.text);

console.log("policy.test.js: 全部断言通过");
