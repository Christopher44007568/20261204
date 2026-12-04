// CSP 策略引擎：来源校验、指令合并、问题检测、策略生成与差异计算。
// 纯逻辑模块，浏览器与 Node 均可加载。
(function (root) {
  "use strict";

  const KEYWORD_RE = /^'(self|none|unsafe-inline|unsafe-eval|strict-dynamic)'$/;
  const SCHEME_RE = /^(https|wss|data|blob|filesystem):$/;
  const HOST_SOURCE_RE = /^(https|wss):\/\/(\*\.)?[a-z0-9.-]+(:\d{1,5})?(\/[^\s]*)?$/;
  const DANGEROUS_SCHEME_RE = /^\s*(javascript|vbscript|about|file)\s*:/i;

  // validateSource 校验单个来源；非法来源（注释、大小写变体、危险协议等）一律拒绝。
  function validateSource(raw) {
    if (typeof raw !== "string") {
      return { ok: false, reason: "非字符串来源" };
    }
    const value = raw.trim();
    if (value === "") {
      return { ok: false, reason: "空来源" };
    }
    if (value !== raw.trim().toLowerCase() && !KEYWORD_RE.test(value)) {
      return { ok: false, reason: "大小写变体绕过" };
    }
    const body = value.replace(/^[a-z][a-z0-9+.-]*:\/\//, "");
    if (body.includes("/*") || body.includes("*/")) {
      return { ok: false, reason: "注释注入" };
    }
    if (DANGEROUS_SCHEME_RE.test(value)) {
      return { ok: false, reason: "危险协议" };
    }
    if (value === "*") {
      return { ok: true, value, warning: "过宽通配：允许任意来源" };
    }
    if (KEYWORD_RE.test(value) || SCHEME_RE.test(value)) {
      return { ok: true, value };
    }
    if (/^https?:\/\/\*($|\/)/.test(value) || /^http:\/\//.test(value)) {
      return { ok: false, reason: "明文协议或过宽通配" };
    }
    if (HOST_SOURCE_RE.test(value)) {
      if (value.includes("*.")) {
        return { ok: true, value, warning: "子域通配：注意覆盖范围" };
      }
      return { ok: true, value };
    }
    return { ok: false, reason: "无法识别的来源格式" };
  }

  // mergeSources 合并同一指令下的来源：按规范化形式去重，绝不扩大通配范围。
  function mergeSources(values) {
    const seen = new Map();
    const merged = [];
    const duplicates = [];
    for (const raw of values) {
      const key = raw.trim().toLowerCase();
      if (seen.has(key)) {
        duplicates.push(raw);
        continue;
      }
      seen.set(key, true);
      merged.push(raw);
    }
    return { merged, duplicates };
  }

  // detectIssues 检测重复来源、过宽通配与相互冲突规则。
  function detectIssues(directiveName, sources) {
    const issues = [];
    const { duplicates } = mergeSources(sources);
    for (const dup of duplicates) {
      issues.push({ level: "info", text: `${directiveName}: 重复来源 ${dup} 已去重` });
    }
    const hasNone = sources.includes("'none'");
    if (hasNone && sources.length > 1) {
      issues.push({ level: "error", text: `${directiveName}: 'none' 与其他来源冲突` });
    }
    const hasStar = sources.includes("*");
    if (hasStar && sources.length > 1) {
      issues.push({ level: "warn", text: `${directiveName}: * 使其他具体来源冗余（冲突）` });
    }
    for (const src of sources) {
      if (src === "*" || src === "http:" || src === "https:") {
        issues.push({ level: "warn", text: `${directiveName}: ${src} 通配范围过宽` });
      }
    }
    return issues;
  }

  // buildPolicy 根据各指令已选来源生成策略对象与序列化字符串。
  function buildPolicy(selections) {
    const directives = {};
    const issues = [];
    for (const [name, sources] of Object.entries(selections)) {
      const valid = [];
      for (const raw of sources) {
        const res = validateSource(raw);
        if (!res.ok) {
          issues.push({ level: "error", text: `${name}: 非法来源已拦截 ${raw}（${res.reason}）` });
          continue;
        }
        if (res.warning) {
          issues.push({ level: "warn", text: `${name}: ${res.value} ${res.warning}` });
        }
        valid.push(res.value);
      }
      const { merged, duplicates } = mergeSources(valid);
      for (const dup of duplicates) {
        issues.push({ level: "info", text: `${name}: 重复来源 ${dup} 已去重` });
      }
      issues.push(...detectIssues(name, merged));
      if (merged.length > 0) {
        directives[name] = merged;
      }
    }
    const text = Object.entries(directives)
      .map(([name, srcs]) => `${name} ${srcs.join(" ")}`)
      .join("; ");
    return { directives, text, issues };
  }

  // diffPolicies 计算两份策略（directives 对象）之间的差异。
  function diffPolicies(prev, next) {
    const diff = [];
    const names = new Set([...Object.keys(prev || {}), ...Object.keys(next || {})]);
    for (const name of names) {
      const before = new Set((prev && prev[name]) || []);
      const after = new Set((next && next[name]) || []);
      const added = [...after].filter((s) => !before.has(s));
      const removed = [...before].filter((s) => !after.has(s));
      if (added.length || removed.length) {
        diff.push({ directive: name, added, removed });
      }
    }
    return diff;
  }

  const api = { validateSource, mergeSources, detectIssues, buildPolicy, diffPolicies };
  if (typeof module !== "undefined" && module.exports) {
    module.exports = api;
  }
  root.PolicyEngine = api;
})(typeof self !== "undefined" ? self : globalThis);
